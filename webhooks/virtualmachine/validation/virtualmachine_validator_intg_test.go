// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package validation_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/validation/field"
	ctrlclient "sigs.k8s.io/controller-runtime/pkg/client"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	vmopv1common "github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
	"github.com/vmware-tanzu/vm-operator/test/builder"
)

func intgTests() {
	// ValidateCreate calls vmopv1util.GetContextWithWorkloadDomainIsolation,
	// which, when WorkloadDomainIsolation is disabled, assigns a private copy
	// of the config to the webhook's shared context (ctx.Context = ...). After
	// the first create request the webhook therefore no longer reads the
	// suite's config, and later pkgcfg.SetContext(suite, ...) calls in specs
	// have no effect on it. Enabling the feature up front makes that function
	// a no-op so the webhook keeps sharing the suite's config.
	BeforeEach(func() {
		original := pkgcfg.FromContext(suite)
		DeferCleanup(func() {
			pkgcfg.SetContext(suite, func(c *pkgcfg.Config) { *c = original })
		})
		pkgcfg.SetContext(suite, func(c *pkgcfg.Config) {
			c.Features.WorkloadDomainIsolation = true
		})
	})

	Describe("Mutable affinity admission", Serial,
		Label(testlabels.Update, testlabels.EnvTest, testlabels.API, testlabels.Validation, testlabels.Webhook),
		intgTestsMutableAffinity)

	Describe("Resource shares admission",
		Label(testlabels.Create, testlabels.EnvTest, testlabels.API, testlabels.Validation, testlabels.Webhook),
		intgTestsResourceShares)

	Describe(
		"Create",
		Label(
			testlabels.Create,
			testlabels.EnvTest,
			testlabels.API,
			testlabels.Validation,
			testlabels.Webhook,
		),
		intgTestsValidateCreate,
	)
	Describe(
		"Update",
		Label(
			testlabels.Update,
			testlabels.EnvTest,
			testlabels.API,
			testlabels.Validation,
			testlabels.Webhook,
		),
		intgTestsValidateUpdate,
	)
	Describe(
		"Update CD-ROM Controller",
		Serial,
		Label(
			testlabels.Update,
			testlabels.EnvTest,
			testlabels.API,
			testlabels.Validation,
			testlabels.Webhook,
		),
		intgTestsValidateCdromController,
	)
	Describe(
		"Delete",
		Label(
			testlabels.Delete,
			testlabels.EnvTest,
			testlabels.API,
			testlabels.Validation,
			testlabels.Webhook,
		),
		intgTestsValidateDelete,
	)
	Describe(
		"CEL: ipamModes immutability",
		Label(
			testlabels.Update,
			testlabels.EnvTest,
			testlabels.API,
			testlabels.Validation,
			testlabels.Webhook,
		),
		intgTestsValidateIPAMModesImmutability,
	)
	Describe(
		"CEL: portSettingName and externalRef",
		Label(
			testlabels.Create,
			testlabels.EnvTest,
			testlabels.API,
			testlabels.Validation,
			testlabels.Webhook,
		),
		intgTestsValidatePortSettingNameExternalRef,
	)
}

type intgValidatingWebhookContext struct {
	builder.IntegrationTestContext
	vm *vmopv1.VirtualMachine
}

func newIntgValidatingWebhookContext() *intgValidatingWebhookContext {
	ctx := &intgValidatingWebhookContext{
		IntegrationTestContext: *suite.NewIntegrationTestContext(),
	}

	ctx.vm = builder.DummyVirtualMachine()
	ctx.vm.Namespace = ctx.Namespace

	// The storage class is required on create, and it must resolve to a
	// storage policy that is associated with the VM's namespace via a
	// resource quota. The storage class is cluster-scoped, so it is removed
	// explicitly once the spec completes.
	sc := builder.DummyStorageClass()
	sc.Name = dummyDefaultStorageClassName
	quota := builder.DummyResourceQuota(
		ctx.Namespace,
		sc.Name+".storageclass.storage.k8s.io/persistentvolumeclaims")
	Expect(ctrlclient.IgnoreAlreadyExists(
		ctx.Client.Create(ctx, sc))).To(Succeed())
	DeferCleanup(func() {
		Expect(ctx.Client.Delete(ctx, sc)).To(Succeed())
	})
	Expect(ctx.Client.Create(ctx, quota)).To(Succeed())
	ctx.vm.Spec.StorageClass = sc.Name

	// add controller bus number to all volumes to simulate what the mutation
	// webhook would do. We use bus 1 because bus 0 is rejected for CREATE
	// operations.
	setControllerForPVCWithBusNumber(ctx.vm, 1)

	return ctx
}

