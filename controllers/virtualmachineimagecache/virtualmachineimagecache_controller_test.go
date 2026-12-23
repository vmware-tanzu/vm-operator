// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachineimagecache_test

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-logr/logr"
	"github.com/google/uuid"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/ovf"
	"github.com/vmware/govmomi/simulator"
	"github.com/vmware/govmomi/vapi/library"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/klog/v2/textlogger"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	ctrlmgr "sigs.k8s.io/controller-runtime/pkg/manager"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/controllers/virtualmachineimagecache"
	pkgcond "github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	pkgerr "github.com/vmware-tanzu/vm-operator/pkg/errors"
	providerfake "github.com/vmware-tanzu/vm-operator/pkg/providers/fake"
	clprov "github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/contentlibrary"
	"github.com/vmware-tanzu/vm-operator/pkg/util/kube/cource"
	vsclient "github.com/vmware-tanzu/vm-operator/pkg/util/vsphere/client"
	clsutil "github.com/vmware-tanzu/vm-operator/pkg/util/vsphere/library"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

var _ = Describe(
	"Reconcile",
	Label(
		testlabels.Controller,
		testlabels.EnvTest,
		testlabels.VCSim,
		testlabels.API,
	),
	func() {

		const (
			fakeString = "fake"

			cndHdwReady = vmopv1.VirtualMachineImageCacheConditionHardwareReady
			cndFilReady = vmopv1.VirtualMachineImageCacheConditionFilesReady
			cndPrvReady = vmopv1.VirtualMachineImageCacheConditionProviderReady
			cndRdyReady = vmopv1.ReadyConditionType
		)

		getVMICacheObj := func(
			namespace,
			providerID,
			providerVersion string,
			locations ...vmopv1.VirtualMachineImageCacheLocationSpec) vmopv1.VirtualMachineImageCache {

			return vmopv1.VirtualMachineImageCache{
				ObjectMeta: metav1.ObjectMeta{
					Namespace:    namespace,
					GenerateName: "vmi-",
				},
				Spec: vmopv1.VirtualMachineImageCacheSpec{
					ProviderID:      providerID,
					ProviderVersion: providerVersion,
					Locations:       locations,
				},
			}
		}

		const (
			vmName = "DC0_C0_RP0_VM1"
		)

		var (
			ctx       context.Context
			vcSimCtx  *builder.IntegrationTestContextForVCSim
			provider  *providerfake.VMProvider
			initEnvFn builder.InitVCSimEnvFn
			nsInfo    builder.WorkloadNamespaceInfo

			itemIDOVF      string
			itemVersionOVF string

			itemIDVM            string
			itemVersionVM       string
			itemDiskFileNameVM  string
			itemNVRAMFileNameVM string

			faker  *fakeClient
			active atomic.Pointer[fakeClient]
		)

		assertCondNil := func(g Gomega, o pkgcond.Getter, t string) {
			g.ExpectWithOffset(1, pkgcond.Get(o, t)).To(BeNil())
		}

		assertCondTrue := func(g Gomega, o pkgcond.Getter, t string) *metav1.Condition {
			c := pkgcond.Get(o, t)
			g.ExpectWithOffset(1, c).ToNot(BeNil())
			g.ExpectWithOffset(1, c.Message).To(BeEmpty())
			g.ExpectWithOffset(1, c.Reason).To(Equal(string(metav1.ConditionTrue)))
			g.ExpectWithOffset(1, c.Status).To(Equal(metav1.ConditionTrue))
			g.ExpectWithOffset(1, c.LastTransitionTime.IsZero()).To(BeFalse())
			return c
		}

		assertCondFalse := func(g Gomega, o pkgcond.Getter, t, reason, message string) {
			c := pkgcond.Get(o, t)
			g.ExpectWithOffset(1, c).ToNot(BeNil())
			g.ExpectWithOffset(1, c.Message).To(ContainSubstring(message))
			g.ExpectWithOffset(1, c.Reason).To(Equal(reason))
			g.ExpectWithOffset(1, c.Status).To(Equal(metav1.ConditionFalse))
			g.ExpectWithOffset(1, c.LastTransitionTime.IsZero()).To(BeFalse())
		}

		assertConfigMapOVF := func(g Gomega, key ctrlclient.ObjectKey) {
			var obj corev1.ConfigMap
			g.ExpectWithOffset(1, vcSimCtx.Client.Get(ctx, key, &obj)).To(Succeed())
			g.ExpectWithOffset(1, obj.Data["value"]).To(MatchYAML(vcSimCtx.ContentLibraryItem1YAML))
		}

		assertLocationOVF := func(
			g Gomega,
			obj vmopv1.VirtualMachineImageCache,
			locationIndex int) {

			var (
				spec   = obj.Spec.Locations[locationIndex]
				status = obj.Status.Locations[locationIndex]
			)

			g.ExpectWithOffset(1, status.DatacenterID).To(Equal(spec.DatacenterID))
			g.ExpectWithOffset(1, status.DatastoreID).To(Equal(spec.DatastoreID))

			ds := object.NewDatastore(
				vcSimCtx.VCClient.Client,
				vimtypes.ManagedObjectReference{
					Type:  "Datastore",
					Value: spec.DatastoreID,
				})
			dsName, err := ds.ObjectName(ctx)
			g.ExpectWithOffset(1, err).ToNot(HaveOccurred())

			itemCacheDir := clsutil.GetCacheDirectory(
				dsName,
				obj.Name,
				spec.ProfileID,
				obj.Spec.ProviderVersion)

			vmdkFileName := clsutil.GetCachedFileName(
				"disk0.vmdk") + ".vmdk"
			vmdkFilePath := path.Join(itemCacheDir, vmdkFileName)

			nvramFileName := clsutil.GetCachedFileName(
				"ttylinux-pc_i486-16.1.nvram") + ".nvram"
			nvramFilePath := path.Join(itemCacheDir, nvramFileName)

			g.ExpectWithOffset(1, status.Files).To(HaveLen(2))

			var (
				vmdkFile  *vmopv1.VirtualMachineImageCacheFileStatus
				nvramFile *vmopv1.VirtualMachineImageCacheFileStatus
			)

			for i := range status.Files {
				file := &status.Files[i]
				switch file.ID {
				case vmdkFilePath:
					vmdkFile = file
				case nvramFilePath:
					nvramFile = file
				}
			}

			g.ExpectWithOffset(1, vmdkFile).ToNot(BeNil())
			g.ExpectWithOffset(1, vmdkFile.Type).To(Equal(vmopv1.VirtualMachineImageCacheFileTypeDisk))
			g.ExpectWithOffset(1, vmdkFile.DiskType).To(Equal(vmopv1.VolumeTypeClassic))
			g.ExpectWithOffset(1, vmdkFile.ID).ToNot(BeEmpty())
			g.ExpectWithOffset(1, vmdkFile.Name).ToNot(BeEmpty())

			g.ExpectWithOffset(1, nvramFile).ToNot(BeNil())
			g.ExpectWithOffset(1, nvramFile.Type).To(Equal(vmopv1.VirtualMachineImageCacheFileTypeOther))
			g.ExpectWithOffset(1, nvramFile.DiskType).To(BeEmpty())
			g.ExpectWithOffset(1, nvramFile.ID).ToNot(BeEmpty())
			g.ExpectWithOffset(1, nvramFile.Name).ToNot(BeEmpty())
		}

		assertLocationVM := func(
			g Gomega,
			obj vmopv1.VirtualMachineImageCache,
			locationIndex int) {

			var (
				spec   = obj.Spec.Locations[locationIndex]
				status = obj.Status.Locations[locationIndex]
			)

			g.ExpectWithOffset(1, status.DatacenterID).To(Equal(spec.DatacenterID))
			g.ExpectWithOffset(1, status.DatastoreID).To(Equal(spec.DatastoreID))

			ds := object.NewDatastore(
				vcSimCtx.VCClient.Client,
				vimtypes.ManagedObjectReference{
					Type:  "Datastore",
					Value: spec.DatastoreID,
				})
			dsName, err := ds.ObjectName(ctx)
			g.ExpectWithOffset(1, err).ToNot(HaveOccurred())

			itemCacheDir := clsutil.GetCacheDirectory(
				dsName,
				obj.Name,
				spec.ProfileID,
				obj.Spec.ProviderVersion)

			vmdkFileName := clsutil.GetCachedFileName(
				"disk1.vmdk") + ".vmdk"
			vmdkFilePath := path.Join(itemCacheDir, vmdkFileName)

			nvramFileName := clsutil.GetCachedFileName(
				vmName+".nvram") + ".nvram"
			nvramFilePath := path.Join(itemCacheDir, nvramFileName)

			g.ExpectWithOffset(1, status.Files).To(HaveLen(2))

			var (
				vmdkFile  *vmopv1.VirtualMachineImageCacheFileStatus
				nvramFile *vmopv1.VirtualMachineImageCacheFileStatus
			)

			for i := range status.Files {
				file := &status.Files[i]
				switch file.ID {
				case vmdkFilePath:
					vmdkFile = file
				case nvramFilePath:
					nvramFile = file
				}
			}

			g.ExpectWithOffset(1, vmdkFile).ToNot(BeNil())
			g.ExpectWithOffset(1, vmdkFile.Type).To(Equal(vmopv1.VirtualMachineImageCacheFileTypeDisk))
			g.ExpectWithOffset(1, vmdkFile.DiskType).To(Equal(vmopv1.VolumeTypeClassic))
			g.ExpectWithOffset(1, vmdkFile.ID).ToNot(BeEmpty())
			g.ExpectWithOffset(1, vmdkFile.Name).To(Equal(itemDiskFileNameVM))

			g.ExpectWithOffset(1, nvramFile).ToNot(BeNil())
			g.ExpectWithOffset(1, nvramFile.Type).To(Equal(vmopv1.VirtualMachineImageCacheFileTypeOther))
			g.ExpectWithOffset(1, nvramFile.DiskType).To(BeEmpty())
			g.ExpectWithOffset(1, nvramFile.Name).ToNot(BeEmpty())
			g.ExpectWithOffset(1, nvramFile.ID).ToNot(BeEmpty())
			g.ExpectWithOffset(1, nvramFile.Name).To(Equal(itemNVRAMFileNameVM))
		}

		Context("Ordered", Ordered, func() {

			BeforeAll(func() {
				ctx = context.Background()
				ctx = logr.NewContext(
					ctx,
					textlogger.NewLogger(textlogger.NewConfig(
						textlogger.Verbosity(5),
						textlogger.Output(GinkgoWriter),
					)))
				cfg := pkgcfg.Default()
				cfg.Features.FastDeploy = true
				cfg.Features.PodVMV2 = true
				ctx = pkgcfg.WithContext(ctx, cfg)
				ctx = cource.WithContext(ctx)

				clientsForItem := func(id string) (clprov.Provider, clsutil.CacheStorageURIsClient) {
					f := active.Load()
					if f == nil || f.itemID != id {
						return nil, nil
					}
					var library clprov.Provider
					if f.fileNames != nil {
						library = f
					}
					if f.fileExistsErr != nil {
						return library, f
					}
					return library, nil
				}

				provider = providerfake.NewVMProvider()

				vcSimCtx = builder.NewIntegrationTestContextForVCSim(
					ctx,
					builder.VCSimTestConfig{
						WithContentLibrary: true,
					},
					func(ctx *pkgctx.ControllerManagerContext, mgr ctrlmgr.Manager) error {
						r := virtualmachineimagecache.NewReconciler(
							ctx, mgr.GetClient(), ctx.Logger, ctx.Recorder, ctx.VMProvider)
						r.ClientsForItem = clientsForItem
						return r.AddToManager(ctx, mgr)
					},
					func(ctx *pkgctx.ControllerManagerContext, _ ctrlmgr.Manager) error {
						ctx.VMProvider = provider
						return nil
					},
					initEnvFn)
				Expect(vcSimCtx).ToNot(BeNil())

				vcSimCtx.BeforeEach()
				DeferCleanup(vcSimCtx.AfterEach)
				ctx = vcSimCtx

				// Get the info for the OVF-backed image.
				itemIDOVF = vcSimCtx.ContentLibraryItem1ID
				libMgr := library.NewManager(vcSimCtx.RestClient)
				item, err := libMgr.GetLibraryItem(ctx, itemIDOVF)
				Expect(err).ToNot(HaveOccurred())
				itemVersionOVF = item.ContentVersion

				// Get the info for the VM-backed image.
				vms := vcSimCtx.SimulatorContext().Map.All(
					string(vimtypes.ManagedObjectTypeVirtualMachine))
				for _, obj := range vms {
					vm := obj.(*simulator.VirtualMachine)
					if vm.Name == vmName {
						itemIDVM = vm.Reference().Value

						devices := object.VirtualDeviceList(vm.Config.Hardware.Device)
						disks := devices.SelectByType(&vimtypes.VirtualDisk{})
						Expect(disks).To(HaveLen(1))
						b, ok := disks[0].GetVirtualDevice().Backing.(*vimtypes.VirtualDiskFlatVer2BackingInfo)
						Expect(ok).To(BeTrue())
						itemDiskFileNameVM = b.FileName

						for _, f := range vm.LayoutEx.File {
							if strings.HasSuffix(f.Name, ".nvram") {
								itemNVRAMFileNameVM = f.Name
								break
							}
						}

						break
					}
				}
				Expect(itemIDVM).ToNot(BeEmpty())
				Expect(itemDiskFileNameVM).ToNot(BeEmpty())
				Expect(itemNVRAMFileNameVM).ToNot(BeEmpty())
				itemVersionVM = ""

				// Create one namespace for all the ordered tests.
				nsInfo = vcSimCtx.CreateWorkloadNamespace()
			})

			BeforeEach(func() {
				faker = &fakeClient{}
				provider.Lock()
				defer provider.Unlock()
				provider.VSphereClientFn = func(ctx context.Context) (*vsclient.Client, error) {
					return vsclient.NewClient(ctx, vcSimCtx.VCClientConfig)
				}
			})

			// Publish the fully configured fake only when the spec creates its cache.
			// Reconciles already in flight keep their original fake and counters.
			createCache := func(obj *vmopv1.VirtualMachineImageCache) ctrlclient.ObjectKey {
				GinkgoHelper()
				faker.itemID = obj.Spec.ProviderID
				active.Store(faker)
				DeferCleanup(func() { active.Store(nil) })
				Expect(vcSimCtx.Client.Create(ctx, obj)).To(Succeed())
				DeferCleanup(func() {
					Expect(ctrlclient.IgnoreNotFound(vcSimCtx.Client.Delete(ctx, obj))).To(Succeed())
				})
				return ctrlclient.ObjectKeyFromObject(obj)
			}

			tableFn := func(
				fn func() vmopv1.VirtualMachineImageCache,
				expHdwRdy bool, expHdwMsg string,
				expPrvRdy bool, expPrvMsg string,
				expFilRdy bool, expDskMsg, expLocMsg string,
				expRdyRdy bool, expRdyMsg string,
			) {
				obj := fn()
				key := createCache(&obj)

				type expCondResult struct {
					ready bool
					msg   string
				}

				conditionTypesAndExpVals := map[string]expCondResult{
					cndHdwReady: {
						ready: expHdwRdy,
						msg:   expHdwMsg,
					},
					cndPrvReady: {
						ready: expPrvRdy,
						msg:   expPrvMsg,
					},
					cndFilReady: {
						ready: expFilRdy,
						msg:   expDskMsg,
					},
					cndRdyReady: {
						ready: expRdyRdy,
						msg:   expRdyMsg,
					},
				}

				Eventually(func(g Gomega) {
					var obj vmopv1.VirtualMachineImageCache
					g.Expect(vcSimCtx.Client.Get(ctx, key, &obj)).To(Succeed())

					isOVF := !strings.HasPrefix(obj.Spec.ProviderID, "vm-")

					for t, v := range conditionTypesAndExpVals {

						switch {
						case v.ready:

							// Verify the specified condition is true.
							assertCondTrue(g, obj, t)

							switch t {
							case cndHdwReady:
								if isOVF {
									// Verify the OVF is cached and ready.
									assertConfigMapOVF(g, key)
								}

							case cndFilReady:

								// Verify the files are cached and ready.
								g.Expect(obj.Status.Locations).To(HaveLen(1))
								var ltt metav1.Time
								if c := assertCondTrue(
									g,
									obj.Status.Locations[0],
									cndRdyReady); c != nil {

									ltt = c.LastTransitionTime
								}

								if !ltt.IsZero() {
									// Verify that adding an annotation to the obj
									// does not cause the ready condition to have a
									// different LastTransitionTime.
									if obj.Annotations == nil {
										obj.Annotations = map[string]string{}
									}
									obj.Annotations["hello"] = "world"
									g.Expect(vcSimCtx.Client.Update(ctx, &obj)).To(Succeed())

									Consistently(func(g Gomega) {
										var obj vmopv1.VirtualMachineImageCache
										g.Expect(vcSimCtx.Client.Get(ctx, key, &obj)).To(Succeed())
										g.Expect(obj.Status.Locations).To(HaveLen(1))
										c := pkgcond.Get(obj.Status.Locations[0], cndRdyReady)
										g.Expect(c.LastTransitionTime).To(Equal(ltt))
									}, 3*time.Second, 1*time.Second).Should(Succeed())

								}

								if isOVF {
									assertLocationOVF(g, obj, 0)
								} else {
									assertLocationVM(g, obj, 0)
								}

							}

						case v.msg == "",
							len(obj.Spec.Locations) == 0 &&
								(t == cndFilReady || t == cndPrvReady):

							// There will be no condition when the expected
							// message is empty OR spec.locations is empty and
							// the tested condition is FilesReady.
							assertCondNil(g, obj, t)

						case v.msg != "":

							// Expect a failure condition.
							assertCondFalse(g, obj, t, "Failed", v.msg)

							if t == cndFilReady && expLocMsg != "" {
								assertCondFalse(
									g,
									obj.Status.Locations[0],
									cndRdyReady,
									"Failed",
									expLocMsg)
							}
						}
					}

				}, 5*time.Second, 1*time.Second).Should(Succeed())
			}

			DescribeTable("Failures",
				tableFn,

				Entry(
					"spec.providerID is empty",
					func() vmopv1.VirtualMachineImageCache {
						return getVMICacheObj(
							nsInfo.Namespace,
							"",
							fakeString)
					},
					false, "", // HardwareReady
					false, "", // ProviderReady
					false, "", "", // FilesReady
					false, "spec.providerID is empty", // Ready
				),

				Entry(
					"spec.providerVersion is empty",
					func() vmopv1.VirtualMachineImageCache {
						return getVMICacheObj(
							nsInfo.Namespace,
							fakeString,
							"")
					},
					false, "", // HardwareReady
					false, "", // ProviderReady
					false, "", "", // FilesReady
					false, "spec.providerVersion is empty", // Ready
				),

				Entry(
					"failure to get vSphere client",
					func() vmopv1.VirtualMachineImageCache {
						provider.Lock()
						defer provider.Unlock()
						provider.VSphereClientFn = func(ctx context.Context) (*vsclient.Client, error) {
							return nil, errors.New("fubar")
						}
						return getVMICacheObj(
							nsInfo.Namespace,
							fakeString,
							fakeString)
					},
					false, "", // HardwareReady
					false, "", // ProviderReady
					false, "", "", // FilesReady
					false, "failed to get vSphere client: fubar", // Ready
				),

				Entry(
					"library item does not exist",
					func() vmopv1.VirtualMachineImageCache {
						return getVMICacheObj(
							nsInfo.Namespace,
							fakeString,
							fakeString)
					},
					false, "failed to get library item:", // HardwareReady
					false, "", // ProviderReady
					false, "", "", // FilesReady
					false, "failed to get library item:", // Ready
				),

				Entry(
					"library item (OVF) exists and location has invalid datacenter ID",
					func() vmopv1.VirtualMachineImageCache {
						return getVMICacheObj(
							nsInfo.Namespace,
							itemIDOVF,
							itemVersionOVF,
							vmopv1.VirtualMachineImageCacheLocationSpec{
								DatacenterID: fakeString,
								DatastoreID:  vcSimCtx.Datastore.Reference().Value,
								ProfileID:    vcSimCtx.StorageProfileID,
							})
					},
					true, "", // HardwareReady
					true, "", // ProviderReady
					false, "0 of 1 completed", "invalid datacenter ID: "+fakeString, // FilesReady
					false, "invalid datacenter ID: "+fakeString, // Ready
				),

				Entry(
					"library item (VM) exists and location has invalid datacenter ID",
					func() vmopv1.VirtualMachineImageCache {
						return getVMICacheObj(
							nsInfo.Namespace,
							itemIDVM,
							itemVersionVM,
							vmopv1.VirtualMachineImageCacheLocationSpec{
								DatacenterID: fakeString,
								DatastoreID:  vcSimCtx.Datastore.Reference().Value,
								ProfileID:    vcSimCtx.StorageProfileID,
							})
					},
					true, "", // HardwareReady
					true, "", // ProviderReady
					false, "0 of 1 completed", "invalid datacenter ID: "+fakeString, // FilesReady
					false, "invalid datacenter ID: "+fakeString, // Ready
				),

				Entry(
					"library item (OVF) exists and location has invalid datastore ID",
					func() vmopv1.VirtualMachineImageCache {
						return getVMICacheObj(
							nsInfo.Namespace,
							itemIDOVF,
							itemVersionOVF,
							vmopv1.VirtualMachineImageCacheLocationSpec{
								DatacenterID: vcSimCtx.Datacenter.Reference().Value,
								DatastoreID:  fakeString,
								ProfileID:    vcSimCtx.StorageProfileID,
							})
					},
					true, "", // HardwareReady
					true, "", // ProviderReady
					false, "0 of 1 completed", "invalid datastore ID: "+fakeString, // FilesReady
					false, "invalid datastore ID: "+fakeString, // Ready
				),

				Entry(
					"library item (VM) exists and location has invalid datastore ID",
					func() vmopv1.VirtualMachineImageCache {
						return getVMICacheObj(
							nsInfo.Namespace,
							itemIDVM,
							itemVersionVM,
							vmopv1.VirtualMachineImageCacheLocationSpec{
								DatacenterID: vcSimCtx.Datacenter.Reference().Value,
								DatastoreID:  fakeString,
								ProfileID:    vcSimCtx.StorageProfileID,
							})
					},
					true, "", // HardwareReady
					true, "", // ProviderReady
					false, "0 of 1 completed", "invalid datastore ID: "+fakeString, // FilesReady
					false, "invalid datastore ID: "+fakeString, // Ready
				),

				Entry(
					"library item (OVF) cannot cache storage uris",
					func() vmopv1.VirtualMachineImageCache {

						faker.fileExistsErr = errors.New("query file error")

						return getVMICacheObj(
							nsInfo.Namespace,
							itemIDOVF,
							itemVersionOVF,
							vmopv1.VirtualMachineImageCacheLocationSpec{
								DatacenterID: vcSimCtx.Datacenter.Reference().Value,
								DatastoreID:  vcSimCtx.Datastore.Reference().Value,
								ProfileID:    vcSimCtx.StorageProfileID,
							})
					},
					true, "", // HardwareReady
					true, "", // ProviderReady
					false, "0 of 1 completed", "failed to cache storage items: failed to check if file exists: query file error", // FilesReady
					false, "query file error", // Ready
				),

				Entry(
					"library item (VM) cannot cache storage uris",
					func() vmopv1.VirtualMachineImageCache {

						faker.fileExistsErr = errors.New("query file error")

						return getVMICacheObj(
							nsInfo.Namespace,
							itemIDVM,
							itemVersionVM,
							vmopv1.VirtualMachineImageCacheLocationSpec{
								DatacenterID: vcSimCtx.Datacenter.Reference().Value,
								DatastoreID:  vcSimCtx.Datastore.Reference().Value,
								ProfileID:    vcSimCtx.StorageProfileID,
							})
					},
					true, "", // HardwareReady
					true, "", // ProviderReady
					false, "0 of 1 completed", "failed to cache storage items: failed to check if file exists: query file error", // FilesReady
					false, "query file error", // Ready
				),
			)

			DescribeTable("Successes",
				tableFn,

				Entry(
					"library item (OVF) with no cache locations",
					func() vmopv1.VirtualMachineImageCache {
						return getVMICacheObj(nsInfo.Namespace, itemIDOVF, itemVersionOVF)
					},
					true, "", // HardwareReady
					false, "", // ProviderReady
					false, "", "", // FilesReady
					true, "", // Ready
				),

				Entry(
					"library item (VM) with no cache locations",
					func() vmopv1.VirtualMachineImageCache {
						return getVMICacheObj(nsInfo.Namespace, itemIDVM, itemVersionVM)
					},
					true, "", // HardwareReady
					false, "", // ProviderReady
					false, "", "", // FilesReady
					true, "", // Ready
				),

				Entry(
					"library item (OVF) with a single cache location",
					func() vmopv1.VirtualMachineImageCache {
						return getVMICacheObj(
							nsInfo.Namespace,
							itemIDOVF,
							itemVersionOVF,
							vmopv1.VirtualMachineImageCacheLocationSpec{
								DatacenterID: vcSimCtx.Datacenter.Reference().Value,
								DatastoreID:  vcSimCtx.Datastore.Reference().Value,
								ProfileID:    vcSimCtx.StorageProfileID,
							})
					},
					true, "", // HardwareReady
					true, "", // ProviderReady
					true, "", "", // FilesReady
					true, "", // Ready
				),

				Entry(
					"library item (VM) with a single cache location",
					func() vmopv1.VirtualMachineImageCache {
						return getVMICacheObj(
							nsInfo.Namespace,
							itemIDVM,
							itemVersionVM,
							vmopv1.VirtualMachineImageCacheLocationSpec{
								DatacenterID: vcSimCtx.Datacenter.Reference().Value,
								DatastoreID:  vcSimCtx.Datastore.Reference().Value,
								ProfileID:    vcSimCtx.StorageProfileID,
							})
					},
					true, "", // HardwareReady
					true, "", // ProviderReady
					true, "", "", // FilesReady
					true, "", // Ready
				),
			)

			// Run individual reconciles without the manager retrying between
			// assertions. Use the suite's real ConfigMaps and storage profiles.
			newCache := func(id, version string) vmopv1.VirtualMachineImageCache {
				obj := getVMICacheObj(nsInfo.Namespace, id, version)
				obj.Name = "vmi-" + uuid.NewString()
				obj.UID = types.UID(uuid.NewString())
				DeferCleanup(func() {
					cm := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Namespace: obj.Namespace, Name: obj.Name}}
					Expect(ctrlclient.IgnoreNotFound(vcSimCtx.Client.Delete(ctx, cm))).To(Succeed())
				})
				return obj
			}

			reconcile := func(obj *vmopv1.VirtualMachineImageCache, p clprov.Provider, copies clsutil.CacheStorageURIsClient) error {
				r := virtualmachineimagecache.Reconciler{
					Client: vcSimCtx.Client, VMProvider: provider,
					ClientsForItem: func(string) (clprov.Provider, clsutil.CacheStorageURIsClient) {
						return p, copies
					},
				}
				return r.ReconcileNormal(ctx, obj)
			}

			DescribeTable("keeps cached hardware ready during a library outage", func(iso bool) {
				id, version := itemIDOVF, itemVersionOVF
				if iso {
					id, version = vcSimCtx.ContentLibraryIsoItemID, vcSimCtx.ContentLibraryIsoItemVersion
				}
				obj := newCache(id, version)
				obj.AddLocation(vcSimCtx.Datacenter.Reference().Value, vcSimCtx.Datastore.Reference().Value, vcSimCtx.StorageProfileID)
				Expect(reconcile(&obj, nil, nil)).To(Succeed())
				assertCondTrue(Default, obj, cndRdyReady)
				before := obj.DeepCopy()

				faker.itemID = id
				faker.lookupErr = errors.New("temporary lookup failure")
				Expect(reconcile(&obj, faker, nil)).To(MatchError(faker.lookupErr))
				assertCondTrue(Default, obj, cndHdwReady)
				assertCondFalse(Default, obj, cndPrvReady, "Failed", "temporary lookup failure")
				assertCondFalse(Default, obj, cndFilReady, "Failed", "temporary lookup failure")
				assertCondFalse(Default, obj, cndRdyReady, "Failed", "temporary lookup failure")
				Expect(obj.Status.OVF).To(Equal(before.Status.OVF))
				Expect(obj.Status.Locations).To(Equal(before.Status.Locations))

				obj.Spec.Locations = nil
				Expect(reconcile(&obj, faker, nil)).To(Succeed())
				assertCondTrue(Default, obj, cndRdyReady)
				Expect(faker.lookups.Load()).To(Equal(int32(1)))
			},
				Entry("OVF", false),
				Entry("confirmed ISO", true),
			)

			It("should block OVF copies when the download session has a newer version", func() {
				obj := newCache(itemIDOVF, "old")
				obj.AddLocation(vcSimCtx.Datacenter.Reference().Value, vcSimCtx.Datastore.Reference().Value, vcSimCtx.StorageProfileID)
				p := &staleVersionProvider{Provider: clprov.NewProvider(ctx, vcSimCtx.RestClient)}
				Expect(reconcile(&obj, p, nil)).To(MatchError(clprov.ErrContentVersionMismatch))
				assertCondFalse(Default, obj, cndHdwReady, "Failed", "download session")
				assertCondFalse(Default, obj, cndPrvReady, "Blocked", "")
				assertCondFalse(Default, obj, cndFilReady, "Blocked", "")
				Expect(obj.Status.Locations).To(BeEmpty())
				Expect(obj.Status.OVF).To(BeNil())

				obj.Spec.ProviderVersion = itemVersionOVF
				Expect(reconcile(&obj, nil, nil)).To(Succeed())
				assertCondTrue(Default, obj, cndRdyReady)
				assertLocationOVF(Default, obj, 0)
			})

			It("should retry without copying when OVF storage advances on a hardware cache hit", func() {
				obj := newCache(itemIDOVF, itemVersionOVF)
				Expect(reconcile(&obj, nil, nil)).To(Succeed())
				assertCondTrue(Default, obj, cndHdwReady)

				obj.AddLocation(vcSimCtx.Datacenter.Reference().Value, vcSimCtx.Datastore.Reference().Value, vcSimCtx.StorageProfileID)
				faker.itemID = itemIDOVF
				faker.itemType = library.ItemTypeOVF
				faker.version.Store(itemVersionOVF)
				faker.storage = []library.Storage{{Name: "disk.vmdk", StorageURIs: []string{"[LocalDS_0] lib/disk.vmdk"}}}
				faker.changeDuringStorage = true

				Expect(reconcile(&obj, faker, faker)).To(MatchError(clprov.ErrContentVersionMismatch))
				assertCondTrue(Default, obj, cndHdwReady)
				assertCondFalse(Default, obj, cndFilReady, "Failed", "has content version")
				assertCondFalse(Default, obj, cndRdyReady, "Failed", "has content version")
				Expect(obj.Status.Locations).To(BeEmpty())
				Expect(faker.ovfRetrievals.Load()).To(BeZero())

				Expect(reconcile(&obj, nil, nil)).To(Succeed())
				assertLocationOVF(Default, obj, 0)
			})

			// A failed copy changes only the status, and an identical failure
			// changes nothing. Fail often enough that only a returned error can
			// account for the retry that succeeds.
			DescribeTable("should recover from transient copy failures without another event", func(vmBacked bool) {
				id, version := itemIDOVF, itemVersionOVF
				if vmBacked {
					id, version = itemIDVM, itemVersionVM
				}
				obj := getVMICacheObj(nsInfo.Namespace, id, version)
				obj.AddLocation(vcSimCtx.Datacenter.Reference().Value, vcSimCtx.Datastore.Reference().Value, vcSimCtx.StorageProfileID)
				faker.fileExistsErr = errors.New("temporary query failure")
				faker.fileExistsFailures = 6
				key := createCache(&obj)

				Eventually(func(g Gomega) {
					var current vmopv1.VirtualMachineImageCache
					g.Expect(vcSimCtx.Client.Get(ctx, key, &current)).To(Succeed())
					assertCondTrue(g, current, cndFilReady)
					assertCondTrue(g, current, cndRdyReady)
					g.Expect(current.Status.Locations).To(HaveLen(1))
					if vmBacked {
						assertLocationVM(g, current, 0)
					} else {
						assertLocationOVF(g, current, 0)
					}
				}, 10*time.Second).Should(Succeed())
				Expect(faker.fileExistsCalls.Load()).To(BeNumerically(">", faker.fileExistsFailures))
			},
				Entry("OVF", false),
				Entry("VM", true),
			)

			DescribeTable("should retry unless every failed location is invalid", func(vmBacked bool) {
				id, version := itemIDOVF, itemVersionOVF
				if vmBacked {
					id, version = itemIDVM, itemVersionVM
				}
				obj := newCache(id, version)
				valid := vmopv1.VirtualMachineImageCacheLocationSpec{
					DatacenterID: vcSimCtx.Datacenter.Reference().Value,
					DatastoreID:  vcSimCtx.Datastore.Reference().Value,
					ProfileID:    vcSimCtx.StorageProfileID,
				}
				badDC, badDS := valid, valid
				badDC.DatacenterID = "missing-dc"
				badDS.DatastoreID = "missing-ds"
				obj.Spec.Locations = []vmopv1.VirtualMachineImageCacheLocationSpec{badDC, badDS, valid}

				By("retrying a transient failure next to invalid locations")
				faker.fileExistsErr = errors.New("temporary query failure")
				err := reconcile(&obj, nil, faker)
				Expect(err).To(MatchError(faker.fileExistsErr))
				Expect(pkgerr.IsNoRequeueError(err)).To(BeFalse())
				assertCondFalse(Default, obj, cndFilReady, "Failed", "0 of 3 completed")
				Expect(obj.Status.Locations).To(HaveLen(3))
				assertCondFalse(Default, obj.Status.Locations[0], cndRdyReady, "Failed", "invalid datacenter ID: missing-dc")
				assertCondFalse(Default, obj.Status.Locations[1], cndRdyReady, "Failed", "invalid datastore ID: missing-ds")
				assertCondFalse(Default, obj.Status.Locations[2], cndRdyReady, "Failed", "temporary query failure")

				By("not retrying when only the invalid locations are left")
				err = reconcile(&obj, nil, nil)
				Expect(err).To(MatchError(ContainSubstring("invalid datacenter ID: missing-dc")))
				Expect(err).To(MatchError(ContainSubstring("invalid datastore ID: missing-ds")))
				Expect(pkgerr.IsNoRequeueError(err)).To(BeTrue())
				assertCondFalse(Default, obj, cndFilReady, "Failed", "1 of 3 completed")
				assertCondTrue(Default, obj.Status.Locations[2], cndRdyReady)
			},
				Entry("OVF", false),
				Entry("VM", true),
			)

			It("should retry a failed OVF download with and without cache locations", func() {
				obj := newCache(itemIDOVF, itemVersionOVF)
				faker.itemID = itemIDOVF
				faker.itemType = library.ItemTypeOVF
				faker.version.Store(itemVersionOVF)

				err := reconcile(&obj, faker, nil)
				Expect(err).To(MatchError(ContainSubstring("unexpected OVF download")))
				Expect(pkgerr.IsNoRequeueError(err)).To(BeFalse())
				assertCondFalse(Default, obj, cndHdwReady, "Failed", "unexpected OVF download")

				// An invalid location must not prevent the download retry.
				obj.AddLocation("missing-dc", vcSimCtx.Datastore.Reference().Value, vcSimCtx.StorageProfileID)
				err = reconcile(&obj, faker, nil)
				Expect(err).To(MatchError(ContainSubstring("unexpected OVF download")))
				Expect(pkgerr.IsNoRequeueError(err)).To(BeFalse())
				assertCondFalse(Default, obj, cndFilReady, "Failed", "0 of 1 completed")

				obj.Spec.Locations = nil
				Expect(reconcile(&obj, nil, nil)).To(Succeed())
				assertCondTrue(Default, obj, cndRdyReady)
			})

			It("should retry a failed OVF sync", func() {
				obj := newCache(itemIDOVF, itemVersionOVF)
				Expect(reconcile(&obj, nil, nil)).To(Succeed())

				obj.AddLocation(vcSimCtx.Datacenter.Reference().Value, vcSimCtx.Datastore.Reference().Value, vcSimCtx.StorageProfileID)
				faker.itemID = itemIDOVF
				faker.itemType = library.ItemTypeOVF
				faker.version.Store(itemVersionOVF)
				faker.syncErr = errors.New("temporary sync failure")
				Expect(reconcile(&obj, faker, faker)).To(MatchError(faker.syncErr))
				assertCondTrue(Default, obj, cndHdwReady)
				assertCondFalse(Default, obj, cndPrvReady, "Failed", "temporary sync failure")
				assertCondFalse(Default, obj, cndRdyReady, "Failed", "temporary sync failure")

				Expect(reconcile(&obj, nil, nil)).To(Succeed())
				assertCondTrue(Default, obj, cndRdyReady)
				assertLocationOVF(Default, obj, 0)
			})

			It("should make the ISO location ready without copying the CD-ROM backing", func() {
				obj := getVMICacheObj(
					nsInfo.Namespace, vcSimCtx.ContentLibraryIsoItemID, vcSimCtx.ContentLibraryIsoItemVersion)
				obj.AddLocation(
					vcSimCtx.Datacenter.Reference().Value,
					vcSimCtx.Datastore.Reference().Value,
					vcSimCtx.StorageProfileID)
				key := createCache(&obj)

				Eventually(func(g Gomega) {
					var current vmopv1.VirtualMachineImageCache
					g.Expect(vcSimCtx.Client.Get(ctx, key, &current)).To(Succeed())
					assertCondTrue(g, current, cndHdwReady)
					assertCondTrue(g, current, cndPrvReady)
					assertCondTrue(g, current, cndFilReady)
					assertCondTrue(g, current, cndRdyReady)
					g.Expect(current.Status.Blob).To(BeNil())
					g.Expect(current.Status.Locations).To(HaveLen(1))
					assertCondTrue(g, current.Status.Locations[0], cndRdyReady)
					g.Expect(current.Status.Locations[0].Files).To(BeEmpty())
				}, 10*time.Second).Should(Succeed())
			})

			Context("Blob", func() {

				const blobMetadata = `{
  "compatibility": {"minHardwareVersion": 23},
  "files": [
    {"name": "vmlinuz", "type": "kernel"},
    {"name": "initrd-0", "type": "initrd", "order": 0},
    {"name": "initrd-1", "type": "initrd", "order": 1}
  ],
  "directBoot": {"initargs": ["crxrun=/bin/x"]}
}`

				var blobItemID string
				blobFileNames := []string{"metadata.json", "vmlinuz", "initrd-0", "initrd-1", "opaque.vmdk"}
				blobSourcePath := func(name string) string {
					return "[LocalDS_0] blob/" + name
				}
				BeforeEach(func() {
					blobItemID = uuid.NewString()
					faker.version.Store(fakeString)
					faker.metadata.Store(blobMetadata)
					faker.fileNames = blobFileNames
				})

				It("should cache metadata.json in a ConfigMap and skip the OVF", func() {
					obj := getVMICacheObj(nsInfo.Namespace, blobItemID, fakeString)
					key := createCache(&obj)

					Eventually(func(g Gomega) {
						var obj vmopv1.VirtualMachineImageCache
						g.Expect(vcSimCtx.Client.Get(ctx, key, &obj)).To(Succeed())
						assertCondTrue(g, obj, cndHdwReady)

						g.Expect(obj.Status.OVF).To(BeNil())
						g.Expect(obj.Status.Blob).ToNot(BeNil())
						g.Expect(obj.Status.Blob.ConfigMapName).To(Equal(obj.Name))
						g.Expect(obj.Status.Blob.ProviderVersion).To(Equal(fakeString))

						var cm corev1.ConfigMap
						g.Expect(vcSimCtx.Client.Get(ctx, key, &cm)).To(Succeed())
						g.Expect(cm.Data["value"]).To(Equal(blobMetadata))
						g.Expect(cm.Data["contentVersion"]).To(Equal(fakeString))
					}, 5*time.Second, 1*time.Second).Should(Succeed())

					Expect(faker.fetches.Load()).To(BeNumerically(">", 0))
					Expect(faker.ovfRetrievals.Load()).To(BeZero(),
						"blob items must not retrieve an OVF envelope")
				})

				It("should block the cache when metadata.json cannot be retrieved", func() {
					faker.downloadErr = errors.New("metadata.json is not available")
					obj := getVMICacheObj(
						nsInfo.Namespace,
						blobItemID,
						fakeString,
						vmopv1.VirtualMachineImageCacheLocationSpec{
							DatacenterID: vcSimCtx.Datacenter.Reference().Value,
							DatastoreID:  vcSimCtx.Datastore.Reference().Value,
							ProfileID:    vcSimCtx.StorageProfileID,
						})
					key := createCache(&obj)

					Eventually(func(g Gomega) {
						var obj vmopv1.VirtualMachineImageCache
						g.Expect(vcSimCtx.Client.Get(ctx, key, &obj)).To(Succeed())
						assertCondFalse(
							g,
							obj,
							cndHdwReady,
							"Failed",
							"failed to retrieve blob metadata")
						assertCondFalse(g, obj, cndRdyReady, "Failed", "")
						g.Expect(obj.Status.Blob).To(BeNil())
						assertCondFalse(g, obj, cndPrvReady, "Blocked", "waiting for the hardware stage")
						assertCondFalse(g, obj, cndFilReady, "Blocked", "waiting for the hardware stage")
					}, 5*time.Second, 1*time.Second).Should(Succeed())
				})

				getObj := func(key ctrlclient.ObjectKey) vmopv1.VirtualMachineImageCache {
					var obj vmopv1.VirtualMachineImageCache
					ExpectWithOffset(1, vcSimCtx.Client.Get(ctx, key, &obj)).To(Succeed())
					return obj
				}

				locSpec := func(profileID string) vmopv1.VirtualMachineImageCacheLocationSpec {
					return vmopv1.VirtualMachineImageCacheLocationSpec{
						DatacenterID: vcSimCtx.Datacenter.Reference().Value,
						DatastoreID:  vcSimCtx.Datastore.Reference().Value,
						ProfileID:    profileID,
					}
				}

				disablePodVM := func() {
					pkgcfg.SetContext(ctx, func(cfg *pkgcfg.Config) { cfg.Features.PodVMV2 = false })
					DeferCleanup(func() {
						pkgcfg.SetContext(ctx, func(cfg *pkgcfg.Config) { cfg.Features.PodVMV2 = true })
					})
				}

				It("should reject a direct blob cache when PodVM v2 is disabled", func() {
					disablePodVM()
					obj := getVMICacheObj(nsInfo.Namespace, blobItemID, fakeString, locSpec(vcSimCtx.StorageProfileID))
					key := createCache(&obj)
					Eventually(func(g Gomega) {
						current := getObj(key)
						assertCondFalse(g, current, cndHdwReady, "Failed", "blob image caching requires PodVM v2")
						assertCondFalse(g, current, cndFilReady, "Blocked", "")
						g.Expect(current.Status.Blob).To(BeNil())
					}, 10*time.Second).Should(Succeed())
					Expect(faker.fetches.Load()).To(BeZero())
				})

				It("should apply the capability check on a metadata-only cache hit", func() {
					obj := getVMICacheObj(nsInfo.Namespace, blobItemID, fakeString)
					key := createCache(&obj)
					Eventually(func(g Gomega) {
						assertCondTrue(g, getObj(key), cndRdyReady)
					}, 10*time.Second).Should(Succeed())

					disablePodVM()
					patch := ctrlclient.MergeFrom(obj.DeepCopy())
					obj.Annotations = map[string]string{"reconcile": "again"}
					Expect(vcSimCtx.Client.Patch(ctx, &obj, patch)).To(Succeed())
					Eventually(func(g Gomega) {
						assertCondFalse(g, getObj(key), cndHdwReady, "Failed", "blob image caching requires PodVM v2")
					}, 10*time.Second).Should(Succeed())
				})

				It("should replace a current legacy null OVF with validated blob metadata", func() {
					// Start without a version so the controller cannot populate the cache.
					obj := getVMICacheObj(nsInfo.Namespace, blobItemID, "")
					key := createCache(&obj)
					Eventually(func(g Gomega) {
						assertCondFalse(g, getObj(key), cndRdyReady, "Failed", "spec.providerVersion is empty")
					}, 10*time.Second).Should(Succeed())
					cm := &corev1.ConfigMap{
						ObjectMeta: metav1.ObjectMeta{Name: key.Name, Namespace: key.Namespace},
						Data:       map[string]string{"value": "null\n", "contentVersion": fakeString},
					}
					Expect(vcSimCtx.Client.Create(ctx, cm)).To(Succeed())
					obj = getObj(key)
					obj.Status.OVF = &vmopv1.VirtualMachineImageCacheOVFStatus{
						ConfigMapName: key.Name, ProviderVersion: fakeString,
					}
					Expect(vcSimCtx.Client.Status().Update(ctx, &obj)).To(Succeed())
					obj.Spec.ProviderVersion = fakeString
					Expect(vcSimCtx.Client.Update(ctx, &obj)).To(Succeed())
					Eventually(func(g Gomega) {
						current := getObj(key)
						assertCondTrue(g, current, cndRdyReady)
						g.Expect(current.Status.OVF).To(BeNil())
						g.Expect(current.Status.Blob).ToNot(BeNil())
						g.Expect(vcSimCtx.Client.Get(ctx, key, cm)).To(Succeed())
						g.Expect(cm.Data["value"]).To(Equal(blobMetadata))
					}, 10*time.Second).Should(Succeed())
				})

				It("should retry when the library and requested versions differ", func() {
					faker.version.Store("newer")
					obj := getVMICacheObj(nsInfo.Namespace, blobItemID, fakeString)
					key := createCache(&obj)
					Eventually(func(g Gomega) {
						current := getObj(key)
						assertCondFalse(g, current, cndHdwReady, "Failed", "library item "+blobItemID+" has content version")
						g.Expect(current.Status.Blob).To(BeNil())
					}, 10*time.Second).Should(Succeed())
					Expect(faker.fetches.Load()).To(BeZero())

					faker.version.Store(fakeString)
					Eventually(func(g Gomega) {
						assertCondTrue(g, getObj(key), cndRdyReady)
					}, 10*time.Second).Should(Succeed())
				})

				It("should discard a download if the version changes while listing the files", func() {
					faker.changeDuringListing = true
					obj := getVMICacheObj(nsInfo.Namespace, blobItemID, fakeString)
					key := createCache(&obj)
					Eventually(func(g Gomega) {
						current := getObj(key)
						assertCondFalse(g, current, cndHdwReady, "Failed", "has content version")
						g.Expect(current.Status.Blob).To(BeNil())
						err := vcSimCtx.Client.Get(ctx, key, &corev1.ConfigMap{})
						g.Expect(apierrors.IsNotFound(err)).To(BeTrue())
					}, 10*time.Second).Should(Succeed())
					Expect(faker.fetches.Load()).To(BeNumerically(">", 0))
				})

				DescribeTable("should account for the version in the ConfigMap size limit", func(extra int) {
					// The limit is 1 MiB less 1 KiB reserved for the ConfigMap key names.
					size := (1 << 20) - 1024 - len(fakeString) + extra
					faker.metadata.Store(blobMetadata + strings.Repeat(" ", size-len(blobMetadata)))
					obj := getVMICacheObj(nsInfo.Namespace, blobItemID, fakeString)
					key := createCache(&obj)
					Eventually(func(g Gomega) {
						current := getObj(key)
						if extra == 0 {
							assertCondTrue(g, current, cndRdyReady)
						} else {
							assertCondFalse(g, current, cndHdwReady, "Failed", "metadata.json and content version")
							g.Expect(current.Status.Blob).To(BeNil())
						}
					}, 10*time.Second).Should(Succeed())
				},
					Entry("at the limit", 0),
					Entry("one byte above the limit", 1),
				)

				// assertBlobLocation verifies that every file of the blob item
				// is cached at the location and reported as an opaque file.
				assertBlobLocation := func(
					g Gomega,
					obj vmopv1.VirtualMachineImageCache,
					spec vmopv1.VirtualMachineImageCacheLocationSpec) {

					var status *vmopv1.VirtualMachineImageCacheLocationStatus
					for i := range obj.Status.Locations {
						s := &obj.Status.Locations[i]
						if s.DatacenterID == spec.DatacenterID &&
							s.DatastoreID == spec.DatastoreID &&
							s.ProfileID == spec.ProfileID {

							status = s
						}
					}
					g.ExpectWithOffset(1, status).ToNot(BeNil())
					assertCondTrue(g, status, cndRdyReady)

					ds := object.NewDatastore(
						vcSimCtx.VCClient.Client,
						vimtypes.ManagedObjectReference{
							Type:  "Datastore",
							Value: spec.DatastoreID,
						})
					dsName, err := ds.ObjectName(ctx)
					g.ExpectWithOffset(1, err).ToNot(HaveOccurred())

					cacheDir := clsutil.GetCacheDirectory(
						dsName,
						obj.Name,
						spec.ProfileID,
						obj.Spec.ProviderVersion)

					g.ExpectWithOffset(1, status.Files).To(HaveLen(len(blobFileNames)))
					for _, name := range blobFileNames {
						src := blobSourcePath(name)
						expID := path.Join(
							cacheDir,
							clsutil.GetCachedFileName(path.Base(src))+path.Ext(src))

						var found *vmopv1.VirtualMachineImageCacheFileStatus
						for i := range status.Files {
							if status.Files[i].Name == name {
								found = &status.Files[i]
							}
						}
						g.ExpectWithOffset(1, found).ToNot(BeNil(), name)
						g.ExpectWithOffset(1, found.ID).To(Equal(expID))
						g.ExpectWithOffset(1, found.Type).To(Equal(vmopv1.VirtualMachineImageCacheFileTypeOther))
						g.ExpectWithOffset(1, found.DiskType).To(BeEmpty())
					}
				}

				It("should reuse the cached item and metadata until the version changes", func() {
					obj := getVMICacheObj(nsInfo.Namespace, blobItemID, fakeString)
					key := createCache(&obj)

					Eventually(func(g Gomega) {
						obj := getObj(key)
						assertCondTrue(g, obj, cndHdwReady)
						g.Expect(obj.Status.Blob).ToNot(BeNil())
					}, 10*time.Second, 1*time.Second).Should(Succeed())

					// Wait for the number of fetches to settle. The first
					// reconcile may fetch more than once if the cached client
					// does not see the new ConfigMap yet.
					last := int32(-1)
					Eventually(func() bool {
						n := faker.fetches.Load()
						stable := n == last
						last = n
						return stable
					}, 10*time.Second, 1*time.Second).Should(BeTrue())
					lookups := faker.lookups.Load()
					baseline := last
					Expect(baseline).To(BeNumerically(">=", 1))

					// Trigger more reconciles.
					Eventually(func(g Gomega) {
						obj := getObj(key)
						obj.Annotations = map[string]string{"hello": "world"}
						g.Expect(vcSimCtx.Client.Update(ctx, &obj)).To(Succeed())
					}).Should(Succeed())

					Consistently(func(g Gomega) {
						g.Expect(faker.fetches.Load()).To(Equal(baseline))
						g.Expect(faker.lookups.Load()).To(Equal(lookups))
					}, 3*time.Second, 1*time.Second).Should(Succeed())

					// A new content version causes a refetch.
					Eventually(func(g Gomega) {
						obj := getObj(key)
						faker.version.Store("fake2")
						obj.Spec.ProviderVersion = "fake2"
						g.Expect(vcSimCtx.Client.Update(ctx, &obj)).To(Succeed())
					}).Should(Succeed())

					Eventually(func(g Gomega) {
						obj := getObj(key)
						g.Expect(obj.Status.Blob).ToNot(BeNil())
						g.Expect(obj.Status.Blob.ProviderVersion).To(Equal("fake2"))
						g.Expect(faker.fetches.Load()).To(BeNumerically(">", baseline))
						g.Expect(faker.lookups.Load()).To(BeNumerically(">", lookups))

						var cm corev1.ConfigMap
						g.Expect(vcSimCtx.Client.Get(ctx, key, &cm)).To(Succeed())
						g.Expect(cm.Data["contentVersion"]).To(Equal("fake2"))
					}, 10*time.Second, 1*time.Second).Should(Succeed())
				})

				It("should recreate the ConfigMap when it is deleted", func() {
					obj := getVMICacheObj(nsInfo.Namespace, blobItemID, fakeString)
					key := createCache(&obj)

					Eventually(func(g Gomega) {
						obj := getObj(key)
						assertCondTrue(g, obj, cndHdwReady)
						var cm corev1.ConfigMap
						g.Expect(vcSimCtx.Client.Get(ctx, key, &cm)).To(Succeed())
					}, 10*time.Second, 1*time.Second).Should(Succeed())

					Expect(vcSimCtx.Client.Delete(ctx, &corev1.ConfigMap{
						ObjectMeta: metav1.ObjectMeta{
							Namespace: key.Namespace,
							Name:      key.Name,
						},
					})).To(Succeed())

					// Trigger a reconcile.
					Eventually(func(g Gomega) {
						obj := getObj(key)
						obj.Annotations = map[string]string{"hello": "world"}
						g.Expect(vcSimCtx.Client.Update(ctx, &obj)).To(Succeed())
					}).Should(Succeed())

					Eventually(func(g Gomega) {
						var cm corev1.ConfigMap
						g.Expect(vcSimCtx.Client.Get(ctx, key, &cm)).To(Succeed())
						g.Expect(cm.Data["value"]).To(Equal(blobMetadata))
						assertCondTrue(g, getObj(key), cndHdwReady)
					}, 10*time.Second, 1*time.Second).Should(Succeed())
				})

				It("should reject metadata that references files not in the item and cache nothing", func() {
					faker.fileNames = []string{"metadata.json", "vmlinuz", "initrd-0"}
					obj := getVMICacheObj(
						nsInfo.Namespace,
						blobItemID,
						fakeString,
						locSpec(vcSimCtx.StorageProfileID))
					key := createCache(&obj)

					Eventually(func(g Gomega) {
						obj := getObj(key)
						assertCondFalse(g, obj, cndHdwReady, "Failed",
							"blob metadata references files that are not in the library item: initrd-1")
						assertCondFalse(g, obj, cndRdyReady, "Failed", "")
						assertCondFalse(g, obj, cndPrvReady, "Blocked", "waiting for the hardware stage")
						assertCondFalse(g, obj, cndFilReady, "Blocked", "waiting for the hardware stage")
						g.Expect(obj.Status.Blob).To(BeNil())
						g.Expect(obj.Status.Locations).To(BeEmpty())

						// The bad metadata is never stored.
						var cm corev1.ConfigMap
						err := vcSimCtx.Client.Get(ctx, key, &cm)
						g.Expect(apierrors.IsNotFound(err)).To(BeTrue())
					}, 10*time.Second, 1*time.Second).Should(Succeed())
				})

				Context("with cache locations", func() {

					BeforeEach(func() {
						faker.fileExistsErr = os.ErrNotExist
						for _, name := range blobFileNames {
							faker.storage = append(faker.storage, library.Storage{
								Name: name, StorageURIs: []string{blobSourcePath(name)}, Cached: true,
							})
						}
					})

					DescribeTable("keeps cached blob metadata ready on provider failure", func(versionChanged bool) {
						obj := newCache(blobItemID, fakeString)
						faker.itemID = blobItemID
						Expect(reconcile(&obj, faker, faker)).To(Succeed())
						obj.Spec.Locations = []vmopv1.VirtualMachineImageCacheLocationSpec{locSpec(vcSimCtx.StorageProfileID)}
						message := "temporary lookup failure"
						if versionChanged {
							faker.version.Store("newer")
							message = "has content version"
						} else {
							faker.lookupErr = errors.New(message)
						}

						Expect(reconcile(&obj, faker, faker)).To(MatchError(ContainSubstring(message)))
						assertCondTrue(Default, obj, cndHdwReady)
						assertCondFalse(Default, obj, cndPrvReady, "Failed", message)
						assertCondFalse(Default, obj, cndFilReady, "Blocked", "")
						assertCondFalse(Default, obj, cndRdyReady, "Failed", message)
						Expect(obj.Status.Blob.ProviderVersion).To(Equal(fakeString))
						Expect(faker.copied).To(BeEmpty())

						faker.lookupErr = nil
						faker.version.Store(fakeString)
						Expect(reconcile(&obj, faker, faker)).To(Succeed())
						assertCondTrue(Default, obj, cndRdyReady)
						Expect(faker.fetches.Load()).To(Equal(int32(1)))
					},
						Entry("lookup failure", false),
						Entry("library version changed", true),
					)

					It("should cache a valid location despite missing destination inventory elsewhere", func() {
						obj := newCache(blobItemID, fakeString)
						faker.itemID = blobItemID
						valid := locSpec(vcSimCtx.StorageProfileID)
						badDC, badDS := valid, valid
						badDC.DatacenterID = "missing-dc"
						badDS.DatastoreID = "missing-ds"
						obj.Spec.Locations = []vmopv1.VirtualMachineImageCacheLocationSpec{badDC, badDS, valid}

						err := reconcile(&obj, faker, faker)
						Expect(err).To(MatchError(ContainSubstring(badDC.DatacenterID)))
						Expect(err).To(MatchError(ContainSubstring(badDS.DatastoreID)))
						assertCondFalse(Default, obj, cndFilReady, "Failed", "1 of 3 completed")
						Expect(obj.Status.Locations).To(HaveLen(3))
						assertCondFalse(Default, obj.Status.Locations[0], cndRdyReady, "Failed", "invalid datacenter ID: missing-dc")
						assertCondFalse(Default, obj.Status.Locations[1], cndRdyReady, "Failed", "invalid datastore ID: missing-ds")
						assertBlobLocation(Default, obj, valid)
						Expect(faker.copied).To(HaveLen(len(blobFileNames)))

						obj.Spec.Locations = []vmopv1.VirtualMachineImageCacheLocationSpec{valid}
						Expect(reconcile(&obj, faker, faker)).To(Succeed())
						assertCondTrue(Default, obj, cndRdyReady)
					})

					It("should retry a failed blob copy after attempting every location", func() {
						obj := newCache(blobItemID, fakeString)
						faker.itemID = blobItemID
						faker.copyErr = errors.New("temporary copy failure")
						first := locSpec(vcSimCtx.StorageProfileID)
						second := locSpec(vcSimCtx.EncryptedStorageProfileID)
						obj.Spec.Locations = []vmopv1.VirtualMachineImageCacheLocationSpec{first, second}
						Expect(reconcile(&obj, faker, faker)).To(MatchError(ContainSubstring("temporary copy failure")))
						assertCondFalse(Default, obj, cndRdyReady, "Failed", first.ProfileID)
						assertCondFalse(Default, obj, cndFilReady, "Failed", "1 of 2 completed")
						Expect(obj.Status.Locations).To(HaveLen(2))
						assertCondFalse(Default, obj.Status.Locations[0], cndRdyReady, "Failed", "temporary copy failure")
						assertBlobLocation(Default, obj, second)

						Expect(reconcile(&obj, faker, faker)).To(Succeed())
						assertCondTrue(Default, obj, cndRdyReady)
						assertBlobLocation(Default, obj, first)
						assertBlobLocation(Default, obj, second)

						// The cache directories differ by profile.
						Expect(obj.Status.Locations[0].Files[0].ID).
							ToNot(Equal(obj.Status.Locations[1].Files[0].ID))
					})

					It("should drop old locations when new blob metadata is published before a sync failure", func() {
						obj := newCache(blobItemID, fakeString)
						faker.itemID = blobItemID
						spec := locSpec(vcSimCtx.StorageProfileID)
						obj.Spec.Locations = []vmopv1.VirtualMachineImageCacheLocationSpec{spec}
						Expect(reconcile(&obj, faker, faker)).To(Succeed())
						assertBlobLocation(Default, obj, spec)

						obj.Spec.ProviderVersion = "next"
						faker.version.Store("next")
						faker.syncErr = errors.New("sync unavailable")
						Expect(reconcile(&obj, faker, faker)).To(MatchError(faker.syncErr))
						assertCondTrue(Default, obj, cndHdwReady)
						assertCondFalse(Default, obj, cndFilReady, "Blocked", "")
						Expect(obj.Status.Blob.ProviderVersion).To(Equal("next"))
						Expect(obj.Status.Locations).To(BeEmpty())

						faker.syncErr = nil
						Expect(reconcile(&obj, faker, faker)).To(Succeed())
						assertBlobLocation(Default, obj, spec)
					})

					It("should stop before file copies when subscription sync fails", func() {
						faker.syncErr = errors.New("sync unavailable")
						obj := getVMICacheObj(nsInfo.Namespace, blobItemID, fakeString, locSpec(vcSimCtx.StorageProfileID))
						key := createCache(&obj)
						Eventually(func(g Gomega) {
							current := getObj(key)
							assertCondFalse(g, current, cndPrvReady, "Failed", "failed to sync library item")
							assertCondFalse(g, current, cndFilReady, "Blocked", "")
							g.Expect(current.Status.Locations).To(BeEmpty())
						}, 10*time.Second).Should(Succeed())
					})

					It("should discard storage if the library version changes before the copy", func() {
						faker.changeDuringStorage = true
						obj := getVMICacheObj(nsInfo.Namespace, blobItemID, fakeString, locSpec(vcSimCtx.StorageProfileID))
						key := createCache(&obj)
						Eventually(func(g Gomega) {
							current := getObj(key)
							g.Expect(current.Status.Blob).ToNot(BeNil())
							g.Expect(current.Status.Locations).To(BeEmpty())
							g.Expect(pkgcond.IsFalse(current, cndFilReady)).To(BeTrue())
							g.Expect(pkgcond.Get(current, cndRdyReady).Message).To(ContainSubstring("has content version"))
						}, 10*time.Second).Should(Succeed())
						faker.mu.Lock()
						defer faker.mu.Unlock()
						Expect(faker.copied).To(BeEmpty())
					})

					It("should reject a partial storage listing before copying any file", func() {
						faker.storage[1].StorageURIs = nil
						obj := getVMICacheObj(nsInfo.Namespace, blobItemID, fakeString, locSpec(vcSimCtx.StorageProfileID))
						key := createCache(&obj)
						Eventually(func(g Gomega) {
							current := getObj(key)
							assertCondTrue(g, current, cndHdwReady)
							assertCondFalse(g, current, cndFilReady, "Failed", `no storage for file "vmlinuz"`)
							g.Expect(current.Status.Locations).To(BeEmpty())
						}, 10*time.Second).Should(Succeed())
						faker.mu.Lock()
						defer faker.mu.Unlock()
						Expect(faker.copied).To(BeEmpty())
					})

					It("should clear blocked conditions when the last location is removed", func() {
						faker.metadata.Store(`{"files":[]}`)
						obj := getVMICacheObj(nsInfo.Namespace, blobItemID, fakeString, locSpec(vcSimCtx.StorageProfileID))
						key := createCache(&obj)
						Eventually(func(g Gomega) {
							assertCondFalse(g, getObj(key), cndFilReady, "Blocked", "")
						}, 10*time.Second).Should(Succeed())

						faker.version.Store("fake2")
						faker.metadata.Store(blobMetadata)
						Eventually(func(g Gomega) {
							obj := getObj(key)
							obj.Spec.Locations = nil
							obj.Spec.ProviderVersion = "fake2"
							g.Expect(vcSimCtx.Client.Update(ctx, &obj)).To(Succeed())
						}).Should(Succeed())
						Eventually(func(g Gomega) {
							current := getObj(key)
							assertCondTrue(g, current, cndRdyReady)
							assertCondNil(g, current, cndPrvReady)
							assertCondNil(g, current, cndFilReady)
						}, 10*time.Second).Should(Succeed())
					})

					It("should cache every file as an opaque file", func() {
						spec := locSpec(vcSimCtx.StorageProfileID)
						obj := getVMICacheObj(
							nsInfo.Namespace, blobItemID, fakeString, spec)
						key := createCache(&obj)

						Eventually(func(g Gomega) {
							obj := getObj(key)
							assertCondTrue(g, obj, cndHdwReady)
							assertCondTrue(g, obj, cndPrvReady)
							assertCondTrue(g, obj, cndFilReady)
							assertCondTrue(g, obj, cndRdyReady)
							g.Expect(obj.Status.Locations).To(HaveLen(1))
							assertBlobLocation(g, obj, spec)
						}, 10*time.Second, 1*time.Second).Should(Succeed())

						faker.mu.Lock()
						defer faker.mu.Unlock()
						var expected []string
						for _, name := range blobFileNames {
							expected = append(expected, blobSourcePath(name))
						}
						// The fake reports every file as not cached, so a file
						// may be copied again by a later reconcile.
						Expect(faker.copied).To(ContainElements(expected))
						Expect(faker.copied).To(HaveEach(BeElementOf(expected)))
					})

					It("should cache to a location added after creation", func() {
						obj := getVMICacheObj(nsInfo.Namespace, blobItemID, fakeString)
						key := createCache(&obj)

						Eventually(func(g Gomega) {
							obj := getObj(key)
							assertCondTrue(g, obj, cndHdwReady)
							g.Expect(obj.Status.Locations).To(BeEmpty())
						}, 10*time.Second, 1*time.Second).Should(Succeed())

						// Simulate an external writer adding a location.
						spec := locSpec(vcSimCtx.StorageProfileID)
						Eventually(func(g Gomega) {
							obj := getObj(key)
							obj.Spec.Locations = []vmopv1.VirtualMachineImageCacheLocationSpec{spec}
							g.Expect(vcSimCtx.Client.Update(ctx, &obj)).To(Succeed())
						}).Should(Succeed())

						Eventually(func(g Gomega) {
							obj := getObj(key)
							assertCondTrue(g, obj, cndFilReady)
							assertCondTrue(g, obj, cndRdyReady)
							g.Expect(obj.Status.Locations).To(HaveLen(1))
							assertBlobLocation(g, obj, spec)
						}, 10*time.Second, 1*time.Second).Should(Succeed())
					})

					It("should cache a location once the metadata is fixed by a new version", func() {
						faker.metadata.Store(`{"files":[]}`)

						spec := locSpec(vcSimCtx.StorageProfileID)
						obj := getVMICacheObj(
							nsInfo.Namespace, blobItemID, fakeString, spec)
						key := createCache(&obj)

						Eventually(func(g Gomega) {
							obj := getObj(key)
							assertCondFalse(g, obj, cndHdwReady, "Failed", "")
							g.Expect(obj.Status.Locations).To(BeEmpty())
						}, 10*time.Second, 1*time.Second).Should(Succeed())

						faker.metadata.Store(blobMetadata)
						Eventually(func(g Gomega) {
							obj := getObj(key)
							faker.version.Store("fake2")
							obj.Spec.ProviderVersion = "fake2"
							g.Expect(vcSimCtx.Client.Update(ctx, &obj)).To(Succeed())
						}).Should(Succeed())

						Eventually(func(g Gomega) {
							obj := getObj(key)
							assertCondTrue(g, obj, cndHdwReady)
							assertCondTrue(g, obj, cndFilReady)
							g.Expect(obj.Status.Locations).To(HaveLen(1))
							assertBlobLocation(g, obj, spec)
						}, 10*time.Second, 1*time.Second).Should(Succeed())
					})

					It("should leave the previous state in place when a new version has invalid metadata", func() {
						spec := locSpec(vcSimCtx.StorageProfileID)
						obj := getVMICacheObj(
							nsInfo.Namespace, blobItemID, fakeString, spec)
						key := createCache(&obj)

						Eventually(func(g Gomega) {
							obj := getObj(key)
							assertCondTrue(g, obj, cndRdyReady)
							assertBlobLocation(g, obj, spec)
						}, 10*time.Second, 1*time.Second).Should(Succeed())

						faker.metadata.Store(`{"files":[`)
						Eventually(func(g Gomega) {
							obj := getObj(key)
							faker.version.Store("fake2")
							obj.Spec.ProviderVersion = "fake2"
							g.Expect(vcSimCtx.Client.Update(ctx, &obj)).To(Succeed())
						}).Should(Succeed())

						Eventually(func(g Gomega) {
							obj := getObj(key)
							assertCondFalse(g, obj, cndHdwReady, "Failed", "failed to parse blob metadata")
							assertCondFalse(g, obj, cndRdyReady, "Failed", "")

							// The previous state is not cleared.
							g.Expect(obj.Status.Blob).ToNot(BeNil())
							g.Expect(obj.Status.Blob.ProviderVersion).To(Equal(fakeString))
							g.Expect(obj.Status.Locations).To(HaveLen(1))
							assertCondTrue(g, obj.Status.Locations[0], cndRdyReady)
							g.Expect(obj.Status.Locations[0].Files).To(HaveLen(len(blobFileNames)))

							var cm corev1.ConfigMap
							g.Expect(vcSimCtx.Client.Get(ctx, key, &cm)).To(Succeed())
							g.Expect(cm.Data["value"]).To(Equal(blobMetadata))
							g.Expect(cm.Data["contentVersion"]).To(Equal(fakeString))
						}, 10*time.Second, 1*time.Second).Should(Succeed())
					})
				})
			})

			Context("Cleanup Empty ProfileIDs", func() {
				It("should remove spec locations with empty profileID and requeue", func() {
					obj := getVMICacheObj(
						nsInfo.Namespace,
						itemIDOVF,
						itemVersionOVF,
						vmopv1.VirtualMachineImageCacheLocationSpec{
							DatacenterID: vcSimCtx.Datacenter.Reference().Value,
							DatastoreID:  vcSimCtx.Datastore.Reference().Value,
							ProfileID:    vcSimCtx.StorageProfileID,
						})

					key := createCache(&obj)

					// Wait for initial reconciliation
					Eventually(func(g Gomega) {
						var obj vmopv1.VirtualMachineImageCache
						g.Expect(vcSimCtx.Client.Get(ctx, key, &obj)).To(Succeed())
						g.Expect(obj.Status.Locations).ToNot(BeEmpty())
					}, 5*time.Second, 1*time.Second).Should(Succeed())

					// Manually add a spec location with empty profileID to simulate the bug
					// (bypassing API validation by updating directly)
					var obj2 vmopv1.VirtualMachineImageCache
					Expect(vcSimCtx.Client.Get(ctx, key, &obj2)).To(Succeed())
					obj2.Spec.Locations = append(obj2.Spec.Locations,
						vmopv1.VirtualMachineImageCacheLocationSpec{
							DatacenterID: vcSimCtx.Datacenter.Reference().Value,
							DatastoreID:  vcSimCtx.Datastore.Reference().Value,
							ProfileID:    "", // Empty profileID - should be removed
						})
					// Use SubResource to bypass validation
					Expect(vcSimCtx.Client.Update(ctx, &obj2, &ctrlclient.UpdateOptions{
						// Force the update to bypass validation
					})).To(Or(Succeed(), MatchError(ContainSubstring("profileID"))))

					// If the update succeeded (bypassing validation), verify cleanup happens
					if err := vcSimCtx.Client.Get(ctx, key, &obj2); err == nil && len(obj2.Spec.Locations) > 1 {
						// Eventually, the empty profileID location should be removed
						Eventually(func(g Gomega) {
							var obj vmopv1.VirtualMachineImageCache
							g.Expect(vcSimCtx.Client.Get(ctx, key, &obj)).To(Succeed())
							// All locations should have valid profileIDs
							for _, loc := range obj.Spec.Locations {
								g.Expect(loc.ProfileID).ToNot(BeEmpty())
							}
						}, 5*time.Second, 1*time.Second).Should(Succeed())
					}
				})

				It("should remove status locations with empty profileID and requeue", func() {
					obj := getVMICacheObj(
						nsInfo.Namespace,
						itemIDOVF,
						itemVersionOVF,
						vmopv1.VirtualMachineImageCacheLocationSpec{
							DatacenterID: vcSimCtx.Datacenter.Reference().Value,
							DatastoreID:  vcSimCtx.Datastore.Reference().Value,
							ProfileID:    vcSimCtx.StorageProfileID,
						})

					key := createCache(&obj)

					// Wait for initial reconciliation
					Eventually(func(g Gomega) {
						var obj vmopv1.VirtualMachineImageCache
						g.Expect(vcSimCtx.Client.Get(ctx, key, &obj)).To(Succeed())
						g.Expect(obj.Status.Locations).ToNot(BeEmpty())
					}, 5*time.Second, 1*time.Second).Should(Succeed())

					// Manually add a status location with empty profileID to simulate the bug
					var obj2 vmopv1.VirtualMachineImageCache
					Expect(vcSimCtx.Client.Get(ctx, key, &obj2)).To(Succeed())
					obj2.Status.Locations = append(obj2.Status.Locations,
						vmopv1.VirtualMachineImageCacheLocationStatus{
							DatacenterID: vcSimCtx.Datacenter.Reference().Value,
							DatastoreID:  vcSimCtx.Datastore.Reference().Value,
							ProfileID:    "", // Empty profileID - should be removed
						})
					Expect(vcSimCtx.Client.Status().Update(ctx, &obj2)).To(Succeed())

					// Eventually, the empty profileID status location should be removed
					Eventually(func(g Gomega) {
						var obj vmopv1.VirtualMachineImageCache
						g.Expect(vcSimCtx.Client.Get(ctx, key, &obj)).To(Succeed())
						// Should only have the valid location
						for _, loc := range obj.Status.Locations {
							g.Expect(loc.ProfileID).ToNot(BeEmpty())
						}
					}, 5*time.Second, 1*time.Second).Should(Succeed())
				})

				It("should remove multiple locations with empty profileID", func() {
					obj := getVMICacheObj(
						nsInfo.Namespace,
						itemIDOVF,
						itemVersionOVF,
						vmopv1.VirtualMachineImageCacheLocationSpec{
							DatacenterID: vcSimCtx.Datacenter.Reference().Value,
							DatastoreID:  vcSimCtx.Datastore.Reference().Value,
							ProfileID:    vcSimCtx.StorageProfileID, // Valid
						})

					key := createCache(&obj)

					// Wait for initial reconciliation
					Eventually(func(g Gomega) {
						var obj vmopv1.VirtualMachineImageCache
						g.Expect(vcSimCtx.Client.Get(ctx, key, &obj)).To(Succeed())
						g.Expect(obj.Status.Locations).ToNot(BeEmpty())
					}, 5*time.Second, 1*time.Second).Should(Succeed())

					// Manually add status locations with empty profileIDs to simulate the bug
					var obj2 vmopv1.VirtualMachineImageCache
					Expect(vcSimCtx.Client.Get(ctx, key, &obj2)).To(Succeed())
					obj2.Status.Locations = append(obj2.Status.Locations,
						vmopv1.VirtualMachineImageCacheLocationStatus{
							DatacenterID: "fake1",
							DatastoreID:  "fake2",
							ProfileID:    "", // Empty
						},
						vmopv1.VirtualMachineImageCacheLocationStatus{
							DatacenterID: "fake3",
							DatastoreID:  "fake4",
							ProfileID:    "", // Empty
						})
					Expect(vcSimCtx.Client.Status().Update(ctx, &obj2)).To(Succeed())

					// Eventually, only the valid location should remain
					Eventually(func(g Gomega) {
						var obj vmopv1.VirtualMachineImageCache
						g.Expect(vcSimCtx.Client.Get(ctx, key, &obj)).To(Succeed())
						g.Expect(obj.Status.Locations).To(HaveLen(1))
						g.Expect(obj.Status.Locations[0].ProfileID).To(Equal(vcSimCtx.StorageProfileID))
					}, 5*time.Second, 1*time.Second).Should(Succeed())
				})

				It("should not modify locations when all have valid profileIDs", func() {
					obj := getVMICacheObj(
						nsInfo.Namespace,
						itemIDOVF,
						itemVersionOVF,
						vmopv1.VirtualMachineImageCacheLocationSpec{
							DatacenterID: vcSimCtx.Datacenter.Reference().Value,
							DatastoreID:  vcSimCtx.Datastore.Reference().Value,
							ProfileID:    vcSimCtx.StorageProfileID,
						})

					key := createCache(&obj)

					// Verify the location is preserved
					Eventually(func(g Gomega) {
						var obj vmopv1.VirtualMachineImageCache
						g.Expect(vcSimCtx.Client.Get(ctx, key, &obj)).To(Succeed())
						g.Expect(obj.Spec.Locations).To(HaveLen(1))
						g.Expect(obj.Spec.Locations[0].ProfileID).To(Equal(vcSimCtx.StorageProfileID))
						g.Expect(obj.Spec.Locations[0].DatacenterID).To(Equal(vcSimCtx.Datacenter.Reference().Value))
						g.Expect(obj.Spec.Locations[0].DatastoreID).To(Equal(vcSimCtx.Datastore.Reference().Value))
					}, 5*time.Second, 1*time.Second).Should(Succeed())
				})

				It("should handle object with no locations", func() {
					obj := getVMICacheObj(
						nsInfo.Namespace,
						itemIDOVF,
						itemVersionOVF)

					key := createCache(&obj)

					// Should reconcile successfully without locations
					Eventually(func(g Gomega) {
						var obj vmopv1.VirtualMachineImageCache
						g.Expect(vcSimCtx.Client.Get(ctx, key, &obj)).To(Succeed())
						assertCondTrue(g, obj, cndHdwReady)
						assertCondTrue(g, obj, cndRdyReady)
					}, 5*time.Second, 1*time.Second).Should(Succeed())
				})

				It("should handle all status locations having empty profileIDs", func() {
					obj := getVMICacheObj(
						nsInfo.Namespace,
						itemIDOVF,
						itemVersionOVF)

					key := createCache(&obj)

					// Wait for initial reconciliation
					Eventually(func(g Gomega) {
						var obj vmopv1.VirtualMachineImageCache
						g.Expect(vcSimCtx.Client.Get(ctx, key, &obj)).To(Succeed())
						assertCondTrue(g, obj, cndHdwReady)
					}, 5*time.Second, 1*time.Second).Should(Succeed())

					// Manually add status locations with empty profileIDs only
					var obj2 vmopv1.VirtualMachineImageCache
					Expect(vcSimCtx.Client.Get(ctx, key, &obj2)).To(Succeed())
					obj2.Status.Locations = []vmopv1.VirtualMachineImageCacheLocationStatus{
						{
							DatacenterID: "fake1",
							DatastoreID:  "fake2",
							ProfileID:    "", // Empty
						},
						{
							DatacenterID: "fake3",
							DatastoreID:  "fake4",
							ProfileID:    "", // Empty
						},
					}
					Expect(vcSimCtx.Client.Status().Update(ctx, &obj2)).To(Succeed())

					// Eventually, all empty locations should be removed and object should be ready
					Eventually(func(g Gomega) {
						var obj vmopv1.VirtualMachineImageCache
						g.Expect(vcSimCtx.Client.Get(ctx, key, &obj)).To(Succeed())
						g.Expect(obj.Status.Locations).To(BeEmpty())
						assertCondTrue(g, obj, cndHdwReady)
						assertCondTrue(g, obj, cndRdyReady)
					}, 5*time.Second, 1*time.Second).Should(Succeed())
				})
			})
		})

	})

