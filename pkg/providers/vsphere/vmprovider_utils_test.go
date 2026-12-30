// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package vsphere_test

import (
	"errors"
	"fmt"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	vimtypes "github.com/vmware/govmomi/vim25/types"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/api/v1alpha6/cloudinit"
	"github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
	"github.com/vmware-tanzu/vm-operator/api/v1alpha6/sysprep"
	"github.com/vmware-tanzu/vm-operator/pkg/conditions"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	pkgerr "github.com/vmware-tanzu/vm-operator/pkg/errors"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere"
	"github.com/vmware-tanzu/vm-operator/pkg/util"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
	pkgvol "github.com/vmware-tanzu/vm-operator/pkg/util/volumes"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

var _ = Describe("Utils", func() {
	var (
		k8sClient   client.Client
		initObjects []client.Object

		vmCtx pkgctx.VirtualMachineContext
	)

	BeforeEach(func() {
		vm := builder.DummyBasicVirtualMachine("test-vm", "dummy-ns")

		vmCtx = pkgctx.VirtualMachineContext{
			Context: pkgcfg.WithConfig(pkgcfg.Config{MaxDeployThreadsOnProvider: 16}),
			Logger:  suite.GetLogger().WithValues("vmName", vm.Name),
			VM:      vm,
		}
	})

	JustBeforeEach(func() {
		k8sClient = builder.NewFakeClient(initObjects...)
	})

	AfterEach(func() {
		k8sClient = nil
		initObjects = nil
	})

	Context("IsVirtualMachineClassReady", func() {
		var class *vmopv1.VirtualMachineClass

		BeforeEach(func() {
			class = builder.DummyVirtualMachineClass("dummy-vm-class")
		})

		assertNotReady := func() {
			ExpectWithOffset(1, vsphere.IsVirtualMachineClassReady(vmCtx, class)).To(BeFalse())
			c := conditions.Get(vmCtx.VM, vmopv1.VirtualMachineConditionClassReady)
			ExpectWithOffset(1, c).ToNot(BeNil())
			ExpectWithOffset(1, c.Status).To(Equal(metav1.ConditionFalse))
			ExpectWithOffset(1, c.Reason).To(Equal(vsphere.ClassNotReadyReason))
		}

		assertReady := func() {
			ExpectWithOffset(1, vsphere.IsVirtualMachineClassReady(vmCtx, class)).To(BeTrue())
			ExpectWithOffset(1, conditions.Get(vmCtx.VM, vmopv1.VirtualMachineConditionClassReady)).To(BeNil())
		}

		It("is ready when the class has the current stamp", func() {
			Expect(class.Annotations).To(HaveKeyWithValue(
				pkgconst.ClassZoneBackfillVersionAnnotationKey,
				pkgconst.ClassZoneBackfillVersion))
			assertReady()
		})

		It("is not ready when the class has no stamp", func() {
			delete(class.Annotations, pkgconst.ClassZoneBackfillVersionAnnotationKey)
			assertNotReady()
		})

		It("is not ready when the class has an older stamp", func() {
			class.Annotations[pkgconst.ClassZoneBackfillVersionAnnotationKey] = "0"
			assertNotReady()
		})

		It("is not ready when the class has no annotations", func() {
			class.Annotations = nil
			assertNotReady()
		})

		It("says it waits for zone data", func() {
			class.Annotations = nil
			assertNotReady()
			c := conditions.Get(vmCtx.VM, vmopv1.VirtualMachineConditionClassReady)
			Expect(c.Message).To(ContainSubstring("zone data"))
		})
	})

	Context("GetVirtualMachineClass", func() {
		var (
			vmClass *vmopv1.VirtualMachineClass
		)

		BeforeEach(func() {
			vmClass = builder.DummyVirtualMachineClass("dummy-vm-class")
			vmClass.Namespace = vmCtx.VM.Namespace
			vmCtx.VM.Spec.ClassName = vmClass.Name
		})

		assertClassExists := func() {
			obj, err := vsphere.GetVirtualMachineClass(vmCtx, k8sClient)
			ExpectWithOffset(1, err).ToNot(HaveOccurred())
			ExpectWithOffset(1, obj).ToNot(BeNil())
		}

		assertClassNotFound := func() {
			obj, err := vsphere.GetVirtualMachineClass(vmCtx, k8sClient)
			ExpectWithOffset(1, err).To(HaveOccurred())
			expectedErrMsg := fmt.Sprintf(
				"virtualmachineclasses.vmoperator.vmware.com %q not found",
				vmCtx.VM.Spec.ClassName)
			ExpectWithOffset(1, err).To(MatchError(expectedErrMsg))
			expectedCondition := []metav1.Condition{
				*conditions.FalseCondition(
					vmopv1.VirtualMachineConditionClassReady,
					"NotFound",
					"%s", expectedErrMsg),
			}
			ExpectWithOffset(1, vmCtx.VM.Status.Conditions).To(
				conditions.MatchConditions(expectedCondition))
			ExpectWithOffset(1, obj).To(Equal(vmopv1.VirtualMachineClass{}))
		}

		When("spec.className is valid", func() {
			When("class exists", func() {
				BeforeEach(func() {
					initObjects = append(initObjects, vmClass)
				})
				Context("FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET", func() {
					When("fss disabled", func() {
						BeforeEach(func() {
							pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
								config.Features.VMImportNewNet = false
							})
						})
						It("should return the class", func() {
							assertClassExists()
						})
					})
					When("fss enabled", func() {
						BeforeEach(func() {
							pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
								config.Features.VMImportNewNet = true
							})
						})
						It("should return the class", func() {
							assertClassExists()
						})
					})
				})
			})
			When("class does not exist", func() {
				Context("FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET", func() {
					When("fss disabled", func() {
						BeforeEach(func() {
							pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
								config.Features.VMImportNewNet = false
							})
						})
						It("should return not found", func() {
							assertClassNotFound()
						})
					})
					When("fss enabled", func() {
						BeforeEach(func() {
							pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
								config.Features.VMImportNewNet = true
							})
						})
						It("should return not found", func() {
							assertClassNotFound()
						})
					})
				})
			})
		})
		When("spec.className is empty", func() {
			BeforeEach(func() {
				vmCtx.VM.Spec.ClassName = ""
			})
			Context("FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET", func() {
				When("fss disabled", func() {
					BeforeEach(func() {
						pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
							config.Features.VMImportNewNet = false
						})
					})
					It("should return not found", func() {
						assertClassNotFound()
					})
				})
				When("fss enabled", func() {
					BeforeEach(func() {
						pkgcfg.SetContext(vmCtx, func(config *pkgcfg.Config) {
							config.Features.VMImportNewNet = true
						})
					})
					When("underlying vm exists", func() {
						BeforeEach(func() {
							vmCtx.MoVM.Config = &vimtypes.VirtualMachineConfigInfo{
								Hardware: vimtypes.VirtualHardware{
									NumCPU:   2,
									MemoryMB: 1024,
								},
							}
						})
						It("should return the class", func() {
							obj, err := vsphere.GetVirtualMachineClass(vmCtx, k8sClient)
							Expect(err).ToNot(HaveOccurred())
							Expect(obj).ToNot(BeNil())
							Expect(obj.Spec.CPU.Default).To(HaveValue(Equal(int32(2))))
							Expect(obj.Spec.Memory.Default.String()).To(Equal("1Gi"))
							configSpec, err := util.UnmarshalConfigSpecFromJSON(obj.Spec.ConfigSpec)
							Expect(err).ToNot(HaveOccurred())
							Expect(configSpec.NumCPUs).To(Equal(int32(2)))
							Expect(configSpec.MemoryMB).To(Equal(int64(1024)))
							Expect(conditions.IsTrue(vmCtx.VM, vmopv1.VirtualMachineConditionClassReady)).To(BeFalse())
						})
					})
					When("underlying vm does not exist", func() {
						It("should return an error", func() {
							obj, err := vsphere.GetVirtualMachineClass(vmCtx, k8sClient)
							Expect(err).To(HaveOccurred())
							Expect(err).To(MatchError("cannot synthesize class from nil ConfigInfo"))
							Expect(obj).To(Equal(vmopv1.VirtualMachineClass{}))
						})
					})
				})
			})
		})
	})

	Context("GetVirtualMachineImageSpecAndStatus", func() {

		var (
			nsVMImage      *vmopv1.VirtualMachineImage
			clusterVMImage *vmopv1.ClusterVirtualMachineImage
		)

		BeforeEach(func() {
			nsVMImage = builder.DummyVirtualMachineImage(builder.DummyVMIName)
			nsVMImage.Namespace = vmCtx.VM.Namespace
			conditions.MarkTrue(nsVMImage, vmopv1.ReadyConditionType)
			clusterVMImage = builder.DummyClusterVirtualMachineImage(builder.DummyCVMIName)
			conditions.MarkTrue(clusterVMImage, vmopv1.ReadyConditionType)
		})

		When("spec.image is nil", func() {

			BeforeEach(func() {
				vmCtx.VM.Spec.Image = nil
			})

			It("returns error and sets condition", func() {
				_, _, _, err := vsphere.GetVirtualMachineImageSpecAndStatus(vmCtx, k8sClient)
				Expect(err).To(HaveOccurred())
				expectedReason := "NotSet"
				expectedMessage := "spec.image is not set; set it to the name of a " +
					"VirtualMachineImage or ClusterVirtualMachineImage " +
					"to create the VM"
				Expect(err.Error()).To(ContainSubstring(expectedReason))
				Expect(err.Error()).To(ContainSubstring(expectedMessage))

				expectedCondition := []metav1.Condition{
					*conditions.FalseCondition(
						vmopv1.VirtualMachineConditionImageReady,
						expectedReason,
						"%s", expectedMessage),
				}
				Expect(vmCtx.VM.Status.Conditions).To(conditions.MatchConditions(expectedCondition))
			})
		})

		When("spec.image.kind is empty", func() {

			BeforeEach(func() {
				vmCtx.VM.Spec.Image.Kind = ""
			})

			When("Neither cluster or namespace scoped VM image exists", func() {

				It("returns error and sets condition", func() {
					_, _, _, err := vsphere.GetVirtualMachineImageSpecAndStatus(vmCtx, k8sClient)
					Expect(err).To(HaveOccurred())
					expectedErrMsg := fmt.Sprintf("no VM image exists for %q in namespace or cluster scope", vmCtx.VM.Spec.Image.Name)
					Expect(err.Error()).To(ContainSubstring(expectedErrMsg))

					expectedCondition := []metav1.Condition{
						*conditions.FalseCondition(vmopv1.VirtualMachineConditionImageReady, "NotFound", "%s", expectedErrMsg),
					}
					Expect(vmCtx.VM.Status.Conditions).To(conditions.MatchConditions(expectedCondition))
				})
			})

			When("Namespace scoped VirtualMachineImage exists and ready", func() {
				BeforeEach(func() {
					initObjects = append(initObjects, nsVMImage)
					vmCtx.VM.Spec.Image.Name = nsVMImage.Name
				})

				It("returns success", func() {
					imgObj, spec, status, err := vsphere.GetVirtualMachineImageSpecAndStatus(vmCtx, k8sClient)
					Expect(err).ToNot(HaveOccurred())
					Expect(imgObj).ToNot(BeNil())
					Expect(imgObj.GetObjectKind().GroupVersionKind().Kind).To(Equal("VirtualMachineImage"))
					Expect(spec).ToNot(BeNil())
					Expect(status).ToNot(BeNil())
					Expect(conditions.IsTrue(vmCtx.VM, vmopv1.VirtualMachineConditionImageReady)).To(BeTrue())
				})
			})

			When("ClusterVirtualMachineImage exists and ready", func() {
				BeforeEach(func() {
					initObjects = append(initObjects, clusterVMImage)
					vmCtx.VM.Spec.Image.Kind = "ClusterVirtualMachineImage"
					vmCtx.VM.Spec.Image.Name = clusterVMImage.Name
				})

				It("returns success", func() {
					imgObj, spec, status, err := vsphere.GetVirtualMachineImageSpecAndStatus(vmCtx, k8sClient)
					Expect(err).ToNot(HaveOccurred())
					Expect(imgObj).ToNot(BeNil())
					Expect(imgObj.GetObjectKind().GroupVersionKind().Kind).To(Equal("ClusterVirtualMachineImage"))
					Expect(spec).ToNot(BeNil())
					Expect(status).ToNot(BeNil())
					Expect(conditions.IsTrue(vmCtx.VM, vmopv1.VirtualMachineConditionImageReady)).To(BeTrue())
				})
			})
		})

		When("spec.image.kind is invalid", func() {

			BeforeEach(func() {
				vmCtx.VM.Spec.Image.Kind = "invalid"
			})

			It("returns error and sets condition", func() {
				_, _, _, err := vsphere.GetVirtualMachineImageSpecAndStatus(vmCtx, k8sClient)
				Expect(err).To(HaveOccurred())
				expectedReason := "UnknownKind"
				expectedErrMsg := fmt.Sprintf("%s: %s", expectedReason, vmCtx.VM.Spec.Image.Kind)
				Expect(err.Error()).To(ContainSubstring(expectedErrMsg))
				expectedCondition := []metav1.Condition{
					*conditions.FalseCondition(vmopv1.VirtualMachineConditionImageReady, expectedReason, "%s", vmCtx.VM.Spec.Image.Kind),
				}
				Expect(vmCtx.VM.Status.Conditions).To(conditions.MatchConditions(expectedCondition))
			})
		})

		When("Neither cluster or namespace scoped VM image exists", func() {

			It("returns error and sets condition", func() {
				_, _, _, err := vsphere.GetVirtualMachineImageSpecAndStatus(vmCtx, k8sClient)
				Expect(err).To(HaveOccurred())
				expectedErrMsg := fmt.Sprintf("virtualmachineimages.vmoperator.vmware.com %q not found", vmCtx.VM.Spec.Image.Name)
				Expect(err.Error()).To(ContainSubstring(expectedErrMsg))

				expectedCondition := []metav1.Condition{
					*conditions.FalseCondition(vmopv1.VirtualMachineConditionImageReady, "NotFound", "%s", expectedErrMsg),
				}
				Expect(vmCtx.VM.Status.Conditions).To(conditions.MatchConditions(expectedCondition))
			})
		})

		When("VM image exists but the image is not ready", func() {
			const expectedErrMsg = "VirtualMachineImage is not ready"

			Context("VM image has the Ready condition set to False", func() {
				const errMsg = "Provider item is not in ready condition"

				BeforeEach(func() {
					conditions.MarkFalse(nsVMImage,
						vmopv1.ReadyConditionType,
						vmopv1.VirtualMachineImageProviderNotReadyReason,
						"%s", errMsg)
					initObjects = append(initObjects, nsVMImage)
					vmCtx.VM.Spec.Image.Name = nsVMImage.Name
				})

				It("returns error and sets VM condition with reason and message from the image", func() {
					_, _, _, err := vsphere.GetVirtualMachineImageSpecAndStatus(vmCtx, k8sClient)
					Expect(err).To(HaveOccurred())
					Expect(err.Error()).To(ContainSubstring(expectedErrMsg))

					imageReadyCond := conditions.Get(nsVMImage, vmopv1.ReadyConditionType)
					Expect(imageReadyCond).ToNot(BeNil())

					c := conditions.Get(vmCtx.VM, vmopv1.VirtualMachineConditionImageReady)
					Expect(c).ToNot(BeNil())
					Expect(c.Status).To(Equal(metav1.ConditionFalse))
					Expect(c.Reason).To(Equal(imageReadyCond.Reason))
					Expect(c.Message).To(Equal(errMsg))
				})
			})

			Context("VM image does not have the Ready condition", func() {
				reason := "NotReady"

				BeforeEach(func() {
					conditions.Delete(nsVMImage, vmopv1.ReadyConditionType)
					initObjects = append(initObjects, nsVMImage)
					vmCtx.VM.Spec.Image.Name = nsVMImage.Name
				})

				It("returns error and sets VM condition with reason and message from the image", func() {
					_, _, _, err := vsphere.GetVirtualMachineImageSpecAndStatus(vmCtx, k8sClient)
					Expect(err).To(HaveOccurred())
					Expect(err.Error()).To(ContainSubstring(expectedErrMsg))

					expectedCondition := []metav1.Condition{
						*conditions.FalseCondition(
							vmopv1.VirtualMachineConditionImageReady, reason, expectedErrMsg),
					}
					Expect(vmCtx.VM.Status.Conditions).To(conditions.MatchConditions(expectedCondition))
				})
			})

		})

		When("Namespace scoped VirtualMachineImage exists and ready", func() {
			BeforeEach(func() {
				initObjects = append(initObjects, nsVMImage)
				vmCtx.VM.Spec.Image.Name = nsVMImage.Name
			})

			It("returns success", func() {
				imgObj, spec, status, err := vsphere.GetVirtualMachineImageSpecAndStatus(vmCtx, k8sClient)
				Expect(err).ToNot(HaveOccurred())
				Expect(imgObj).ToNot(BeNil())
				Expect(imgObj.GetObjectKind().GroupVersionKind().Kind).To(Equal("VirtualMachineImage"))
				Expect(spec).ToNot(BeNil())
				Expect(status).ToNot(BeNil())
				Expect(conditions.IsTrue(vmCtx.VM, vmopv1.VirtualMachineConditionImageReady)).To(BeTrue())
			})
		})

		When("ClusterVirtualMachineImage exists and ready", func() {
			BeforeEach(func() {
				initObjects = append(initObjects, clusterVMImage)
				vmCtx.VM.Spec.Image.Kind = "ClusterVirtualMachineImage"
				vmCtx.VM.Spec.Image.Name = clusterVMImage.Name
			})

			It("returns success", func() {
				imgObj, spec, status, err := vsphere.GetVirtualMachineImageSpecAndStatus(vmCtx, k8sClient)
				Expect(err).ToNot(HaveOccurred())
				Expect(imgObj).ToNot(BeNil())
				Expect(imgObj.GetObjectKind().GroupVersionKind().Kind).To(Equal("ClusterVirtualMachineImage"))
				Expect(spec).ToNot(BeNil())
				Expect(status).ToNot(BeNil())
				Expect(conditions.IsTrue(vmCtx.VM, vmopv1.VirtualMachineConditionImageReady)).To(BeTrue())
			})
		})
	})

	Context("GetVirtualMachineBootstrap", func() {
		const dataName = "dummy-vm-bootstrap-data"
		const vAppDataName = "dummy-vm-bootstrap-vapp-data"

		var (
			bootstrapCM     *corev1.ConfigMap
			bootstrapSecret *corev1.Secret
			bootstrapVAppCM *corev1.ConfigMap
		)

		BeforeEach(func() {
			bootstrapCM = &corev1.ConfigMap{
				ObjectMeta: metav1.ObjectMeta{
					Name:      dataName,
					Namespace: vmCtx.VM.Namespace,
				},
				Data: map[string]string{
					"foo": "bar",
				},
			}

			bootstrapSecret = &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{
					Name:      dataName,
					Namespace: vmCtx.VM.Namespace,
				},
				Data: map[string][]byte{
					"foo1": []byte("bar1"),
				},
			}

			bootstrapVAppCM = &corev1.ConfigMap{
				ObjectMeta: metav1.ObjectMeta{
					Name:      vAppDataName,
					Namespace: vmCtx.VM.Namespace,
				},
				Data: map[string]string{
					"foo-vapp": "bar-vapp",
				},
			}
		})

		When("Bootstrap via LinuxPrep", func() {
			Context("Password is set", func() {
				BeforeEach(func() {
					vmCtx.VM.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
						LinuxPrep: &vmopv1.VirtualMachineBootstrapLinuxPrepSpec{},
					}
					vmCtx.VM.Spec.Bootstrap.LinuxPrep.Password = &common.PasswordSecretKeySelector{
						Name: "foobar",
					}
				})

				It("return an error when resources does not exist", func() {
					_, err := vsphere.GetVirtualMachineBootstrap(vmCtx, k8sClient)
					Expect(err).To(HaveOccurred())
					Expect(conditions.IsTrue(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady)).To(BeFalse())
				})

				When("Secret exists", func() {
					BeforeEach(func() {
						initObjects = append(initObjects, bootstrapSecret)
						vmCtx.VM.Spec.Bootstrap.LinuxPrep.Password.Name = bootstrapSecret.Name
						vmCtx.VM.Spec.Bootstrap.LinuxPrep.Password.Key = "foo1"
					})

					It("returns success", func() {
						bsData, err := vsphere.GetVirtualMachineBootstrap(vmCtx, k8sClient)
						Expect(err).ToNot(HaveOccurred())
						Expect(bsData.LinuxPrep).ToNot(BeNil())
						Expect(bsData.LinuxPrep.Password).To(Equal("bar1"))
						Expect(conditions.IsTrue(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady)).To(BeTrue())
					})
				})
			})

			Context("ScriptText is set", func() {
				BeforeEach(func() {
					vmCtx.VM.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
						LinuxPrep: &vmopv1.VirtualMachineBootstrapLinuxPrepSpec{},
					}
					vmCtx.VM.Spec.Bootstrap.LinuxPrep.ScriptText = &common.ValueOrSecretKeySelector{}
					vmCtx.VM.Spec.Bootstrap.LinuxPrep.ScriptText.From = &common.SecretKeySelector{}
					vmCtx.VM.Spec.Bootstrap.LinuxPrep.ScriptText.From.Name = "foobar"
					vmCtx.VM.Spec.Bootstrap.LinuxPrep.ScriptText.From.Key = ""
				})

				It("return an error when resources does not exist", func() {
					_, err := vsphere.GetVirtualMachineBootstrap(vmCtx, k8sClient)
					Expect(err).To(HaveOccurred())
					Expect(conditions.IsTrue(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady)).To(BeFalse())
				})

				When("Secret exists", func() {
					BeforeEach(func() {
						initObjects = append(initObjects, bootstrapSecret)
						vmCtx.VM.Spec.Bootstrap.LinuxPrep.ScriptText.From.Name = bootstrapSecret.Name
						vmCtx.VM.Spec.Bootstrap.LinuxPrep.ScriptText.From.Key = "foo1"
					})

					It("returns success", func() {
						bsData, err := vsphere.GetVirtualMachineBootstrap(vmCtx, k8sClient)
						Expect(err).ToNot(HaveOccurred())
						Expect(bsData.LinuxPrep).ToNot(BeNil())
						Expect(bsData.LinuxPrep.ScriptText).To(Equal("bar1"))
						Expect(conditions.IsTrue(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady)).To(BeTrue())
					})
				})
			})
		})

		When("Bootstrap via CloudInit", func() {
			BeforeEach(func() {
				vmCtx.VM.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
					CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{},
				}
				vmCtx.VM.Spec.Bootstrap.CloudInit.RawCloudConfig = &common.SecretKeySelector{}
				vmCtx.VM.Spec.Bootstrap.CloudInit.RawCloudConfig.Name = dataName
			})

			It("return an error when resources does not exist", func() {
				_, err := vsphere.GetVirtualMachineBootstrap(vmCtx, k8sClient)
				Expect(err).To(HaveOccurred())
				Expect(conditions.IsTrue(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady)).To(BeFalse())
			})

			When("Utilize ConfigMap when V1alpha1ConfigMapTransportAnnotation is set", func() {
				BeforeEach(func() {
					initObjects = append(initObjects, bootstrapCM, bootstrapSecret)
					vmCtx.VM.Annotations = map[string]string{vmopv1.V1alpha1ConfigMapTransportAnnotation: "true"}
				})

				It("returns success", func() {
					bsData, err := vsphere.GetVirtualMachineBootstrap(vmCtx, k8sClient)
					Expect(err).ToNot(HaveOccurred())
					Expect(bsData.Data).To(HaveKeyWithValue("foo", "bar"))
					Expect(conditions.IsTrue(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady)).To(BeTrue())
				})
			})

			When("Secret exists", func() {
				BeforeEach(func() {
					initObjects = append(initObjects, bootstrapCM, bootstrapSecret)
				})

				When("Prefers Secret over ConfigMap", func() {
					It("returns success", func() {
						bsData, err := vsphere.GetVirtualMachineBootstrap(vmCtx, k8sClient)
						Expect(err).ToNot(HaveOccurred())
						// Prefer Secret over ConfigMap.
						Expect(bsData.Data).To(HaveKeyWithValue("foo1", "bar1"))
						Expect(conditions.IsTrue(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady)).To(BeTrue())
					})
				})

				When("v1a1 compat when there is no userdata but ssh-public-keys", func() {
					BeforeEach(func() {
						vmCtx.VM.Spec.Bootstrap.CloudInit.RawCloudConfig.Key = "user-data"
						bootstrapSecret.Data["ssh-public-keys"] = []byte("")
					})

					It("returns success", func() {
						bsData, err := vsphere.GetVirtualMachineBootstrap(vmCtx, k8sClient)
						Expect(err).ToNot(HaveOccurred())
						// Prefer Secret over ConfigMap.
						Expect(bsData.Data).To(HaveKeyWithValue("foo1", "bar1"))
						Expect(conditions.IsTrue(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady)).To(BeTrue())
					})
				})
			})

			When("Secret key fallback for CloudInit", func() {
				const value = "should-fallback-to-this-key"

				BeforeEach(func() {
					cloudInitSecret := &corev1.Secret{
						ObjectMeta: metav1.ObjectMeta{
							Name:      dataName,
							Namespace: vmCtx.VM.Namespace,
						},
						Data: map[string][]byte{
							"value": []byte(value),
						},
					}

					initObjects = append(initObjects, bootstrapCM, cloudInitSecret)

					vmCtx.VM.Spec.Bootstrap.CloudInit.RawCloudConfig = &common.SecretKeySelector{}
					vmCtx.VM.Spec.Bootstrap.CloudInit.RawCloudConfig.Name = dataName
					vmCtx.VM.Spec.Bootstrap.CloudInit.RawCloudConfig.Key = "user-data"
				})

				It("returns success", func() {
					bsData, err := vsphere.GetVirtualMachineBootstrap(vmCtx, k8sClient)
					Expect(err).ToNot(HaveOccurred())
					Expect(bsData.Data).To(HaveKeyWithValue("value", value))
					Expect(conditions.IsTrue(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady)).To(BeTrue())
				})
			})
		})

		When("Bootstrap via RawSysprep", func() {
			BeforeEach(func() {
				vmCtx.VM.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
					Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{},
				}
				vmCtx.VM.Spec.Bootstrap.Sysprep.RawSysprep = &common.SecretKeySelector{}
				vmCtx.VM.Spec.Bootstrap.Sysprep.RawSysprep.Name = dataName
			})

			It("return an error when resource does not exist", func() {
				_, err := vsphere.GetVirtualMachineBootstrap(vmCtx, k8sClient)
				Expect(err).To(HaveOccurred())
				Expect(conditions.IsTrue(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady)).To(BeFalse())
			})

			When("Utilize ConfigMap when V1alpha1ConfigMapTransportAnnotation is set", func() {
				BeforeEach(func() {
					initObjects = append(initObjects, bootstrapCM, bootstrapSecret)
					vmCtx.VM.Annotations = map[string]string{vmopv1.V1alpha1ConfigMapTransportAnnotation: "true"}

				})

				It("returns success", func() {
					bsData, err := vsphere.GetVirtualMachineBootstrap(vmCtx, k8sClient)
					Expect(err).ToNot(HaveOccurred())
					Expect(bsData.Data).To(HaveKeyWithValue("foo", "bar"))
					Expect(conditions.IsTrue(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady)).To(BeTrue())
				})
			})

			When("Secret exists", func() {
				BeforeEach(func() {
					initObjects = append(initObjects, bootstrapCM, bootstrapSecret)
				})

				When("Prefers Secret over ConfigMap", func() {
					It("returns success", func() {
						bsData, err := vsphere.GetVirtualMachineBootstrap(vmCtx, k8sClient)
						Expect(err).ToNot(HaveOccurred())
						Expect(bsData.Data).To(HaveKeyWithValue("foo1", "bar1"))
						Expect(conditions.IsTrue(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady)).To(BeTrue())
					})
				})
			})
		})

		Context("Bootstrap via inline Sysprep", func() {
			anotherKey := "some_other_key"

			BeforeEach(func() {
				vmCtx.VM.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
					Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{},
				}
			})

			Context("for UserData", func() {
				productIDSecretName := "product_id_secret"
				BeforeEach(func() {
					vmCtx.VM.Spec.Bootstrap.Sysprep.Sysprep = &sysprep.Sysprep{
						UserData: sysprep.UserData{
							ProductID: &sysprep.ProductIDSecretKeySelector{
								Name: productIDSecretName,
								Key:  "product_id",
							},
						},
					}
				})

				When("secret is present", func() {
					BeforeEach(func() {
						initObjects = append(initObjects, &corev1.Secret{
							ObjectMeta: metav1.ObjectMeta{
								Name:      productIDSecretName,
								Namespace: vmCtx.VM.Namespace,
							},
							Data: map[string][]byte{
								"product_id": []byte("foo_product_id"),
							},
						})
					})

					It("returns success", func() {
						bsData, err := vsphere.GetVirtualMachineBootstrap(vmCtx, k8sClient)
						Expect(err).ToNot(HaveOccurred())
						Expect(bsData.Sysprep.ProductID).To(Equal("foo_product_id"))
					})

					When("key from selector is not present", func() {
						BeforeEach(func() {
							vmCtx.VM.Spec.Bootstrap.Sysprep.Sysprep.UserData.ProductID.Key = anotherKey
						})

						It("returns an error", func() {
							_, err := vsphere.GetVirtualMachineBootstrap(vmCtx, k8sClient)
							Expect(err).To(HaveOccurred())
							Expect(conditions.IsFalse(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady)).To(BeTrue())
						})
					})
				})

				When("secret is not present", func() {
					It("returns an error", func() {
						_, err := vsphere.GetVirtualMachineBootstrap(vmCtx, k8sClient)
						Expect(err).To(HaveOccurred())
						Expect(conditions.IsFalse(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady)).To(BeTrue())
					})
				})

				When("secret selector is absent", func() {

					BeforeEach(func() {
						vmCtx.VM.Spec.Bootstrap.Sysprep.Sysprep.UserData.FullName = "foo"
						vmCtx.VM.Spec.Bootstrap.Sysprep.Sysprep.UserData.ProductID = nil
					})

					It("does not return an error", func() {
						bsData, err := vsphere.GetVirtualMachineBootstrap(vmCtx, k8sClient)
						Expect(err).ToNot(HaveOccurred())
						Expect(bsData.Sysprep.ProductID).To(Equal(""))
					})
				})
			})

			Context("for GUIUnattended", func() {
				pwdSecretName := "password_secret"

				BeforeEach(func() {
					vmCtx.VM.Spec.Bootstrap.Sysprep.Sysprep = &sysprep.Sysprep{
						GUIUnattended: &sysprep.GUIUnattended{
							AutoLogon: true,
							Password: &sysprep.PasswordSecretKeySelector{
								Name: pwdSecretName,
								Key:  "password",
							},
						},
					}
				})

				When("secret is present", func() {
					BeforeEach(func() {
						initObjects = append(initObjects, &corev1.Secret{
							ObjectMeta: metav1.ObjectMeta{
								Name:      pwdSecretName,
								Namespace: vmCtx.VM.Namespace,
							},
							Data: map[string][]byte{
								"password": []byte("foo_bar123"),
							},
						})
					})

					It("returns success", func() {
						bsData, err := vsphere.GetVirtualMachineBootstrap(vmCtx, k8sClient)
						Expect(err).ToNot(HaveOccurred())
						Expect(bsData.Sysprep.Password).To(Equal("foo_bar123"))
					})

					When("key from selector is not present", func() {
						BeforeEach(func() {
							vmCtx.VM.Spec.Bootstrap.Sysprep.Sysprep.GUIUnattended.Password.Key = anotherKey
						})

						It("returns an error", func() {
							bsData, err := vsphere.GetVirtualMachineBootstrap(vmCtx, k8sClient)
							Expect(err).To(HaveOccurred())
							Expect(conditions.IsFalse(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady)).To(BeTrue())
							Expect(bsData.Sysprep).To(BeNil())
						})
					})
				})

				When("secret is not present", func() {
					It("returns an error", func() {
						bsData, err := vsphere.GetVirtualMachineBootstrap(vmCtx, k8sClient)
						Expect(err).To(HaveOccurred())
						Expect(conditions.IsFalse(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady)).To(BeTrue())
						Expect(bsData.Sysprep).To(BeNil())
					})
				})
			})

			Context("for Identification", func() {
				pwdSecretName := "domain_password_secret"

				BeforeEach(func() {
					vmCtx.VM.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
						DomainName: "foo",
					}
					vmCtx.VM.Spec.Bootstrap.Sysprep.Sysprep = &sysprep.Sysprep{
						Identification: &sysprep.Identification{
							DomainAdminPassword: &sysprep.DomainPasswordSecretKeySelector{
								Name: pwdSecretName,
								Key:  "domain_password",
							},
						},
					}
				})

				When("secret is present", func() {
					BeforeEach(func() {
						initObjects = append(initObjects, &corev1.Secret{
							ObjectMeta: metav1.ObjectMeta{
								Name:      pwdSecretName,
								Namespace: vmCtx.VM.Namespace,
							},
							Data: map[string][]byte{
								"domain_password": []byte("foo_bar_fizz123"),
							},
						})
					})

					It("returns success", func() {
						bsData, err := vsphere.GetVirtualMachineBootstrap(vmCtx, k8sClient)
						Expect(err).ToNot(HaveOccurred())
						Expect(bsData.Sysprep.DomainPassword).To(Equal("foo_bar_fizz123"))
					})

					When("key from selector is not present", func() {
						BeforeEach(func() {
							vmCtx.VM.Spec.Bootstrap.Sysprep.Sysprep.Identification.DomainAdminPassword.Key = anotherKey
						})

						It("returns an error", func() {
							bsData, err := vsphere.GetVirtualMachineBootstrap(vmCtx, k8sClient)
							Expect(err).To(HaveOccurred())
							Expect(conditions.IsFalse(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady)).To(BeTrue())
							Expect(bsData.Sysprep).To(BeNil())
						})
					})
				})

				When("secret is not present", func() {
					It("returns an error", func() {
						bsData, err := vsphere.GetVirtualMachineBootstrap(vmCtx, k8sClient)
						Expect(err).To(HaveOccurred())
						Expect(conditions.IsFalse(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady)).To(BeTrue())
						Expect(bsData.Sysprep).To(BeNil())
					})
				})
			})
		})

		When("Bootstrap with vAppConfig", func() {

			BeforeEach(func() {
				vmCtx.VM.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
					VAppConfig: &vmopv1.VirtualMachineBootstrapVAppConfigSpec{},
				}
				vmCtx.VM.Spec.Bootstrap.VAppConfig.RawProperties = vAppDataName
			})

			It("return an error when resource does not exist", func() {
				_, err := vsphere.GetVirtualMachineBootstrap(vmCtx, k8sClient)
				Expect(err).To(HaveOccurred())
				Expect(conditions.IsTrue(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady)).To(BeFalse())
			})

			When("Utilize ConfigMap when V1alpha1ConfigMapTransportAnnotation is set", func() {
				BeforeEach(func() {
					initObjects = append(initObjects, bootstrapVAppCM)
					vmCtx.VM.Annotations = map[string]string{vmopv1.V1alpha1ConfigMapTransportAnnotation: "true"}

				})

				It("returns success", func() {
					bsData, err := vsphere.GetVirtualMachineBootstrap(vmCtx, k8sClient)
					Expect(err).ToNot(HaveOccurred())
					Expect(bsData.VAppData).To(HaveKeyWithValue("foo-vapp", "bar-vapp"))
					Expect(conditions.IsTrue(vmCtx.VM, vmopv1.VirtualMachineConditionBootstrapReady)).To(BeTrue())
				})
			})

			When("vAppConfig with properties", func() {
				BeforeEach(func() {
					vmCtx.VM.Spec.Bootstrap.VAppConfig.Properties = []common.KeyValueOrSecretKeySelectorPair{
						{
							Value: common.ValueOrSecretKeySelector{
								From: &common.SecretKeySelector{
									Name: vAppDataName,
									Key:  "foo-vapp",
								},
							},
						},
					}

					It("returns success", func() {
						bsData, err := vsphere.GetVirtualMachineBootstrap(vmCtx, k8sClient)
						Expect(err).ToNot(HaveOccurred())
						Expect(bsData.VAppExData).To(HaveKey(vAppDataName))
						data := bsData.VAppExData[vAppDataName]
						Expect(data).To(HaveKeyWithValue("foo-vapp", "bar-vapp"))
					})
				})
			})
		})
	})

	Context("GetVMSetResourcePolicy", func() {

		var (
			vmResourcePolicy *vmopv1.VirtualMachineSetResourcePolicy
		)

		BeforeEach(func() {
			vmResourcePolicy = &vmopv1.VirtualMachineSetResourcePolicy{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "dummy-vm-rp",
					Namespace: vmCtx.VM.Namespace,
				},
				Spec: vmopv1.VirtualMachineSetResourcePolicySpec{
					ResourcePool: vmopv1.ResourcePoolSpec{Name: "fooRP"},
					Folder:       "fooFolder",
				},
			}
		})

		It("returns success when VM does not have SetResourcePolicy", func() {
			if vmCtx.VM.Spec.Reserved == nil {
				vmCtx.VM.Spec.Reserved = &vmopv1.VirtualMachineReservedSpec{}
			}
			vmCtx.VM.Spec.Reserved.ResourcePolicyName = ""
			rp, err := vsphere.GetVMSetResourcePolicy(vmCtx, k8sClient)
			Expect(err).ToNot(HaveOccurred())
			Expect(rp).To(BeNil())
		})

		It("VM SetResourcePolicy does not exist", func() {
			if vmCtx.VM.Spec.Reserved == nil {
				vmCtx.VM.Spec.Reserved = &vmopv1.VirtualMachineReservedSpec{}
			}
			vmCtx.VM.Spec.Reserved.ResourcePolicyName = "bogus"
			rp, err := vsphere.GetVMSetResourcePolicy(vmCtx, k8sClient)
			Expect(err).To(HaveOccurred())
			Expect(rp).To(BeNil())
		})

		When("VM SetResourcePolicy exists", func() {
			BeforeEach(func() {
				initObjects = append(initObjects, vmResourcePolicy)
				if vmCtx.VM.Spec.Reserved == nil {
					vmCtx.VM.Spec.Reserved = &vmopv1.VirtualMachineReservedSpec{}
				}
				vmCtx.VM.Spec.Reserved.ResourcePolicyName = vmResourcePolicy.Name
			})

			It("returns success", func() {
				rp, err := vsphere.GetVMSetResourcePolicy(vmCtx, k8sClient)
				Expect(err).ToNot(HaveOccurred())
				Expect(rp).ToNot(BeNil())
			})
		})
	})

	Context("AddInstanceStorageVolumes", func() {

		var (
			vmClass *vmopv1.VirtualMachineClass
		)

		expectInstanceStorageVolumes := func(
			vm *vmopv1.VirtualMachine,
			isStorage vmopv1.InstanceStorage) {

			ExpectWithOffset(1, isStorage.Volumes).ToNot(BeEmpty())
			isVolumes := vmopv1util.FilterInstanceStorageVolumes(vm)
			ExpectWithOffset(1, isVolumes).To(HaveLen(len(isStorage.Volumes)))

			for _, isVol := range isStorage.Volumes {
				found := false

				for idx, vol := range isVolumes {
					claim := vol.PersistentVolumeClaim.InstanceVolumeClaim
					if claim.StorageClass == isStorage.StorageClass && claim.Size == isVol.Size {
						isVolumes = append(isVolumes[:idx], isVolumes[idx+1:]...)
						found = true
						break
					}
				}

				ExpectWithOffset(1, found).To(BeTrue(), "failed to find instance storage volume for %v", isVol)
			}
		}

		BeforeEach(func() {
			vmClass = builder.DummyVirtualMachineClassGenName()
		})

		When("InstanceStorage FFS is enabled", func() {

			It("VM Class does not contain instance storage volumes", func() {
				is, added := vsphere.AddInstanceStorageVolumes(vmCtx, vmClass.Spec.Hardware.InstanceStorage.GetDefault())
				Expect(is).To(BeFalse())
				Expect(added).To(BeFalse())
				Expect(vmopv1util.FilterInstanceStorageVolumes(vmCtx.VM)).To(BeEmpty())
			})

			When("Instance Volume is added in VM Class", func() {
				BeforeEach(func() {
					vmClass.Spec.Hardware.InstanceStorage = builder.DummyInstanceStoragePolicy()
				})

				It("Instance Volumes should be added", func() {
					is, added := vsphere.AddInstanceStorageVolumes(vmCtx, vmClass.Spec.Hardware.InstanceStorage.GetDefault())
					Expect(is).To(BeTrue())
					Expect(added).To(BeTrue())
					expectInstanceStorageVolumes(vmCtx.VM, vmClass.Spec.Hardware.InstanceStorage.GetDefault())
				})

				It("Instance Storage is already added to VM Spec.Volumes", func() {
					is, added := vsphere.AddInstanceStorageVolumes(vmCtx, vmClass.Spec.Hardware.InstanceStorage.GetDefault())
					Expect(is).To(BeTrue())
					Expect(added).To(BeTrue())

					isVolumesBefore := vmopv1util.FilterInstanceStorageVolumes(vmCtx.VM)
					expectInstanceStorageVolumes(vmCtx.VM, vmClass.Spec.Hardware.InstanceStorage.GetDefault())

					// Instance Storage is already configured, should not patch again
					is, added = vsphere.AddInstanceStorageVolumes(vmCtx, vmClass.Spec.Hardware.InstanceStorage.GetDefault())
					Expect(is).To(BeTrue())
					Expect(added).To(BeFalse())
					isVolumesAfter := vmopv1util.FilterInstanceStorageVolumes(vmCtx.VM)
					Expect(isVolumesAfter).To(HaveLen(len(isVolumesBefore)))
					Expect(isVolumesAfter).To(Equal(isVolumesBefore))
				})
			})
		})
	})

	Context("GetAttachedDiskUuidToPVC", func() {
		const (
			attachedDiskUUID = "dummy-uuid"
		)
		var (
			attachedPVC *corev1.PersistentVolumeClaim
		)

		BeforeEach(func() {
			// Create multiple PVCs to verify only the expected one is returned.
			unusedPVC := builder.DummyPersistentVolumeClaim()
			unusedPVC.Name = "unused-pvc"
			unusedPVC.Namespace = vmCtx.VM.Namespace
			unattachedPVC := builder.DummyPersistentVolumeClaim()
			unattachedPVC.Name = "unattached-pvc"
			unattachedPVC.Namespace = vmCtx.VM.Namespace
			attachedPVC = builder.DummyPersistentVolumeClaim()
			attachedPVC.Name = "attached-pvc"
			attachedPVC.Namespace = vmCtx.VM.Namespace
			initObjects = append(initObjects, unusedPVC, unattachedPVC, attachedPVC)

			volumeInfo := pkgvol.VolumeInfo{
				Disks: []pkgvol.VirtualDiskInfo{
					{
						VirtualDiskInfo: util.VirtualDiskInfo{
							FileName: "[datastore] vm/my-disk-101.vmdk",
							UUID:     attachedDiskUUID,
						},
						Target: vmopv1util.TargetID{
							ControllerType: vmopv1.VirtualControllerTypeSCSI,
							ControllerBus:  0,
							UnitNumber:     0,
						},
					},
				},
				Volumes: map[string]*vmopv1.VirtualMachineVolume{
					"SCSI:0:0": {
						Name: "attached-vol",
						VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
							PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
								PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
									ClaimName: attachedPVC.Name,
								},
							},
						},
						ControllerType:      vmopv1.VirtualControllerTypeSCSI,
						ControllerBusNumber: ptr.To[int32](0),
						UnitNumber:          ptr.To[int32](0),
					},
				},
			}

			vmCtx.Context = pkgvol.WithContext(vmCtx.Context, volumeInfo)
		})

		It("Should return a map of disk uuid to PVCs that are attached to the VM", func() {

			diskUUIDToPVCMap, err := vsphere.GetAttachedDiskUUIDToPVC(vmCtx, k8sClient)
			Expect(err).ToNot(HaveOccurred())
			Expect(diskUUIDToPVCMap).To(HaveLen(1))
			Expect(diskUUIDToPVCMap).To(HaveKey(attachedDiskUUID))
			pvc := diskUUIDToPVCMap[attachedDiskUUID]
			Expect(pvc.Name).To(Equal(attachedPVC.Name))
			Expect(pvc.Namespace).To(Equal(attachedPVC.Namespace))
		})
	})

	Context("GetAttachedClassicDiskUUIDs", func() {

		BeforeEach(func() {
			volumeInfo := pkgvol.VolumeInfo{
				Disks: []pkgvol.VirtualDiskInfo{
					{
						VirtualDiskInfo: util.VirtualDiskInfo{
							FileName: "[datastore] vm/my-disk-102.vmdk",
							UUID:     "attached-classic-disk-uuid",
						},
						Target: vmopv1util.TargetID{
							ControllerType: vmopv1.VirtualControllerTypeSCSI,
							ControllerBus:  0,
							UnitNumber:     1,
						},
					},
					{
						VirtualDiskInfo: util.VirtualDiskInfo{
							FileName: "[datastore] vm/my-disk-101.vmdk",
							UUID:     "attached-pvc-disk-uuid",
						},
						Target: vmopv1util.TargetID{
							ControllerType: vmopv1.VirtualControllerTypeSCSI,
							ControllerBus:  0,
							UnitNumber:     0,
						},
					},
				},
				Volumes: map[string]*vmopv1.VirtualMachineVolume{
					"SCSI:0:0": {
						Name: "attached-vol",
						VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
							PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
								PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
									ClaimName: "attached-pvc-vol",
								},
							},
						},
						ControllerType:      vmopv1.VirtualControllerTypeSCSI,
						ControllerBusNumber: ptr.To[int32](0),
						UnitNumber:          ptr.To[int32](0),
					},
					"SCSI:0:1": {
						Name:                "attached-pvc-vol",
						ControllerType:      vmopv1.VirtualControllerTypeSCSI,
						ControllerBusNumber: ptr.To[int32](0),
						UnitNumber:          ptr.To[int32](1),
					},
				},
			}

			vmCtx.Context = pkgvol.WithContext(vmCtx.Context, volumeInfo)
		})

		It("Should return only the attached classic disk UUID", func() {
			diskUUIDs := vsphere.GetAttachedClassicDiskUUIDs(vmCtx)
			Expect(diskUUIDs).To(HaveLen(1))
			Expect(diskUUIDs).To(HaveKey("attached-classic-disk-uuid"))
		})
	})

	Context("GetAdditionalResourcesForBackup", func() {

		When("VM spec has no bootstrap data set", func() {

			BeforeEach(func() {
				vmCtx.VM.Spec.Bootstrap = nil
			})

			It("Should not return any additional resources for backup", func() {
				resources, err := vsphere.GetAdditionalResourcesForBackup(vmCtx, k8sClient)
				Expect(err).ToNot(HaveOccurred())
				Expect(resources).To(BeEmpty())
			})
		})

		When("VM spec has bootstrap in CloudConfig referencing a Secret object", func() {

			BeforeEach(func() {
				vmCtx.VM.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
					CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{
						CloudConfig: &cloudinit.CloudConfig{
							Users: []cloudinit.User{
								{
									HashedPasswd: &common.SecretKeySelector{
										Name: "dummy-cloud-config-secret",
									},
								},
							},
						},
					},
				}
				initObjects = append(initObjects, &corev1.Secret{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: vmCtx.VM.Namespace,
						Name:      "dummy-cloud-config-secret",
					},
				})
			})

			It("Should return the Secret object as additional resource for backup", func() {
				objects, err := vsphere.GetAdditionalResourcesForBackup(vmCtx, k8sClient)
				Expect(err).ToNot(HaveOccurred())
				Expect(objects).To(HaveLen(1))
				Expect(objects[0].GetName()).To(Equal("dummy-cloud-config-secret"))
				Expect(objects[0].GetObjectKind().GroupVersionKind()).To(Equal(corev1.SchemeGroupVersion.WithKind("Secret")))
			})
		})

		When("VM spec has bootstrap in RawCloudConfig referencing a Secret object", func() {

			BeforeEach(func() {
				vmCtx.VM.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
					CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{
						RawCloudConfig: &common.SecretKeySelector{
							Name: "dummy-raw-cloud-secret",
						},
					},
				}
				initObjects = append(initObjects, &corev1.Secret{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: vmCtx.VM.Namespace,
						Name:      "dummy-raw-cloud-secret",
					},
				})
			})

			It("Should return the Secret object as additional resource for backup", func() {
				objects, err := vsphere.GetAdditionalResourcesForBackup(vmCtx, k8sClient)
				Expect(err).ToNot(HaveOccurred())
				Expect(objects).To(HaveLen(1))
				Expect(objects[0].GetName()).To(Equal("dummy-raw-cloud-secret"))
				Expect(objects[0].GetObjectKind().GroupVersionKind()).To(Equal(corev1.SchemeGroupVersion.WithKind("Secret")))
			})
		})

		When("VM spec has bootstrap in RawCloudConfig referencing a ConfigMap object", func() {

			BeforeEach(func() {
				vmCtx.VM.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
					CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{
						RawCloudConfig: &common.SecretKeySelector{
							Name: "dummy-raw-cloud-config-map",
						},
					},
				}
				initObjects = append(initObjects, &corev1.ConfigMap{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: vmCtx.VM.Namespace,
						Name:      "dummy-raw-cloud-config-map",
					},
				})
			})

			It("Should return the ConfigMap object as additional resource for backup", func() {
				objects, err := vsphere.GetAdditionalResourcesForBackup(vmCtx, k8sClient)
				Expect(err).ToNot(HaveOccurred())
				Expect(objects).To(HaveLen(1))
				Expect(objects[0].GetName()).To(Equal("dummy-raw-cloud-config-map"))
				Expect(objects[0].GetObjectKind().GroupVersionKind()).To(Equal(corev1.SchemeGroupVersion.WithKind("ConfigMap")))
			})
		})

		When("VM spec has bootstrap in Sysprep referencing a Secret object", func() {

			BeforeEach(func() {
				vmCtx.VM.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
					Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{
						Sysprep: &sysprep.Sysprep{
							UserData: sysprep.UserData{
								ProductID: &sysprep.ProductIDSecretKeySelector{
									Name: "dummy-sysprep-secret",
								},
							},
						},
					},
				}
				initObjects = append(initObjects, &corev1.Secret{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: vmCtx.VM.Namespace,
						Name:      "dummy-sysprep-secret",
					},
				})
			})

			It("Should return the Secret object as additional resource for backup", func() {
				objects, err := vsphere.GetAdditionalResourcesForBackup(vmCtx, k8sClient)
				Expect(err).ToNot(HaveOccurred())
				Expect(objects).To(HaveLen(1))
				Expect(objects[0].GetName()).To(Equal("dummy-sysprep-secret"))
				Expect(objects[0].GetObjectKind().GroupVersionKind()).To(Equal(corev1.SchemeGroupVersion.WithKind("Secret")))
			})
		})

		When("VM spec has bootstrap in RawSysprep referencing a Secret object", func() {

			BeforeEach(func() {
				vmCtx.VM.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
					Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{
						RawSysprep: &common.SecretKeySelector{
							Name: "dummy-raw-sysprep-secret",
						},
					},
				}
				initObjects = append(initObjects, &corev1.Secret{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: vmCtx.VM.Namespace,
						Name:      "dummy-raw-sysprep-secret",
					},
				})
			})

			It("Should return the Secret object as additional resource for backup", func() {
				objects, err := vsphere.GetAdditionalResourcesForBackup(vmCtx, k8sClient)
				Expect(err).ToNot(HaveOccurred())
				Expect(objects).To(HaveLen(1))
				Expect(objects[0].GetName()).To(Equal("dummy-raw-sysprep-secret"))
				Expect(objects[0].GetObjectKind().GroupVersionKind()).To(Equal(corev1.SchemeGroupVersion.WithKind("Secret")))
			})
		})

		When("VM spec has bootstrap in RawSysprep referencing a ConfigMap object", func() {

			BeforeEach(func() {
				vmCtx.VM.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
					Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{
						RawSysprep: &common.SecretKeySelector{
							Name: "dummy-raw-sysprep-config-map",
						},
					},
				}
				initObjects = append(initObjects, &corev1.ConfigMap{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: vmCtx.VM.Namespace,
						Name:      "dummy-raw-sysprep-config-map",
					},
				})
			})

			It("Should return the ConfigMap object as additional resource for backup", func() {
				objects, err := vsphere.GetAdditionalResourcesForBackup(vmCtx, k8sClient)
				Expect(err).ToNot(HaveOccurred())
				Expect(objects).To(HaveLen(1))
				Expect(objects[0].GetName()).To(Equal("dummy-raw-sysprep-config-map"))
				Expect(objects[0].GetObjectKind().GroupVersionKind()).To(Equal(corev1.SchemeGroupVersion.WithKind("ConfigMap")))
			})
		})

		When("VM spec has bootstrap in LinuxPrep referencing a Secret object", func() {

			BeforeEach(func() {
				vmCtx.VM.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
					LinuxPrep: &vmopv1.VirtualMachineBootstrapLinuxPrepSpec{
						Password: &common.PasswordSecretKeySelector{
							Name: "dummy-linuxprep-secret",
						},
					},
				}
				initObjects = append(initObjects, &corev1.Secret{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: vmCtx.VM.Namespace,
						Name:      "dummy-linuxprep-secret",
					},
				})
			})

			It("Should return the Secret object as additional resource for backup", func() {
				objects, err := vsphere.GetAdditionalResourcesForBackup(vmCtx, k8sClient)
				Expect(err).ToNot(HaveOccurred())
				Expect(objects).To(HaveLen(1))
				Expect(objects[0].GetName()).To(Equal("dummy-linuxprep-secret"))
				Expect(objects[0].GetObjectKind().GroupVersionKind()).To(Equal(corev1.SchemeGroupVersion.WithKind("Secret")))
			})
		})

		When("VM spec has bootstrap in VAppConfig Properties referencing a Secret object", func() {

			BeforeEach(func() {
				vmCtx.VM.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
					VAppConfig: &vmopv1.VirtualMachineBootstrapVAppConfigSpec{
						Properties: []common.KeyValueOrSecretKeySelectorPair{
							{
								Value: common.ValueOrSecretKeySelector{
									From: &common.SecretKeySelector{
										Name: "dummy-vapp-config-property-secret",
										Key:  "foo",
									},
								},
							},
							{
								Value: common.ValueOrSecretKeySelector{
									From: &common.SecretKeySelector{
										Name: "dummy-vapp-config-property-secret",
										Key:  "bar",
									},
								},
							},
						},
					},
				}
				initObjects = append(initObjects, &corev1.Secret{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: vmCtx.VM.Namespace,
						Name:      "dummy-vapp-config-property-secret",
					},
				})
			})

			It("Should return the Secret object as additional resource for backup", func() {
				objects, err := vsphere.GetAdditionalResourcesForBackup(vmCtx, k8sClient)
				Expect(err).ToNot(HaveOccurred())
				Expect(objects).To(HaveLen(1))
				Expect(objects[0].GetName()).To(Equal("dummy-vapp-config-property-secret"))
				Expect(objects[0].GetObjectKind().GroupVersionKind()).To(Equal(corev1.SchemeGroupVersion.WithKind("Secret")))
			})
		})

		When("VM spec has bootstrap in VAppConfig RawProperties referencing a Secret object", func() {

			BeforeEach(func() {
				vmCtx.VM.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
					VAppConfig: &vmopv1.VirtualMachineBootstrapVAppConfigSpec{
						RawProperties: "dummy-raw-vapp-config-secret",
					},
				}
				initObjects = append(initObjects, &corev1.Secret{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: vmCtx.VM.Namespace,
						Name:      "dummy-raw-vapp-config-secret",
					},
				})
			})

			It("Should return the Secret object as additional resource for backup", func() {
				objects, err := vsphere.GetAdditionalResourcesForBackup(vmCtx, k8sClient)
				Expect(err).ToNot(HaveOccurred())
				Expect(objects).To(HaveLen(1))
				Expect(objects[0].GetName()).To(Equal("dummy-raw-vapp-config-secret"))
				Expect(objects[0].GetObjectKind().GroupVersionKind()).To(Equal(corev1.SchemeGroupVersion.WithKind("Secret")))
			})
		})

		When("VM spec has bootstrap in VAppConfig RawProperties referencing a ConfigMap object", func() {

			BeforeEach(func() {
				vmCtx.VM.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
					VAppConfig: &vmopv1.VirtualMachineBootstrapVAppConfigSpec{
						RawProperties: "dummy-raw-vapp-config-config-map",
					},
				}
				initObjects = append(initObjects, &corev1.ConfigMap{
					ObjectMeta: metav1.ObjectMeta{
						Namespace: vmCtx.VM.Namespace,
						Name:      "dummy-raw-vapp-config-config-map",
					},
				})
			})

			It("Should return the Secret object as additional resource for backup", func() {
				objects, err := vsphere.GetAdditionalResourcesForBackup(vmCtx, k8sClient)
				Expect(err).ToNot(HaveOccurred())
				Expect(objects).To(HaveLen(1))
				Expect(objects[0].GetName()).To(Equal("dummy-raw-vapp-config-config-map"))
				Expect(objects[0].GetObjectKind().GroupVersionKind()).To(Equal(corev1.SchemeGroupVersion.WithKind("ConfigMap")))
			})
		})
	})

	Context("GetVMClassConfigSpec", func() {
		It("treats a nil or empty class ConfigSpec as an empty spec", func() {
			for _, raw := range [][]byte{nil, {}} {
				configSpec, err := vsphere.GetVMClassConfigSpec(vmCtx, raw)
				Expect(err).ToNot(HaveOccurred())
				Expect(configSpec).To(Equal(vimtypes.VirtualMachineConfigSpec{}))
			}
		})
	})

	Context("GetProjectedVMClassConfigSpec", func() {
		It("renders typed compute presets into the update and resize ConfigSpec", func() {
			spec := &vmopv1.VirtualMachineClassSpec{
				ConfigSpec:     []byte(`{"_typeName":"VirtualMachineConfigSpec","annotation":"keep"}`),
				CPUAdvanced:    &vmopv1.VirtualMachineClassCPUAdvancedPolicy{HotAddEnabled: vmopv1.FixedClassBool(true)},
				MemoryAdvanced: &vmopv1.VirtualMachineClassMemoryAdvancedPolicy{HotAddEnabled: vmopv1.FixedClassBool(false)},
			}
			configSpec, err := vsphere.GetProjectedVMClassConfigSpec(vmCtx, spec)
			Expect(err).ToNot(HaveOccurred())
			Expect(configSpec.Annotation).To(Equal("keep"))
			Expect(configSpec.CpuHotAddEnabled).To(Equal(ptr.To(true)))
			Expect(configSpec.MemoryHotAddEnabled).To(Equal(ptr.To(false)))
		})

		It("matches the raw ConfigSpec for a class without typed presets", func() {
			spec := &vmopv1.VirtualMachineClassSpec{
				ConfigSpec: []byte(`{"_typeName":"VirtualMachineConfigSpec","numCPUs":2}`),
			}
			configSpec, err := vsphere.GetProjectedVMClassConfigSpec(vmCtx, spec)
			Expect(err).ToNot(HaveOccurred())
			expected, err := vsphere.GetVMClassConfigSpec(vmCtx, spec.ConfigSpec)
			Expect(err).ToNot(HaveOccurred())
			Expect(configSpec).To(Equal(expected))
		})

		It("returns an error for a preset it cannot render, as other ConfigSpec errors", func() {
			spec := &vmopv1.VirtualMachineClassSpec{
				ConfigSpec:  []byte(`{"_typeName":"VirtualMachineConfigSpec","flags":1}`),
				CPUAdvanced: &vmopv1.VirtualMachineClassCPUAdvancedPolicy{IOMMUEnabled: vmopv1.FixedClassBool(true)},
			}
			_, err := vsphere.GetProjectedVMClassConfigSpec(vmCtx, spec)
			Expect(err).To(MatchError(ContainSubstring("failed to project class presets")))
		})

		It("returns an empty ConfigSpec for a class with neither", func() {
			configSpec, err := vsphere.GetProjectedVMClassConfigSpec(vmCtx, &vmopv1.VirtualMachineClassSpec{})
			Expect(err).ToNot(HaveOccurred())
			Expect(configSpec).To(Equal(vimtypes.VirtualMachineConfigSpec{}))
		})
	})

	Context("GetVMClassConfigSpecFromClassName", func() {
		var (
			vmClass *vmopv1.VirtualMachineClass
		)

		BeforeEach(func() {
			vmClass = builder.DummyVirtualMachineClass("test-vm-class")
			vmClass.Namespace = vmCtx.VM.Namespace
		})

		When("className is empty", func() {
			It("returns empty config spec", func() {
				configSpec, err := vsphere.GetVMClassConfigSpecFromClassName(
					vmCtx, k8sClient, "", vmCtx.VM.Namespace)
				Expect(err).ToNot(HaveOccurred())
				Expect(configSpec).To(Equal(vimtypes.VirtualMachineConfigSpec{}))
			})
		})

		When("VM Class does not exist", func() {
			It("returns an error", func() {
				configSpec, err := vsphere.GetVMClassConfigSpecFromClassName(
					vmCtx, k8sClient, "non-existent-class", vmCtx.VM.Namespace)
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring("failed to get VM Class"))
				Expect(configSpec).To(Equal(vimtypes.VirtualMachineConfigSpec{}))
			})
		})

		When("VM Class exists with ConfigSpec", func() {
			BeforeEach(func() {
				configSpecJSON, err := util.MarshalConfigSpecToJSON(vimtypes.VirtualMachineConfigSpec{
					Name:     "test-vm",
					NumCPUs:  2,
					MemoryMB: 2048,
				})
				Expect(err).ToNot(HaveOccurred())
				vmClass.Spec.ConfigSpec = configSpecJSON
				initObjects = append(initObjects, vmClass)
			})

			It("returns config spec from ConfigSpec field", func() {
				configSpec, err := vsphere.GetVMClassConfigSpecFromClassName(
					vmCtx, k8sClient, vmClass.Name, vmCtx.VM.Namespace)
				Expect(err).ToNot(HaveOccurred())
				Expect(configSpec.Name).To(Equal("test-vm"))
				Expect(configSpec.NumCPUs).To(Equal(int32(2)))
				Expect(configSpec.MemoryMB).To(Equal(int64(2048)))
			})
		})

		When("VM Class exists without ConfigSpec", func() {
			BeforeEach(func() {
				vmClass.Spec.ConfigSpec = nil
				initObjects = append(initObjects, vmClass)
			})

			It("returns config spec from hardware devices", func() {
				configSpec, err := vsphere.GetVMClassConfigSpecFromClassName(
					vmCtx, k8sClient, vmClass.Name, vmCtx.VM.Namespace)
				Expect(err).ToNot(HaveOccurred())
				Expect(configSpec).ToNot(BeNil())
			})
		})
	})

	Context("GetConfigSpecFromOVFCache", func() {
		var (
			vmiCache     *vmopv1.VirtualMachineImageCache
			ovfConfigMap *corev1.ConfigMap
		)

		BeforeEach(func() {
			vmiCache = &vmopv1.VirtualMachineImageCache{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-vmi-cache",
					Namespace: vmCtx.VM.Namespace,
				},
				Status: vmopv1.VirtualMachineImageCacheStatus{
					OVF: &vmopv1.VirtualMachineImageCacheOVFStatus{
						ConfigMapName: "test-ovf-configmap",
					},
				},
			}

			ovfConfigMap = &corev1.ConfigMap{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-ovf-configmap",
					Namespace: vmCtx.VM.Namespace,
				},
				Data: map[string]string{
					"value": `virtualSystem:
  id: vm
  name: test-vm
  virtualHardwareSection:
  - item:
    - allocationUnits: hertz * 10^6
      description: Number of Virtual CPUs
      elementName: 2 virtual CPU(s)
      instanceID: "1"
      resourceType: 3
      virtualQuantity: 2
    - allocationUnits: byte * 2^20
      description: Memory Size
      elementName: 2048MB of memory
      instanceID: "2"
      resourceType: 4
      virtualQuantity: 2048
    system:
      elementName: Virtual Hardware Family
      instanceID: "0"
      virtualSystemIdentifier: test-vm
      virtualSystemType: vmx-13`,
				},
			}
		})

		When("OVF ConfigMap does not exist", func() {
			It("returns an error", func() {
				configSpec, err := vsphere.GetConfigSpecFromOVFCache(
					vmCtx, k8sClient, *vmiCache)
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring("failed to get ovf configmap"))
				Expect(configSpec).To(Equal(vimtypes.VirtualMachineConfigSpec{}))
			})
		})

		When("OVF ConfigMap exists with valid data", func() {
			BeforeEach(func() {
				initObjects = append(initObjects, ovfConfigMap)
			})

			It("returns config spec from OVF", func() {
				configSpec, err := vsphere.GetConfigSpecFromOVFCache(
					vmCtx, k8sClient, *vmiCache)
				// Verify the function successfully parses the OVF ConfigMap
				Expect(err).ToNot(HaveOccurred())
				Expect(configSpec).ToNot(BeNil())
			})
		})
	})

	Context("GetBlobMetadataFromCache", func() {
		const md = `{
  "files": [
    {"name": "vmlinuz", "type": "kernel", "shared": true},
    {"name": "initrd.img", "type": "initrd", "shared": true, "order": 1}
  ],
  "directBoot": {"cmdline": ["console=ttyS0"]}
}`

		var vmiCache vmopv1.VirtualMachineImageCache

		BeforeEach(func() {
			vmiCache = vmopv1.VirtualMachineImageCache{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "vmic",
					Namespace: vmCtx.VM.Namespace,
				},
				Status: vmopv1.VirtualMachineImageCacheStatus{
					Blob: &vmopv1.VirtualMachineImageCacheBlobStatus{
						ConfigMapName:   "vmic-md",
						ProviderVersion: "v1",
					},
				},
			}
		})

		When("status.blob is unset", func() {
			It("returns a not ready error", func() {
				vmiCache.Status.Blob = nil
				_, err := vsphere.GetBlobMetadataFromCache(vmCtx, k8sClient, vmiCache)
				var e pkgerr.VMICacheNotReadyError
				Expect(errors.As(err, &e)).To(BeTrue())
			})
		})

		When("the ConfigMap does not exist", func() {
			It("returns a not ready error", func() {
				_, err := vsphere.GetBlobMetadataFromCache(vmCtx, k8sClient, vmiCache)
				var e pkgerr.VMICacheNotReadyError
				Expect(errors.As(err, &e)).To(BeTrue())
			})
		})

		When("the ConfigMap holds invalid metadata", func() {
			BeforeEach(func() {
				initObjects = append(initObjects, &corev1.ConfigMap{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "vmic-md",
						Namespace: vmCtx.VM.Namespace,
					},
					Data: map[string]string{"value": "{}", "contentVersion": "v1"},
				})
			})

			It("returns a parse error", func() {
				_, err := vsphere.GetBlobMetadataFromCache(vmCtx, k8sClient, vmiCache)
				Expect(err).To(MatchError(ContainSubstring("exactly one kernel")))
			})
		})

		When("the ConfigMap holds the metadata of another version", func() {
			BeforeEach(func() {
				initObjects = append(initObjects, &corev1.ConfigMap{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "vmic-md",
						Namespace: vmCtx.VM.Namespace,
					},
					Data: map[string]string{"value": md, "contentVersion": "v2"},
				})
			})

			It("returns a not ready error", func() {
				_, err := vsphere.GetBlobMetadataFromCache(vmCtx, k8sClient, vmiCache)
				var e pkgerr.VMICacheNotReadyError
				Expect(errors.As(err, &e)).To(BeTrue())
				Expect(e.Name).To(Equal("vmic"))
			})
		})

		When("the ConfigMap holds valid metadata", func() {
			BeforeEach(func() {
				initObjects = append(initObjects, &corev1.ConfigMap{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "vmic-md",
						Namespace: vmCtx.VM.Namespace,
					},
					Data: map[string]string{"value": md, "contentVersion": "v1"},
				})
			})

			It("returns the parsed metadata", func() {
				m, err := vsphere.GetBlobMetadataFromCache(vmCtx, k8sClient, vmiCache)
				Expect(err).ToNot(HaveOccurred())
				Expect(m.Kernel().Name).To(Equal("vmlinuz"))
				Expect(m.Initrds()).To(HaveLen(1))
				Expect(m.DirectBoot.Cmdline).To(Equal([]string{"console=ttyS0"}))
			})
		})
	})

	Context("GetVirtualMachineImageCache", func() {
		var (
			vmiCache     *vmopv1.VirtualMachineImageCache
			itemID       string
			itemVersion  string
			imageType    string
			podNamespace string
		)

		BeforeEach(func() {
			itemID = "test-item-id"
			itemVersion = "1.0.0"
			imageType = "ovf"
			podNamespace = vmCtx.VM.Namespace

			vmiCache = &vmopv1.VirtualMachineImageCache{
				ObjectMeta: metav1.ObjectMeta{
					Name:      util.VMIName(itemID),
					Namespace: podNamespace,
				},
				Status: vmopv1.VirtualMachineImageCacheStatus{
					OVF: &vmopv1.VirtualMachineImageCacheOVFStatus{
						ProviderVersion: itemVersion,
					},
				},
			}
		})

		When("VirtualMachineImageCache does not exist", func() {
			It("returns an error", func() {
				cache, err := vsphere.GetVirtualMachineImageCache(
					vmCtx, k8sClient, itemID, itemVersion, imageType, podNamespace)
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring("failed to get vmi cache object"))
				Expect(cache).To(Equal(vmopv1.VirtualMachineImageCache{}))
			})
		})

		When("VirtualMachineImageCache exists with hardware ready", func() {
			BeforeEach(func() {
				conditions.MarkTrue(vmiCache, vmopv1.VirtualMachineImageCacheConditionHardwareReady)
				initObjects = append(initObjects, vmiCache)
			})

			It("returns the cache", func() {
				cache, err := vsphere.GetVirtualMachineImageCache(
					vmCtx, k8sClient, itemID, itemVersion, imageType, podNamespace)
				Expect(err).ToNot(HaveOccurred())
				Expect(cache.Name).To(Equal(util.VMIName(itemID)))
			})
		})

		When("VirtualMachineImageCache has hardware not ready condition", func() {
			BeforeEach(func() {
				conditions.MarkFalse(vmiCache,
					vmopv1.VirtualMachineImageCacheConditionHardwareReady,
					"NotReady",
					"hardware not ready")
				initObjects = append(initObjects, vmiCache)
			})

			It("returns an error", func() {
				cache, err := vsphere.GetVirtualMachineImageCache(
					vmCtx, k8sClient, itemID, itemVersion, imageType, podNamespace)
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring("failed to get hardware"))
				Expect(cache).To(Equal(vmopv1.VirtualMachineImageCache{}))
			})
		})

		When("VirtualMachineImageCache has no hardware ready condition", func() {
			BeforeEach(func() {
				initObjects = append(initObjects, vmiCache)
			})

			It("returns an error", func() {
				cache, err := vsphere.GetVirtualMachineImageCache(
					vmCtx, k8sClient, itemID, itemVersion, imageType, podNamespace)
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring("hardware not ready"))
				Expect(cache).To(Equal(vmopv1.VirtualMachineImageCache{}))
			})
		})

		When("blob image type", func() {
			BeforeEach(func() {
				imageType = "BLOB"
				vmiCache.Status.OVF = nil
				vmiCache.Status.Blob = &vmopv1.VirtualMachineImageCacheBlobStatus{
					ProviderVersion: itemVersion,
				}
				conditions.MarkTrue(vmiCache, vmopv1.VirtualMachineImageCacheConditionHardwareReady)
			})

			When("status.blob is at the item version", func() {
				BeforeEach(func() {
					initObjects = append(initObjects, vmiCache)
				})

				It("returns the cache", func() {
					cache, err := vsphere.GetVirtualMachineImageCache(
						vmCtx, k8sClient, itemID, itemVersion, imageType, podNamespace)
					Expect(err).ToNot(HaveOccurred())
					Expect(cache.Name).To(Equal(util.VMIName(itemID)))
				})
			})

			When("status.blob is at a stale version", func() {
				BeforeEach(func() {
					vmiCache.Status.Blob.ProviderVersion = "2.0.0"
					initObjects = append(initObjects, vmiCache)
				})

				It("returns a not ready error", func() {
					cache, err := vsphere.GetVirtualMachineImageCache(
						vmCtx, k8sClient, itemID, itemVersion, imageType, podNamespace)
					Expect(err).To(HaveOccurred())
					Expect(err.Error()).To(ContainSubstring("hardware not ready"))
					Expect(cache).To(Equal(vmopv1.VirtualMachineImageCache{}))
				})
			})

			When("status.blob and status.ovf are unset", func() {
				BeforeEach(func() {
					vmiCache.Status.Blob = nil
					initObjects = append(initObjects, vmiCache)
				})

				It("returns a not ready error", func() {
					_, err := vsphere.GetVirtualMachineImageCache(
						vmCtx, k8sClient, itemID, itemVersion, imageType, podNamespace)
					Expect(err).To(HaveOccurred())
					Expect(err.Error()).To(ContainSubstring("hardware not ready"))
				})
			})

			When("hardware is not ready with status.ovf set and status.blob unset", func() {
				BeforeEach(func() {
					vmiCache.Status.Blob = nil
					vmiCache.Status.OVF = &vmopv1.VirtualMachineImageCacheOVFStatus{
						ProviderVersion: itemVersion,
					}
					conditions.MarkFalse(vmiCache,
						vmopv1.VirtualMachineImageCacheConditionHardwareReady,
						"NotReady", "still working")
					initObjects = append(initObjects, vmiCache)
				})

				It("returns the hardware error", func() {
					_, err := vsphere.GetVirtualMachineImageCache(
						vmCtx, k8sClient, itemID, itemVersion, imageType, podNamespace)
					Expect(err).To(HaveOccurred())
					Expect(err.Error()).To(ContainSubstring("failed to get hardware"))
				})
			})

			When("hardware is ready with status.ovf set and status.blob unset", func() {
				BeforeEach(func() {
					vmiCache.Status.Blob = nil
					vmiCache.Status.OVF = &vmopv1.VirtualMachineImageCacheOVFStatus{
						ProviderVersion: itemVersion,
					}
					initObjects = append(initObjects, vmiCache)
				})

				It("returns a not ready error naming both types", func() {
					cache, err := vsphere.GetVirtualMachineImageCache(
						vmCtx, k8sClient, itemID, itemVersion, imageType, podNamespace)
					Expect(err).To(HaveOccurred())
					Expect(err.Error()).To(ContainSubstring("BLOB"))
					Expect(err.Error()).To(ContainSubstring("OVF"))
					var e pkgerr.VMICacheNotReadyError
					Expect(errors.As(err, &e)).To(BeTrue())
					Expect(e.Name).To(Equal(util.VMIName(itemID)))
					Expect(cache).To(Equal(vmopv1.VirtualMachineImageCache{}))
				})
			})
		})

		When("OVF image type with mismatched version", func() {
			BeforeEach(func() {
				conditions.MarkTrue(vmiCache, vmopv1.VirtualMachineImageCacheConditionHardwareReady)
				vmiCache.Status.OVF.ProviderVersion = "2.0.0" // Different version
				initObjects = append(initObjects, vmiCache)
			})

			It("returns an error", func() {
				cache, err := vsphere.GetVirtualMachineImageCache(
					vmCtx, k8sClient, itemID, itemVersion, imageType, podNamespace)
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring("hardware not ready"))
				Expect(cache).To(Equal(vmopv1.VirtualMachineImageCache{}))
			})
		})
	})
})