func intgTestsValidateCreate() {

	var (
		ctx *intgValidatingWebhookContext
	)

	type createArgs struct {
		emptyImage       bool
		emptyImageKind   bool
		invalidImageKind bool
	}

	validateCreate := func(args createArgs, expectedAllowed bool, expectedReason string, expectedErr error) {
		if args.emptyImage {
			ctx.vm.Spec.Image = nil
		}
		if args.emptyImageKind {
			ctx.vm.Spec.Image.Kind = ""
		}
		if args.invalidImageKind {
			ctx.vm.Spec.Image.Kind = invalidKind
		}

		err := ctx.Client.Create(ctx, ctx.vm)
		if expectedAllowed {
			Expect(err).ToNot(HaveOccurred())
		} else {
			Expect(err).To(HaveOccurred())
		}
		if expectedReason != "" {
			Expect(err.Error()).To(ContainSubstring(expectedReason))
		}
	}

	BeforeEach(func() {
		ctx = newIntgValidatingWebhookContext()
	})

	AfterEach(func() {
		ctx.AfterEach()
		ctx = nil
	})

	specPath := field.NewPath("spec")

	DescribeTable("spec.cpu values the Go type cannot hold",
		func(value any) {
			// API servers before Kubernetes 1.36 do not enforce format int32,
			// so the schema needs an explicit maximum.
			obj, err := runtime.DefaultUnstructuredConverter.ToUnstructured(ctx.vm)
			Expect(err).ToNot(HaveOccurred())
			vm := &unstructured.Unstructured{Object: obj}
			vm.SetGroupVersionKind(vmopv1.GroupVersion.WithKind("VirtualMachine"))
			Expect(unstructured.SetNestedField(vm.Object, value, "spec", "cpu")).To(Succeed())
			Expect(ctx.Client.Create(ctx, vm)).To(MatchError(ContainSubstring("spec.cpu")))
		},
		Entry("rejects a string", "4"),
		Entry("rejects a value above int32", int64(2147483648)),
	)

	DescribeTable("create table", validateCreate,
		Entry("should work", createArgs{}, true, "", nil),
		Entry("should not work for empty image", createArgs{emptyImage: true}, false,
			field.Required(specPath.Child("image"), "").Error(), nil),
		Entry("should not work for empty image kind", createArgs{emptyImageKind: true}, false,
			field.Required(specPath.Child("image").Child("kind"), invalidImageKindMsg).Error(), nil),
		Entry("should not work for invalid image kind", createArgs{invalidImageKind: true}, false,
			field.Invalid(specPath.Child("image").Child("kind"), invalidKind, invalidImageKindMsg).Error(), nil),
	)
}