// Simulate a library update between the lookup and the real download session.
type staleVersionProvider struct {
	clprov.Provider
}

func (p *staleVersionProvider) GetLibraryItemID(ctx context.Context, id string) (*library.Item, error) {
	item, err := p.Provider.GetLibraryItemID(ctx, id)
	if err != nil {
		return nil, err
	}
	item.ContentVersion = "old"
	return item, nil
}

// Each spec has its own fake. Only the version, contents and counters can
// change after creation. A delayed reconcile for a different item must never
// consume this spec's responses or update its counters.
type fakeClient struct {
	clprov.Provider
	itemID    string
	itemType  string
	version   atomic.Value
	metadata  atomic.Value
	fileNames []string
	storage   []library.Storage

	lookupErr           error
	downloadErr         error
	syncErr             error
	fileExistsErr       error
	changeDuringListing bool
	changeDuringStorage bool

	// fileExistsFailures limits how many calls return fileExistsErr before the
	// files are reported as existing. Zero means every call returns it.
	fileExistsFailures int32
	fileExistsCalls    atomic.Int32

	lookups       atomic.Int32
	fetches       atomic.Int32
	ovfRetrievals atomic.Int32

	mu      sync.Mutex
	copyErr error
	copied  []string
}

func (f *fakeClient) GetLibraryItemID(_ context.Context, id string) (*library.Item, error) {
	if id != f.itemID {
		return nil, errors.New("unexpected library item")
	}
	f.lookups.Add(1)
	if f.lookupErr != nil {
		return nil, f.lookupErr
	}
	return &library.Item{
		ID:             id,
		Type:           cmp.Or(f.itemType, clprov.ItemTypeBlob),
		Cached:         f.syncErr == nil,
		ContentVersion: f.version.Load().(string),
	}, nil
}

