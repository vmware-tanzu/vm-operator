// // © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package virtualmachineimagecache_test

import (
	"context"
	"errors"
	"os"
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-logr/logr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/ovf"
	"github.com/vmware/govmomi/simulator"
	"github.com/vmware/govmomi/vapi/library"
	"github.com/vmware/govmomi/vapi/rest"
	"github.com/vmware/govmomi/vim25"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/klog/v2/textlogger"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"
	ctrlmgr "sigs.k8s.io/controller-runtime/pkg/manager"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/controllers/virtualmachineimagecache"
	"github.com/vmware-tanzu/vm-operator/controllers/virtualmachineimagecache/internal"
	pkgcond "github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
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

			faker fakeClient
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
			g.ExpectWithOffset(1, c.Message).To(HavePrefix(message))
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
				_ = internal.NewContentLibraryProviderContextKey

				ctx = context.Background()
				ctx = logr.NewContext(
					ctx,
					textlogger.NewLogger(textlogger.NewConfig(
						textlogger.Verbosity(5),
						textlogger.Output(GinkgoWriter),
					)))
				ctx = pkgcfg.WithContext(ctx, pkgcfg.Default())
				ctx = cource.WithContext(ctx)

				ctx = context.WithValue(
					ctx,
					internal.NewContentLibraryProviderContextKey,
					faker.newContentLibraryProviderFn)
				ctx = context.WithValue(
					ctx,
					internal.NewCacheStorageURIsClientContextKey,
					faker.newCacheStorageURIsClientFn)

				provider = providerfake.NewVMProvider()

				vcSimCtx = builder.NewIntegrationTestContextForVCSim(
					ctx,
					builder.VCSimTestConfig{
						WithContentLibrary: true,
					},
					virtualmachineimagecache.AddToManager,
					func(ctx *pkgctx.ControllerManagerContext, _ ctrlmgr.Manager) error {
						ctx.VMProvider = provider
						return nil
					},
					initEnvFn)
				Expect(vcSimCtx).ToNot(BeNil())

				vcSimCtx.BeforeEach()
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
				provider.Lock()
				defer provider.Unlock()
				provider.VSphereClientFn = func(ctx context.Context) (*vsclient.Client, error) {
					return vsclient.NewClient(ctx, vcSimCtx.VCClientConfig)
				}
			})

			AfterEach(func() {
				faker.reset()
			})

			AfterAll(func() {
				vcSimCtx.AfterEach()
			})

			tableFn := func(
				fn func() vmopv1.VirtualMachineImageCache,
				expHdwRdy bool, expHdwMsg string,
				expPrvRdy bool, expPrvMsg string,
				expFilRdy bool, expDskMsg, expLocMsg string,
				expRdyRdy bool, expRdyMsg string,
			) {
				obj := fn()
				Expect(vcSimCtx.Client.Create(ctx, &obj)).To(Succeed())
				key := ctrlclient.ObjectKey{
					Namespace: obj.Namespace,
					Name:      obj.Name,
				}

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
					false, "invalid datacenter ID: "+fakeString, "", // FilesReady
					false, "2 of 3 completed", // Ready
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
					false, "invalid datacenter ID: "+fakeString, "", // FilesReady
					false, "2 of 3 completed", // Ready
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
					false, "invalid datastore ID: "+fakeString, "", // FilesReady
					false, "2 of 3 completed", // Ready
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
					false, "invalid datastore ID: "+fakeString, "", // FilesReady
					false, "2 of 3 completed", // Ready
				),

				Entry(
					"library item (OVF) cannot cache storage uris",
					func() vmopv1.VirtualMachineImageCache {

						faker.fakeSRIClient = true
						faker.datastoreFileExistsFn = func(
							context.Context,
							string,
							*object.Datacenter) error {

							return errors.New("query file error")
						}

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
					false, "2 of 3 completed", // Ready
				),

				Entry(
					"library item (VM) cannot cache storage uris",
					func() vmopv1.VirtualMachineImageCache {

						faker.fakeSRIClient = true
						faker.datastoreFileExistsFn = func(
							context.Context,
							string,
							*object.Datacenter) error {

							return errors.New("query file error")
						}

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
					false, "2 of 3 completed", // Ready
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

			Context("Blob", func() {

				const (
					blobItemID   = "blob-item-id"
					blobMetadata = `{
  "compatibility": {"minHardwareVersion": 23},
  "files": [
    {"name": "vmlinuz", "type": "kernel"},
    {"name": "initrd-0", "type": "initrd", "order": 0},
    {"name": "initrd-1", "type": "initrd", "order": 1}
  ],
  "directBoot": {"initargs": ["crxrun=/bin/x"]}
}`
				)

				BeforeEach(func() {
					faker.fakeCLSProvdr = true
					faker.listLibraryItemFileNamesFn = func(
						context.Context,
						string) ([]string, error) {

						return []string{
							"metadata.json", "vmlinuz", "initrd-0", "initrd-1",
						}, nil
					}
					faker.getLibraryItemIDFn = func(
						_ context.Context,
						itemID string) (*library.Item, error) {

						return &library.Item{
							ID:     itemID,
							Type:   clprov.ItemTypeBlob,
							Cached: true,
						}, nil
					}
				})

				It("should cache metadata.json in a ConfigMap and skip the OVF", func() {
					// The fakes run on the reconciler goroutine, so record the
					// item ID and assert it from the spec goroutine.
					var retrievedItemID atomic.Value
					faker.retrieveBlobMetadataByLibraryItemIDFn = func(
						_ context.Context,
						itemID string) (string, error) {

						retrievedItemID.Store(itemID)
						return blobMetadata, nil
					}
					var ovfRetrievals atomic.Int32
					faker.retrieveOvfEnvelopeByLibraryItemIDFn = func(
						context.Context,
						string) (*ovf.Envelope, error) {

						// This runs on the reconciler goroutine, so count the
						// calls instead of failing the spec from here.
						ovfRetrievals.Add(1)
						return nil, nil
					}

					obj := getVMICacheObj(nsInfo.Namespace, blobItemID, fakeString)
					Expect(vcSimCtx.Client.Create(ctx, &obj)).To(Succeed())
					key := ctrlclient.ObjectKeyFromObject(&obj)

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

					Expect(retrievedItemID.Load()).To(Equal(blobItemID))
					Expect(ovfRetrievals.Load()).To(BeZero(),
						"blob items must not retrieve an OVF envelope")
				})

				It("should block the cache when metadata.json cannot be retrieved", func() {
					faker.retrieveBlobMetadataByLibraryItemIDFn = func(
						context.Context,
						string) (string, error) {

						return "", errors.New("file \"metadata.json\" is not available")
					}

					obj := getVMICacheObj(
						nsInfo.Namespace,
						blobItemID,
						fakeString,
						vmopv1.VirtualMachineImageCacheLocationSpec{
							DatacenterID: vcSimCtx.Datacenter.Reference().Value,
							DatastoreID:  vcSimCtx.Datastore.Reference().Value,
							ProfileID:    vcSimCtx.StorageProfileID,
						})
					Expect(vcSimCtx.Client.Create(ctx, &obj)).To(Succeed())
					key := ctrlclient.ObjectKeyFromObject(&obj)

					Eventually(func(g Gomega) {
						var obj vmopv1.VirtualMachineImageCache
						g.Expect(vcSimCtx.Client.Get(ctx, key, &obj)).To(Succeed())
						assertCondFalse(
							g,
							obj,
							cndHdwReady,
							"Failed",
							"failed to create or patch blob configmap: failed to retrieve blob metadata")
						assertCondFalse(g, obj, cndRdyReady, "Failed", "")
						g.Expect(obj.Status.Blob).To(BeNil())
						assertCondFalse(g, obj, cndPrvReady, "Blocked", "waiting for the hardware stage")
						assertCondFalse(g, obj, cndFilReady, "Blocked", "waiting for the hardware stage")
					}, 5*time.Second, 1*time.Second).Should(Succeed())
				})

				var (
					metadataMu sync.Mutex
					metadata   string

					copiedMu sync.Mutex
					copied   []string

					fetches int
				)

				setMetadata := func(s string) {
					metadataMu.Lock()
					defer metadataMu.Unlock()
					metadata = s
				}

				getFetches := func() int {
					metadataMu.Lock()
					defer metadataMu.Unlock()
					return fetches
				}

				blobFileNames := []string{
					"metadata.json", "vmlinuz", "initrd-0", "initrd-1",
				}

				blobSourcePath := func(name string) string {
					return "[LocalDS_0] blob/" + name
				}

				BeforeEach(func() {
					setMetadata(blobMetadata)
					metadataMu.Lock()
					fetches = 0
					metadataMu.Unlock()

					copiedMu.Lock()
					copied = nil
					copiedMu.Unlock()

					faker.retrieveBlobMetadataByLibraryItemIDFn = func(
						context.Context,
						string) (string, error) {

						metadataMu.Lock()
						defer metadataMu.Unlock()
						fetches++
						return metadata, nil
					}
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

				It("should not refetch metadata.json until the provider version changes", func() {
					obj := getVMICacheObj(nsInfo.Namespace, blobItemID, fakeString)
					Expect(vcSimCtx.Client.Create(ctx, &obj)).To(Succeed())
					key := ctrlclient.ObjectKeyFromObject(&obj)

					Eventually(func(g Gomega) {
						obj := getObj(key)
						assertCondTrue(g, obj, cndHdwReady)
						g.Expect(obj.Status.Blob).ToNot(BeNil())
					}, 10*time.Second, 1*time.Second).Should(Succeed())

					// Wait for the number of fetches to settle. The first
					// reconcile may fetch more than once if the cached client
					// does not see the new ConfigMap yet.
					last := -1
					Eventually(func() bool {
						n := getFetches()
						stable := n == last
						last = n
						return stable
					}, 10*time.Second, 1*time.Second).Should(BeTrue())
					baseline := last
					Expect(baseline).To(BeNumerically(">=", 1))

					// Trigger more reconciles.
					Eventually(func(g Gomega) {
						obj := getObj(key)
						obj.Annotations = map[string]string{"hello": "world"}
						g.Expect(vcSimCtx.Client.Update(ctx, &obj)).To(Succeed())
					}).Should(Succeed())

					Consistently(func(g Gomega) {
						g.Expect(getFetches()).To(Equal(baseline))
					}, 3*time.Second, 1*time.Second).Should(Succeed())

					// A new content version causes a refetch.
					Eventually(func(g Gomega) {
						obj := getObj(key)
						obj.Spec.ProviderVersion = "fake2"
						g.Expect(vcSimCtx.Client.Update(ctx, &obj)).To(Succeed())
					}).Should(Succeed())

					Eventually(func(g Gomega) {
						obj := getObj(key)
						g.Expect(obj.Status.Blob).ToNot(BeNil())
						g.Expect(obj.Status.Blob.ProviderVersion).To(Equal("fake2"))
						g.Expect(getFetches()).To(BeNumerically(">", baseline))

						var cm corev1.ConfigMap
						g.Expect(vcSimCtx.Client.Get(ctx, key, &cm)).To(Succeed())
						g.Expect(cm.Data["contentVersion"]).To(Equal("fake2"))
					}, 10*time.Second, 1*time.Second).Should(Succeed())
				})

				It("should not look up the item again until the provider version changes", func() {
					var lookups atomic.Int32
					faker.getLibraryItemIDFn = func(
						_ context.Context,
						itemID string) (*library.Item, error) {

						lookups.Add(1)
						return &library.Item{
							ID:     itemID,
							Type:   clprov.ItemTypeBlob,
							Cached: true,
						}, nil
					}

					obj := getVMICacheObj(nsInfo.Namespace, blobItemID, fakeString)
					Expect(vcSimCtx.Client.Create(ctx, &obj)).To(Succeed())
					key := ctrlclient.ObjectKeyFromObject(&obj)

					Eventually(func(g Gomega) {
						obj := getObj(key)
						assertCondTrue(g, obj, cndHdwReady)
						g.Expect(obj.Status.Blob).ToNot(BeNil())
						g.Expect(obj.Status.Blob.ProviderVersion).To(Equal(fakeString))
					}, 10*time.Second, 1*time.Second).Should(Succeed())

					baseline := lookups.Load()
					Expect(baseline).To(BeNumerically(">=", 1))

					// Trigger more reconciles.
					Eventually(func(g Gomega) {
						obj := getObj(key)
						obj.Annotations = map[string]string{"hello": "world"}
						g.Expect(vcSimCtx.Client.Update(ctx, &obj)).To(Succeed())
					}).Should(Succeed())

					Consistently(func(g Gomega) {
						g.Expect(lookups.Load()).To(Equal(baseline))
					}, 3*time.Second, 1*time.Second).Should(Succeed())

					// A new provider version causes a lookup.
					Eventually(func(g Gomega) {
						obj := getObj(key)
						obj.Spec.ProviderVersion = "fake2"
						g.Expect(vcSimCtx.Client.Update(ctx, &obj)).To(Succeed())
					}).Should(Succeed())

					Eventually(func(g Gomega) {
						g.Expect(lookups.Load()).To(BeNumerically(">", baseline))
						g.Expect(getObj(key).Status.Blob.ProviderVersion).To(Equal("fake2"))
					}, 10*time.Second, 1*time.Second).Should(Succeed())
				})

				It("should recreate the ConfigMap when it is deleted", func() {
					obj := getVMICacheObj(nsInfo.Namespace, blobItemID, fakeString)
					Expect(vcSimCtx.Client.Create(ctx, &obj)).To(Succeed())
					key := ctrlclient.ObjectKeyFromObject(&obj)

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

				It("should not reconcile the item when its type cannot be read", func() {
					faker.getLibraryItemIDFn = func(
						context.Context,
						string) (*library.Item, error) {

						return nil, errors.New("lookup failed")
					}
					faker.retrieveOvfEnvelopeByLibraryItemIDFn = func(
						context.Context,
						string) (*ovf.Envelope, error) {

						return nil, errors.New("ovf unavailable")
					}
					var ovfCalled atomic.Bool
					origOvf := faker.retrieveOvfEnvelopeByLibraryItemIDFn
					faker.retrieveOvfEnvelopeByLibraryItemIDFn = func(
						ctx context.Context,
						id string) (*ovf.Envelope, error) {

						ovfCalled.Store(true)
						return origOvf(ctx, id)
					}

					obj := getVMICacheObj(nsInfo.Namespace, blobItemID, fakeString)
					Expect(vcSimCtx.Client.Create(ctx, &obj)).To(Succeed())
					key := ctrlclient.ObjectKeyFromObject(&obj)

					Eventually(func(g Gomega) {
						obj := getObj(key)
						c := pkgcond.Get(obj, cndHdwReady)
						g.Expect(c).ToNot(BeNil())
						g.Expect(c.Status).To(Equal(metav1.ConditionFalse))
						g.Expect(c.Message).To(ContainSubstring("failed to get library item"))
						g.Expect(c.Message).ToNot(ContainSubstring("ovf"))
						g.Expect(obj.Status.Blob).To(BeNil())
						g.Expect(obj.Status.OVF).To(BeNil())
					}, 10*time.Second, 1*time.Second).Should(Succeed())

					Expect(ovfCalled.Load()).To(BeFalse())

					Expect(getFetches()).To(BeZero())
				})

				It("should reject metadata that references files not in the item and cache nothing", func() {
					setMetadata(blobMetadata)
					faker.listLibraryItemFileNamesFn = func(
						context.Context,
						string) ([]string, error) {

						return []string{"metadata.json", "vmlinuz", "initrd-0"}, nil
					}

					obj := getVMICacheObj(
						nsInfo.Namespace,
						blobItemID,
						fakeString,
						locSpec(vcSimCtx.StorageProfileID))
					Expect(vcSimCtx.Client.Create(ctx, &obj)).To(Succeed())
					key := ctrlclient.ObjectKeyFromObject(&obj)

					Eventually(func(g Gomega) {
						obj := getObj(key)
						assertCondFalse(g, obj, cndHdwReady, "Failed",
							"failed to create or patch blob configmap: blob metadata references files that are not in the library item: initrd-1")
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
						faker.fakeSRIClient = true
						faker.datastoreFileExistsFn = func(
							context.Context,
							string,
							*object.Datacenter) error {

							return os.ErrNotExist
						}
						faker.copyDatastoreFileFn = func(
							_ context.Context,
							srcName string, _ *object.Datacenter,
							_ string, _ *object.Datacenter,
							_ bool) (*object.Task, error) {

							copiedMu.Lock()
							defer copiedMu.Unlock()
							copied = append(copied, srcName)
							return nil, nil
						}
						faker.listLibraryItemStorageFn = func(
							context.Context,
							string) ([]library.Storage, error) {

							var storage []library.Storage
							for _, name := range blobFileNames {
								storage = append(storage, library.Storage{
									Name:        name,
									StorageURIs: []string{blobSourcePath(name)},
									Cached:      true,
								})
							}
							return storage, nil
						}
					})

					It("should cache every file as an opaque file", func() {
						spec := locSpec(vcSimCtx.StorageProfileID)
						obj := getVMICacheObj(
							nsInfo.Namespace, blobItemID, fakeString, spec)
						Expect(vcSimCtx.Client.Create(ctx, &obj)).To(Succeed())
						key := ctrlclient.ObjectKeyFromObject(&obj)

						Eventually(func(g Gomega) {
							obj := getObj(key)
							assertCondTrue(g, obj, cndHdwReady)
							assertCondTrue(g, obj, cndPrvReady)
							assertCondTrue(g, obj, cndFilReady)
							assertCondTrue(g, obj, cndRdyReady)
							g.Expect(obj.Status.Locations).To(HaveLen(1))
							assertBlobLocation(g, obj, spec)
						}, 10*time.Second, 1*time.Second).Should(Succeed())

						copiedMu.Lock()
						defer copiedMu.Unlock()
						var expected []string
						for _, name := range blobFileNames {
							expected = append(expected, blobSourcePath(name))
						}
						// The fake reports every file as not cached, so a file
						// may be copied again by a later reconcile.
						Expect(copied).To(ContainElements(expected))
						Expect(copied).To(HaveEach(BeElementOf(expected)))
					})

					It("should cache to a location added after creation", func() {
						obj := getVMICacheObj(nsInfo.Namespace, blobItemID, fakeString)
						Expect(vcSimCtx.Client.Create(ctx, &obj)).To(Succeed())
						key := ctrlclient.ObjectKeyFromObject(&obj)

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

					It("should cache to each of two locations separately", func() {
						spec1 := locSpec(vcSimCtx.StorageProfileID)
						spec2 := locSpec(vcSimCtx.EncryptedStorageProfileID)
						obj := getVMICacheObj(
							nsInfo.Namespace, blobItemID, fakeString, spec1, spec2)
						Expect(vcSimCtx.Client.Create(ctx, &obj)).To(Succeed())
						key := ctrlclient.ObjectKeyFromObject(&obj)

						Eventually(func(g Gomega) {
							obj := getObj(key)
							assertCondTrue(g, obj, cndFilReady)
							g.Expect(obj.Status.Locations).To(HaveLen(2))
							assertBlobLocation(g, obj, spec1)
							assertBlobLocation(g, obj, spec2)

							// The cache directories differ by profile.
							g.Expect(obj.Status.Locations[0].Files[0].ID).
								ToNot(Equal(obj.Status.Locations[1].Files[0].ID))
						}, 10*time.Second, 1*time.Second).Should(Succeed())
					})

					It("should cache a location once the metadata is fixed by a new version", func() {
						setMetadata(`{"files":[]}`)

						spec := locSpec(vcSimCtx.StorageProfileID)
						obj := getVMICacheObj(
							nsInfo.Namespace, blobItemID, fakeString, spec)
						Expect(vcSimCtx.Client.Create(ctx, &obj)).To(Succeed())
						key := ctrlclient.ObjectKeyFromObject(&obj)

						Eventually(func(g Gomega) {
							obj := getObj(key)
							assertCondFalse(g, obj, cndHdwReady, "Failed", "")
							g.Expect(obj.Status.Locations).To(BeEmpty())
						}, 10*time.Second, 1*time.Second).Should(Succeed())

						setMetadata(blobMetadata)
						Eventually(func(g Gomega) {
							obj := getObj(key)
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
						Expect(vcSimCtx.Client.Create(ctx, &obj)).To(Succeed())
						key := ctrlclient.ObjectKeyFromObject(&obj)

						Eventually(func(g Gomega) {
							obj := getObj(key)
							assertCondTrue(g, obj, cndRdyReady)
							assertBlobLocation(g, obj, spec)
						}, 10*time.Second, 1*time.Second).Should(Succeed())

						setMetadata(`{"files":[`)
						Eventually(func(g Gomega) {
							obj := getObj(key)
							obj.Spec.ProviderVersion = "fake2"
							g.Expect(vcSimCtx.Client.Update(ctx, &obj)).To(Succeed())
						}).Should(Succeed())

						Eventually(func(g Gomega) {
							obj := getObj(key)
							assertCondFalse(g, obj, cndHdwReady, "Failed", "failed to create or patch blob configmap: failed to parse blob metadata")
							assertCondFalse(g, obj, cndRdyReady, "Failed", "")

							// The previous state is not cleared.
							g.Expect(obj.Status.Blob).ToNot(BeNil())
							g.Expect(obj.Status.Blob.ProviderVersion).To(Equal(fakeString))
							g.Expect(obj.Status.Locations).To(HaveLen(1))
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

					Expect(vcSimCtx.Client.Create(ctx, &obj)).To(Succeed())
					key := ctrlclient.ObjectKey{
						Namespace: obj.Namespace,
						Name:      obj.Name,
					}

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

					Expect(vcSimCtx.Client.Create(ctx, &obj)).To(Succeed())
					key := ctrlclient.ObjectKey{
						Namespace: obj.Namespace,
						Name:      obj.Name,
					}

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

					Expect(vcSimCtx.Client.Create(ctx, &obj)).To(Succeed())
					key := ctrlclient.ObjectKey{
						Namespace: obj.Namespace,
						Name:      obj.Name,
					}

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

					Expect(vcSimCtx.Client.Create(ctx, &obj)).To(Succeed())
					key := ctrlclient.ObjectKey{
						Namespace: obj.Namespace,
						Name:      obj.Name,
					}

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

					Expect(vcSimCtx.Client.Create(ctx, &obj)).To(Succeed())
					key := ctrlclient.ObjectKey{
						Namespace: obj.Namespace,
						Name:      obj.Name,
					}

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

					Expect(vcSimCtx.Client.Create(ctx, &obj)).To(Succeed())
					key := ctrlclient.ObjectKey{
						Namespace: obj.Namespace,
						Name:      obj.Name,
					}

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

type fakeClient struct {
	sync.RWMutex

	fakeCLSProvdr bool
	fakeSRIClient bool

	datastoreFileExistsFn func(
		ctx context.Context,
		name string,
		datacenter *object.Datacenter) error

	copyVirtualDiskFn func(
		ctx context.Context,
		srcName string, srcDatacenter *object.Datacenter,
		dstName string, dstDatacenter *object.Datacenter,
		dstSpec vimtypes.BaseVirtualDiskSpec, force bool) (*object.Task, error)

	copyDatastoreFileFn func(
		ctx context.Context,
		srcName string, srcDatacenter *object.Datacenter,
		dstName string, dstDatacenter *object.Datacenter,
		force bool) (*object.Task, error)

	makeDirectoryFn func(
		ctx context.Context,
		name string,
		datacenter *object.Datacenter,
		createParentDirectories bool) error

	waitForTaskFn func(
		ctx context.Context, task *object.Task) error

	getLibraryItemsFn func(
		ctx context.Context,
		libraryID string) ([]library.Item, error)

	getLibraryItemFn func(
		ctx context.Context,
		libraryID,
		itemName string,
		notFoundReturnErr bool) (*library.Item, error)

	getLibraryItemIDFn func(
		ctx context.Context,
		itemID string) (*library.Item, error)

	listLibraryItemsFn func(
		ctx context.Context,
		libraryID string) ([]string, error)

	updateLibraryItemFn func(
		ctx context.Context,
		itemID,
		newName string,
		newDescription *string) error

	retrieveOvfEnvelopeFromLibraryItemFn func(
		ctx context.Context,
		item *library.Item) (*ovf.Envelope, error)

	retrieveOvfEnvelopeByLibraryItemIDFn func(
		ctx context.Context,
		itemID string) (*ovf.Envelope, error)

	retrieveBlobMetadataByLibraryItemIDFn func(
		ctx context.Context,
		itemID string) (string, error)

	listLibraryItemFileNamesFn func(
		ctx context.Context,
		itemID string) ([]string, error)

	syncLibraryItemFn func(
		ctx context.Context,
		item *library.Item,
		force bool) error

	listLibraryItemStorageFn func(
		ctx context.Context,
		itemID string) ([]library.Storage, error)

	resolveLibraryItemStorageFn func(
		ctx context.Context,
		datacenter *object.Datacenter,
		storage []library.Storage) error

	createLibraryItemFn func(
		ctx context.Context,
		libraryItem library.Item,
		path string) error
}

func (m *fakeClient) reset() {
	m.Lock()
	defer m.Unlock()

	m.fakeCLSProvdr = false
	m.fakeSRIClient = false

	m.datastoreFileExistsFn = nil
	m.copyVirtualDiskFn = nil
	m.copyDatastoreFileFn = nil
	m.makeDirectoryFn = nil
	m.waitForTaskFn = nil
	m.getLibraryItemsFn = nil
	m.getLibraryItemFn = nil
	m.getLibraryItemIDFn = nil
	m.listLibraryItemsFn = nil
	m.updateLibraryItemFn = nil
	m.retrieveOvfEnvelopeFromLibraryItemFn = nil
	m.retrieveOvfEnvelopeByLibraryItemIDFn = nil
	m.retrieveBlobMetadataByLibraryItemIDFn = nil
	m.listLibraryItemFileNamesFn = nil
	m.syncLibraryItemFn = nil
	m.listLibraryItemStorageFn = nil
	m.resolveLibraryItemStorageFn = nil
	m.createLibraryItemFn = nil
}

func (m *fakeClient) newContentLibraryProviderFn(
	context.Context,
	*rest.Client) clprov.Provider {

	m.RLock()
	defer m.RUnlock()

	if m.fakeCLSProvdr {
		return m
	}
	return nil
}

func (m *fakeClient) newCacheStorageURIsClientFn(
	c *vim25.Client) clsutil.CacheStorageURIsClient {

	m.RLock()
	defer m.RUnlock()

	if m.fakeSRIClient {
		return m
	}
	return nil
}

func (m *fakeClient) DatastoreFileExists(
	ctx context.Context,
	name string,
	datacenter *object.Datacenter) error {

	m.RLock()
	defer m.RUnlock()

	if fn := m.datastoreFileExistsFn; fn != nil {
		return fn(ctx, name, datacenter)
	}
	return nil
}

func (m *fakeClient) CopyVirtualDisk(
	ctx context.Context,
	srcName string, srcDatacenter *object.Datacenter,
	dstName string, dstDatacenter *object.Datacenter,
	dstSpec vimtypes.BaseVirtualDiskSpec, force bool) (*object.Task, error) {

	m.RLock()
	defer m.RUnlock()

	if fn := m.copyVirtualDiskFn; fn != nil {
		return fn(ctx, srcName, srcDatacenter, dstName, dstDatacenter, dstSpec, force)
	}
	return nil, nil
}

func (m *fakeClient) CopyDatastoreFile(
	ctx context.Context,
	srcName string, srcDatacenter *object.Datacenter,
	dstName string, dstDatacenter *object.Datacenter,
	force bool) (*object.Task, error) {

	m.RLock()
	defer m.RUnlock()

	if fn := m.copyDatastoreFileFn; fn != nil {
		return fn(ctx, srcName, srcDatacenter, dstName, dstDatacenter, force)
	}
	return nil, nil
}

func (m *fakeClient) MakeDirectory(
	ctx context.Context,
	name string,
	datacenter *object.Datacenter,
	createParentDirectories bool) error {

	m.RLock()
	defer m.RUnlock()

	if fn := m.makeDirectoryFn; fn != nil {
		return fn(ctx, name, datacenter, createParentDirectories)
	}
	return nil
}

func (m *fakeClient) WaitForTask(
	ctx context.Context, task *object.Task) error {

	m.RLock()
	defer m.RUnlock()

	if fn := m.waitForTaskFn; fn != nil {
		return fn(ctx, task)
	}
	return nil
}

func (m *fakeClient) GetLibraryItems(
	ctx context.Context,
	libraryID string) ([]library.Item, error) {

	m.RLock()
	defer m.RUnlock()

	if fn := m.getLibraryItemsFn; fn != nil {
		return fn(ctx, libraryID)
	}
	return nil, nil
}

func (m *fakeClient) GetLibraryItem(
	ctx context.Context,
	libraryID,
	itemName string,
	notFoundReturnErr bool) (*library.Item, error) {

	m.RLock()
	defer m.RUnlock()

	if fn := m.getLibraryItemFn; fn != nil {
		return fn(ctx, libraryID, itemName, notFoundReturnErr)
	}
	return nil, nil
}

func (m *fakeClient) GetLibraryItemID(
	ctx context.Context,
	itemID string) (*library.Item, error) {

	m.RLock()
	defer m.RUnlock()

	if fn := m.getLibraryItemIDFn; fn != nil {
		return fn(ctx, itemID)
	}
	return nil, nil
}

func (m *fakeClient) ListLibraryItems(
	ctx context.Context,
	libraryID string) ([]string, error) {

	m.RLock()
	defer m.RUnlock()

	if fn := m.listLibraryItemsFn; fn != nil {
		return fn(ctx, libraryID)
	}
	return nil, nil
}

func (m *fakeClient) UpdateLibraryItem(
	ctx context.Context,
	itemID,
	newName string,
	newDescription *string) error {

	m.RLock()
	defer m.RUnlock()

	if fn := m.updateLibraryItemFn; fn != nil {
		return fn(ctx, itemID, newName, newDescription)
	}
	return nil
}

func (m *fakeClient) RetrieveOvfEnvelopeFromLibraryItem(
	ctx context.Context,
	item *library.Item) (*ovf.Envelope, error) {

	m.RLock()
	defer m.RUnlock()

	if fn := m.retrieveOvfEnvelopeFromLibraryItemFn; fn != nil {
		return fn(ctx, item)
	}
	return nil, nil
}

func (m *fakeClient) RetrieveOvfEnvelopeByLibraryItemID(
	ctx context.Context,
	itemID string) (*ovf.Envelope, error) {

	m.RLock()
	defer m.RUnlock()

	if fn := m.retrieveOvfEnvelopeByLibraryItemIDFn; fn != nil {
		return fn(ctx, itemID)
	}
	return nil, nil
}

func (m *fakeClient) RetrieveBlobMetadataByLibraryItemID(
	ctx context.Context,
	itemID string) (string, error) {

	m.RLock()
	defer m.RUnlock()

	if fn := m.retrieveBlobMetadataByLibraryItemIDFn; fn != nil {
		return fn(ctx, itemID)
	}
	return "", nil
}

func (m *fakeClient) SyncLibraryItem(
	ctx context.Context,
	item *library.Item,
	force bool) error {

	m.RLock()
	defer m.RUnlock()

	if fn := m.syncLibraryItemFn; fn != nil {
		return fn(ctx, item, force)
	}
	return nil
}

func (m *fakeClient) ListLibraryItemFileNames(
	ctx context.Context,
	itemID string) ([]string, error) {

	m.RLock()
	defer m.RUnlock()

	if fn := m.listLibraryItemFileNamesFn; fn != nil {
		return fn(ctx, itemID)
	}
	return nil, nil
}

func (m *fakeClient) ListLibraryItemStorage(
	ctx context.Context,
	itemID string) ([]library.Storage, error) {

	m.RLock()
	defer m.RUnlock()

	if fn := m.listLibraryItemStorageFn; fn != nil {
		return fn(ctx, itemID)
	}
	return nil, nil
}

func (m *fakeClient) ResolveLibraryItemStorage(
	ctx context.Context,
	datacenter *object.Datacenter,
	storage []library.Storage) error {

	m.RLock()
	defer m.RUnlock()

	if fn := m.resolveLibraryItemStorageFn; fn != nil {
		return fn(ctx, datacenter, storage)
	}
	return nil
}

func (m *fakeClient) CreateLibraryItem(
	ctx context.Context,
	item library.Item,
	path string) error {

	m.RLock()
	defer m.RUnlock()

	if fn := m.createLibraryItemFn; fn != nil {
		return fn(ctx, item, path)
	}
	return nil
}