func intgTestsValidateUpdate() {
	const (
		immutableFieldMsg = "field is immutable"
		unsupportedValMsg = "Unsupported value"
		duplicateValMsg   = "Duplicate value"
	)

	var (
		ctx *intgValidatingWebhookContext
		err error
	)

	BeforeEach(func() {
		ctx = newIntgValidatingWebhookContext()

		Expect(ctx.Client.Create(ctx, ctx.vm)).To(Succeed())
	})

	JustBeforeEach(func() {
		err = ctx.Client.Update(suite, ctx.vm)
	})

	AfterEach(func() {
		ctx.AfterEach()
		ctx = nil
	})

	When("update is performed with changed image", func() {
		BeforeEach(func() {
			ctx.vm.Spec.Image.Kind += "-2"
		})

		It("should deny the request", func() {
			Expect(err).To(HaveOccurred())
			expectedPathStr := field.NewPath("spec", "image").String()
			Expect(err.Error()).To(ContainSubstring(expectedPathStr))
			Expect(err.Error()).To(ContainSubstring(immutableFieldMsg))
		})
	})
	When("update is performed with changed image name", func() {
		BeforeEach(func() {
			ctx.vm.Spec.ImageName += "-2"
		})

		It("should deny the request", func() {
			Expect(err).To(HaveOccurred())
			expectedPathStr := field.NewPath("spec", "imageName").String()
			Expect(err.Error()).To(ContainSubstring(expectedPathStr))
			Expect(err.Error()).To(ContainSubstring(immutableFieldMsg))
		})
	})

	When("update is performed with changed storageClass name", func() {
		BeforeEach(func() {
			ctx.vm.Spec.StorageClass += "-2"
		})
		It("should deny the request", func() {
			Expect(err).To(HaveOccurred())
			expectedPath := field.NewPath("spec", "storageClass")
			Expect(err.Error()).To(ContainSubstring(expectedPath.String()))
			Expect(err.Error()).To(ContainSubstring(immutableFieldMsg))
		})
	})

	When("update is performed with changed minimum hardware version", func() {
		BeforeEach(func() {
			ctx.vm.Spec.MinHardwareVersion += 2
		})
		When("vm is powered off", func() {
			BeforeEach(func() {
				ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
			})
			It("should allow the request", func() {
				Expect(err).ToNot(HaveOccurred())
			})
		})
		When("vm is powered on", func() {
			BeforeEach(func() {
				ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
			})
			It("should deny the request", func() {
				Expect(err).To(HaveOccurred())
				expectedPath := field.NewPath("spec", "minHardwareVersion")
				Expect(err.Error()).To(ContainSubstring(expectedPath.String()))
				Expect(err.Error()).To(ContainSubstring("cannot upgrade hardware version unless powered off"))
			})
		})
		When("vm is suspended", func() {
			BeforeEach(func() {
				ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateSuspended
			})
			It("should deny the request", func() {
				Expect(err).To(HaveOccurred())
				expectedPath := field.NewPath("spec", "minHardwareVersion")
				Expect(err.Error()).To(ContainSubstring(expectedPath.String()))
				Expect(err.Error()).To(ContainSubstring("cannot upgrade hardware version unless powered off"))
			})
		})
	})

	When("update is performed with changed cd-rom", func() {
		When("cd-rom image kind is invalid", func() {
			BeforeEach(func() {
				ctx.vm.Spec.Hardware.Cdrom[0].Image.Kind = invalidKind
			})
			It("should deny the request", func() {
				Expect(err).To(HaveOccurred())
				expectedPath := field.NewPath("spec", "hardware", "cdrom[0]", "image", "kind")
				Expect(err.Error()).To(ContainSubstring(expectedPath.String()))
				Expect(err.Error()).To(ContainSubstring(unsupportedValMsg))
			})
		})
		When("cd-rom image name is duplicate with others", func() {
			BeforeEach(func() {
				ctx.vm.Spec.Hardware.Cdrom[0].Image.Name = ctx.vm.Spec.Hardware.Cdrom[1].Image.Name
			})
			It("should deny the request", func() {
				Expect(err).To(HaveOccurred())
				expectedPath := field.NewPath("spec", "hardware", "cdrom[1]", "image", "name")
				Expect(err.Error()).To(ContainSubstring(expectedPath.String()))
				Expect(err.Error()).To(ContainSubstring(duplicateValMsg))
			})
		})
	})

	When("currentSnapshot is updated", func() {
		When("snapshot ref is valid", func() {
			BeforeEach(func() {
				vmSnapshot := builder.DummyVirtualMachineSnapshot(ctx.vm.Namespace, "dummy-vm-snapshot", ctx.vm.Name)

				ctx.vm.Spec.CurrentSnapshotName = vmSnapshot.Name
			})

			It("should allow the request", func() {
				Expect(err).ToNot(HaveOccurred())
			})
		})
		When("currentSnapshotName is empty", func() {
			BeforeEach(func() {
				ctx.vm.Spec.CurrentSnapshotName = ""
			})

			It("should allow the request", func() {
				Expect(err).ToNot(HaveOccurred())
			})
		})
	})

	Context("VirtualMachine update while VM is powered on", func() {
		BeforeEach(func() {
			ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
		})

		When("Volume for PVC is added", func() {
			BeforeEach(func() {
				ctx.vm.Spec.Volumes = append(ctx.vm.Spec.Volumes,
					vmopv1.VirtualMachineVolume{
						Name: "dummy-new-pv-volume",
						VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
							PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
								PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
									ClaimName: "dummy-new-claim-name",
								},
							},
						},
					})

				setControllerForPVCWithBusNumber(ctx.vm, 1)
			})

			It("does not reject the request", func() {
				Expect(err).NotTo(HaveOccurred())
			})
		})

		When("GuestID is updated", func() {
			BeforeEach(func() {
				ctx.vm.Spec.GuestID = "vmwarePhoton64Guest"
			})

			It("rejects the request", func() {
				expectedReason := field.Forbidden(field.NewPath("spec", "guestID"),
					"updates to this field are not allowed when VM power is on").Error()
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring(expectedReason))
			})
		})

		When("CD-ROM name is updated", func() {
			BeforeEach(func() {
				// Name can only consist of lowercase letters and digits.
				ctx.vm.Spec.Hardware.Cdrom[0].Name = "dummy2"
			})

			It("rejects the request", func() {
				expectedReason := field.Forbidden(field.NewPath("spec", "hardware", "cdrom[0]", "name"),
					"adding new CD-ROMs is not allowed when VM is powered on").Error()
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring(expectedReason))
			})
		})

		When("CD-ROM image ref is updated", func() {
			BeforeEach(func() {
				ctx.vm.Spec.Hardware.Cdrom[0].Image.Name = "dummy-new-image-name"
			})

			It("rejects the request", func() {
				expectedReason := field.Forbidden(field.NewPath("spec", "hardware", "cdrom[0]", "image"),
					"updates to this field are not allowed when VM power is on").Error()
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring(expectedReason))
			})
		})
	})
}