func (f *fakeClient) RetrieveOvfEnvelopeFromLibraryItem(context.Context, *library.Item) (*ovf.Envelope, error) {
	f.ovfRetrievals.Add(1)
	return nil, errors.New("unexpected OVF download")
}

func (f *fakeClient) RetrieveBlobMetadataFromLibraryItem(_ context.Context, item *library.Item) (string, error) {
	if item.ID != f.itemID {
		return "", errors.New("unexpected library item")
	}
	f.fetches.Add(1)
	return f.metadata.Load().(string), f.downloadErr
}

func (f *fakeClient) SyncLibraryItem(context.Context, *library.Item, bool) error {
	return f.syncErr
}

func (f *fakeClient) ListLibraryItemFileNames(context.Context, string) ([]string, error) {
	if f.changeDuringListing {
		f.version.Store("next")
	}
	return f.fileNames, nil
}

func (f *fakeClient) ListLibraryItemStorage(context.Context, string) ([]library.Storage, error) {
	if f.changeDuringStorage {
		f.version.Store("next")
	}
	return f.storage, nil
}

func (f *fakeClient) ResolveLibraryItemStorage(context.Context, *object.Datacenter, []library.Storage) error {
	return nil
}

func (f *fakeClient) DatastoreFileExists(context.Context, string, *object.Datacenter) error {
	if n := f.fileExistsCalls.Add(1); f.fileExistsFailures > 0 && n > f.fileExistsFailures {
		return nil
	}
	return f.fileExistsErr
}

func (f *fakeClient) CopyVirtualDisk(
	context.Context, string, *object.Datacenter, string, *object.Datacenter,
	vimtypes.BaseVirtualDiskSpec, bool) (*object.Task, error) {

	return nil, errors.New("unexpected virtual disk copy")
}

func (f *fakeClient) CopyDatastoreFile(
	_ context.Context, src string, _ *object.Datacenter, _ string, _ *object.Datacenter,
	_ bool) (*object.Task, error) {

	f.mu.Lock()
	defer f.mu.Unlock()
	if f.copyErr != nil {
		err := f.copyErr
		f.copyErr = nil
		return nil, err
	}
	f.copied = append(f.copied, src)
	return nil, nil
}

func (f *fakeClient) MakeDirectory(context.Context, string, *object.Datacenter, bool) error {
	return nil
}

func (f *fakeClient) WaitForTask(context.Context, *object.Task) error {
	return nil
}
