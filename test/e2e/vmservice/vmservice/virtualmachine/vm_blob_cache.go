// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachine

import (
	"context"
	"errors"
	"io"
	"net/url"
	"path"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/vmware/govmomi/find"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/vapi/library"
	"github.com/vmware/govmomi/vim25/soap"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	capiutil "sigs.k8s.io/cluster-api/util"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/config/env"
	clsutil "github.com/vmware-tanzu/vm-operator/pkg/util/vsphere/library"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/testbed"
	"github.com/vmware-tanzu/vm-operator/test/e2e/infrastructure/vsphere/vcenter"
	"github.com/vmware-tanzu/vm-operator/test/e2e/utils"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/consts"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/lib/vmoperator"
	"github.com/vmware-tanzu/vm-operator/test/e2e/vmservice/skipper"
)

// VMBlobCacheSpec checks the metadata and datastore files of a real blob item.
func VMBlobCacheSpec(ctx context.Context, inputGetter func() VMSpecInput) {
	DescribeTable("caches only valid blob items", Label("extended-functional", "experimental"),
		func(metadata string, valid bool) {
			input := inputGetter()
			cfg := input.Config
			skipper.SkipUnlessInfraIs(cfg.InfraConfig.InfraName, consts.WCP)
			skipper.SkipUnlessSupervisorCapabilityEnabled(cfg.SupervisorCapabilities, consts.PodVMV2CapabilityName)
			client := input.ClusterProxy.GetClient()
			ns := cfg.GetVariable("VMOPNamespace")
			if !utils.IsFssEnabled(ctx, client, ns, cfg.GetVariable("VMOPDeploymentName"),
				cfg.GetVariable("VMOPManagerCommand"), env.FSSFastDeploy.String()) {
				Skip("Fast Deploy is disabled")
			}

			By("Using the same storage policy and datastore as the suite's Linux VM")
			vmoperator.WaitForVirtualMachineImageCacheReady(ctx, cfg, client, input.WCPNamespaceName, input.LinuxVMName)
			vm, err := utils.GetVirtualMachine(ctx, client, input.WCPNamespaceName, input.LinuxVMName)
			Expect(err).ToNot(HaveOccurred(), "get the Linux VM")
			var source vmopv1.VirtualMachineImageCache
			Expect(client.Get(ctx, ctrlclient.ObjectKey{Namespace: ns, Name: vm.Spec.ImageName}, &source)).
				To(Succeed(), "get the Linux image cache")
			Expect(source.Spec.Locations).ToNot(BeEmpty())
			loc := source.Spec.Locations[0]

			vc := vcenter.NewVimClientFromKubeconfigWithLogout(ctx, input.ClusterProxy.GetKubeconfigPath())
			finder := find.NewFinder(vc)
			dcRef, err := finder.ObjectReference(ctx, vimtypes.ManagedObjectReference{Type: "Datacenter", Value: loc.DatacenterID})
			Expect(err).ToNot(HaveOccurred(), "resolve datacenter")
			dc := dcRef.(*object.Datacenter)
			dsRef, err := finder.SetDatacenter(dc).ObjectReference(ctx, vimtypes.ManagedObjectReference{Type: "Datastore", Value: loc.DatastoreID})
			Expect(err).ToNot(HaveOccurred(), "resolve datastore")
			ds := dsRef.(*object.Datastore)

			By("Uploading a blob with an opaque file named like a disk")
			rest, err := vcenter.NewRestClient(ctx, vc, testbed.AdminUsername, testbed.AdminPassword)
			Expect(err).ToNot(HaveOccurred(), "create library client")
			DeferCleanup(rest.Logout, ctx)
			files := map[string]string{"metadata.json": metadata, "kernel": "test kernel", "opaque.vmdk": "verbatim data"}
			name := "vmic-blob-" + capiutil.RandomString(10)
			mgr := library.NewManager(rest)
			item := uploadCacheBlob(ctx, mgr, name, loc.DatastoreID, files, input.SkipCleanup)

			cache := &vmopv1.VirtualMachineImageCache{
				ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns},
				Spec: vmopv1.VirtualMachineImageCacheSpec{
					ProviderID: item.ID, ProviderVersion: item.ContentVersion,
					Locations: []vmopv1.VirtualMachineImageCacheLocationSpec{loc},
				},
			}
			var dir object.DatastorePath
			Expect(dir.FromString(clsutil.GetCacheDirectory(ds.Name(), name, loc.ProfileID, item.ContentVersion))).To(BeTrue())
			cacheDirs := []string{dir.Path}
			Expect(client.Create(ctx, cache)).To(Succeed(), "create blob cache")
			if !input.SkipCleanup {
				DeferCleanup(func() {
					Expect(client.Delete(ctx, cache)).To(Succeed(), "delete blob cache")
					for _, cacheDir := range cacheDirs {
						if _, err := ds.Stat(ctx, cacheDir); !errors.As(err, new(object.DatastoreNoSuchFileError)) {
							Expect(err).ToNot(HaveOccurred(), "stat test cache directory")
							Expect(ds.NewFileManager(dc, false).DeleteFile(ctx, cacheDir)).To(Succeed(), "delete test cache directory")
						}
					}
				})
			}

			key := ctrlclient.ObjectKeyFromObject(cache)
			Eventually(func(g Gomega) {
				g.Expect(client.Get(ctx, key, cache)).To(Succeed())
				conditions := cache.Status.Conditions
				hardware := meta.FindStatusCondition(conditions, vmopv1.VirtualMachineImageCacheConditionHardwareReady)
				g.Expect(hardware).ToNot(BeNil())
				if valid {
					g.Expect(hardware.Status).To(Equal(metav1.ConditionTrue), "%s", hardware.Message)
					g.Expect(meta.IsStatusConditionTrue(conditions, vmopv1.ReadyConditionType)).To(BeTrue())
				} else {
					g.Expect(hardware.Status).To(Equal(metav1.ConditionFalse))
					g.Expect(hardware.Message).To(ContainSubstring("not in the library item"))
					g.Expect(meta.IsStatusConditionFalse(conditions, vmopv1.ReadyConditionType)).To(BeTrue())
					filesReady := meta.FindStatusCondition(conditions, vmopv1.VirtualMachineImageCacheConditionFilesReady)
					g.Expect(filesReady).ToNot(BeNil())
					g.Expect(filesReady.Reason).To(Equal("Blocked"))
				}
			}, cfg.GetIntervals("default", "wait-virtual-machine-image-creation")...).Should(Succeed())

			if !valid {
				Expect(cache.Status.Blob).To(BeNil())
				Expect(cache.Status.Locations).To(BeEmpty())
				_, err := ds.Stat(ctx, dir.Path)
				Expect(errors.As(err, new(object.DatastoreNoSuchFileError))).To(BeTrue(), "unexpected cache directory or stat error %v", err)
				return
			}

			Expect(cache.Status.Blob).To(Equal(&vmopv1.VirtualMachineImageCacheBlobStatus{
				ConfigMapName: name, ProviderVersion: item.ContentVersion,
			}))
			var cm corev1.ConfigMap
			Expect(client.Get(ctx, key, &cm)).To(Succeed(), "get cached metadata")
			Expect(cm.Data["value"]).To(Equal(metadata))
			Expect(cm.Data["contentVersion"]).To(Equal(item.ContentVersion))

			By("Reading every file back from the requested cache directory")
			Expect(cache.Status.Locations).To(HaveLen(1))
			location := cache.Status.Locations[0]
			Expect(location.DatacenterID).To(Equal(loc.DatacenterID))
			Expect(location.DatastoreID).To(Equal(loc.DatastoreID))
			Expect(location.ProfileID).To(Equal(loc.ProfileID))
			Expect(meta.IsStatusConditionTrue(location.Conditions, vmopv1.ReadyConditionType)).To(BeTrue())
			Expect(location.Files).To(HaveLen(len(files)))
			for _, file := range location.Files {
				Expect(file.Type).To(Equal(vmopv1.VirtualMachineImageCacheFileTypeOther))
				Expect(files).To(HaveKey(file.Name))
				var dst object.DatastorePath
				Expect(dst.FromString(file.ID)).To(BeTrue())
				Expect(dst.Datastore).To(Equal(dir.Datastore))
				Expect(path.Dir(dst.Path)).To(Equal(dir.Path))
				stream, _, err := ds.Download(ctx, dst.Path, &soap.DefaultDownload)
				Expect(err).ToNot(HaveOccurred(), "download %s", file.Name)
				data, err := io.ReadAll(io.LimitReader(stream, int64(len(files[file.Name]))+1))
				Expect(stream.Close()).To(Succeed(), "close %s", file.Name)
				Expect(err).ToNot(HaveOccurred(), "read %s", file.Name)
				Expect(string(data)).To(Equal(files[file.Name]))
				delete(files, file.Name)
			}

			By("Keeping cached metadata ready when the library advances beyond the requested version")
			next := uploadCacheBlobFiles(ctx, mgr, item.ID, map[string]string{"extra": "new content"})
			Expect(next.ContentVersion).ToNot(Equal(item.ContentVersion))
			before := cache.DeepCopy()
			metav1.SetMetaDataAnnotation(&cache.ObjectMeta, "test.vmoperator.vmware.com/reconcile", next.ContentVersion)
			Expect(client.Patch(ctx, cache, ctrlclient.MergeFrom(before))).To(Succeed(), "trigger cache reconciliation")
			Eventually(func(g Gomega) {
				var current vmopv1.VirtualMachineImageCache
				g.Expect(client.Get(ctx, key, &current)).To(Succeed())
				conditions := current.Status.Conditions
				g.Expect(meta.IsStatusConditionTrue(conditions, vmopv1.VirtualMachineImageCacheConditionHardwareReady)).To(BeTrue())
				provider := meta.FindStatusCondition(conditions, vmopv1.VirtualMachineImageCacheConditionProviderReady)
				g.Expect(provider).ToNot(BeNil())
				g.Expect(provider.Status).To(Equal(metav1.ConditionFalse))
				g.Expect(provider.Message).To(ContainSubstring("has content version"))
				g.Expect(meta.IsStatusConditionFalse(conditions, vmopv1.ReadyConditionType)).To(BeTrue())
				filesReady := meta.FindStatusCondition(conditions, vmopv1.VirtualMachineImageCacheConditionFilesReady)
				g.Expect(filesReady).ToNot(BeNil())
				g.Expect(filesReady.Reason).To(Equal("Blocked"))
				g.Expect(current.Status.Blob).To(Equal(before.Status.Blob))
				g.Expect(current.Status.Locations).To(Equal(before.Status.Locations))
			}, cfg.GetIntervals("default", "wait-virtual-machine-image-creation")...).Should(Succeed())
			var unchanged corev1.ConfigMap
			Expect(client.Get(ctx, key, &unchanged)).To(Succeed(), "read metadata after version mismatch")
			Expect(unchanged.Data).To(Equal(cm.Data))

			By("Returning to metadata-only readiness without needing the old library version")
			patch := ctrlclient.MergeFrom(cache.DeepCopy())
			cache.Spec.Locations = nil
			Expect(client.Patch(ctx, cache, patch)).To(Succeed(), "remove the cache location")
			Eventually(func(g Gomega) {
				var current vmopv1.VirtualMachineImageCache
				g.Expect(client.Get(ctx, key, &current)).To(Succeed())
				conditions := current.Status.Conditions
				g.Expect(meta.IsStatusConditionTrue(conditions, vmopv1.ReadyConditionType)).To(BeTrue())
				g.Expect(meta.FindStatusCondition(conditions, vmopv1.VirtualMachineImageCacheConditionProviderReady)).To(BeNil())
				g.Expect(meta.FindStatusCondition(conditions, vmopv1.VirtualMachineImageCacheConditionFilesReady)).To(BeNil())
			}, cfg.GetIntervals("default", "wait-virtual-machine-image-creation")...).Should(Succeed())

			By("Discarding previous location results when publishing the new metadata version")
			patch = ctrlclient.MergeFrom(cache.DeepCopy())
			cache.Spec.ProviderVersion = next.ContentVersion
			Expect(client.Patch(ctx, cache, patch)).To(Succeed(), "request the new blob version")
			Eventually(func(g Gomega) {
				var current vmopv1.VirtualMachineImageCache
				g.Expect(client.Get(ctx, key, &current)).To(Succeed())
				g.Expect(current.Status.Blob).ToNot(BeNil())
				g.Expect(current.Status.Blob.ProviderVersion).To(Equal(next.ContentVersion))
				g.Expect(current.Status.Locations).To(BeEmpty())
				g.Expect(meta.IsStatusConditionTrue(current.Status.Conditions, vmopv1.ReadyConditionType)).To(BeTrue())
			}, cfg.GetIntervals("default", "wait-virtual-machine-image-creation")...).Should(Succeed())

			By("Caching the new files even when another requested datastore is missing")
			var nextDir object.DatastorePath
			Expect(nextDir.FromString(clsutil.GetCacheDirectory(ds.Name(), name, loc.ProfileID, next.ContentVersion))).To(BeTrue())
			cacheDirs = append(cacheDirs, nextDir.Path)
			missing := loc
			missing.DatastoreID = "datastore-2147483647"
			patch = ctrlclient.MergeFrom(cache.DeepCopy())
			cache.Spec.Locations = []vmopv1.VirtualMachineImageCacheLocationSpec{missing, loc}
			Expect(client.Patch(ctx, cache, patch)).To(Succeed(), "request both cache locations")
			Eventually(func(g Gomega) {
				var current vmopv1.VirtualMachineImageCache
				g.Expect(client.Get(ctx, key, &current)).To(Succeed())
				g.Expect(meta.IsStatusConditionFalse(current.Status.Conditions, vmopv1.VirtualMachineImageCacheConditionFilesReady)).To(BeTrue())
				g.Expect(current.Status.Locations).To(HaveLen(2))
				for _, result := range current.Status.Locations {
					if result.DatastoreID == missing.DatastoreID {
						g.Expect(meta.IsStatusConditionFalse(result.Conditions, vmopv1.ReadyConditionType)).To(BeTrue())
						g.Expect(result.Files).To(BeEmpty())
					} else {
						g.Expect(result.DatastoreID).To(Equal(loc.DatastoreID))
						g.Expect(meta.IsStatusConditionTrue(result.Conditions, vmopv1.ReadyConditionType)).To(BeTrue())
						g.Expect(result.Files).To(ContainElement(HaveField("Name", "extra")))
					}
				}
			}, cfg.GetIntervals("default", "wait-virtual-machine-image-creation")...).Should(Succeed())
		},
		Entry("valid metadata", `{"files":[{"name":"kernel","type":"kernel"}]}`, true),
		Entry("missing kernel", `{"files":[{"name":"absent","type":"kernel"}]}`, false),
	)
}