func intgTestsValidateDelete() {
	var (
		ctx *intgValidatingWebhookContext
		err error
	)

	BeforeEach(func() {
		ctx = newIntgValidatingWebhookContext()

		err := ctx.Client.Create(ctx, ctx.vm)
		Expect(err).ToNot(HaveOccurred())
	})

	JustBeforeEach(func() {
		err = ctx.Client.Delete(suite, ctx.vm)
	})

	AfterEach(func() {
		ctx.AfterEach()
		ctx = nil
	})

	When("delete is performed", func() {
		It("should allow the request", func() {
			Expect(ctx.Namespace).ToNot(BeNil())
			Expect(err).ToNot(HaveOccurred())
		})
	})
}

func intgTestsValidateCdromController() {
	var (
		ctx *intgValidatingWebhookContext
		err error
	)

	BeforeEach(func() {
		ctx = newIntgValidatingWebhookContext()

		// Add schema upgrade annotations so CD-ROM controller validation runs
		// The annotation values must match what the webhook context expects (set in intgTests).
		if ctx.vm.Annotations == nil {
			ctx.vm.Annotations = make(map[string]string)
		}
		ctx.vm.Annotations[pkgconst.UpgradedToBuildVersionAnnotationKey] = testBuildVersion
		ctx.vm.Annotations[pkgconst.UpgradedToSchemaVersionAnnotationKey] = vmopv1.GroupVersion.Version
		ctx.vm.Annotations[pkgconst.UpgradedToFeatureVersionAnnotationKey] = vmopv1util.ActivatedFeatureVersion(suite).String()

		ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
		ctx.vm.Spec.Hardware.Cdrom = ctx.vm.Spec.Hardware.Cdrom[:1]
		Expect(ctx.Client.Create(ctx, ctx.vm)).To(Succeed())
	})

	JustBeforeEach(func() {
		err = ctx.Client.Update(suite, ctx.vm)
	})

	AfterEach(func() {
		ctx.AfterEach()
		ctx = nil
	})

	Context("CD-ROM controller validation with real webhook environment", func() {
		When("CD-ROM has missing required controller fields", func() {
			BeforeEach(func() {
				ctx.vm.Spec.Hardware.Cdrom[0].ControllerType = ""
				ctx.vm.Spec.Hardware.Cdrom[0].ControllerBusNumber = nil
				ctx.vm.Spec.Hardware.Cdrom[0].UnitNumber = nil
			})

			It("should deny the request with proper field paths", func() {
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring(field.NewPath("spec", "hardware", "cdrom[0]", "controllerType").String()))
				Expect(err.Error()).To(ContainSubstring(field.NewPath("spec", "hardware", "cdrom[0]", "controllerBusNumber").String()))
				Expect(err.Error()).To(ContainSubstring(field.NewPath("spec", "hardware", "cdrom[0]", "unitNumber").String()))
				Expect(err.Error()).To(ContainSubstring("Required value"))
			})
		})

		When("CD-ROM has invalid IDE controller bus number and unit number", func() {
			BeforeEach(func() {
				ctx.vm.Spec.Hardware.Cdrom[0].ControllerBusNumber = ptr.To(int32(10))
				ctx.vm.Spec.Hardware.Cdrom[0].UnitNumber = ptr.To(int32(10))
			})

			It("should deny the request with proper error messages", func() {
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring(field.NewPath("spec", "hardware", "cdrom[0]", "controllerBusNumber").String()))
				Expect(err.Error()).To(ContainSubstring("IDE controllerBusNumber must be in the range of 0 to 1"))
				Expect(err.Error()).To(ContainSubstring(field.NewPath("spec", "hardware", "cdrom[0]", "unitNumber").String()))
				Expect(err.Error()).To(ContainSubstring("IDE unitNumber must be in the range of 0 to 1"))
			})
		})

		When("CD-ROM has SATA controller with invalid bus number and unit number", func() {
			BeforeEach(func() {
				ctx.vm.Spec.Hardware.Cdrom[0].ControllerType = vmopv1.VirtualControllerTypeSATA
				ctx.vm.Spec.Hardware.Cdrom[0].ControllerBusNumber = ptr.To(int32(5))
				ctx.vm.Spec.Hardware.Cdrom[0].UnitNumber = ptr.To(int32(30))
			})

			It("should deny the request with proper error messages", func() {
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring(field.NewPath("spec", "hardware", "cdrom[0]", "controllerBusNumber").String()))
				Expect(err.Error()).To(ContainSubstring("SATA controllerBusNumber must be in the range of 0 to 3"))
				Expect(err.Error()).To(ContainSubstring(field.NewPath("spec", "hardware", "cdrom[0]", "unitNumber").String()))
				Expect(err.Error()).To(ContainSubstring("SATA unitNumber must be in the range of 0 to 29"))
			})
		})

		When("two CD-ROMs have duplicate unit numbers on same controller", func() {
			BeforeEach(func() {
				ctx.vm.Spec.Hardware.Cdrom = append(ctx.vm.Spec.Hardware.Cdrom,
					vmopv1.VirtualMachineCdromSpec{
						Name:                "cdrom2",
						ControllerType:      vmopv1.VirtualControllerTypeIDE,
						ControllerBusNumber: ptr.To(int32(0)),
						UnitNumber:          ptr.To(int32(0)),
						Image: vmopv1.VirtualMachineImageRef{
							Kind: "VirtualMachineImage",
							Name: "test-image-2",
						},
					})
			})

			It("should deny the request with duplicate error", func() {
				Expect(err).To(HaveOccurred())
				expectedPath := field.NewPath("spec", "hardware", "cdrom[1]", "unitNumber")
				Expect(err.Error()).To(ContainSubstring(expectedPath.String()))
				Expect(err.Error()).To(ContainSubstring("Duplicate value"))
			})
		})

		When("CD-ROM controller fields change when VM is powered on", func() {
			BeforeEach(func() {
				ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
				Expect(ctx.Client.Update(ctx, ctx.vm)).To(Succeed())
				ctx.vm.Status.PowerState = vmopv1.VirtualMachinePowerStateOn
				Expect(ctx.Client.Status().Update(ctx, ctx.vm)).To(Succeed())
				ctx.vm.Spec.Hardware.Cdrom[0].ControllerType = vmopv1.VirtualControllerTypeSATA
				ctx.vm.Spec.Hardware.Cdrom[0].ControllerBusNumber = ptr.To(int32(1))
				ctx.vm.Spec.Hardware.Cdrom[0].UnitNumber = ptr.To(int32(1))
			})

			It("should deny the request with power state errors", func() {
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring(field.NewPath("spec", "hardware", "cdrom[0]", "controllerType").String()))
				Expect(err.Error()).To(ContainSubstring(field.NewPath("spec", "hardware", "cdrom[0]", "controllerBusNumber").String()))
				Expect(err.Error()).To(ContainSubstring(field.NewPath("spec", "hardware", "cdrom[0]", "unitNumber").String()))
				Expect(err.Error()).To(ContainSubstring("updates to this field are not allowed when VM power is on"))
			})
		})

		When("valid CD-ROM controller configuration", func() {
			BeforeEach(func() {
				ctx.vm.Spec.Hardware.Cdrom[0].ControllerType = vmopv1.VirtualControllerTypeSATA
				ctx.vm.Spec.Hardware.Cdrom[0].ControllerBusNumber = ptr.To(int32(0))
				ctx.vm.Spec.Hardware.Cdrom[0].UnitNumber = ptr.To(int32(0))
			})

			It("should allow the request", func() {
				Expect(err).ToNot(HaveOccurred())
			})
		})
	})
}

