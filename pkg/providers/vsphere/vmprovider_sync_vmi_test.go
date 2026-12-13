// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vsphere_test

import (
	"errors"
	"fmt"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	imgregv1a1 "github.com/vmware-tanzu/image-registry-operator-api/api/v1alpha1"
	imgregv1 "github.com/vmware-tanzu/image-registry-operator-api/api/v1alpha2"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgerr "github.com/vmware-tanzu/vm-operator/pkg/errors"
	"github.com/vmware-tanzu/vm-operator/pkg/providers"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/contentlibrary"
	"github.com/vmware-tanzu/vm-operator/pkg/util"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

var _ = Describe("SyncVirtualMachineImage", func() {
	var (
		ctx        *builder.TestContextForVCSim
		testConfig builder.VCSimTestConfig
		vmProvider providers.VirtualMachineProviderInterface
	)

	BeforeEach(func() {
		testConfig.WithContentLibrary = true
		ctx = suite.NewTestContextForVCSim(testConfig)
		vmProvider = vsphere.NewVSphereVMProviderFromClient(ctx, ctx.Client, ctx.Recorder)
	})

	AfterEach(func() {
		ctx.AfterEach()
	})

	When("content library item is an unexpected K8s object type", func() {
		It("should return an error", func() {
			err := vmProvider.SyncVirtualMachineImage(ctx, &imgregv1a1.ContentLibrary{}, &vmopv1.VirtualMachineImage{})
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring(fmt.Sprintf("unexpected content library item K8s object type %T", &imgregv1a1.ContentLibrary{})))
		})
	})

	When("content library item is a v1alpha2 type", func() {
		It("should not return an error", func() {
			err := vmProvider.SyncVirtualMachineImage(ctx, &imgregv1.ContentLibraryItem{}, &vmopv1.VirtualMachineImage{})
			Expect(err).NotTo(HaveOccurred())
		})
	})

	When("content library item is not an OVF type", func() {
		It("should return early without updating VM Image status", func() {
			isoItem := &imgregv1a1.ContentLibraryItem{
				Status: imgregv1a1.ContentLibraryItemStatus{
					Type: imgregv1a1.ContentLibraryItemTypeIso,
				},
			}
			var vmi vmopv1.VirtualMachineImage
			Expect(vmProvider.SyncVirtualMachineImage(ctx, isoItem, &vmi)).To(Succeed())
			Expect(vmi.Status).To(Equal(vmopv1.VirtualMachineImageStatus{}))
		})
	})

	When("content library item is a blob type", func() {
		const (
			blobItemID  = "blob-item-id"
			blobVersion = "v1"
			blobData    = `{"compatibility":{"minHardwareVersion":23},` +
				`"files":[{"name":"vmlinuz","type":"kernel","shared":true}]}`
		)

		var (
			err        error
			cli        imgregv1a1.ContentLibraryItem
			vmi        vmopv1.VirtualMachineImage
			vmicStatus *vmopv1.VirtualMachineImageCacheStatus
			cmData     map[string]string
			vmicName   string
		)

		BeforeEach(func() {
			cli = imgregv1a1.ContentLibraryItem{
				Spec: imgregv1a1.ContentLibraryItemSpec{
					UUID: types.UID(blobItemID),
				},
				Status: imgregv1a1.ContentLibraryItemStatus{
					ContentVersion: blobVersion,
					Type:           imgregv1a1.ContentLibraryItemType("blob"),
				},
			}
			vmi = vmopv1.VirtualMachineImage{
				ObjectMeta: metav1.ObjectMeta{
					Namespace: "my-namespace",
					Name:      "my-vmi",
				},
			}

			vmicName = util.VMIName(blobItemID)
			vmicStatus = &vmopv1.VirtualMachineImageCacheStatus{
				Blob: &vmopv1.VirtualMachineImageCacheBlobStatus{
					ConfigMapName:   vmicName,
					ProviderVersion: blobVersion,
				},
				Conditions: []metav1.Condition{
					{
						Type:   vmopv1.VirtualMachineImageCacheConditionHardwareReady,
						Status: metav1.ConditionTrue,
					},
				},
			}
			cmData = map[string]string{
				contentlibrary.ConfigMapValueKey:          blobData,
				contentlibrary.ConfigMapContentVersionKey: blobVersion,
			}
		})

		JustBeforeEach(func() {
			ns := pkgcfg.FromContext(ctx).PodNamespace
			if cmData != nil {
				Expect(ctx.Client.Create(ctx, &corev1.ConfigMap{
					ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: vmicName},
					Data:       cmData,
				})).To(Succeed())
			}

			vmic := vmopv1.VirtualMachineImageCache{
				ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: vmicName},
			}
			Expect(ctx.Client.Create(ctx, &vmic)).To(Succeed())
			vmic.Status = *vmicStatus
			Expect(ctx.Client.Status().Update(ctx, &vmic)).To(Succeed())

			err = vmProvider.SyncVirtualMachineImage(ctx, &cli, &vmi)
		})

		When("FSS WCP_VMService_FastDeploy is disabled", func() {
			BeforeEach(func() {
				pkgcfg.UpdateContext(ctx, func(config *pkgcfg.Config) {
					config.Features.FastDeploy = false
				})
			})
			It("should skip the item without updating the VMI", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(vmi.Status).To(Equal(vmopv1.VirtualMachineImageStatus{}))
			})
		})

		When("capability supports_podvm_v2 is disabled", func() {
			BeforeEach(func() {
				pkgcfg.UpdateContext(ctx, func(config *pkgcfg.Config) {
					config.Features.FastDeploy = true
					config.Features.PodVMV2 = false
				})
			})
			It("should skip the item without updating the VMI", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(vmi.Status).To(Equal(vmopv1.VirtualMachineImageStatus{}))
			})
		})

		When("FSS WCP_VMService_FastDeploy is enabled", func() {
			BeforeEach(func() {
				pkgcfg.UpdateContext(ctx, func(config *pkgcfg.Config) {
					config.Features.FastDeploy = true
					config.Features.PodVMV2 = true
				})
			})

			It("should set the hardware version from the metadata", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(vmi.Status.HardwareVersion).ToNot(BeNil())
				Expect(*vmi.Status.HardwareVersion).To(Equal(int32(23)))
			})

			When("the type differs in case", func() {
				BeforeEach(func() {
					cli.Status.Type = imgregv1a1.ContentLibraryItemType("BLOB")
				})
				It("should set the hardware version from the metadata", func() {
					Expect(err).ToNot(HaveOccurred())
					Expect(vmi.Status.HardwareVersion).ToNot(BeNil())
					Expect(*vmi.Status.HardwareVersion).To(Equal(int32(23)))
				})
			})

			for _, tc := range []struct {
				name   string
				mutate func(*vmopv1.VirtualMachineImageCacheStatus)
			}{
				{
					name: "the blob status is missing",
					mutate: func(s *vmopv1.VirtualMachineImageCacheStatus) {
						s.Blob = nil
					},
				},
				{
					name: "the cached version does not match the item version",
					mutate: func(s *vmopv1.VirtualMachineImageCacheStatus) {
						s.Blob.ProviderVersion = "stale"
					},
				},
			} {
				When(tc.name, func() {
					BeforeEach(func() {
						tc.mutate(vmicStatus)
					})
					It("should return ErrVMICacheNotReady", func() {
						var e pkgerr.VMICacheNotReadyError
						Expect(errors.As(err, &e)).To(BeTrue())
						Expect(e.Name).To(Equal(vmicName))
						Expect(vmi.Status.HardwareVersion).To(BeNil())
					})
				})
			}

			When("the blob configmap does not exist", func() {
				BeforeEach(func() {
					// A nil map skips creating the ConfigMap.
					cmData = nil
				})
				It("should return ErrVMICacheNotReady", func() {
					Expect(err).To(MatchError(ContainSubstring("failed to get blob configmap")))
					var e pkgerr.VMICacheNotReadyError
					Expect(errors.As(err, &e)).To(BeTrue())
					Expect(e.Name).To(Equal(vmicName))
					Expect(vmi.Status.HardwareVersion).To(BeNil())
				})
			})

			When("the ConfigMap already contains the next version", func() {
				BeforeEach(func() {
					cmData[contentlibrary.ConfigMapContentVersionKey] = "v2"
				})
				It("should wait for matching cache status", func() {
					var e pkgerr.VMICacheNotReadyError
					Expect(errors.As(err, &e)).To(BeTrue())
					Expect(vmi.Status.HardwareVersion).To(BeNil())
				})
			})

			When("the cached metadata cannot be parsed", func() {
				BeforeEach(func() {
					cmData[contentlibrary.ConfigMapValueKey] = "{"
				})
				It("should return an error", func() {
					Expect(err).To(MatchError(ContainSubstring("failed to parse blob metadata")))
				})
			})
		})
	})

	When("content library item is an OVF type", func() {
		// TODO(akutz) Promote this block when the FSS WCP_VMService_FastDeploy is
		//             removed.
		When("FSS WCP_VMService_FastDeploy is enabled", func() {

			var (
				err         error
				cli         imgregv1a1.ContentLibraryItem
				vmi1        vmopv1.VirtualMachineImage
				vmic1       vmopv1.VirtualMachineImageCache
				vmicm1      corev1.ConfigMap
				createVMIC1 bool
			)

			BeforeEach(func() {
				pkgcfg.UpdateContext(ctx, func(config *pkgcfg.Config) {
					config.Features.FastDeploy = true
				})

				cli = imgregv1a1.ContentLibraryItem{
					Spec: imgregv1a1.ContentLibraryItemSpec{
						UUID: types.UID(ctx.ContentLibraryItem1ID),
					},
					Status: imgregv1a1.ContentLibraryItemStatus{
						ContentVersion: "v1",
						Type:           imgregv1a1.ContentLibraryItemTypeOvf,
					},
				}

				vmi1 = vmopv1.VirtualMachineImage{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: "my-namespace",
						Name:      "my-vmi",
					},
				}

				createVMIC1 = true
				vmicName := util.VMIName(ctx.ContentLibraryItem1ID)
				vmic1 = vmopv1.VirtualMachineImageCache{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: pkgcfg.FromContext(ctx).PodNamespace,
						Name:      vmicName,
					},
					Status: vmopv1.VirtualMachineImageCacheStatus{
						OVF: &vmopv1.VirtualMachineImageCacheOVFStatus{
							ConfigMapName:   vmicName,
							ProviderVersion: "v1",
						},
						Conditions: []metav1.Condition{
							{
								Type:   vmopv1.VirtualMachineImageCacheConditionHardwareReady,
								Status: metav1.ConditionTrue,
							},
						},
					},
				}

				vmicm1 = corev1.ConfigMap{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: vmic1.Namespace,
						Name:      vmic1.Name,
					},
					Data: map[string]string{
						"value": ctx.ContentLibraryItem1YAML,
					},
				}
				Expect(ctx.Client.Create(ctx, &vmicm1)).To(Succeed())
			})

			JustBeforeEach(func() {
				if createVMIC1 {
					status := vmic1.Status.DeepCopy()
					Expect(ctx.Client.Create(ctx, &vmic1)).To(Succeed())
					vmic1.Status = *status
					Expect(ctx.Client.Status().Update(ctx, &vmic1)).To(Succeed())
				}
				err = vmProvider.SyncVirtualMachineImage(ctx, &cli, &vmi1)
			})

			When("it fails to createOrPatch the VMICache resource", func() {
				// TODO(akutz) Add interceptors to the vcSim test context so
				//             this can be tested.
				XIt("should return an error", func() {

				})
			})

			assertVMICExists := func(namespace, name string) {
				var (
					obj vmopv1.VirtualMachineImageCache
					key = ctrlclient.ObjectKey{
						Namespace: namespace,
						Name:      name,
					}
				)
				ExpectWithOffset(1, ctx.Client.Get(ctx, key, &obj)).To(Succeed())
			}

			assertVMICNotReady := func(err error, name string) {
				var e pkgerr.VMICacheNotReadyError
				ExpectWithOffset(1, errors.As(err, &e)).To(BeTrue())
				ExpectWithOffset(1, e.Name).To(Equal(name))
			}

			When("OVF condition is False", func() {
				BeforeEach(func() {
					vmic1.Status.Conditions[0].Status = metav1.ConditionFalse
					vmic1.Status.Conditions[0].Message = "fubar"
				})
				It("should return an error", func() {
					Expect(err).To(MatchError("failed to get hardware: fubar: cache not ready"))
				})
			})

			When("OVF is not ready", func() {
				When("condition is missing", func() {
					BeforeEach(func() {
						createVMIC1 = false
					})
					It("should return ErrVMICacheNotReady", func() {
						assertVMICExists(vmic1.Namespace, vmic1.Name)
						assertVMICNotReady(err, vmic1.Name)
					})
				})
				When("condition is unknown", func() {
					BeforeEach(func() {
						vmic1.Status.Conditions[0].Status = metav1.ConditionUnknown
					})
					It("should return ErrVMICacheNotReady", func() {
						assertVMICNotReady(err, vmic1.Name)
					})
				})
				When("status.ovf is nil", func() {
					BeforeEach(func() {
						vmic1.Status.OVF = nil
					})
					It("should return ErrVMICacheNotReady", func() {
						assertVMICNotReady(err, vmic1.Name)
					})
				})
				When("status.ovf.providerVersion does not match expected version", func() {
					BeforeEach(func() {
						vmic1.Status.OVF.ProviderVersion = ""
					})
					It("should return ErrVMICacheNotReady", func() {
						assertVMICNotReady(err, vmic1.Name)
					})
				})
				When("configmap is missing", func() {
					BeforeEach(func() {
						Expect(ctx.Client.Delete(ctx, &vmicm1)).To(Succeed())
					})
					It("should return ErrVMICacheNotReady", func() {
						assertVMICNotReady(err, vmic1.Name)
					})
				})
			})

			When("OVF is ready", func() {
				When("marshaled ovf data is invalid", func() {
					BeforeEach(func() {
						vmicm1.Data["value"] = "invalid"
						Expect(ctx.Client.Update(ctx, &vmicm1)).To(Succeed())
					})
					It("should return an error", func() {
						Expect(err).To(MatchError("failed to unmarshal ovf yaml into envelope: " +
							"error unmarshaling JSON: while decoding JSON: " +
							"json: cannot unmarshal string into Go value of type ovf.Envelope"))
					})
				})
				When("marshaled ovf data is valid", func() {
					It("should return success and update VM Image status accordingly", func() {
						Expect(err).ToNot(HaveOccurred())
						Expect(vmi1.Status.Firmware).To(Equal("efi"))
						Expect(vmi1.Status.HardwareVersion).NotTo(BeNil())
						Expect(*vmi1.Status.HardwareVersion).To(Equal(int32(9)))
						Expect(vmi1.Status.OSInfo.ID).To(Equal("36"))
						Expect(vmi1.Status.OSInfo.Type).To(Equal("otherLinuxGuest"))
						Expect(vmi1.Status.Disks).To(HaveLen(1))
						Expect(vmi1.Status.Disks[0].Limit.String()).To(Equal("30Mi"))
						Expect(vmi1.Status.Disks[0].Requested.String()).To(Equal("30Mi"))
					})
				})

			})
		})

		// TODO(akutz) Remove this block when the FSS WCP_VMService_FastDeploy is
		//             removed.
		When("FSS WCP_VMService_FastDeploy is disabled", func() {

			BeforeEach(func() {
				pkgcfg.UpdateContext(ctx, func(config *pkgcfg.Config) {
					config.Features.FastDeploy = false
				})
			})

			When("it fails to get the OVF envelope", func() {
				It("should return an error", func() {
					cli := &imgregv1a1.ContentLibraryItem{
						Spec: imgregv1a1.ContentLibraryItemSpec{
							// Use an invalid item ID to fail to get the OVF envelope.
							UUID: "invalid-library-ID",
						},
						Status: imgregv1a1.ContentLibraryItemStatus{
							Type: imgregv1a1.ContentLibraryItemTypeOvf,
						},
					}
					err := vmProvider.SyncVirtualMachineImage(ctx, cli, &vmopv1.VirtualMachineImage{})
					Expect(err).To(HaveOccurred())
					Expect(err.Error()).To(ContainSubstring("failed to get OVF envelope for library item \"invalid-library-ID\""))
				})
			})

			When("OVF envelope is nil", func() {
				It("should return an error", func() {
					ovfItem := &imgregv1a1.ContentLibraryItem{
						Spec: imgregv1a1.ContentLibraryItemSpec{
							UUID: types.UID(ctx.ContentLibraryIsoItemID),
						},
						Status: imgregv1a1.ContentLibraryItemStatus{
							Type: imgregv1a1.ContentLibraryItemTypeOvf,
						},
					}
					err := vmProvider.SyncVirtualMachineImage(ctx, ovfItem, &vmopv1.VirtualMachineImage{})
					Expect(err).To(HaveOccurred())
					Expect(err.Error()).To(ContainSubstring(fmt.Sprintf("OVF envelope is nil for library item %q", ctx.ContentLibraryIsoItemID)))
				})
			})

			When("there is a valid OVF envelope", func() {
				It("should return success and update VM Image status accordingly", func() {
					cli := &imgregv1a1.ContentLibraryItem{
						Spec: imgregv1a1.ContentLibraryItemSpec{
							UUID: types.UID(ctx.ContentLibraryItem1ID),
						},
						Status: imgregv1a1.ContentLibraryItemStatus{
							Type: imgregv1a1.ContentLibraryItemTypeOvf,
						},
					}
					var vmi vmopv1.VirtualMachineImage
					Expect(vmProvider.SyncVirtualMachineImage(ctx, cli, &vmi)).To(Succeed())
					Expect(vmi.Status.Firmware).To(Equal("efi"))
					Expect(vmi.Status.HardwareVersion).NotTo(BeNil())
					Expect(*vmi.Status.HardwareVersion).To(Equal(int32(9)))
					Expect(vmi.Status.OSInfo.ID).To(Equal("36"))
					Expect(vmi.Status.OSInfo.Type).To(Equal("otherLinuxGuest"))
					Expect(vmi.Status.Disks).To(HaveLen(1))
					Expect(vmi.Status.Disks[0].Limit.String()).To(Equal("30Mi"))
					Expect(vmi.Status.Disks[0].Requested.String()).To(Equal("30Mi"))
				})
			})
		})
	})
})