func uploadCacheBlob(ctx context.Context, mgr *library.Manager, name, datastoreID string,
	files map[string]string, skipCleanup bool) *library.Item {

	GinkgoHelper()
	libID, err := mgr.CreateLibrary(ctx, library.Library{
		Name: name, Type: "LOCAL", Storage: []library.StorageBacking{{Type: "DATASTORE", DatastoreID: datastoreID}},
	})
	Expect(err).ToNot(HaveOccurred(), "create test library")
	if !skipCleanup {
		DeferCleanup(mgr.DeleteLibrary, ctx, &library.Library{ID: libID, Type: "LOCAL"})
	}
	id, err := mgr.CreateLibraryItem(ctx, library.Item{Name: name, LibraryID: libID, Type: "blob"})
	Expect(err).ToNot(HaveOccurred(), "create blob item")
	return uploadCacheBlobFiles(ctx, mgr, id, files)
}

func uploadCacheBlobFiles(ctx context.Context, mgr *library.Manager, id string, files map[string]string) *library.Item {
	GinkgoHelper()
	session, err := mgr.CreateLibraryItemUpdateSession(ctx, library.Session{LibraryItemID: id})
	Expect(err).ToNot(HaveOccurred(), "open blob upload session")
	DeferCleanup(mgr.DeleteLibraryItemUpdateSession, ctx, session)
	for filename, data := range files {
		file, err := mgr.AddLibraryItemFile(ctx, session, library.UpdateFile{
			Name: filename, SourceType: "PUSH", Size: int64(len(data)),
		})
		Expect(err).ToNot(HaveOccurred(), "add %s", filename)
		Expect(file.UploadEndpoint).ToNot(BeNil())
		u, err := url.Parse(file.UploadEndpoint.URI)
		Expect(err).ToNot(HaveOccurred(), "parse upload endpoint for %s", filename)
		params := soap.DefaultUpload
		params.ContentLength = int64(len(data))
		Expect(mgr.Client.Upload(ctx, strings.NewReader(data), u, &params)).To(Succeed(), "upload %s", filename)
	}
	Expect(mgr.CompleteLibraryItemUpdateSession(ctx, session)).To(Succeed(), "complete blob upload")
	Eventually(func(g Gomega) {
		info, err := mgr.GetLibraryItemUpdateSession(ctx, session)
		g.Expect(err).ToNot(HaveOccurred())
		g.Expect(info.State).To(Equal("DONE"))
	}, 2*time.Minute, time.Second).Should(Succeed())
	item, err := mgr.GetLibraryItem(ctx, id)
	Expect(err).ToNot(HaveOccurred(), "read uploaded blob version")
	return item
}