const ipamModesImmutableMsg = "ipamModes cannot be changed after creation"

func intgTestsValidateIPAMModesImmutability() {
	var (
		ctx *intgValidatingWebhookContext
	)

	BeforeEach(func() {
		ctx = newIntgValidatingWebhookContext()
	})

	AfterEach(func() {
		ctx.AfterEach()
		ctx = nil
	})

	When("ipamModes is unset at creation", func() {
		BeforeEach(func() {
			Expect(ctx.Client.Create(ctx, ctx.vm)).To(Succeed())
		})

		It("rejects setting ipamModes on update", func() {
			ctx.vm.Spec.Network.Interfaces[0].IPAMModes = []corev1.IPFamily{corev1.IPv4Protocol}
			updateErr := ctx.Client.Update(ctx, ctx.vm)
			Expect(apierrors.IsInvalid(updateErr)).To(BeTrue())
			Expect(updateErr.Error()).To(ContainSubstring(ipamModesImmutableMsg))
		})

		It("allows an update that leaves ipamModes unset", func() {
			ctx.vm.Spec.MinHardwareVersion += 2
			ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
			Expect(ctx.Client.Update(ctx, ctx.vm)).To(Succeed())
		})
	})

	When("ipamModes is set to a single family at creation", func() {
		BeforeEach(func() {
			ctx.vm.Spec.Network.Interfaces[0].IPAMModes = []corev1.IPFamily{corev1.IPv4Protocol}
			Expect(ctx.Client.Create(ctx, ctx.vm)).To(Succeed())
		})

		It("rejects converting to dual-stack", func() {
			ctx.vm.Spec.Network.Interfaces[0].IPAMModes = []corev1.IPFamily{corev1.IPv4Protocol, corev1.IPv6Protocol}
			updateErr := ctx.Client.Update(ctx, ctx.vm)
			Expect(apierrors.IsInvalid(updateErr)).To(BeTrue())
			Expect(updateErr.Error()).To(ContainSubstring(ipamModesImmutableMsg))
		})

		It("rejects converting to the other single family", func() {
			ctx.vm.Spec.Network.Interfaces[0].IPAMModes = []corev1.IPFamily{corev1.IPv6Protocol}
			updateErr := ctx.Client.Update(ctx, ctx.vm)
			Expect(apierrors.IsInvalid(updateErr)).To(BeTrue())
			Expect(updateErr.Error()).To(ContainSubstring(ipamModesImmutableMsg))
		})

		It("rejects clearing ipamModes", func() {
			ctx.vm.Spec.Network.Interfaces[0].IPAMModes = nil
			updateErr := ctx.Client.Update(ctx, ctx.vm)
			Expect(apierrors.IsInvalid(updateErr)).To(BeTrue())
			Expect(updateErr.Error()).To(ContainSubstring(ipamModesImmutableMsg))
		})

		It("allows reordering interfaces without touching ipamModes", func() {
			ctx.vm.Spec.Network.Interfaces = append(ctx.vm.Spec.Network.Interfaces,
				vmopv1.VirtualMachineNetworkInterfaceSpec{Name: "eth1"})
			Expect(ctx.Client.Update(ctx, ctx.vm)).To(Succeed())

			// listType=map matches by name, not position, so swapping the
			// slice order must not trip the immutability rule.
			ifaces := ctx.vm.Spec.Network.Interfaces
			ifaces[0], ifaces[1] = ifaces[1], ifaces[0]
			Expect(ctx.Client.Update(ctx, ctx.vm)).To(Succeed())
		})
	})

	When("ipamModes is set to dual-stack at creation", func() {
		BeforeEach(func() {
			ctx.vm.Spec.Network.Interfaces[0].IPAMModes = []corev1.IPFamily{corev1.IPv4Protocol, corev1.IPv6Protocol}
			Expect(ctx.Client.Create(ctx, ctx.vm)).To(Succeed())
		})

		It("allows reordering the two families since listType=set makes them order-insensitive", func() {
			ctx.vm.Spec.Network.Interfaces[0].IPAMModes = []corev1.IPFamily{corev1.IPv6Protocol, corev1.IPv4Protocol}
			Expect(ctx.Client.Update(ctx, ctx.vm)).To(Succeed())
		})

		It("rejects dropping to single-stack", func() {
			ctx.vm.Spec.Network.Interfaces[0].IPAMModes = []corev1.IPFamily{corev1.IPv4Protocol}
			updateErr := ctx.Client.Update(ctx, ctx.vm)
			Expect(apierrors.IsInvalid(updateErr)).To(BeTrue())
			Expect(updateErr.Error()).To(ContainSubstring(ipamModesImmutableMsg))
		})
	})

	When("adding a new interface", func() {
		BeforeEach(func() {
			Expect(ctx.Client.Create(ctx, ctx.vm)).To(Succeed())
		})

		It("allows the new interface to set ipamModes since it has no prior state", func() {
			ctx.vm.Spec.Network.Interfaces = append(ctx.vm.Spec.Network.Interfaces,
				vmopv1.VirtualMachineNetworkInterfaceSpec{
					Name:      "eth1",
					IPAMModes: []corev1.IPFamily{corev1.IPv6Protocol},
				})
			Expect(ctx.Client.Update(ctx, ctx.vm)).To(Succeed())
		})
	})

	When("removing an interface that had ipamModes set", func() {
		BeforeEach(func() {
			ctx.vm.Spec.Network.Interfaces = append(ctx.vm.Spec.Network.Interfaces,
				vmopv1.VirtualMachineNetworkInterfaceSpec{
					Name:      "eth1",
					IPAMModes: []corev1.IPFamily{corev1.IPv4Protocol},
				})
			Expect(ctx.Client.Create(ctx, ctx.vm)).To(Succeed())
		})

		It("allows deleting the interface entry entirely", func() {
			ctx.vm.Spec.Network.Interfaces = ctx.vm.Spec.Network.Interfaces[:1]
			Expect(ctx.Client.Update(ctx, ctx.vm)).To(Succeed())
		})
	})
}

func intgTestsValidatePortSettingNameExternalRef() {
	var (
		ctx *intgValidatingWebhookContext
	)

	BeforeEach(func() {
		ctx = newIntgValidatingWebhookContext()
	})

	AfterEach(func() {
		ctx.AfterEach()
		ctx = nil
	})

	It("rejects portSettingName together with externalRef", func() {
		iface := &ctx.vm.Spec.Network.Interfaces[0]
		iface.Network = nil
		iface.ExternalRef = &vmopv1common.LocalObjectRef{
			APIVersion: "crd.nsx.vmware.com/v1alpha1",
			Kind:       "SubnetPort",
			Name:       "my-subnetport",
		}
		iface.PortSettingName = "my-port-setting"

		createErr := ctx.Client.Create(ctx, ctx.vm)
		Expect(apierrors.IsInvalid(createErr)).To(BeTrue(), "%v", createErr)
		Expect(createErr.Error()).To(ContainSubstring(
			`spec.network.interfaces[0].portSettingName: Forbidden: portSettingName and externalRef are mutually exclusive`))
	})
}

func intgTestsMutableAffinity() {
	DescribeTable("admits valid changes and rejects invalid topology through the API server", func(power vmopv1.VirtualMachinePowerState) {
		original := pkgcfg.FromContext(suite)
		DeferCleanup(func() { pkgcfg.SetContext(suite, func(c *pkgcfg.Config) { *c = original }) })
		pkgcfg.SetContext(suite, func(c *pkgcfg.Config) {
			c.Features.TaggingAPI = false
			c.Features.VMAffinityDuringExecution = true
			c.Features.VMHardAffinityDuringExecution = true
		})
		ctx := newIntgValidatingWebhookContext()
		DeferCleanup(ctx.AfterEach)
		ctx.vm.Spec.PowerState = power
		metav1.SetMetaDataLabel(&ctx.vm.ObjectMeta, "app", "nginx")
		if ctx.vm.Annotations == nil {
			ctx.vm.Annotations = map[string]string{}
		}
		ctx.vm.Annotations[pkgconst.UpgradedToBuildVersionAnnotationKey] = testBuildVersion
		ctx.vm.Annotations[pkgconst.UpgradedToSchemaVersionAnnotationKey] = vmopv1.GroupVersion.Version
		ctx.vm.Annotations[pkgconst.UpgradedToFeatureVersionAnnotationKey] = vmopv1util.ActivatedFeatureVersion(suite).String()
		Expect(ctx.Client.Create(ctx, ctx.vm)).To(Succeed())
		key := ctrlclient.ObjectKeyFromObject(ctx.vm)
		uid := ctx.vm.UID
		term := vmopv1.VMAffinityTerm{TopologyKey: corev1.LabelHostname,
			LabelSelector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "nginx"}}}
		for _, affinity := range []*vmopv1.AffinitySpec{
			testAffinityTerms(false, "preferred", term), testAffinityTerms(true, "preferred", term), {}, nil,
		} {
			Expect(ctx.Client.Get(ctx, key, ctx.vm)).To(Succeed())
			ctx.vm.Spec.Affinity = affinity
			Expect(ctx.Client.Update(ctx, ctx.vm)).To(Succeed())
			Expect(ctx.vm.UID).To(Equal(uid))
			if affinity != nil && affinity.VMAffinity != nil {
				for _, label := range []string{"unrelated", vmopv1.PausedVMLabelKey} {
					before := ctx.vm.DeepCopy()
					metav1.SetMetaDataLabel(&ctx.vm.ObjectMeta, label, "true")
					Expect(ctx.Client.Patch(ctx, ctx.vm, ctrlclient.MergeFrom(before))).To(Succeed())
					before = ctx.vm.DeepCopy()
					delete(ctx.vm.Labels, label)
					Expect(ctx.Client.Patch(ctx, ctx.vm, ctrlclient.MergeFrom(before))).To(Succeed())
				}
			}
		}
		term.TopologyKey = "invalid-topology"
		ctx.vm.Spec.Affinity = testAffinityTerms(false, "preferred", term)
		Expect(ctx.Client.Update(ctx, ctx.vm)).To(MatchError(ContainSubstring("topologyKey")))
		Expect(ctx.Client.Get(ctx, key, ctx.vm)).To(Succeed())
		Expect(ctx.vm.Spec.Affinity).To(BeNil())
	}, Entry("powered on", vmopv1.VirtualMachinePowerStateOn), Entry("powered off", vmopv1.VirtualMachinePowerStateOff))
}

func intgTestsResourceShares() {
	enableClasslessVM := func() {
		original := pkgcfg.FromContext(suite)
		DeferCleanup(func() {
			pkgcfg.SetContext(suite, func(c *pkgcfg.Config) { *c = original })
		})
		pkgcfg.SetContext(suite, func(c *pkgcfg.Config) {
			c.Features.VMServiceClasslessVM = true
		})
	}

	DescribeTable("accepts valid shares through the API server",
		func(shares *vmopv1.VirtualMachineResourceShares) {
			enableClasslessVM()
			ctx := newIntgValidatingWebhookContext()
			DeferCleanup(ctx.AfterEach)
			if ctx.vm.Annotations == nil {
				ctx.vm.Annotations = map[string]string{}
			}
			ctx.vm.Annotations[pkgconst.UpgradedToBuildVersionAnnotationKey] = testBuildVersion
			ctx.vm.Annotations[pkgconst.UpgradedToSchemaVersionAnnotationKey] = vmopv1.GroupVersion.Version
			ctx.vm.Annotations[pkgconst.UpgradedToFeatureVersionAnnotationKey] = vmopv1util.ActivatedFeatureVersion(suite).String()
			ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{Shares: shares}
			Expect(ctx.Client.Create(ctx, ctx.vm)).To(Succeed())
			Expect(ctx.vm.Spec.Resources.Shares).To(Equal(shares))
		},
		Entry("accepts a preset level", &vmopv1.VirtualMachineResourceShares{
			CPU: &vmopv1.VirtualMachineSharesSpec{Level: vmopv1.SharesLevelHigh},
		}),
		Entry("accepts Custom with a value", &vmopv1.VirtualMachineResourceShares{
			Memory: &vmopv1.VirtualMachineSharesSpec{Level: vmopv1.SharesLevelCustom, Value: ptr.To[int32](4000)},
		}),
	)

	DescribeTable("rejects invalid shares through the API server",
		func(shares *vmopv1.VirtualMachineResourceShares, errSubstring string) {
			enableClasslessVM()
			ctx := newIntgValidatingWebhookContext()
			DeferCleanup(ctx.AfterEach)
			ctx.vm.Spec.Resources = &vmopv1.VirtualMachineResourcesSpec{Shares: shares}
			err := ctx.Client.Create(ctx, ctx.vm)
			Expect(apierrors.IsInvalid(err)).To(BeTrue(), "%v", err)
			Expect(err.Error()).To(ContainSubstring(errSubstring))
		},
		Entry("rejects Custom without a value", &vmopv1.VirtualMachineResourceShares{
			CPU: &vmopv1.VirtualMachineSharesSpec{Level: vmopv1.SharesLevelCustom},
		}, "value is required with level Custom"),
		Entry("rejects a value with a preset level", &vmopv1.VirtualMachineResourceShares{
			CPU: &vmopv1.VirtualMachineSharesSpec{Level: vmopv1.SharesLevelNormal, Value: ptr.To[int32](100)},
		}, "not allowed with any other level"),
		Entry("rejects a nonpositive value", &vmopv1.VirtualMachineResourceShares{
			CPU: &vmopv1.VirtualMachineSharesSpec{Level: vmopv1.SharesLevelCustom, Value: ptr.To[int32](0)},
		}, "value must be positive"),
		Entry("rejects an unknown level", &vmopv1.VirtualMachineResourceShares{
			CPU: &vmopv1.VirtualMachineSharesSpec{Level: "Bogus"},
		}, "Unsupported value"),
	)
}
