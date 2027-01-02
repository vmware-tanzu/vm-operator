// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package validation_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/google/uuid"
	vimtypes "github.com/vmware/govmomi/vim25/types"
	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	apivalidation "k8s.io/apimachinery/pkg/api/validation"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/apimachinery/pkg/util/sets"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/apimachinery/pkg/util/validation/field"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	netopv1alpha1 "github.com/vmware-tanzu/net-operator-api/api/v1alpha1"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/api/v1alpha6/cloudinit"
	"github.com/vmware-tanzu/vm-operator/api/v1alpha6/common"
	"github.com/vmware-tanzu/vm-operator/api/v1alpha6/sysprep"
	infrav1 "github.com/vmware-tanzu/vm-operator/external/infra/api/v1alpha1"
	topologyv1 "github.com/vmware-tanzu/vm-operator/external/tanzu-topology/api/v1alpha1"
	vspherepolv1 "github.com/vmware-tanzu/vm-operator/external/vsphere-policy/api/v1alpha1"
	pkgbuilder "github.com/vmware-tanzu/vm-operator/pkg/builder"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgconst "github.com/vmware-tanzu/vm-operator/pkg/constants"
	"github.com/vmware-tanzu/vm-operator/pkg/constants/testlabels"
	"github.com/vmware-tanzu/vm-operator/pkg/providers/vsphere/config"
	pkgutil "github.com/vmware-tanzu/vm-operator/pkg/util"
	kubeutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube"
	netsetutil "github.com/vmware-tanzu/vm-operator/pkg/util/kube/networksettings"
	"github.com/vmware-tanzu/vm-operator/pkg/util/ptr"
	vmopv1util "github.com/vmware-tanzu/vm-operator/pkg/util/vmopv1"
	"github.com/vmware-tanzu/vm-operator/pkg/vmconfig/anno2extraconfig"
	"github.com/vmware-tanzu/vm-operator/test/builder"
	vmvalidation "github.com/vmware-tanzu/vm-operator/webhooks/virtualmachine/validation"
)

const (
	fake                           = "fake"
	updateSuffix                   = "-updated"
	dummyInstanceIDVal             = "dummy-instance-id"
	dummyFirstBootDoneVal          = "dummy-first-boot-done"
	dummyCreatedAtBuildVersionVal  = "dummy-created-at-build-version"
	dummyCreatedAtSchemaVersionVal = "dummy-created-at-schema-version"
	dummyRegisteredAnnVal          = "dummy-registered-annotation"
	dummyImportedAnnVal            = "dummy-imported-annotation"
	dummyFailedOverAnnVal          = "dummy-failedover-annotation"
	dummyBackupVersionVal          = "1797611949253"
	dummyNewBackupVersionVal       = "1797611949254"
	dummyPausedVMLabelVal          = "dummy-devops"
	dummyVmiName                   = "vmi-dummy"
	dummyNamespaceName             = "dummy-vm-namespace-for-webhook-validation"
	dummyDefaultStorageClassName   = "dummy-default-storage-class"
	dummyClusterModuleAnnVal       = "dummy-cluster-module"
	dummyGroupName                 = "dummy-group"
	dummyPVCName                   = "dummy-pvc"
	vmiKind                        = "VirtualMachineImage"
	cvmiKind                       = "Cluster" + vmiKind
	invalidKind                    = "InvalidKind"
	newVMClass                     = "new-class"
	oldVMClass                     = "old-class"
	invalidImageKindMsg            = "supported: " + vmiKind + "; " + cvmiKind
	testBuildVersion               = "v1.0.0"

	invalidClassInstanceReference              = "must specify a valid reference to a VirtualMachineClassInstance object"
	invalidClassInstanceReferenceNotActive     = "must specify a reference to a VirtualMachineClassInstance object that is active"
	invalidClassInstanceReferenceOwnerMismatch = "VirtualMachineClassInstance must be an instance of the VM Class specified by spec.class"
)

type testParams struct {
	setup                   func(ctx *unitValidatingWebhookContext)
	validate                func(response admission.Response)
	expectAllowed           bool
	skipBypassUpgradeCheck  bool
	skipSetControllerForPVC bool
}

// createVMClass creates a VirtualMachineClass named newVMClass in
// ctx.vm.Namespace and ensures it is readable from the fake client before
// returning.
func createVMClass(ctx *unitValidatingWebhookContext) {
	class := &vmopv1.VirtualMachineClass{
		ObjectMeta: metav1.ObjectMeta{Name: newVMClass, Namespace: ctx.vm.Namespace},
	}
	Expect(ctx.Client.Create(ctx, class)).To(Succeed())
	Expect(ctx.Client.Get(ctx, client.ObjectKeyFromObject(class), class)).To(Succeed())
}

// createInactiveClassInstance creates a VirtualMachineClassInstance with no
// active label and no owner reference — used to simulate an instance that has
// not yet been marked active.
func createInactiveClassInstance(ctx *unitValidatingWebhookContext, instanceName string) {
	instance := &vmopv1.VirtualMachineClassInstance{
		ObjectMeta: metav1.ObjectMeta{Name: instanceName, Namespace: ctx.vm.Namespace},
	}
	Expect(ctx.Client.Create(ctx, instance)).To(Succeed())
}

// createActiveClassInstance creates an active VirtualMachineClassInstance whose
// owner reference points to className.
func createActiveClassInstance(ctx *unitValidatingWebhookContext, instanceName, className string) {
	instance := &vmopv1.VirtualMachineClassInstance{
		ObjectMeta: metav1.ObjectMeta{
			Name:      instanceName,
			Namespace: ctx.vm.Namespace,
			OwnerReferences: []metav1.OwnerReference{
				{
					APIVersion: "vmoperator.vmware.com/v1alpha6",
					Kind:       "VirtualMachineClass",
					Name:       className,
				},
			},
			Labels: map[string]string{vmopv1.VMClassInstanceActiveLabelKey: ""},
		},
	}
	Expect(ctx.Client.Create(ctx, instance)).To(Succeed())
}

// createActiveClassInstanceWithWrongOwner creates an active
// VirtualMachineClassInstance whose owner reference points to wrongOwner
// rather than the class named in spec.className.
func createActiveClassInstanceWithWrongOwner(
	ctx *unitValidatingWebhookContext, instanceName, wrongOwner string) {

	instance := &vmopv1.VirtualMachineClassInstance{
		ObjectMeta: metav1.ObjectMeta{
			Name:            instanceName,
			Namespace:       ctx.vm.Namespace,
			OwnerReferences: []metav1.OwnerReference{{Name: wrongOwner}},
			Labels:          map[string]string{vmopv1.VMClassInstanceActiveLabelKey: ""},
		},
	}
	Expect(ctx.Client.Create(ctx, instance)).To(Succeed())
}

// setAdminAnnotations sets the admin-only annotations on a VM with values
// optionally suffixed by suffix. These are the annotations that are
// restricted to privileged users on both create and update.
func setAdminAnnotations(vm *vmopv1.VirtualMachine, suffix string) {
	if vm.Annotations == nil {
		vm.Annotations = make(map[string]string)
	}
	vm.Annotations[vmopv1.InstanceIDAnnotation] = dummyInstanceIDVal + suffix
	vm.Annotations[vmopv1.FirstBootDoneAnnotation] = dummyFirstBootDoneVal + suffix
	vm.Annotations[vmopv1.RestoredVMAnnotation] = dummyRegisteredAnnVal + suffix
	vm.Annotations[vmopv1.ImportedVMAnnotation] = dummyImportedAnnVal + suffix
	vm.Annotations[vmopv1.FailedOverVMAnnotation] = dummyFailedOverAnnVal + suffix
	vm.Annotations[anno2extraconfig.ManagementProxyAllowListAnnotation] = dummyVmiName + suffix
	vm.Annotations[anno2extraconfig.ManagementProxyWatermarkAnnotation] = dummyVmiName + suffix
	vm.Annotations[vmopv1.VirtualMachineBackupVersionAnnotation] = dummyBackupVersionVal + suffix
}

func bypassUpgradeCheck(ctx *context.Context, objects ...metav1.Object) {
	pkgcfg.SetContext(*ctx, func(config *pkgcfg.Config) {
		config.BuildVersion = fake
	})

	for _, obj := range objects {
		if obj.GetAnnotations() == nil {
			obj.SetAnnotations(map[string]string{})
		}
		a := obj.GetAnnotations()
		a[pkgconst.UpgradedToBuildVersionAnnotationKey] = fake
		a[pkgconst.UpgradedToSchemaVersionAnnotationKey] = vmopv1.GroupVersion.Version
		a[pkgconst.UpgradedToFeatureVersionAnnotationKey] = vmopv1util.ActivatedFeatureVersion(*ctx).String()
		obj.SetAnnotations(a)
	}
}

func doValidateWithMsg(msgs ...string) func(admission.Response) {
	return func(response admission.Response) {
		reasons := string(response.Result.Reason)
		for _, m := range msgs {
			ExpectWithOffset(1, reasons).To(ContainSubstring(m))
		}
	}
}

// doValidateOnlyMsg is like doValidateWithMsg, but it also asserts that the
// reason is not any longer than the messages, i.e. no other validation error
// was reported, such as the same problem a second time under a different field.
func doValidateOnlyMsg(msgs ...string) func(admission.Response) {
	return func(response admission.Response) {
		reasons := string(response.Result.Reason)
		for _, m := range msgs {
			ExpectWithOffset(1, reasons).To(ContainSubstring(m))
			ExpectWithOffset(1, strings.Count(reasons, m)).To(Equal(1))
			reasons = strings.Replace(reasons, m, "", 1)
		}
		ExpectWithOffset(1, strings.Trim(reasons, ", ")).To(BeEmpty())
	}
}

// markStoragePolicyEncrypted records on the StoragePolicy for the profile ID
// whether or not the storage policy is encrypted, regardless of whether the
// profile ID comes from a StorageClass or a VolumeAttributesClass. The
// StorageClass that is used to do so is not created since only its name and UID
// are used to own the StoragePolicy.
func markStoragePolicyEncrypted(
	ctx *unitValidatingWebhookContext,
	profileID string,
	encrypted bool) {

	GinkgoHelper()

	sc := builder.DummyStorageClassWithID(profileID)
	sc.Name = "owner-of-" + profileID
	Expect(kubeutil.MarkEncryptedStorageClass(
		ctx,
		ctx.Client,
		*sc,
		encrypted)).To(Succeed())
}

// doTestWithContext runs a table-style validating webhook test using the provided ctx.
// It calls ValidateUpdate when ctx.oldVM is set, otherwise ValidateCreate.
//
// Use this function when a nested Context owns a dedicated ctx variable.  The outer
// doTest closures in unitTestsValidateCreate and unitTestsValidateUpdate capture
// their own ctx by closure and cannot be replaced by this helper without changing
// upgrade-annotation semantics.
func doTestWithContext(ctx *unitValidatingWebhookContext, args testParams) {
	GinkgoHelper()

	args.setup(ctx)

	var err error
	ctx.WebhookRequestContext.Obj, err = builder.ToUnstructured(ctx.vm)
	ExpectWithOffset(1, err).ToNot(HaveOccurred())

	var response admission.Response
	if ctx.oldVM != nil {
		ctx.WebhookRequestContext.OldObj, err = builder.ToUnstructured(ctx.oldVM)
		ExpectWithOffset(1, err).ToNot(HaveOccurred())
		response = ctx.ValidateUpdate(&ctx.WebhookRequestContext)
	} else {
		response = ctx.ValidateCreate(&ctx.WebhookRequestContext)
	}
	ExpectWithOffset(1, response.Allowed).To(Equal(args.expectAllowed))

	if args.validate != nil {
		args.validate(response)
	}
}

func unitTests() {
	Describe(
		"Create",
		Label(
			testlabels.Create,
			testlabels.API,
			testlabels.Validation,
			testlabels.Webhook,
		),
		unitTestsValidateCreate,
	)
	Describe(
		"Update",
		Label(
			testlabels.Update,
			testlabels.API,
			testlabels.Validation,
			testlabels.Webhook,
		),
		unitTestsValidateUpdate,
	)
	controllerTests()
	nicUnitNumberTests()
	Describe(
		"Delete",
		Label(
			testlabels.Delete,
			testlabels.API,
			testlabels.Validation,
			testlabels.Webhook,
		),
		unitTestsValidateDelete,
	)
}

type unitValidatingWebhookContext struct {
	builder.UnitTestContextForValidatingWebhook
	vm, oldVM *vmopv1.VirtualMachine
}

func newUnitTestContextForValidatingWebhook(isUpdate bool) *unitValidatingWebhookContext {
	vm := builder.DummyVirtualMachine()
	vm.Name = "dummy-vm"
	vm.Namespace = dummyNamespaceName

	defaultSC := builder.DummyStorageClass()
	defaultSC.Name = dummyDefaultStorageClassName

	// The storage class is required on create
	vm.Spec.StorageClass = defaultSC.Name

	defaultQuota := builder.DummyResourceQuota(
		dummyNamespaceName,
		defaultSC.Name+".storageclass.storage.k8s.io/persistentvolumeclaims")
	defaultQuota.Name = defaultSC.Name + "-quota"

	var (
		oldVM  *vmopv1.VirtualMachine
		oldObj *unstructured.Unstructured
		err    error
	)

	if isUpdate {
		setControllerForPVC(vm)
		oldVM = vm.DeepCopy()
		oldObj, err = builder.ToUnstructured(oldVM)
		Expect(err).ToNot(HaveOccurred())
	}

	obj, err := builder.ToUnstructured(vm)
	Expect(err).ToNot(HaveOccurred())

	az := builder.DummyAvailabilityZone()
	zone := builder.DummyZone(dummyNamespaceName)
	initObjects := []client.Object{az, zone, defaultSC, defaultQuota}

	return &unitValidatingWebhookContext{
		UnitTestContextForValidatingWebhook: *suite.NewUnitTestContextForValidatingWebhook(obj, oldObj, initObjects...),
		vm:                                  vm,
		oldVM:                               oldVM,
	}
}

func createRequiredDuringExecutionPolicy(ctx *unitValidatingWebhookContext) {
	pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
		config.Features.VMHardAffinityDuringExecution = true
	})
	ExpectWithOffset(1, ctx.Client.Create(ctx, &vspherepolv1.RequiredDuringExecutionVMPlacementPolicy{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "any-name",
			Namespace: ctx.vm.Namespace,
		},
	})).To(Succeed())
}

// setControllerForPVC sets controllerBusNumber and controllerType
// on all PVC volumes to simulate the mutation webhook having run. This is
// needed because this is required by the validation.
func setControllerForPVC(vm *vmopv1.VirtualMachine) {
	setControllerForPVCWithBusNumber(vm, 0)
}

func setControllerForPVCWithBusNumber(vm *vmopv1.VirtualMachine, defaultBusNum int32) {
	hasPVCVolumes := false
	busNumbersUsed := make(map[int32]bool)

	for i := range vm.Spec.Volumes {
		if vm.Spec.Volumes[i].PersistentVolumeClaim != nil {
			hasPVCVolumes = true
			if vm.Spec.Volumes[i].ControllerType == "" {
				vm.Spec.Volumes[i].ControllerType = vmopv1.VirtualControllerTypeSCSI
			}
			if vm.Spec.Volumes[i].ControllerBusNumber == nil {
				// Use the specified default bus number to avoid creating multiple controllers.
				vm.Spec.Volumes[i].ControllerBusNumber = ptr.To(defaultBusNum)
			}
			if vm.Spec.Volumes[i].UnitNumber == nil {
				vm.Spec.Volumes[i].UnitNumber = ptr.To(int32(i))
			}

			busNumbersUsed[*vm.Spec.Volumes[i].ControllerBusNumber] = true
		}
	}

	// If we have PVC volumes and no SCSI controllers, add controllers for all bus numbers used
	// to simulate what the mutation webhook would do.
	if hasPVCVolumes {
		if vm.Spec.Hardware == nil {
			vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{}
		}
		if len(vm.Spec.Hardware.SCSIControllers) == 0 {
			// Create a controller for each bus number that's referenced by volumes.
			for busNum := range busNumbersUsed {
				vm.Spec.Hardware.SCSIControllers = append(
					vm.Spec.Hardware.SCSIControllers,
					vmopv1.SCSIControllerSpec{
						BusNumber:   busNum,
						Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
						SharingMode: vmopv1.VirtualControllerSharingModeNone,
					},
				)
			}
		}

		// Set controllerBusNumber on volumes that don't have it set.
		// Use the first available SCSI controller's bus number.
		var defaultBusNumber *int32
		if len(vm.Spec.Hardware.SCSIControllers) > 0 {
			defaultBusNumber = ptr.To(vm.Spec.Hardware.SCSIControllers[0].BusNumber)
		}

		for i := range vm.Spec.Volumes {
			if vm.Spec.Volumes[i].PersistentVolumeClaim != nil {
				if vm.Spec.Volumes[i].ControllerBusNumber == nil && defaultBusNumber != nil {
					vm.Spec.Volumes[i].ControllerBusNumber = defaultBusNumber
				}
			}
		}
	}
}

// Validate Create operations.
// affinityValidationCases exercises every term list through public admission.
func affinityValidationCases(doTest func(testParams)) {
	Context("Integrated affinity validation", func() {
		for _, anti := range []bool{false, true} {
			for _, bucket := range []string{"preferred", "required", "hard"} {
				for _, invalid := range []string{
					"valid", "topology", "operator", "reserved label", "reserved expression",
					"invalid label key", "invalid label value", "invalid expression key", "invalid expression value",
					"valid qualified key and empty value",
				} {
					It(fmt.Sprintf("validates anti=%t %s %s", anti, bucket, invalid), func() {
						allowed := strings.HasPrefix(invalid, "valid")
						doTest(testParams{
							expectAllowed: allowed,
							setup: func(ctx *unitValidatingWebhookContext) {
								pkgcfg.SetContext(ctx, func(c *pkgcfg.Config) {
									c.Features.TaggingAPI = false
									c.Features.VMAffinityDuringExecution = true
								})
								createRequiredDuringExecutionPolicy(ctx)
								metav1.SetMetaDataLabel(&ctx.vm.ObjectMeta, "app", "nginx")
								term := vmopv1.VMAffinityTerm{TopologyKey: corev1.LabelHostname,
									LabelSelector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "nginx"}}}
								switch invalid {
								case "topology":
									term.TopologyKey = "invalid"
								case "operator":
									term.LabelSelector.MatchExpressions = []metav1.LabelSelectorRequirement{{Key: "app", Operator: metav1.LabelSelectorOpNotIn, Values: []string{"nginx"}}}
								case "reserved label":
									term.LabelSelector.MatchLabels = map[string]string{"vmoperator.vmware.com/test": "value"}
								case "reserved expression":
									term.LabelSelector.MatchExpressions = []metav1.LabelSelectorRequirement{{Key: "vmoperator.vmware.com/test", Operator: metav1.LabelSelectorOpIn, Values: []string{"value"}}}
								case "invalid label key":
									term.LabelSelector.MatchLabels = map[string]string{"bad:key": "nginx"}
								case "invalid label value":
									term.LabelSelector.MatchLabels = map[string]string{"app": "bad:value"}
								case "invalid expression key":
									term.LabelSelector.MatchExpressions = []metav1.LabelSelectorRequirement{{Key: "bad:key", Operator: metav1.LabelSelectorOpIn, Values: []string{"nginx"}}}
								case "invalid expression value":
									term.LabelSelector.MatchExpressions = []metav1.LabelSelectorRequirement{{Key: "app", Operator: metav1.LabelSelectorOpIn, Values: []string{"nginx", "bad value"}}}
								case "valid qualified key and empty value":
									metav1.SetMetaDataLabel(&ctx.vm.ObjectMeta, "example.com/app", "")
									term.LabelSelector = &metav1.LabelSelector{
										MatchLabels:      map[string]string{"example.com/app": ""},
										MatchExpressions: []metav1.LabelSelectorRequirement{{Key: "example.com/app", Operator: metav1.LabelSelectorOpIn, Values: []string{""}}},
									}
								}
								ctx.vm.Spec.Affinity = testAffinityTerms(anti, bucket, term)
							},
							validate: func(response admission.Response) {
								if !allowed {
									Expect(string(response.Result.Reason)).To(ContainSubstring("spec.affinity."))
									Expect(string(response.Result.Reason)).ToNot(ContainSubstring("updating Affinity is not allowed"))
								}
								if strings.HasPrefix(invalid, "invalid") {
									Expect(string(response.Result.Reason)).To(ContainSubstring("Invalid value:"))
								}
							},
						})
					})
				}
			}
		}
	})
	Context("Legacy affinity selector syntax", func() {
		It("does not validate label syntax when VMHardAffinityDuringExecution is disabled", func() {
			doTest(testParams{
				expectAllowed: true,
				setup: func(ctx *unitValidatingWebhookContext) {
					pkgcfg.SetContext(ctx, func(c *pkgcfg.Config) {
						c.Features.VMHardAffinityDuringExecution = false
						c.Features.VMGroups = true
					})
					ctx.vm.Spec.GroupName = "group"
					ctx.vm.Spec.Affinity = testAffinityTerms(false, "preferred", vmopv1.VMAffinityTerm{
						TopologyKey: corev1.LabelTopologyZone,
						LabelSelector: &metav1.LabelSelector{
							MatchLabels: map[string]string{"bad:key": "bad value"},
						},
					})
					if ctx.oldVM != nil {
						// Legacy affinity is immutable, so keep it unchanged on update.
						ctx.oldVM.Spec.GroupName = ctx.vm.Spec.GroupName
						ctx.oldVM.Spec.Affinity = ctx.vm.Spec.Affinity.DeepCopy()
					}
				},
			})
		})
	})
}

func testAffinityTerms(anti bool, bucket string, term vmopv1.VMAffinityTerm) *vmopv1.AffinitySpec {
	var preferred, required, hard []vmopv1.VMAffinityTerm
	switch bucket {
	case "preferred":
		preferred = []vmopv1.VMAffinityTerm{term}
	case "required":
		required = []vmopv1.VMAffinityTerm{term}
	case "hard":
		hard = []vmopv1.VMAffinityTerm{term}
	}
	if anti {
		return &vmopv1.AffinitySpec{VMAntiAffinity: &vmopv1.VMAntiAffinitySpec{
			PreferredDuringSchedulingPreferredDuringExecution: preferred,
			RequiredDuringSchedulingPreferredDuringExecution:  required,
			RequiredDuringSchedulingRequiredDuringExecution:   hard}}
	}
	return &vmopv1.AffinitySpec{VMAffinity: &vmopv1.VMAffinitySpec{
		PreferredDuringSchedulingPreferredDuringExecution: preferred,
		RequiredDuringSchedulingPreferredDuringExecution:  required,
		RequiredDuringSchedulingRequiredDuringExecution:   hard}}
}

func unitTestsValidateCreate() {

	var (
		ctx *unitValidatingWebhookContext
	)

	type createArgs struct {
		isServiceUser              bool
		invalidVolumeName          bool
		dupVolumeName              bool
		invalidVolumeSource        bool
		invalidPVCName             bool
		invalidPVCReadOnly         bool
		withInstanceStorageVolumes bool
		powerState                 vmopv1.VirtualMachinePowerState
		nextRestartTime            string
		instanceUUID               string
		applyPowerStateChangeTime  string
	}

	validateCreate := func(args createArgs, expectedAllowed bool, expectedReason string, expectedErr error) {
		if args.isServiceUser {
			ctx.IsPrivilegedAccount = true
			ctx.IsVMOperatorAccount = false
		}

		if args.invalidVolumeName {
			ctx.vm.Spec.Volumes[0].Name = "underscore_not_valid"
		}
		if args.dupVolumeName {
			ctx.vm.Spec.Volumes[0].Name = "duplicate-name"
			ctx.vm.Spec.Volumes = append(ctx.vm.Spec.Volumes, ctx.vm.Spec.Volumes[0])
		}
		if args.invalidVolumeSource {
			ctx.vm.Spec.Volumes[0].PersistentVolumeClaim = nil
		}
		if args.invalidPVCName {
			ctx.vm.Spec.Volumes[0].PersistentVolumeClaim.ClaimName = ""
		}
		if args.invalidPVCReadOnly {
			ctx.vm.Spec.Volumes[0].PersistentVolumeClaim.ReadOnly = true
		}

		if args.withInstanceStorageVolumes {
			instanceStorageVolumes := builder.DummyInstanceStorageVirtualMachineVolumes()
			ctx.vm.Spec.Volumes = append(ctx.vm.Spec.Volumes, instanceStorageVolumes...)
		}

		if args.applyPowerStateChangeTime != "" {
			ctx.vm.Annotations[pkgconst.ApplyPowerStateTimeAnnotation] = args.applyPowerStateChangeTime
		}

		ctx.vm.Spec.PowerState = args.powerState
		ctx.vm.Spec.NextRestartTime = args.nextRestartTime
		ctx.vm.Spec.InstanceUUID = args.instanceUUID

		var err error
		ctx.WebhookRequestContext.Obj, err = builder.ToUnstructured(ctx.vm)
		Expect(err).ToNot(HaveOccurred())

		response := ctx.ValidateCreate(&ctx.WebhookRequestContext)
		Expect(response.Allowed).To(Equal(expectedAllowed))
		if expectedReason != "" {
			Expect(string(response.Result.Reason)).To(ContainSubstring(expectedReason))
		}
		if expectedErr != nil {
			Expect(response.Result.Message).To(Equal(expectedErr.Error()))
		}
	}

	BeforeEach(func() {
		ctx = newUnitTestContextForValidatingWebhook(false)

		pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
			config.Features.WorkloadDomainIsolation = true
			config.Features.VMSharedDisks = true
			config.BuildVersion = testBuildVersion // Set to match test annotations
		})

		// Set the VM as already schema-upgraded by adding annotations.
		// This allows tests to validate create operations without triggering
		// schema upgrade restrictions.
		if ctx.vm.Annotations == nil {
			ctx.vm.Annotations = make(map[string]string)
		}
		ctx.vm.Annotations[pkgconst.UpgradedToBuildVersionAnnotationKey] = testBuildVersion
		ctx.vm.Annotations[pkgconst.UpgradedToSchemaVersionAnnotationKey] = vmopv1.GroupVersion.Version
		ctx.vm.Annotations[pkgconst.UpgradedToFeatureVersionAnnotationKey] = vmopv1util.ActivatedFeatureVersion(ctx).String()
	})

	AfterEach(func() {
		ctx = nil
	})

	specPath := field.NewPath("spec")
	volPath := specPath.Child("volumes")
	nextRestartTimePath := specPath.Child("nextRestartTime")
	now := time.Now().UTC()

	DescribeTable("create table", validateCreate,
		Entry("should allow valid", createArgs{}, true, nil, nil),

		Entry("should deny invalid volume name", createArgs{invalidVolumeName: true}, false,
			field.Invalid(volPath.Index(0).Child("name"), "underscore_not_valid", validation.IsDNS1123Subdomain("underscore_not_valid")[0]).Error(), nil),
		Entry("should deny duplicated volume names", createArgs{dupVolumeName: true}, false,
			field.Duplicate(volPath.Index(1).Child("name"), "duplicate-name").Error(), nil),
		// TODO(akutz) Why did we ever consider a spec.volumes entry sans a PVC
		//             to be invalid?
		// Entry("should deny invalid volume source spec", createArgs{invalidVolumeSource: true}, false,
		// 	field.Required(volPath.Index(0).Child("persistentVolumeClaim"), "").Error(), nil),
		Entry("should deny invalid PVC name", createArgs{invalidPVCName: true}, false,
			field.Required(volPath.Index(0).Child("persistentVolumeClaim", "claimName"), "").Error(), nil),
		Entry("should deny invalid PVC read only", createArgs{invalidPVCReadOnly: true}, false,
			field.NotSupported(volPath.Index(0).Child("persistentVolumeClaim", "readOnly"), true, []string{"false"}).Error(), nil),
		Entry("should deny when there are instance storage volumes and user is SSO user", createArgs{withInstanceStorageVolumes: true}, false,
			field.Forbidden(volPath, "adding or modifying instance storage volume claim(s) is not allowed").Error(), nil),
		Entry("should allow when there are instance storage volumes and user is service user", createArgs{isServiceUser: true, withInstanceStorageVolumes: true}, true, nil, nil),

		Entry("should disallow creating VM with suspended power state", createArgs{powerState: vmopv1.VirtualMachinePowerStateSuspended}, false,
			field.Invalid(specPath.Child("powerState"), vmopv1.VirtualMachinePowerStateSuspended, "cannot set a new VM's power state to Suspended").Error(), nil),

		Entry("should allow creating VM with empty nextRestartTime value", createArgs{}, true, nil, nil),
		Entry("should disallow creating VM with non-empty, valid nextRestartTime value", createArgs{
			nextRestartTime: now.Format(time.RFC3339Nano)}, false,
			field.Invalid(nextRestartTimePath, now.Format(time.RFC3339Nano), "cannot restart VM on create").Error(), nil),
		Entry("should disallow creating VM with non-empty, valid nextRestartTime value if mutation webhooks were running",
			createArgs{nextRestartTime: "now"}, false,
			field.Invalid(nextRestartTimePath, "now", "cannot restart VM on create").Error(), nil),
		Entry("should disallow creating VM with non-empty, invalid nextRestartTime value",
			createArgs{nextRestartTime: "hello"}, false,
			field.Invalid(nextRestartTimePath, "hello", "cannot restart VM on create").Error(), nil),
		Entry("should allow creating VM with instanceUUID set by admin user", createArgs{instanceUUID: "uuid", isServiceUser: true}, true, nil, nil),
		Entry("should allow creating VM with valid apply power state change time annotation by admin user",
			createArgs{applyPowerStateChangeTime: time.Now().Format(time.RFC3339Nano), isServiceUser: true}, true, nil, nil),
		Entry("should disallow creating VM with non-empty, invalid apply power state change time annotation",
			createArgs{applyPowerStateChangeTime: "hello", isServiceUser: true}, false,
			field.Invalid(field.NewPath("metadata").Child("annotations").Key(pkgconst.ApplyPowerStateTimeAnnotation), "hello", "must be formatted as RFC3339Nano").Error(), nil),
	)

	doTest := func(args testParams) {
		GinkgoHelper()

		args.setup(ctx)

		var err error
		ctx.WebhookRequestContext.Obj, err = builder.ToUnstructured(ctx.vm)
		ExpectWithOffset(1, err).ToNot(HaveOccurred())

		response := ctx.ValidateCreate(&ctx.WebhookRequestContext)
		ExpectWithOffset(1, response.Allowed).To(Equal(args.expectAllowed))

		if args.validate != nil {
			args.validate(response)
		}
	}

	affinityValidationCases(doTest)

	Context("PVC Volume Controller Fields", func() {
		DescribeTable("create", doTest,
			Entry("should deny PVC volume with only controllerType set",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Volumes[0].ControllerType = vmopv1.VirtualControllerTypeSCSI
						ctx.vm.Spec.Volumes[0].ControllerBusNumber = nil
						ctx.vm.Spec.Volumes[0].UnitNumber = nil
					},
					expectAllowed: false,
					validate: doValidateWithMsg(
						field.Required(volPath.Index(0).Child("controllerBusNumber"), "").Error(),
					),
				},
			),
			Entry("should deny PVC volume with only controllerBusNumber set",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Volumes[0].ControllerType = ""
						ctx.vm.Spec.Volumes[0].ControllerBusNumber = ptr.To(int32(0))
						ctx.vm.Spec.Volumes[0].UnitNumber = nil
					},
					expectAllowed: false,
					validate: doValidateWithMsg(
						field.Required(volPath.Index(0).Child("controllerType"), "").Error(),
					),
				},
			),
			Entry("should deny PVC volume with only unitNumber set",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Volumes[0].ControllerType = ""
						ctx.vm.Spec.Volumes[0].ControllerBusNumber = nil
						ctx.vm.Spec.Volumes[0].UnitNumber = ptr.To(int32(0))
					},
					expectAllowed: false,
					validate: doValidateWithMsg(
						field.Required(volPath.Index(0).Child("controllerType"), "").Error(),
						field.Required(volPath.Index(0).Child("controllerBusNumber"), "").Error(),
					),
				},
			),
			Entry("should deny PVC volume with controllerType and unitNumber but no controllerBusNumber",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Volumes[0].ControllerType = vmopv1.VirtualControllerTypeSCSI
						ctx.vm.Spec.Volumes[0].ControllerBusNumber = nil
						ctx.vm.Spec.Volumes[0].UnitNumber = ptr.To(int32(0))
					},
					expectAllowed: false,
					validate: doValidateWithMsg(
						field.Required(volPath.Index(0).Child("controllerBusNumber"), "").Error(),
					),
				},
			),
			Entry("should deny PVC volume with controllerBusNumber and unitNumber but no controllerType",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Volumes[0].ControllerType = ""
						ctx.vm.Spec.Volumes[0].ControllerBusNumber = ptr.To(int32(0))
						ctx.vm.Spec.Volumes[0].UnitNumber = ptr.To(int32(0))
					},
					expectAllowed: false,
					validate: doValidateWithMsg(
						field.Required(volPath.Index(0).Child("controllerType"), "").Error(),
					),
				},
			),
			Entry("should allow MicrosoftWSFC volume with a ReadWriteMany PVC and no controller assignment",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						// At Create time, the VM's controller topology is not
						// yet known -- it is only discovered once backfill
						// runs on Update. A MicrosoftWSFC volume cannot be
						// denied here for lacking a shared controller, since
						// nothing can assign one yet.
						pvc := &corev1.PersistentVolumeClaim{
							ObjectMeta: metav1.ObjectMeta{
								Name:      "wsfc-rwx-pvc",
								Namespace: ctx.vm.Namespace,
							},
							Spec: corev1.PersistentVolumeClaimSpec{
								AccessModes: []corev1.PersistentVolumeAccessMode{corev1.ReadWriteMany},
							},
						}
						Expect(ctx.Client.Create(ctx, pvc)).To(Succeed())

						ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name: "wsfc-vol",
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: "wsfc-rwx-pvc",
										},
									},
								},
								ApplicationType: vmopv1.VolumeApplicationTypeMicrosoftWSFC,
								DiskMode:        vmopv1.VolumeDiskModeIndependentPersistent,
							},
						}
					},
					expectAllowed: true,
				},
			),
		)
	})

	Context("availability zone and zone", func() {
		DescribeTable("create", doTest,
			Entry("should allow when VM specifies no availability zone, there are availability zones and zones",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						delete(ctx.vm.Labels, corev1.LabelTopologyZone)
					},
					expectAllowed: true,
				},
			),
			Entry("should allow when VM specifies no availability zone, there are no availability zones or zones",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						delete(ctx.vm.Labels, corev1.LabelTopologyZone)
						Expect(ctx.Client.Delete(ctx, builder.DummyAvailabilityZone())).To(Succeed())
						Expect(ctx.Client.Delete(ctx, builder.DummyZone(dummyNamespaceName))).To(Succeed())
					},
					expectAllowed: true,
				},
			),
			Entry("should allow when VM specifies valid availability zone, there are availability zones and zones",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						zoneName := builder.DummyZoneName
						ctx.vm.Labels[corev1.LabelTopologyZone] = zoneName
					},
					expectAllowed: true,
				},
			),
			Entry("when WorkloadDomainIsolation capability disabled and VKS node, should allow when VM specifies valid availability zone, there are availability zones but no zones",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.WorkloadDomainIsolation = false
						})
						zoneName := builder.DummyZoneName
						ctx.vm.Labels[vmopv1util.KubernetesNodeLabelKey] = ""
						ctx.vm.Labels[corev1.LabelTopologyZone] = zoneName
						Expect(ctx.Client.Delete(ctx, builder.DummyZone(dummyNamespaceName))).To(Succeed())
					},
					expectAllowed: true,
				},
			),
			Entry("when WorkloadDomainIsolation capability enabled and VKS node, should deny when VM specifies valid availability zone, there are availability zones but no zones",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						zoneName := builder.DummyZoneName
						ctx.vm.Labels[vmopv1util.KubernetesNodeLabelKey] = ""
						ctx.vm.Labels[corev1.LabelTopologyZone] = zoneName
						Expect(ctx.Client.Delete(ctx, builder.DummyZone(dummyNamespaceName))).To(Succeed())
					},
					expectAllowed: false,
				},
			),
			Entry("when WorkloadDomainIsolation capability enabled, should deny when VM specifies valid availability zone, there are availability zones but no zones",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						zoneName := builder.DummyZoneName
						ctx.vm.Labels[corev1.LabelTopologyZone] = zoneName
						Expect(ctx.Client.Delete(ctx, builder.DummyZone(dummyNamespaceName))).To(Succeed())
					},
					expectAllowed: false,
				},
			),
			Entry("when WorkloadDomainIsolation capability enabled, should deny when VM created by SSO user that specifies a zone being deleted",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.WorkloadDomainIsolation = true
						})
						zoneName := builder.DummyZoneName
						ctx.vm.Labels[corev1.LabelTopologyZone] = zoneName
						zone := &topologyv1.Zone{}
						Expect(ctx.Client.Get(ctx, client.ObjectKey{Name: zoneName, Namespace: dummyNamespaceName}, zone)).To(Succeed())
						zone.Finalizers = []string{"test"}
						Expect(ctx.Client.Update(ctx, zone)).To(Succeed())
						Expect(ctx.Client.Delete(ctx, zone)).To(Succeed())
					},
					expectAllowed: false,
				},
			),
			Entry("when WorkloadDomainIsolation capability enabled, should allow when VM created by admin that specifies a zone being deleted",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.WorkloadDomainIsolation = true
							ctx.IsPrivilegedAccount = true
						})
						zoneName := builder.DummyZoneName
						ctx.vm.Labels[corev1.LabelTopologyZone] = zoneName
						zone := &topologyv1.Zone{}
						Expect(ctx.Client.Get(ctx, client.ObjectKey{Name: zoneName, Namespace: dummyNamespaceName}, zone)).To(Succeed())
						zone.Finalizers = []string{"test"}
						Expect(ctx.Client.Update(ctx, zone)).To(Succeed())
						Expect(ctx.Client.Delete(ctx, zone)).To(Succeed())
					},
					expectAllowed: true,
				},
			),
			Entry("when WorkloadDomainIsolation capability enabled, should allow when VM created by CAPV (legacy NS and SA) that specifies a zone being deleted",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.WorkloadDomainIsolation = true
							ctx.UserInfo.Username = "system:serviceaccount:svc-tkg-domain-c52:default"
						})
						zoneName := builder.DummyZoneName
						ctx.vm.Labels[corev1.LabelTopologyZone] = zoneName
						zone := &topologyv1.Zone{}
						Expect(ctx.Client.Get(ctx, client.ObjectKey{Name: zoneName, Namespace: dummyNamespaceName}, zone)).To(Succeed())
						zone.Finalizers = []string{"test"}
						Expect(ctx.Client.Update(ctx, zone)).To(Succeed())
						Expect(ctx.Client.Delete(ctx, zone)).To(Succeed())
					},
					expectAllowed: true,
				},
			),
			Entry("when WorkloadDomainIsolation capability enabled, should allow when VM created by CAPV (new NS and capv-manager SA) that specifies a zone being deleted",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.WorkloadDomainIsolation = true
							ctx.UserInfo.Username = "system:serviceaccount:svc-tkg-123ab:capv-manager"
						})
						zoneName := builder.DummyZoneName
						ctx.vm.Labels[corev1.LabelTopologyZone] = zoneName
						zone := &topologyv1.Zone{}
						Expect(ctx.Client.Get(ctx, client.ObjectKey{Name: zoneName, Namespace: dummyNamespaceName}, zone)).To(Succeed())
						zone.Finalizers = []string{"test"}
						Expect(ctx.Client.Update(ctx, zone)).To(Succeed())
						Expect(ctx.Client.Delete(ctx, zone)).To(Succeed())
					},
					expectAllowed: true,
				},
			),
			Entry("should deny when VM specifies valid availability zone, there are no availability zones or zones",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						zoneName := builder.DummyZoneName
						ctx.vm.Labels[corev1.LabelTopologyZone] = zoneName
						Expect(ctx.Client.Delete(ctx, builder.DummyAvailabilityZone())).To(Succeed())
						Expect(ctx.Client.Delete(ctx, builder.DummyZone(dummyNamespaceName))).To(Succeed())
					},
					expectAllowed: false,
				},
			),
			Entry("should deny when VM specifies invalid availability zone, there are availability zones and zones",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Labels[corev1.LabelTopologyZone] = "invalid"
					},
					expectAllowed: false,
				},
			),
			Entry("should deny when VM specifies invalid availability zone, there are no availability zones or zones",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Labels[corev1.LabelTopologyZone] = "invalid"
						Expect(ctx.Client.Delete(ctx, builder.DummyAvailabilityZone())).To(Succeed())
						Expect(ctx.Client.Delete(ctx, builder.DummyZone(dummyNamespaceName))).To(Succeed())
					},
					expectAllowed: false,
				},
			),
		)
	})

	DescribeTable(
		"spec.className",
		doTest,

		//
		// FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET is disabled
		//
		Entry("require spec.className for privileged user when FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET is disabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.ClassName = ""
					ctx.IsPrivilegedAccount = true
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMImportNewNet = false
					})
				},
				validate: doValidateWithMsg(
					field.Required(field.NewPath("spec", "className"), "").Error(),
				),
			},
		),
		Entry("require spec.className for unprivileged user when FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET is disabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.ClassName = ""
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMImportNewNet = false
					})
				},
				validate: doValidateWithMsg(
					field.Required(field.NewPath("spec", "className"), "").Error(),
				),
			},
		),

		//
		// FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET is enabled
		//
		Entry("allow empty spec.className for privileged user when FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET is enabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.ClassName = ""
					ctx.IsPrivilegedAccount = true
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMImportNewNet = true
					})
				},
				expectAllowed: true,
			},
		),
		Entry("forbid empty spec.className for unprivileged user when FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET is enabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.ClassName = ""
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMImportNewNet = true
					})
				},
				validate: doValidateWithMsg(
					field.Forbidden(field.NewPath("spec", "className"), "restricted to privileged users").Error(),
				),
			},
		),
	)

	DescribeTable(
		"spec.class and spec.className",
		doTest,

		Entry("should return error if class instance does not exist",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.ClassName = newVMClass
					ctx.vm.Spec.Class = &common.LocalObjectRef{
						Name: "new-class-instance",
					}
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMResizeCPUMemory = true
						config.Features.ImmutableClasses = true
					})
				},
				validate: doValidateWithMsg(
					field.Invalid(field.NewPath("spec", "class").Child("name"), "new-class-instance", invalidClassInstanceReference).Error(),
				),
			},
		),
		Entry("should error out if instance is not active",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.ClassName = newVMClass
					ctx.vm.Spec.Class = &common.LocalObjectRef{Name: "new-class-instance"}
					createVMClass(ctx)
					createInactiveClassInstance(ctx, "new-class-instance")
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMResizeCPUMemory = true
						config.Features.ImmutableClasses = true
					})
				},
				validate: doValidateWithMsg(
					field.Invalid(field.NewPath("spec", "class").Child("name"), "new-class-instance", invalidClassInstanceReferenceNotActive).Error(),
				),
			},
		),
		Entry("should return error if instance points to a different class than spec.className",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.ClassName = newVMClass
					ctx.vm.Spec.Class = &common.LocalObjectRef{Name: "new-class-instance"}
					createVMClass(ctx)
					createActiveClassInstanceWithWrongOwner(ctx, "new-class-instance", "random-vm-class")
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMResizeCPUMemory = true
						config.Features.ImmutableClasses = true
					})
				},
				validate: doValidateWithMsg(
					field.Invalid(field.NewPath("spec", "class").Child("name"), "new-class-instance", invalidClassInstanceReferenceOwnerMismatch).Error(),
				),
			},
		),
		Entry("should succeed if instance is valid, and is active",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.ClassName = newVMClass
					ctx.vm.Spec.Class = &common.LocalObjectRef{Name: "new-class-instance"}
					createVMClass(ctx)
					createActiveClassInstance(ctx, "new-class-instance", newVMClass)
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMResizeCPUMemory = true
						config.Features.ImmutableClasses = true
					})
				},
				expectAllowed: true,
			},
		),
	)

	DescribeTable(
		"spec.image",
		doTest,

		//
		// FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET is disabled
		//
		Entry("require spec.image for privileged user when FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET is disabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.Image = nil
					ctx.vm.Spec.ImageName = ""
					ctx.IsPrivilegedAccount = true
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMImportNewNet = false
					})
				},
				validate: doValidateWithMsg(
					field.Required(field.NewPath("spec", "image"), "").Error(),
				),
			},
		),
		Entry("require spec.image for unprivileged user when FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET is disabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.Image = nil
					ctx.vm.Spec.ImageName = ""
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMImportNewNet = false
					})
				},
				validate: doValidateWithMsg(
					field.Required(field.NewPath("spec", "image"), "").Error(),
				),
			},
		),
		Entry("require spec.image.kind for privileged user when FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET is disabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.Image = &vmopv1.VirtualMachineImageRef{}
					ctx.vm.Spec.ImageName = ""
					ctx.IsPrivilegedAccount = true
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMImportNewNet = false
					})
				},
				validate: doValidateWithMsg(
					field.Required(field.NewPath("spec", "image").Child("kind"), invalidImageKindMsg).Error(),
				),
			},
		),
		Entry("require spec.image.kind for unprivileged user when FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET is disabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.Image = &vmopv1.VirtualMachineImageRef{}
					ctx.vm.Spec.ImageName = ""
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMImportNewNet = false
					})
				},
				validate: doValidateWithMsg(
					field.Required(field.NewPath("spec", "image").Child("kind"), invalidImageKindMsg).Error(),
				),
			},
		),
		Entry("require valid spec.image.kind for privileged user when FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET is disabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.Image = &vmopv1.VirtualMachineImageRef{
						Kind: "invalid",
					}
					ctx.vm.Spec.ImageName = ""
					ctx.IsPrivilegedAccount = true
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMImportNewNet = false
					})
				},
				validate: doValidateWithMsg(
					field.Invalid(field.NewPath("spec", "image").Child("kind"), "invalid", invalidImageKindMsg).Error(),
				),
			},
		),
		Entry("require valid spec.image.kind for unprivileged user when FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET is disabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.Image = &vmopv1.VirtualMachineImageRef{
						Kind: "invalid",
					}
					ctx.vm.Spec.ImageName = ""
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMImportNewNet = false
					})
				},
				validate: doValidateWithMsg(
					field.Invalid(field.NewPath("spec", "image").Child("kind"), "invalid", invalidImageKindMsg).Error(),
				),
			},
		),

		// FSS_WCP_VMSERVICE_INCREMENTAL_RESTORE is enabled

		Entry("allow empty spec.image for privileged user when FSS_WCP_VMSERVICE_INCREMENTAL_RESTORE is enabled and VM contains restored annotation",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.Image = nil
					ctx.vm.Spec.ImageName = ""
					ctx.IsPrivilegedAccount = true
					ctx.vm.Annotations = map[string]string{
						vmopv1.RestoredVMAnnotation: "",
					}
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMIncrementalRestore = true
					})
				},
				expectAllowed: true,
			},
		),
		Entry("allow empty spec.image for privileged user when FSS_WCP_VMSERVICE_INCREMENTAL_RESTORE is enabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.Image = nil
					ctx.vm.Spec.ImageName = ""
					ctx.IsPrivilegedAccount = true
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMIncrementalRestore = true
					})
				},
				expectAllowed: true,
			},
		),
		Entry("require spec.image.kind for privileged user when FSS_WCP_VMSERVICE_INCREMENTAL_RESTORE is enabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.Image = &vmopv1.VirtualMachineImageRef{}
					ctx.vm.Spec.ImageName = ""
					ctx.IsPrivilegedAccount = true
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMIncrementalRestore = true
					})
				},
				validate: doValidateWithMsg(
					field.Required(field.NewPath("spec", "image").Child("kind"), invalidImageKindMsg).Error(),
				),
			},
		),
		Entry("forbid empty spec.image for unprivileged user when FSS_WCP_VMSERVICE_INCREMENTAL_RESTORE is enabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.Image = nil
					ctx.vm.Spec.ImageName = ""
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMIncrementalRestore = true
					})
				},
				validate: doValidateWithMsg(
					field.Forbidden(field.NewPath("spec", "image"), "restricted to privileged users").Error(),
				),
			},
		),
		Entry("forbid empty spec.image for unprivileged user when FSS_WCP_VMSERVICE_INCREMENTAL_RESTORE is enabled and annotation is present",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.Image = nil
					ctx.vm.Spec.ImageName = ""
					ctx.IsPrivilegedAccount = false
					ctx.vm.Annotations = map[string]string{
						vmopv1.RestoredVMAnnotation: "",
					}
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMIncrementalRestore = true
					})
				},
				validate: doValidateWithMsg(
					field.Forbidden(field.NewPath("spec", "image"), "restricted to privileged users").Error(),
				),
			},
		),
		Entry("require spec.image.kind for unprivileged user when FSS_WCP_VMSERVICE_INCREMENTAL_RESTORE is enabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.Image = &vmopv1.VirtualMachineImageRef{}
					ctx.vm.Spec.ImageName = ""
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMIncrementalRestore = true
					})
				},
				validate: doValidateWithMsg(
					field.Required(field.NewPath("spec", "image").Child("kind"), invalidImageKindMsg).Error(),
				),
			},
		),
		Entry("require valid spec.image.kind for privileged user when FSS_WCP_VMSERVICE_INCREMENTAL_RESTORE is enabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.Image = &vmopv1.VirtualMachineImageRef{
						Kind: "invalid",
					}
					ctx.vm.Spec.ImageName = ""
					ctx.IsPrivilegedAccount = true
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMIncrementalRestore = true
					})
				},
				validate: doValidateWithMsg(
					field.Invalid(field.NewPath("spec", "image").Child("kind"), "invalid", invalidImageKindMsg).Error(),
				),
			},
		),
		Entry("require valid spec.image.kind for unprivileged user when FSS_WCP_VMSERVICE_INCREMENTAL_RESTORE is enabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.Image = &vmopv1.VirtualMachineImageRef{
						Kind: "invalid",
					}
					ctx.vm.Spec.ImageName = ""
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMIncrementalRestore = true
					})
				},
				validate: doValidateWithMsg(
					field.Invalid(field.NewPath("spec", "image").Child("kind"), "invalid", invalidImageKindMsg).Error(),
				),
			},
		),

		//
		// FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET is enabled
		//
		Entry("allow empty spec.image for privileged user when FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET is enabled and annotation is present",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.Image = nil
					ctx.vm.Spec.ImageName = ""
					ctx.IsPrivilegedAccount = true
					ctx.vm.Annotations = map[string]string{
						vmopv1.ImportedVMAnnotation: "",
					}
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMImportNewNet = true
					})
				},
				expectAllowed: true,
			},
		),
		Entry("(To be removed) allow empty spec.image for privileged user when FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET is enabled, but the annotation is not present",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.Image = nil
					ctx.vm.Spec.ImageName = ""
					ctx.IsPrivilegedAccount = true
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMImportNewNet = true
					})
				},
				expectAllowed: true,
			},
		),
		Entry("require spec.image.kind for privileged user when FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET is enabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.Image = &vmopv1.VirtualMachineImageRef{}
					ctx.vm.Spec.ImageName = ""
					ctx.IsPrivilegedAccount = true
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMImportNewNet = true
					})
				},
				validate: doValidateWithMsg(
					field.Required(field.NewPath("spec", "image").Child("kind"), invalidImageKindMsg).Error(),
				),
			},
		),
		Entry("forbid empty spec.image for unprivileged user when FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET is enabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.Image = nil
					ctx.vm.Spec.ImageName = ""
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMImportNewNet = true
					})
				},
				validate: doValidateWithMsg(
					field.Forbidden(field.NewPath("spec", "image"), "restricted to privileged users").Error(),
				),
			},
		),
		Entry("forbid empty spec.image for unprivileged user when FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET is enabled and annotation is present",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.Image = nil
					ctx.vm.Spec.ImageName = ""
					ctx.IsPrivilegedAccount = false
					ctx.vm.Annotations = map[string]string{
						vmopv1.ImportedVMAnnotation: "",
					}
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMImportNewNet = true
					})
				},
				validate: doValidateWithMsg(
					field.Forbidden(field.NewPath("spec", "image"), "restricted to privileged users").Error(),
				),
			},
		),
		Entry("require spec.image.kind for unprivileged user when FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET is enabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.Image = &vmopv1.VirtualMachineImageRef{}
					ctx.vm.Spec.ImageName = ""
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMImportNewNet = true
					})
				},
				validate: doValidateWithMsg(
					field.Required(field.NewPath("spec", "image").Child("kind"), invalidImageKindMsg).Error(),
				),
			},
		),
		Entry("require valid spec.image.kind for privileged user when FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET is enabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.Image = &vmopv1.VirtualMachineImageRef{
						Kind: "invalid",
					}
					ctx.vm.Spec.ImageName = ""
					ctx.IsPrivilegedAccount = true
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMImportNewNet = true
					})
				},
				validate: doValidateWithMsg(
					field.Invalid(field.NewPath("spec", "image").Child("kind"), "invalid", invalidImageKindMsg).Error(),
				),
			},
		),
		Entry("require valid spec.image.kind for unprivileged user when FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET is enabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.Image = &vmopv1.VirtualMachineImageRef{
						Kind: "invalid",
					}
					ctx.vm.Spec.ImageName = ""
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMImportNewNet = true
					})
				},
				validate: doValidateWithMsg(
					field.Invalid(field.NewPath("spec", "image").Child("kind"), "invalid", invalidImageKindMsg).Error(),
				),
			},
		),

		//
		// FSS_WCP_VMSERVICE_BYOK is disabled
		//
		Entry("disallow spec.crypto when FSS_WCP_VMSERVICE_BYOK is disabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.Crypto = &vmopv1.VirtualMachineCryptoSpec{}

					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.BringYourOwnEncryptionKey = false
					})
				},
				validate: func(response admission.Response) {
					Expect(string(response.Result.Reason)).To(Equal(field.Invalid(
						field.NewPath("spec", "crypto"),
						&vmopv1.VirtualMachineCryptoSpec{},
						"the Bring Your Own Key (Provider) feature is not enabled").Error()))
				},
			},
		),

		//
		// FSS_WCP_VMSERVICE_BYOK is enabled
		//
		Entry("allow spec.crypto.encryptionClassName when FSS_WCP_VMSERVICE_BYOK is enabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					const profileID = "4e3c2717-1d2c-400f-a3ac-1e75d67820b9"

					storageClass1 := builder.DummyStorageClassWithID(profileID)
					Expect(ctx.Client.Create(ctx, storageClass1)).To(Succeed())

					Expect(kubeutil.MarkEncryptedStorageClass(
						ctx,
						ctx.Client,
						*storageClass1,
						true)).To(Succeed())

					rlName := storageClass1.Name + ".storageclass.storage.k8s.io/persistentvolumeclaims"
					resourceQuota := builder.DummyResourceQuota(ctx.vm.Namespace, rlName)
					Expect(ctx.Client.Create(ctx, resourceQuota)).To(Succeed())

					ctx.vm.Spec.StorageClass = storageClass1.Name
					ctx.vm.Spec.Crypto = &vmopv1.VirtualMachineCryptoSpec{
						EncryptionClassName: fake,
					}
					ctx.vm.Spec.Volumes = nil

					var storageClass storagev1.StorageClass
					Expect(ctx.Client.Get(
						ctx,
						client.ObjectKey{Name: ctx.vm.Spec.StorageClass},
						&storageClass)).To(Succeed())

					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.BringYourOwnEncryptionKey = true
					})
				},
				expectAllowed: true,
			},
		),
		Entry("disallow spec.crypto.encryptionClassName for non-encryption storage class when FSS_WCP_VMSERVICE_BYOK is enabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					const profileID = "4e3c2717-1d2c-400f-a3ac-1e75d67820b9"

					storageClass1 := builder.DummyStorageClassWithID(profileID)
					Expect(ctx.Client.Create(ctx, storageClass1)).To(Succeed())

					Expect(kubeutil.MarkEncryptedStorageClass(
						ctx,
						ctx.Client,
						*storageClass1,
						false)).To(Succeed())

					rlName := storageClass1.Name + ".storageclass.storage.k8s.io/persistentvolumeclaims"
					resourceQuota := builder.DummyResourceQuota(ctx.vm.Namespace, rlName)
					Expect(ctx.Client.Create(ctx, resourceQuota)).To(Succeed())

					ctx.vm.Spec.StorageClass = storageClass1.Name
					ctx.vm.Spec.Crypto = &vmopv1.VirtualMachineCryptoSpec{
						EncryptionClassName: fake,
					}
					ctx.vm.Spec.Volumes = nil

					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.BringYourOwnEncryptionKey = true
					})
				},
				validate: doValidateWithMsg(
					`spec.crypto.encryptionClassName: Invalid value: "fake": requires spec.storageClass specify an encryption storage class`),
			},
		),
		Entry("allow volume when spec.crypto.encryptionClassName is non-empty when FSS_WCP_VMSERVICE_BYOK is enabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					const profileID = "4e3c2717-1d2c-400f-a3ac-1e75d67820b9"

					storageClass1 := builder.DummyStorageClassWithID(profileID)
					Expect(ctx.Client.Create(ctx, storageClass1)).To(Succeed())

					Expect(kubeutil.MarkEncryptedStorageClass(
						ctx,
						ctx.Client,
						*storageClass1,
						true)).To(Succeed())

					storageClass2 := builder.DummyStorageClass()
					storageClass2.Name += "2"
					Expect(ctx.Client.Create(ctx, storageClass2)).To(Succeed())

					resourceQuota := builder.DummyResourceQuota(
						ctx.vm.Namespace,
						storageClass1.Name+".storageclass.storage.k8s.io/persistentvolumeclaims",
						storageClass2.Name+".storageclass.storage.k8s.io/persistentvolumeclaims")
					Expect(ctx.Client.Create(ctx, resourceQuota)).To(Succeed())

					pvc := builder.DummyPersistentVolumeClaim()
					pvc.Name = builder.DummyPVCName
					pvc.Namespace = ctx.vm.Namespace
					pvc.Spec.StorageClassName = ptr.To(storageClass2.Name)
					Expect(ctx.Client.Create(ctx, pvc)).To(Succeed())

					ctx.vm.Spec.StorageClass = storageClass1.Name
					ctx.vm.Spec.Crypto = &vmopv1.VirtualMachineCryptoSpec{
						EncryptionClassName: fake,
					}

					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.BringYourOwnEncryptionKey = true
					})
				},
				expectAllowed: true,
			},
		),
	)

	// The storage policy that decides whether or not a VM may specify an
	// EncryptionClass comes from the VolumeAttributesClass when the VM
	// specifies one, otherwise from the StorageClass.
	Context("spec.crypto with spec.volumeAttributesClassName", func() {
		const (
			scProfileID  = "4e3c2717-1d2c-400f-a3ac-1e75d67820b9"
			vacProfileID = "c1d3a5b7-9e2f-4a68-8b0d-7f6e5d4c3b2a"
		)

		// setupVMWithVAC creates the StorageClass and the VolumeAttributesClass
		// the VM specifies, and records whether or not the storage policy of
		// each is encrypted. The VolumeAttributesClass's policy is associated
		// with the VM's namespace. The VM specifies an EncryptionClass.
		setupVMWithVAC := func(
			ctx *unitValidatingWebhookContext,
			scEncrypted, vacEncrypted bool) {

			sc := builder.DummyStorageClassWithID(scProfileID)
			Expect(ctx.Client.Create(ctx, sc)).To(Succeed())
			markStoragePolicyEncrypted(ctx, scProfileID, scEncrypted)

			vac := builder.DummyVolumeAttributesClassWithID(vacProfileID)
			Expect(ctx.Client.Create(ctx, vac)).To(Succeed())
			markStoragePolicyEncrypted(ctx, vacProfileID, vacEncrypted)

			Expect(ctx.Client.Create(ctx, builder.DummyStoragePolicyQuota(
				vac.Name+"-storagepolicyquota",
				ctx.vm.Namespace,
				vacProfileID))).To(Succeed())

			ctx.vm.Spec.StorageClass = sc.Name
			ctx.vm.Spec.VolumeAttributesClassName = vac.Name
			ctx.vm.Spec.Crypto = &vmopv1.VirtualMachineCryptoSpec{
				EncryptionClassName: fake,
			}
			ctx.vm.Spec.Volumes = nil
		}

		BeforeEach(func() {
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.BringYourOwnEncryptionKey = true
				config.Features.PodVMOnStretchedSupervisor = true
				config.Features.StoragePolicyMutability = true
			})
		})

		It("uses the current policy for both the VM and its shared disk on every request", Label("experimental"), func() {
			setupVMWithVAC(ctx, false, true)
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.VMSharedDisks = true
			})
			pvc := builder.DummyPersistentVolumeClaim()
			pvc.Namespace = ctx.vm.Namespace
			pvc.Spec.VolumeAttributesClassName = ptr.To(ctx.vm.Spec.VolumeAttributesClassName)
			Expect(ctx.Client.Create(ctx, pvc)).To(Succeed())
			vol := builder.DummyPVCVolume("shared", pvc.Name)
			vol.SharingMode = vmopv1.VolumeSharingModeMultiWriter
			ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{vol}
			setControllerForPVC(ctx.vm)

			var err error
			ctx.WebhookRequestContext.Obj, err = builder.ToUnstructured(ctx.vm)
			Expect(err).NotTo(HaveOccurred())
			response := ctx.ValidateCreate(&ctx.WebhookRequestContext)
			Expect(response.Allowed).To(BeFalse())
			doValidateOnlyMsg(
				`spec.volumes[0].sharingMode: Invalid value: "MultiWriter": MultiWriter disk sharing is not supported for encrypted volumes`)(response)

			// With encryption disabled, the disk is valid but the VM's
			// EncryptionClass is no longer allowed.
			var policy infrav1.StoragePolicy
			key := client.ObjectKey{
				Namespace: pkgcfg.FromContext(ctx).PodNamespace,
				Name:      kubeutil.GetStoragePolicyObjectName(vacProfileID),
			}
			Expect(ctx.Client.Get(ctx, key, &policy)).To(Succeed())
			policy.Status.Encrypted = false
			Expect(ctx.Client.Status().Update(ctx, &policy)).To(Succeed())

			response = ctx.ValidateCreate(&ctx.WebhookRequestContext)
			Expect(response.Allowed).To(BeFalse())
			doValidateOnlyMsg(
				`spec.crypto.encryptionClassName: Invalid value: "fake": requires spec.volumeAttributesClassName specify an encryption storage policy`)(response)
		})

		DescribeTable("create", doTest,
			Entry("allow spec.crypto.encryptionClassName when only the VolumeAttributesClass's storage policy is encrypted",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						setupVMWithVAC(ctx, false, true)
					},
					expectAllowed: true,
				},
			),
			Entry("disallow spec.crypto.encryptionClassName when only the StorageClass's storage policy is encrypted",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						setupVMWithVAC(ctx, true, false)
					},
					validate: doValidateOnlyMsg(
						`spec.crypto.encryptionClassName: Invalid value: "fake": requires spec.volumeAttributesClassName specify an encryption storage policy`),
				},
			),
			Entry("disallow spec.crypto.encryptionClassName when neither storage policy is encrypted",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						setupVMWithVAC(ctx, false, false)
					},
					validate: doValidateOnlyMsg(
						`spec.crypto.encryptionClassName: Invalid value: "fake": requires spec.volumeAttributesClassName specify an encryption storage policy`),
				},
			),
			Entry("allow spec.crypto.encryptionClassName when both storage policies are encrypted",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						setupVMWithVAC(ctx, true, true)
					},
					expectAllowed: true,
				},
			),
			// A VolumeAttributesClass that does not exist is invalid on
			// spec.volumeAttributesClassName twice: once when the
			// VolumeAttributesClass itself is validated, and once when
			// spec.crypto.encryptionClassName is, which cannot be done without the
			// VM's storage policy. It is not an internal error of the
			// EncryptionClass.
			Entry("disallow when the VolumeAttributesClass is not found",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						setupVMWithVAC(ctx, true, true)
						ctx.vm.Spec.VolumeAttributesClassName += "-not-found"
					},
					validate: doValidateOnlyMsg(
						`spec.volumeAttributesClassName: Invalid value: "dummy-vac-not-found": volumeattributesclasses.storage.k8s.io "dummy-vac-not-found" not found`,
						`spec.volumeAttributesClassName: Not found: "dummy-vac-not-found"`),
				},
			),
			Entry("disallow when the VolumeAttributesClass has no storage policy ID",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						setupVMWithVAC(ctx, true, true)

						var vac storagev1.VolumeAttributesClass
						Expect(ctx.Client.Get(ctx, client.ObjectKey{
							Name: ctx.vm.Spec.VolumeAttributesClassName,
						}, &vac)).To(Succeed())
						vac.Parameters = nil
						Expect(ctx.Client.Update(ctx, &vac)).To(Succeed())
					},
					validate: doValidateOnlyMsg(
						`spec.volumeAttributesClassName: Invalid value: "dummy-vac": VolumeAttributesClass "dummy-vac" does not have "storagePolicyID" parameter`,
						`spec.crypto.encryptionClassName: Internal error: failed to get storage policy ID from VolumeAttributesClass "dummy-vac": VolumeAttributesClass "dummy-vac" does not have "storagePolicyID" parameter`),
				},
			),
			// While the capability is not enabled the VolumeAttributesClass is rejected
			// and not considered, so the EncryptionClass is validated against the
			// StorageClass's storage policy.
			Entry("disallow the VolumeAttributesClass when the StoragePolicyMutability feature is disabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						setupVMWithVAC(ctx, true, true)
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.StoragePolicyMutability = false
						})
					},
					validate: doValidateOnlyMsg(
						`spec.volumeAttributesClassName: Invalid value: "dummy-vac": VolumeAttributesClass "dummy-vac" object is specified but capability is not enabled`),
				},
			),
			Entry("disallow the VolumeAttributesClass and the EncryptionClass when the StoragePolicyMutability feature is disabled and the StorageClass's storage policy is not encrypted",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						setupVMWithVAC(ctx, false, true)
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.StoragePolicyMutability = false
						})
					},
					validate: doValidateOnlyMsg(
						`spec.volumeAttributesClassName: Invalid value: "dummy-vac": VolumeAttributesClass "dummy-vac" object is specified but capability is not enabled`,
						`spec.crypto.encryptionClassName: Invalid value: "fake": requires spec.storageClass specify an encryption storage class`),
				},
			),
		)
	})

	Context("Annotations", func() {
		annotationPath := field.NewPath("metadata", "annotations")

		DescribeTable("create", doTest,
			Entry("should disallow creating VM with admin-only annotations set by SSO user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						setAdminAnnotations(ctx.vm, "")
					},
					validate: doValidateWithMsg(
						field.Forbidden(annotationPath.Key(vmopv1.RestoredVMAnnotation), "modifying this annotation is not allowed for non-admin users").Error(),
						field.Forbidden(annotationPath.Key(vmopv1.ImportedVMAnnotation), "modifying this annotation is not allowed for non-admin users").Error(),
						field.Forbidden(annotationPath.Key(vmopv1.FailedOverVMAnnotation), "modifying this annotation is not allowed for non-admin users").Error(),
						field.Forbidden(annotationPath.Key(vmopv1.InstanceIDAnnotation), "modifying this annotation is not allowed for non-admin users").Error(),
						field.Forbidden(annotationPath.Key(vmopv1.FirstBootDoneAnnotation), "modifying this annotation is not allowed for non-admin users").Error(),
						field.Forbidden(annotationPath.Key(anno2extraconfig.ManagementProxyAllowListAnnotation), "modifying this annotation is not allowed for non-admin users").Error(),
						field.Forbidden(annotationPath.Key(anno2extraconfig.ManagementProxyWatermarkAnnotation), "modifying this annotation is not allowed for non-admin users").Error(),
						field.Forbidden(annotationPath.Key(vmopv1.VirtualMachineBackupVersionAnnotation), "modifying this annotation is not allowed for non-admin users").Error(),
					),
				},
			),
			Entry("should allow creating VM with admin-only annotations set by service user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = true
						setAdminAnnotations(ctx.vm, "")
					},
					expectAllowed: true,
				},
			),
			Entry("should allow creating VM with admin-only annotations set by WCP user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						fakeWCPUser := "sso:wcp-12345-fake-machineid-67890@vsphere.local"
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.PrivilegedUsers = fakeWCPUser
						})

						ctx.UserInfo.Username = fakeWCPUser
						ctx.IsPrivilegedAccount = pkgbuilder.IsPrivilegedAccount(ctx.WebhookContext, ctx.UserInfo)

						setAdminAnnotations(ctx.vm, "")
					},
					expectAllowed: true,
				},
			),
			Entry("should allow creating VM with cluster module",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Annotations[pkgconst.ClusterModuleNameAnnotationKey] = dummyClusterModuleAnnVal
						ctx.vm.Spec.Reserved = &vmopv1.VirtualMachineReservedSpec{
							ResourcePolicyName: "resource-policy",
						}
					},
					expectAllowed: true,
				},
			),
			Entry("should disallow creating VM with backup version annotation set by SSO user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Annotations[vmopv1.VirtualMachineBackupVersionAnnotation] = dummyBackupVersionVal
					},
					validate: doValidateWithMsg(
						`metadata.annotations[vmoperator.vmware.com/backup-version]: Forbidden: modifying this annotation is not allowed for non-admin users`),
				},
			),
			Entry("should allow creating VM with backup version annotation set by service user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = true
						ctx.vm.Annotations[vmopv1.VirtualMachineBackupVersionAnnotation] = dummyBackupVersionVal
					},
					expectAllowed: true,
				},
			),
			Entry("should disallow creating VM with empty backup version annotation set by SSO user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Annotations[vmopv1.VirtualMachineBackupVersionAnnotation] = ""
					},
					validate: doValidateWithMsg(
						`metadata.annotations[vmoperator.vmware.com/backup-version]: Forbidden: modifying this annotation is not allowed for non-admin users`),
				},
			),
			Entry("should allow creating VM with empty backup version annotation set by service user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = true
						ctx.vm.Annotations[vmopv1.VirtualMachineBackupVersionAnnotation] = ""
					},
					expectAllowed: true,
				},
			),
			Entry("should disallow creating VM with cluster module without resource policy",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Annotations[pkgconst.ClusterModuleNameAnnotationKey] = dummyClusterModuleAnnVal
					},
					validate: doValidateWithMsg(
						`metadata.annotations[vsphere-cluster-module-group]: Forbidden: cluster module assignment requires spec.reserved.resourcePolicyName to specify a VirtualMachineSetResourcePolicy`),
				},
			),
		)

		DescribeTable("create with a create marker that has an empty value",
			func(key string, privileged bool) {
				var validate func(admission.Response)
				if !privileged {
					validate = doValidateWithMsg(
						field.Forbidden(annotationPath.Key(key), "modifying this annotation is not allowed for non-admin users").Error())
				}
				doTest(testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = privileged
						ctx.vm.Annotations[key] = ""
					},
					validate:      validate,
					expectAllowed: privileged,
				})
			},
			Entry("should disallow restored VM annotation by SSO user", vmopv1.RestoredVMAnnotation, false),
			Entry("should disallow failed over VM annotation by SSO user", vmopv1.FailedOverVMAnnotation, false),
			Entry("should disallow imported VM annotation by SSO user", vmopv1.ImportedVMAnnotation, false),
			Entry("should allow restored VM annotation by service user", vmopv1.RestoredVMAnnotation, true),
			Entry("should allow failed over VM annotation by service user", vmopv1.FailedOverVMAnnotation, true),
			Entry("should allow imported VM annotation by service user", vmopv1.ImportedVMAnnotation, true),
		)
	})

	Context("Label", func() {
		labelPath := field.NewPath("metadata", "labels")

		DescribeTable("create", doTest,
			Entry("should disallow creating VM with admin-only labels set by SSO user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Labels[vmopv1.PausedVMLabelKey] = dummyPausedVMLabelVal
					},
					validate: doValidateWithMsg(
						field.Forbidden(labelPath.Child(vmopv1.PausedVMLabelKey), "modifying this label is not allowed for non-admin users").Error()),
				},
			),
			Entry("should allow creating VM with admin-only label set by service user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = true
						ctx.vm.Labels[vmopv1.PausedVMLabelKey] = dummyPausedVMLabelVal
					},
					expectAllowed: true,
				},
			),
		)
	})

	Context("Readiness Probe", func() {

		DescribeTable("create", doTest,
			Entry("should fail when Readiness probe has multiple actions #1",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						cm := &corev1.ConfigMap{
							ObjectMeta: metav1.ObjectMeta{
								Name:      config.ProviderConfigMapName,
								Namespace: ctx.Namespace,
							},
							Data: make(map[string]string),
						}
						Expect(ctx.Client.Create(ctx, cm)).To(Succeed())

						ctx.vm.Spec.ReadinessProbe = &vmopv1.VirtualMachineReadinessProbeSpec{
							TCPSocket:      &vmopv1.TCPSocketAction{},
							GuestHeartbeat: &vmopv1.GuestHeartbeatAction{},
						}
					},
					validate: doValidateWithMsg(
						`spec.readinessProbe: Forbidden: only one action can be specified`),
				},
			),
			Entry("should fail when Readiness probe has multiple actions #2",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.ReadinessProbe = &vmopv1.VirtualMachineReadinessProbeSpec{
							GuestInfo: []vmopv1.GuestInfoAction{
								{
									Key: "my-key",
								},
							},
							GuestHeartbeat: &vmopv1.GuestHeartbeatAction{},
						}
					},
					validate: doValidateWithMsg(
						`spec.readinessProbe: Forbidden: only one action can be specified`),
				},
			),
			Entry("should deny when TCP readiness probe is specified under VPC networking",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.ReadinessProbe = &vmopv1.VirtualMachineReadinessProbeSpec{
							TCPSocket: &vmopv1.TCPSocketAction{},
						}
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.NetworkProviderType = pkgcfg.NetworkProviderTypeVPC
						})
					},
					validate: doValidateWithMsg(
						`spec.readinessProbe.tcpSocket: Forbidden: VPC networking doesn't allow TCP readiness probe to be specified`),
				},
			),
			Entry("should deny TCP readiness probe with VPC via PerNamespaceNetworkProvider",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.ReadinessProbe = &vmopv1.VirtualMachineReadinessProbeSpec{
							TCPSocket: &vmopv1.TCPSocketAction{},
						}
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.PerNamespaceNetworkProvider = true
						})
						Expect(ctx.Client.Create(ctx, &netopv1alpha1.NetworkSettings{
							ObjectMeta: metav1.ObjectMeta{
								Name:      "default",
								Namespace: ctx.vm.Namespace,
							},
							Provider: netopv1alpha1.NetworkProviderVPC,
						})).To(Succeed())
					},
					validate: doValidateWithMsg(
						`spec.readinessProbe.tcpSocket: Forbidden: VPC networking doesn't allow TCP readiness probe to be specified`),
				},
			),
			Entry("should allow when non-TCP readiness probe is specified under VPC networking",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.ReadinessProbe = &vmopv1.VirtualMachineReadinessProbeSpec{
							GuestHeartbeat: &vmopv1.GuestHeartbeatAction{},
						}
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.NetworkProviderType = pkgcfg.NetworkProviderTypeVPC
						})
					},
					expectAllowed: true,
				},
			),
			Entry("should deny when restricted network and TCP port in readiness probe is not 6443",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						cm := &corev1.ConfigMap{
							ObjectMeta: metav1.ObjectMeta{
								Name:      config.ProviderConfigMapName,
								Namespace: ctx.Namespace,
							},
							Data: make(map[string]string),
						}
						cm.Data["IsRestrictedNetwork"] = "true"

						Expect(ctx.Client.Create(ctx, cm)).To(Succeed())

						portValue := 443
						ctx.vm.Spec.ReadinessProbe = &vmopv1.VirtualMachineReadinessProbeSpec{
							TCPSocket: &vmopv1.TCPSocketAction{Port: intstr.FromInt(portValue)},
						}

					},
					validate: doValidateWithMsg(
						`spec.readinessProbe.tcpSocket.port: Unsupported value: 443: supported values: "6443"`),
				},
			),
			Entry("should allow when restricted network and TCP port in readiness probe is 6443",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						cm := &corev1.ConfigMap{
							ObjectMeta: metav1.ObjectMeta{
								Name:      config.ProviderConfigMapName,
								Namespace: ctx.Namespace,
							},
							Data: make(map[string]string),
						}
						cm.Data["IsRestrictedNetwork"] = "true"

						Expect(ctx.Client.Create(ctx, cm)).To(Succeed())

						portValue := 6443
						ctx.vm.Spec.ReadinessProbe = &vmopv1.VirtualMachineReadinessProbeSpec{
							TCPSocket: &vmopv1.TCPSocketAction{Port: intstr.FromInt(portValue)},
						}

					},
					expectAllowed: true,
				},
			),
			Entry("should allow when not restricted network and TCP port in readiness probe is not 6443",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						cm := &corev1.ConfigMap{
							ObjectMeta: metav1.ObjectMeta{
								Name:      config.ProviderConfigMapName,
								Namespace: ctx.Namespace,
							},
							Data: make(map[string]string),
						}

						Expect(ctx.Client.Create(ctx, cm)).To(Succeed())

						portValue := 443
						ctx.vm.Spec.ReadinessProbe = &vmopv1.VirtualMachineReadinessProbeSpec{
							TCPSocket: &vmopv1.TCPSocketAction{Port: intstr.FromInt(portValue)},
						}

					},
					expectAllowed: true,
				},
			),
		)
	})

	Context("StorageClass", func() {

		DescribeTable("StorageClass create", doTest,
			Entry("storage class is empty",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.StorageClass = ""
					},
					validate: doValidateWithMsg(
						`spec.storageClass: Required value`),
				},
			),
			Entry("storage class is empty for a privileged user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = true
						ctx.vm.Spec.StorageClass = ""
					},
					validate: doValidateWithMsg(
						`spec.storageClass: Required value`),
				},
			),
			Entry("storage class not found",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.StorageClass = builder.DummyStorageClassName
					},
					validate: doValidateWithMsg(
						`spec.storageClass: Invalid value: "dummy-storage-class": storageclasses.storage.k8s.io "dummy-storage-class" not found`),
				},
			),
			Entry("storage class not associated with namespace",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						storageClass := builder.DummyStorageClass()
						Expect(ctx.Client.Create(ctx, storageClass)).To(Succeed())
						ctx.vm.Spec.StorageClass = storageClass.Name

						rlName := "not-found" + ".storageclass.storage.k8s.io/persistentvolumeclaims"
						resourceQuota := builder.DummyResourceQuota(ctx.vm.Namespace, rlName)
						Expect(ctx.Client.Create(ctx, resourceQuota)).To(Succeed())
					},
					validate: doValidateWithMsg(
						`spec.storageClass: Invalid value: "dummy-storage-class": Storage policy is not associated with the namespace dummy-vm-namespace-for-webhook-validation`),
				},
			),
			Entry("storage class associated with namespace",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						storageClass := builder.DummyStorageClass()
						Expect(ctx.Client.Create(ctx, storageClass)).To(Succeed())
						ctx.vm.Spec.StorageClass = storageClass.Name

						rlName := storageClass.Name + ".storageclass.storage.k8s.io/persistentvolumeclaims"
						resourceQuota := builder.DummyResourceQuota(ctx.vm.Namespace, rlName)
						Expect(ctx.Client.Create(ctx, resourceQuota)).To(Succeed())
					},
					expectAllowed: true,
				},
			),
		)

		Context("PodVMOnStretchedSupervisor is enabled", func() {

			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.PodVMOnStretchedSupervisor = true
				})
			})

			DescribeTable("StorageClass create", doTest,
				Entry("storage class associated with namespace",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							storageClass := builder.DummyStorageClassWithID("my-policy-id")
							Expect(ctx.Client.Create(ctx, storageClass)).To(Succeed())
							ctx.vm.Spec.StorageClass = storageClass.Name

							storagePolicyQuota := builder.DummyStoragePolicyQuota(
								storageClass.Name+"-storagepolicyquota", ctx.vm.Namespace, "my-policy-id")
							Expect(ctx.Client.Create(ctx, storagePolicyQuota)).To(Succeed())
						},
						expectAllowed: true,
					},
				),
				Entry("storage class not associated with namespace",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							storageClass := builder.DummyStorageClassWithID("my-policy-id")
							Expect(ctx.Client.Create(ctx, storageClass)).To(Succeed())
							ctx.vm.Spec.StorageClass = storageClass.Name

							storagePolicyQuota := builder.DummyStoragePolicyQuota(
								storageClass.Name+"-storagepolicyquota", ctx.vm.Namespace, "some-other-id")
							Expect(ctx.Client.Create(ctx, storagePolicyQuota)).To(Succeed())
						},
						validate: doValidateWithMsg(
							`spec.storageClass: Invalid value: "dummy-storage-class": Storage policy is not associated with the namespace dummy-vm-namespace-for-webhook-validation by object dummy-storage-class`),
					},
				),
				Entry("WFFC storage class associated with namespace",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							storageClass := builder.DummyStorageClassWithID("my-policy-id")
							baseSCName := storageClass.Name
							storageClass.Name += "wffc"
							Expect(ctx.Client.Create(ctx, storageClass)).To(Succeed())
							ctx.vm.Spec.StorageClass = storageClass.Name

							storagePolicyQuota := builder.DummyStoragePolicyQuota(
								baseSCName+"-storagepolicyquota", ctx.vm.Namespace, "my-policy-id")
							Expect(ctx.Client.Create(ctx, storagePolicyQuota)).To(Succeed())
						},
						expectAllowed: true,
					},
				),
			)
		})
	})

	Context("VolumeAttributesClass", func() {

		BeforeEach(func() {
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.PodVMOnStretchedSupervisor = true
				config.Features.StoragePolicyMutability = true
			})
		})

		DescribeTable("VolumeAttributesClass create", doTest,
			Entry("volume attributes class specified without a storage class",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.StorageClass = ""

						volumeAttributesClass := builder.DummyVolumeAttributesClass()
						Expect(ctx.Client.Create(ctx, volumeAttributesClass)).To(Succeed())
						ctx.vm.Spec.VolumeAttributesClassName = volumeAttributesClass.Name

						storagePolicyQuota := builder.DummyStoragePolicyQuota(
							volumeAttributesClass.Name+"-storagepolicyquota", ctx.vm.Namespace, "id42")
						Expect(ctx.Client.Create(ctx, storagePolicyQuota)).To(Succeed())
					},
					validate: doValidateWithMsg(
						`spec.storageClass: Required value`),
				},
			),
			Entry("volume attributes class not found",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						storageClass := builder.DummyStorageClassWithoutPolicyID()
						Expect(ctx.Client.Create(ctx, storageClass)).To(Succeed())
						ctx.vm.Spec.StorageClass = storageClass.Name
						ctx.vm.Spec.VolumeAttributesClassName = builder.DummyVolumeAttributesClassName
					},
					validate: doValidateWithMsg(
						`spec.volumeAttributesClassName: Invalid value: "dummy-vac": volumeattributesclasses.storage.k8s.io "dummy-vac" not found`),
				},
			),

			Entry("volume attributes class not associated with namespace",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						storageClass := builder.DummyStorageClassWithoutPolicyID()
						Expect(ctx.Client.Create(ctx, storageClass)).To(Succeed())
						ctx.vm.Spec.StorageClass = storageClass.Name

						volumeAttributesClass := builder.DummyVolumeAttributesClass()
						Expect(ctx.Client.Create(ctx, volumeAttributesClass)).To(Succeed())
						ctx.vm.Spec.VolumeAttributesClassName = volumeAttributesClass.Name

						storagePolicyQuota := builder.DummyStoragePolicyQuota(
							volumeAttributesClass.Name+"-storagepolicyquota", ctx.vm.Namespace, "some-other-id")
						Expect(ctx.Client.Create(ctx, storagePolicyQuota)).To(Succeed())
					},
					validate: doValidateWithMsg(
						`spec.volumeAttributesClassName: Invalid value: "dummy-vac": Storage policy is not associated with the namespace dummy-vm-namespace-for-webhook-validation by object dummy-vac`),
				},
			),
			Entry("volume attributes class associated with namespace without storage class policy id",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						storageClass := builder.DummyStorageClassWithoutPolicyID()
						Expect(ctx.Client.Create(ctx, storageClass)).To(Succeed())
						ctx.vm.Spec.StorageClass = storageClass.Name

						volumeAttributesClass := builder.DummyVolumeAttributesClassWithID("id-from-vac")
						Expect(ctx.Client.Create(ctx, volumeAttributesClass)).To(Succeed())
						ctx.vm.Spec.VolumeAttributesClassName = volumeAttributesClass.Name

						storagePolicyQuota := builder.DummyStoragePolicyQuota(
							volumeAttributesClass.Name+"-storagepolicyquota", ctx.vm.Namespace, "id-from-vac")
						Expect(ctx.Client.Create(ctx, storagePolicyQuota)).To(Succeed())
					},
					expectAllowed: true,
				},
			),
			Entry("volume attributes class associated with namespace taking precedence of storage class policy id",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						storageClass := builder.DummyStorageClassWithID("id-from-storageclass")
						Expect(ctx.Client.Create(ctx, storageClass)).To(Succeed())
						ctx.vm.Spec.StorageClass = storageClass.Name

						volumeAttributesClass := builder.DummyVolumeAttributesClassWithID("id-from-vac")
						Expect(ctx.Client.Create(ctx, volumeAttributesClass)).To(Succeed())
						ctx.vm.Spec.VolumeAttributesClassName = volumeAttributesClass.Name

						storagePolicyQuota := builder.DummyStoragePolicyQuota(
							volumeAttributesClass.Name+"-storagepolicyquota", ctx.vm.Namespace, "id-from-vac")
						Expect(ctx.Client.Create(ctx, storagePolicyQuota)).To(Succeed())
					},
					expectAllowed: true,
				},
			),
			Entry("volume attributes class not specified and storage class missing policyID",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						storageClass := builder.DummyStorageClassWithoutPolicyID()
						Expect(ctx.Client.Create(ctx, storageClass)).To(Succeed())
						ctx.vm.Spec.StorageClass = storageClass.Name
					},
					validate: doValidateWithMsg(
						`spec.storageClass: Invalid value: "dummy-storage-class": StorageClass "dummy-storage-class" does not have "storagePolicyID" parameter`),
				},
			),
			Entry("volume attributes class not specified and storage class with policyID",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						storageClass := builder.DummyStorageClass()
						Expect(ctx.Client.Create(ctx, storageClass)).To(Succeed())
						ctx.vm.Spec.StorageClass = storageClass.Name

						storagePolicyQuota := builder.DummyStoragePolicyQuota(
							storageClass.Name+"-storagepolicyquota", ctx.vm.Namespace, "id42")
						Expect(ctx.Client.Create(ctx, storagePolicyQuota)).To(Succeed())
					},
					expectAllowed: true,
				},
			),
		)

		Context("StoragePolicyMutability is disabled", func() {

			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.StoragePolicyMutability = false
				})
			})

			DescribeTable("VAC create", doTest,
				Entry("block create if VAC is specified",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							storageClass := builder.DummyStorageClassWithID("id-from-storageclass")
							Expect(ctx.Client.Create(ctx, storageClass)).To(Succeed())
							ctx.vm.Spec.StorageClass = storageClass.Name

							ctx.vm.Spec.VolumeAttributesClassName = builder.DummyVolumeAttributesClassName
						},
						validate: doValidateWithMsg(
							`spec.volumeAttributesClassName: Invalid value: "dummy-vac": VolumeAttributesClass "dummy-vac" object is specified but capability is not enabled`),
					},
				),
			)
		})
	})

	Context("Bootstrap", func() {

		DescribeTable("bootstrap create", doTest,
			Entry("allow CloudInit bootstrap",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{},
						}
					},
					expectAllowed: true,
				},
			),
			Entry("allow LinuxPrep bootstrap",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							LinuxPrep: &vmopv1.VirtualMachineBootstrapLinuxPrepSpec{},
						}
					},
					expectAllowed: true,
				},
			),
			Entry("allow vAppConfig bootstrap",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							VAppConfig: &vmopv1.VirtualMachineBootstrapVAppConfigSpec{},
						}
					},
					expectAllowed: true,
				},
			),
			Entry("allow Sysprep bootstrap",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{
								RawSysprep: &common.SecretKeySelector{},
							},
						}
					},
					expectAllowed: true,
				},
			),
			Entry("disallow empty Sysprep bootstrap",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{},
						}
					},
					validate: doValidateWithMsg(
						`spec.bootstrap.sysprep: Invalid value: "sysPrep": either sysprep or rawSysprep must be provided`,
					),
				},
			),
			Entry("disallow CloudInit and LinuxPrep specified at the same time",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{},
							LinuxPrep: &vmopv1.VirtualMachineBootstrapLinuxPrepSpec{},
						}
					},
					validate: doValidateWithMsg(
						`spec.bootstrap.cloudInit: Forbidden: CloudInit may not be used with any other bootstrap provider`,
						`spec.bootstrap.linuxPrep: Forbidden: LinuxPrep may not be used with either CloudInit or Sysprep bootstrap providers`),
				},
			),
			Entry("disallow CloudInit and Sysprep specified at the same time",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{},
							Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{
								RawSysprep: &common.SecretKeySelector{},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.bootstrap.cloudInit: Forbidden: CloudInit may not be used with any other bootstrap provider`,
						`spec.bootstrap.sysprep: Forbidden: Sysprep may not be used with either CloudInit or LinuxPrep bootstrap providers`,
					),
				},
			),
			Entry("disallow CloudInit and vAppConfig specified at the same time",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							CloudInit:  &vmopv1.VirtualMachineBootstrapCloudInitSpec{},
							VAppConfig: &vmopv1.VirtualMachineBootstrapVAppConfigSpec{},
						}
					},
					validate: doValidateWithMsg(
						`spec.bootstrap.cloudInit: Forbidden: CloudInit may not be used with any other bootstrap provider`,
						`spec.bootstrap.vAppConfig: Forbidden: vAppConfig may not be used in conjunction with CloudInit bootstrap provider`,
					),
				},
			),
			Entry("disallow LinuxPrep and Sysprep specified at the same time",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							LinuxPrep: &vmopv1.VirtualMachineBootstrapLinuxPrepSpec{},
							Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{
								RawSysprep: &common.SecretKeySelector{},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.bootstrap.linuxPrep: Forbidden: LinuxPrep may not be used with either CloudInit or Sysprep bootstrap providers`,
						`spec.bootstrap.sysprep: Forbidden: Sysprep may not be used with either CloudInit or LinuxPrep bootstrap providers`,
					),
				},
			),
			Entry("allow LinuxPrep and vAppConfig specified at the same time",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							LinuxPrep:  &vmopv1.VirtualMachineBootstrapLinuxPrepSpec{},
							VAppConfig: &vmopv1.VirtualMachineBootstrapVAppConfigSpec{},
						}
					},
					expectAllowed: true,
				},
			),
			Entry("allow Sysprep and vAppConfig specified at the same time",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{
								RawSysprep: &common.SecretKeySelector{},
							},
							VAppConfig: &vmopv1.VirtualMachineBootstrapVAppConfigSpec{},
						}
					},
					expectAllowed: true,
				},
			),
			Entry("disallow CloudInit mixing inline CloudConfig and RawCloudConfig",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{
								CloudConfig:    &cloudinit.CloudConfig{},
								RawCloudConfig: &common.SecretKeySelector{},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.bootstrap.cloudInit: Invalid value: "cloudInit": cloudConfig and rawCloudConfig are mutually exclusive`,
					),
				},
			),
			Entry("disallow Sysprep mixing inline Sysprep and RawSysprep",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{
								Sysprep:    &sysprep.Sysprep{},
								RawSysprep: &common.SecretKeySelector{},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.bootstrap.sysprep: Invalid value: "sysPrep": sysprep and rawSysprep are mutually exclusive`,
					),
				},
			),
			Entry("disallow LinuxPrep mixing ScriptText Value From Secret and direct String pointer",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.GuestCustomizationVCDParity = true
						})

						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							LinuxPrep: &vmopv1.VirtualMachineBootstrapLinuxPrepSpec{
								ScriptText: &common.ValueOrSecretKeySelector{
									From:  &common.SecretKeySelector{},
									Value: ptr.To("foo"),
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.bootstrap.linuxPrep.scriptText.value: Invalid value: "value": from and value are mutually exclusive`,
					),
				},
			),
			Entry("disallow LinuxPrep VCD parity fields when capability is disabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.GuestCustomizationVCDParity = false
						})

						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							LinuxPrep: &vmopv1.VirtualMachineBootstrapLinuxPrepSpec{
								ExpirePasswordAfterNextLogin: true,
								Password:                     &common.PasswordSecretKeySelector{},
								ScriptText:                   &common.ValueOrSecretKeySelector{},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.bootstrap.linuxPrep.expirePasswordAfterNextLogin: Forbidden: VC guest customization VCD parity capability is not enabled`,
						`spec.bootstrap.linuxPrep.password: Forbidden: VC guest customization VCD parity capability is not enabled`,
						`spec.bootstrap.linuxPrep.scriptText: Forbidden: VC guest customization VCD parity capability is not enabled`,
					),
				},
			),

			Entry("disallow Sysprep mixing inline Sysprep identification",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							DomainName: "foo-domain",
						}
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{
								Sysprep: &sysprep.Sysprep{
									Identification: &sysprep.Identification{
										JoinWorkgroup: "foo-wg",
									},
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.bootstrap.sysprep.sysprep: Invalid value: "identification": spec.network.domainName and joinWorkgroup are mutually exclusive`,
						`spec.bootstrap.sysprep.sysprep: Invalid value: "identification": spec.network.domainName requires domainAdmin and domainAdminPassword selector to be set`,
					),
				},
			),
			Entry("disallow Sysprep mixing inline Sysprep identification",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{
								Sysprep: &sysprep.Sysprep{
									Identification: &sysprep.Identification{
										JoinWorkgroup: "foo-wg",
										DomainAdmin:   "admin@os.local",
									},
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.bootstrap.sysprep.sysprep: Invalid value: "identification": joinWorkgroup and domainAdmin/domainAdminPassword/domainOU are mutually exclusive`,
					),
				},
			),
			Entry("disallow vAppConfig mixing inline Properties and RawProperties",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							VAppConfig: &vmopv1.VirtualMachineBootstrapVAppConfigSpec{
								Properties: []common.KeyValueOrSecretKeySelectorPair{
									{
										Key: "key",
									},
								},
								RawProperties: "some-vapp-prop",
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.bootstrap.vAppConfig: Invalid value: "vAppConfig": properties and rawProperties are mutually exclusive`,
					),
				},
			),

			Entry("disallow vAppConfig mixing Properties Value From Secret and direct String pointer",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							VAppConfig: &vmopv1.VirtualMachineBootstrapVAppConfigSpec{
								Properties: []common.KeyValueOrSecretKeySelectorPair{
									{
										Key: "key",
										Value: common.ValueOrSecretKeySelector{
											From: &common.SecretKeySelector{
												Name: "secret-name",
												Key:  "key",
											},
											Value: ptr.To("value"),
										},
									},
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.bootstrap.vAppConfig.properties.value: Invalid value: "value": from and value are mutually exclusive`,
					),
				},
			),

			Entry("disallow vAppConfig inline Properties missing Key",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							VAppConfig: &vmopv1.VirtualMachineBootstrapVAppConfigSpec{
								Properties: []common.KeyValueOrSecretKeySelectorPair{
									{
										Value: common.ValueOrSecretKeySelector{
											Value: ptr.To("value"),
										},
									},
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.bootstrap.vAppConfig.properties.key: Invalid value: "key": key is a required field in vAppConfig Properties`,
					),
				},
			),

			Entry("disallow inline sysPrep autoLogon with missing autoLogonCount and password",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{
								Sysprep: &sysprep.Sysprep{
									GUIUnattended: &sysprep.GUIUnattended{
										AutoLogon: true,
									},
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.bootstrap.sysprep.sysprep: Invalid value: "guiUnattended": autoLogon requires autoLogonCount to be specified`,
						`spec.bootstrap.sysprep.sysprep: Invalid value: "guiUnattended": autoLogon requires password selector to be set`,
					),
				},
			),

			Entry("disallow inline sysPrep ScriptText Value From Secret and direct String pointer",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.GuestCustomizationVCDParity = true
						})
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{
								Sysprep: &sysprep.Sysprep{
									ScriptText: &common.ValueOrSecretKeySelector{
										From:  &common.SecretKeySelector{},
										Value: ptr.To("foo"),
									},
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.bootstrap.sysprep.sysprep.scriptText.value: Invalid value: "value": from and value are mutually exclusive`,
					),
				},
			),

			Entry("disallow Sysprep VCD parity fields when capability is disabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.GuestCustomizationVCDParity = false
						})

						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{
								Sysprep: &sysprep.Sysprep{
									ExpirePasswordAfterNextLogin: true,
									ScriptText:                   &common.ValueOrSecretKeySelector{},
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.bootstrap.sysprep.expirePasswordAfterNextLogin: Forbidden: VC guest customization VCD parity capability is not enabled`,
						`spec.bootstrap.sysprep.scriptText: Forbidden: VC guest customization VCD parity capability is not enabled`),
				},
			),
		)
	})

	Context("Network", func() {

		DescribeTable("network create with external network interface", doTest,
			Entry("allow VDS NetworkInterface",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = true
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.NetworkProviderType = pkgcfg.NetworkProviderTypeVDS
							config.Features.BringYourOwnNetworkInterface = true
						})
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
									ExternalRef: &common.LocalObjectRef{
										APIVersion: "netoperator.vmware.com/v1alpha1",
										Kind:       "NetworkInterface",
										Name:       "my-netif",
									},
								},
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("allow VPC SubnetPort with static addresses",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = true
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.NetworkProviderType = pkgcfg.NetworkProviderTypeVPC
							config.Features.BringYourOwnNetworkInterface = true
						})
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{},
						}
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
									ExternalRef: &common.LocalObjectRef{
										APIVersion: "crd.nsx.vmware.com/v1alpha1",
										Kind:       "SubnetPort",
										Name:       "my-subnetport",
									},
									DHCP4:     ptr.To(false),
									DHCP6:     ptr.To(false),
									Addresses: []string{"192.168.1.100/24"},
								},
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("disallow externalRef for non-privileged user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.NetworkProviderType = pkgcfg.NetworkProviderTypeVDS
							config.Features.BringYourOwnNetworkInterface = true
						})
						ctx.IsPrivilegedAccount = false
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
									ExternalRef: &common.LocalObjectRef{
										APIVersion: "netoperator.vmware.com/v1alpha1",
										Kind:       "NetworkInterface",
										Name:       "my-netif",
									},
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.network.interfaces[0].externalRef: Forbidden: only privileged users may set an external network interface`,
					),
				},
			),

			Entry("disallow when external network interfaces are not enabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.NetworkProviderType = pkgcfg.NetworkProviderTypeVDS
						})
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
									ExternalRef: &common.LocalObjectRef{
										APIVersion: "netoperator.vmware.com/v1alpha1",
										Kind:       "NetworkInterface",
										Name:       "my-netif",
									},
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.network.interfaces[0].externalRef: Forbidden: external network interfaces are not enabled`,
					),
				},
			),

			Entry("disallow apiVersion not supported in the namespace",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.NetworkProviderType = pkgcfg.NetworkProviderTypeVDS
							config.Features.BringYourOwnNetworkInterface = true
						})
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
									ExternalRef: &common.LocalObjectRef{
										APIVersion: "crd.nsx.vmware.com/v1alpha1",
										Kind:       "SubnetPort",
										Name:       "my-subnetport",
									},
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.network.interfaces[0].externalRef.apiVersion: Unsupported value: "crd.nsx.vmware.com/v1alpha1": supported values: "netoperator.vmware.com/v1alpha1"`,
					),
				},
			),

			Entry("disallow kind not supported for the provider",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.NetworkProviderType = pkgcfg.NetworkProviderTypeVDS
							config.Features.BringYourOwnNetworkInterface = true
						})
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
									ExternalRef: &common.LocalObjectRef{
										APIVersion: "netoperator.vmware.com/v1alpha1",
										Kind:       "Network",
										Name:       "my-netif",
									},
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.network.interfaces[0].externalRef.kind: Unsupported value: "Network": supported values: "NetworkInterface"`,
					),
				},
			),

			Entry("disallow network with externalRef",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.NetworkProviderType = pkgcfg.NetworkProviderTypeVDS
							config.Features.BringYourOwnNetworkInterface = true
						})
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
									ExternalRef: &common.LocalObjectRef{
										APIVersion: "netoperator.vmware.com/v1alpha1",
										Kind:       "NetworkInterface",
										Name:       "my-netif",
									},
									Network: &common.PartialObjectRef{
										Name: "my-network",
									},
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.network.interfaces[0].externalRef: Forbidden: network and externalRef are mutually exclusive`,
					),
				},
			),

			Entry("disallow macAddr with externalRef",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.NetworkProviderType = pkgcfg.NetworkProviderTypeVDS
							config.Features.BringYourOwnNetworkInterface = true
						})
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
									ExternalRef: &common.LocalObjectRef{
										APIVersion: "netoperator.vmware.com/v1alpha1",
										Kind:       "NetworkInterface",
										Name:       "my-netif",
									},
									MACAddr: "00:50:56:00:00:01",
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.network.interfaces[0].externalRef: Forbidden: macAddr and externalRef are mutually exclusive`,
					),
				},
			),

			Entry("disallow duplicate externalRef",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.NetworkProviderType = pkgcfg.NetworkProviderTypeVDS
							config.Features.BringYourOwnNetworkInterface = true
						})
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
									ExternalRef: &common.LocalObjectRef{
										APIVersion: "netoperator.vmware.com/v1alpha1",
										Kind:       "NetworkInterface",
										Name:       "my-netif",
									},
								},
								{
									Name: "eth1",
									ExternalRef: &common.LocalObjectRef{
										APIVersion: "netoperator.vmware.com/v1alpha1",
										Kind:       "NetworkInterface",
										Name:       "my-netif",
									},
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.network.interfaces[1].externalRef: Duplicate value: "my-netif"`,
					),
				},
			),

			Entry("disallow duplicate externalRef with different API versions",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.NetworkProviderType = pkgcfg.NetworkProviderTypeVDS
							config.Features.BringYourOwnNetworkInterface = true
						})
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
									ExternalRef: &common.LocalObjectRef{
										APIVersion: "netoperator.vmware.com/v1alpha1",
										Kind:       "NetworkInterface",
										Name:       "my-netif",
									},
								},
								{
									Name: "eth1",
									ExternalRef: &common.LocalObjectRef{
										APIVersion: "netoperator.vmware.com/v1alpha2",
										Kind:       "NetworkInterface",
										Name:       "my-netif",
									},
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.network.interfaces[1].externalRef: Duplicate value: "my-netif"`,
					),
				},
			),

			Entry("disallow externalRef with the Named network provider",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = true
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.NetworkProviderType = pkgcfg.NetworkProviderTypeNamed
							config.Features.BringYourOwnNetworkInterface = true
						})
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
									ExternalRef: &common.LocalObjectRef{
										APIVersion: "foo.example.com/v1",
										Kind:       "Bar",
										Name:       "x",
									},
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.network.interfaces[0].externalRef: Forbidden: no network provider in the namespace supports this reference`,
					),
				},
			),
		)

		DescribeTable("network create", doTest,
			Entry("allow default",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{}
					},
					expectAllowed: true,
				},
			),

			Entry("allow disabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Disabled: true,
						}
					},
					expectAllowed: true,
				},
			),

			Entry("allow global nameservers and search domains with LinuxPrep",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							LinuxPrep: &vmopv1.VirtualMachineBootstrapLinuxPrepSpec{},
						}
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Nameservers: []string{
								"8.8.8.8",
								"2001:4860:4860::8888",
							},
							SearchDomains: []string{
								"foo.bar",
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("allow global nameservers and search domains with Sysprep",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{
								RawSysprep: &common.SecretKeySelector{},
							},
						}
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Nameservers: []string{
								"8.8.8.8",
								"2001:4860:4860::8888",
							},
							SearchDomains: []string{
								"dev.local",
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("allow global nameservers and search domains with CloudInit when UseGlobals...AsDefaults are nil",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{
								UseGlobalNameserversAsDefault:   nil,
								UseGlobalSearchDomainsAsDefault: nil,
							},
						}
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Nameservers: []string{
								"8.8.8.8",
								"2001:4860:4860::8888",
							},
							SearchDomains: []string{
								"dev.local",
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("allow global nameservers and search domains with CloudInit when UseGlobals...AsDefaults are true",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{
								UseGlobalNameserversAsDefault:   ptr.To(true),
								UseGlobalSearchDomainsAsDefault: ptr.To(true),
							},
						}
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Nameservers: []string{
								"8.8.8.8",
								"2001:4860:4860::8888",
							},
							SearchDomains: []string{
								"dev.local",
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("disallow global nameservers and search domains with CloudInit when UseGlobals...AsDefaults are false",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{
								UseGlobalNameserversAsDefault:   ptr.To(false),
								UseGlobalSearchDomainsAsDefault: ptr.To(false),
							},
						}
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Nameservers: []string{
								"not-an-ip",
								"8.8.8.8",
								"2001:4860:4860::8888",
							},
							SearchDomains: []string{
								"dev.local",
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.network.nameservers: Invalid value: "not-an-ip,8.8.8.8,2001:4860:4860::8888": nameservers is available only for CloudInit when UseGlobalNameserversAsDefault is true`,
						`spec.network.searchDomains: Invalid value: "dev.local": searchDomains is available only for CloudInit when UseGlobalSearchDomainsAsDefault is true`,
						`spec.network.nameservers[0]: Invalid value: "not-an-ip": must be an IPv4 or IPv6 address`,
					),
				},
			),

			Entry("allow static",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							HostName: "my-vm",
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
									Addresses: []string{
										"192.168.1.100/24",
										"2605:a601:a0ba:720:2ce6:776d:8be4:2496/48",
									},
									Gateway4: "192.168.1.1",
									Gateway6: "2605:a601:a0ba:720:2ce6::1",
								},
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("allow static with disabled gateways",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							HostName: "my-vm",
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
									Addresses: []string{
										"192.168.1.100/24",
										"2605:a601:a0ba:720:2ce6:776d:8be4:2496/48",
									},
									Gateway4: "None",
									Gateway6: "None",
								},
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("allow guestDeviceName, static address, mtu, nameservers, routes and searchDomains when bootstrap is CloudInit",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{},
						}
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							HostName: "my-vm",
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name:            "eth0",
									GuestDeviceName: "mydev42",
									Addresses: []string{
										"192.168.1.100/24",
										"2605:a601:a0ba:720:2ce6:776d:8be4:2496/48",
									},
									Gateway4: "192.168.1.1",
									Gateway6: "2605:a601:a0ba:720:2ce6::1",
									MTU:      ptr.To[int64](9000),
									Nameservers: []string{
										"8.8.8.8",
										"2001:4860:4860::8888",
									},
									Routes: []vmopv1.VirtualMachineNetworkRouteSpec{
										{
											To:     "10.100.10.1/24",
											Via:    "10.10.1.1",
											Metric: 42,
										},
										{
											To:  "fbd6:93e7:bc11:18b2:514f:2b1d:637a:f695/48",
											Via: "ef71:6ce2:3b91:8349:b2b2:f76c:86ae:915b",
										},
									},
									SearchDomains: []string{"dev.local"},
								},
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("disallows guestDeviceName without CloudInit",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name:            "eth0",
									GuestDeviceName: "mydev",
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.network.interfaces[0].guestDeviceName: Invalid value: "mydev": guestDeviceName is available only with the following bootstrap providers: CloudInit`,
					),
				},
			),

			Entry("allow dhcp",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							HostName: "my-vm",
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name:  "eth0",
									DHCP4: ptr.To(true),
									DHCP6: ptr.To(true),
								},
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("disallow mixing static and dhcp",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							HostName: "my-vm",
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
									Addresses: []string{
										"192.168.1.100/24",
										"2605:a601:a0ba:720:2ce6:776d:8be4:2496/48",
									},
									DHCP4:    ptr.To(true),
									DHCP6:    ptr.To(true),
									Gateway4: "192.168.1.1",
									Gateway6: "2605:a601:a0ba:720:2ce6::1",
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.network.interfaces[0].dhcp4: Invalid value: "192.168.1.100/24": dhcp4 cannot be used with IPv4 addresses in addresses field`,
						`spec.network.interfaces[0].gateway4: Invalid value: "192.168.1.1": gateway4 is mutually exclusive with dhcp4`,
						`spec.network.interfaces[0].dhcp6: Invalid value: "2605:a601:a0ba:720:2ce6:776d:8be4:2496/48": dhcp6 cannot be used with IPv6 addresses in addresses field`,
						`spec.network.interfaces[0].gateway6: Invalid value: "2605:a601:a0ba:720:2ce6::1": gateway6 is mutually exclusive with dhcp6`,
					),
				},
			),

			Entry("validate addresses",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network.Interfaces[0].Addresses = []string{
							"1.1.",
							"1.1.1.1",
							"not-an-ip",
							"7936:39e1:d51b:39d2:05f8:1fb2:35cc:1072",
						}
					},
					validate: doValidateWithMsg(
						`spec.network.interfaces[0].addresses[0]: Invalid value: "1.1.": invalid CIDR address: 1.1.`,
						`spec.network.interfaces[0].addresses[1]: Invalid value: "1.1.1.1": invalid CIDR address: 1.1.1.1`,
						`spec.network.interfaces[0].addresses[2]: Invalid value: "not-an-ip": invalid CIDR address: not-an-ip`,
						`spec.network.interfaces[0].addresses[3]: Invalid value: "7936:39e1:d51b:39d2:05f8:1fb2:35cc:1072": invalid CIDR address: 7936:39e1:d51b:39d2:05f8:1fb2:35cc:1072`,
					),
				},
			),

			Entry("validate gateway4",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network.Interfaces[0].Gateway4 = "7936:39e1:d51b:39d2:05f8:1fb2:35cc:1072"
					},
					validate: doValidateWithMsg(
						`spec.network.interfaces[0].gateway4: Invalid value: "7936:39e1:d51b:39d2:05f8:1fb2:35cc:1072": gateway4 must have an IPv4 address in the addresses field`,
						`spec.network.interfaces[0].gateway4: Invalid value: "7936:39e1:d51b:39d2:05f8:1fb2:35cc:1072": must be a valid IPv4 address`,
					),
				},
			),

			Entry("validate gateway6",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network.Interfaces[0].Gateway6 = "192.168.1.1"
					},
					validate: doValidateWithMsg(
						`spec.network.interfaces[0].gateway6: Invalid value: "192.168.1.1": gateway6 must have an IPv6 address in the addresses field`,
						`spec.network.interfaces[0].gateway6: Invalid value: "192.168.1.1": must be a valid IPv6 address`,
					),
				},
			),

			// Please note mtu is available only with the following bootstrap providers: CloudInit
			Entry("validate mtu when bootstrap doesn't support mtu",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							LinuxPrep: &vmopv1.VirtualMachineBootstrapLinuxPrepSpec{},
						}
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							HostName: "my-vm",
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
									MTU:  ptr.To[int64](9000),
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.network.interfaces[0].mtu: Invalid value: 9000: mtu is available only with the following bootstrap providers: CloudInit`,
					),
				},
			),

			Entry("validate mtu when bootstrap supports mtu",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{},
						}
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							HostName: "my-vm",
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
									MTU:  ptr.To[int64](9000),
								},
							},
						}
					},
					expectAllowed: true,
				},
			),

			// Please note nameservers is available only with the following bootstrap
			// providers: CloudInit and Sysprep.
			Entry("validate nameservers when bootstrap doesn't support nameservers",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							LinuxPrep: &vmopv1.VirtualMachineBootstrapLinuxPrepSpec{},
						}
						ctx.vm.Spec.Network.Interfaces[0].Nameservers = []string{
							"not-an-ip",
							"192.168.1.1/24",
						}
					},
					validate: doValidateWithMsg(
						`spec.network.interfaces[0].nameservers[0]: Invalid value: "not-an-ip": must be an IPv4 or IPv6 address`,
						`spec.network.interfaces[0].nameservers[1]: Invalid value: "192.168.1.1/24": must be an IPv4 or IPv6 address`,
						`spec.network.interfaces[0].nameservers: Invalid value: "not-an-ip,192.168.1.1/24": nameservers is available only with the following bootstrap providers: CloudInit and Sysprep`,
					),
				},
			),

			Entry("disallows nameservers vAppConfig",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							VAppConfig: &vmopv1.VirtualMachineBootstrapVAppConfigSpec{},
						}
						ctx.vm.Spec.Network.Interfaces[0].Nameservers = []string{
							"192.168.1.1",
						}
					},
					validate: doValidateWithMsg(
						`spec.network.interfaces[0].nameservers: Invalid value: "192.168.1.1": nameservers is available only with the following bootstrap providers: CloudInit and Sysprep`,
					),
				},
			),

			Entry("allows nameservers with Sysprep",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{
								RawSysprep: &common.SecretKeySelector{},
							},
						}
						ctx.vm.Spec.Network.Interfaces[0].Nameservers = []string{
							"8.8.8.8",
							"2001:4860:4860::8888",
						}
					},
					expectAllowed: true,
				},
			),

			// Please note routes is available only with the following bootstrap providers: CloudInit
			Entry("validate routes when bootstrap doesn't support routes",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{
								RawSysprep: &common.SecretKeySelector{},
							},
						}
						ctx.vm.Spec.Network.Interfaces[0].Routes = []vmopv1.VirtualMachineNetworkRouteSpec{
							{
								To:  "10.100.10.1",
								Via: "192.168.1",
							},
							{
								To:  "2605:a601:a0ba:720:2ce6::/48",
								Via: "2463:foobar",
							},
							{
								To:  "192.168.1.1/24",
								Via: "ef71:6ce2:3b91:8349:b2b2:f76c:86ae:915b",
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.network.interfaces[0].routes[0].to: Invalid value: "10.100.10.1": invalid CIDR address: 10.100.10.1`,
						`spec.network.interfaces[0].routes[0].via: Invalid value: "192.168.1": must be an IPv4 or IPv6 address`,
						`spec.network.interfaces[0].routes[1].via: Invalid value: "2463:foobar": must be an IPv4 or IPv6 address`,
						`spec.network.interfaces[0].routes[2]: Invalid value: "": cannot mix IP address families`,
						`spec.network.interfaces[0].routes: Invalid value: "routes": routes is available only with the following bootstrap providers: CloudInit`,
					),
				},
			),

			Entry("validate routes when bootstrap supports routes",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{},
						}
						ctx.vm.Spec.Network.Interfaces[0].Routes = []vmopv1.VirtualMachineNetworkRouteSpec{
							{
								To:     "10.100.10.1/24",
								Via:    "10.10.1.1",
								Metric: 42,
							},
							{
								To:  "fbd6:93e7:bc11:18b2:514f:2b1d:637a:f695/48",
								Via: "ef71:6ce2:3b91:8349:b2b2:f76c:86ae:915b",
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("allow routes with default To when bootstrap supports routes",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{},
						}
						ctx.vm.Spec.Network.Interfaces[0].Routes = []vmopv1.VirtualMachineNetworkRouteSpec{
							{
								To:     "default",
								Via:    "10.10.1.1",
								Metric: 42,
							},
							{
								To:  "default",
								Via: "ef71:6ce2:3b91:8349:b2b2:f76c:86ae:915b",
							},
						}
					},
					expectAllowed: true,
				},
			),

			// Please note this feature is available only with the following bootstrap providers: CloudInit
			Entry("validate searchDomains when bootstrap doesn't support searchDomains",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							VAppConfig: &vmopv1.VirtualMachineBootstrapVAppConfigSpec{},
						}
						ctx.vm.Spec.Network.Interfaces[0].SearchDomains = []string{"dev.local"}
					},
					validate: doValidateWithMsg(
						`spec.network.interfaces[0].searchDomains: Invalid value: "dev.local": searchDomains is available only with the following bootstrap providers: CloudInit`,
					),
				},
			),

			Entry("allows per-interface searchDomains with CloudInit",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{},
						}
						ctx.vm.Spec.Network.Interfaces[0].SearchDomains = []string{"dev.local"}
					},
					expectAllowed: true,
				},
			),

			Entry("disallow creating VM with network interfaces resulting in a non-DNS1123 combined network interface CR name/label (`vmName-networkName-interfaceName`)",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: fmt.Sprintf("%x", make([]byte, validation.DNS1123SubdomainMaxLength)),
									Network: &common.PartialObjectRef{
										Name: "dummy-nw",
									},
								},
								{
									Name: "dummy_If",
									Network: &common.PartialObjectRef{
										Name: "dummy-nw",
									},
								},
							},
						}
					},
					validate: doValidateWithMsg(
						fmt.Sprintf(`spec.network.interfaces[0].name: Invalid value: "dummy-vm-dummy-nw-%x": is the resulting network interface name: must be no more than 253 characters`, make([]byte, validation.DNS1123SubdomainMaxLength)),
						`spec.network.interfaces[1].name: Invalid value: "dummy-vm-dummy-nw-dummy_If": is the resulting network interface name: a lowercase RFC 1123 subdomain must consist of lower case alphanumeric characters, '-' or '.', `+
							`and must start and end with an alphanumeric character (e.g. 'example.com', regex used for validation is '[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*')`,
					),
				},
			),

			Entry("allow creating a VM with network interface with a specified mac address for support network providers",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								/*
									// TBD: If we want to support this on VDS.
										{
											Name: "eth0",
											Network: &common.PartialObjectRef{
												TypeMeta: metav1.TypeMeta{
													APIVersion: "netoperator.vmware.com/v1alpha1",
												},
												Name: "vds-network",
											},
											MACAddr: "00:00:00:00:BB:AA",
										},
								*/
								{
									Name: "eth1",
									Network: &common.PartialObjectRef{
										TypeMeta: metav1.TypeMeta{
											APIVersion: "crd.nsx.vmware.com/v1alpha1",
										},
										Name: "vpc-network",
									},
									MACAddr: "00:00:00:00:CC:DD",
								},
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("disallow creating a VM with network interface with a specified mac address for not support network providers",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
									Network: &common.PartialObjectRef{
										TypeMeta: metav1.TypeMeta{
											APIVersion: "vmware.com/v1alpha1",
										},
										Name: "nsxt-network",
									},
									MACAddr: "00:00:00:00:BB:AA",
								},
								{
									Name: "eth1",
									Network: &common.PartialObjectRef{
										TypeMeta: metav1.TypeMeta{
											APIVersion: "foobar/v1alpha1",
										},
										Name: "dummy-network",
									},
									MACAddr: "00:00:00:00:CC:DD",
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.network.interfaces[0].macAddr: Invalid value: "00:00:00:00:BB:AA": macAddr is available only with the following network providers: crd.nsx.vmware.com`,
						`spec.network.interfaces[1].macAddr: Invalid value: "00:00:00:00:CC:DD": macAddr is available only with the following network providers: crd.nsx.vmware.com`,
					),
				},
			),

			Entry("allow creating a VM with network interface with a portSettingName for the VPC network provider",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
									Network: &common.PartialObjectRef{
										TypeMeta: metav1.TypeMeta{
											APIVersion: "crd.nsx.vmware.com/v1alpha1",
											Kind:       "Subnet",
										},
										Name: "vpc-subnet",
									},
									PortSettingName: "my-port-setting",
								},
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("disallow creating a VM with network interface with a portSettingName for not supported network providers",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
									Network: &common.PartialObjectRef{
										TypeMeta: metav1.TypeMeta{
											APIVersion: "netoperator.vmware.com/v1alpha1",
										},
										Name: "vds-network",
									},
									PortSettingName: "my-port-setting",
								},
								{
									Name: "eth1",
									Network: &common.PartialObjectRef{
										TypeMeta: metav1.TypeMeta{
											APIVersion: "vmware.com/v1alpha1",
										},
										Name: "nsxt-network",
									},
									PortSettingName: "my-port-setting",
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.network.interfaces[0].portSettingName: Invalid value: "my-port-setting": portSettingName is available only with the following network providers: crd.nsx.vmware.com`,
						`spec.network.interfaces[1].portSettingName: Invalid value: "my-port-setting": portSettingName is available only with the following network providers: crd.nsx.vmware.com`,
					),
				},
			),

			Entry("disallow creating a VM with network interface with a portSettingName for a VPC network that is not a Subnet",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
									Network: &common.PartialObjectRef{
										TypeMeta: metav1.TypeMeta{
											APIVersion: "crd.nsx.vmware.com/v1alpha1",
											Kind:       "SubnetSet",
										},
										Name: "vpc-subnet-set",
									},
									PortSettingName: "my-port-setting",
								},
								{
									Name: "eth1",
									Network: &common.PartialObjectRef{
										TypeMeta: metav1.TypeMeta{
											APIVersion: "crd.nsx.vmware.com/v1alpha1",
										},
										Name: "vpc-no-kind",
									},
									PortSettingName: "my-port-setting",
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.network.interfaces[0].portSettingName: Invalid value: "my-port-setting": portSettingName is available only with the following network kinds: Subnet`,
						`spec.network.interfaces[1].portSettingName: Invalid value: "my-port-setting": portSettingName is available only with the following network kinds: Subnet`,
					),
				},
			),

			Entry("disallow portSettingName with externalRef",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.NetworkProviderType = pkgcfg.NetworkProviderTypeVPC
							config.Features.BringYourOwnNetworkInterface = true
						})
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
									ExternalRef: &common.LocalObjectRef{
										APIVersion: "crd.nsx.vmware.com/v1alpha1",
										Kind:       "SubnetPort",
										Name:       "my-subnetport",
									},
									PortSettingName: "my-port-setting",
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.network.interfaces[0].externalRef: Forbidden: portSettingName and externalRef are mutually exclusive`,
					),
				},
			),

			Entry("disallow spec.crypto when FeatureGate VMVlanSubinterface is disabled (by default)",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMVlanSubinterface = false
						})
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{},
						}
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
								},
								{
									Name: "eth1",
								},
							},
							VLANs: []vmopv1.VirtualMachineNetworkVLANSpec{
								{
									Name: "vlan100a",
									ID:   100,
									Link: "eth1",
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.network.vlans: Forbidden: the VLAN Sub Interface feature is not enabled`,
					),
				},
			),

			Entry("disallow spec.network.interfaces[i].ipamModes when WorkloadIPv6 capability is disabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.WorkloadIPv6 = false
						})
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name:      "eth0",
									IPAMModes: []corev1.IPFamily{corev1.IPv6Protocol},
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.network.interfaces[0].ipamModes: Forbidden: the WorkloadIPv6 feature is not enabled`,
					),
				},
			),

			Entry("allow spec.network.interfaces[i].ipamModes when WorkloadIPv6 capability is enabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.WorkloadIPv6 = true
						})
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name:      "eth0",
									IPAMModes: []corev1.IPFamily{corev1.IPv6Protocol},
								},
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("allow empty ipamModes when WorkloadIPv6 capability is disabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.WorkloadIPv6 = false
						})
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{Name: "eth0"},
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("allow valid VLANs parameter",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMVlanSubinterface = true
						})
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{},
						}
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
								},
								{
									Name: "eth1",
								},
								{
									Name: "eth2",
								},
							},
							VLANs: []vmopv1.VirtualMachineNetworkVLANSpec{
								{
									Name: "vlan100a",
									ID:   100,
									Link: "eth1",
								},
								{
									Name: "vlan200",
									ID:   200,
									Link: "eth1",
								},
								{
									Name: "vlan100b",
									ID:   100,
									Link: "eth2",
								},
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("disallow VLANs without CloudInit bootstrap",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMVlanSubinterface = true
						})
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							LinuxPrep: &vmopv1.VirtualMachineBootstrapLinuxPrepSpec{},
						}
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
								},
							},
							VLANs: []vmopv1.VirtualMachineNetworkVLANSpec{
								{
									Name: "vlan100",
									ID:   100,
									Link: "eth0",
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.network.vlans: Forbidden: vlans is available only with the following bootstrap providers: CloudInit`,
					),
				},
			),

			Entry("disallow VLANs without any bootstrap",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMVlanSubinterface = true
						})
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
								},
							},
							VLANs: []vmopv1.VirtualMachineNetworkVLANSpec{
								{
									Name: "vlan100",
									ID:   100,
									Link: "eth0",
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.network.vlans: Forbidden: vlans is available only with the following bootstrap providers: CloudInit`,
					),
				},
			),

			Entry("disallow VLAN with invalid link reference",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMVlanSubinterface = true
						})
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{},
						}
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
								},
							},
							VLANs: []vmopv1.VirtualMachineNetworkVLANSpec{
								{
									Name: "vlan100",
									ID:   100,
									Link: "eth1",
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.network.vlans[0].link: Invalid value: "eth1": link must reference an existing interface name`,
					),
				},
			),

			Entry("disallow VLAN with empty link",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMVlanSubinterface = true
						})
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{},
						}
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
								},
							},
							VLANs: []vmopv1.VirtualMachineNetworkVLANSpec{
								{
									Name: "vlan100",
									ID:   100,
									Link: "",
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.network.vlans[0].link: Required value: link must reference an interface name`,
					),
				},
			),

			Entry("disallow duplicate VLAN IDs on the same parent link",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMVlanSubinterface = true
						})
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{},
						}
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
								},
								{
									Name: "eth1",
								},
							},
							VLANs: []vmopv1.VirtualMachineNetworkVLANSpec{
								{
									Name: "vlan100a",
									ID:   100,
									Link: "eth1",
								},
								{
									Name: "vlan100b",
									ID:   100,
									Link: "eth1",
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.network.vlans[1].id: Invalid value: 100: VLAN ID 100 is already used by VLAN "vlan100a" on the same parent link "eth1"`,
					),
				},
			),

			Entry("disallow VLAN name conflicting with interface name",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMVlanSubinterface = true
						})
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{},
						}
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
								},
								{
									Name: "eth1",
								},
							},
							VLANs: []vmopv1.VirtualMachineNetworkVLANSpec{
								{
									Name: "eth1",
									ID:   100,
									Link: "eth1",
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.network.vlans[0].name: Invalid value: "eth1": vlan name must not conflict with an interface name`,
					),
				},
			),

			Entry("disallow VLAN name conflicting with interface guestDeviceName",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMVlanSubinterface = true
						})
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{},
						}
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
								},
								{
									Name:            "eth1",
									GuestDeviceName: "mynic",
								},
							},
							VLANs: []vmopv1.VirtualMachineNetworkVLANSpec{
								{
									Name: "mynic",
									ID:   100,
									Link: "eth1",
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.network.vlans[0].name: Invalid value: "mynic": vlan name must not conflict with an interface guestDeviceName`,
					),
				},
			),

			Entry("allow same VLAN ID on different parent links",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMVlanSubinterface = true
						})
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{},
						}
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{Name: "eth0"},
								{Name: "eth1"},
							},
							VLANs: []vmopv1.VirtualMachineNetworkVLANSpec{
								{Name: "vlan100-on-eth0", ID: 100, Link: "eth0"},
								{Name: "vlan100-on-eth1", ID: 100, Link: "eth1"},
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("allow valid VLAN name that shares a prefix with an interface name",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMVlanSubinterface = true
						})
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{},
						}
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{Name: "eth0"},
							},
							VLANs: []vmopv1.VirtualMachineNetworkVLANSpec{
								// "eth0.100" shares the "eth0" prefix but is not the
								// same name as the parent interface.
								{Name: "eth0.100", ID: 100, Link: "eth0"},
							},
						}
					},
					expectAllowed: true,
				},
			),
		)

		DescribeTableSubtree("network create - validate network provider API group and kind",
			func(
				providerType pkgcfg.NetworkProviderType,
				enableCapability bool,
			) {
				var (
					capProviderType netopv1alpha1.NetworkProvider
					apiVersion      string
					kind            string

					wrongAPIVersion    string
					wrongKind          string
					wrongAPIVersionMsg string
					wrongKindMsg       string
				)

				//nolint:goconst
				BeforeEach(func() {
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.PerNamespaceNetworkProvider = enableCapability
						if !enableCapability {
							config.NetworkProviderType = providerType
						}
					})

					switch providerType {
					case pkgcfg.NetworkProviderTypeVDS:
						capProviderType = netopv1alpha1.NetworkProviderVSphereDistributed
						apiVersion = "netoperator.vmware.com/v1alpha1"
						kind = "Network"

						wrongAPIVersion = "vmware.com/v1alpha1"
						wrongKind = "VirtualNetwork"
						wrongAPIVersionMsg = `spec.network.interfaces[0].network.apiVersion: Unsupported value: "vmware.com/v1alpha1": supported values: "netoperator.vmware.com/v1alpha1"`
						wrongKindMsg = `spec.network.interfaces[1].network.kind: Unsupported value: "VirtualNetwork": supported values: "Network"`
					case pkgcfg.NetworkProviderTypeNSXT:
						capProviderType = netopv1alpha1.NetworkProviderNSXTier1
						apiVersion = "vmware.com/v1alpha1"
						kind = "VirtualNetwork"

						wrongAPIVersion = "crd.nsx.vmware.com/v1alpha1"
						wrongKind = "SubnetSet"
						wrongAPIVersionMsg = `spec.network.interfaces[0].network.apiVersion: Unsupported value: "crd.nsx.vmware.com/v1alpha1": supported values: "vmware.com/v1alpha1"`
						wrongKindMsg = `spec.network.interfaces[1].network.kind: Unsupported value: "SubnetSet": supported values: "VirtualNetwork"`
					case pkgcfg.NetworkProviderTypeVPC:
						capProviderType = netopv1alpha1.NetworkProviderVPC
						apiVersion = "crd.nsx.vmware.com/v1alpha1"
						kind = "SubnetSet"

						wrongAPIVersion = "vmware.com/v1alpha1"
						wrongKind = "VirtualNetwork"
						wrongAPIVersionMsg = `spec.network.interfaces[0].network.apiVersion: Unsupported value: "vmware.com/v1alpha1": supported values: "crd.nsx.vmware.com/v1alpha1"`
						wrongKindMsg = `spec.network.interfaces[1].network.kind: Unsupported value: "VirtualNetwork": supported values: "Subnet", "SubnetSet"`
					case pkgcfg.NetworkProviderTypeNamed:
						// The named network provider is not tested here.
					}

					if enableCapability {
						Expect(ctx.Client.Create(ctx, &netopv1alpha1.NetworkSettings{
							ObjectMeta: metav1.ObjectMeta{
								Name:      "default",
								Namespace: ctx.vm.Namespace,
							},
							Provider: capProviderType,
						})).To(Succeed())
					}
				})

				It("allows correct APIVersion and Kind", func() {
					ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
						Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
							{
								Name: "eth0",
								Network: &common.PartialObjectRef{
									TypeMeta: metav1.TypeMeta{
										APIVersion: apiVersion,
										Kind:       kind,
									},
									Name: "my-network",
								},
							},
						},
					}
					var err error
					ctx.WebhookRequestContext.Obj, err = builder.ToUnstructured(ctx.vm)
					Expect(err).ToNot(HaveOccurred())
					Expect(ctx.ValidateCreate(&ctx.WebhookRequestContext).Allowed).To(BeTrue())
				})

				if providerType == pkgcfg.NetworkProviderTypeVPC {
					It("allows Subnet kind", func() {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
									Network: &common.PartialObjectRef{
										TypeMeta: metav1.TypeMeta{
											APIVersion: apiVersion,
											Kind:       "Subnet",
										},
										Name: "my-network",
									},
								},
							},
						}
						var err error
						ctx.WebhookRequestContext.Obj, err = builder.ToUnstructured(ctx.vm)
						Expect(err).ToNot(HaveOccurred())
						Expect(ctx.ValidateCreate(&ctx.WebhookRequestContext).Allowed).To(BeTrue())
					})
				}

				It("denies incorrect API group and kind", func() {
					ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
						Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
							{
								Name: "eth0",
								Network: &common.PartialObjectRef{
									TypeMeta: metav1.TypeMeta{
										APIVersion: wrongAPIVersion,
										Kind:       kind,
									},
									Name: "my-network",
								},
							},
							{
								Name: "eth1",
								Network: &common.PartialObjectRef{
									TypeMeta: metav1.TypeMeta{
										APIVersion: apiVersion,
										Kind:       wrongKind,
									},
									Name: "my-network-2",
								},
							},
						},
					}

					var err error
					ctx.WebhookRequestContext.Obj, err = builder.ToUnstructured(ctx.vm)
					Expect(err).ToNot(HaveOccurred())
					response := ctx.ValidateCreate(&ctx.WebhookRequestContext)
					Expect(response.Allowed).To(BeFalse())
					doValidateWithMsg(wrongAPIVersionMsg, wrongKindMsg)(response)
				})
			},

			Entry("nsx-tier1 envvar", pkgcfg.NetworkProviderTypeNSXT, false),
			Entry("nsx-tier1 capability", pkgcfg.NetworkProviderTypeNSXT, true),
			Entry("vsphere-distributed envvar", pkgcfg.NetworkProviderTypeVDS, false),
			Entry("vsphere-distributed capability", pkgcfg.NetworkProviderTypeVDS, true),
			Entry("vpc envvar", pkgcfg.NetworkProviderTypeVPC, false),
			Entry("vpc capability", pkgcfg.NetworkProviderTypeVPC, true),
		)

		DescribeTableSubtree("network create - validate network provider API group and kind with legacy provider",
			func(
				primaryProviderType pkgcfg.NetworkProviderType,
				legacyProviderType pkgcfg.NetworkProviderType,
			) {
				var (
					primaryCapProvider netopv1alpha1.NetworkProvider
					legacyCapProvider  netopv1alpha1.NetworkProvider

					primaryAPIVersion string
					primaryKind       string

					legacyAPIVersion string
					legacyKind       string

					unrelatedAPIVersion    string
					unrelatedKind          string
					unrelatedAPIVersionMsg string
					crossGroupKindMsg      string
				)

				//nolint:goconst
				BeforeEach(func() {
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.PerNamespaceNetworkProvider = true
					})

					switch primaryProviderType {
					case pkgcfg.NetworkProviderTypeVPC:
						primaryCapProvider = netopv1alpha1.NetworkProviderVPC
						primaryAPIVersion = "crd.nsx.vmware.com/v1alpha1"
						primaryKind = "SubnetSet"
					default:
						Fail(fmt.Sprintf("unsupported primaryProviderType: %v", primaryProviderType))
					}

					switch legacyProviderType {
					case pkgcfg.NetworkProviderTypeVDS:
						legacyCapProvider = netopv1alpha1.NetworkProviderVSphereDistributed
						legacyAPIVersion = "netoperator.vmware.com/v1alpha1"
						legacyKind = "Network"
						unrelatedAPIVersion = "vmware.com/v1alpha1"
						unrelatedKind = "VirtualNetwork"
					case pkgcfg.NetworkProviderTypeNSXT:
						legacyCapProvider = netopv1alpha1.NetworkProviderNSXTier1
						legacyAPIVersion = "vmware.com/v1alpha1"
						legacyKind = "VirtualNetwork"
						unrelatedAPIVersion = "netoperator.vmware.com/v1alpha1"
						unrelatedKind = "Network"
					default:
						Fail(fmt.Sprintf("unsupported legacyProviderType: %v", legacyProviderType))
					}

					// Both switches must run before computing derived messages.
					unrelatedAPIVersionMsg = fmt.Sprintf(
						`spec.network.interfaces[0].network.apiVersion: Unsupported value: %q: supported values: %q, %q`,
						unrelatedAPIVersion, primaryAPIVersion, legacyAPIVersion)
					crossGroupKindMsg = fmt.Sprintf(
						`spec.network.interfaces[0].network.kind: Unsupported value: %q: supported values: %q`,
						primaryKind, legacyKind)

					Expect(ctx.Client.Create(ctx, &netopv1alpha1.NetworkSettings{
						ObjectMeta: metav1.ObjectMeta{
							Name:      "default",
							Namespace: ctx.vm.Namespace,
						},
						Provider:       primaryCapProvider,
						LegacyProvider: legacyCapProvider,
					})).To(Succeed())
				})

				It("allows an interface using the primary provider's APIVersion and Kind", func() {
					ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
						Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
							{
								Name: "eth0",
								Network: &common.PartialObjectRef{
									TypeMeta: metav1.TypeMeta{
										APIVersion: primaryAPIVersion,
										Kind:       primaryKind,
									},
									Name: "my-network",
								},
							},
						},
					}
					var err error
					ctx.WebhookRequestContext.Obj, err = builder.ToUnstructured(ctx.vm)
					Expect(err).ToNot(HaveOccurred())
					Expect(ctx.ValidateCreate(&ctx.WebhookRequestContext).Allowed).To(BeTrue())
				})

				It("allows an interface using the legacy provider's APIVersion and Kind", func() {
					ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
						Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
							{
								Name: "eth0",
								Network: &common.PartialObjectRef{
									TypeMeta: metav1.TypeMeta{
										APIVersion: legacyAPIVersion,
										Kind:       legacyKind,
									},
									Name: "my-network",
								},
							},
						},
					}
					var err error
					ctx.WebhookRequestContext.Obj, err = builder.ToUnstructured(ctx.vm)
					Expect(err).ToNot(HaveOccurred())
					Expect(ctx.ValidateCreate(&ctx.WebhookRequestContext).Allowed).To(BeTrue())
				})

				It("denies an interface using an unrelated provider's APIVersion and Kind", func() {
					ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
						Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
							{
								Name: "eth0",
								Network: &common.PartialObjectRef{
									TypeMeta: metav1.TypeMeta{
										APIVersion: unrelatedAPIVersion,
										Kind:       unrelatedKind,
									},
									Name: "my-network",
								},
							},
						},
					}
					var err error
					ctx.WebhookRequestContext.Obj, err = builder.ToUnstructured(ctx.vm)
					Expect(err).ToNot(HaveOccurred())
					response := ctx.ValidateCreate(&ctx.WebhookRequestContext)
					Expect(response.Allowed).To(BeFalse())
					doValidateWithMsg(unrelatedAPIVersionMsg)(response)
				})

				It("denies an interface whose group matches the legacy provider but whose kind belongs to the primary provider", func() {
					// legacyAPIVersion group is valid, but primaryKind belongs to a
					// different provider's group — the kind check must be scoped to
					// the matched group, not the union of all providers' kinds.
					ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
						Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
							{
								Name: "eth0",
								Network: &common.PartialObjectRef{
									TypeMeta: metav1.TypeMeta{
										APIVersion: legacyAPIVersion,
										Kind:       primaryKind,
									},
									Name: "my-network",
								},
							},
						},
					}
					var err error
					ctx.WebhookRequestContext.Obj, err = builder.ToUnstructured(ctx.vm)
					Expect(err).ToNot(HaveOccurred())
					response := ctx.ValidateCreate(&ctx.WebhookRequestContext)
					Expect(response.Allowed).To(BeFalse())
					doValidateWithMsg(crossGroupKindMsg)(response)
				})
			},

			Entry("vpc primary, vsphere-distributed legacy",
				pkgcfg.NetworkProviderTypeVPC,
				pkgcfg.NetworkProviderTypeVDS,
			),
			Entry("vpc primary, nsx-tier1 legacy",
				pkgcfg.NetworkProviderTypeVPC,
				pkgcfg.NetworkProviderTypeNSXT,
			),
		)

		Context("when PerNamespaceNetworkProvider is enabled and NetworkSettings is absent", func() {
			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.PerNamespaceNetworkProvider = true
				})
				ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
					Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{
							Name: "eth0",
							Network: &common.PartialObjectRef{
								TypeMeta: metav1.TypeMeta{
									APIVersion: "vmware.com/v1alpha1",
									Kind:       "VirtualNetwork",
								},
								Name: "my-network",
							},
						},
					},
				}
			})

			It("ValidateCreate returns error", func() {
				var err error
				ctx.WebhookRequestContext.Obj, err = builder.ToUnstructured(ctx.vm)
				Expect(err).ToNot(HaveOccurred())
				response := ctx.ValidateCreate(&ctx.WebhookRequestContext)
				Expect(response.Allowed).To(BeFalse())
				Expect(response.Result.Message).To(ContainSubstring(netsetutil.ErrNetworkSettingsNotFound.Error()))
			})
		})

		DescribeTable("network create - host and domain names", doTest,

			Entry("allow simple host name",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							HostName: "hello-world",
						}
					},
					expectAllowed: true,
				},
			),

			Entry("allow host name with one character",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							HostName: "a",
						}
					},
					expectAllowed: true,
				},
			),

			Entry("allow host name with leading digit",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							HostName: "1a",
						}
					},
					expectAllowed: true,
				},
			),

			Entry("allow host name with unicode",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							HostName: "ch✓ck",
						}
					},
					expectAllowed: true,
				},
			),

			Entry("disallow host name with invalid character",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							HostName: "hello_world",
						}
					},
					validate: doValidateWithMsg(
						fmt.Sprintf(`spec.network.hostName: Invalid value: "hello_world": %s`, vmopv1util.ErrInvalidHostName),
					),
				},
			),

			Entry("disallow host name with leading dash",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							HostName: "-hello-world",
						}
					},
					validate: doValidateWithMsg(
						fmt.Sprintf(`spec.network.hostName: Invalid value: "-hello-world": %s`, vmopv1util.ErrInvalidHostName),
					),
				},
			),

			Entry("disallow host name longer than 63 characters",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							HostName: strings.Repeat("a", 64),
						}
					},
					validate: doValidateWithMsg(
						fmt.Sprintf(`spec.network.hostName: Invalid value: "%s": %s`, strings.Repeat("a", 64), vmopv1util.ErrInvalidHostName),
					),
				},
			),

			Entry("disallow host name longer than 15 characters if sysprep",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							HostName: strings.Repeat("a", 16),
						}
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{
								Sysprep: &sysprep.Sysprep{},
							},
						}
					},
					validate: doValidateWithMsg(
						fmt.Sprintf(`spec.network.hostName: Invalid value: "%s": %s`, strings.Repeat("a", 16), vmopv1util.ErrInvalidHostNameWindows),
					),
				},
			),

			Entry("disallow host name with valid FQDN",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							HostName: "hello-world.com",
						}
					},
					validate: doValidateWithMsg(
						fmt.Sprintf(`spec.network.hostName: Invalid value: "hello-world.com": %s`, vmopv1util.ErrInvalidHostName),
					),
				},
			),

			Entry("allow IP4 as host name when domain name is empty",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							HostName: "1.2.3.4",
						}
					},
					expectAllowed: true,
				},
			),

			Entry("allow IP6 as host name when domain name is empty",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							HostName: "2001:db8:3333:4444:5555:6666:7777:8888",
						}
					},
					expectAllowed: true,
				},
			),

			Entry("disallow IP4 as host name when domain name is non-empty",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							HostName:   "1.2.3.4",
							DomainName: "com",
						}
					},
					validate: doValidateWithMsg(
						fmt.Sprintf(`spec.network.hostName: Invalid value: "1.2.3.4": %s`, vmopv1util.ErrInvalidHostNameIPWithDomainName),
					),
				},
			),

			Entry("disallow IP6 as host name when domain name is non-empty",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							HostName:   "2001:db8:3333:4444:5555:6666:7777:8888",
							DomainName: "com",
						}
					},
					validate: doValidateWithMsg(
						fmt.Sprintf(`spec.network.hostName: Invalid value: "2001:db8:3333:4444:5555:6666:7777:8888": %s`, vmopv1util.ErrInvalidHostNameIPWithDomainName),
					),
				},
			),

			Entry("disallow top-level domain with fewer than two characters",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							DomainName: "c",
						}
					},
					validate: doValidateWithMsg(
						fmt.Sprintf(`spec.network.domainName: Invalid value: "c": %s`, vmopv1util.ErrInvalidDomainName),
					),
				},
			),

			Entry("allow valid top-level domain name",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							DomainName: "com",
						}
					},
					expectAllowed: true,
				},
			),

			Entry("allow domain name with multiple parts",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							DomainName: "example.com",
						}
					},
					expectAllowed: true,
				},
			),

			Entry("allow domain name with unicode in sub-domain",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							DomainName: "ch✓ck.com",
						}
					},
					expectAllowed: true,
				},
			),

			Entry("disallow domain name with unicode in top-level domain",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							DomainName: "check.✓om",
						}
					},
					validate: doValidateWithMsg(
						fmt.Sprintf(`spec.network.domainName: Invalid value: "check.✓om": %s`, vmopv1util.ErrInvalidDomainName),
					),
				},
			),

			Entry("disallow domain name with invalid character",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							DomainName: "hello_world",
						}
					},
					validate: doValidateWithMsg(
						fmt.Sprintf(`spec.network.domainName: Invalid value: "hello_world": %s`, vmopv1util.ErrInvalidDomainName),
					),
				},
			),

			Entry("disallow domain name with leading dash",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							DomainName: "-hello-world",
						}
					},
					validate: doValidateWithMsg(
						fmt.Sprintf(`spec.network.domainName: Invalid value: "-hello-world": %s`, vmopv1util.ErrInvalidDomainName),
					),
				},
			),

			Entry("disallow domain name with one or more segments longer than 63 characters",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							DomainName: "abc." + strings.Repeat("a", 64) + ".com",
						}
					},
					validate: doValidateWithMsg(
						fmt.Sprintf(`spec.network.domainName: Invalid value: "abc.%s.com": %s`, strings.Repeat("a", 64), vmopv1util.ErrInvalidDomainName),
					),
				},
			),

			Entry("disallow domain name longer than 255 characters",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							DomainName: strings.Repeat("a", 256),
						}
					},
					validate: doValidateWithMsg(
						fmt.Sprintf(`spec.network.domainName: Invalid value: "%s": %s`, strings.Repeat("a", 256), vmopv1util.ErrInvalidDomainName),
					),
				},
			),

			Entry("disallow host and domain name if combined if combined they are longer than 255 characters",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							HostName:   strings.Repeat("a", 63),
							DomainName: fmt.Sprintf("%[1]s.%[1]s.%[1]s.com", strings.Repeat("a", 63)),
						}
					},
					validate: doValidateWithMsg(
						fmt.Sprintf(`spec.network: Invalid value: "%[1]s.%[1]s.%[1]s.%[1]s.com": %s`, strings.Repeat("a", 63), vmopv1util.ErrInvalidHostAndDomainName),
					),
				},
			),
		)

		DescribeTable("DHCP route overrides",
			func(provider string, dhcp4, dhcp6 *bool, gateway4, gateway6 string, expectedErr string) {
				doTest(testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{}
						switch provider {
						case "CloudInit":
							ctx.vm.Spec.Bootstrap.CloudInit = &vmopv1.VirtualMachineBootstrapCloudInitSpec{}
						case "LinuxPrep":
							ctx.vm.Spec.Bootstrap.LinuxPrep = &vmopv1.VirtualMachineBootstrapLinuxPrepSpec{}
						case "Sysprep":
							ctx.vm.Spec.Bootstrap.Sysprep = &vmopv1.VirtualMachineBootstrapSysprepSpec{Sysprep: &sysprep.Sysprep{}}
						}
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{{
								Name:     "eth0",
								DHCP4:    dhcp4,
								DHCP6:    dhcp6,
								Gateway4: gateway4,
								Gateway6: gateway6,
							}},
						}
					},
					expectAllowed: expectedErr == "",
					validate: func(response admission.Response) {
						if expectedErr != "" {
							Expect(string(response.Result.Reason)).To(Equal(expectedErr))
						}
					},
				})
			},
			Entry("CloudInit IPv4",
				"CloudInit",
				new(true),
				new(false),
				"None",
				"",
				"",
			),
			Entry("CloudInit IPv6",
				"CloudInit",
				new(false),
				new(true),
				"",
				"None",
				"",
			),
			Entry("CloudInit dual-stack",
				"CloudInit",
				new(true),
				new(true),
				"None",
				"None",
				"",
			),
			Entry("CloudInit dual-stack IPv4 mismatch",
				"CloudInit",
				new(true),
				new(true),
				"None",
				"",
				`spec.network.interfaces[0].gateway4: Invalid value: "None": dual-stack DHCP requires identical DHCP overrides; set both gateway4 and gateway6 to None to ignore DHCP routes, or omit both`,
			),
			Entry("CloudInit dual-stack IPv6 mismatch",
				"CloudInit",
				new(true),
				new(true),
				"",
				"None",
				`spec.network.interfaces[0].gateway6: Invalid value: "None": dual-stack DHCP requires identical DHCP overrides; set both gateway4 and gateway6 to None to ignore DHCP routes, or omit both`,
			),
			Entry("CloudInit provider-derived DHCP is checked at bootstrap",
				"CloudInit",
				nil,
				nil,
				"None",
				"",
				"",
			),
			Entry("LinuxPrep IPv4 gateway remains incompatible",
				"LinuxPrep",
				new(true),
				new(false),
				"None",
				"",
				`spec.network.interfaces[0].gateway4: Invalid value: "None": gateway4 is mutually exclusive with dhcp4`,
			),
			Entry("LinuxPrep IPv6 gateway remains incompatible",
				"LinuxPrep",
				new(false),
				new(true),
				"",
				"None",
				`spec.network.interfaces[0].gateway6: Invalid value: "None": gateway6 is mutually exclusive with dhcp6`,
			),
			Entry("Sysprep IPv4 gateway remains incompatible",
				"Sysprep",
				new(true),
				new(false),
				"None",
				"",
				`spec.network.interfaces[0].gateway4: Invalid value: "None": gateway4 is mutually exclusive with dhcp4`,
			),
			Entry("Sysprep IPv6 gateway remains incompatible",
				"Sysprep",
				new(false),
				new(true),
				"",
				"None",
				`spec.network.interfaces[0].gateway6: Invalid value: "None": gateway6 is mutually exclusive with dhcp6`,
			),
			Entry("LinuxPrep static gateway suppression",
				"LinuxPrep",
				new(false),
				new(false),
				"None",
				"None",
				"",
			),
			Entry("Sysprep static gateway suppression",
				"Sysprep",
				new(false),
				new(false),
				"None",
				"None",
				"",
			),
			Entry("concrete gateway remains incompatible",
				"CloudInit",
				new(true),
				new(false),
				"192.0.2.1",
				"",
				`spec.network.interfaces[0].gateway4: Invalid value: "192.0.2.1": gateway4 must have an IPv4 address in the addresses field, spec.network.interfaces[0].gateway4: Invalid value: "192.0.2.1": gateway4 is mutually exclusive with dhcp4`,
			),
		)
	})

	Context("HardwareVersion", func() {

		DescribeTable("MinHardwareVersion", doTest,
			Entry("disallow greater than max valid hardware version",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.MinHardwareVersion = int32(vimtypes.MaxValidHardwareVersion + 1)
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
					},
					validate: doValidateWithMsg(
						fmt.Sprintf(`spec.minHardwareVersion: Invalid value: %d: should be less than or equal to %d`,
							int32(vimtypes.MaxValidHardwareVersion+1), int32(vimtypes.MaxValidHardwareVersion)),
					),
					expectAllowed: false,
				},
			),
		)
	})

	Context("CD-ROM", func() {

		DescribeTable("CD-ROM create", doTest,

			Entry("allow creating a VM with empty CD-ROM",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						if ctx.vm.Spec.Hardware == nil {
							ctx.vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{}
						}
						ctx.vm.Spec.Hardware.Cdrom = []vmopv1.VirtualMachineCdromSpec{}
					},
					expectAllowed: true,
				},
			),

			Entry("disallow creating a VM with CD-ROM and empty guest ID",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.GuestID = ""
					},
					validate: doValidateWithMsg(
						`spec.guestID: Required value: when deploying a VM with CD-ROMs`,
					),
					expectAllowed: false,
				},
			),

			Entry("disallow creating a VM with invalid CD-ROM image ref kind",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
							Cdrom: []vmopv1.VirtualMachineCdromSpec{
								{
									Name: "cdromInvalidImgKind",
									Image: vmopv1.VirtualMachineImageRef{
										Name: dummyVmiName,
										Kind: "InvalidKind",
									},
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.hardware.cdrom[0].image.kind: Unsupported value: "InvalidKind": supported values: "VirtualMachineImage"`,
						`"ClusterVirtualMachineImage"`,
					),
					expectAllowed: false,
				},
			),

			Entry("disallow creating a VM with duplicate CD-ROM image ref from VMI kind",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
							Cdrom: []vmopv1.VirtualMachineCdromSpec{
								{
									Name: "cdromDupVmi",
									Image: vmopv1.VirtualMachineImageRef{
										Name: dummyVmiName,
										Kind: vmiKind,
									},
								},
								{
									Name: "cdromDupVmi",
									Image: vmopv1.VirtualMachineImageRef{
										Name: dummyVmiName,
										Kind: vmiKind,
									},
								},
							},
						}

					},
					validate: doValidateWithMsg(
						`spec.hardware.cdrom[1].image.name: Duplicate value: "vmi-dummy"`,
					),
					expectAllowed: false,
				},
			),

			Entry("disallow creating a VM with duplicate CD-ROM image ref from CVMI kind",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
							Cdrom: []vmopv1.VirtualMachineCdromSpec{
								{
									Name: "cdromDupVmi",
									Image: vmopv1.VirtualMachineImageRef{
										Name: dummyVmiName,
										Kind: cvmiKind,
									},
								},
								{
									Name: "cdromDupVmi",
									Image: vmopv1.VirtualMachineImageRef{
										Name: dummyVmiName,
										Kind: cvmiKind,
									},
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.hardware.cdrom[1].image.name: Duplicate value: "vmi-dummy"`),
					expectAllowed: false,
				},
			),

			Entry("disallow creating a VM with duplicate CD-ROM image ref from VMI and CVMI kinds",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
							Cdrom: []vmopv1.VirtualMachineCdromSpec{
								{
									Name: "cdromDupVmi",
									Image: vmopv1.VirtualMachineImageRef{
										Name: dummyVmiName,
										Kind: vmiKind,
									},
								},
								{
									Name: "cdromDupVmi",
									Image: vmopv1.VirtualMachineImageRef{
										Name: dummyVmiName,
										Kind: vmiKind,
									},
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.hardware.cdrom[1].image.name: Duplicate value: "vmi-dummy"`),
					expectAllowed: false,
				},
			),

			Entry("disallow creating a VM with CD-ROM that has only controllerType set",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Hardware.Cdrom[0].ControllerType = vmopv1.VirtualControllerTypeIDE
						ctx.vm.Spec.Hardware.Cdrom[0].ControllerBusNumber = nil
					},
					validate: doValidateWithMsg(
						`spec.hardware.cdrom[0].controllerBusNumber: Required value: must be set when controllerType is specified`,
					),
					expectAllowed: false,
				},
			),

			Entry("disallow creating a VM with CD-ROM that has only controllerBusNumber set",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Hardware.Cdrom[0].ControllerType = ""
						ctx.vm.Spec.Hardware.Cdrom[0].ControllerBusNumber = ptr.To(int32(0))
					},
					validate: doValidateWithMsg(
						`spec.hardware.cdrom[0].controllerType: Required value: must be set when controllerBusNumber is specified`,
					),
					expectAllowed: false,
				},
			),
		)
	})

	Context("BootOptions", func() {
		DescribeTable("BootOptions create", doTest,

			Entry("allow empty bootOptions",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.BootOptions = nil
					},
					expectAllowed: true,
				},
			),

			Entry("disallow setting bootRetryDelay when bootRetry is unset",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.BootOptions = &vmopv1.VirtualMachineBootOptions{
							BootRetryDelay: &metav1.Duration{Duration: 10 * time.Second},
						}
					},
					expectAllowed: false,
					validate: doValidateWithMsg(
						"spec.bootOptions.bootRetry: Required value: bootRetry must be set when setting bootRetryDelay",
					),
				},
			),

			Entry("disallow setting bootRetryDelay when bootRetry is disabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.BootOptions = &vmopv1.VirtualMachineBootOptions{
							BootRetry:      vmopv1.VirtualMachineBootOptionsBootRetryDisabled,
							BootRetryDelay: &metav1.Duration{Duration: 10 * time.Second},
						}
					},
					expectAllowed: false,
					validate: doValidateWithMsg(
						"spec.bootOptions.bootRetry: Required value: bootRetry must be set when setting bootRetryDelay",
					),
				},
			),

			Entry("allow setting bootRetryDelay when bootRetry is enabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.BootOptions = &vmopv1.VirtualMachineBootOptions{
							BootRetry:      vmopv1.VirtualMachineBootOptionsBootRetryEnabled,
							BootRetryDelay: &metav1.Duration{Duration: 10 * time.Second},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("disallow setting efiSecureBoot when firmware is unset",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.BootOptions = &vmopv1.VirtualMachineBootOptions{
							EFISecureBoot: vmopv1.VirtualMachineBootOptionsEFISecureBootEnabled,
						}
					},
					expectAllowed: false,
					validate: doValidateWithMsg(
						"spec.bootOptions.efiSecureBoot: Forbidden: cannot set efiSecureBoot when image firmware is not 'efi'",
					),
				},
			),

			Entry("disallow setting efiSecureBoot when firmware is BIOS",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.BootOptions = &vmopv1.VirtualMachineBootOptions{
							Firmware:      vmopv1.VirtualMachineBootOptionsFirmwareTypeBIOS,
							EFISecureBoot: vmopv1.VirtualMachineBootOptionsEFISecureBootEnabled,
						}
					},
					expectAllowed: false,
					validate: doValidateWithMsg(
						"spec.bootOptions.efiSecureBoot: Forbidden: cannot set efiSecureBoot when image firmware is not 'efi'",
					),
				},
			),

			Entry("allow setting efiSecureBoot when firmware is EFI",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {

						ctx.vm.Spec.BootOptions = &vmopv1.VirtualMachineBootOptions{
							Firmware:      vmopv1.VirtualMachineBootOptionsFirmwareTypeEFI,
							EFISecureBoot: vmopv1.VirtualMachineBootOptionsEFISecureBootEnabled,
						}
					},
					expectAllowed: true,
				},
			),

			Entry("disallow setting bootOrder on create",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.BootOptions = &vmopv1.VirtualMachineBootOptions{
							BootOrder: []vmopv1.VirtualMachineBootOptionsBootableDevice{
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableCDRomDevice,
								},
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableCDRomDevice,
								},
							},
						}
					},
					expectAllowed: false,
					validate: doValidateWithMsg(
						"spec.bootOptions.bootOrder: Forbidden: when creating a VM",
					),
				},
			),
		)
	})

	Context("check.vmoperator.vmware.com", func() {

		DescribeTable("poweron.check.vmoperator.vmware.com", doTest,

			Entry("allow adding annotation for privileged user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = true
						ctx.vm.Annotations = map[string]string{
							vmopv1.CheckAnnotationPowerOn + "/" + "app1": "reason",
						}
					},
					expectAllowed: true,
				},
			),

			Entry("allow adding annotation for non-privileged user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = false
						ctx.vm.Annotations = map[string]string{
							vmopv1.CheckAnnotationPowerOn + "/" + "app1": "reason",
						}
					},
					expectAllowed: true,
				},
			),
		)

		DescribeTable("delete.check.vmoperator.vmware.com", doTest,

			Entry("allow adding annotation for privileged user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = true
						ctx.vm.Annotations = map[string]string{
							vmopv1.CheckAnnotationDelete + "/" + "app1": "reason",
						}
					},
					expectAllowed: true,
				},
			),

			Entry("disallow adding annotation for non-privileged user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = false
						ctx.vm.Annotations = map[string]string{
							vmopv1.CheckAnnotationDelete + "/" + "app1": "reason",
						}
					},
					validate: doValidateWithMsg(
						`metadata.annotations.delete.check.vmoperator.vmware.com/app1: Forbidden: adding this annotation is restricted to privileged users`,
					),
					expectAllowed: false,
				},
			),
		)
	})

	Context("Snapshots", func() {
		snapshotPath := field.NewPath("spec", "currentSnapshotName")

		DescribeTable("currentSnapshot", doTest,
			Entry("when a VM is created with a currentSnapshot",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						vmSnapshot := builder.DummyVirtualMachineSnapshot(
							ctx.vm.Namespace,
							"dummy-vm-snapshot",
							ctx.vm.Name,
						)

						ctx.vm.Spec.CurrentSnapshotName = vmSnapshot.Name
					},
					expectAllowed: false,
					validate: doValidateWithMsg(
						field.Forbidden(snapshotPath, "creating VM with current snapshot is not allowed").Error(),
					),
				},
			),
		)
	})

	Context("GroupName", func() {
		DescribeTable("validateGroupName", doTest,
			Entry("disallow spec.groupName when VM Groups feature is disabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.GroupName = dummyGroupName
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMGroups = false
						})
					},
					validate: func(response admission.Response) {
						Expect(string(response.Result.Reason)).To(Equal(field.Invalid(
							field.NewPath("spec", "groupName"),
							dummyGroupName,
							"the VM Groups feature is not enabled").Error()))
					},
					expectAllowed: false,
				},
			),
			Entry("allow spec.groupName when VM Groups feature is enabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.GroupName = dummyGroupName
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMGroups = true
						})
					},
					expectAllowed: true,
				},
			),
		)
	})

	Context("Affinity", func() {
		BeforeEach(func() {
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.VMHardAffinityDuringExecution = true
			})
			ctx.vm.Spec.Affinity = &vmopv1.AffinitySpec{}
		})

		DescribeTable("create", doTest,
			Entry("allow empty Affinity spec",
				testParams{
					setup:         func(ctx *unitValidatingWebhookContext) {},
					expectAllowed: true,
				},
			),

			Entry("allow Affinity without GroupName when VMHardAffinityDuringExecution is enabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.GroupName = ""
					},
					expectAllowed: true,
				},
			),

			Entry("disallow Affinity without GroupName when VMHardAffinityDuringExecution is disabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMHardAffinityDuringExecution = false
						})
						ctx.vm.Spec.GroupName = ""
					},
					validate: doValidateWithMsg(`spec.groupName: Required value: when setting affinity`),
				},
			),

			Entry("allow Affinity with GroupName when VMHardAffinityDuringExecution is disabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMGroups = true
							config.Features.VMHardAffinityDuringExecution = false
						})
						ctx.vm.Spec.GroupName = dummyGroupName
					},
					expectAllowed: true,
				},
			),

			Entry("allow VM Affinity with RequiredDuringSchedulingPreferredDuringExecution and PreferredDuringSchedulingPreferredDuringExecution with supported fields",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Labels = map[string]string{"foo": "bar"}
						ctx.vm.Spec.Affinity.VMAffinity = &vmopv1.VMAffinitySpec{
							RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									LabelSelector: &metav1.LabelSelector{
										MatchLabels: map[string]string{
											"foo": "bar",
										},
										MatchExpressions: []metav1.LabelSelectorRequirement{
											{
												Key:      "foo",
												Operator: metav1.LabelSelectorOpIn,
												Values:   []string{"bar"},
											},
										},
									},
									TopologyKey: corev1.LabelTopologyZone,
								},
							},
							PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									LabelSelector: &metav1.LabelSelector{
										MatchLabels: map[string]string{
											"foo": "bar",
										},
										MatchExpressions: []metav1.LabelSelectorRequirement{
											{
												Key:      "foo",
												Operator: metav1.LabelSelectorOpIn,
												Values:   []string{"bar"},
											},
										},
									},
									TopologyKey: corev1.LabelTopologyZone,
								},
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("disallow VM Affinity RequiredDuringSchedulingPreferredDuringExecution with VM operator labels in MatchLabels",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Labels = map[string]string{
							"foo":                          "bar",
							"vmoperator.vmware.com/paused": "true",
						}
						ctx.vm.Spec.Affinity.VMAffinity = &vmopv1.VMAffinitySpec{
							RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									LabelSelector: &metav1.LabelSelector{
										MatchLabels: map[string]string{
											"foo":                          "bar",
											"vmoperator.vmware.com/paused": "true",
										},
									},
									TopologyKey: corev1.LabelTopologyZone,
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.affinity.vmAffinity.requiredDuringSchedulingPreferredDuringExecution[0].labelSelector.matchLabels: Forbidden: label selector can not contain VM Operator managed labels (vmoperator.vmware.com)`),
				},
			),

			Entry("disallow VM Affinity RequiredDuringSchedulingPreferredDuringExecution with VM operator labels in MatchExpressions",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Labels = map[string]string{
							"foo":                          "bar",
							"vmoperator.vmware.com/paused": "true",
						}
						ctx.vm.Spec.Affinity.VMAffinity = &vmopv1.VMAffinitySpec{
							RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									LabelSelector: &metav1.LabelSelector{
										MatchLabels: map[string]string{
											"foo": "bar",
										},
										MatchExpressions: []metav1.LabelSelectorRequirement{
											{
												Key:      "vmoperator.vmware.com/paused",
												Operator: metav1.LabelSelectorOpIn,
												Values:   []string{"true"},
											},
										},
									},
									TopologyKey: corev1.LabelTopologyZone,
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.affinity.vmAffinity.requiredDuringSchedulingPreferredDuringExecution[0].labelSelector.matchExpressions[0].key: Forbidden: label selector can not contain VM Operator managed labels (vmoperator.vmware.com)`),
				},
			),

			Entry("disallow VM Affinity PreferredDuringSchedulingPreferredDuringExecution with VM operator labels in MatchLabels",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Labels = map[string]string{
							"foo":                            "bar",
							"vmicache.vmoperator.vmware.com": "ready",
						}
						ctx.vm.Spec.Affinity.VMAffinity = &vmopv1.VMAffinitySpec{
							PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									LabelSelector: &metav1.LabelSelector{
										MatchLabels: map[string]string{
											"foo":                            "bar",
											"vmicache.vmoperator.vmware.com": "ready",
										},
									},
									TopologyKey: corev1.LabelTopologyZone,
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.affinity.vmAffinity.preferredDuringSchedulingPreferredDuringExecution[0].labelSelector.matchLabels: Forbidden: label selector can not contain VM Operator managed labels (vmoperator.vmware.com)`),
				},
			),

			Entry("disallow VM Affinity PreferredDuringSchedulingPreferredDuringExecution with VM operator labels in MatchExpressions",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Labels = map[string]string{
							"foo":                            "bar",
							"vmicache.vmoperator.vmware.com": "ready",
						}
						ctx.vm.Spec.Affinity.VMAffinity = &vmopv1.VMAffinitySpec{
							PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									LabelSelector: &metav1.LabelSelector{
										MatchLabels: map[string]string{
											"foo": "bar",
										},
										MatchExpressions: []metav1.LabelSelectorRequirement{
											{
												Key:      "vmicache.vmoperator.vmware.com",
												Operator: metav1.LabelSelectorOpIn,
												Values:   []string{"ready"},
											},
										},
									},
									TopologyKey: corev1.LabelTopologyZone,
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.affinity.vmAffinity.preferredDuringSchedulingPreferredDuringExecution[0].labelSelector.matchExpressions[0].key: Forbidden: label selector can not contain VM Operator managed labels (vmoperator.vmware.com)`),
				},
			),

			Entry("disallow VM Affinity with RequiredDuringSchedulingPreferredDuringExecution and Host topology key when VMAffinityDuringExecution is disabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Affinity.VMAffinity = &vmopv1.VMAffinitySpec{
							RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									TopologyKey: corev1.LabelHostname,
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.affinity.vmAffinity.requiredDuringSchedulingPreferredDuringExecution[0].topologyKey: Unsupported value: "kubernetes.io/hostname": supported values: "topology.kubernetes.io/zone"`),
				},
			),

			Entry("allow VM Affinity with RequiredDuringSchedulingPreferredDuringExecution and Host topology key when VMAffinityDuringExecution is enabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMAffinityDuringExecution = true
						})
						ctx.vm.Spec.Affinity.VMAffinity = &vmopv1.VMAffinitySpec{
							RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									TopologyKey: corev1.LabelHostname,
								},
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("disallow VM Affinity with RequiredDuringSchedulingPreferredDuringExecution and unsupported topology key even with VMAffinityDuringExecution enabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMAffinityDuringExecution = true
						})
						ctx.vm.Spec.Affinity.VMAffinity = &vmopv1.VMAffinitySpec{
							RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									TopologyKey: "unsupported-key",
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.affinity.vmAffinity.requiredDuringSchedulingPreferredDuringExecution[0].topologyKey: Unsupported value: "unsupported-key": supported values: "topology.kubernetes.io/zone", "kubernetes.io/hostname"`),
				},
			),

			Entry("disallow VM Affinity with RequiredDuringSchedulingPreferredDuringExecution and unsupported operator",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Affinity.VMAffinity = &vmopv1.VMAffinitySpec{
							RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									LabelSelector: &metav1.LabelSelector{
										MatchExpressions: []metav1.LabelSelectorRequirement{
											{
												Key:      "foo",
												Operator: metav1.LabelSelectorOpNotIn,
												Values:   []string{"bar"},
											},
										},
									},
									TopologyKey: corev1.LabelTopologyZone,
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.affinity.vmAffinity.requiredDuringSchedulingPreferredDuringExecution[0].labelSelector.matchExpressions[0].operator: Unsupported value: "NotIn": supported values: "In"`),
				},
			),

			Entry("disallow VM Affinity PreferredDuringSchedulingPreferredDuringExecution with Host topology key",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Affinity.VMAffinity = &vmopv1.VMAffinitySpec{
							PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									TopologyKey: corev1.LabelHostname,
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.affinity.vmAffinity.preferredDuringSchedulingPreferredDuringExecution[0].topologyKey: Unsupported value: "kubernetes.io/hostname": supported values: "topology.kubernetes.io/zone"`),
				},
			),

			Entry("allow VM Affinity PreferredDuringSchedulingPreferredDuringExecution with Host topology key when VMAffinityDuringExecution is enabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMAffinityDuringExecution = true
						})
						ctx.vm.Spec.Affinity.VMAffinity = &vmopv1.VMAffinitySpec{
							PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									TopologyKey: corev1.LabelHostname,
								},
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("disallow VM Affinity PreferredDuringSchedulingPreferredDuringExecution with unsupported topology key even with VMAffinityDuringExecution enabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMAffinityDuringExecution = true
						})
						ctx.vm.Spec.Affinity.VMAffinity = &vmopv1.VMAffinitySpec{
							PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									TopologyKey: "unsupported-key",
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.affinity.vmAffinity.preferredDuringSchedulingPreferredDuringExecution[0].topologyKey: Unsupported value: "unsupported-key": supported values: "topology.kubernetes.io/zone", "kubernetes.io/hostname"`),
				},
			),

			Entry("disallow VM Affinity PreferredDuringSchedulingPreferredDuringExecution with empty topology key",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Affinity.VMAffinity = &vmopv1.VMAffinitySpec{
							PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									TopologyKey: "",
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.affinity.vmAffinity.preferredDuringSchedulingPreferredDuringExecution[0].topologyKey: Unsupported value: "": supported values: "topology.kubernetes.io/zone"`),
				},
			),

			Entry("disallow VM Affinity PreferredDuringSchedulingPreferredDuringExecution with unsupported operator",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Affinity.VMAffinity = &vmopv1.VMAffinitySpec{
							PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									LabelSelector: &metav1.LabelSelector{
										MatchExpressions: []metav1.LabelSelectorRequirement{
											{
												Key:      "foo",
												Operator: metav1.LabelSelectorOpNotIn,
												Values:   []string{"bar"},
											},
										},
									},
									TopologyKey: corev1.LabelTopologyZone,
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.affinity.vmAffinity.preferredDuringSchedulingPreferredDuringExecution[0].labelSelector.matchExpressions[0].operator: Unsupported value: "NotIn": supported values: "In"`),
				},
			),

			Entry("allow VM Anti Affinity with RequiredDuringSchedulingPreferredDuringExecution and Zone topology key for non-privileged users",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = false
						ctx.vm.Spec.Affinity.VMAntiAffinity = &vmopv1.VMAntiAffinitySpec{
							RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									TopologyKey: corev1.LabelTopologyZone,
								},
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("allow VM Anti Affinity with RequiredDuringSchedulingPreferredDuringExecution and Zone topology key for privileged users",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = true
						ctx.vm.Spec.Affinity.VMAntiAffinity = &vmopv1.VMAntiAffinitySpec{
							RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									TopologyKey: corev1.LabelTopologyZone,
								},
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("disallow VM Anti Affinity with RequiredDuringSchedulingPreferredDuringExecution and Host topology key for non-privileged users when VMAffinityRules is enabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = false
						ctx.vm.Spec.Affinity.VMAntiAffinity = &vmopv1.VMAntiAffinitySpec{
							RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									TopologyKey: corev1.LabelHostname,
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.affinity.vmAntiAffinity.requiredDuringSchedulingPreferredDuringExecution[0].topologyKey: Unsupported value: "kubernetes.io/hostname": supported values: "topology.kubernetes.io/zone"`),
				},
			),

			Entry("allow VM Anti Affinity with RequiredDuringSchedulingPreferredDuringExecution and Host topology key for non-privileged users when VMAffinityDuringExecution is enabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = false
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMAffinityDuringExecution = true
						})
						ctx.vm.Spec.Affinity.VMAntiAffinity = &vmopv1.VMAntiAffinitySpec{
							RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									TopologyKey: corev1.LabelHostname,
								},
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("disallow VM Anti Affinity with RequiredDuringSchedulingPreferredDuringExecution and unsupported topology key for non-privileged users with VMAffinityDuringExecution",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = false
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMAffinityDuringExecution = true
						})
						ctx.vm.Spec.Affinity.VMAntiAffinity = &vmopv1.VMAntiAffinitySpec{
							RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									TopologyKey: "unsupported-key",
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.affinity.vmAntiAffinity.requiredDuringSchedulingPreferredDuringExecution[0].topologyKey: Unsupported value: "unsupported-key": supported values: "topology.kubernetes.io/zone", "kubernetes.io/hostname"`),
				},
			),

			Entry("allow VM Anti Affinity with RequiredDuringSchedulingPreferredDuringExecution and Host topology key for privileged users",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = true
						ctx.vm.Spec.Affinity.VMAntiAffinity = &vmopv1.VMAntiAffinitySpec{
							RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									TopologyKey: corev1.LabelHostname,
								},
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("allow VM Anti Affinity with PreferredDuringSchedulingPreferredDuringExecution and Host topology key for non-privileged users",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = false
						ctx.vm.Spec.Affinity.VMAntiAffinity = &vmopv1.VMAntiAffinitySpec{
							PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									TopologyKey: corev1.LabelHostname,
								},
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("allow VM Anti Affinity with PreferredDuringSchedulingPreferredDuringExecution and Host topology key for privileged users",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = true
						ctx.vm.Spec.Affinity.VMAntiAffinity = &vmopv1.VMAntiAffinitySpec{
							PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									TopologyKey: corev1.LabelHostname,
								},
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("allow VM Anti Affinity with PreferredDuringSchedulingPreferredDuringExecution with supported fields",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Affinity.VMAntiAffinity = &vmopv1.VMAntiAffinitySpec{
							PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									LabelSelector: &metav1.LabelSelector{
										MatchLabels: map[string]string{
											"foo": "bar",
										},
										MatchExpressions: []metav1.LabelSelectorRequirement{
											{
												Key:      "foo",
												Operator: metav1.LabelSelectorOpIn,
												Values:   []string{"bar"},
											},
										},
									},
									TopologyKey: corev1.LabelTopologyZone,
								},
								{
									LabelSelector: &metav1.LabelSelector{
										MatchLabels: map[string]string{
											"foo": "bar",
										},
										MatchExpressions: []metav1.LabelSelectorRequirement{
											{
												Key:      "foo",
												Operator: metav1.LabelSelectorOpIn,
												Values:   []string{"bar"},
											},
										},
									},
									TopologyKey: corev1.LabelHostname,
								},
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("disallow VM Anti Affinity with PreferredDuringSchedulingPreferredDuringExecution with unsupported fields",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Affinity.VMAntiAffinity = &vmopv1.VMAntiAffinitySpec{
							PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									LabelSelector: &metav1.LabelSelector{
										MatchLabels: map[string]string{
											"foo": "bar",
										},
										MatchExpressions: []metav1.LabelSelectorRequirement{
											{
												Operator: metav1.LabelSelectorOpNotIn,
											},
										},
									},
									TopologyKey: "",
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.affinity.vmAntiAffinity.preferredDuringSchedulingPreferredDuringExecution[0].topologyKey: Unsupported value: "": supported values: "topology.kubernetes.io/zone", "kubernetes.io/hostname"`,
						`spec.affinity.vmAntiAffinity.preferredDuringSchedulingPreferredDuringExecution[0].labelSelector.matchExpressions[0].operator: Unsupported value: "NotIn": supported values: "In"`),
				},
			),

			Entry("disallow VM Anti Affinity PreferredDuringSchedulingPreferredDuringExecution with VM operator labels in MatchLabels",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Affinity.VMAntiAffinity = &vmopv1.VMAntiAffinitySpec{
							PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									LabelSelector: &metav1.LabelSelector{
										MatchLabels: map[string]string{
											"foo":                            "bar",
											"vmicache.vmoperator.vmware.com": "ready",
										},
									},
									TopologyKey: corev1.LabelHostname,
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.affinity.vmAntiAffinity.preferredDuringSchedulingPreferredDuringExecution[0].labelSelector.matchLabels: Forbidden: label selector can not contain VM Operator managed labels (vmoperator.vmware.com)`),
				},
			),

			Entry("disallow VM Anti Affinity PreferredDuringSchedulingPreferredDuringExecution with VM operator labels in MatchExpressions",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Affinity.VMAntiAffinity = &vmopv1.VMAntiAffinitySpec{
							PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									LabelSelector: &metav1.LabelSelector{
										MatchLabels: map[string]string{
											"foo": "bar",
										},
										MatchExpressions: []metav1.LabelSelectorRequirement{
											{
												Key:      "vmicache.vmoperator.vmware.com",
												Operator: metav1.LabelSelectorOpIn,
												Values:   []string{"ready"},
											},
										},
									},
									TopologyKey: corev1.LabelHostname,
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.affinity.vmAntiAffinity.preferredDuringSchedulingPreferredDuringExecution[0].labelSelector.matchExpressions[0].key: Forbidden: label selector can not contain VM Operator managed labels (vmoperator.vmware.com)`),
				},
			),

			Entry("disallow VM Anti Affinity PreferredDuringSchedulingPreferredDuringExecution with unsupported topology key when VMAffinityDuringExecution is enabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMAffinityDuringExecution = true
						})
						ctx.vm.Spec.Affinity.VMAntiAffinity = &vmopv1.VMAntiAffinitySpec{
							PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									TopologyKey: "unsupported-key",
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.affinity.vmAntiAffinity.preferredDuringSchedulingPreferredDuringExecution[0].topologyKey: Unsupported value: "unsupported-key": supported values: "topology.kubernetes.io/zone", "kubernetes.io/hostname"`),
				},
			),

			Entry("disallow VM Affinity with RequiredDuringSchedulingRequiredDuringExecution",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMGroups = true
							config.Features.VMHardAffinityDuringExecution = false
						})
						ctx.vm.Spec.GroupName = dummyGroupName
						ctx.vm.Spec.Affinity.VMAffinity = &vmopv1.VMAffinitySpec{
							RequiredDuringSchedulingRequiredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									TopologyKey: corev1.LabelTopologyZone,
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.affinity.vmAffinity.requiredDuringSchedulingRequiredDuringExecution: Forbidden: requiredDuringSchedulingRequiredDuringExecution is not supported`),
				},
			),

			Entry("disallow VM Anti Affinity with RequiredDuringSchedulingRequiredDuringExecution",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMGroups = true
							config.Features.VMHardAffinityDuringExecution = false
						})
						ctx.vm.Spec.GroupName = dummyGroupName
						ctx.vm.Spec.Affinity.VMAntiAffinity = &vmopv1.VMAntiAffinitySpec{
							RequiredDuringSchedulingRequiredDuringExecution: []vmopv1.VMAffinityTerm{
								{
									TopologyKey: corev1.LabelTopologyZone,
								},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.affinity.vmAntiAffinity.requiredDuringSchedulingRequiredDuringExecution: Forbidden: requiredDuringSchedulingRequiredDuringExecution is not supported`),
				},
			),

			Entry("disallow VM Affinity RequiredDuringSchedulingRequiredDuringExecution when VMHardAffinityDuringExecution is enabled but namespace has no placement policy",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMHardAffinityDuringExecution = true
						})
						ctx.vm.Spec.Affinity.VMAffinity = &vmopv1.VMAffinitySpec{
							RequiredDuringSchedulingRequiredDuringExecution: []vmopv1.VMAffinityTerm{
								{TopologyKey: corev1.LabelHostname},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.affinity.vmAffinity.requiredDuringSchedulingRequiredDuringExecution: Forbidden: requiredDuringSchedulingRequiredDuringExecution requires a RequiredDuringExecutionVMPlacementPolicy in the namespace`),
				},
			),

			Entry("disallow VM Anti Affinity RequiredDuringSchedulingRequiredDuringExecution when VMHardAffinityDuringExecution is enabled but namespace has no placement policy",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMHardAffinityDuringExecution = true
						})
						ctx.vm.Spec.Affinity.VMAntiAffinity = &vmopv1.VMAntiAffinitySpec{
							RequiredDuringSchedulingRequiredDuringExecution: []vmopv1.VMAffinityTerm{
								{TopologyKey: corev1.LabelHostname},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.affinity.vmAntiAffinity.requiredDuringSchedulingRequiredDuringExecution: Forbidden: requiredDuringSchedulingRequiredDuringExecution requires a RequiredDuringExecutionVMPlacementPolicy in the namespace`),
				},
			),

			Entry("disallow RequiredDuringSchedulingRequiredDuringExecution when the placement policy is in another namespace",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMHardAffinityDuringExecution = true
						})
						Expect(ctx.Client.Create(ctx, &vspherepolv1.RequiredDuringExecutionVMPlacementPolicy{
							ObjectMeta: metav1.ObjectMeta{
								Name:      "any-name",
								Namespace: "other-namespace",
							},
						})).To(Succeed())
						ctx.vm.Spec.Affinity.VMAffinity = &vmopv1.VMAffinitySpec{
							RequiredDuringSchedulingRequiredDuringExecution: []vmopv1.VMAffinityTerm{
								{TopologyKey: corev1.LabelHostname},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.affinity.vmAffinity.requiredDuringSchedulingRequiredDuringExecution: Forbidden: requiredDuringSchedulingRequiredDuringExecution requires a RequiredDuringExecutionVMPlacementPolicy in the namespace`),
				},
			),

			Entry("allow RequiredDuringSchedulingRequiredDuringExecution terms mixing host and zone topology",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						createRequiredDuringExecutionPolicy(ctx)
						ctx.vm.Spec.Affinity.VMAffinity = &vmopv1.VMAffinitySpec{
							RequiredDuringSchedulingRequiredDuringExecution: []vmopv1.VMAffinityTerm{
								{TopologyKey: corev1.LabelTopologyZone},
								{TopologyKey: corev1.LabelHostname},
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("allow VM Affinity and Anti Affinity RequiredDuringSchedulingRequiredDuringExecution together with host topology",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						createRequiredDuringExecutionPolicy(ctx)
						ctx.vm.Spec.Affinity.VMAffinity = &vmopv1.VMAffinitySpec{
							RequiredDuringSchedulingRequiredDuringExecution: []vmopv1.VMAffinityTerm{
								{TopologyKey: corev1.LabelHostname},
							},
						}
						ctx.vm.Spec.Affinity.VMAntiAffinity = &vmopv1.VMAntiAffinitySpec{
							RequiredDuringSchedulingRequiredDuringExecution: []vmopv1.VMAffinityTerm{
								{TopologyKey: corev1.LabelHostname},
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("allow VM Affinity RequiredDuringSchedulingRequiredDuringExecution with host topology when namespace has a placement policy",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						createRequiredDuringExecutionPolicy(ctx)
						ctx.vm.Spec.Affinity.VMAffinity = &vmopv1.VMAffinitySpec{
							RequiredDuringSchedulingRequiredDuringExecution: []vmopv1.VMAffinityTerm{
								{TopologyKey: corev1.LabelHostname},
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("allow VM Anti Affinity RequiredDuringSchedulingRequiredDuringExecution with host topology when namespace has a placement policy",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						createRequiredDuringExecutionPolicy(ctx)
						ctx.vm.Spec.Affinity.VMAntiAffinity = &vmopv1.VMAntiAffinitySpec{
							RequiredDuringSchedulingRequiredDuringExecution: []vmopv1.VMAffinityTerm{
								{TopologyKey: corev1.LabelHostname},
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("allow VM Affinity RequiredDuringSchedulingRequiredDuringExecution with zone topology when namespace has a placement policy",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						createRequiredDuringExecutionPolicy(ctx)
						ctx.vm.Spec.Affinity.VMAffinity = &vmopv1.VMAffinitySpec{
							RequiredDuringSchedulingRequiredDuringExecution: []vmopv1.VMAffinityTerm{
								{TopologyKey: corev1.LabelTopologyZone},
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("allow VM Anti Affinity RequiredDuringSchedulingRequiredDuringExecution with zone topology when namespace has a placement policy",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						createRequiredDuringExecutionPolicy(ctx)
						ctx.vm.Spec.Affinity.VMAntiAffinity = &vmopv1.VMAntiAffinitySpec{
							RequiredDuringSchedulingRequiredDuringExecution: []vmopv1.VMAffinityTerm{
								{TopologyKey: corev1.LabelTopologyZone},
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("disallow VM Affinity RequiredDuringSchedulingRequiredDuringExecution with zone topology when VMHardAffinityDuringExecution is disabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMGroups = true
							config.Features.VMHardAffinityDuringExecution = false
						})
						ctx.vm.Spec.GroupName = dummyGroupName
						ctx.vm.Spec.Affinity.VMAffinity = &vmopv1.VMAffinitySpec{
							RequiredDuringSchedulingRequiredDuringExecution: []vmopv1.VMAffinityTerm{
								{TopologyKey: corev1.LabelTopologyZone},
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.affinity.vmAffinity.requiredDuringSchedulingRequiredDuringExecution: Forbidden: requiredDuringSchedulingRequiredDuringExecution is not supported`),
				},
			),
		)
	})

	Context("spec.biosUUID", func() {
		DescribeTable("create", doTest,
			Entry("should allow when VM specifies valid UUID",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.BiosUUID = uuid.NewString()
					},
					expectAllowed: true,
				},
			),
			Entry("should not allow when VM specifies invalid UUID",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.BiosUUID = "invalid UUID"
					},
					expectAllowed: false,
					validate: doValidateWithMsg(
						field.Invalid(field.NewPath("spec", "biosUUID"), "invalid UUID", "must provide a valid UUID").Error(),
					),
				},
			),
			Entry("should allow when VM specifies no UUID",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.BiosUUID = ""
					},
					expectAllowed: true,
				},
			),
		)
	})

	DescribeTable("Volume PVC Name conflicts with other volumes", doTest,
		Entry("should deny volumes with duplicate ClaimName",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					// New VM adds volumes with duplicate ClaimName.
					ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
						{
							Name: "existing-volume",
							VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
								PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
									PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
										ClaimName: "existing-pvc-1",
									},
								},
							},
						},
						{
							Name: "new-volume",
							VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
								PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
									PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
										ClaimName: "existing-pvc-1",
									},
								},
							},
						},
					}
				},
				validate: doValidateWithMsg(
					"spec.volumes[1].persistentVolumeClaim.claimName: Duplicate value: \"existing-pvc-1\"",
				),
			},
		),
		Entry("should allow volmes with different ClaimName",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					// New VM adds volumes with duplicate ClaimName.
					ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
						{
							Name: "existing-volume",
							VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
								PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
									PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
										ClaimName: "existing-pvc-1",
									},
								},
							},
						},
						{
							Name: "new-volume",
							VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
								PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
									PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
										ClaimName: "existing-pvc-2", // different from existing-pvc-1.
									},
								},
							},
						},
					}
				},
				expectAllowed: true,
			},
		),
		Entry("should allow volmes without any PVC",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.oldVM = nil
					ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
						{
							Name:                       "new-volume",
							VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{},
						},
					}
				},
				expectAllowed: true,
			},
		),
	)

	commonCreateAndUpdateValidations(doTest)
}

type updateArgs struct {
	isServiceUser               bool
	changeInstanceUUID          bool
	changeBiosUUID              bool
	changeImageRef              bool
	changeImageName             bool
	changeStorageClass          bool
	emptyStorageClass           bool
	changeResourcePolicy        bool
	assignZoneName              bool
	changeZoneName              bool
	unsetZone                   bool
	isSysprepTransportUsed      bool
	withInstanceStorageVolumes  bool
	changeInstanceStorageVolume bool
	oldInstanceUUID             string
	oldBiosUUID                 string
	oldPowerState               vmopv1.VirtualMachinePowerState
	newPowerState               vmopv1.VirtualMachinePowerState
	newPowerStateEmptyAllowed   bool
	nextRestartTime             string
	lastRestartTime             string
	applyPowerStateChangeTime   string
}

func setupOldVMForUpdate(ctx *unitValidatingWebhookContext, args updateArgs) {
	// Init immutable fields that aren't set in the dummy VM.
	if ctx.oldVM.Spec.Reserved == nil {
		ctx.oldVM.Spec.Reserved = &vmopv1.VirtualMachineReservedSpec{}
	}
	ctx.oldVM.Spec.Reserved.ResourcePolicyName = "policy"
	ctx.oldVM.Spec.InstanceUUID = args.oldInstanceUUID
	ctx.oldVM.Spec.BiosUUID = args.oldBiosUUID

	if args.emptyStorageClass {
		// Simulate a VM created before the storage class was required.
		ctx.oldVM.Spec.StorageClass = ""
	}

	if args.oldPowerState != "" {
		ctx.oldVM.Spec.PowerState = args.oldPowerState
	}
	ctx.oldVM.Spec.NextRestartTime = args.lastRestartTime

	if args.changeZoneName {
		ctx.oldVM.Labels[corev1.LabelTopologyZone] = builder.DummyZoneName
	}
	if args.changeInstanceStorageVolume {
		instanceStorageVolumes := builder.DummyInstanceStorageVirtualMachineVolumes()
		ctx.oldVM.Spec.Volumes = append(ctx.oldVM.Spec.Volumes, instanceStorageVolumes...)
	}

	setControllerForPVC(ctx.oldVM)
}

func setupNewVMForUpdate(ctx *unitValidatingWebhookContext, args updateArgs) {
	if args.isServiceUser {
		ctx.IsPrivilegedAccount = true
		ctx.IsVMOperatorAccount = false
	}

	if args.changeImageRef {
		if ctx.vm.Spec.Image == nil {
			ctx.vm.Spec.Image = &vmopv1.VirtualMachineImageRef{}
		}
		ctx.vm.Spec.Image.Name += updateSuffix
	}
	if args.changeImageName {
		ctx.vm.Spec.ImageName += updateSuffix
	}
	if args.changeInstanceUUID {
		ctx.vm.Spec.InstanceUUID += updateSuffix
	}
	if args.changeBiosUUID {
		ctx.vm.Spec.BiosUUID += updateSuffix
	}
	if args.emptyStorageClass {
		ctx.vm.Spec.StorageClass = ""
	}
	if args.changeStorageClass {
		ctx.vm.Spec.StorageClass += updateSuffix
	}

	if ctx.vm.Spec.Reserved == nil {
		ctx.vm.Spec.Reserved = &vmopv1.VirtualMachineReservedSpec{}
	}
	ctx.vm.Spec.Reserved.ResourcePolicyName = "policy"
	if args.changeResourcePolicy {
		ctx.vm.Spec.Reserved.ResourcePolicyName = "policy" + updateSuffix
	}

	if args.assignZoneName {
		ctx.vm.Labels[corev1.LabelTopologyZone] = builder.DummyZoneName
	}
	if args.changeZoneName {
		if args.unsetZone {
			delete(ctx.vm.Labels, corev1.LabelTopologyZone)
		} else {
			ctx.vm.Labels[corev1.LabelTopologyZone] = builder.DummyZoneName + updateSuffix
		}
	}

	if args.newPowerState != "" || args.newPowerStateEmptyAllowed {
		ctx.vm.Spec.PowerState = args.newPowerState
	}
	if args.applyPowerStateChangeTime != "" {
		ctx.vm.Annotations[pkgconst.ApplyPowerStateTimeAnnotation] = args.applyPowerStateChangeTime
	}
	ctx.vm.Spec.NextRestartTime = args.nextRestartTime

	if args.isSysprepTransportUsed {
		ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
		if ctx.vm.Spec.Bootstrap == nil {
			ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{}
		}
		ctx.vm.Spec.Bootstrap.Sysprep = &vmopv1.VirtualMachineBootstrapSysprepSpec{
			RawSysprep: &common.SecretKeySelector{},
		}
	}

	if args.withInstanceStorageVolumes {
		instanceStorageVolumes := builder.DummyInstanceStorageVirtualMachineVolumes()
		ctx.vm.Spec.Volumes = append(ctx.vm.Spec.Volumes, instanceStorageVolumes...)
	}
	if args.changeInstanceStorageVolume {
		instanceStorageVolumes := builder.DummyInstanceStorageVirtualMachineVolumes()
		instanceStorageVolumes[0].Name += updateSuffix
		ctx.vm.Spec.Volumes = append(ctx.vm.Spec.Volumes, instanceStorageVolumes...)
	}

	// Set controllerBusNumber on volumes to simulate mutation webhook
	setControllerForPVC(ctx.vm)
}

func unitTestsValidateUpdateAffinityUnchangedTerms(doTest func(testParams)) {
	Context("Mutable affinity unchanged terms", func() {
		var (
			badValueTerm = vmopv1.VMAffinityTerm{
				TopologyKey: corev1.LabelTopologyZone,
				LabelSelector: &metav1.LabelSelector{
					MatchLabels: map[string]string{"app": "my db!"},
				},
			}
			goodTerm = vmopv1.VMAffinityTerm{
				TopologyKey: corev1.LabelTopologyZone,
				LabelSelector: &metav1.LabelSelector{
					MatchLabels: map[string]string{"app": "nginx"},
				},
			}
		)

		setup := func(ctx *unitValidatingWebhookContext) {
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.TaggingAPI = false
				config.Features.VMHardAffinityDuringExecution = true
				config.Features.VMAffinityDuringExecution = true
				config.Features.VMGroups = true
			})
			ctx.vm.Spec.GroupName = dummyGroupName
			ctx.oldVM.Spec.GroupName = dummyGroupName
		}

		It("allows editing a preferred term when an unchanged required term has an invalid label value", func() {
			doTest(testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					setup(ctx)
					ctx.oldVM.Spec.Affinity = &vmopv1.AffinitySpec{VMAntiAffinity: &vmopv1.VMAntiAffinitySpec{
						RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{badValueTerm},
					}}
					ctx.vm.Spec.Affinity = &vmopv1.AffinitySpec{VMAntiAffinity: &vmopv1.VMAntiAffinitySpec{
						RequiredDuringSchedulingPreferredDuringExecution:  []vmopv1.VMAffinityTerm{badValueTerm},
						PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{goodTerm},
					}}
				},
				expectAllowed: true,
			})
		})

		It("rejects a changed term with an invalid label value", func() {
			doTest(testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					setup(ctx)
					ctx.oldVM.Spec.Affinity = testAffinityTerms(true, "preferred", goodTerm)
					ctx.vm.Spec.Affinity = testAffinityTerms(true, "preferred", badValueTerm)
				},
				validate: func(response admission.Response) {
					Expect(string(response.Result.Reason)).To(ContainSubstring("my db!"))
				},
			})
		})

		type listCase struct {
			anti bool
			list string
		}
		// setList sets one named term list on a fresh affinity spec.
		setList := func(c listCase, spec *vmopv1.AffinitySpec, terms []vmopv1.VMAffinityTerm) {
			if c.anti {
				if spec.VMAntiAffinity == nil {
					spec.VMAntiAffinity = &vmopv1.VMAntiAffinitySpec{}
				}
				switch c.list {
				case "requiredPreferred":
					spec.VMAntiAffinity.RequiredDuringSchedulingPreferredDuringExecution = terms
				case "preferred":
					spec.VMAntiAffinity.PreferredDuringSchedulingPreferredDuringExecution = terms
				case "requiredRequired":
					spec.VMAntiAffinity.RequiredDuringSchedulingRequiredDuringExecution = terms
				}
				return
			}
			if spec.VMAffinity == nil {
				spec.VMAffinity = &vmopv1.VMAffinitySpec{}
			}
			switch c.list {
			case "requiredPreferred":
				spec.VMAffinity.RequiredDuringSchedulingPreferredDuringExecution = terms
			case "preferred":
				spec.VMAffinity.PreferredDuringSchedulingPreferredDuringExecution = terms
			case "requiredRequired":
				spec.VMAffinity.RequiredDuringSchedulingRequiredDuringExecution = terms
			}
		}
		// other returns a list that is not c.list and needs no namespace policy.
		other := func(c listCase) listCase {
			if c.list == "preferred" {
				return listCase{anti: c.anti, list: "requiredPreferred"}
			}
			return listCase{anti: c.anti, list: "preferred"}
		}

		DescribeTable("per term list",
			func(c listCase, unchanged bool) {
				doTest(testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						setup(ctx)
						oldAffinity, newAffinity := &vmopv1.AffinitySpec{}, &vmopv1.AffinitySpec{}
						if unchanged {
							// The list keeps an invalid value, and an unrelated list changes.
							setList(c, oldAffinity, []vmopv1.VMAffinityTerm{badValueTerm})
							setList(c, newAffinity, []vmopv1.VMAffinityTerm{badValueTerm})
							setList(other(c), newAffinity, []vmopv1.VMAffinityTerm{goodTerm})
						} else {
							setList(c, oldAffinity, []vmopv1.VMAffinityTerm{goodTerm})
							setList(c, newAffinity, []vmopv1.VMAffinityTerm{badValueTerm})
						}
						ctx.oldVM.Spec.Affinity = oldAffinity
						ctx.vm.Spec.Affinity = newAffinity
					},
					expectAllowed: unchanged,
					validate: func(response admission.Response) {
						if !unchanged {
							Expect(string(response.Result.Reason)).To(ContainSubstring("my db!"))
						}
					},
				})
			},
			Entry("affinity requiredPreferred unchanged is skipped", listCase{false, "requiredPreferred"}, true),
			Entry("affinity preferred unchanged is skipped", listCase{false, "preferred"}, true),
			Entry("affinity requiredRequired unchanged is skipped", listCase{false, "requiredRequired"}, true),
			Entry("anti-affinity requiredPreferred unchanged is skipped", listCase{true, "requiredPreferred"}, true),
			Entry("anti-affinity preferred unchanged is skipped", listCase{true, "preferred"}, true),
			Entry("anti-affinity requiredRequired unchanged is skipped", listCase{true, "requiredRequired"}, true),
			Entry("affinity requiredPreferred changed is validated", listCase{false, "requiredPreferred"}, false),
			Entry("affinity preferred changed is validated", listCase{false, "preferred"}, false),
			Entry("affinity requiredRequired changed is validated", listCase{false, "requiredRequired"}, false),
			Entry("anti-affinity requiredPreferred changed is validated", listCase{true, "requiredPreferred"}, false),
			Entry("anti-affinity preferred changed is validated", listCase{true, "preferred"}, false),
			Entry("anti-affinity requiredRequired changed is validated", listCase{true, "requiredRequired"}, false),
		)

		It("allows editing a preferred term when an unchanged required host term is not allowed for the user", func() {
			hostTerm := vmopv1.VMAffinityTerm{
				TopologyKey: corev1.LabelHostname,
				LabelSelector: &metav1.LabelSelector{
					MatchLabels: map[string]string{"app": "nginx"},
				},
			}
			doTest(testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					setup(ctx)
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMAffinityDuringExecution = false
					})
					ctx.IsPrivilegedAccount = false
					ctx.oldVM.Spec.Affinity = &vmopv1.AffinitySpec{VMAntiAffinity: &vmopv1.VMAntiAffinitySpec{
						RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{hostTerm},
					}}
					ctx.vm.Spec.Affinity = &vmopv1.AffinitySpec{VMAntiAffinity: &vmopv1.VMAntiAffinitySpec{
						RequiredDuringSchedulingPreferredDuringExecution:  []vmopv1.VMAffinityTerm{hostTerm},
						PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{goodTerm},
					}}
				},
				expectAllowed: true,
			})
		})
	})
}

func unitTestsValidateUpdateAffinityAuthorization(doTest func(testParams)) {
	type authorizationCase struct {
		authorized     bool
		hardAffinity   bool
		expectAllowed  bool
		expectedReason string
	}

	Context("Mutable affinity authorization", func() {
		DescribeTableSubtree("rule type", func(antiAffinity bool) {
			DescribeTable("namespace permission and feature gate", func(tc authorizationCase) {
				doTest(testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						if tc.authorized {
							createRequiredDuringExecutionPolicy(ctx)
						}
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.TaggingAPI = false
							config.Features.VMHardAffinityDuringExecution = tc.hardAffinity
							config.Features.VMAffinityDuringExecution = true
							config.Features.VMGroups = true
						})

						ctx.vm.Spec.GroupName = dummyGroupName
						ctx.oldVM.Spec.GroupName = dummyGroupName
						metav1.SetMetaDataLabel(&ctx.vm.ObjectMeta, "app", "nginx")
						ctx.vm.Spec.Affinity = testAffinityTerms(antiAffinity, "hard", vmopv1.VMAffinityTerm{
							TopologyKey: corev1.LabelHostname,
							LabelSelector: &metav1.LabelSelector{
								MatchLabels: map[string]string{"app": "nginx"},
							},
						})
					},
					expectAllowed: tc.expectAllowed,
					validate: func(response admission.Response) {
						if tc.expectedReason != "" {
							Expect(string(response.Result.Reason)).To(ContainSubstring(tc.expectedReason))
						}
					},
				})
			},
				Entry("allows an authorized namespace when hard affinity is enabled", authorizationCase{
					authorized:    true,
					hardAffinity:  true,
					expectAllowed: true,
				}),
				Entry("rejects an unauthorized namespace when hard affinity is enabled", authorizationCase{
					hardAffinity:   true,
					expectedReason: "requiredDuringSchedulingRequiredDuringExecution",
				}),
				Entry("rejects an authorized namespace when hard affinity is disabled", authorizationCase{
					authorized:     true,
					expectedReason: "updating Affinity is not allowed",
				}),
				Entry("rejects an unauthorized namespace when hard affinity is disabled", authorizationCase{
					expectedReason: "updating Affinity is not allowed",
				}),
			)
		},
			Entry("affinity", false),
			Entry("anti-affinity", true),
		)
	})
}

func unitTestsValidateUpdateAffinityGate(doTest func(testParams)) {
	type featureCase struct {
		taggingAPI   bool
		hardAffinity bool
	}

	Context("Mutable affinity gate", func() {
		DescribeTableSubtree("feature flags", func(features featureCase) {
			for _, powerState := range []vmopv1.VirtualMachinePowerState{
				vmopv1.VirtualMachinePowerStateOff,
				vmopv1.VirtualMachinePowerStateOn,
			} {
				Context(fmt.Sprintf("VM is powered %s", powerState), func() {
					term := vmopv1.VMAffinityTerm{
						TopologyKey: corev1.LabelHostname,
						LabelSelector: &metav1.LabelSelector{
							MatchLabels: map[string]string{"app": "nginx"},
						},
					}
					preferred := testAffinityTerms(false, "preferred", term)
					required := testAffinityTerms(false, "required", term)

					DescribeTable("affinity changes", func(oldAffinity, newAffinity *vmopv1.AffinitySpec) {
						doTest(testParams{
							setup: func(ctx *unitValidatingWebhookContext) {
								pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
									config.Features.TaggingAPI = features.taggingAPI
									config.Features.VMHardAffinityDuringExecution = features.hardAffinity
									config.Features.VMAffinityDuringExecution = true
									config.Features.VMGroups = true
								})

								ctx.vm.Spec.GroupName = dummyGroupName
								ctx.oldVM.Spec.GroupName = dummyGroupName
								ctx.vm.Spec.PowerState = powerState
								ctx.oldVM.Spec.PowerState = powerState
								ctx.vm.Status.PowerState = powerState
								ctx.oldVM.Status.PowerState = powerState
								metav1.SetMetaDataLabel(&ctx.vm.ObjectMeta, "app", "nginx")
								ctx.vm.Spec.Affinity = newAffinity.DeepCopy()
								ctx.oldVM.Spec.Affinity = oldAffinity.DeepCopy()
							},
							expectAllowed: features.hardAffinity,
						})
					},
						Entry("add affinity", nil, preferred),
						Entry("edit affinity", preferred, required),
						Entry("clear affinity", preferred, nil),
						Entry("replace affinity with an empty spec", preferred, &vmopv1.AffinitySpec{}),
						Entry("replace nil affinity with an empty spec", nil, &vmopv1.AffinitySpec{}),
					)
				})
			}
		},
			Entry("tagging disabled, hard affinity disabled", featureCase{}),
			Entry("tagging disabled, hard affinity enabled", featureCase{
				hardAffinity: true,
			}),
			Entry("tagging enabled, hard affinity disabled", featureCase{
				taggingAPI: true,
			}),
			Entry("tagging enabled, hard affinity enabled", featureCase{
				taggingAPI:   true,
				hardAffinity: true,
			}),
		)
	})

	Context("Required during execution term with no namespace policy", func() {
		var (
			reqTerm = vmopv1.VMAffinityTerm{
				TopologyKey: corev1.LabelHostname,
				LabelSelector: &metav1.LabelSelector{
					MatchLabels: map[string]string{"app": "nginx"},
				},
			}
			prefTerm = func(value string) vmopv1.VMAffinityTerm {
				return vmopv1.VMAffinityTerm{
					TopologyKey: corev1.LabelTopologyZone,
					LabelSelector: &metav1.LabelSelector{
						MatchLabels: map[string]string{"tier": value},
					},
				}
			}
			build = func(req vmopv1.VMAffinityTerm, pref string) *vmopv1.AffinitySpec {
				return &vmopv1.AffinitySpec{
					VMAffinity: &vmopv1.VMAffinitySpec{
						RequiredDuringSchedulingRequiredDuringExecution:   []vmopv1.VMAffinityTerm{req},
						PreferredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{prefTerm(pref)},
					},
				}
			}
			setup = func(newAff, oldAff *vmopv1.AffinitySpec) func(*unitValidatingWebhookContext) {
				return func(ctx *unitValidatingWebhookContext) {
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMHardAffinityDuringExecution = true
						config.Features.VMAffinityDuringExecution = true
						config.Features.VMGroups = true
					})
					ctx.vm.Spec.GroupName = dummyGroupName
					ctx.oldVM.Spec.GroupName = dummyGroupName
					metav1.SetMetaDataLabel(&ctx.vm.ObjectMeta, "app", "nginx")
					metav1.SetMetaDataLabel(&ctx.vm.ObjectMeta, "tier", "a")
					ctx.vm.Spec.Affinity = newAff.DeepCopy()
					ctx.oldVM.Spec.Affinity = oldAff.DeepCopy()
				}
			}
		)

		It("allows editing an unrelated preferred term", func() {
			doTest(testParams{
				setup:         setup(build(reqTerm, "b"), build(reqTerm, "a")),
				expectAllowed: true,
			})
		})

		It("rejects changing the required term", func() {
			changed := reqTerm
			changed.TopologyKey = corev1.LabelTopologyZone
			doTest(testParams{
				setup: setup(build(changed, "a"), build(reqTerm, "a")),
				validate: doValidateWithMsg(
					`spec.affinity.vmAffinity.requiredDuringSchedulingRequiredDuringExecution: Forbidden: requiredDuringSchedulingRequiredDuringExecution requires a RequiredDuringExecutionVMPlacementPolicy in the namespace`),
			})
		})
	})
}

// Validate Update operations.
func unitTestsValidateUpdate() { //nolint:gocyclo
	var (
		ctx *unitValidatingWebhookContext
	)

	validateUpdate := func(args updateArgs, expectedAllowed bool, expectedReason string, expectedErr error) {
		bypassUpgradeCheck(&ctx.Context, ctx.vm, ctx.oldVM)

		setupOldVMForUpdate(ctx, args)
		setupNewVMForUpdate(ctx, args)

		var err error
		ctx.WebhookRequestContext.Obj, err = builder.ToUnstructured(ctx.vm)
		Expect(err).ToNot(HaveOccurred())
		ctx.WebhookRequestContext.OldObj, err = builder.ToUnstructured(ctx.oldVM)
		Expect(err).ToNot(HaveOccurred())

		response := ctx.ValidateUpdate(&ctx.WebhookRequestContext)
		Expect(response.Allowed).To(Equal(expectedAllowed))
		if expectedReason != "" {
			Expect(string(response.Result.Reason)).To(HaveSuffix(expectedReason))
		}
		if expectedErr != nil {
			Expect(response.Result.Message).To(Equal(expectedErr.Error()))
		}
	}

	BeforeEach(func() {
		ctx = newUnitTestContextForValidatingWebhook(true)

		pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
			config.Features.VMSharedDisks = true
			config.BuildVersion = testBuildVersion // Set to match test annotations
		})

		// Set both new and old VMs as already schema-upgraded by adding annotations.
		// The validator checks oldVM to determine if schema upgrade restrictions apply.
		// By setting both, tests can validate update operations without triggering
		// schema upgrade restrictions (unless explicitly testing those scenarios).
		if ctx.vm.Annotations == nil {
			ctx.vm.Annotations = make(map[string]string)
		}
		ctx.vm.Annotations[pkgconst.UpgradedToBuildVersionAnnotationKey] = testBuildVersion
		ctx.vm.Annotations[pkgconst.UpgradedToSchemaVersionAnnotationKey] = vmopv1.GroupVersion.Version
		ctx.vm.Annotations[pkgconst.UpgradedToFeatureVersionAnnotationKey] = vmopv1util.ActivatedFeatureVersion(ctx).String()

		if ctx.oldVM != nil {
			if ctx.oldVM.Annotations == nil {
				ctx.oldVM.Annotations = make(map[string]string)
			}
			ctx.oldVM.Annotations[pkgconst.UpgradedToBuildVersionAnnotationKey] = testBuildVersion
			ctx.oldVM.Annotations[pkgconst.UpgradedToSchemaVersionAnnotationKey] = vmopv1.GroupVersion.Version
			ctx.oldVM.Annotations[pkgconst.UpgradedToFeatureVersionAnnotationKey] = vmopv1util.ActivatedFeatureVersion(ctx).String()
		}
	})

	AfterEach(func() {
		ctx = nil
	})

	msg := "field is immutable"
	volumesPath := field.NewPath("spec", "volumes")
	volPath := field.NewPath("spec", "volumes")
	powerStatePath := field.NewPath("spec", "powerState")
	nextRestartTimePath := field.NewPath("spec", "nextRestartTime")

	DescribeTable("update table", validateUpdate,
		Entry("should allow", updateArgs{}, true, nil, nil),

		Entry("should deny image ref change", updateArgs{changeImageRef: true}, false, msg, nil),
		Entry("should deny image name change", updateArgs{changeImageName: true}, false, msg, nil),
		Entry("should deny instance uuid change", updateArgs{changeInstanceUUID: true, oldInstanceUUID: "uuid"}, false, msg, nil),
		Entry("should deny bios uuid change", updateArgs{changeBiosUUID: true, oldBiosUUID: "uuid"}, false, msg, nil),
		Entry("should deny storageClass change", updateArgs{changeStorageClass: true}, false, msg, nil),
		Entry("should allow update of VM with empty storageClass", updateArgs{emptyStorageClass: true}, true, nil, nil),
		Entry("should deny setting storageClass on VM with empty storageClass", updateArgs{emptyStorageClass: true, changeStorageClass: true}, false, msg, nil),
		Entry("should deny resourcePolicy change", updateArgs{changeResourcePolicy: true}, false, msg, nil),

		Entry("should allow empty instance uuid change", updateArgs{changeInstanceUUID: true}, true, nil, nil),
		Entry("should allow empty bios uuid change", updateArgs{changeBiosUUID: true}, true, nil, nil),
		Entry("should allow initial zone assignment", updateArgs{assignZoneName: true}, true, nil, nil),
		Entry("should deny zone change for non-privileged user", updateArgs{changeZoneName: true}, false,
			field.Invalid(field.NewPath("metadata", "labels").Key(corev1.LabelTopologyZone), builder.DummyZoneName+updateSuffix, "field is immutable").Error(), nil),
		Entry("should allow zone change for privileged user", updateArgs{changeZoneName: true, isServiceUser: true}, true, nil, nil),
		Entry("should allow zone unset for privileged user", updateArgs{changeZoneName: true, isServiceUser: true, unsetZone: true}, true, nil, nil),

		Entry("should deny instance storage volume name change, when user is SSO user", updateArgs{changeInstanceStorageVolume: true}, false,
			field.Forbidden(volumesPath, "adding or modifying instance storage volume claim(s) is not allowed").Error(), nil),
		Entry("should deny adding new instance storage volume, when user is SSO user", updateArgs{withInstanceStorageVolumes: true}, false,
			field.Forbidden(volumesPath, "adding or modifying instance storage volume claim(s) is not allowed").Error(), nil),
		Entry("should allow adding new instance storage volume, when user type is service user", updateArgs{withInstanceStorageVolumes: true, isServiceUser: true}, true, nil, nil),
		Entry("should allow instance storage volume name change, when user type is service user", updateArgs{changeInstanceStorageVolume: true, isServiceUser: true}, true, nil, nil),

		Entry("should allow sysprep", updateArgs{isSysprepTransportUsed: true}, true, nil, nil),

		Entry("should allow updating suspended VM to powered on", updateArgs{oldPowerState: vmopv1.VirtualMachinePowerStateSuspended, newPowerState: vmopv1.VirtualMachinePowerStateOn}, true,
			nil, nil),
		Entry("should allow updating suspended VM to powered off", updateArgs{oldPowerState: vmopv1.VirtualMachinePowerStateSuspended, newPowerState: vmopv1.VirtualMachinePowerStateOff}, true,
			nil, nil),
		Entry("should disallow updating powered off VM to suspended", updateArgs{oldPowerState: vmopv1.VirtualMachinePowerStateOff, newPowerState: vmopv1.VirtualMachinePowerStateSuspended}, false,
			field.Invalid(powerStatePath, vmopv1.VirtualMachinePowerStateSuspended, "cannot suspend a VM that is powered off").Error(), nil),

		Entry("should allow updating VM with non-empty, valid nextRestartTime value", updateArgs{
			nextRestartTime: time.Now().UTC().Format(time.RFC3339Nano)}, true, nil, nil),
		Entry("should allow updating VM with empty nextRestartTime value if existing value is also empty",
			updateArgs{nextRestartTime: ""}, true, nil, nil),
		Entry("should disallow updating VM with empty nextRestartTime value",
			updateArgs{lastRestartTime: time.Now().UTC().Format(time.RFC3339Nano), nextRestartTime: ""}, false,
			field.Invalid(nextRestartTimePath, "", "must be formatted as RFC3339Nano").Error(), nil),
		Entry("should disallow updating VM with non-empty, valid nextRestartTime value if mutation webhooks were running",
			updateArgs{nextRestartTime: "now"}, false,
			field.Invalid(nextRestartTimePath, "now", "mutation webhooks are required to restart VM").Error(), nil),
		Entry("should disallow updating VM with non-empty, invalid nextRestartTime value ",
			updateArgs{nextRestartTime: "hello"}, false,
			field.Invalid(nextRestartTimePath, "hello", "must be formatted as RFC3339Nano").Error(), nil),
		Entry("should allow updating VM with non-empty, valid apply power state change time annotation",
			updateArgs{applyPowerStateChangeTime: time.Now().UTC().Format(time.RFC3339Nano), isServiceUser: true}, true, nil, nil),
		Entry("should disallow updating VM with non-empty, invalid apply power state change time annotation",
			updateArgs{applyPowerStateChangeTime: "hello"}, false,
			field.Invalid(field.NewPath("metadata").Child("annotations").Key(pkgconst.ApplyPowerStateTimeAnnotation), "hello", "must be formatted as RFC3339Nano").Error(), nil),
	)

	doTest := func(args testParams) {

		GinkgoHelper()

		args.setup(ctx)

		// Set controllerBusNumber on volumes after setup to simulate mutation webhook
		if !args.skipSetControllerForPVC {
			setControllerForPVC(ctx.vm)
			if ctx.oldVM != nil {
				setControllerForPVC(ctx.oldVM)
			}
		}

		if !args.skipBypassUpgradeCheck {
			bypassUpgradeCheck(&ctx.Context, ctx.vm, ctx.oldVM)
		}

		var err error
		ctx.WebhookRequestContext.Obj, err = builder.ToUnstructured(ctx.vm)
		Expect(err).ToNot(HaveOccurred())
		ctx.WebhookRequestContext.OldObj, err = builder.ToUnstructured(ctx.oldVM)
		Expect(err).ToNot(HaveOccurred())

		response := ctx.ValidateUpdate(&ctx.WebhookRequestContext)
		Expect(response.Allowed).To(Equal(args.expectAllowed), response.Result.Message)

		if args.validate != nil {
			args.validate(response)
		}
	}

	affinityValidationCases(doTest)

	// setupVACUpdate enables the VAC features and gives the VM and its old
	// copy the same StorageClass, which is immutable.
	setupVACUpdate := func(ctx *unitValidatingWebhookContext) {
		pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
			config.Features.PodVMOnStretchedSupervisor = true
			config.Features.StoragePolicyMutability = true
		})
		ctx.oldVM.Spec.StorageClass = builder.DummyStorageClassName
		ctx.vm.Spec.StorageClass = builder.DummyStorageClassName
	}

	const (
		vacA = "vac-a"
		vacB = "vac-b"
	)

	// setupVACChange creates VACs A and B, each with its own policy ID, and
	// changes the VM from A to B.
	setupVACChange := func(ctx *unitValidatingWebhookContext) {
		for _, name := range []string{vacA, vacB} {
			volumeAttributesClass := builder.DummyVolumeAttributesClassWithID("id-from-" + name)
			volumeAttributesClass.Name = name
			Expect(ctx.Client.Create(ctx, volumeAttributesClass)).To(Succeed())
		}

		ctx.oldVM.Spec.VolumeAttributesClassName = vacA
		ctx.vm.Spec.VolumeAttributesClassName = vacB
	}

	DescribeTable(
		"spec.volumeAttributesClassName update",
		doTest,

		Entry("should deny setting a VAC that does not exist",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					setupVACUpdate(ctx)
					ctx.vm.Spec.VolumeAttributesClassName = builder.DummyVolumeAttributesClassName
				},
				validate: doValidateWithMsg(
					`spec.volumeAttributesClassName: Invalid value: "dummy-vac": volumeattributesclasses.storage.k8s.io "dummy-vac" not found`),
			},
		),
		Entry("should deny setting a VAC whose policy is not associated with the namespace",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					setupVACUpdate(ctx)

					volumeAttributesClass := builder.DummyVolumeAttributesClassWithID("id-from-vac")
					Expect(ctx.Client.Create(ctx, volumeAttributesClass)).To(Succeed())
					ctx.vm.Spec.VolumeAttributesClassName = volumeAttributesClass.Name
				},
				validate: doValidateWithMsg(
					`spec.volumeAttributesClassName: Invalid value: "dummy-vac": Storage policy is not associated with the namespace dummy-vm-namespace-for-webhook-validation by object dummy-vac`),
			},
		),
		Entry("should allow setting a VAC whose policy is associated with the namespace",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					setupVACUpdate(ctx)

					volumeAttributesClass := builder.DummyVolumeAttributesClassWithID("id-from-vac")
					Expect(ctx.Client.Create(ctx, volumeAttributesClass)).To(Succeed())
					ctx.vm.Spec.VolumeAttributesClassName = volumeAttributesClass.Name

					storagePolicyQuota := builder.DummyStoragePolicyQuota(
						volumeAttributesClass.Name+"-storagepolicyquota", ctx.vm.Namespace, "id-from-vac")
					Expect(ctx.Client.Create(ctx, storagePolicyQuota)).To(Succeed())
				},
				expectAllowed: true,
			},
		),
		Entry("should not re-validate a VAC that did not change",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					setupVACUpdate(ctx)
					ctx.oldVM.Spec.VolumeAttributesClassName = builder.DummyVolumeAttributesClassName
					ctx.vm.Spec.VolumeAttributesClassName = builder.DummyVolumeAttributesClassName
				},
				expectAllowed: true,
			},
		),
		Entry("should allow changing a VAC to one whose policy is associated with the namespace",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					setupVACUpdate(ctx)
					setupVACChange(ctx)

					// Only the new VAC's policy is associated with the
					// namespace, proving the old VAC is not what is checked.
					storagePolicyQuota := builder.DummyStoragePolicyQuota(
						vacB+"-storagepolicyquota", ctx.vm.Namespace, "id-from-vac-b")
					Expect(ctx.Client.Create(ctx, storagePolicyQuota)).To(Succeed())
				},
				expectAllowed: true,
			},
		),
		Entry("should deny changing a VAC to one whose policy is not associated with the namespace",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					setupVACUpdate(ctx)
					setupVACChange(ctx)

					// Only the old VAC's policy is associated with the
					// namespace, proving the new VAC is what is checked.
					storagePolicyQuota := builder.DummyStoragePolicyQuota(
						vacA+"-storagepolicyquota", ctx.vm.Namespace, "id-from-vac-a")
					Expect(ctx.Client.Create(ctx, storagePolicyQuota)).To(Succeed())
				},
				validate: doValidateWithMsg(
					`spec.volumeAttributesClassName: Invalid value: "vac-b": Storage policy is not associated with the namespace dummy-vm-namespace-for-webhook-validation by object vac-b`),
			},
		),
		Entry("should deny changing a VAC to one that does not exist",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					setupVACUpdate(ctx)
					setupVACChange(ctx)
					Expect(ctx.Client.Delete(ctx, &storagev1.VolumeAttributesClass{
						ObjectMeta: metav1.ObjectMeta{Name: vacB},
					})).To(Succeed())
				},
				validate: doValidateWithMsg(
					`spec.volumeAttributesClassName: Invalid value: "vac-b": volumeattributesclasses.storage.k8s.io "vac-b" not found`),
			},
		),
		Entry("should deny setting a VAC when the StoragePolicyMutability feature is disabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					setupVACUpdate(ctx)
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.StoragePolicyMutability = false
					})

					volumeAttributesClass := builder.DummyVolumeAttributesClassWithID("id-from-vac")
					Expect(ctx.Client.Create(ctx, volumeAttributesClass)).To(Succeed())
					ctx.vm.Spec.VolumeAttributesClassName = volumeAttributesClass.Name

					storagePolicyQuota := builder.DummyStoragePolicyQuota(
						volumeAttributesClass.Name+"-storagepolicyquota", ctx.vm.Namespace, "id-from-vac")
					Expect(ctx.Client.Create(ctx, storagePolicyQuota)).To(Succeed())
				},
				validate: doValidateWithMsg(
					`spec.volumeAttributesClassName: Invalid value: "dummy-vac": VolumeAttributesClass "dummy-vac" object is specified but capability is not enabled`),
			},
		),
		Entry("should deny changing a VAC when the StoragePolicyMutability feature is disabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					setupVACUpdate(ctx)
					setupVACChange(ctx)
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.StoragePolicyMutability = false
					})
				},
				validate: doValidateWithMsg(
					`spec.volumeAttributesClassName: Invalid value: "vac-b": VolumeAttributesClass "vac-b" object is specified but capability is not enabled`),
			},
		),
		Entry("should allow leaving a VAC unchanged when the StoragePolicyMutability feature is disabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					setupVACUpdate(ctx)
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.StoragePolicyMutability = false
					})
					ctx.oldVM.Spec.VolumeAttributesClassName = builder.DummyVolumeAttributesClassName
					ctx.vm.Spec.VolumeAttributesClassName = builder.DummyVolumeAttributesClassName
				},
				expectAllowed: true,
			},
		),
		Entry("should deny removing a VAC once it is set",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					setupVACUpdate(ctx)
					ctx.oldVM.Spec.VolumeAttributesClassName = builder.DummyVolumeAttributesClassName
					ctx.vm.Spec.VolumeAttributesClassName = ""
				},
				validate: doValidateWithMsg(
					`spec.volumeAttributesClassName: Forbidden: removing the volume attributes class is not allowed once it is set`),
			},
		),
		Entry("should deny removing a VAC once it is set for a privileged user",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					setupVACUpdate(ctx)
					ctx.IsPrivilegedAccount = true
					ctx.oldVM.Spec.VolumeAttributesClassName = builder.DummyVolumeAttributesClassName
					ctx.vm.Spec.VolumeAttributesClassName = ""
				},
				validate: doValidateWithMsg(
					`spec.volumeAttributesClassName: Forbidden: removing the volume attributes class is not allowed once it is set`),
			},
		),
		Entry("should deny removing a VAC when the StoragePolicyMutability feature is disabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					setupVACUpdate(ctx)
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.StoragePolicyMutability = false
					})
					ctx.oldVM.Spec.VolumeAttributesClassName = builder.DummyVolumeAttributesClassName
					ctx.vm.Spec.VolumeAttributesClassName = ""
				},
				validate: doValidateWithMsg(
					`spec.volumeAttributesClassName: Forbidden: removing the volume attributes class is not allowed once it is set`),
			},
		),
	)
	Context("Multi-volume external validation", func() {
		const (
			rwoPhysicalMsg = `Controller with sharing mode Physical is not allowed for ReadWriteOnce volume`
			wsfcModeMsg    = `Controller sharing mode must be Physical for a MicrosoftWSFC volume`
		)

		// expectVolumeErrs asserts that the response reports exactly the
		// provided volume errors. Every PVC is ReadWriteOnce behind a
		// Physical-sharing controller, so each disk whose external state is
		// revalidated adds an error, and the errors identify which disks were
		// revalidated.
		expectVolumeErrs := func(msgs ...string) func(admission.Response) {
			return func(response admission.Response) {
				reasons := string(response.Result.Reason)
				for _, m := range msgs {
					ExpectWithOffset(1, reasons).To(ContainSubstring(m))
				}
				ExpectWithOffset(1, strings.Count(reasons, "spec.volumes[")).To(
					Equal(len(msgs)), reasons)
			}
		}

		// moveVolume assigns the volume to the specified controller in both the
		// old and new VM, so the volume itself is unchanged by the update.
		moveVolume := func(
			ctx *unitValidatingWebhookContext,
			index int,
			controllerType vmopv1.VirtualControllerType,
			busNumber int32) {

			for _, vm := range []*vmopv1.VirtualMachine{ctx.vm, ctx.oldVM} {
				vm.Spec.Volumes[index].ControllerType = controllerType
				vm.Spec.Volumes[index].ControllerBusNumber = ptr.To(busNumber)
			}
		}

		BeforeEach(func() {
			annotations := ctx.vm.Annotations
			ctx.vm = builder.DummyBasicVirtualMachine("multi-volume-vm", dummyNamespaceName)
			ctx.vm.Annotations = annotations
			ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
			ctx.vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
				IDEControllers: []vmopv1.IDEControllerSpec{
					{
						BusNumber: 0,
					},
					{
						BusNumber: 1,
					},
				},
				SCSIControllers: []vmopv1.SCSIControllerSpec{
					{
						BusNumber:   0,
						Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
						SharingMode: vmopv1.VirtualControllerSharingModePhysical,
					},
					{
						BusNumber:   1,
						Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
						SharingMode: vmopv1.VirtualControllerSharingModePhysical,
					},
				},
			}
			for i := range 3 {
				name := fmt.Sprintf("disk-%d", i)
				// External state is incompatible with the existing shared
				// controller.
				Expect(ctx.Client.Create(ctx, &corev1.PersistentVolumeClaim{
					ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ctx.vm.Namespace},
					Spec: corev1.PersistentVolumeClaimSpec{
						AccessModes: []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
					},
				})).To(Succeed())
				if i < 2 {
					ctx.vm.Spec.Volumes = append(ctx.vm.Spec.Volumes, vmopv1.VirtualMachineVolume{
						Name:                name,
						ApplicationType:     vmopv1.VolumeApplicationTypeMicrosoftWSFC,
						DiskMode:            vmopv1.VolumeDiskModeIndependentPersistent,
						ControllerType:      vmopv1.VirtualControllerTypeSCSI,
						ControllerBusNumber: ptr.To(int32(i)),
						UnitNumber:          ptr.To(int32(0)),
						Removable:           ptr.To(true),
						VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
							PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
								PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{ClaimName: name},
							},
						},
					})
				}
			}
			ctx.oldVM = ctx.vm.DeepCopy()
		})

		DescribeTable("update", func(args testParams) {
			// Preserve the fixture's controller assignments and upgrade annotations.
			args.skipSetControllerForPVC = true
			args.skipBypassUpgradeCheck = true
			doTest(args)
		},
			Entry("should skip external checks for all unchanged disks",
				testParams{
					setup:         func(*unitValidatingWebhookContext) {},
					expectAllowed: true,
				},
			),
			Entry("should revalidate every disk after a controller-only change",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Hardware.SCSIControllers[1].Type = vmopv1.SCSIControllerTypeLsiLogicSAS
					},
					validate: expectVolumeErrs(
						`spec.volumes[0].controllerBusNumber: Invalid value: "SCSI:0": `+rwoPhysicalMsg,
						`spec.volumes[1].controllerBusNumber: Invalid value: "SCSI:1": `+rwoPhysicalMsg,
					),
				},
			),
			Entry("should revalidate only the changed disk",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Volumes[1].PersistentVolumeClaim.ClaimName = "disk-2"
					},
					validate: expectVolumeErrs(
						`spec.volumes[1].controllerBusNumber: Invalid value: "SCSI:1": ` + rwoPhysicalMsg,
					),
				},
			),
			Entry("should validate a new disk with unchanged hardware",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						vol := ctx.vm.Spec.Volumes[1].DeepCopy()
						vol.Name = "disk-2"
						vol.PersistentVolumeClaim.ClaimName = "disk-2"
						vol.UnitNumber = ptr.To(int32(1))
						ctx.vm.Spec.Volumes = append(ctx.vm.Spec.Volumes, *vol)
					},
					validate: expectVolumeErrs(
						`spec.volumes[2].controllerBusNumber: Invalid value: "SCSI:1": ` + rwoPhysicalMsg,
					),
				},
			),
			Entry("should look up each disk's own SCSI controller",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						for _, vm := range []*vmopv1.VirtualMachine{ctx.vm, ctx.oldVM} {
							vm.Spec.Hardware.SCSIControllers[1].SharingMode = vmopv1.VirtualControllerSharingModeNone
						}
					},
					validate: expectVolumeErrs(
						`spec.volumes[1].applicationType: Invalid value: "MicrosoftWSFC": ` + wsfcModeMsg,
					),
				},
			),
			Entry("should look up each disk's controller by type",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						for _, vm := range []*vmopv1.VirtualMachine{ctx.vm, ctx.oldVM} {
							// NVME:0 and SATA:0 share bus number 0 with the
							// Physical-sharing SCSI:0 controller, but they do
							// not share their disks.
							vm.Spec.Hardware.NVMEControllers = []vmopv1.NVMEControllerSpec{
								{
									BusNumber:   0,
									SharingMode: vmopv1.VirtualControllerSharingModeNone,
								},
							}
							vm.Spec.Hardware.SATAControllers = []vmopv1.SATAControllerSpec{
								{
									BusNumber: 0,
								},
							}
						}
						moveVolume(ctx, 0, vmopv1.VirtualControllerTypeNVME, 0)
						moveVolume(ctx, 1, vmopv1.VirtualControllerTypeSATA, 0)
					},
					validate: expectVolumeErrs(
						`spec.volumes[0].applicationType: Invalid value: "MicrosoftWSFC": `+wsfcModeMsg,
						`spec.volumes[1].applicationType: Invalid value: "MicrosoftWSFC": `+wsfcModeMsg,
					),
				},
			),
			Entry("should look up the new VM's controllers after a hardware change",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						// Only the old VM's SCSI:1 controller is shared, so
						// both the WSFC and the access-mode checks must use
						// the new VM's controllers.
						ctx.oldVM.Spec.Hardware.SCSIControllers[1].SharingMode = vmopv1.VirtualControllerSharingModePhysical
						ctx.vm.Spec.Hardware.SCSIControllers[1].SharingMode = vmopv1.VirtualControllerSharingModeNone
					},
					validate: expectVolumeErrs(
						`spec.volumes[0].controllerBusNumber: Invalid value: "SCSI:0": `+rwoPhysicalMsg,
						`spec.volumes[1].applicationType: Invalid value: "MicrosoftWSFC": `+wsfcModeMsg,
					),
				},
			),
			Entry("should allow removing a removable disk without revalidating the remaining disk",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Volumes = ctx.vm.Spec.Volumes[:1]
					},
					expectAllowed: true,
				},
			),
			Entry("should preserve the VM Operator account exemption",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsVMOperatorAccount = true
						ctx.vm.Spec.Volumes[1].PersistentVolumeClaim.ClaimName = "disk-2"
					},
					expectAllowed: true,
				},
			),
			Entry("should preserve the schema-upgrade exemption",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						delete(ctx.oldVM.Annotations, pkgconst.UpgradedToBuildVersionAnnotationKey)
						delete(ctx.vm.Annotations, pkgconst.UpgradedToBuildVersionAnnotationKey)
						// Without the exemption, this change would be
						// revalidated and rejected.
						ctx.vm.Spec.Volumes[1].PersistentVolumeClaim.ClaimName = "disk-2"
					},
					expectAllowed: true,
				},
			),
			Entry("should preserve disabled shared-disk feature gates",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMSharedDisks = false
							config.Features.AllDisksArePVCs = false
						})
						ctx.vm.Spec.Volumes[1].PersistentVolumeClaim.ClaimName = "disk-2"
					},
					expectAllowed: true,
				},
			),
		)
	})

	DescribeTable(
		"spec.class and spec.className update",
		doTest,

		Entry("should deny className change when resize features are disabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.oldVM.Spec.ClassName = oldVMClass
					ctx.vm.Spec.ClassName = newVMClass
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMResizeCPUMemory = false
					})
				},
				validate: doValidateWithMsg(
					field.Invalid(field.NewPath("spec", "className"), newVMClass, apivalidation.FieldImmutableErrorMsg).Error(),
				),
			},
		),
		Entry("should allow className change when VMResizeCPUMemory feature is enabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.oldVM.Spec.ClassName = oldVMClass
					ctx.vm.Spec.ClassName = newVMClass
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMResizeCPUMemory = true
						config.Features.ImmutableClasses = false
					})
				},
				expectAllowed: true,
			},
		),
		Entry("should require className when changing to empty for unprivileged user with VMImportNewNet disabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.oldVM.Spec.ClassName = oldVMClass
					ctx.vm.Spec.ClassName = ""
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMResizeCPUMemory = true
						config.Features.VMImportNewNet = false
						config.Features.ImmutableClasses = false
					})
				},
				validate: doValidateWithMsg(
					field.Required(field.NewPath("spec", "className"), "").Error(),
				),
			},
		),
		Entry("should allow changing to empty className for privileged user with VMImportNewNet enabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.oldVM.Spec.ClassName = oldVMClass
					ctx.vm.Spec.ClassName = ""
					ctx.IsPrivilegedAccount = true
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMResizeCPUMemory = true
						config.Features.VMImportNewNet = true
						config.Features.ImmutableClasses = false
					})
				},
				expectAllowed: true,
			},
		),
		Entry("should return error if class instance does not exist",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.oldVM.Spec.ClassName = oldVMClass
					ctx.vm.Spec.ClassName = newVMClass
					ctx.vm.Spec.Class = &common.LocalObjectRef{
						Name: "new-class-instance",
					}
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMResizeCPUMemory = true
						config.Features.ImmutableClasses = true
					})
				},
				validate: doValidateWithMsg(
					field.Invalid(field.NewPath("spec", "class").Child("name"), "new-class-instance", invalidClassInstanceReference).Error(),
				),
			},
		),

		Entry("should error out if instance is not active",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.oldVM.Spec.ClassName = oldVMClass
					ctx.vm.Spec.ClassName = newVMClass
					ctx.vm.Spec.Class = &common.LocalObjectRef{Name: "new-class-instance"}
					createVMClass(ctx)
					createInactiveClassInstance(ctx, "new-class-instance")
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMResizeCPUMemory = true
						config.Features.ImmutableClasses = true
					})
				},
				validate: doValidateWithMsg(
					field.Invalid(field.NewPath("spec", "class").Child("name"), "new-class-instance", invalidClassInstanceReferenceNotActive).Error(),
				),
			},
		),

		Entry("should return error if instance points to a different class than spec.className",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.oldVM.Spec.ClassName = oldVMClass
					ctx.vm.Spec.ClassName = newVMClass
					ctx.vm.Spec.Class = &common.LocalObjectRef{Name: "new-class-instance"}
					createVMClass(ctx)
					createActiveClassInstanceWithWrongOwner(ctx, "new-class-instance", "random-vm-class")
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMResizeCPUMemory = true
						config.Features.ImmutableClasses = true
					})
				},
				validate: doValidateWithMsg(
					field.Invalid(field.NewPath("spec", "class").Child("name"), "new-class-instance", invalidClassInstanceReferenceOwnerMismatch).Error(),
				),
			},
		),
		Entry("should succeed if instance is valid, and is active",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.oldVM.Spec.ClassName = oldVMClass
					ctx.vm.Spec.ClassName = newVMClass
					ctx.vm.Spec.Class = &common.LocalObjectRef{Name: "new-class-instance"}
					createVMClass(ctx)
					createActiveClassInstance(ctx, "new-class-instance", newVMClass)
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMResizeCPUMemory = true
						config.Features.ImmutableClasses = true
					})
				},
				expectAllowed: true,
			},
		),
	)

	Context("Annotations", func() {
		annotationPath := field.NewPath("metadata", "annotations")

		DescribeTable("update of the backup version annotation",
			func(oldVal, newVal *string, privileged bool, expectAllowed bool) {
				var validate func(admission.Response)
				if !expectAllowed {
					validate = doValidateWithMsg(
						`metadata.annotations[vmoperator.vmware.com/backup-version]: Forbidden: modifying this annotation is not allowed for non-admin users`)
				}
				doTest(testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = privileged
						if oldVal != nil {
							ctx.oldVM.Annotations[vmopv1.VirtualMachineBackupVersionAnnotation] = *oldVal
						}
						if newVal != nil {
							ctx.vm.Annotations[vmopv1.VirtualMachineBackupVersionAnnotation] = *newVal
						}
					},
					validate:      validate,
					expectAllowed: expectAllowed,
				})
			},
			Entry("should allow changing it by service user", ptr.To(dummyBackupVersionVal), ptr.To(dummyNewBackupVersionVal), true, true),
			Entry("should allow adding it by service user", nil, ptr.To(dummyBackupVersionVal), true, true),
			Entry("should allow setting it while empty by service user", ptr.To(""), ptr.To(dummyBackupVersionVal), true, true),
			Entry("should allow removing it by service user", ptr.To(dummyBackupVersionVal), nil, true, true),
			Entry("should allow clearing it by service user", ptr.To(dummyBackupVersionVal), ptr.To(""), true, true),
			Entry("should allow adding it with an empty value by service user", nil, ptr.To(""), true, true),
			Entry("should allow removing it while empty by service user", ptr.To(""), nil, true, true),
			Entry("should allow keeping it by SSO user", ptr.To(dummyBackupVersionVal), ptr.To(dummyBackupVersionVal), false, true),
			Entry("should allow keeping it while empty by SSO user", ptr.To(""), ptr.To(""), false, true),
			Entry("should disallow changing it by SSO user", ptr.To(dummyBackupVersionVal), ptr.To(dummyNewBackupVersionVal), false, false),
			Entry("should disallow removing it by SSO user", ptr.To(dummyBackupVersionVal), nil, false, false),
			Entry("should disallow clearing it by SSO user", ptr.To(dummyBackupVersionVal), ptr.To(""), false, false),
			Entry("should disallow adding it by SSO user", nil, ptr.To(dummyBackupVersionVal), false, false),
			Entry("should disallow adding it with an empty value by SSO user", nil, ptr.To(""), false, false),
			Entry("should disallow removing it while empty by SSO user", ptr.To(""), nil, false, false),
			Entry("should disallow setting it while empty by SSO user", ptr.To(""), ptr.To(dummyBackupVersionVal), false, false),
		)

		DescribeTable("update", doTest,
			Entry("should disallow updating admin-only annotations by SSO user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						bypassUpgradeCheck(&ctx.Context, ctx.vm, ctx.oldVM)

						setAdminAnnotations(ctx.oldVM, "")
						ctx.oldVM.Annotations[pkgconst.CreatedAtBuildVersionAnnotationKey] = dummyCreatedAtBuildVersionVal
						ctx.oldVM.Annotations[pkgconst.CreatedAtSchemaVersionAnnotationKey] = dummyCreatedAtSchemaVersionVal

						setAdminAnnotations(ctx.vm, updateSuffix)
						ctx.vm.Annotations[pkgconst.CreatedAtBuildVersionAnnotationKey] = dummyCreatedAtBuildVersionVal + updateSuffix
						ctx.vm.Annotations[pkgconst.CreatedAtSchemaVersionAnnotationKey] = dummyCreatedAtSchemaVersionVal + updateSuffix
					},
					validate: doValidateWithMsg(
						field.Forbidden(annotationPath.Key(vmopv1.InstanceIDAnnotation), "modifying this annotation is not allowed for non-admin users").Error(),
						field.Forbidden(annotationPath.Key(vmopv1.FirstBootDoneAnnotation), "modifying this annotation is not allowed for non-admin users").Error(),
						field.Forbidden(annotationPath.Key(pkgconst.CreatedAtBuildVersionAnnotationKey), "modifying this annotation is not allowed for non-admin users").Error(),
						field.Forbidden(annotationPath.Key(pkgconst.CreatedAtSchemaVersionAnnotationKey), "modifying this annotation is not allowed for non-admin users").Error(),
						field.Forbidden(annotationPath.Key(vmopv1.RestoredVMAnnotation), "modifying this annotation is not allowed for non-admin users").Error(),
						field.Forbidden(annotationPath.Key(vmopv1.ImportedVMAnnotation), "modifying this annotation is not allowed for non-admin users").Error(),
						field.Forbidden(annotationPath.Key(vmopv1.FailedOverVMAnnotation), "modifying this annotation is not allowed for non-admin users").Error(),
						field.Forbidden(annotationPath.Key(anno2extraconfig.ManagementProxyAllowListAnnotation), "modifying this annotation is not allowed for non-admin users").Error(),
						field.Forbidden(annotationPath.Key(anno2extraconfig.ManagementProxyWatermarkAnnotation), "modifying this annotation is not allowed for non-admin users").Error(),
						field.Forbidden(annotationPath.Key(vmopv1.VirtualMachineBackupVersionAnnotation), "modifying this annotation is not allowed for non-admin users").Error(),
					),
				},
			),
			Entry("should disallow removing admin-only annotations by SSO user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						setAdminAnnotations(ctx.oldVM, "")
						ctx.oldVM.Annotations[pkgconst.CreatedAtBuildVersionAnnotationKey] = dummyCreatedAtBuildVersionVal
						ctx.oldVM.Annotations[pkgconst.CreatedAtSchemaVersionAnnotationKey] = dummyCreatedAtSchemaVersionVal
					},
					validate: doValidateWithMsg(
						field.Forbidden(annotationPath.Key(vmopv1.InstanceIDAnnotation), "modifying this annotation is not allowed for non-admin users").Error(),
						field.Forbidden(annotationPath.Key(vmopv1.FirstBootDoneAnnotation), "modifying this annotation is not allowed for non-admin users").Error(),
						field.Forbidden(annotationPath.Key(pkgconst.CreatedAtBuildVersionAnnotationKey), "modifying this annotation is not allowed for non-admin users").Error(),
						field.Forbidden(annotationPath.Key(pkgconst.CreatedAtSchemaVersionAnnotationKey), "modifying this annotation is not allowed for non-admin users").Error(),
						field.Forbidden(annotationPath.Key(vmopv1.RestoredVMAnnotation), "modifying this annotation is not allowed for non-admin users").Error(),
						field.Forbidden(annotationPath.Key(vmopv1.ImportedVMAnnotation), "modifying this annotation is not allowed for non-admin users").Error(),
						field.Forbidden(annotationPath.Key(vmopv1.FailedOverVMAnnotation), "modifying this annotation is not allowed for non-admin users").Error(),
						field.Forbidden(annotationPath.Key(anno2extraconfig.ManagementProxyAllowListAnnotation), "modifying this annotation is not allowed for non-admin users").Error(),
						field.Forbidden(annotationPath.Key(anno2extraconfig.ManagementProxyWatermarkAnnotation), "modifying this annotation is not allowed for non-admin users").Error(),
						field.Forbidden(annotationPath.Key(vmopv1.VirtualMachineBackupVersionAnnotation), "modifying this annotation is not allowed for non-admin users").Error(),
					),
				},
			),
			Entry("should allow updating admin-only annotations by service user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = true

						setAdminAnnotations(ctx.oldVM, "")
						ctx.oldVM.Annotations[pkgconst.CreatedAtBuildVersionAnnotationKey] = dummyCreatedAtBuildVersionVal
						ctx.oldVM.Annotations[pkgconst.CreatedAtSchemaVersionAnnotationKey] = dummyCreatedAtSchemaVersionVal

						setAdminAnnotations(ctx.vm, updateSuffix)
						ctx.vm.Annotations[pkgconst.CreatedAtBuildVersionAnnotationKey] = dummyCreatedAtBuildVersionVal + updateSuffix
						ctx.vm.Annotations[pkgconst.CreatedAtSchemaVersionAnnotationKey] = dummyCreatedAtSchemaVersionVal + updateSuffix
					},
					expectAllowed: true,
				},
			),
			Entry("should allow removing admin-only annotations by service user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = true

						setAdminAnnotations(ctx.oldVM, "")
						ctx.oldVM.Annotations[pkgconst.CreatedAtBuildVersionAnnotationKey] = dummyCreatedAtBuildVersionVal
						ctx.oldVM.Annotations[pkgconst.CreatedAtSchemaVersionAnnotationKey] = dummyCreatedAtSchemaVersionVal
						ctx.oldVM.Annotations[pkgconst.ClusterModuleNameAnnotationKey] = dummyClusterModuleAnnVal
					},
					expectAllowed: true,
				},
			),
			Entry("should allow updating admin-only annotations by privileged user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						privilegedUsersEnvList := "  , foo ,bar , test,  "
						privilegedUser := "bar"

						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.PrivilegedUsers = privilegedUsersEnvList
						})

						ctx.UserInfo.Username = privilegedUser
						ctx.IsPrivilegedAccount = pkgbuilder.IsPrivilegedAccount(ctx.WebhookContext, ctx.UserInfo)

						setAdminAnnotations(ctx.oldVM, "")
						ctx.oldVM.Annotations[pkgconst.CreatedAtBuildVersionAnnotationKey] = dummyCreatedAtBuildVersionVal
						ctx.oldVM.Annotations[pkgconst.CreatedAtSchemaVersionAnnotationKey] = dummyCreatedAtSchemaVersionVal

						setAdminAnnotations(ctx.vm, updateSuffix)
						ctx.vm.Annotations[pkgconst.CreatedAtBuildVersionAnnotationKey] = dummyCreatedAtBuildVersionVal + updateSuffix
						ctx.vm.Annotations[pkgconst.CreatedAtSchemaVersionAnnotationKey] = dummyCreatedAtSchemaVersionVal + updateSuffix
					},
					expectAllowed: true,
				},
			),
			Entry("should allow removing admin-only annotations by privileged user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						privilegedUsersEnvList := "  , foo ,bar , test,  "
						privilegedUser := "bar"

						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.PrivilegedUsers = privilegedUsersEnvList
						})

						ctx.UserInfo.Username = privilegedUser
						ctx.IsPrivilegedAccount = pkgbuilder.IsPrivilegedAccount(ctx.WebhookContext, ctx.UserInfo)

						setAdminAnnotations(ctx.oldVM, "")
						ctx.oldVM.Annotations[pkgconst.CreatedAtBuildVersionAnnotationKey] = dummyCreatedAtBuildVersionVal
						ctx.oldVM.Annotations[pkgconst.CreatedAtSchemaVersionAnnotationKey] = dummyCreatedAtSchemaVersionVal
					},
					expectAllowed: true,
				},
			),
			Entry("should disallow changing cluster module annotation by SSO user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Annotations[pkgconst.ClusterModuleNameAnnotationKey] = dummyClusterModuleAnnVal
						ctx.vm.Spec.Reserved = &vmopv1.VirtualMachineReservedSpec{ResourcePolicyName: "resource-policy"}
						ctx.oldVM.Annotations[pkgconst.ClusterModuleNameAnnotationKey] = dummyClusterModuleAnnVal + updateSuffix
						ctx.oldVM.Spec.Reserved = ctx.vm.Spec.Reserved
					},
					validate: doValidateWithMsg(
						`metadata.annotations[vsphere-cluster-module-group]: Forbidden: modifying this annotation is not allowed for non-admin users`),
				},
			),
		)

		DescribeTable("update of a create marker that has an empty value",
			func(key string, inOld, inNew, privileged bool) {
				expectAllowed := privileged || inOld == inNew
				var validate func(admission.Response)
				if !expectAllowed {
					validate = doValidateWithMsg(
						field.Forbidden(annotationPath.Key(key), "modifying this annotation is not allowed for non-admin users").Error())
				}
				doTest(testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = privileged
						if inOld {
							ctx.oldVM.Annotations[key] = ""
						}
						if inNew {
							ctx.vm.Annotations[key] = ""
						}
					},
					validate:      validate,
					expectAllowed: expectAllowed,
				})
			},
			Entry("should disallow adding restored VM annotation by SSO user", vmopv1.RestoredVMAnnotation, false, true, false),
			Entry("should disallow adding failed over VM annotation by SSO user", vmopv1.FailedOverVMAnnotation, false, true, false),
			Entry("should disallow adding imported VM annotation by SSO user", vmopv1.ImportedVMAnnotation, false, true, false),
			Entry("should disallow removing restored VM annotation by SSO user", vmopv1.RestoredVMAnnotation, true, false, false),
			Entry("should disallow removing failed over VM annotation by SSO user", vmopv1.FailedOverVMAnnotation, true, false, false),
			Entry("should disallow removing imported VM annotation by SSO user", vmopv1.ImportedVMAnnotation, true, false, false),
			Entry("should allow keeping restored VM annotation by SSO user", vmopv1.RestoredVMAnnotation, true, true, false),
			Entry("should allow keeping failed over VM annotation by SSO user", vmopv1.FailedOverVMAnnotation, true, true, false),
			Entry("should allow keeping imported VM annotation by SSO user", vmopv1.ImportedVMAnnotation, true, true, false),
			Entry("should allow adding restored VM annotation by service user", vmopv1.RestoredVMAnnotation, false, true, true),
			Entry("should allow adding failed over VM annotation by service user", vmopv1.FailedOverVMAnnotation, false, true, true),
			Entry("should allow adding imported VM annotation by service user", vmopv1.ImportedVMAnnotation, false, true, true),
			Entry("should allow removing restored VM annotation by service user", vmopv1.RestoredVMAnnotation, true, false, true),
			Entry("should allow removing failed over VM annotation by service user", vmopv1.FailedOverVMAnnotation, true, false, true),
			Entry("should allow removing imported VM annotation by service user", vmopv1.ImportedVMAnnotation, true, false, true),
		)
	})

	Context("Bootstrap", func() {
		DescribeTable("update", doTest,

			Entry("allow no bootstrap",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.Bootstrap = nil
						ctx.vm.Spec.Bootstrap = nil
					},
					expectAllowed: true,
				},
			),
			Entry("allow setting bootstrap",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.Bootstrap = nil
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{}
					},
					expectAllowed: true,
				},
			),
			Entry("allow setting specific bootstrap provider",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{}
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							LinuxPrep: &vmopv1.VirtualMachineBootstrapLinuxPrepSpec{},
						}
					},
					expectAllowed: true,
				},
			),
			Entry("disallow clearing all bootstrap",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{}
						ctx.vm.Spec.Bootstrap = nil
					},
					validate: doValidateWithMsg(`spec.bootstrap: Forbidden: bootstrap provider type cannot be changed`),
				},
			),
			Entry("disallow unsetting CloudInit",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{},
						}
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{}
					},
					validate: doValidateWithMsg(`spec.bootstrap.cloudInit: Forbidden: bootstrap provider type cannot be changed`),
				},
			),
			Entry("disallow unsetting LinuxPrep",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							LinuxPrep: &vmopv1.VirtualMachineBootstrapLinuxPrepSpec{},
						}
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{}
					},
					validate: doValidateWithMsg(`spec.bootstrap.linuxPrep: Forbidden: bootstrap provider type cannot be changed`),
				},
			),
			Entry("disallow unsetting Sysprep",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{},
						}
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{}
					},
					validate: doValidateWithMsg(`spec.bootstrap.sysprep: Forbidden: bootstrap provider type cannot be changed`),
				},
			),
			Entry("disallow changing bootstrap providers",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							LinuxPrep: &vmopv1.VirtualMachineBootstrapLinuxPrepSpec{},
						}
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{},
						}
					},
					validate: doValidateWithMsg(`spec.bootstrap.linuxPrep: Forbidden: bootstrap provider type cannot be changed`),
				},
			),
			Entry("allow changing bootstrap providers if privileged",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = true
						ctx.oldVM.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							LinuxPrep: &vmopv1.VirtualMachineBootstrapLinuxPrepSpec{},
						}
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							CloudInit: &vmopv1.VirtualMachineBootstrapCloudInitSpec{},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("allow bootstrap update if VM is desired powered on with halt annotation",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Annotations = map[string]string{
							vmopv1.CheckAnnotationPowerOn: "",
						}
						ctx.oldVM.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{}
						ctx.oldVM.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn

						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{
								Sysprep: &sysprep.Sysprep{},
							},
						}
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
					},
					expectAllowed: true,
				},
			),
		)
	})

	Context("Label", func() {
		labelPath := field.NewPath("metadata", "labels")

		DescribeTable("update", doTest,
			Entry("should disallow updating VM with admin-only labels set by SSO user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Labels[vmopv1.PausedVMLabelKey] = dummyPausedVMLabelVal
						ctx.vm.Labels[vmopv1.PausedVMLabelKey] = dummyPausedVMLabelVal + updateSuffix
					},
					validate: doValidateWithMsg(
						field.Forbidden(labelPath.Child(vmopv1.PausedVMLabelKey), "modifying this label is not allowed for non-admin users").Error()),
				},
			),
			Entry("should disallow removing admin-only labels set by SSO user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Labels[vmopv1.PausedVMLabelKey] = dummyPausedVMLabelVal
					},
					validate: doValidateWithMsg(
						field.Forbidden(labelPath.Child(vmopv1.PausedVMLabelKey), "modifying this label is not allowed for non-admin users").Error()),
				},
			),
			Entry("should allow updating VM with admin-only label by service user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = true
						ctx.oldVM.Labels[vmopv1.PausedVMLabelKey] = dummyPausedVMLabelVal
						ctx.vm.Labels[vmopv1.PausedVMLabelKey] = dummyPausedVMLabelVal + updateSuffix
					},
					expectAllowed: true,
				},
			),
			Entry("should allow removing admin-only label by service user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = true
						ctx.oldVM.Labels[vmopv1.PausedVMLabelKey] = dummyPausedVMLabelVal
					},
					expectAllowed: true,
				},
			),
		)
	})

	Context("spec.powerState", func() {
		DescribeTable("no-op and allowed transitions", doTest,
			Entry("should allow On→On with no field changes",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
					},
					expectAllowed: true,
				},
			),
			Entry("should allow Off→Off",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
					},
					expectAllowed: true,
				},
			),
			Entry("should allow Suspended→Suspended",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.PowerState = vmopv1.VirtualMachinePowerStateSuspended
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateSuspended
					},
					expectAllowed: true,
				},
			),
			Entry("should allow On→Off",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
					},
					expectAllowed: true,
				},
			),
			Entry("should allow On→Suspended",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateSuspended
					},
					expectAllowed: true,
				},
			),
			Entry("should allow Off→On",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
					},
					expectAllowed: true,
				},
			),
		)
	})

	Context("Image and ImageName", func() {
		DescribeTable("imageName", doTest,
			Entry("forbid changing imageName to non empty value",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.ImageName = dummyVmiName

						ctx.vm = ctx.oldVM.DeepCopy()
						ctx.vm.Spec.ImageName = dummyVmiName + updateSuffix
					},
					validate: doValidateWithMsg(
						fmt.Sprintf(`spec.imageName: Invalid value: "%v": field is immutable`, dummyVmiName+updateSuffix)),
				},
			),

			Entry("forbid unset of imageName if FSS_WCP_VMSERVICE_INCREMENTAL_RESTORE is disabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.ImageName = dummyVmiName

						ctx.vm = ctx.oldVM.DeepCopy()
						ctx.vm.Spec.ImageName = ""
						ctx.vm.Spec.Image = nil
					},
					validate: doValidateWithMsg(
						`spec.imageName: Invalid value: "": field is immutable`),
				},
			),

			// FSS_WCP_VMSERVICE_INCREMENTAL_RESTORE is enabled
			Entry("forbid unset of imageName if FSS_WCP_VMSERVICE_INCREMENTAL_RESTORE is enabled, but annotation is not present",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMIncrementalRestore = true
						})

						ctx.oldVM.Spec.ImageName = dummyVmiName
						ctx.vm = ctx.oldVM.DeepCopy()
						ctx.vm.Spec.ImageName = ""
						ctx.vm.Spec.Image = nil
					},
					validate: doValidateWithMsg(
						fmt.Sprintf(`spec.imageName: Invalid value: "%v": field is immutable`, "")),
				},
			),

			Entry("forbid unset of imageName by unprivileged users if FSS_WCP_VMSERVICE_INCREMENTAL_RESTORE is enabled and failover annotation is present",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMIncrementalRestore = true
						})
						ctx.IsPrivilegedAccount = false
						ctx.oldVM.Annotations = map[string]string{
							vmopv1.FailedOverVMAnnotation: "foo",
						}

						ctx.oldVM.Spec.ImageName = dummyVmiName
						ctx.vm = ctx.oldVM.DeepCopy()
						ctx.vm.Spec.ImageName = ""
						ctx.vm.Spec.Image = nil
					},
					validate: doValidateWithMsg(
						field.Forbidden(field.NewPath("spec", "imageName"), "restricted to privileged users").Error()),
				},
			),

			Entry("allow unset of imageName for privileged users when FSS_WCP_VMSERVICE_INCREMENTAL_RESTORE is enabled, and failover annotation is present",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMIncrementalRestore = true
						})

						ctx.IsPrivilegedAccount = true

						ctx.oldVM.Spec.ImageName = dummyVmiName
						ctx.oldVM.Annotations = map[string]string{
							vmopv1.FailedOverVMAnnotation: "foo",
						}
						ctx.vm = ctx.oldVM.DeepCopy()
						ctx.vm.Spec.ImageName = ""
						ctx.vm.Spec.Image = nil
					},
					expectAllowed: true,
				},
			),
		)

		DescribeTable("image", doTest,
			Entry("forbid changing image from nil to a non-nil value",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.Image = nil

						ctx.vm = ctx.oldVM.DeepCopy()
						ctx.vm.Spec.Image = &vmopv1.VirtualMachineImageRef{
							Name: dummyVmiName + updateSuffix,
						}
					},
					validate: doValidateWithMsg(
						field.Invalid(field.NewPath("spec", "image"), &vmopv1.VirtualMachineImageRef{Name: dummyVmiName + updateSuffix}, apivalidation.FieldImmutableErrorMsg).Error()),
				},
			),
			Entry("forbid changing image from non-nil to non-nil value",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.Image = &vmopv1.VirtualMachineImageRef{
							Name: dummyVmiName,
						}

						ctx.vm = ctx.oldVM.DeepCopy()
						ctx.vm.Spec.Image = &vmopv1.VirtualMachineImageRef{
							Name: dummyVmiName + updateSuffix,
						}
					},
					validate: doValidateWithMsg(
						field.Invalid(field.NewPath("spec", "image"), &vmopv1.VirtualMachineImageRef{Name: dummyVmiName + updateSuffix}, apivalidation.FieldImmutableErrorMsg).Error()),
				},
			),

			Entry("forbid unset of image when FSS_WCP_VMSERVICE_INCREMENTAL_RESTORE is disabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.Image = &vmopv1.VirtualMachineImageRef{
							Name: dummyVmiName,
						}

						ctx.vm = ctx.oldVM.DeepCopy()
						ctx.vm.Spec.Image = nil
						ctx.vm.Spec.ImageName = ""
					},
					validate: doValidateWithMsg(
						field.Invalid(field.NewPath("spec", "image"), nil, apivalidation.FieldImmutableErrorMsg).Error()),
				},
			),

			Entry("forbid unset of image for privileged users when FSS_WCP_VMSERVICE_INCREMENTAL_RESTORE is enabled, but failover annotation is not present",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMIncrementalRestore = true
						})

						ctx.IsPrivilegedAccount = true

						ctx.oldVM.Spec.Image = &vmopv1.VirtualMachineImageRef{
							Name: dummyVmiName,
						}
						ctx.vm = ctx.oldVM.DeepCopy()
						ctx.vm.Spec.Image = nil
						ctx.vm.Spec.ImageName = ""
					},
					validate: doValidateWithMsg(
						field.Invalid(field.NewPath("spec", "image"), nil, apivalidation.FieldImmutableErrorMsg).Error()),
				},
			),

			Entry("forbid unset of image by unprivileged users when FSS_WCP_VMSERVICE_INCREMENTAL_RESTORE is enabled and the failover annotation is present",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMIncrementalRestore = true
						})
						ctx.IsPrivilegedAccount = false

						ctx.oldVM.Annotations = map[string]string{
							vmopv1.FailedOverVMAnnotation: "bar",
						}

						ctx.oldVM.Spec.Image = &vmopv1.VirtualMachineImageRef{
							Name: dummyVmiName,
						}
						ctx.vm = ctx.oldVM.DeepCopy()
						ctx.vm.Spec.Image = nil
						ctx.vm.Spec.ImageName = ""
					},
					validate: doValidateWithMsg(
						field.Forbidden(field.NewPath("spec", "image"), "restricted to privileged users").Error()),
				},
			),

			Entry("allow changing image for privileged users when FSS_WCP_VMSERVICE_INCREMENTAL_RESTORE is enabled, and failover annotation is present",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMIncrementalRestore = true
						})

						ctx.IsPrivilegedAccount = true
						ctx.oldVM.Annotations = map[string]string{
							vmopv1.FailedOverVMAnnotation: "bar",
						}

						ctx.oldVM.Spec.Image = &vmopv1.VirtualMachineImageRef{
							Name: dummyVmiName,
						}
						ctx.vm = ctx.oldVM.DeepCopy()
						ctx.vm.Spec.Image = nil
						ctx.vm.Spec.ImageName = ""
					},
					expectAllowed: true,
				},
			),
		)
	})

	Context("ClassName", func() {

		DescribeTable("class name", doTest,

			Entry("disallow changing class name when FSS_WCP_VMSERVICE_RESIZE_CPU_MEMORY is disabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.ClassName = "class"

						ctx.vm = ctx.oldVM.DeepCopy()
						ctx.vm.Spec.ClassName = "new-class"
					},
					validate: doValidateWithMsg(
						`spec.className: Invalid value: "new-class": field is immutable`),
				},
			),

			Entry("allow changing class name when FSS_WCP_VMSERVICE_RESIZE_CPU_MEMORY is enabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMResizeCPUMemory = true
						})

						ctx.oldVM.Spec.ClassName = "xsmall-class"
						ctx.vm = ctx.oldVM.DeepCopy()
						ctx.vm.Spec.ClassName = "big-class"
					},
					expectAllowed: true,
				},
			),

			Entry("disallow changing class name to empty string when FSS_WCP_VMSERVICE_RESIZE_CPU_MEMORY is enabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMResizeCPUMemory = true
						})

						ctx.oldVM.Spec.ClassName = "xsmall-class"
						ctx.vm = ctx.oldVM.DeepCopy()
						ctx.vm.Spec.ClassName = ""
					},
					validate: doValidateWithMsg("spec.className: Required value"),
				},
			),
		)
	})

	Context("Network", func() {

		DescribeTable("update network with external network interface", doTest,
			Entry("allow unchanged externalRef when external network interfaces are not enabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.NetworkProviderType = pkgcfg.NetworkProviderTypeVDS
							config.Features.BringYourOwnNetworkInterface = false
						})
						ctx.oldVM.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
									ExternalRef: &common.LocalObjectRef{
										APIVersion: "netoperator.vmware.com/v1alpha1",
										Kind:       "NetworkInterface",
										Name:       "my-netif",
									},
								},
							},
						}
						ctx.vm = ctx.oldVM.DeepCopy()
						ctx.vm.Labels["unrelated"] = "change"
					},
					expectAllowed: true,
				},
			),

			Entry("disallow new externalRef when external network interfaces are not enabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = true
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.NetworkProviderType = pkgcfg.NetworkProviderTypeVDS
							config.Features.BringYourOwnNetworkInterface = false
						})
						ctx.oldVM.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
									ExternalRef: &common.LocalObjectRef{
										APIVersion: "netoperator.vmware.com/v1alpha1",
										Kind:       "NetworkInterface",
										Name:       "my-netif",
									},
								},
							},
						}
						ctx.vm = ctx.oldVM.DeepCopy()
						ctx.vm.Spec.Network.Interfaces = append(ctx.vm.Spec.Network.Interfaces,
							vmopv1.VirtualMachineNetworkInterfaceSpec{
								Name: "eth1",
								ExternalRef: &common.LocalObjectRef{
									APIVersion: "netoperator.vmware.com/v1alpha1",
									Kind:       "NetworkInterface",
									Name:       "my-other-netif",
								},
							})
					},
					validate: doValidateWithMsg(
						`spec.network.interfaces[1].externalRef: Forbidden: external network interfaces are not enabled`,
					),
				},
			),

			Entry("allow unchanged externalRef for non-privileged user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.NetworkProviderType = pkgcfg.NetworkProviderTypeVDS
							config.Features.BringYourOwnNetworkInterface = true
						})
						ctx.IsPrivilegedAccount = false
						ctx.oldVM.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
									ExternalRef: &common.LocalObjectRef{
										APIVersion: "netoperator.vmware.com/v1alpha1",
										Kind:       "NetworkInterface",
										Name:       "my-netif",
									},
								},
							},
						}
						ctx.vm = ctx.oldVM.DeepCopy()
					},
					expectAllowed: true,
				},
			),

			Entry("disallow changing externalRef",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.NetworkProviderType = pkgcfg.NetworkProviderTypeVDS
							config.Features.BringYourOwnNetworkInterface = true
						})
						ctx.oldVM.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
									ExternalRef: &common.LocalObjectRef{
										APIVersion: "netoperator.vmware.com/v1alpha1",
										Kind:       "NetworkInterface",
										Name:       "my-netif",
									},
								},
							},
						}

						ctx.vm = ctx.oldVM.DeepCopy()
						ctx.vm.Spec.Network.Interfaces[0].ExternalRef.Name = "my-other-netif"
					},
					validate: doValidateWithMsg(
						`spec.network.interfaces[0].externalRef: Forbidden: field is immutable`,
					),
				},
			),

			Entry("allow replacing externalRef with network",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.NetworkProviderType = pkgcfg.NetworkProviderTypeVDS
							config.Features.BringYourOwnNetworkInterface = true
							config.Features.MutableNetworks = true
						})
						ctx.oldVM.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
									ExternalRef: &common.LocalObjectRef{
										APIVersion: "netoperator.vmware.com/v1alpha1",
										Kind:       "NetworkInterface",
										Name:       "my-netif",
									},
								},
							},
						}

						ctx.vm = ctx.oldVM.DeepCopy()
						ctx.vm.Spec.Network.Interfaces[0].ExternalRef = nil
						ctx.vm.Spec.Network.Interfaces[0].Network = &common.PartialObjectRef{
							Name: "my-network",
						}
					},
					expectAllowed: true,
				},
			),

			Entry("allow replacing network with externalRef",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = true
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.NetworkProviderType = pkgcfg.NetworkProviderTypeVDS
							config.Features.BringYourOwnNetworkInterface = true
							config.Features.MutableNetworks = true
						})
						ctx.oldVM.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
									Network: &common.PartialObjectRef{
										Name: "my-network",
									},
								},
							},
						}

						ctx.vm = ctx.oldVM.DeepCopy()
						ctx.vm.Spec.Network.Interfaces[0].Network = nil
						ctx.vm.Spec.Network.Interfaces[0].ExternalRef = &common.LocalObjectRef{
							APIVersion: "netoperator.vmware.com/v1alpha1",
							Kind:       "NetworkInterface",
							Name:       "my-netif",
						}
					},
					expectAllowed: true,
				},
			),
		)

		DescribeTable("update network", doTest,

			Entry("disallow changing network interface name",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
								},
							},
						}

						ctx.vm = ctx.oldVM.DeepCopy()
						ctx.vm.Spec.Network.Interfaces[0].Name = "eth100"
					},
					validate: doValidateWithMsg(
						`spec.network.interfaces[0].name: Forbidden: field is immutable`),
				},
			),

			Entry("disallow changing network interface network",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name:    "eth0",
									Network: &common.PartialObjectRef{Name: "my-network"},
								},
							},
						}

						ctx.vm = ctx.oldVM.DeepCopy()
						ctx.vm.Spec.Network.Interfaces[0].Network.Name = "my-other-network"
					},
					validate: doValidateWithMsg(
						`spec.network.interfaces[0].network: Forbidden: field is immutable`),
				},
			),

			Entry("disallow changing number of network interfaces",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
								},
							},
						}

						ctx.vm = ctx.oldVM.DeepCopy()
						ctx.vm.Spec.Network.Interfaces = append(ctx.vm.Spec.Network.Interfaces,
							vmopv1.VirtualMachineNetworkInterfaceSpec{Name: "eth1"})

					},
					validate: doValidateWithMsg(
						`spec.network.interfaces: Forbidden: network interfaces cannot be added or removed`),
				},
			),

			Entry("allow interface name change if VM has failover label",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						if ctx.oldVM.Labels == nil {
							ctx.oldVM.Labels = make(map[string]string)
						}
						ctx.oldVM.Annotations[vmopv1.FailedOverVMAnnotation] = "foo"

						ctx.oldVM.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
								},
							},
						}

						ctx.vm = ctx.oldVM.DeepCopy()
						ctx.vm.Spec.Network.Interfaces[0].Name = "eth100"
					},
					expectAllowed: true,
				},
			),
			Entry("allow changing network interface network if VM has failover label",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						if ctx.oldVM.Labels == nil {
							ctx.oldVM.Labels = make(map[string]string)
						}
						ctx.oldVM.Annotations[vmopv1.FailedOverVMAnnotation] = "foo"

						ctx.oldVM.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name:    "eth0",
									Network: &common.PartialObjectRef{Name: "my-network"},
								},
							},
						}

						ctx.vm = ctx.oldVM.DeepCopy()
						ctx.vm.Spec.Network.Interfaces[0].Network.Name = "my-other-network"
					},
					expectAllowed: true,
				},
			),
		)

		DescribeTable("update network - host and domain names", doTest,

			Entry("disallow host name longer than 15 characters if sysprep",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							VAppConfig: &vmopv1.VirtualMachineBootstrapVAppConfigSpec{},
						}
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
						ctx.vm.Spec.Network.HostName = strings.Repeat("a", 16)
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{
								Sysprep: &sysprep.Sysprep{},
							},
						}
					},
					validate: doValidateWithMsg(
						fmt.Sprintf(`spec.network.hostName: Invalid value: "%s": %s`, strings.Repeat("a", 16), vmopv1util.ErrInvalidHostNameWindows),
					),
				},
			),

			Entry("disallow host name longer than 15 characters if sysprep and old VM has host name longer than 15 characters",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.Network.HostName = strings.Repeat("a", 16)
						ctx.oldVM.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							VAppConfig: &vmopv1.VirtualMachineBootstrapVAppConfigSpec{},
						}
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
						ctx.vm.Spec.Network.HostName = strings.Repeat("a", 16)
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{
								Sysprep: &sysprep.Sysprep{},
							},
						}
					},
					validate: doValidateWithMsg(
						fmt.Sprintf(`spec.network.hostName: Invalid value: "%s": %s`, strings.Repeat("a", 16), vmopv1util.ErrInvalidHostNameWindows),
					),
				},
			),

			Entry("allow host name longer than 15 characters if sysprep and old VM has host name longer than 15 characters and is sysprep",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.Network.HostName = strings.Repeat("a", 16)
						ctx.oldVM.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{
								Sysprep: &sysprep.Sysprep{},
							},
						}
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
						ctx.vm.Spec.Network.HostName = strings.Repeat("a", 16)
						ctx.vm.Spec.Bootstrap = &vmopv1.VirtualMachineBootstrapSpec{
							Sysprep: &vmopv1.VirtualMachineBootstrapSysprepSpec{
								Sysprep: &sysprep.Sysprep{},
							},
						}
					},
					expectAllowed: true,
				},
			),
		)
	})

	When("the update is performed while object deletion", func() {
		It("should allow the request", func() {
			bypassUpgradeCheck(
				&ctx.WebhookRequestContext.Context,
				ctx.WebhookRequestContext.Obj,
				ctx.WebhookRequestContext.OldObj)
			t := metav1.Now()
			ctx.WebhookRequestContext.Obj.SetDeletionTimestamp(&t)
			response := ctx.ValidateUpdate(&ctx.WebhookRequestContext)
			Expect(response.Allowed).To(BeTrue())
			Expect(response.Result).ToNot(BeNil())
		})
	})

	Context("HardwareVersion", func() {

		DescribeTable("MinHardwareVersion", doTest,
			Entry("disallow greater than max valid hardware version",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.MinHardwareVersion = int32(vimtypes.MaxValidHardwareVersion + 1)
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
					},
					validate: doValidateWithMsg(
						fmt.Sprintf(`spec.minHardwareVersion: Invalid value: %d: should be less than or equal to %d`,
							int32(vimtypes.MaxValidHardwareVersion+1), int32(vimtypes.MaxValidHardwareVersion)),
					),
					expectAllowed: false,
				},
			),

			Entry("allow same version",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.MinHardwareVersion = 17
						ctx.oldVM.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
						ctx.vm.Spec.MinHardwareVersion = 17
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
					},
					expectAllowed: true,
				},
			),

			Entry("allow upgrade",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.MinHardwareVersion = 17
						ctx.oldVM.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
						ctx.vm.Spec.MinHardwareVersion = 19
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
					},
					expectAllowed: true,
				},
			),

			Entry("disallow downgrade",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.MinHardwareVersion = 19
						ctx.oldVM.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
						ctx.vm.Spec.MinHardwareVersion = 17
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
					},
					validate: doValidateWithMsg(
						`spec.minHardwareVersion: Invalid value: 17: cannot downgrade hardware version`,
					),
					expectAllowed: false,
				},
			),

			Entry("allow if powered off",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.MinHardwareVersion = 17
						ctx.oldVM.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
						ctx.vm.Spec.MinHardwareVersion = 19
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
					},
					expectAllowed: true,
				},
			),

			Entry("disallow if powered on",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.MinHardwareVersion = 17
						ctx.oldVM.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
						ctx.vm.Spec.MinHardwareVersion = 19
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
					},
					validate: doValidateWithMsg(
						`spec.minHardwareVersion: Invalid value: 19: cannot upgrade hardware version unless powered off`,
					),
					expectAllowed: false,
				},
			),

			Entry("disallow if suspended",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.MinHardwareVersion = 17
						ctx.oldVM.Spec.PowerState = vmopv1.VirtualMachinePowerStateSuspended
						ctx.vm.Spec.MinHardwareVersion = 19
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateSuspended
					},
					validate: doValidateWithMsg(
						`spec.minHardwareVersion: Invalid value: 19: cannot upgrade hardware version unless powered off`,
					),
					expectAllowed: false,
				},
			),

			Entry("allow if powered on but updating to powered off",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.MinHardwareVersion = 17
						ctx.oldVM.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
						ctx.vm.Spec.MinHardwareVersion = 19
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
					},
					expectAllowed: true,
				},
			),

			Entry("allow if powered off but updating to powered on",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.MinHardwareVersion = 17
						ctx.oldVM.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
						ctx.vm.Spec.MinHardwareVersion = 19
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
					},
					expectAllowed: true,
				},
			),

			Entry("allow if suspended but updating to powered off",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.MinHardwareVersion = 17
						ctx.oldVM.Spec.PowerState = vmopv1.VirtualMachinePowerStateSuspended
						ctx.vm.Spec.MinHardwareVersion = 19
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
					},
					expectAllowed: true,
				},
			),
		)
	})

	Context("GuestID", func() {
		const (
			guestID      = "vmwarePhoton64Guest"
			otherGuestID = "otherGuest64"
		)

		DescribeTable("GuestID update with different VM power states", doTest,

			Entry("allow if powered off",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.GuestID = guestID
						ctx.oldVM.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
						ctx.vm.Spec.GuestID = otherGuestID
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
					},
					expectAllowed: true,
				},
			),

			Entry("disallow if powered on",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.GuestID = guestID
						ctx.oldVM.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
						ctx.vm.Spec.GuestID = otherGuestID
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
					},
					validate: doValidateWithMsg(
						`spec.guestID: Forbidden: updates to this field are not allowed when VM power is on`,
					),
					expectAllowed: false,
				},
			),

			Entry("allow if powered on but updating to powered off",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.GuestID = guestID
						ctx.oldVM.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
						ctx.vm.Spec.GuestID = otherGuestID
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
					},
					expectAllowed: true,
				},
			),

			Entry("allow if powered off but updating to powered on",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.GuestID = guestID
						ctx.oldVM.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
						ctx.vm.Spec.GuestID = otherGuestID
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
					},
					expectAllowed: true,
				},
			),
		)
	})

	Context("CD-ROM", func() {

		DescribeTable("CD-ROM update", doTest,

			Entry("allow adding CD-ROM when VM is powered off",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Hardware.Cdrom = append(
							ctx.vm.Spec.Hardware.Cdrom,
							vmopv1.VirtualMachineCdromSpec{
								Name: "new",
								Image: vmopv1.VirtualMachineImageRef{
									Name: "vmi-new",
									Kind: vmiKind,
								},
								UnitNumber:          ptr.To(int32(1)),
								ControllerType:      vmopv1.VirtualControllerTypeSATA,
								ControllerBusNumber: ptr.To(int32(1)),
							},
						)
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
					},
					expectAllowed: true,
				},
			),

			Entry("disallow adding CD-ROM when VM is powered on",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Hardware.Cdrom = append(
							ctx.vm.Spec.Hardware.Cdrom,
							vmopv1.VirtualMachineCdromSpec{
								Name: "new2",
								Image: vmopv1.VirtualMachineImageRef{
									Name: "vmi-new",
									Kind: vmiKind,
								},
							},
						)
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
					},
					validate: doValidateWithMsg(
						`spec.hardware.cdrom: Forbidden: updates to this field are not allowed when VM power is on`,
					),
					expectAllowed: false,
				},
			),

			Entry("allow removing CD-ROM when VM is powered off",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Hardware.Cdrom = []vmopv1.VirtualMachineCdromSpec{}
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
					},
					expectAllowed: true,
				},
			),

			Entry("disallow removing CD-ROM when VM is powered on",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
							Cdrom: []vmopv1.VirtualMachineCdromSpec{},
						}
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
					},
					validate: doValidateWithMsg(
						`spec.hardware.cdrom: Forbidden: updates to this field are not allowed when VM power is on`,
					),
					expectAllowed: false,
				},
			),

			Entry("allow changing CD-ROM name when VM is powered off",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Hardware.Cdrom[0].Name = "cdromNew"
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
					},
					expectAllowed: true,
				},
			),

			Entry("disallow adding CD-ROM when VM is powered on",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Hardware.Cdrom[0].Name = "new3"
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
					},
					validate: doValidateWithMsg(
						`spec.hardware.cdrom[0].name: Forbidden: adding new CD-ROMs is not allowed when VM is powered on`,
					),
					expectAllowed: false,
				},
			),

			Entry("disallow removing CD-ROMs when VM is powered on",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Hardware.Cdrom = []vmopv1.VirtualMachineCdromSpec{}
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
					},
					validate: doValidateWithMsg(
						`spec.hardware.cdrom: Forbidden: updates to this field are not allowed when VM power is on`,
					),
					expectAllowed: false,
				},
			),

			Entry("allow changing CD-ROM image ref when VM is powered off",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Hardware.Cdrom[0].Image = vmopv1.VirtualMachineImageRef{
							Name: "cvmi-new",
							Kind: cvmiKind,
						}
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
					},
					expectAllowed: true,
				},
			),

			Entry("disallow changing CD-ROM image ref when VM is powered on",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Hardware.Cdrom[0].Image = vmopv1.VirtualMachineImageRef{
							Name: "cvmi-new",
							Kind: cvmiKind,
						}
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
					},
					validate: doValidateWithMsg(
						`spec.hardware.cdrom[0].image: Forbidden: updates to this field are not allowed when VM power is on`,
					),
					expectAllowed: false,
				},
			),

			Entry("allow changing CD-ROM connection when VM is powered on",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						oldConnected := ptr.Deref(ctx.oldVM.Spec.Hardware.Cdrom[0].Connected)
						oldAllowGuestControl := ptr.Deref(ctx.oldVM.Spec.Hardware.Cdrom[0].AllowGuestControl)
						ctx.vm.Spec.Hardware.Cdrom[0].Connected = ptr.To(!oldConnected)
						ctx.vm.Spec.Hardware.Cdrom[0].AllowGuestControl = ptr.To(!oldAllowGuestControl)
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
					},
					expectAllowed: true,
				},
			),

			Entry("allow changing CD-ROM controller spec when status.PowerState is empty",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMSharedDisks = true
						})
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
						ctx.vm.Spec.Hardware.Cdrom[0].ControllerType = vmopv1.VirtualControllerTypeSATA
						ctx.vm.Spec.Hardware.Cdrom[0].ControllerBusNumber = ptr.To(int32(1))
						ctx.vm.Spec.Hardware.Cdrom[0].UnitNumber = ptr.To(int32(1))
					},
					expectAllowed: true,
				},
			),

			Entry("allow changing CD-ROM controller spec when object is not upgraded",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMSharedDisks = true
						})
						ctx.oldVM.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
						ctx.oldVM.Status.PowerState = vmopv1.VirtualMachinePowerStateOn
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
						ctx.vm.Status.PowerState = vmopv1.VirtualMachinePowerStateOn
						ctx.vm.Spec.Hardware.Cdrom[0].ControllerType = vmopv1.VirtualControllerTypeSATA
						ctx.vm.Spec.Hardware.Cdrom[0].ControllerBusNumber = ptr.To(int32(1))
						ctx.vm.Spec.Hardware.Cdrom[0].UnitNumber = ptr.To(int32(1))
						// Clear the upgrade annotations set by BeforeEach to simulate
						// the schema upgrade scenario where CD-ROM placement is being backfilled.
						// Both VMs should NOT have the upgrade annotations to avoid
						// triggering the "modifying annotation is restricted" validation.
						ctx.oldVM.Annotations = map[string]string{}
						ctx.vm.Annotations = map[string]string{}
					},
					// Skip bypass upgrade check so that IsObjectUpgraded returns an error,
					// simulating the schema upgrade scenario where CD-ROM placement is being backfilled.
					skipBypassUpgradeCheck: true,
					expectAllowed:          true,
				},
			),

			Entry("disallow changing CD-ROM controller spec when VM is powered on and object is upgraded",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMSharedDisks = true
						})
						ctx.oldVM.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
						ctx.oldVM.Status.PowerState = vmopv1.VirtualMachinePowerStateOn
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
						ctx.vm.Status.PowerState = vmopv1.VirtualMachinePowerStateOn
						ctx.vm.Spec.Hardware.Cdrom[0].ControllerType = vmopv1.VirtualControllerTypeSATA
						ctx.vm.Spec.Hardware.Cdrom[0].ControllerBusNumber = ptr.To(int32(1))
						ctx.vm.Spec.Hardware.Cdrom[0].UnitNumber = ptr.To(int32(1))
					},
					validate: doValidateWithMsg(
						`spec.hardware.cdrom[0].controllerType: Forbidden: updates to this field are not allowed when VM power is on`,
						`spec.hardware.cdrom[0].controllerBusNumber: Forbidden: updates to this field are not allowed when VM power is on`,
						`spec.hardware.cdrom[0].unitNumber: Forbidden: updates to this field are not allowed when VM power is on`,
					),
					expectAllowed: false,
				},
			),

			Entry("allow changing CD-ROM connection when VM is powered off",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						oldConnected := ptr.Deref(ctx.oldVM.Spec.Hardware.Cdrom[0].Connected)
						oldAllowGuestControl := ptr.Deref(ctx.oldVM.Spec.Hardware.Cdrom[0].AllowGuestControl)
						ctx.vm.Spec.Hardware.Cdrom[0].Connected = ptr.To(!oldConnected)
						ctx.vm.Spec.Hardware.Cdrom[0].AllowGuestControl = ptr.To(!oldAllowGuestControl)
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
					},
					expectAllowed: true,
				},
			),

			Entry("disallow updating CD-ROM with invalid image ref kind when VM is powered off",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Hardware.Cdrom[0].Image.Kind = "InvalidKind"
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
					},
					validate: doValidateWithMsg(
						`spec.hardware.cdrom[0].image.kind: Unsupported value: "InvalidKind": supported values: "VirtualMachineImage"`,
						`"ClusterVirtualMachineImage"`,
					),
					expectAllowed: false,
				},
			),

			Entry("disallow updating CD-ROM with duplicate image ref when VM is powered off",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Hardware.Cdrom[1].Image.Name = ctx.vm.Spec.Hardware.Cdrom[0].Image.Name
						ctx.vm.Spec.Hardware.Cdrom[1].Image.Kind = ctx.vm.Spec.Hardware.Cdrom[0].Image.Kind
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
					},
					validate: doValidateWithMsg(
						`spec.hardware.cdrom[1].image.name: Duplicate value: "vmi-0123456789"`,
					),
					expectAllowed: false,
				},
			),
		)
	})

	Context("BootOptions", func() {
		DescribeTable("BootOptions update", doTest,

			Entry("allow empty bootOptions",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.BootOptions = nil
					},
					expectAllowed: true,
				},
			),

			Entry("disallow setting bootRetryDelay VM is PoweredOn",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
						ctx.vm.Spec.BootOptions = &vmopv1.VirtualMachineBootOptions{
							BootRetry:      vmopv1.VirtualMachineBootOptionsBootRetryEnabled,
							BootRetryDelay: &metav1.Duration{Duration: 10 * time.Second},
						}
					},
					expectAllowed: false,
					validate: doValidateWithMsg(
						"spec.bootOptions: Forbidden: updates to this field are not allowed when VM power is on",
					),
				},
			),

			Entry("disallow setting bootRetryDelay when bootRetry is unset",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
						ctx.vm.Spec.BootOptions = &vmopv1.VirtualMachineBootOptions{
							BootRetryDelay: &metav1.Duration{Duration: 10 * time.Second},
						}
					},
					expectAllowed: false,
					validate: doValidateWithMsg(
						"spec.bootOptions.bootRetry: Required value: bootRetry must be set when setting bootRetryDelay",
					),
				},
			),

			Entry("disallow setting bootRetryDelay when bootRetry is disabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
						ctx.vm.Spec.BootOptions = &vmopv1.VirtualMachineBootOptions{
							BootRetry:      vmopv1.VirtualMachineBootOptionsBootRetryDisabled,
							BootRetryDelay: &metav1.Duration{Duration: 10 * time.Second},
						}
					},
					expectAllowed: false,
					validate: doValidateWithMsg(
						"spec.bootOptions.bootRetry: Required value: bootRetry must be set when setting bootRetryDelay",
					),
				},
			),

			Entry("allow setting bootRetryDelay when bootRetry is enabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
						ctx.vm.Spec.BootOptions = &vmopv1.VirtualMachineBootOptions{
							BootRetry:      vmopv1.VirtualMachineBootOptionsBootRetryEnabled,
							BootRetryDelay: &metav1.Duration{Duration: 10 * time.Second},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("disallow setting efiSecureBoot when VM is PoweredOn",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
						ctx.vm.Spec.BootOptions = &vmopv1.VirtualMachineBootOptions{
							EFISecureBoot: vmopv1.VirtualMachineBootOptionsEFISecureBootEnabled,
							Firmware:      vmopv1.VirtualMachineBootOptionsFirmwareTypeEFI,
						}
					},
					expectAllowed: false,
					validate: doValidateWithMsg(
						"spec.bootOptions: Forbidden: updates to this field are not allowed when VM power is on",
					),
				},
			),

			Entry("disallow setting efiSecureBoot when firmware is unset",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
						ctx.vm.Spec.BootOptions = &vmopv1.VirtualMachineBootOptions{
							EFISecureBoot: vmopv1.VirtualMachineBootOptionsEFISecureBootEnabled,
						}
					},
					expectAllowed: false,
					validate: doValidateWithMsg(
						"spec.bootOptions.efiSecureBoot: Forbidden: cannot set efiSecureBoot when image firmware is not 'efi'",
					),
				},
			),

			Entry("disallow setting efiSecureBoot when firmware is BIOS",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
						ctx.vm.Spec.BootOptions = &vmopv1.VirtualMachineBootOptions{
							EFISecureBoot: vmopv1.VirtualMachineBootOptionsEFISecureBootEnabled,
							Firmware:      vmopv1.VirtualMachineBootOptionsFirmwareTypeBIOS,
						}
					},
					expectAllowed: false,
					validate: doValidateWithMsg(
						"spec.bootOptions.efiSecureBoot: Forbidden: cannot set efiSecureBoot when image firmware is not 'efi'",
					),
				},
			),

			Entry("allow setting efiSecureBoot when firmware is EFI",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
						ctx.vm.Spec.BootOptions = &vmopv1.VirtualMachineBootOptions{
							Firmware:      vmopv1.VirtualMachineBootOptionsFirmwareTypeEFI,
							EFISecureBoot: vmopv1.VirtualMachineBootOptionsEFISecureBootEnabled,
						}
					},
					expectAllowed: true,
				},
			),

			Entry("disallow setting bootOrder when VM is PoweredOn",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
						ctx.vm.Spec.BootOptions = &vmopv1.VirtualMachineBootOptions{
							BootOrder: []vmopv1.VirtualMachineBootOptionsBootableDevice{
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableCDRomDevice,
								},
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableDiskDevice,
								},
							},
						}
					},
					expectAllowed: false,
					validate: doValidateWithMsg(
						"spec.bootOptions: Forbidden: updates to this field are not allowed when VM power is on",
					),
				},
			),

			Entry("allow setting bootOrder when VM is PoweredOff",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
						ctx.vm.Status.Volumes = []vmopv1.VirtualMachineVolumeStatus{
							{
								Name: "disk-0",
							},
						}
						ctx.vm.Spec.BootOptions = &vmopv1.VirtualMachineBootOptions{
							BootOrder: []vmopv1.VirtualMachineBootOptionsBootableDevice{
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableCDRomDevice,
								},
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableDiskDevice,
									Name: "disk-0",
								},
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("disallow setting bootOrder when disk or network device is missing name",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
						ctx.vm.Spec.BootOptions = &vmopv1.VirtualMachineBootOptions{
							BootOrder: []vmopv1.VirtualMachineBootOptionsBootableDevice{
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableCDRomDevice,
								},
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableDiskDevice,
								},
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableNetworkDevice,
								},
							},
						}
					},
					expectAllowed: false,
				},
			),

			Entry("disallow setting bootOrder when duplicate disk device is present",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
						ctx.vm.Spec.BootOptions = &vmopv1.VirtualMachineBootOptions{
							BootOrder: []vmopv1.VirtualMachineBootOptionsBootableDevice{
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableCDRomDevice,
								},
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableDiskDevice,
									Name: "disk-0",
								},
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableDiskDevice,
									Name: "disk-0",
								},
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableNetworkDevice,
									Name: "eth0",
								},
							},
						}
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
								},
							},
						}
						ctx.vm.Status.Volumes = []vmopv1.VirtualMachineVolumeStatus{
							{
								Name: "disk-0",
							},
						}
					},
					expectAllowed: false,
				},
			),

			Entry("disallow setting bootOrder when duplicate network device is present",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
						ctx.vm.Spec.BootOptions = &vmopv1.VirtualMachineBootOptions{
							BootOrder: []vmopv1.VirtualMachineBootOptionsBootableDevice{
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableCDRomDevice,
								},
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableDiskDevice,
									Name: "disk-0",
								},
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableNetworkDevice,
									Name: "eth0",
								},
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableNetworkDevice,
									Name: "eth0",
								},
							},
						}
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
								},
							},
						}
						ctx.vm.Status.Volumes = []vmopv1.VirtualMachineVolumeStatus{
							{
								Name: "disk-0",
							},
						}
					},
					expectAllowed: false,
				},
			),

			Entry("disallow when specified network interface is not present",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
						ctx.vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
							Cdrom: []vmopv1.VirtualMachineCdromSpec{
								{
									Name: "new",
									Image: vmopv1.VirtualMachineImageRef{
										Name: "vmi-new",
										Kind: vmiKind,
									},
								},
							},
						}
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
								},
							},
						}
						ctx.vm.Spec.BootOptions = &vmopv1.VirtualMachineBootOptions{
							BootOrder: []vmopv1.VirtualMachineBootOptionsBootableDevice{
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableNetworkDevice,
									Name: "eth1",
								},
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableCDRomDevice,
								},
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableDiskDevice,
									Name: "disk-0",
								},
							},
						}
						ctx.vm.Status.Volumes = []vmopv1.VirtualMachineVolumeStatus{
							{
								Name: "disk-0",
							},
						}
					},
					expectAllowed: false,
				},
			),

			Entry("disallow when vm.spec.network is nil",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
						ctx.vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
							Cdrom: []vmopv1.VirtualMachineCdromSpec{
								{
									Name: "new",
									Image: vmopv1.VirtualMachineImageRef{
										Name: "vmi-new",
										Kind: vmiKind,
									},
								},
							},
						}
						ctx.vm.Spec.BootOptions = &vmopv1.VirtualMachineBootOptions{
							BootOrder: []vmopv1.VirtualMachineBootOptionsBootableDevice{
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableNetworkDevice,
									Name: "eth1",
								},
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableCDRomDevice,
								},
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableDiskDevice,
									Name: "disk-0",
								},
							},
						}
						ctx.vm.Status.Volumes = []vmopv1.VirtualMachineVolumeStatus{
							{
								Name: "disk-0",
							},
						}

						ctx.vm.Spec.Network = nil
					},
					expectAllowed: false,
				},
			),

			Entry("disallow when specified disk is not present",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
						ctx.vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
							Cdrom: []vmopv1.VirtualMachineCdromSpec{
								{
									Name: "new",
									Image: vmopv1.VirtualMachineImageRef{
										Name: "vmi-new",
										Kind: vmiKind,
									},
								},
							},
						}
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
								},
							},
						}
						ctx.vm.Spec.BootOptions = &vmopv1.VirtualMachineBootOptions{
							BootOrder: []vmopv1.VirtualMachineBootOptionsBootableDevice{
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableNetworkDevice,
									Name: "eth0",
								},
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableCDRomDevice,
								},
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableDiskDevice,
									Name: "disk-1",
								},
							},
						}
						ctx.vm.Status.Volumes = []vmopv1.VirtualMachineVolumeStatus{
							{
								Name: "disk-0",
							},
						}
					},
					expectAllowed: false,
				},
			),

			Entry("disallow when CD-ROM is specified, but not configured",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
								},
							},
						}
						ctx.vm.Spec.BootOptions = &vmopv1.VirtualMachineBootOptions{
							BootOrder: []vmopv1.VirtualMachineBootOptionsBootableDevice{
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableNetworkDevice,
									Name: "eth0",
								},
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableCDRomDevice,
								},
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableDiskDevice,
									Name: "disk-0",
								},
							},
						}
						ctx.vm.Spec.Hardware.Cdrom = []vmopv1.VirtualMachineCdromSpec{}
						ctx.vm.Status.Volumes = []vmopv1.VirtualMachineVolumeStatus{
							{
								Name: "disk-0",
							},
						}
					},
					expectAllowed: false,
				},
			),

			Entry("disallow when type is unsupported",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
						ctx.vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{
							Cdrom: []vmopv1.VirtualMachineCdromSpec{
								{
									Name: "new",
									Image: vmopv1.VirtualMachineImageRef{
										Name: "vmi-new",
										Kind: vmiKind,
									},
								},
							},
						}
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
								},
							},
						}
						ctx.vm.Spec.BootOptions = &vmopv1.VirtualMachineBootOptions{
							BootOrder: []vmopv1.VirtualMachineBootOptionsBootableDevice{
								{
									Type: "usb",
									Name: "usb0",
								},
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableCDRomDevice,
								},
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableDiskDevice,
									Name: "disk-0",
								},
							},
						}
						ctx.vm.Status.PowerState = vmopv1.VirtualMachinePowerStateOff
						ctx.vm.Status.Volumes = []vmopv1.VirtualMachineVolumeStatus{
							{
								Name: "disk-0",
							},
						}
					},
					expectAllowed: false,
				},
			),

			Entry("allow when all specified devices are present",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
						ctx.vm.Spec.Hardware.Cdrom = []vmopv1.VirtualMachineCdromSpec{
							{
								Name: "new",
								Image: vmopv1.VirtualMachineImageRef{
									Name: "vmi-new",
									Kind: vmiKind,
								},
								ControllerType:      vmopv1.VirtualControllerTypeSATA,
								ControllerBusNumber: ptr.To(int32(1)),
								UnitNumber:          ptr.To(int32(0)),
							},
						}
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
							Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
								{
									Name: "eth0",
								},
							},
						}
						ctx.vm.Spec.BootOptions = &vmopv1.VirtualMachineBootOptions{
							BootOrder: []vmopv1.VirtualMachineBootOptionsBootableDevice{
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableNetworkDevice,
									Name: "eth0",
								},
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableCDRomDevice,
								},
								{
									Type: vmopv1.VirtualMachineBootOptionsBootableDiskDevice,
									Name: "disk-0",
								},
							},
						}
						ctx.vm.Status.PowerState = vmopv1.VirtualMachinePowerStateOff
						ctx.vm.Status.Volumes = []vmopv1.VirtualMachineVolumeStatus{
							{
								Name: "disk-0",
							},
						}
					},
					expectAllowed: true,
				},
			),
		)
	})

	DescribeTable(
		"spec.className",
		doTest,

		//
		// RESIZE_CPU is disabled, FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET is disabled
		//

		Entry("always allow changes to non-class fields for classless VMs",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.oldVM.Spec.ClassName = ""
					ctx.oldVM.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff

					ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
					ctx.vm.Spec.ClassName = ""

					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMImportNewNet = false
						config.Features.VMResizeCPUMemory = false
					})
				},
				expectAllowed: true,
			},
		),

		Entry("require spec.className for privileged user when FSS_RESIZE_CPU & FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET are disabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.ClassName = ""
					ctx.IsPrivilegedAccount = true
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMImportNewNet = false
						config.Features.VMResizeCPUMemory = false
					})
				},
				validate: doValidateWithMsg(
					field.Invalid(field.NewPath("spec", "className"), "", apivalidation.FieldImmutableErrorMsg).Error(),
				),
			},
		),
		Entry("require spec.className for unprivileged user when FSS_RESIZE_CPU & FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET are disabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.ClassName = ""
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMImportNewNet = false
						config.Features.VMResizeCPUMemory = false
					})
				},
				validate: doValidateWithMsg(
					field.Invalid(field.NewPath("spec", "className"), "", apivalidation.FieldImmutableErrorMsg).Error(),
				),
			},
		),

		//
		// RESIZE_CPU is disabled, FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET is enabled
		//
		Entry("allow empty spec.className for privileged user when FSS_RESIZE_CPU is disabled & FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET is enabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.ClassName = ""
					ctx.IsPrivilegedAccount = true
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMImportNewNet = true
						config.Features.VMResizeCPUMemory = false
					})
				},
				validate: doValidateWithMsg(
					field.Invalid(field.NewPath("spec", "className"), "", apivalidation.FieldImmutableErrorMsg).Error(),
				),
			},
		),
		Entry("require spec.className for unprivileged user when FSS_RESIZE_CPU is disabled & FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET is enabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.ClassName = ""
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMImportNewNet = true
						config.Features.VMResizeCPUMemory = false
					})
				},
				validate: doValidateWithMsg(
					field.Invalid(field.NewPath("spec", "className"), "", apivalidation.FieldImmutableErrorMsg).Error(),
				),
			},
		),

		//
		// RESIZE_CPU is enabled, FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET is disabled
		//
		Entry("require spec.className for privileged user when FSS_RESIZE_CPU is enabled & FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET is disabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.ClassName = ""
					ctx.IsPrivilegedAccount = true
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMImportNewNet = false
						config.Features.VMResizeCPUMemory = true
					})
				},
				validate: doValidateWithMsg(
					field.Required(field.NewPath("spec", "className"), "").Error(),
				),
			},
		),
		Entry("require spec.className for unprivileged user when FSS_RESIZE_CPU is enabled & FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET is disabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.ClassName = ""
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMImportNewNet = false
						config.Features.VMResizeCPUMemory = true
					})
				},
				validate: doValidateWithMsg(
					field.Required(field.NewPath("spec", "className"), "").Error(),
				),
			},
		),

		//
		// RESIZE_CPU is enabled, FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET is enabled
		//
		Entry("allow empty spec.className for privileged user when FSS_RESIZE_CPU & FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET are enabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.ClassName = ""
					ctx.IsPrivilegedAccount = true
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMImportNewNet = true
						config.Features.VMResizeCPUMemory = true
					})
				},
				expectAllowed: true,
			},
		),
		Entry("require spec.className for unprivileged user when FSS_RESIZE_CPU & FSS_WCP_MOBILITY_VM_IMPORT_NEW_NET are enabled",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.vm.Spec.ClassName = ""
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMImportNewNet = true
						config.Features.VMResizeCPUMemory = true
					})
				},
				validate: doValidateWithMsg(
					field.Required(field.NewPath("spec", "className"), "").Error(),
				),
			},
		),
	)

	Context("Network", func() {

		DescribeTable("network update", doTest,
			Entry("allow Network go from nil to not-nil",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.Network = nil
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{}
					},
					expectAllowed: true,
				},
			),
			Entry("allow Network go from not-nil to nil",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{}
						ctx.vm.Spec.Network = nil
					},
					expectAllowed: true,
				},
			),
		)

		Context("MutableNetworks is disabled", func() {

			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.MutableNetworks = false
				})
			})

			DescribeTable("disallow updates", doTest,
				Entry("disallow adding Network Interface",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.oldVM.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
								Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
									{
										Name: "eth0",
									},
								},
							}
							ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
								Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
									{
										Name: "eth0",
									},
									{
										Name: "eth1",
									},
								},
							}
						},
						validate: doValidateWithMsg(`spec.network.interfaces: Forbidden: network interfaces cannot be added or removed`),
					},
				),
				Entry("disallow Network Interface Name change",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.oldVM.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
								Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
									{
										Name: "eth0",
									},
								},
							}
							ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
								Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
									{
										Name: "eth1",
									},
								},
							}
						},
						validate: doValidateWithMsg(`spec.network.interfaces[0].name: Forbidden: field is immutable`),
					},
				),
				Entry("disallow Network Interface Network ref change",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.oldVM.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
								Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
									{
										Name:    "eth0",
										Network: &common.PartialObjectRef{Name: "net1"},
									},
								},
							}
							ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
								Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
									{
										Name:    "eth0",
										Network: &common.PartialObjectRef{Name: "net99"},
									},
								},
							}
						},
						validate: doValidateWithMsg(`spec.network.interfaces[0].network: Forbidden: field is immutable`),
					},
				),
				Entry("disallow Network Interface MAC address change",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.oldVM.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
								Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
									{
										Name: "eth0",
										Network: &common.PartialObjectRef{
											TypeMeta: metav1.TypeMeta{
												APIVersion: "crd.nsx.vmware.com/v1alpha1",
											},
											Name: "net1",
										},
										MACAddr: "foo",
									},
								},
							}
							ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
								Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
									{
										Name: "eth0",
										Network: &common.PartialObjectRef{
											TypeMeta: metav1.TypeMeta{
												APIVersion: "crd.nsx.vmware.com/v1alpha1",
											},
											Name: "net1",
										},
										MACAddr: "bar",
									},
								},
							}
						},
						validate: doValidateWithMsg(`spec.network.interfaces[0].macAddr: Invalid value: "bar": field is immutable`),
					},
				),
			)

			DescribeTable("allow updates", doTest,
				Entry("allow Network Interface port setting name to be set",
					testParams{
						setup:         portSettingNameUpdateSetup("", "my-port-setting"),
						expectAllowed: true,
					},
				),
				Entry("allow Network Interface port setting name to be changed",
					testParams{
						setup:         portSettingNameUpdateSetup("my-port-setting", "other-port-setting"),
						expectAllowed: true,
					},
				),
				Entry("allow Network Interface port setting name to be cleared",
					testParams{
						setup:         portSettingNameUpdateSetup("my-port-setting", ""),
						expectAllowed: true,
					},
				),
			)
		})

		Context("MutableNetworks is enabled", func() {

			BeforeEach(func() {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.MutableNetworks = true
				})
			})

			DescribeTable("allow updates", doTest,

				Entry("allow adding Network Interface",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
								config.Features.MutableNetworks = true
							})

							ctx.oldVM.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
								Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
									{
										Name: "eth0",
									},
								},
							}
							ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
								Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
									{
										Name: "eth0",
									},
									{
										Name: "eth1",
									},
								},
							}
						},
						expectAllowed: true,
					},
				),
				Entry("allow Network Interface Network ref change",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
								config.Features.MutableNetworks = true
							})

							ctx.oldVM.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
								Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
									{
										Name:    "eth0",
										Network: &common.PartialObjectRef{Name: "net1"},
									},
								},
							}
							ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
								Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
									{
										Name:    "eth0",
										Network: &common.PartialObjectRef{Name: "net99"},
									},
								},
							}
						},
						expectAllowed: true,
					},
				),

				Entry("disallow Network Interface MAC address change",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
								config.Features.MutableNetworks = true
							})

							ctx.oldVM.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
								Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
									{
										Name: "eth0",
										Network: &common.PartialObjectRef{
											TypeMeta: metav1.TypeMeta{
												APIVersion: "crd.nsx.vmware.com/v1alpha1",
											},
											Name: "net1",
										},
										MACAddr: "foo",
									},
									{
										Name: "eth42",
										Network: &common.PartialObjectRef{
											TypeMeta: metav1.TypeMeta{
												APIVersion: "crd.nsx.vmware.com/v1alpha1",
											},
											Name: "net1",
										},
										MACAddr: "unchanged",
									},
									{
										Name: "eth99",
										Network: &common.PartialObjectRef{
											TypeMeta: metav1.TypeMeta{
												APIVersion: "crd.nsx.vmware.com/v1alpha1",
											},
											Name: "net1",
										},
									},
								},
							}
							ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
								Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
									{
										Name: "eth0",
										Network: &common.PartialObjectRef{
											TypeMeta: metav1.TypeMeta{
												APIVersion: "crd.nsx.vmware.com/v1alpha1",
											},
											Name: "net1",
										},
										MACAddr: "bar",
									},
									{
										Name: "eth42",
										Network: &common.PartialObjectRef{
											TypeMeta: metav1.TypeMeta{
												APIVersion: "crd.nsx.vmware.com/v1alpha1",
											},
											Name: "net1",
										},
										MACAddr: "unchanged",
									},
									{
										Name: "eth99",
										Network: &common.PartialObjectRef{
											TypeMeta: metav1.TypeMeta{
												APIVersion: "crd.nsx.vmware.com/v1alpha1",
											},
											Name: "net1",
										},
										MACAddr: "my-new-mac",
									},
								},
							}
						},
						validate: doValidateWithMsg(
							`spec.network.interfaces[0].macAddr: Invalid value: "bar": field is immutable`,
							`spec.network.interfaces[2].macAddr: Invalid value: "my-new-mac": field is immutable`),
					},
				),

				Entry("allow Network Interface port setting name to be set",
					testParams{
						setup:         portSettingNameUpdateSetup("", "my-port-setting"),
						expectAllowed: true,
					},
				),

				Entry("allow Network Interface port setting name to be changed",
					testParams{
						setup:         portSettingNameUpdateSetup("my-port-setting", "other-port-setting"),
						expectAllowed: true,
					},
				),

				Entry("allow Network Interface port setting name to be cleared",
					testParams{
						setup:         portSettingNameUpdateSetup("my-port-setting", ""),
						expectAllowed: true,
					},
				),
			)
		})
	})

	Context("check.vmoperator.vmware.com", func() {

		DescribeTable("poweron.check.vmoperator.vmware.com", doTest,

			Entry("allow adding annotation for privileged user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = true
						ctx.oldVM.Annotations = map[string]string{}
						ctx.vm.Annotations = map[string]string{
							vmopv1.CheckAnnotationPowerOn + "/" + "app1": "reason",
						}
					},
					expectAllowed: true,
				},
			),

			Entry("allow deleting annotation for privileged user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = true
						ctx.oldVM.Annotations = map[string]string{
							vmopv1.CheckAnnotationPowerOn + "/" + "app1": "reason",
						}
						ctx.vm.Annotations = map[string]string{}
					},
					expectAllowed: true,
				},
			),

			Entry("allow modifying annotation for privileged user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = true
						ctx.oldVM.Annotations = map[string]string{
							vmopv1.CheckAnnotationPowerOn + "/" + "app1": "reason",
						}
						ctx.vm.Annotations = map[string]string{
							vmopv1.CheckAnnotationPowerOn + "/" + "app1": "reason1",
						}
					},
					expectAllowed: true,
				},
			),

			Entry("disallow adding annotation for non-privileged user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = false
						ctx.oldVM.Annotations = map[string]string{}
						ctx.vm.Annotations = map[string]string{
							vmopv1.CheckAnnotationPowerOn + "/" + "app1": "reason",
						}
					},
					validate: doValidateWithMsg(
						`metadata.annotations.poweron.check.vmoperator.vmware.com/app1: Forbidden: adding this annotation is restricted to privileged users`,
					),
					expectAllowed: false,
				},
			),

			Entry("disallow deleting annotation for non-privileged user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = false
						ctx.oldVM.Annotations = map[string]string{
							vmopv1.CheckAnnotationPowerOn + "/" + "app1": "reason",
						}
						ctx.vm.Annotations = map[string]string{}
					},
					validate: doValidateWithMsg(
						`metadata.annotations.poweron.check.vmoperator.vmware.com/app1: Forbidden: removing this annotation is restricted to privileged users`,
					),
					expectAllowed: false,
				},
			),

			Entry("disallow modifying annotation for non-privileged user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = false
						ctx.oldVM.Annotations = map[string]string{
							vmopv1.CheckAnnotationPowerOn + "/" + "app1": "reason",
						}
						ctx.vm.Annotations = map[string]string{
							vmopv1.CheckAnnotationPowerOn + "/" + "app1": "reason1",
						}
					},
					validate: doValidateWithMsg(
						`metadata.annotations.poweron.check.vmoperator.vmware.com/app1: Forbidden: modifying this annotation is restricted to privileged users`,
					),
					expectAllowed: false,
				},
			),

			Entry("disallow adding one annotation for non-privileged user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = false
						ctx.oldVM.Annotations = map[string]string{
							vmopv1.CheckAnnotationPowerOn + "/" + "app1": "reason",
						}
						ctx.vm.Annotations = map[string]string{
							vmopv1.CheckAnnotationPowerOn + "/" + "app1": "reason",
							vmopv1.CheckAnnotationPowerOn + "/" + "app2": "reason",
						}
					},
					validate: doValidateWithMsg(
						`metadata.annotations.poweron.check.vmoperator.vmware.com/app2: Forbidden: adding this annotation is restricted to privileged users`,
					),
					expectAllowed: false,
				},
			),

			Entry("disallow deleting one annotation for non-privileged user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = false
						ctx.oldVM.Annotations = map[string]string{
							vmopv1.CheckAnnotationPowerOn + "/" + "app1": "reason",
							vmopv1.CheckAnnotationPowerOn + "/" + "app2": "reason",
						}
						ctx.vm.Annotations = map[string]string{
							vmopv1.CheckAnnotationPowerOn + "/" + "app1": "reason",
						}
					},
					validate: doValidateWithMsg(
						`metadata.annotations.poweron.check.vmoperator.vmware.com/app2: Forbidden: removing this annotation is restricted to privileged users`,
					),
					expectAllowed: false,
				},
			),

			Entry("disallow modifying one annotation for non-privileged user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = false
						ctx.oldVM.Annotations = map[string]string{
							vmopv1.CheckAnnotationPowerOn + "/" + "app1": "reason",
							vmopv1.CheckAnnotationPowerOn + "/" + "app2": "reason",
						}
						ctx.vm.Annotations = map[string]string{
							vmopv1.CheckAnnotationPowerOn + "/" + "app1": "reason",
							vmopv1.CheckAnnotationPowerOn + "/" + "app2": "reason1",
						}
					},
					validate: doValidateWithMsg(
						`metadata.annotations.poweron.check.vmoperator.vmware.com/app2: Forbidden: modifying this annotation is restricted to privileged users`,
					),
					expectAllowed: false,
				},
			),
		)

		DescribeTable("delete.check.vmoperator.vmware.com", doTest,

			Entry("allow adding annotation for privileged user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = true
						ctx.oldVM.Annotations = map[string]string{}
						ctx.vm.Annotations = map[string]string{
							vmopv1.CheckAnnotationDelete + "/" + "app1": "reason",
						}
					},
					expectAllowed: true,
				},
			),

			Entry("allow deleting annotation for privileged user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = true
						ctx.oldVM.Annotations = map[string]string{
							vmopv1.CheckAnnotationDelete + "/" + "app1": "reason",
						}
						ctx.vm.Annotations = map[string]string{}
					},
					expectAllowed: true,
				},
			),

			Entry("allow modifying annotation for privileged user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = true
						ctx.oldVM.Annotations = map[string]string{
							vmopv1.CheckAnnotationDelete + "/" + "app1": "reason",
						}
						ctx.vm.Annotations = map[string]string{
							vmopv1.CheckAnnotationDelete + "/" + "app1": "reason1",
						}
					},
					expectAllowed: true,
				},
			),

			Entry("disallow adding annotation for non-privileged user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = false
						ctx.oldVM.Annotations = map[string]string{}
						ctx.vm.Annotations = map[string]string{
							vmopv1.CheckAnnotationDelete + "/" + "app1": "reason",
						}
					},
					validate: doValidateWithMsg(
						`metadata.annotations.delete.check.vmoperator.vmware.com/app1: Forbidden: adding this annotation is restricted to privileged users`,
					),
					expectAllowed: false,
				},
			),

			Entry("disallow deleting annotation for non-privileged user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = false
						ctx.oldVM.Annotations = map[string]string{
							vmopv1.CheckAnnotationDelete + "/" + "app1": "reason",
						}
						ctx.vm.Annotations = map[string]string{}
					},
					validate: doValidateWithMsg(
						`metadata.annotations.delete.check.vmoperator.vmware.com/app1: Forbidden: removing this annotation is restricted to privileged users`,
					),
					expectAllowed: false,
				},
			),

			Entry("disallow modifying annotation for non-privileged user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = false
						ctx.oldVM.Annotations = map[string]string{
							vmopv1.CheckAnnotationDelete + "/" + "app1": "reason",
						}
						ctx.vm.Annotations = map[string]string{
							vmopv1.CheckAnnotationDelete + "/" + "app1": "reason1",
						}
					},
					validate: doValidateWithMsg(
						`metadata.annotations.delete.check.vmoperator.vmware.com/app1: Forbidden: modifying this annotation is restricted to privileged users`,
					),
					expectAllowed: false,
				},
			),

			Entry("disallow adding one annotation for non-privileged user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = false
						ctx.oldVM.Annotations = map[string]string{
							vmopv1.CheckAnnotationDelete + "/" + "app1": "reason",
						}
						ctx.vm.Annotations = map[string]string{
							vmopv1.CheckAnnotationDelete + "/" + "app1": "reason",
							vmopv1.CheckAnnotationDelete + "/" + "app2": "reason",
						}
					},
					validate: doValidateWithMsg(
						`metadata.annotations.delete.check.vmoperator.vmware.com/app2: Forbidden: adding this annotation is restricted to privileged users`,
					),
					expectAllowed: false,
				},
			),

			Entry("disallow deleting one annotation for non-privileged user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = false
						ctx.oldVM.Annotations = map[string]string{
							vmopv1.CheckAnnotationDelete + "/" + "app1": "reason",
							vmopv1.CheckAnnotationDelete + "/" + "app2": "reason",
						}
						ctx.vm.Annotations = map[string]string{
							vmopv1.CheckAnnotationDelete + "/" + "app1": "reason",
						}
					},
					validate: doValidateWithMsg(
						`metadata.annotations.delete.check.vmoperator.vmware.com/app2: Forbidden: removing this annotation is restricted to privileged users`,
					),
					expectAllowed: false,
				},
			),

			Entry("disallow modifying one annotation for non-privileged user",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.IsPrivilegedAccount = false
						ctx.oldVM.Annotations = map[string]string{
							vmopv1.CheckAnnotationDelete + "/" + "app1": "reason",
							vmopv1.CheckAnnotationDelete + "/" + "app2": "reason",
						}
						ctx.vm.Annotations = map[string]string{
							vmopv1.CheckAnnotationDelete + "/" + "app1": "reason",
							vmopv1.CheckAnnotationDelete + "/" + "app2": "reason1",
						}
					},
					validate: doValidateWithMsg(
						`metadata.annotations.delete.check.vmoperator.vmware.com/app2: Forbidden: modifying this annotation is restricted to privileged users`,
					),
					expectAllowed: false,
				},
			),
		)
	})

	DescribeTable("Schema upgrade", doTest,

		Entry("disallow adding upgradedToBuildVersion annotation for non VM Op service account / system:masters",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.IsPrivilegedAccount = true
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.PrivilegedUsers = fake
					})
					ctx.UserInfo.Username = fake
					ctx.oldVM.Annotations = map[string]string{}
					ctx.vm.Annotations = map[string]string{
						pkgconst.UpgradedToBuildVersionAnnotationKey: fake,
					}
				},
				skipBypassUpgradeCheck: true,
				validate: doValidateWithMsg(
					`metadata.annotations[vmoperator.vmware.com/upgraded-to-build-version]: Forbidden: modifying this annotation is restricted to privileged users`,
				),
			},
		),

		Entry("disallow adding upgradedToSchemaVersion annotation for non VM Op service account / system:masters",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.IsPrivilegedAccount = true
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.PrivilegedUsers = fake
					})
					ctx.UserInfo.Username = fake
					ctx.oldVM.Annotations = map[string]string{}
					ctx.vm.Annotations = map[string]string{
						pkgconst.UpgradedToSchemaVersionAnnotationKey: fake,
					}
				},
				skipBypassUpgradeCheck: true,
				validate: doValidateWithMsg(
					`metadata.annotations[vmoperator.vmware.com/upgraded-to-schema-version]: Forbidden: modifying this annotation is restricted to privileged users`,
				),
			},
		),

		Entry("allow adding upgradedToBuildVersion annotation for VM Op service account",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.IsPrivilegedAccount = false
					ctx.UserInfo.Username = strings.Join(
						[]string{
							"system",
							"serviceaccount",
							ctx.Namespace,
							ctx.ServiceAccountName,
						}, ":")
					ctx.oldVM.Annotations = map[string]string{}
					ctx.vm.Annotations = map[string]string{
						pkgconst.UpgradedToBuildVersionAnnotationKey: fake,
					}
				},
				skipBypassUpgradeCheck: true,
				expectAllowed:          true,
			},
		),

		Entry("allow adding upgradedToSchemaVersion annotation for VM Op service account",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.IsPrivilegedAccount = false
					ctx.UserInfo.Username = strings.Join(
						[]string{
							"system",
							"serviceaccount",
							ctx.Namespace,
							ctx.ServiceAccountName,
						}, ":")
					ctx.oldVM.Annotations = map[string]string{}
					ctx.vm.Annotations = map[string]string{
						pkgconst.UpgradedToSchemaVersionAnnotationKey: fake,
					}
				},
				skipBypassUpgradeCheck: true,
				expectAllowed:          true,
			},
		),

		Entry("allow adding upgradedToBuildVersion annotation for system:masters",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.IsPrivilegedAccount = false
					ctx.UserInfo.Groups = []string{"system:masters"}
					ctx.oldVM.Annotations = map[string]string{}
					ctx.vm.Annotations = map[string]string{
						pkgconst.UpgradedToBuildVersionAnnotationKey: fake,
					}
				},
				skipBypassUpgradeCheck: true,
				expectAllowed:          true,
			},
		),

		Entry("allow adding upgradedToSchemaVersion annotation for system:masters",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.IsPrivilegedAccount = false
					ctx.UserInfo.Groups = []string{"system:masters"}
					ctx.oldVM.Annotations = map[string]string{}
					ctx.vm.Annotations = map[string]string{
						pkgconst.UpgradedToSchemaVersionAnnotationKey: fake,
					}
				},
				skipBypassUpgradeCheck: true,
				expectAllowed:          true,
			},
		),

		Entry("disallow adding upgradedToFeatureVersion annotation for non VM Op service account / system:masters",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.IsPrivilegedAccount = true
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.PrivilegedUsers = fake
					})
					ctx.UserInfo.Username = fake
					ctx.oldVM.Annotations = map[string]string{}
					ctx.vm.Annotations = map[string]string{
						pkgconst.UpgradedToFeatureVersionAnnotationKey: fake,
					}
				},
				skipBypassUpgradeCheck: true,
				validate: doValidateWithMsg(
					`metadata.annotations[vmoperator.vmware.com/upgraded-to-feature-version]: Forbidden: modifying this annotation is restricted to privileged users`,
				),
			},
		),

		Entry("allow adding upgradedToFeatureVersion annotation for VM Op service account",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.IsPrivilegedAccount = false
					ctx.UserInfo.Username = strings.Join(
						[]string{
							"system",
							"serviceaccount",
							ctx.Namespace,
							ctx.ServiceAccountName,
						}, ":")
					ctx.oldVM.Annotations = map[string]string{}
					ctx.vm.Annotations = map[string]string{
						pkgconst.UpgradedToFeatureVersionAnnotationKey: fake,
					}
				},
				skipBypassUpgradeCheck: true,
				expectAllowed:          true,
			},
		),

		Entry("allow adding upgradedToFeatureVersion annotation for system:masters",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.IsPrivilegedAccount = false
					ctx.UserInfo.Groups = []string{"system:masters"}
					ctx.oldVM.Annotations = map[string]string{}
					ctx.vm.Annotations = map[string]string{
						pkgconst.UpgradedToFeatureVersionAnnotationKey: fake,
					}
				},
				skipBypassUpgradeCheck: true,
				expectAllowed:          true,
			},
		),

		Entry("disallow BiosUUID change when upgradedToBuildVersion annotation is missing",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.BuildVersion = fake
					})
					ctx.oldVM.Annotations = map[string]string{}
					ctx.vm.Annotations = map[string]string{}
					// Change a field that is validated during schema upgrade
					ctx.vm.Spec.BiosUUID = "new-bios-uuid"
				},
				skipBypassUpgradeCheck: true,
				expectAllowed:          false,
				validate: doValidateWithMsg(
					`spec.biosUUID: Forbidden: modifying this VM is not allowed until it is upgraded`,
				),
			},
		),

		Entry("disallow IDEControllers change when upgradedToSchemaVersion annotation is missing",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMSharedDisks = true
					})
					ctx.oldVM.Annotations = map[string]string{}
					ctx.vm.Annotations = map[string]string{}
					// Change a field that is validated during schema upgrade
					if ctx.vm.Spec.Hardware == nil {
						ctx.vm.Spec.Hardware = &vmopv1.VirtualMachineHardwareSpec{}
					}
					// we have two IDE controllers by default.
					ctx.vm.Spec.Hardware.IDEControllers = []vmopv1.IDEControllerSpec{}
				},
				skipBypassUpgradeCheck: true,
				expectAllowed:          false,
				validate: doValidateWithMsg(
					`spec.hardware.ideControllers: Forbidden: modifying this VM is not allowed until it is upgraded`,
				),
			},
		),

		Entry("allow update when both VMs have nil Hardware",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMSharedDisks = true
					})
					ctx.oldVM.Annotations = map[string]string{}
					ctx.vm.Annotations = map[string]string{}
					// Remove volumes to avoid volume-controller validation
					ctx.oldVM.Spec.Volumes = nil
					ctx.vm.Spec.Volumes = nil

					ctx.oldVM.Spec.Hardware = nil
					ctx.vm.Spec.Hardware = nil
				},
				skipBypassUpgradeCheck: true,
				expectAllowed:          true,
			},
		),

		Entry("allow change to unrestricted field when upgradedToBuildVersion annotation is missing",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.BuildVersion = fake
					})
					ctx.oldVM.Annotations = map[string]string{}
					ctx.vm.Annotations = map[string]string{}
					// Change a field that is NOT validated during schema upgrade
					ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateSuspended
				},
				skipBypassUpgradeCheck: true,
				expectAllowed:          true,
			},
		),

		Entry("allow change when both annotations are present",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.BuildVersion = fake
					})
					ctx.oldVM.Annotations = map[string]string{
						pkgconst.UpgradedToBuildVersionAnnotationKey:  fake,
						pkgconst.UpgradedToSchemaVersionAnnotationKey: vmopv1.GroupVersion.Version,
					}
					ctx.vm.Annotations = map[string]string{
						pkgconst.UpgradedToBuildVersionAnnotationKey:  fake,
						pkgconst.UpgradedToSchemaVersionAnnotationKey: vmopv1.GroupVersion.Version,
					}
				},
				skipBypassUpgradeCheck: true,
				expectAllowed:          true,
			},
		),

		Entry("allow anyone to delete upgradedToBuildVersion",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.BuildVersion = fake
					})
					ctx.oldVM.Annotations = map[string]string{
						pkgconst.UpgradedToBuildVersionAnnotationKey:  fake,
						pkgconst.UpgradedToSchemaVersionAnnotationKey: vmopv1.GroupVersion.Version,
					}
					ctx.vm.Annotations = map[string]string{
						pkgconst.UpgradedToSchemaVersionAnnotationKey: vmopv1.GroupVersion.Version,
					}
				},
				skipBypassUpgradeCheck: true,
				expectAllowed:          true,
			},
		),

		Entry("allow anyone to delete upgradedToSchemaVersion",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.BuildVersion = fake
					})
					ctx.oldVM.Annotations = map[string]string{
						pkgconst.UpgradedToBuildVersionAnnotationKey:  fake,
						pkgconst.UpgradedToSchemaVersionAnnotationKey: vmopv1.GroupVersion.Version,
					}
					ctx.vm.Annotations = map[string]string{
						pkgconst.UpgradedToBuildVersionAnnotationKey: fake,
					}
				},
				skipBypassUpgradeCheck: true,
				expectAllowed:          true,
			},
		),

		Entry("allow anyone to delete upgradedToFeatureVersion",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.BuildVersion = fake
					})
					ctx.oldVM.Annotations = map[string]string{
						pkgconst.UpgradedToBuildVersionAnnotationKey:   fake,
						pkgconst.UpgradedToSchemaVersionAnnotationKey:  vmopv1.GroupVersion.Version,
						pkgconst.UpgradedToFeatureVersionAnnotationKey: "1",
					}
					ctx.vm.Annotations = map[string]string{
						pkgconst.UpgradedToBuildVersionAnnotationKey:  fake,
						pkgconst.UpgradedToSchemaVersionAnnotationKey: vmopv1.GroupVersion.Version,
					}
				},
				skipBypassUpgradeCheck: true,
				expectAllowed:          true,
			},
		),

		Entry("disallow spec.advanced vmx field change when VMServiceClasslessVM and not yet upgraded",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMServiceClasslessVM = true
					})
					ctx.oldVM.Annotations = map[string]string{}
					ctx.vm.Annotations = map[string]string{}
					ctx.oldVM.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{}
					ctx.vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
						PreferHTEnabled: ptr.To(true),
					}
				},
				skipBypassUpgradeCheck: true,
				expectAllowed:          false,
				validate: doValidateWithMsg(
					`spec.advanced.preferHtEnabled: Forbidden: modifying this VM is not allowed until it is upgraded`,
				),
			},
		),

		Entry("disallow spec.advanced slice vmx field change when VMServiceClasslessVM and not yet upgraded",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMServiceClasslessVM = true
					})
					ctx.oldVM.Annotations = map[string]string{}
					ctx.vm.Annotations = map[string]string{}
					ctx.oldVM.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{}
					ctx.vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
						PNUMANodeAffinity: []int32{0, 1},
					}
				},
				skipBypassUpgradeCheck: true,
				expectAllowed:          false,
				validate: doValidateWithMsg(
					`spec.advanced.pnumaNodeAffinity: Forbidden: modifying this VM is not allowed until it is upgraded`,
				),
			},
		),

		Entry("allow spec.advanced.extraConfig change when VMServiceClasslessVM and not yet upgraded",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMServiceClasslessVM = true
					})
					ctx.oldVM.Annotations = map[string]string{}
					ctx.vm.Annotations = map[string]string{}
					ctx.oldVM.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{}
					ctx.vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
						ExtraConfig: []common.KeyValuePair{
							{Key: "user.mykey", Value: "myvalue"},
						},
					}
				},
				skipBypassUpgradeCheck: true,
				expectAllowed:          true,
			},
		),

		Entry("disallow interfaces[i].type change when VMServiceClasslessVM and not yet upgraded",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMServiceClasslessVM = true
					})
					ctx.oldVM.Annotations = map[string]string{}
					ctx.vm.Annotations = map[string]string{}
					if ctx.oldVM.Spec.Network == nil {
						ctx.oldVM.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{}
					}
					ctx.oldVM.Spec.Network.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{Name: "eth0"},
					}
					if ctx.vm.Spec.Network == nil {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{}
					}
					ctx.vm.Spec.Network.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{Name: "eth0", Type: vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3},
					}
				},
				skipBypassUpgradeCheck: true,
				expectAllowed:          false,
				validate: doValidateWithMsg(
					`spec.network.interfaces: Forbidden: modifying this VM is not allowed until it is upgraded`,
				),
			},
		),

		Entry("disallow interfaces[i].vmxnet3 change when VMServiceClasslessVM and not yet upgraded",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMServiceClasslessVM = true
					})
					ctx.oldVM.Annotations = map[string]string{}
					ctx.vm.Annotations = map[string]string{}
					if ctx.oldVM.Spec.Network == nil {
						ctx.oldVM.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{}
					}
					ctx.oldVM.Spec.Network.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{Name: "eth0", Type: vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3},
					}
					if ctx.vm.Spec.Network == nil {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{}
					}
					ctx.vm.Spec.Network.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{
							Name: "eth0",
							Type: vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3,
							VMXNet3: &vmopv1.VirtualMachineNetworkInterfaceVMXNet3Spec{
								UPTv2Enabled: ptr.To(true),
							},
						},
					}
				},
				skipBypassUpgradeCheck: true,
				expectAllowed:          false,
				validate: doValidateWithMsg(
					`spec.network.interfaces: Forbidden: modifying this VM is not allowed until it is upgraded`,
				),
			},
		),

		Entry("disallow interfaces[i].vnumaNodeID change when VMServiceClasslessVM and not yet upgraded",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMServiceClasslessVM = true
					})
					ctx.oldVM.Annotations = map[string]string{}
					ctx.vm.Annotations = map[string]string{}
					if ctx.oldVM.Spec.Network == nil {
						ctx.oldVM.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{}
					}
					ctx.oldVM.Spec.Network.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{Name: "eth0"},
					}
					if ctx.vm.Spec.Network == nil {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{}
					}
					ctx.vm.Spec.Network.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{Name: "eth0", VNUMANodeID: ptr.To(int32(1))},
					}
				},
				skipBypassUpgradeCheck: true,
				expectAllowed:          false,
				validate: doValidateWithMsg(
					`spec.network.interfaces: Forbidden: modifying this VM is not allowed until it is upgraded`,
				),
			},
		),

		Entry("disallow any interface field change (including non-backfilled fields) when VMServiceClasslessVM and not yet upgraded",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMServiceClasslessVM = true
					})
					ctx.oldVM.Annotations = map[string]string{}
					ctx.vm.Annotations = map[string]string{}
					if ctx.oldVM.Spec.Network == nil {
						ctx.oldVM.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{}
					}
					ctx.oldVM.Spec.Network.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{Name: "eth0"},
					}
					if ctx.vm.Spec.Network == nil {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{}
					}
					// DHCP4 is not a backfilled field but the entire interfaces
					// slice must be unchanged during the upgrade window.
					ctx.vm.Spec.Network.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{Name: "eth0", DHCP4: ptr.To(true)},
					}
				},
				skipBypassUpgradeCheck: true,
				expectAllowed:          false,
				validate: doValidateWithMsg(
					`spec.network.interfaces: Forbidden: modifying this VM is not allowed until it is upgraded`,
				),
			},
		),

		Entry("disallow interfaces change when VMNetworkUnitNumbers and not yet upgraded",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMNetworkUnitNumbers = true
					})
					ctx.oldVM.Annotations = map[string]string{}
					ctx.vm.Annotations = map[string]string{}
					// A Type (not unitNumber) change isolates this guard from
					// validateNICUnitNumbers, whose flag-off rule only rejects
					// new/changed unitNumber values and whose powered-on rules
					// are skipped for a not-upgraded oldVM.
					if ctx.oldVM.Spec.Network == nil {
						ctx.oldVM.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{}
					}
					ctx.oldVM.Spec.Network.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{Name: "eth0"},
					}
					if ctx.vm.Spec.Network == nil {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{}
					}
					ctx.vm.Spec.Network.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{Name: "eth0", Type: vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3},
					}
				},
				skipBypassUpgradeCheck: true,
				expectAllowed:          false,
				validate: doValidateWithMsg(
					`spec.network.interfaces: Forbidden: modifying this VM is not allowed until it is upgraded`,
				),
			},
		),

		Entry("allow interfaces change by VM Operator service account when VMNetworkUnitNumbers and not yet upgraded",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					// Simulate the VM Operator service account: the schema-upgrade
					// backfill records observed NIC unit numbers into the spec
					// through this account, and validateSchemaUpgrade bypasses the
					// not-upgraded field guards for it.
					ctx.WebhookContext.Namespace = "vm-operator-system"
					ctx.WebhookContext.ServiceAccountName = "vm-operator"
					ctx.UserInfo.Username = "system:serviceaccount:vm-operator-system:vm-operator"
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMNetworkUnitNumbers = true
					})
					ctx.oldVM.Annotations = map[string]string{}
					ctx.vm.Annotations = map[string]string{}
					if ctx.oldVM.Spec.Network == nil {
						ctx.oldVM.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{}
					}
					ctx.oldVM.Spec.Network.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{Name: "eth0"},
					}
					if ctx.vm.Spec.Network == nil {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{}
					}
					ctx.vm.Spec.Network.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{Name: "eth0", Type: vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3},
					}
				},
				skipBypassUpgradeCheck: true,
				expectAllowed:          true,
			},
		),

		Entry("allow interfaces change when upgraded with VMNetworkUnitNumbers",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMNetworkUnitNumbers = true
					})
					// Re-stamp the upgrade annotations now that the activated
					// feature version includes the NIC bit, so the VMs read as
					// upgraded and normal validation applies to the change.
					bypassUpgradeCheck(&ctx.Context, ctx.vm, ctx.oldVM)
					ctx.vm.Spec.Network.Interfaces[0].Type = vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3
				},
				skipBypassUpgradeCheck: true,
				expectAllowed:          true,
			},
		),

		Entry("allow interfaces change when VMNetworkUnitNumbers and VMServiceClasslessVM are disabled and not yet upgraded",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					ctx.IsPrivilegedAccount = false
					pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
						config.Features.VMNetworkUnitNumbers = false
						config.Features.VMServiceClasslessVM = false
					})
					ctx.oldVM.Annotations = map[string]string{}
					ctx.vm.Annotations = map[string]string{}
					if ctx.oldVM.Spec.Network == nil {
						ctx.oldVM.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{}
					}
					ctx.oldVM.Spec.Network.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{Name: "eth0"},
					}
					if ctx.vm.Spec.Network == nil {
						ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{}
					}
					ctx.vm.Spec.Network.Interfaces = []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{Name: "eth0", Type: vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3},
					}
				},
				skipBypassUpgradeCheck: true,
				expectAllowed:          true,
			},
		),
	)

	Context("Snapshots", func() {
		snapshotPath := field.NewPath("spec", "currentSnapshotName")

		DescribeTable("currentSnapshot", doTest,
			Entry("when the VirtualSnapshot exists",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						vmSnapshot := builder.DummyVirtualMachineSnapshot(
							ctx.vm.Namespace,
							"dummy-vm-snapshot",
							ctx.vm.Name,
						)

						ctx.vm.Spec.CurrentSnapshotName = vmSnapshot.ObjectMeta.Name
					},
					expectAllowed: true,
				},
			),
			Entry("when the currentSnapshot Name is empty",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.CurrentSnapshotName = ""
					},
					validate:      nil, // Empty string is valid for CurrentSnapshot (means no revert)
					expectAllowed: true,
				},
			),
			Entry("when the VM is a VKS node attempting snapshot revert",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						vmSnapshot := builder.DummyVirtualMachineSnapshot(
							ctx.vm.Namespace,
							"dummy-vm-snapshot",
							ctx.vm.Name,
						)

						// Add CAPI labels to mark VM as VKS/TKG node
						if ctx.vm.Labels == nil {
							ctx.vm.Labels = make(map[string]string)
						}
						ctx.vm.Labels[kubeutil.CAPWClusterRoleLabelKey] = "worker"

						ctx.vm.Spec.CurrentSnapshotName = vmSnapshot.Name
					},
					validate: doValidateWithMsg(
						field.Forbidden(snapshotPath, "snapshot revert is not allowed for VKS nodes").Error(),
					),
					expectAllowed: false,
				},
			),
			Entry("when a VM is being reverted to a snapshot, revert should be rejected",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.CurrentSnapshotName = "new-snap"
						ctx.oldVM.Spec.CurrentSnapshotName = "old-snap"
					},
					validate: doValidateWithMsg(
						field.Forbidden(snapshotPath, "a snapshot revert is already in progress").Error(),
					),
					expectAllowed: false,
				},
			),
		)
	})

	Context("GroupName", func() {
		DescribeTable("validateGroupName", doTest,
			Entry("disallow spec.groupName when VM Groups feature is disabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.GroupName = dummyGroupName
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMGroups = false
						})
					},
					validate: func(response admission.Response) {
						Expect(string(response.Result.Reason)).To(Equal(field.Invalid(
							field.NewPath("spec", "groupName"),
							dummyGroupName,
							"the VM Groups feature is not enabled").Error()))
					},
					expectAllowed: false,
				},
			),
			Entry("allow spec.groupName when VM Groups feature is enabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.GroupName = dummyGroupName
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.VMGroups = true
						})
					},
					expectAllowed: true,
				},
			),
		)
	})

	unitTestsValidateUpdateAffinityAuthorization(doTest)
	unitTestsValidateUpdateAffinityUnchangedTerms(doTest)
	unitTestsValidateUpdateAffinityGate(doTest)
	Context("Affinity", func() {
		DescribeTable("Updates", doTest,
			Entry("Immutable",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Affinity = &vmopv1.AffinitySpec{
							VMAffinity: &vmopv1.VMAffinitySpec{
								RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"foo": "bar1",
											},
										},
									},
								},
							},
						}

						ctx.oldVM.Spec.Affinity = &vmopv1.AffinitySpec{
							VMAffinity: &vmopv1.VMAffinitySpec{
								RequiredDuringSchedulingPreferredDuringExecution: []vmopv1.VMAffinityTerm{
									{
										LabelSelector: &metav1.LabelSelector{
											MatchLabels: map[string]string{
												"foo": "bar2",
											},
										},
									},
								},
							},
						}
					},
					validate: doValidateWithMsg(`spec.affinity: Forbidden: updating Affinity is not allowed`),
				},
			),
		)
	})

	Context("Removable volumes", func() {
		DescribeTable("Updates", doTest,
			Entry("should allow volume removal when nil",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.Volumes[0].Removable = nil
						ctx.vm.Spec.Volumes = nil
					},
					expectAllowed: true,
				},
			),
			Entry("should allow volume removal when true",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.Volumes[0].Removable = ptr.To(true)
						ctx.vm.Spec.Volumes = nil
					},
					expectAllowed: true,
				},
			),
			Entry("should deny volume removal when false",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.Volumes[0].Removable = ptr.To(false)
						ctx.vm.Spec.Volumes = nil
					},
					validate: doValidateWithMsg(`spec.volumes[0]: Forbidden: cannot remove volume with removable=false`),
				},
			),
		)
	})

	Context("Volume PVC immutable fields", func() {
		BeforeEach(func() {
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.VMSharedDisks = true
			})
		})

		AfterEach(func() {
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.VMSharedDisks = false
			})
		})

		DescribeTable("Updates", doTest,
			Entry("should allow identical ApplicationType",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.Volumes[0].ApplicationType = vmopv1.VolumeApplicationTypeOracleRAC
						ctx.oldVM.Spec.Volumes[0].SharingMode = vmopv1.VolumeSharingModeMultiWriter
						ctx.oldVM.Spec.Volumes[0].DiskMode = vmopv1.VolumeDiskModeIndependentPersistent
						ctx.vm.Spec.Volumes[0] = *ctx.oldVM.Spec.Volumes[0].DeepCopy()
					},
					expectAllowed: true,
				},
			),
			Entry("should deny ApplicationType change",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.Volumes[0].ApplicationType = vmopv1.VolumeApplicationTypeOracleRAC
						ctx.vm.Spec.Volumes[0].ApplicationType = vmopv1.VolumeApplicationTypeMicrosoftWSFC
					},
					validate: doValidateWithMsg(`spec.volumes[0].applicationType: Invalid value: "MicrosoftWSFC": field is immutable`),
				},
			),
			Entry("should deny ControllerBusNumber change",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.Volumes[0].ControllerBusNumber = ptr.To(int32(0))
						ctx.vm.Spec.Volumes[0].ControllerBusNumber = ptr.To(int32(1))
					},
					validate: doValidateWithMsg(`spec.volumes[0].controllerBusNumber: Invalid value: 1: field is immutable`),
				},
			),
			Entry("should deny ControllerType change",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.Volumes[0].ControllerType = vmopv1.VirtualControllerTypeSCSI
						ctx.vm.Spec.Volumes[0].ControllerType = vmopv1.VirtualControllerTypeSATA
					},
					validate: doValidateWithMsg(`spec.volumes[0].controllerType: Invalid value: "SATA": field is immutable`),
				},
			),
			Entry("should deny DiskMode change",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.Volumes[0].DiskMode = vmopv1.VolumeDiskModePersistent
						ctx.vm.Spec.Volumes[0].DiskMode = vmopv1.VolumeDiskModeIndependentPersistent
					},
					validate: doValidateWithMsg(`spec.volumes[0].diskMode: Invalid value: "IndependentPersistent": field is immutable`),
				},
			),
			Entry("should deny SharingMode change",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.Volumes[0].SharingMode = vmopv1.VolumeSharingModeNone
						ctx.vm.Spec.Volumes[0].SharingMode = vmopv1.VolumeSharingModeMultiWriter
					},
					validate: doValidateWithMsg(`spec.volumes[0].sharingMode: Invalid value: "MultiWriter": field is immutable`),
				},
			),
			Entry("should deny UnitNumber change",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.Volumes[0].UnitNumber = ptr.To(int32(0))
						ctx.vm.Spec.Volumes[0].UnitNumber = ptr.To(int32(1))
					},
					validate: doValidateWithMsg(`spec.volumes[0].unitNumber: Invalid value: 1: field is immutable`),
				},
			),
			Entry("should allow when volume is replaced",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.oldVM.Spec.Volumes[0].Name = "old-vol"
						ctx.vm.Spec.Volumes[0].Name = "new-vol"
						ctx.oldVM.Spec.Volumes[0].ApplicationType = vmopv1.VolumeApplicationTypeOracleRAC
						ctx.oldVM.Spec.Volumes[0].SharingMode = vmopv1.VolumeSharingModeMultiWriter
						ctx.oldVM.Spec.Volumes[0].DiskMode = vmopv1.VolumeDiskModeIndependentPersistent

						ctx.vm.Spec.Volumes[0].ApplicationType = ""
						ctx.vm.Spec.Volumes[0].SharingMode = vmopv1.VolumeSharingModeNone
						ctx.vm.Spec.Volumes[0].DiskMode = vmopv1.VolumeDiskModeIndependentPersistent
					},
					expectAllowed: true,
				},
			),
		)
	})

	Context("Backfilled Volume validation", func() {
		DescribeTable("Updates", doTest,
			Entry("should deny removing a backfilled volume",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						// Create a backfilled volume (no PVC, but has target ID)
						backfilledVol := vmopv1.VirtualMachineVolume{
							Name:                "backfilled-vol",
							ControllerType:      vmopv1.VirtualControllerTypeSCSI,
							ControllerBusNumber: ptr.To(int32(0)),
							UnitNumber:          ptr.To(int32(1)),
							// No PersistentVolumeClaim
						}
						ctx.oldVM.Spec.Volumes = append(ctx.oldVM.Spec.Volumes, backfilledVol)
						// Remove it from new VM
						ctx.vm.Spec.Volumes = slices.DeleteFunc(ctx.vm.Spec.Volumes, func(v vmopv1.VirtualMachineVolume) bool {
							return v.Name == "backfilled-vol"
						})
					},
					expectAllowed: false,
					validate:      doValidateWithMsg("spec.volumes: Forbidden: backfilled-vol: removing volume backfilled from classic disk is not allowed"),
				},
			),
			Entry("should allow when backfilled volume is unchanged",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						// Create a backfilled volume in old VM
						backfilledVol := vmopv1.VirtualMachineVolume{
							Name:                "backfilled-vol",
							ControllerType:      vmopv1.VirtualControllerTypeSCSI,
							ControllerBusNumber: ptr.To(int32(0)),
							UnitNumber:          ptr.To(int32(1)),
							// No PersistentVolumeClaim
						}
						ctx.oldVM.Spec.Volumes = append(ctx.oldVM.Spec.Volumes, backfilledVol)

						// Keep it unchanged in new VM
						ctx.vm.Spec.Volumes = append(ctx.vm.Spec.Volumes, *backfilledVol.DeepCopy())
					},
					expectAllowed: true,
				},
			),
			Entry("should allow removing a non-backfilled volume (has PVC)",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						// Create a volume with PVC (not backfilled)
						pvcVol := vmopv1.VirtualMachineVolume{
							Name: "pvc-vol",
							VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
								PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
									PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
										ClaimName: "test-pvc",
									},
								},
							},
							ControllerType:      vmopv1.VirtualControllerTypeSCSI,
							ControllerBusNumber: ptr.To(int32(0)),
							UnitNumber:          ptr.To(int32(1)),
						}
						ctx.oldVM.Spec.Volumes = append(ctx.oldVM.Spec.Volumes, pvcVol)
						// Remove it from new VM
						ctx.vm.Spec.Volumes = slices.DeleteFunc(ctx.vm.Spec.Volumes, func(v vmopv1.VirtualMachineVolume) bool {
							return v.Name == "pvc-vol"
						})
					},
					expectAllowed: true,
				},
			),
			Entry("should allow when volume has no target ID (not backfilled)",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						// Create a volume without target ID (missing placement fields)
						volWithoutTargetID := vmopv1.VirtualMachineVolume{
							Name: "vol-no-target",
							// No PersistentVolumeClaim
							// No ControllerType, ControllerBusNumber, or UnitNumber
						}
						ctx.oldVM.Spec.Volumes = append(ctx.oldVM.Spec.Volumes, volWithoutTargetID)
						// Remove it from new VM
						ctx.vm.Spec.Volumes = slices.DeleteFunc(ctx.vm.Spec.Volumes, func(v vmopv1.VirtualMachineVolume) bool {
							return v.Name == "vol-no-target"
						})
					},
					expectAllowed: true,
				},
			),
		)
	})

	Context("PVC Volume Controller Fields", func() {
		const (
			newVolName = "new-vol"
			newPVCName = "new-pvc"
		)

		BeforeEach(func() {
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.VMSharedDisks = true
			})
		})

		AfterEach(func() {
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.VMSharedDisks = false
			})
		})

		DescribeTable("update", doTest,
			Entry("should deny UPDATE with missing unitNumber",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						// Add a new volume without unitNumber
						newVol := ctx.vm.Spec.Volumes[0].DeepCopy()
						newVol.Name = newVolName
						newVol.PersistentVolumeClaim.ClaimName = newPVCName
						newVol.UnitNumber = nil
						newVol.ControllerBusNumber = ptr.To(int32(1))
						ctx.vm.Spec.Volumes = append(ctx.vm.Spec.Volumes, *newVol)
						// Add the controller to hardware spec for both oldVM and vm
						newController := vmopv1.SCSIControllerSpec{
							BusNumber: 1,
							Type:      vmopv1.SCSIControllerTypeParaVirtualSCSI,
						}
						ctx.vm.Spec.Hardware.SCSIControllers = append(ctx.vm.Spec.Hardware.SCSIControllers, newController)
						ctx.oldVM.Spec.Hardware.SCSIControllers = append(ctx.oldVM.Spec.Hardware.SCSIControllers, newController)
					},
					expectAllowed:           false,
					skipSetControllerForPVC: true,
					validate: doValidateWithMsg(
						field.Required(volPath.Index(1).Child("unitNumber"), "").Error(),
					),
				},
			),
			Entry("should deny UPDATE with missing controllerType",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						// Add a new volume without controllerType
						newVol := ctx.vm.Spec.Volumes[0].DeepCopy()
						newVol.Name = newVolName
						newVol.PersistentVolumeClaim.ClaimName = newPVCName
						newVol.ControllerType = ""
						newVol.UnitNumber = ptr.To(int32(1))
						ctx.vm.Spec.Volumes = append(ctx.vm.Spec.Volumes, *newVol)
					},
					expectAllowed:           false,
					skipSetControllerForPVC: true,
					validate: doValidateWithMsg(
						field.Required(volPath.Index(1).Child("controllerType"), "").Error(),
					),
				},
			),
			Entry("should deny UPDATE with missing controllerBusNumber",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						// Add a new volume without controllerBusNumber
						newVol := ctx.vm.Spec.Volumes[0].DeepCopy()
						newVol.Name = newVolName
						newVol.PersistentVolumeClaim.ClaimName = newPVCName
						newVol.ControllerBusNumber = nil
						newVol.UnitNumber = ptr.To(int32(1))
						ctx.vm.Spec.Volumes = append(ctx.vm.Spec.Volumes, *newVol)
					},
					expectAllowed:           false,
					skipSetControllerForPVC: true,
					validate: doValidateWithMsg(
						field.Required(volPath.Index(1).Child("controllerBusNumber"), "").Error(),
					),
				},
			),
			Entry("should allow UPDATE with all controller fields set",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						// All fields are already set by setControllerForPVC
					},
					expectAllowed: true,
				},
			),
			Entry("should deny MicrosoftWSFC volume with a ReadWriteMany PVC assigned to a non-shared controller",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						// Once a controller has actually been assigned to
						// the volume, Rule 2 still applies: a WSFC/RWX
						// volume referencing a controller whose sharing mode
						// is not Physical/Virtual must be denied.
						pvc := &corev1.PersistentVolumeClaim{
							ObjectMeta: metav1.ObjectMeta{
								Name:      "wsfc-rwx-pvc-update-2",
								Namespace: ctx.vm.Namespace,
							},
							Spec: corev1.PersistentVolumeClaimSpec{
								AccessModes: []corev1.PersistentVolumeAccessMode{corev1.ReadWriteMany},
							},
						}
						Expect(ctx.Client.Create(ctx, pvc)).To(Succeed())

						newVol := vmopv1.VirtualMachineVolume{
							Name: newVolName,
							VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
								PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
									PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
										ClaimName: "wsfc-rwx-pvc-update-2",
									},
								},
							},
							ApplicationType: vmopv1.VolumeApplicationTypeMicrosoftWSFC,
							DiskMode:        vmopv1.VolumeDiskModeIndependentPersistent,
						}
						ctx.vm.Spec.Volumes = append(ctx.vm.Spec.Volumes, newVol)
						// setControllerForPVC (run below, since
						// skipSetControllerForPVC is false) assigns this
						// volume to a SharingMode=None SCSI controller,
						// simulating a controller explicitly referenced by
						// the user (or otherwise assigned) that is not
						// shared.
					},
					expectAllowed: false,
					validate: doValidateWithMsg(
						"ReadWriteMany PVC must have a shared volume or controller",
					),
				},
			),
		)
	})

	Context("Volume PVC UnitNumber conflicts with attached devices", func() {

		BeforeEach(func() {
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.VMSharedDisks = true
			})
		})

		AfterEach(func() {
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.VMSharedDisks = false
			})
		})

		DescribeTable("Updates", doTest,
			Entry("should allow new volume with unit number not in status",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						// Setup old VM with one volume
						ctx.oldVM.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name: "existing-volume",
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: "existing-pvc",
										},
									},
								},
								UnitNumber:          ptr.To(int32(0)),
								ControllerType:      vmopv1.VirtualControllerTypeSCSI,
								ControllerBusNumber: ptr.To(int32(0)),
							},
						}

						// New VM adds a second volume with different unit number
						ctx.vm.Spec.Volumes = slices.Clone(ctx.oldVM.Spec.Volumes)
						ctx.vm.Spec.Volumes = append(ctx.vm.Spec.Volumes, vmopv1.VirtualMachineVolume{
							Name: "new-volume",
							VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
								PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
									PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
										ClaimName: "new-pvc",
									},
								},
							},
							UnitNumber:          ptr.To(int32(1)),
							ControllerType:      vmopv1.VirtualControllerTypeSCSI,
							ControllerBusNumber: ptr.To(int32(0)),
						})

						// Setup status with existing device
						ctx.vm.Status.Hardware = &vmopv1.VirtualMachineHardwareStatus{
							Controllers: []vmopv1.VirtualControllerStatus{
								{
									Type:      vmopv1.VirtualControllerTypeSCSI,
									BusNumber: 0,
									Devices: []vmopv1.VirtualDeviceStatus{
										{
											Type:       vmopv1.VirtualDeviceTypeDisk,
											UnitNumber: 0,
										},
									},
								},
							},
						}
					},
					expectAllowed: true,
				},
			),
			Entry("should deny new volume with unit number already used by CD-ROM",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						// Setup old VM with one volume
						ctx.oldVM.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name: "existing-volume",
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: "existing-pvc",
										},
									},
								},
								UnitNumber:          ptr.To(int32(0)),
								ControllerType:      vmopv1.VirtualControllerTypeSCSI,
								ControllerBusNumber: ptr.To(int32(0)),
							},
						}

						// New VM adds a second volume with conflicting unit number
						ctx.vm.Spec.Volumes = slices.Clone(ctx.oldVM.Spec.Volumes)
						ctx.vm.Spec.Volumes = append(ctx.vm.Spec.Volumes, vmopv1.VirtualMachineVolume{
							Name: "new-volume",
							VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
								PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
									PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
										ClaimName: "new-pvc",
									},
								},
							},
							UnitNumber:          ptr.To(int32(5)),
							ControllerType:      vmopv1.VirtualControllerTypeSCSI,
							ControllerBusNumber: ptr.To(int32(0)),
						})

						// Add CD-ROM at unit five in spec.
						ctx.vm.Spec.Hardware.SCSIControllers = []vmopv1.SCSIControllerSpec{
							{
								BusNumber:   0,
								Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
								SharingMode: vmopv1.VirtualControllerSharingModeNone,
							},
						}
						ctx.vm.Spec.Hardware.Cdrom = []vmopv1.VirtualMachineCdromSpec{
							{
								Name:                "cdrom1",
								Image:               vmopv1.VirtualMachineImageRef{Name: "test-iso", Kind: "VirtualMachineImage"},
								ControllerType:      vmopv1.VirtualControllerTypeSCSI,
								ControllerBusNumber: ptr.To(int32(0)),
								UnitNumber:          ptr.To(int32(5)),
							},
						}
						ctx.oldVM.Spec.Hardware = ctx.vm.Spec.Hardware.DeepCopy()
					},
					validate: doValidateWithMsg(
						"controller unit number SCSI:0:5 is already in use",
					),
				},
			),
			Entry("should allow new volume on different controller even if same unit number exists",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						// Setup old VM with one volume
						ctx.oldVM.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name: "existing-volume",
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: "existing-pvc",
										},
									},
								},
								UnitNumber:          ptr.To(int32(0)),
								ControllerType:      vmopv1.VirtualControllerTypeSCSI,
								ControllerBusNumber: ptr.To(int32(0)),
							},
						}
						ctx.oldVM.Spec.Hardware.SCSIControllers = []vmopv1.SCSIControllerSpec{
							{
								BusNumber:   0,
								Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
								SharingMode: vmopv1.VirtualControllerSharingModeNone,
							},
						}

						// New VM adds volume on SATA controller with same unit number
						ctx.vm.Spec.Volumes = slices.Clone(ctx.oldVM.Spec.Volumes)
						ctx.vm.Spec.Volumes = append(ctx.vm.Spec.Volumes, vmopv1.VirtualMachineVolume{
							Name: "new-volume",
							VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
								PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
									PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
										ClaimName: "new-pvc",
									},
								},
							},
							UnitNumber:          ptr.To(int32(0)),
							ControllerType:      vmopv1.VirtualControllerTypeSATA,
							ControllerBusNumber: ptr.To(int32(0)),
						})

						ctx.vm.Spec.Hardware = ctx.oldVM.Spec.Hardware.DeepCopy()
						ctx.vm.Spec.Hardware.SATAControllers = append(
							ctx.vm.Spec.Hardware.SATAControllers,
							vmopv1.SATAControllerSpec{
								BusNumber: 0,
							},
						)

						// Setup status with SCSI device at unit 0
						ctx.vm.Status.Hardware = &vmopv1.VirtualMachineHardwareStatus{
							Controllers: []vmopv1.VirtualControllerStatus{
								{
									Type:      vmopv1.VirtualControllerTypeSCSI,
									BusNumber: 0,
									Devices: []vmopv1.VirtualDeviceStatus{
										{
											Type:       vmopv1.VirtualDeviceTypeDisk,
											UnitNumber: 0,
										},
									},
								},
							},
						}
					},
					expectAllowed: true,
				},
			),
			Entry("should allow new volume on different bus even if same unit number exists",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						// Setup old VM with one volume
						ctx.oldVM.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name: "existing-volume",
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: "existing-pvc",
										},
									},
								},
								UnitNumber:          ptr.To(int32(3)),
								ControllerType:      vmopv1.VirtualControllerTypeSCSI,
								ControllerBusNumber: ptr.To(int32(0)),
							},
						}

						// Add SCSI controllers for both buses
						ctx.oldVM.Spec.Hardware.SCSIControllers = []vmopv1.SCSIControllerSpec{
							{
								BusNumber:   0,
								Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
								SharingMode: vmopv1.VirtualControllerSharingModeNone,
							},
							{
								BusNumber:   1,
								Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
								SharingMode: vmopv1.VirtualControllerSharingModeNone,
							},
						}

						// New VM adds volume on different SCSI bus with same unit number
						ctx.vm.Spec.Volumes = slices.Clone(ctx.oldVM.Spec.Volumes)
						ctx.vm.Spec.Hardware = ctx.oldVM.Spec.Hardware.DeepCopy()
						ctx.vm.Spec.Volumes = append(ctx.vm.Spec.Volumes, vmopv1.VirtualMachineVolume{
							Name: "new-volume",
							VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
								PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
									PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
										ClaimName: "new-pvc",
									},
								},
							},
							UnitNumber:          ptr.To(int32(3)),
							ControllerType:      vmopv1.VirtualControllerTypeSCSI,
							ControllerBusNumber: ptr.To(int32(1)),
						})

						// Setup status with device on bus 0
						ctx.vm.Status.Hardware = &vmopv1.VirtualMachineHardwareStatus{
							Controllers: []vmopv1.VirtualControllerStatus{
								{
									Type:      vmopv1.VirtualControllerTypeSCSI,
									BusNumber: 0,
									Devices: []vmopv1.VirtualDeviceStatus{
										{
											Type:       vmopv1.VirtualDeviceTypeDisk,
											UnitNumber: 3,
										},
									},
								},
							},
						}
					},
					expectAllowed: true,
				},
			),
			Entry("should not check existing volumes against status",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						// Setup old VM with volume at unit 5
						ctx.oldVM.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name: "existing-volume",
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: "existing-pvc",
										},
									},
								},
								UnitNumber:          ptr.To(int32(5)),
								ControllerType:      vmopv1.VirtualControllerTypeSCSI,
								ControllerBusNumber: ptr.To(int32(0)),
							},
						}

						// New VM keeps the same volume (no changes)
						ctx.vm.Spec.Volumes = slices.Clone(ctx.oldVM.Spec.Volumes)

						// Setup status with device at unit 5 (the existing volume's device)
						// This should be allowed because we don't validate old volumes against status
						ctx.vm.Status.Hardware = &vmopv1.VirtualMachineHardwareStatus{
							Controllers: []vmopv1.VirtualControllerStatus{
								{
									Type:      vmopv1.VirtualControllerTypeSCSI,
									BusNumber: 0,
									Devices: []vmopv1.VirtualDeviceStatus{
										{
											Type:       vmopv1.VirtualDeviceTypeDisk,
											UnitNumber: 5,
										},
									},
								},
							},
						}
					},
					expectAllowed: true,
				},
			),
		)
	})

	DescribeTable("Volume PVC Name conflicts with other volumes", doTest,
		Entry("should deny new volume with same ClaimName",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					// Setup old VM with one volume.
					ctx.oldVM.Spec.Volumes = []vmopv1.VirtualMachineVolume{
						{
							Name: "existing-volume",
							VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
								PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
									PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
										ClaimName: "existing-pvc-1",
									},
								},
							},
						},
					}

					// New VM adds a second volume with different ClaimName.
					ctx.vm.Spec.Volumes = slices.Clone(ctx.oldVM.Spec.Volumes)
					ctx.vm.Spec.Volumes = append(ctx.vm.Spec.Volumes, vmopv1.VirtualMachineVolume{
						Name: "new-volume",
						VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
							PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
								PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
									ClaimName: "existing-pvc-1",
								},
							},
						},
					})
				},
				validate: doValidateWithMsg(
					"spec.volumes[1].persistentVolumeClaim.claimName: Duplicate value: \"existing-pvc-1\"",
				),
			},
		),
		Entry("should allow new volume with different ClaimName",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					// Setup old VM with one volume.
					ctx.oldVM.Spec.Volumes = []vmopv1.VirtualMachineVolume{
						{
							Name: "existing-volume",
							VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
								PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
									PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
										ClaimName: "existing-pvc-1",
									},
								},
							},
						},
					}

					// New VM adds a second volume with different ClaimName.
					ctx.vm.Spec.Volumes = slices.Clone(ctx.oldVM.Spec.Volumes)
					ctx.vm.Spec.Volumes = append(ctx.vm.Spec.Volumes, vmopv1.VirtualMachineVolume{
						Name: "new-volume",
						VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
							PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
								PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
									ClaimName: "new-pvc-2",
								},
							},
						},
					})
				},
				expectAllowed: true,
			},
		),

		Entry("should allow new volume with empty PVC",
			testParams{
				setup: func(ctx *unitValidatingWebhookContext) {
					// Setup old VM with one volume.
					ctx.oldVM.Spec.Volumes = []vmopv1.VirtualMachineVolume{
						{
							Name: "existing-volume",
							VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
								PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
									PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
										ClaimName: "existing-pvc-1",
									},
								},
							},
						},
					}

					// New VM adds a second volume without claim name
					ctx.vm.Spec.Volumes = slices.Clone(ctx.oldVM.Spec.Volumes)
					ctx.vm.Spec.Volumes = append(ctx.vm.Spec.Volumes,
						vmopv1.VirtualMachineVolume{
							Name: "vol-2",
							// Controller info is required.
							UnitNumber:          ptr.To(int32(10)),
							ControllerType:      vmopv1.VirtualControllerTypeSCSI,
							ControllerBusNumber: ptr.To(int32(0)),
						},
					)
				},
				expectAllowed: true,
			},
		),
	)

	unitTestsValidateVolumeUnitNumber(doTest)

	Context("spec.crypto", func() {
		const profileID = "4e3c2717-1d2c-400f-a3ac-1e75d67820b9"

		DescribeTable("update", doTest,
			Entry("should disallow spec.crypto when FSS_WCP_VMSERVICE_BYOK is disabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Crypto = &vmopv1.VirtualMachineCryptoSpec{}
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.BringYourOwnEncryptionKey = false
						})
					},
					validate: func(response admission.Response) {
						Expect(string(response.Result.Reason)).To(Equal(field.Invalid(
							field.NewPath("spec", "crypto"),
							&vmopv1.VirtualMachineCryptoSpec{},
							"the Bring Your Own Key (Provider) feature is not enabled").Error()))
					},
				},
			),

			Entry("should allow spec.crypto when BYOK is enabled and storage class is encrypted",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						sc := builder.DummyStorageClassWithID(profileID)
						Expect(ctx.Client.Create(ctx, sc)).To(Succeed())
						Expect(kubeutil.MarkEncryptedStorageClass(ctx, ctx.Client, *sc, true)).To(Succeed())

						rlName := sc.Name + ".storageclass.storage.k8s.io/persistentvolumeclaims"
						Expect(ctx.Client.Create(ctx, builder.DummyResourceQuota(ctx.vm.Namespace, rlName))).To(Succeed())

						ctx.oldVM.Spec.StorageClass = sc.Name
						ctx.vm.Spec.StorageClass = sc.Name
						ctx.vm.Spec.Crypto = &vmopv1.VirtualMachineCryptoSpec{
							EncryptionClassName: fake,
						}
						ctx.vm.Spec.Volumes = nil
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.BringYourOwnEncryptionKey = true
						})
					},
					expectAllowed: true,
				},
			),

			Entry("should disallow spec.crypto when BYOK is enabled but storage class is not encrypted",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						sc := builder.DummyStorageClassWithID(profileID)
						Expect(ctx.Client.Create(ctx, sc)).To(Succeed())
						Expect(kubeutil.MarkEncryptedStorageClass(ctx, ctx.Client, *sc, false)).To(Succeed())

						rlName := sc.Name + ".storageclass.storage.k8s.io/persistentvolumeclaims"
						Expect(ctx.Client.Create(ctx, builder.DummyResourceQuota(ctx.vm.Namespace, rlName))).To(Succeed())

						ctx.oldVM.Spec.StorageClass = sc.Name
						ctx.vm.Spec.StorageClass = sc.Name
						ctx.vm.Spec.Crypto = &vmopv1.VirtualMachineCryptoSpec{
							EncryptionClassName: fake,
						}
						ctx.vm.Spec.Volumes = nil
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.BringYourOwnEncryptionKey = true
						})
					},
					validate: doValidateWithMsg(
						`spec.crypto.encryptionClassName: Invalid value: "fake": requires spec.storageClass specify an encryption storage class`),
				},
			),
		)
	})

	// The storage policy that decides whether or not a VM may specify an
	// EncryptionClass comes from the VolumeAttributesClass when the VM
	// specifies one, otherwise from the StorageClass.
	Context("spec.crypto with spec.volumeAttributesClassName", func() {
		const (
			scProfileID  = "4e3c2717-1d2c-400f-a3ac-1e75d67820b9"
			vacProfileID = "c1d3a5b7-9e2f-4a68-8b0d-7f6e5d4c3b2a"
		)

		// setupVMWithVAC creates the StorageClass and the VolumeAttributesClass
		// the VM specifies, and records whether or not the storage policy of
		// each is encrypted. Both the VM and its old copy specify the same
		// StorageClass and VolumeAttributesClass, so neither changes. The VM
		// specifies an EncryptionClass.
		setupVMWithVAC := func(
			ctx *unitValidatingWebhookContext,
			scEncrypted, vacEncrypted bool) {

			sc := builder.DummyStorageClassWithID(scProfileID)
			Expect(ctx.Client.Create(ctx, sc)).To(Succeed())
			markStoragePolicyEncrypted(ctx, scProfileID, scEncrypted)

			vac := builder.DummyVolumeAttributesClassWithID(vacProfileID)
			Expect(ctx.Client.Create(ctx, vac)).To(Succeed())
			markStoragePolicyEncrypted(ctx, vacProfileID, vacEncrypted)

			ctx.oldVM.Spec.StorageClass = sc.Name
			ctx.oldVM.Spec.VolumeAttributesClassName = vac.Name
			ctx.vm.Spec.StorageClass = sc.Name
			ctx.vm.Spec.VolumeAttributesClassName = vac.Name
			ctx.vm.Spec.Crypto = &vmopv1.VirtualMachineCryptoSpec{
				EncryptionClassName: fake,
			}
			ctx.vm.Spec.Volumes = nil
		}

		BeforeEach(func() {
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.BringYourOwnEncryptionKey = true
				config.Features.PodVMOnStretchedSupervisor = true
				config.Features.StoragePolicyMutability = true
			})
		})

		DescribeTable("update", doTest,
			Entry("allow spec.crypto.encryptionClassName when only the VolumeAttributesClass's storage policy is encrypted",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						setupVMWithVAC(ctx, false, true)
					},
					expectAllowed: true,
				},
			),
			Entry("disallow spec.crypto.encryptionClassName when only the StorageClass's storage policy is encrypted",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						setupVMWithVAC(ctx, true, false)
					},
					validate: doValidateOnlyMsg(
						`spec.crypto.encryptionClassName: Invalid value: "fake": requires spec.volumeAttributesClassName specify an encryption storage policy`),
				},
			),

			// While the capability is not enabled the VolumeAttributesClass is not
			// considered, so an unchanged one does not block an update, and the
			// EncryptionClass is validated against the StorageClass's storage policy.
			Entry("allow an unchanged VolumeAttributesClass when the StoragePolicyMutability feature is disabled and the StorageClass's storage policy is encrypted",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						setupVMWithVAC(ctx, true, false)
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.StoragePolicyMutability = false
						})
					},
					expectAllowed: true,
				},
			),
			Entry("disallow spec.crypto.encryptionClassName when the StoragePolicyMutability feature is disabled and the StorageClass's storage policy is not encrypted",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						setupVMWithVAC(ctx, false, true)
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.StoragePolicyMutability = false
						})
					},
					validate: doValidateOnlyMsg(
						`spec.crypto.encryptionClassName: Invalid value: "fake": requires spec.storageClass specify an encryption storage class`),
				},
			),

			// The VM's storage policy is needed to validate the EncryptionClass,
			// and an error resolving it is not swallowed. So the VM cannot be
			// updated while its unchanged VolumeAttributesClass cannot be
			// resolved to a storage policy, even though the
			// VolumeAttributesClass itself is not validated when it is
			// unchanged.
			// A VolumeAttributesClass that does not exist is invalid on
			// spec.volumeAttributesClassName, not an internal error of the
			// EncryptionClass.
			Entry("disallow an unchanged VolumeAttributesClass that no longer exists",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						setupVMWithVAC(ctx, false, true)
						Expect(ctx.Client.Delete(ctx, &storagev1.VolumeAttributesClass{
							ObjectMeta: metav1.ObjectMeta{
								Name: ctx.vm.Spec.VolumeAttributesClassName,
							},
						})).To(Succeed())
					},
					validate: doValidateOnlyMsg(
						`spec.volumeAttributesClassName: Not found: "dummy-vac"`),
				},
			),
			Entry("disallow an unchanged VolumeAttributesClass that no longer has a storage policy ID",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						setupVMWithVAC(ctx, false, true)

						var vac storagev1.VolumeAttributesClass
						Expect(ctx.Client.Get(ctx, client.ObjectKey{
							Name: ctx.vm.Spec.VolumeAttributesClassName,
						}, &vac)).To(Succeed())
						vac.Parameters = nil
						Expect(ctx.Client.Update(ctx, &vac)).To(Succeed())
					},
					validate: doValidateOnlyMsg(
						`spec.crypto.encryptionClassName: Internal error: failed to get storage policy ID from VolumeAttributesClass "dummy-vac": VolumeAttributesClass "dummy-vac" does not have "storagePolicyID" parameter`),
				},
			),
			Entry("disallow setting a VolumeAttributesClass when the StoragePolicyMutability feature is disabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						setupVMWithVAC(ctx, true, true)
						ctx.oldVM.Spec.VolumeAttributesClassName = ""
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.StoragePolicyMutability = false
						})
					},
					validate: doValidateOnlyMsg(
						`spec.volumeAttributesClassName: Invalid value: "dummy-vac": VolumeAttributesClass "dummy-vac" object is specified but capability is not enabled`),
				},
			),
			Entry("allow setting a VolumeAttributesClass whose storage policy is encrypted when the StorageClass's is not",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						setupVMWithVAC(ctx, false, true)
						ctx.oldVM.Spec.VolumeAttributesClassName = ""

						Expect(ctx.Client.Create(ctx, builder.DummyStoragePolicyQuota(
							ctx.vm.Spec.VolumeAttributesClassName+"-storagepolicyquota",
							ctx.vm.Namespace,
							vacProfileID))).To(Succeed())
					},
					expectAllowed: true,
				},
			),
			Entry("disallow setting a VolumeAttributesClass whose storage policy is not encrypted when the VM specifies an EncryptionClass",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						setupVMWithVAC(ctx, true, false)
						ctx.oldVM.Spec.VolumeAttributesClassName = ""

						Expect(ctx.Client.Create(ctx, builder.DummyStoragePolicyQuota(
							ctx.vm.Spec.VolumeAttributesClassName+"-storagepolicyquota",
							ctx.vm.Namespace,
							vacProfileID))).To(Succeed())
					},
					validate: doValidateOnlyMsg(
						`spec.crypto.encryptionClassName: Invalid value: "fake": requires spec.volumeAttributesClassName specify an encryption storage policy`),
				},
			),
		)
	})

	commonCreateAndUpdateValidations(doTest)
}

func unitTestsValidateDelete() {
	// ValidateDelete currently always allows deletion.  This suite provides a
	// structured scaffold so that future validation logic (e.g. preventing
	// deletion of a running VM, privileged-only deletion, etc.) can be wired in
	// without restructuring the tests.

	var ctx *unitValidatingWebhookContext

	BeforeEach(func() {
		ctx = newUnitTestContextForValidatingWebhook(false)
	})

	AfterEach(func() {
		ctx = nil
	})

	doTest := func(response admission.Response, expectAllowed bool) {
		GinkgoHelper()
		Expect(response.Allowed).To(Equal(expectAllowed))
		Expect(response.Result).ToNot(BeNil())
	}

	DescribeTable("should allow all deletes",
		func(setup func()) {
			if setup != nil {
				setup()
			}
			response := ctx.ValidateDelete(&ctx.WebhookRequestContext)
			doTest(response, true)
		},

		Entry("should allow delete by SSO user",
			func() {
				ctx.IsPrivilegedAccount = false
			},
		),

		Entry("should allow delete by privileged service account",
			func() {
				ctx.IsPrivilegedAccount = true
			},
		),

		Entry("should allow delete of a powered-on VM",
			func() {
				ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOn
			},
		),

		Entry("should allow delete of a powered-off VM",
			func() {
				ctx.vm.Spec.PowerState = vmopv1.VirtualMachinePowerStateOff
			},
		),
	)
}

func unitTestsValidateVolumeUnitNumber(
	doTest func(testParams),
) {
	Context("Volume PVC UnitNumber", func() {
		type volumeConfig struct {
			unitNumber          *int32
			controllerType      vmopv1.VirtualControllerType
			controllerBusNumber *int32
		}

		setupFnForVolumeUnitNumberUpdates := func(
			volConfigs ...volumeConfig,
		) func(ctx *unitValidatingWebhookContext) {
			return func(ctx *unitValidatingWebhookContext) {
				pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
					config.Features.VMSharedDisks = true
				})

				ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{}

				controllersToCreate := sets.New[pkgutil.ControllerID]()

				for i, cfg := range volConfigs {
					vol := vmopv1.VirtualMachineVolume{
						Name: fmt.Sprintf("volume-%d", i),
						VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
							PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
								PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
									ClaimName: fmt.Sprintf("pvc-%d", i),
								},
							},
						},
						UnitNumber:          cfg.unitNumber,
						ControllerType:      cfg.controllerType,
						ControllerBusNumber: cfg.controllerBusNumber,
					}
					ctx.vm.Spec.Volumes = append(ctx.vm.Spec.Volumes, vol)

					if cfg.controllerBusNumber != nil {
						controllersToCreate.Insert(pkgutil.ControllerID{
							ControllerType: cfg.controllerType,
							BusNumber:      *cfg.controllerBusNumber,
						})
					}
				}

				// Create controllers for all controllers referenced by volumes
				for controllerID := range controllersToCreate {
					switch controllerID.ControllerType {
					case vmopv1.VirtualControllerTypeSCSI:
						ctx.vm.Spec.Hardware.SCSIControllers = append(
							ctx.vm.Spec.Hardware.SCSIControllers,
							vmopv1.SCSIControllerSpec{
								BusNumber:   controllerID.BusNumber,
								Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
								SharingMode: vmopv1.VirtualControllerSharingModeNone,
							},
						)
					case vmopv1.VirtualControllerTypeSATA:
						ctx.vm.Spec.Hardware.SATAControllers = append(
							ctx.vm.Spec.Hardware.SATAControllers,
							vmopv1.SATAControllerSpec{
								BusNumber: controllerID.BusNumber,
							},
						)
					case vmopv1.VirtualControllerTypeNVME:
						ctx.vm.Spec.Hardware.NVMEControllers = append(
							ctx.vm.Spec.Hardware.NVMEControllers,
							vmopv1.NVMEControllerSpec{
								BusNumber: controllerID.BusNumber,
							},
						)
					case vmopv1.VirtualControllerTypeIDE:
						ctx.vm.Spec.Hardware.IDEControllers = append(
							ctx.vm.Spec.Hardware.IDEControllers,
							vmopv1.IDEControllerSpec{
								BusNumber: controllerID.BusNumber,
							},
						)
					}
				}
			}
		}

		DescribeTable("UnitNumber uniqueness per controller", doTest,
			Entry("should allow VM with no controller specified",
				testParams{
					setup: setupFnForVolumeUnitNumberUpdates(
						volumeConfig{},
						volumeConfig{},
					),
					expectAllowed: true,
				},
			),
			Entry("should allow VM with no unit numbers specified",
				testParams{
					setup: setupFnForVolumeUnitNumberUpdates(
						volumeConfig{
							controllerType:      vmopv1.VirtualControllerTypeSCSI,
							controllerBusNumber: ptr.To(int32(0)),
						},
						volumeConfig{
							controllerType:      vmopv1.VirtualControllerTypeSCSI,
							controllerBusNumber: ptr.To(int32(0)),
						},
					),
					expectAllowed: true,
				},
			),
			Entry("should allow VM with unique unit numbers on same controller",
				testParams{
					setup: setupFnForVolumeUnitNumberUpdates(
						volumeConfig{
							unitNumber:          ptr.To(int32(0)),
							controllerType:      vmopv1.VirtualControllerTypeSCSI,
							controllerBusNumber: ptr.To(int32(0)),
						},
						volumeConfig{
							unitNumber:          ptr.To(int32(1)),
							controllerType:      vmopv1.VirtualControllerTypeSCSI,
							controllerBusNumber: ptr.To(int32(0)),
						},
					),
					expectAllowed: true,
				},
			),
			Entry("should allow VM with same unit number on different controllers",
				testParams{
					setup: setupFnForVolumeUnitNumberUpdates(
						volumeConfig{
							unitNumber:          ptr.To(int32(0)),
							controllerType:      vmopv1.VirtualControllerTypeSCSI,
							controllerBusNumber: ptr.To(int32(0)),
						},
						volumeConfig{
							unitNumber:          ptr.To(int32(0)),
							controllerType:      vmopv1.VirtualControllerTypeSATA,
							controllerBusNumber: ptr.To(int32(0)),
						},
					),
					expectAllowed: true,
				},
			),
			Entry("should allow VM with same unit number on different bus numbers",
				testParams{
					setup: setupFnForVolumeUnitNumberUpdates(
						volumeConfig{
							unitNumber:          ptr.To(int32(0)),
							controllerType:      vmopv1.VirtualControllerTypeSCSI,
							controllerBusNumber: ptr.To(int32(0)),
						},
						volumeConfig{
							unitNumber:          ptr.To(int32(0)),
							controllerType:      vmopv1.VirtualControllerTypeSCSI,
							controllerBusNumber: ptr.To(int32(1)),
						},
					),
					expectAllowed: true,
				},
			),
			Entry("should deny VM with duplicate unit numbers on same controller",
				testParams{
					setup: setupFnForVolumeUnitNumberUpdates(
						volumeConfig{
							unitNumber:          ptr.To(int32(3)),
							controllerType:      vmopv1.VirtualControllerTypeSCSI,
							controllerBusNumber: ptr.To(int32(0)),
						},
						volumeConfig{
							unitNumber:          ptr.To(int32(3)),
							controllerType:      vmopv1.VirtualControllerTypeSCSI,
							controllerBusNumber: ptr.To(int32(0)),
						},
					),
					validate: doValidateWithMsg(
						"controller unit number SCSI:0:3 is already in use",
					),
				},
			),
			Entry("should deny VM with duplicate unit numbers across three volumes on same controller",
				testParams{
					setup: setupFnForVolumeUnitNumberUpdates(
						volumeConfig{
							unitNumber:          ptr.To(int32(0)),
							controllerType:      vmopv1.VirtualControllerTypeSCSI,
							controllerBusNumber: ptr.To(int32(0)),
						},
						volumeConfig{
							unitNumber:          ptr.To(int32(1)),
							controllerType:      vmopv1.VirtualControllerTypeSCSI,
							controllerBusNumber: ptr.To(int32(0)),
						},
						volumeConfig{
							unitNumber:          ptr.To(int32(0)),
							controllerType:      vmopv1.VirtualControllerTypeSCSI,
							controllerBusNumber: ptr.To(int32(0)),
						},
					),
					validate: doValidateWithMsg(
						"controller unit number SCSI:0:0 is already in use",
					),
				},
			),
		)
	})
}

func commonCreateAndUpdateValidations(
	doTest func(testParams),
) {
	Context("Application type validation", func() {

		// expectedNoBusNumberReason is the full denial reason for the volume
		// added by setupSCSIVolumeWithoutBusNumber. Updates also require a
		// unit number.
		var expectedNoBusNumberReason string

		// setupSCSIVolumeWithoutBusNumber adds a MicrosoftWSFC volume that
		// references a SCSI controller without a bus number, which is what
		// the validator receives when the mutation webhook does not assign a
		// controller. The volume's PVC has the specified access mode and,
		// optionally, an encrypted StorageClass.
		setupSCSIVolumeWithoutBusNumber := func(
			accessMode corev1.PersistentVolumeAccessMode,
			encrypted bool) func(*unitValidatingWebhookContext) {

			return func(ctx *unitValidatingWebhookContext) {
				expectedNoBusNumberReason = "spec.volumes[0].controllerBusNumber: Required value"
				if ctx.oldVM != nil {
					expectedNoBusNumberReason = "spec.volumes[0].unitNumber: Required value, " +
						expectedNoBusNumberReason
				}

				pvc := &corev1.PersistentVolumeClaim{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "no-bus-number-pvc",
						Namespace: ctx.vm.Namespace,
					},
					Spec: corev1.PersistentVolumeClaimSpec{
						AccessModes: []corev1.PersistentVolumeAccessMode{accessMode},
					},
				}
				if encrypted {
					sc := &storagev1.StorageClass{
						ObjectMeta: metav1.ObjectMeta{
							Name: "no-bus-number-encrypted",
						},
						Provisioner: "test-provisioner",
						Parameters: map[string]string{
							"storagePolicyID": "4b0b2c5e-7a4e-4f6e-9d0c-2b8a3c1d5e6f",
						},
					}
					Expect(ctx.Client.Create(ctx, sc)).To(Succeed())
					Expect(kubeutil.MarkEncryptedStorageClass(ctx, ctx.Client, *sc, true)).To(Succeed())
					pvc.Spec.StorageClassName = ptr.To(sc.Name)
				}
				Expect(ctx.Client.Create(ctx, pvc)).To(Succeed())

				ctx.vm.Spec.Hardware.SCSIControllers = nil
				if ctx.oldVM != nil {
					ctx.oldVM.Spec.Hardware = ctx.vm.Spec.Hardware.DeepCopy()
					ctx.oldVM.Spec.Volumes = []vmopv1.VirtualMachineVolume{}
				}
				ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
					{
						Name:            "wsfc-volume",
						ApplicationType: vmopv1.VolumeApplicationTypeMicrosoftWSFC,
						DiskMode:        vmopv1.VolumeDiskModeIndependentPersistent,
						ControllerType:  vmopv1.VirtualControllerTypeSCSI,
						VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
							PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
								PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
									ClaimName: pvc.Name,
								},
							},
						},
					},
				}
			}
		}

		// validateOnlyMissingBusNumber asserts that only the missing placement
		// fields are reported, so the unassigned controller is treated as
		// neither a shared nor a non-shared controller.
		validateOnlyMissingBusNumber := func(response admission.Response) {
			Expect(string(response.Result.Reason)).To(Equal(expectedNoBusNumberReason))
		}

		DescribeTable("validate a SCSI volume without a controller bus number",
			doTest,

			Entry("should deny a ReadWriteOnce volume without panicking",
				testParams{
					skipSetControllerForPVC: true,
					setup:                   setupSCSIVolumeWithoutBusNumber(corev1.ReadWriteOnce, false),
					validate:                validateOnlyMissingBusNumber,
				},
			),

			Entry("should deny an encrypted volume without panicking",
				testParams{
					skipSetControllerForPVC: true,
					setup:                   setupSCSIVolumeWithoutBusNumber(corev1.ReadWriteOnce, true),
					validate:                validateOnlyMissingBusNumber,
				},
			),

			Entry("should deny a ReadWriteMany volume only for the missing bus number",
				testParams{
					skipSetControllerForPVC: true,
					setup:                   setupSCSIVolumeWithoutBusNumber(corev1.ReadWriteMany, false),
					validate:                validateOnlyMissingBusNumber,
				},
			),
		)

		DescribeTable("validate Microsoft WSFC controller requirements",
			doTest,

			Entry("should deny MicrosoftWSFC volume with None controller",
				testParams{
					skipSetControllerForPVC: true,
					setup: func(ctx *unitValidatingWebhookContext) {
						// Set up hardware with None controller
						ctx.vm.Spec.Hardware.SCSIControllers = []vmopv1.SCSIControllerSpec{
							{
								BusNumber:   0,
								Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
								SharingMode: vmopv1.VirtualControllerSharingModeNone,
							},
						}

						// Copy hardware to oldVM and clear volumes
						if ctx.oldVM != nil {
							ctx.oldVM.Spec.Hardware = ctx.vm.Spec.Hardware.DeepCopy()
							ctx.oldVM.Spec.Volumes = []vmopv1.VirtualMachineVolume{}
						}

						// Add volume to new VM only
						ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name:            "wsfc-volume",
								ApplicationType: vmopv1.VolumeApplicationTypeMicrosoftWSFC,
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: "pvc-1",
										},
									},
								},
								DiskMode:            vmopv1.VolumeDiskModeIndependentPersistent,
								ControllerType:      vmopv1.VirtualControllerTypeSCSI,
								ControllerBusNumber: ptr.To(int32(0)),
								UnitNumber:          ptr.To(int32(0)),
							},
						}
					},
					validate: doValidateWithMsg(
						"Controller sharing mode must be Physical for a MicrosoftWSFC volume",
					),
					expectAllowed: false,
				},
			),

			Entry("should deny MicrosoftWSFC volume with Virtual controller",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						// Set up hardware with Virtual controller
						ctx.vm.Spec.Hardware.SCSIControllers = []vmopv1.SCSIControllerSpec{
							{
								BusNumber:   0,
								Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
								SharingMode: vmopv1.VirtualControllerSharingModeVirtual,
							},
						}

						// Copy hardware to oldVM and clear volumes
						if ctx.oldVM != nil {
							ctx.oldVM.Spec.Hardware = ctx.vm.Spec.Hardware.DeepCopy()
							ctx.oldVM.Spec.Volumes = []vmopv1.VirtualMachineVolume{}
						}

						// Add volume to new VM only
						ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name:            "wsfc-volume",
								ApplicationType: vmopv1.VolumeApplicationTypeMicrosoftWSFC,
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: "pvc-1",
										},
									},
								},
								DiskMode:            vmopv1.VolumeDiskModeIndependentPersistent,
								ControllerType:      vmopv1.VirtualControllerTypeSCSI,
								ControllerBusNumber: ptr.To(int32(0)),
								UnitNumber:          ptr.To(int32(0)),
							},
						}
					},
					validate: doValidateWithMsg(
						"Controller sharing mode must be Physical for a MicrosoftWSFC volume",
					),
				},
			),

			Entry("should deny MicrosoftWSFC volume with wrong DiskMode",
				testParams{
					skipSetControllerForPVC: true,
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Hardware.SCSIControllers = []vmopv1.SCSIControllerSpec{
							{
								BusNumber:   0,
								Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
								SharingMode: vmopv1.VirtualControllerSharingModePhysical,
							},
						}
						if ctx.oldVM != nil {
							ctx.oldVM.Spec.Hardware = ctx.vm.Spec.Hardware.DeepCopy()
							ctx.oldVM.Spec.Volumes = []vmopv1.VirtualMachineVolume{}
						}
						ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name:            "wsfc-volume",
								ApplicationType: vmopv1.VolumeApplicationTypeMicrosoftWSFC,
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: "pvc-1",
										},
									},
								},
								DiskMode:            vmopv1.VolumeDiskModePersistent,
								ControllerType:      vmopv1.VirtualControllerTypeSCSI,
								ControllerBusNumber: ptr.To(int32(0)),
								UnitNumber:          ptr.To(int32(0)),
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.volumes[0].diskMode: Invalid value: "Persistent": DiskMode must be IndependentPersistent for MicrosoftWSFC volumes`,
					),
				},
			),

			Entry("should allow MicrosoftWSFC volume with Physical controller",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						// Set up hardware with Physical controller
						ctx.vm.Spec.Hardware.SCSIControllers = []vmopv1.SCSIControllerSpec{
							{
								BusNumber:   0,
								Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
								SharingMode: vmopv1.VirtualControllerSharingModePhysical,
							},
						}

						// Copy hardware to oldVM and clear volumes
						if ctx.oldVM != nil {
							ctx.oldVM.Spec.Hardware = ctx.vm.Spec.Hardware.DeepCopy()
							ctx.oldVM.Spec.Volumes = []vmopv1.VirtualMachineVolume{}
						}

						// Add volume to new VM only
						ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name:            "wsfc-volume",
								ApplicationType: vmopv1.VolumeApplicationTypeMicrosoftWSFC,
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: "pvc-1",
										},
									},
								},
								DiskMode:            vmopv1.VolumeDiskModeIndependentPersistent,
								ControllerType:      vmopv1.VirtualControllerTypeSCSI,
								ControllerBusNumber: ptr.To(int32(0)),
								UnitNumber:          ptr.To(int32(0)),
							},
						}
					},
					expectAllowed: true,
				},
			),
		)

		DescribeTable("validate OracleRAC application type requirements",
			doTest,

			Entry("should deny OracleRAC volume with wrong SharingMode",
				testParams{
					skipSetControllerForPVC: true,
					setup: func(ctx *unitValidatingWebhookContext) {
						if ctx.oldVM != nil {
							ctx.oldVM.Spec.Volumes = []vmopv1.VirtualMachineVolume{}
						}
						ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name:            "oracle-volume",
								ApplicationType: vmopv1.VolumeApplicationTypeOracleRAC,
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: "pvc-1",
										},
									},
								},
								SharingMode: vmopv1.VolumeSharingModeNone,
								DiskMode:    vmopv1.VolumeDiskModeIndependentPersistent,
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.volumes[0].sharingMode: Invalid value: "None": SharingMode must be MultiWriter for OracleRAC volumes`,
					),
				},
			),

			Entry("should deny OracleRAC volume with wrong DiskMode",
				testParams{
					skipSetControllerForPVC: true,
					setup: func(ctx *unitValidatingWebhookContext) {
						if ctx.oldVM != nil {
							ctx.oldVM.Spec.Volumes = []vmopv1.VirtualMachineVolume{}
						}
						ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name:            "oracle-volume",
								ApplicationType: vmopv1.VolumeApplicationTypeOracleRAC,
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: "pvc-1",
										},
									},
								},
								SharingMode: vmopv1.VolumeSharingModeMultiWriter,
								DiskMode:    vmopv1.VolumeDiskModePersistent,
							},
						}
					},
					validate: doValidateWithMsg(
						`spec.volumes[0].diskMode: Invalid value: "Persistent": DiskMode must be IndependentPersistent for OracleRAC volumes`,
					),
				},
			),

			Entry("should allow valid OracleRAC volume",
				testParams{
					skipSetControllerForPVC: true,
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Hardware.SCSIControllers = []vmopv1.SCSIControllerSpec{
							{
								BusNumber:   0,
								Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
								SharingMode: vmopv1.VirtualControllerSharingModeNone,
							},
						}

						if ctx.oldVM != nil {
							ctx.oldVM.Spec.Hardware = ctx.vm.Spec.Hardware.DeepCopy()
							ctx.oldVM.Spec.Volumes = []vmopv1.VirtualMachineVolume{}
						}

						ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name:            "oracle-volume",
								ApplicationType: vmopv1.VolumeApplicationTypeOracleRAC,
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: "pvc-1",
										},
									},
								},
								SharingMode:         vmopv1.VolumeSharingModeMultiWriter,
								DiskMode:            vmopv1.VolumeDiskModeIndependentPersistent,
								ControllerType:      vmopv1.VirtualControllerTypeSCSI,
								ControllerBusNumber: ptr.To(int32(0)),
								UnitNumber:          ptr.To(int32(0)),
							},
						}
					},
					expectAllowed: true,
				},
			),
		)
	})

	Context("Shared disks or controllers validation", func() {
		const (
			encryptedStorageClass    = "encrypted-storage-class"
			nonEncryptedStorageClass = "non-encrypted-storage-class"
			failingStorageClass      = "failing-storage-class"
			encryptionClassName      = "my-encryption-class"
			instanceStoragePVCName   = "instance-storage-pvc"
			nonEncryptedPVCName      = "non-encrypted-pvc"
			encryptedPVCName         = "encrypted-pvc"
		)

		var (
			ctx *unitValidatingWebhookContext

			// storageClassGets counts StorageClass reads by name. It is only
			// populated by entries that call countClassGets.
			storageClassGets map[string]int

			// vacGets counts VolumeAttributesClass reads by name. It is
			// populated alongside storageClassGets.
			vacGets map[string]int
		)

		BeforeEach(func() {
			ctx = newUnitTestContextForValidatingWebhook(true)
			storageClassGets = nil
			vacGets = nil

			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.VMSharedDisks = true
				config.Features.StoragePolicyMutability = true
			})

			// Create encrypted storage class.
			encSC := &storagev1.StorageClass{
				ObjectMeta: metav1.ObjectMeta{
					Name: encryptedStorageClass,
				},
				Provisioner: "test-provisioner",
				Parameters: map[string]string{
					"storagePolicyID": "eb0815ac-b281-4198-b27b-7be39035116b",
				},
			}
			Expect(ctx.Client.Create(ctx, encSC)).To(Succeed())
			Expect(kubeutil.MarkEncryptedStorageClass(ctx, ctx.Client, *encSC, true)).To(Succeed())

			// Create non-encrypted storage class.
			nonEncSC := &storagev1.StorageClass{
				ObjectMeta: metav1.ObjectMeta{
					Name: nonEncryptedStorageClass,
				},
				Provisioner: "test-provisioner",
				Parameters: map[string]string{
					"storagePolicyID": "705e4a3e-8e09-4c65-bbd2-87dab8e8b4aa",
				},
			}
			Expect(ctx.Client.Create(ctx, nonEncSC)).To(Succeed())
			Expect(kubeutil.MarkEncryptedStorageClass(ctx, ctx.Client, *nonEncSC, false)).To(Succeed())

			// Create the PVC with non-encrypted storage class.
			nonEncryptedPVC := &corev1.PersistentVolumeClaim{
				ObjectMeta: metav1.ObjectMeta{
					Name:      nonEncryptedPVCName,
					Namespace: ctx.vm.Namespace,
				},
				Spec: corev1.PersistentVolumeClaimSpec{
					StorageClassName: ptr.To(nonEncryptedStorageClass),
					AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteMany},
					Resources: corev1.VolumeResourceRequirements{
						Requests: corev1.ResourceList{
							corev1.ResourceStorage: resource.MustParse("10Gi"),
						},
					},
				},
			}
			Expect(ctx.Client.Create(ctx, nonEncryptedPVC)).To(Succeed())

			// Create the PVC with encrypted storage class.
			encryptedPVC := &corev1.PersistentVolumeClaim{
				ObjectMeta: metav1.ObjectMeta{
					Name:      encryptedPVCName,
					Namespace: ctx.vm.Namespace,
				},
				Spec: corev1.PersistentVolumeClaimSpec{
					StorageClassName: ptr.To(encryptedStorageClass),
					AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteMany},
					Resources: corev1.VolumeResourceRequirements{
						Requests: corev1.ResourceList{
							corev1.ResourceStorage: resource.MustParse("10Gi"),
						},
					},
				},
			}
			Expect(ctx.Client.Create(ctx, encryptedPVC)).To(Succeed())
		})

		AfterEach(func() {
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.VMSharedDisks = false
			})
		})

		// countClassGets replaces the validator's client with one that
		// counts StorageClass and VolumeAttributesClass reads by name in
		// storageClassGets and vacGets, and that
		// fails reads of failingStorageClass with an error other than
		// NotFound.
		countClassGets := func(ctx *unitValidatingWebhookContext) {
			storageClassGets = map[string]int{}
			vacGets = map[string]int{}
			ctx.Client = interceptor.NewClient(
				ctx.Client.(client.WithWatch),
				interceptor.Funcs{
					Get: func(
						c context.Context,
						cli client.WithWatch,
						key client.ObjectKey,
						obj client.Object,
						opts ...client.GetOption) error {

						if _, ok := obj.(*storagev1.VolumeAttributesClass); ok {
							vacGets[key.Name]++
						}
						if _, ok := obj.(*storagev1.StorageClass); ok {
							storageClassGets[key.Name]++
							if key.Name == failingStorageClass {
								return fmt.Errorf("fake error reading %s", key.Name)
							}
						}
						return cli.Get(c, key, obj, opts...)
					},
				})
			ctx.Validator = vmvalidation.NewValidator(ctx.Client)
		}

		// pvcClasses is the StorageClass and VolumeAttributesClass of a PVC.
		// Either may be empty.
		type pvcClasses struct {
			storageClass string
			vac          string
		}

		// createVAC creates a VolumeAttributesClass with the given name whose
		// storage policy is the one of the encrypted or non-encrypted
		// StorageClass.
		createVAC := func(
			ctx *unitValidatingWebhookContext,
			name string,
			encrypted bool) {

			scName := nonEncryptedStorageClass
			if encrypted {
				scName = encryptedStorageClass
			}
			var sc storagev1.StorageClass
			Expect(ctx.Client.Get(ctx, client.ObjectKey{Name: scName}, &sc)).To(Succeed())
			vac := builder.DummyVolumeAttributesClassWithID(sc.Parameters["storagePolicyID"])
			vac.Name = name
			Expect(ctx.Client.Create(ctx, vac)).To(Succeed())
		}

		// multiWriterPVCVolumesWithClasses is like multiWriterPVCVolumes, but
		// each PVC may also specify a VolumeAttributesClass.
		multiWriterPVCVolumesWithClasses := func(
			ctx *unitValidatingWebhookContext,
			classes ...pvcClasses,
		) []vmopv1.VirtualMachineVolume {

			vols := make([]vmopv1.VirtualMachineVolume, len(classes))
			for i, c := range classes {
				pvc := &corev1.PersistentVolumeClaim{
					ObjectMeta: metav1.ObjectMeta{
						Name:      fmt.Sprintf("multi-pvc-%d", i),
						Namespace: ctx.vm.Namespace,
					},
					Spec: corev1.PersistentVolumeClaimSpec{
						StorageClassName:          new(c.storageClass),
						VolumeAttributesClassName: new(c.vac),
						AccessModes: []corev1.PersistentVolumeAccessMode{
							corev1.ReadWriteMany,
						},
					},
				}
				if c.storageClass == "" {
					pvc.Spec.StorageClassName = nil
				}
				if c.vac == "" {
					pvc.Spec.VolumeAttributesClassName = nil
				}
				Expect(ctx.Client.Create(ctx, pvc)).To(Succeed())

				vols[i] = vmopv1.VirtualMachineVolume{
					Name: fmt.Sprintf("vol-%d", i),
					VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
						PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
							PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
								ClaimName: pvc.Name,
							},
						},
					},
					SharingMode: vmopv1.VolumeSharingModeMultiWriter,
				}
			}
			return vols
		}

		// multiWriterPVCVolumes creates one ReadWriteMany PVC per entry in
		// storageClassNames, each using that storage class, and returns a
		// MultiWriter volume for every PVC. Each volume gets its own PVC so
		// the only thing shared between volumes is the storage class.
		multiWriterPVCVolumes := func(
			ctx *unitValidatingWebhookContext,
			storageClassNames ...string,
		) []vmopv1.VirtualMachineVolume {

			classes := make([]pvcClasses, len(storageClassNames))
			for i, scName := range storageClassNames {
				classes[i] = pvcClasses{storageClass: scName}
			}
			return multiWriterPVCVolumesWithClasses(ctx, classes...)
		}

		// expectVolumeErrors asserts that the response denies exactly
		// the volumes at wantIdx with the MultiWriter encryption error.
		// Each assertion pins the complete error string, so a different
		// rule failing on the same path cannot satisfy it.
		expectVolumeErrors := func(
			response admission.Response, total int, wantIdx ...int) {

			GinkgoHelper()

			reasons := string(response.Result.Reason)
			for i := range total {
				expectedErr := fmt.Sprintf(
					"spec.volumes[%d].sharingMode: Invalid value: \"MultiWriter\": "+
						"MultiWriter disk sharing is not supported for encrypted volumes",
					i)
				if slices.Contains(wantIdx, i) {
					Expect(reasons).To(ContainSubstring(expectedErr))
				} else {
					Expect(reasons).ToNot(ContainSubstring(expectedErr))
				}
			}
		}

		// setupPVCWithVAC creates a PVC that specifies the non-encrypted
		// StorageClass and a VolumeAttributesClass, whose storage policy is
		// encrypted or not, and sets the StoragePolicyMutability capability. It
		// returns the name of the PVC.
		setupPVCWithVAC := func(
			ctx *unitValidatingWebhookContext,
			vacEncrypted, capabilityEnabled bool) string {

			const (
				vacProfileID = "5c1c9d1e-2f0d-4c19-9a52-6e3c8b2f1a77"
				pvcName      = "pvc-with-vac"
			)

			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.StoragePolicyMutability = capabilityEnabled
			})

			vac := builder.DummyVolumeAttributesClassWithID(vacProfileID)
			Expect(ctx.Client.Create(ctx, vac)).To(Succeed())
			markStoragePolicyEncrypted(ctx, vacProfileID, vacEncrypted)

			Expect(ctx.Client.Create(ctx, &corev1.PersistentVolumeClaim{
				ObjectMeta: metav1.ObjectMeta{
					Name:      pvcName,
					Namespace: ctx.vm.Namespace,
				},
				Spec: corev1.PersistentVolumeClaimSpec{
					StorageClassName:          ptr.To(nonEncryptedStorageClass),
					VolumeAttributesClassName: ptr.To(vac.Name),
					AccessModes:               []corev1.PersistentVolumeAccessMode{corev1.ReadWriteMany},
					Resources: corev1.VolumeResourceRequirements{
						Requests: corev1.ResourceList{
							corev1.ResourceStorage: resource.MustParse("10Gi"),
						},
					},
				},
			})).To(Succeed())

			return pvcName
		}

		DescribeTable("validate PVC access mode and sharing mode combinations",
			func(testName string,
				setup func(*unitValidatingWebhookContext),
				expectAllowed bool) {

				if ctx.vm != nil {
					ctx.vm.Annotations[pkgconst.UpgradedToFeatureVersionAnnotationKey] = vmopv1util.ActivatedFeatureVersion(ctx).String()
				}
				if ctx.oldVM != nil {
					ctx.oldVM.Annotations[pkgconst.UpgradedToFeatureVersionAnnotationKey] = vmopv1util.ActivatedFeatureVersion(ctx).String()
				}

				setup(ctx)
				bypassUpgradeCheck(&ctx.Context, ctx.vm, ctx.oldVM)

				// Set controllerBusNumber on volumes to simulate mutation webhook
				setControllerForPVC(ctx.vm)
				if ctx.oldVM != nil {
					setControllerForPVC(ctx.oldVM)
				}

				var err error
				ctx.WebhookRequestContext.Obj, err = builder.ToUnstructured(ctx.vm)
				Expect(err).ToNot(HaveOccurred())
				ctx.WebhookRequestContext.OldObj, err = builder.ToUnstructured(ctx.oldVM)
				Expect(err).ToNot(HaveOccurred())

				response := ctx.ValidateUpdate(&ctx.WebhookRequestContext)
				Expect(response.Allowed).To(Equal(expectAllowed))
			},
			Entry("should reject when only volume is updated with invalid combination",
				"only-volume-updated-invalid",
				func(ctx *unitValidatingWebhookContext) {
					// Create a ReadWriteOnce PVC
					pvc := &corev1.PersistentVolumeClaim{
						ObjectMeta: metav1.ObjectMeta{
							Name:      dummyPVCName,
							Namespace: ctx.vm.Namespace,
						},
						Spec: corev1.PersistentVolumeClaimSpec{
							AccessModes: []corev1.PersistentVolumeAccessMode{
								corev1.ReadWriteOnce,
							},
						},
					}
					Expect(ctx.Client.Create(ctx, pvc)).To(Succeed())

					// Ensure oldVM and vm have the same hardware
					scsiController := vmopv1.SCSIControllerSpec{
						BusNumber:   0,
						SharingMode: vmopv1.VirtualControllerSharingModeNone,
					}
					ctx.oldVM.Spec.Hardware.SCSIControllers = []vmopv1.SCSIControllerSpec{
						scsiController,
					}
					ctx.vm.Spec.Hardware.SCSIControllers = []vmopv1.SCSIControllerSpec{
						scsiController,
					}

					// Configure oldVM with a valid volume
					oldVol := vmopv1.VirtualMachineVolume{
						Name: "old-volume",
						VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
							PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
								PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
									ClaimName: dummyPVCName,
								},
							},
						},
						SharingMode: vmopv1.VolumeSharingModeNone,
					}
					ctx.oldVM.Spec.Volumes = []vmopv1.VirtualMachineVolume{oldVol}

					// Configure vm with an invalid volume (ReadWriteOnce with MultiWriter)
					newVol := vmopv1.VirtualMachineVolume{
						Name: "new-volume",
						VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
							PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
								PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
									ClaimName: dummyPVCName,
								},
							},
						},
						SharingMode: vmopv1.VolumeSharingModeMultiWriter,
					}
					ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{newVol}
				},
				false,
			),

			Entry("should reject when only hardware is updated with invalid combination",
				"only-hardware-updated-invalid",
				func(ctx *unitValidatingWebhookContext) {
					// Create a ReadWriteOnce PVC
					pvc := &corev1.PersistentVolumeClaim{
						ObjectMeta: metav1.ObjectMeta{
							Name:      dummyPVCName,
							Namespace: ctx.vm.Namespace,
						},
						Spec: corev1.PersistentVolumeClaimSpec{
							AccessModes: []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
						},
					}
					Expect(ctx.Client.Create(ctx, pvc)).To(Succeed())

					// Ensure oldVM and vm have the same volume
					vol := vmopv1.VirtualMachineVolume{
						Name: "test-volume",
						VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
							PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
								PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
									ClaimName: dummyPVCName,
								},
							},
						},
						SharingMode:         vmopv1.VolumeSharingModeNone,
						ControllerType:      vmopv1.VirtualControllerTypeSCSI,
						ControllerBusNumber: ptr.To[int32](0),
					}
					ctx.oldVM.Spec.Volumes = []vmopv1.VirtualMachineVolume{vol}
					ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{vol}

					// Configure oldVM with a valid controller (None sharing)
					oldScsiController := vmopv1.SCSIControllerSpec{
						BusNumber:   0,
						SharingMode: vmopv1.VirtualControllerSharingModeNone,
					}
					ctx.oldVM.Spec.Hardware.SCSIControllers = []vmopv1.SCSIControllerSpec{
						oldScsiController,
					}

					// Configure vm with an invalid controller (Physical sharing)
					newScsiController := vmopv1.SCSIControllerSpec{
						BusNumber:   0,
						SharingMode: vmopv1.VirtualControllerSharingModePhysical,
					}
					ctx.vm.Spec.Hardware.SCSIControllers = []vmopv1.SCSIControllerSpec{
						newScsiController,
					}
				},
				false,
			),

			Entry("should allow when neither volume nor hardware has changed",
				"neither-volume-nor-hardware-changed",
				func(ctx *unitValidatingWebhookContext) {
					ctx.oldVM.Spec.Volumes = []vmopv1.VirtualMachineVolume{
						{
							Name: "non-existent-volume",
							VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
								PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
									PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
										ClaimName: "non-existent-pvc",
									},
								},
							},
							SharingMode:         vmopv1.VolumeSharingModeNone,
							ControllerType:      vmopv1.VirtualControllerTypeSCSI,
							ControllerBusNumber: ptr.To(int32(1)),
						},
					}

					ctx.oldVM.Spec.Hardware.SCSIControllers = []vmopv1.SCSIControllerSpec{
						{
							BusNumber:   1,
							Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
							SharingMode: vmopv1.VirtualControllerSharingModeNone,
						},
					}

					ctx.vm = ctx.oldVM.DeepCopy()
				},
				true,
			),

			Entry("should allow when vm operator account updates with invalid combination",
				"privileged-account-invalid-combination",
				func(ctx *unitValidatingWebhookContext) {
					// Mark as privileged account
					ctx.IsVMOperatorAccount = true

					// Create a ReadWriteOnce PVC
					pvc := &corev1.PersistentVolumeClaim{
						ObjectMeta: metav1.ObjectMeta{
							Name:      dummyPVCName,
							Namespace: ctx.vm.Namespace,
						},
						Spec: corev1.PersistentVolumeClaimSpec{
							AccessModes: []corev1.PersistentVolumeAccessMode{
								corev1.ReadWriteOnce,
							},
						},
					}
					Expect(ctx.Client.Create(ctx, pvc)).To(Succeed())

					// Ensure oldVM and vm have the same hardware.
					ctx.oldVM.Spec.Hardware.SCSIControllers = []vmopv1.SCSIControllerSpec{
						{
							BusNumber:   0,
							Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
							SharingMode: vmopv1.VirtualControllerSharingModeNone,
						},
						{
							BusNumber:   1,
							Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
							SharingMode: vmopv1.VirtualControllerSharingModeNone,
						},
					}
					ctx.vm.Spec.Hardware = ctx.oldVM.Spec.Hardware.DeepCopy()

					// Configure oldVM with a valid volume.
					oldVol := vmopv1.VirtualMachineVolume{
						Name: "old-volume",
						VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
							PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
								PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
									ClaimName: dummyPVCName,
								},
							},
						},
						SharingMode:         vmopv1.VolumeSharingModeNone,
						ControllerType:      vmopv1.VirtualControllerTypeSCSI,
						ControllerBusNumber: ptr.To(int32(1)),
						UnitNumber:          ptr.To(int32(0)),
					}
					ctx.oldVM.Spec.Volumes = []vmopv1.VirtualMachineVolume{oldVol}

					// Configure vm with an invalid volume (ReadWriteOnce with MultiWriter)
					// but should be allowed for privileged account.
					newVol := vmopv1.VirtualMachineVolume{
						Name: "new-volume",
						VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
							PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
								PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
									ClaimName: dummyPVCName,
								},
							},
						},
						SharingMode:         vmopv1.VolumeSharingModeMultiWriter,
						ControllerType:      vmopv1.VirtualControllerTypeSCSI,
						ControllerBusNumber: ptr.To(int32(1)),
						UnitNumber:          ptr.To(int32(1)),
					}
					ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{newVol}
				},
				true,
			),
		)

		DescribeTable("validate Volume Encryption and Sharing Mode",
			func(params testParams) {
				if params.setup != nil {
					params.setup(ctx)
				}
				if !params.skipSetControllerForPVC {
					setControllerForPVC(ctx.vm)
					if ctx.oldVM != nil {
						setControllerForPVC(ctx.oldVM)
					}
				}
				if !params.skipBypassUpgradeCheck {
					bypassUpgradeCheck(&ctx.Context, ctx.vm, ctx.oldVM)
				}

				var err error
				ctx.WebhookRequestContext.Obj, err = builder.ToUnstructured(ctx.vm)
				Expect(err).ToNot(HaveOccurred())

				if ctx.oldVM != nil {
					ctx.WebhookRequestContext.OldObj, err = builder.ToUnstructured(ctx.oldVM)
					Expect(err).ToNot(HaveOccurred())
				}

				response := ctx.ValidateUpdate(&ctx.WebhookRequestContext)
				Expect(response.Allowed).To(Equal(params.expectAllowed))
				if params.validate != nil {
					params.validate(response)
				}
			},

			Entry("should allow non-encrypted PVC volume with MultiWriter",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name: "test-volume",
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: nonEncryptedPVCName,
										},
									},
								},
								SharingMode: vmopv1.VolumeSharingModeMultiWriter,
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("should deny encrypted PVC volume with MultiWriter",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name: "test-volume",
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: encryptedPVCName,
										},
									},
								},
								SharingMode: vmopv1.VolumeSharingModeMultiWriter,
							},
						}
					},
					validate: doValidateWithMsg(
						"MultiWriter disk sharing is not supported for encrypted volumes",
					),
				},
			),

			Entry("should deny a PVC under an encrypted VolumeAttributesClass with MultiWriter when its StorageClass is not encrypted",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pvcName := setupPVCWithVAC(ctx, true, true)
						ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name: "test-volume",
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: pvcName,
										},
									},
								},
								SharingMode: vmopv1.VolumeSharingModeMultiWriter,
							},
						}
					},
					validate: doValidateWithMsg(
						"MultiWriter disk sharing is not supported for encrypted volumes",
					),
				},
			),

			Entry("should allow a PVC under a VolumeAttributesClass that is not encrypted with MultiWriter",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pvcName := setupPVCWithVAC(ctx, false, true)
						ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name: "test-volume",
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: pvcName,
										},
									},
								},
								SharingMode: vmopv1.VolumeSharingModeMultiWriter,
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("should ignore the VolumeAttributesClass of a PVC with MultiWriter while the StoragePolicyMutability capability is disabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pvcName := setupPVCWithVAC(ctx, true, false)
						ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name: "test-volume",
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: pvcName,
										},
									},
								},
								SharingMode: vmopv1.VolumeSharingModeMultiWriter,
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("should allow non-encrypted PVC volume with non-MultiWriter",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name: "test-volume",
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: nonEncryptedPVCName,
										},
									},
								},
								SharingMode: vmopv1.VolumeSharingModeNone,
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("should allow encrypted PVC volume without MultiWriter sharing mode",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name: "test-volume",
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: encryptedPVCName,
										},
									},
								},
								SharingMode: vmopv1.VolumeSharingModeNone,
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("should deny only the encrypted PVC volumes when encrypted and non-encrypted storage classes are interleaved",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						countClassGets(ctx)
						ctx.vm.Spec.Volumes = multiWriterPVCVolumes(
							ctx,
							nonEncryptedStorageClass, encryptedStorageClass, nonEncryptedStorageClass, encryptedStorageClass, nonEncryptedStorageClass,
						)
					},
					validate: func(response admission.Response) {
						expectVolumeErrors(response, 5, 1, 3)
						Expect(storageClassGets).To(HaveKeyWithValue(nonEncryptedStorageClass, 1))
						Expect(storageClassGets).To(HaveKeyWithValue(encryptedStorageClass, 1))
					},
				},
			),

			Entry("should deny only the encrypted PVC volume when it follows several non-encrypted volumes sharing a storage class",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Volumes = multiWriterPVCVolumes(
							ctx,
							nonEncryptedStorageClass, nonEncryptedStorageClass, nonEncryptedStorageClass, encryptedStorageClass,
						)
					},
					validate: func(response admission.Response) {
						expectVolumeErrors(response, 4, 3)
					},
				},
			),

			Entry("should allow multiple non-encrypted PVC volumes sharing a storage class",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						countClassGets(ctx)
						ctx.vm.Spec.Volumes = multiWriterPVCVolumes(
							ctx,
							nonEncryptedStorageClass, nonEncryptedStorageClass, nonEncryptedStorageClass,
						)
					},
					validate: func(admission.Response) {
						Expect(storageClassGets).To(HaveKeyWithValue(nonEncryptedStorageClass, 1))
					},
					expectAllowed: true,
				},
			),

			Entry("should treat a missing storage class as not encrypted",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						countClassGets(ctx)
						ctx.vm.Spec.Volumes = multiWriterPVCVolumes(
							ctx,
							"missing-storage-class", "missing-storage-class", encryptedStorageClass, "missing-storage-class",
						)
					},
					validate: func(response admission.Response) {
						expectVolumeErrors(response, 4, 2)
						Expect(storageClassGets).To(HaveKeyWithValue("missing-storage-class", 1))
					},
				},
			),

			Entry("should not cache a failed storage class lookup or let it affect other volumes",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						countClassGets(ctx)
						ctx.vm.Spec.Volumes = multiWriterPVCVolumes(
							ctx,
							failingStorageClass, failingStorageClass, encryptedStorageClass, failingStorageClass,
						)
					},
					validate: func(response admission.Response) {
						expectVolumeErrors(response, 4, 2)
						Expect(storageClassGets).To(HaveKeyWithValue(failingStorageClass, 3))
					},
				},
			),

			Entry("should use the VolumeAttributesClass's storage policy, not the StorageClass's, for a PVC under a VolumeAttributesClass",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						createVAC(ctx, "enc-vac", true)
						createVAC(ctx, "plain-vac", false)
						ctx.vm.Spec.Volumes = multiWriterPVCVolumesWithClasses(
							ctx,
							pvcClasses{nonEncryptedStorageClass, "enc-vac"},
							pvcClasses{encryptedStorageClass, "plain-vac"},
						)
					},
					validate: func(response admission.Response) {
						expectVolumeErrors(response, 2, 0)
					},
				},
			),

			Entry("should look up each VolumeAttributesClass once for PVCs sharing it",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						createVAC(ctx, "enc-vac", true)
						createVAC(ctx, "plain-vac", false)
						countClassGets(ctx)
						ctx.vm.Spec.Volumes = multiWriterPVCVolumesWithClasses(
							ctx,
							pvcClasses{nonEncryptedStorageClass, "enc-vac"},
							pvcClasses{nonEncryptedStorageClass, "plain-vac"},
							pvcClasses{encryptedStorageClass, "enc-vac"},
							pvcClasses{encryptedStorageClass, "plain-vac"},
							pvcClasses{nonEncryptedStorageClass, "enc-vac"},
						)
					},
					validate: func(response admission.Response) {
						expectVolumeErrors(response, 5, 0, 2, 4)
						Expect(vacGets).To(HaveKeyWithValue("enc-vac", 1))
						Expect(vacGets).To(HaveKeyWithValue("plain-vac", 1))
						// The VolumeAttributesClass takes precedence, so no
						// StorageClass is read.
						Expect(storageClassGets).ToNot(HaveKey(nonEncryptedStorageClass))
						Expect(storageClassGets).ToNot(HaveKey(encryptedStorageClass))
					},
				},
			),

			Entry("should not mix up a StorageClass and a VolumeAttributesClass that share a name",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						// The VolumeAttributesClass has the same name as the
						// encrypted StorageClass, but its policy is not
						// encrypted.
						createVAC(ctx, encryptedStorageClass, false)
						countClassGets(ctx)
						ctx.vm.Spec.Volumes = multiWriterPVCVolumesWithClasses(
							ctx,
							pvcClasses{storageClass: encryptedStorageClass},
							pvcClasses{nonEncryptedStorageClass, encryptedStorageClass},
							pvcClasses{storageClass: encryptedStorageClass},
							pvcClasses{nonEncryptedStorageClass, encryptedStorageClass},
						)
					},
					validate: func(response admission.Response) {
						expectVolumeErrors(response, 4, 0, 2)
						Expect(storageClassGets).To(HaveKeyWithValue(encryptedStorageClass, 1))
						Expect(vacGets).To(HaveKeyWithValue(encryptedStorageClass, 1))
					},
				},
			),

			Entry("should ignore the VolumeAttributesClass of a PVC when the StoragePolicyMutability feature is disabled",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
							config.Features.StoragePolicyMutability = false
						})
						createVAC(ctx, "plain-vac", false)
						countClassGets(ctx)
						ctx.vm.Spec.Volumes = multiWriterPVCVolumesWithClasses(
							ctx,
							pvcClasses{encryptedStorageClass, "plain-vac"},
						)
					},
					validate: func(response admission.Response) {
						expectVolumeErrors(response, 1, 0)
						Expect(vacGets).To(BeEmpty())
						Expect(storageClassGets).To(HaveKeyWithValue(encryptedStorageClass, 1))
					},
				},
			),

			Entry("should not cache a failed VolumeAttributesClass lookup or let it affect other volumes",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						createVAC(ctx, "enc-vac", true)
						countClassGets(ctx)
						ctx.vm.Spec.Volumes = multiWriterPVCVolumesWithClasses(
							ctx,
							pvcClasses{nonEncryptedStorageClass, "missing-vac"},
							pvcClasses{nonEncryptedStorageClass, "enc-vac"},
							pvcClasses{nonEncryptedStorageClass, "missing-vac"},
						)
					},
					validate: func(response admission.Response) {
						expectVolumeErrors(response, 3, 1)
						Expect(vacGets).To(HaveKeyWithValue("missing-vac", 2))
						Expect(vacGets).To(HaveKeyWithValue("enc-vac", 1))
					},
				},
			),

			Entry("should skip validation when volume has not changed",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						// Set up an encrypted volume with MultiWriter in both old and new
						volume := vmopv1.VirtualMachineVolume{
							Name: "test-volume",
							VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
								PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
									PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
										ClaimName: encryptedPVCName,
									},
								},
							},
							SharingMode: vmopv1.VolumeSharingModeMultiWriter,
						}

						ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{volume}
						ctx.oldVM.Spec.Volumes = []vmopv1.VirtualMachineVolume{volume}
					},
					expectAllowed: true, // Validation is skipped because volume hasn't changed
				},
			),

			Entry("should validate when volume changes from non-MultiWriter to MultiWriter with encryption",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						// New VM: MultiWriter
						ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name: "test-volume",
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: encryptedPVCName,
										},
									},
								},
								SharingMode: vmopv1.VolumeSharingModeMultiWriter, // Changed to MultiWriter
							},
						}

						// Old VM: None sharing mode
						ctx.oldVM.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name: "test-volume",
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: encryptedPVCName,
										},
									},
								},
								SharingMode: vmopv1.VolumeSharingModeNone,
							},
						}
					},
					validate: doValidateWithMsg(
						"MultiWriter disk sharing is not supported for encrypted volumes",
					),
				},
			),

			Entry("should deny encrypted PVC with Physical controller sharing",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Hardware.SCSIControllers = []vmopv1.SCSIControllerSpec{
							{
								BusNumber:   0,
								Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
								SharingMode: vmopv1.VirtualControllerSharingModePhysical,
							},
						}
						ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name: "test-volume",
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: encryptedPVCName,
										},
									},
								},
								ControllerType:      vmopv1.VirtualControllerTypeSCSI,
								ControllerBusNumber: ptr.To(int32(0)),
								UnitNumber:          ptr.To(int32(0)),
							},
						}
					},
					validate: doValidateWithMsg(
						"Controller with sharing mode Physical is not supported for encrypted volumes",
					),
				},
			),

			Entry("should deny encrypted PVC with Virtual controller sharing",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Hardware.SCSIControllers = []vmopv1.SCSIControllerSpec{
							{
								BusNumber:   0,
								Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
								SharingMode: vmopv1.VirtualControllerSharingModeVirtual,
							},
						}
						ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name: "test-volume",
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: encryptedPVCName,
										},
									},
								},
								ControllerType:      vmopv1.VirtualControllerTypeSCSI,
								ControllerBusNumber: ptr.To(int32(0)),
								UnitNumber:          ptr.To(int32(0)),
							},
						}
					},
					validate: doValidateWithMsg(
						"Controller with sharing mode Virtual is not supported for encrypted volumes",
					),
				},
			),

			Entry("should allow encrypted PVC with None controller sharing",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Hardware.SCSIControllers = []vmopv1.SCSIControllerSpec{
							{
								BusNumber:   0,
								Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
								SharingMode: vmopv1.VirtualControllerSharingModeNone,
							},
						}
						ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name: "test-volume",
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: encryptedPVCName,
										},
									},
								},
								ControllerType:      vmopv1.VirtualControllerTypeSCSI,
								ControllerBusNumber: ptr.To(int32(0)),
								UnitNumber:          ptr.To(int32(0)),
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("should allow encrypted PVC with Physical NVME controller",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Hardware.NVMEControllers = []vmopv1.NVMEControllerSpec{
							{
								BusNumber:   0,
								SharingMode: vmopv1.VirtualControllerSharingModePhysical,
							},
						}
						ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name: "test-volume",
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: encryptedPVCName,
										},
									},
								},
								ControllerType:      vmopv1.VirtualControllerTypeNVME,
								ControllerBusNumber: ptr.To(int32(0)),
								UnitNumber:          ptr.To(int32(0)),
							},
						}
					},
					expectAllowed: true, // NVME controllers are not restricted for encryption
				},
			),

			Entry("should allow encrypted PVC with Virtual NVME controller",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Hardware.NVMEControllers = []vmopv1.NVMEControllerSpec{
							{
								BusNumber:   0,
								SharingMode: vmopv1.VirtualControllerSharingModeVirtual,
							},
						}
						ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name: "test-volume",
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: encryptedPVCName,
										},
									},
								},
								ControllerType:      vmopv1.VirtualControllerTypeNVME,
								ControllerBusNumber: ptr.To(int32(0)),
								UnitNumber:          ptr.To(int32(0)),
							},
						}
					},
					expectAllowed: true, // NVME controllers are not restricted for encryption
				},
			),

			Entry("should allow encrypted PVC with None NVME controller",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Hardware.NVMEControllers = []vmopv1.NVMEControllerSpec{
							{
								BusNumber:   0,
								SharingMode: vmopv1.VirtualControllerSharingModeNone,
							},
						}
						ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name: "test-volume",
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: encryptedPVCName,
										},
									},
								},
								ControllerType:      vmopv1.VirtualControllerTypeNVME,
								ControllerBusNumber: ptr.To(int32(0)),
								UnitNumber:          ptr.To(int32(0)),
							},
						}
					},
					expectAllowed: true,
				},
			),

			Entry("should handle volume with non-existent SCSI controller gracefully",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						// No controllers defined in hardware spec
						ctx.vm.Spec.Hardware.SCSIControllers = []vmopv1.SCSIControllerSpec{}

						ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name: "test-volume",
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: encryptedPVCName,
										},
									},
								},
								ControllerType:      vmopv1.VirtualControllerTypeSCSI,
								ControllerBusNumber: ptr.To(int32(0)), // Controller doesn't exist but bus number is valid
								UnitNumber:          ptr.To(int32(0)),
							},
						}
					},
					expectAllowed: true, // Should not fail - controller will be created by mutation webhook
				},
			),

			Entry("should deny MicrosoftWSFC volume with encrypted PVC even with Physical controller",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Hardware.SCSIControllers = []vmopv1.SCSIControllerSpec{
							{
								BusNumber:   0,
								Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
								SharingMode: vmopv1.VirtualControllerSharingModePhysical,
							},
						}
						ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name:            "wsfc-volume",
								ApplicationType: vmopv1.VolumeApplicationTypeMicrosoftWSFC,
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: encryptedPVCName,
										},
									},
								},
								DiskMode:            vmopv1.VolumeDiskModeIndependentPersistent,
								ControllerType:      vmopv1.VirtualControllerTypeSCSI,
								ControllerBusNumber: ptr.To(int32(0)),
								UnitNumber:          ptr.To(int32(0)),
							},
						}
					},
					validate: doValidateWithMsg(
						"Controller with sharing mode Physical is not supported for encrypted volumes",
					),
				},
			),

			Entry("should deny OracleRAC volume with encrypted PVC and MultiWriter",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Hardware.SCSIControllers = []vmopv1.SCSIControllerSpec{
							{
								BusNumber:   0,
								Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
								SharingMode: vmopv1.VirtualControllerSharingModeNone,
							},
						}
						ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name:            "oracle-volume",
								ApplicationType: vmopv1.VolumeApplicationTypeOracleRAC,
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: encryptedPVCName,
										},
									},
								},
								SharingMode:         vmopv1.VolumeSharingModeMultiWriter,
								DiskMode:            vmopv1.VolumeDiskModeIndependentPersistent,
								ControllerType:      vmopv1.VirtualControllerTypeSCSI,
								ControllerBusNumber: ptr.To(int32(0)),
								UnitNumber:          ptr.To(int32(0)),
							},
						}
					},
					validate: doValidateWithMsg(
						"MultiWriter disk sharing is not supported for encrypted volumes",
					),
				},
			),

			Entry("should deny RWX encrypted PVC with Physical SCSI controller",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						// Create RWX encrypted PVC explicitly
						rwxEncryptedPVC := &corev1.PersistentVolumeClaim{
							ObjectMeta: metav1.ObjectMeta{
								Name:      "rwx-encrypted-pvc",
								Namespace: ctx.vm.Namespace,
							},
							Spec: corev1.PersistentVolumeClaimSpec{
								StorageClassName: ptr.To(encryptedStorageClass),
								AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteMany},
								Resources: corev1.VolumeResourceRequirements{
									Requests: corev1.ResourceList{
										corev1.ResourceStorage: resource.MustParse("10Gi"),
									},
								},
							},
						}
						Expect(ctx.Client.Create(ctx, rwxEncryptedPVC)).To(Succeed())

						ctx.vm.Spec.Hardware.SCSIControllers = []vmopv1.SCSIControllerSpec{
							{
								BusNumber:   0,
								Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
								SharingMode: vmopv1.VirtualControllerSharingModePhysical,
							},
						}
						ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name: "test-volume",
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: "rwx-encrypted-pvc",
										},
									},
								},
								ControllerType:      vmopv1.VirtualControllerTypeSCSI,
								ControllerBusNumber: ptr.To(int32(0)),
								UnitNumber:          ptr.To(int32(0)),
							},
						}
					},
					validate: doValidateWithMsg(
						"Controller with sharing mode Physical is not supported for encrypted volumes",
					),
				},
			),

			Entry("should deny RWX encrypted PVC with Virtual SCSI controller",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						// Create RWX encrypted PVC explicitly
						rwxEncryptedPVC := &corev1.PersistentVolumeClaim{
							ObjectMeta: metav1.ObjectMeta{
								Name:      "rwx-encrypted-pvc-2",
								Namespace: ctx.vm.Namespace,
							},
							Spec: corev1.PersistentVolumeClaimSpec{
								StorageClassName: ptr.To(encryptedStorageClass),
								AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteMany},
								Resources: corev1.VolumeResourceRequirements{
									Requests: corev1.ResourceList{
										corev1.ResourceStorage: resource.MustParse("10Gi"),
									},
								},
							},
						}
						Expect(ctx.Client.Create(ctx, rwxEncryptedPVC)).To(Succeed())

						ctx.vm.Spec.Hardware.SCSIControllers = []vmopv1.SCSIControllerSpec{
							{
								BusNumber:   0,
								Type:        vmopv1.SCSIControllerTypeParaVirtualSCSI,
								SharingMode: vmopv1.VirtualControllerSharingModeVirtual,
							},
						}
						ctx.vm.Spec.Volumes = []vmopv1.VirtualMachineVolume{
							{
								Name: "test-volume",
								VirtualMachineVolumeSource: vmopv1.VirtualMachineVolumeSource{
									PersistentVolumeClaim: &vmopv1.PersistentVolumeClaimVolumeSource{
										PersistentVolumeClaimVolumeSource: corev1.PersistentVolumeClaimVolumeSource{
											ClaimName: "rwx-encrypted-pvc-2",
										},
									},
								},
								ControllerType:      vmopv1.VirtualControllerTypeSCSI,
								ControllerBusNumber: ptr.To(int32(0)),
								UnitNumber:          ptr.To(int32(0)),
							},
						}
					},
					validate: doValidateWithMsg(
						"Controller with sharing mode Virtual is not supported for encrypted volumes",
					),
				},
			),
		)
	})

	Context("VMServiceClasslessVM extraConfig validation", func() {
		var (
			ctx *unitValidatingWebhookContext
		)

		// Not the outer commonCreateAndUpdateValidations doTest: that closure binds a different ctx.
		doTest := func(args testParams) {
			doTestWithContext(ctx, args)
		}

		BeforeEach(func() {
			ctx = newUnitTestContextForValidatingWebhook(true)

			// Enable VMServiceClasslessVM feature for all tests in this context.
			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.VMServiceClasslessVM = true
			})

			bypassUpgradeCheck(&ctx.Context, ctx.vm, ctx.oldVM)
		})

		Context("VM-level extraConfig validation", func() {
			DescribeTable("should validate VM advanced extraConfig", doTest,
				Entry("should allow non-reserved extraConfig keys",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
								ExtraConfig: []common.KeyValuePair{
									{Key: "user.custom.setting", Value: "value1"},
									{Key: "custom.app.config", Value: "value2"},
								},
							}
						},
						expectAllowed: true,
					},
				),
				Entry("should reject first-class VMX keys",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
								ExtraConfig: []common.KeyValuePair{
									{Key: "numa.vcpu.preferHT", Value: "TRUE"},
								},
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg(`spec.advanced.extraConfig[0].key: Forbidden: numa.vcpu.preferHT: use the corresponding first-class field in spec.advanced instead`),
					},
				),
				Entry("should reject vmservice.* prefix",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
								ExtraConfig: []common.KeyValuePair{
									{Key: "vmservice.test.key", Value: "value"},
								},
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg(`spec.advanced.extraConfig[0].key: Forbidden: vmservice.test.key: this key is reserved for the system`),
					},
				),
				Entry("should reject guestinfo.* prefix",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
								ExtraConfig: []common.KeyValuePair{
									{Key: "guestinfo.custom.data", Value: "value"},
								},
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg(`spec.advanced.extraConfig[0].key: Forbidden: guestinfo.custom.data: this key is reserved for the system`),
					},
				),
				Entry("should reject vmx.reboot.powerCycle exact key",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
								ExtraConfig: []common.KeyValuePair{
									{Key: "vmx.reboot.powerCycle", Value: "TRUE"},
								},
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg(`spec.advanced.extraConfig[0].key: Forbidden: vmx.reboot.powerCycle: this key is reserved for the system`),
					},
				),
				Entry("should reject GOSC reserved keys",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
								ExtraConfig: []common.KeyValuePair{
									{Key: "tools.deployPkg.fileName", Value: "package.tar"},
								},
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg(`spec.advanced.extraConfig[0].key: Forbidden: tools.deployPkg.fileName: this key is reserved for the system`),
					},
				),
				Entry("should reject ethernet device-scoped keys",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
								ExtraConfig: []common.KeyValuePair{
									{Key: "ethernet0.ctxPerDev", Value: "1"},
								},
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg(`spec.advanced.extraConfig[0].key: Forbidden: ethernet0.ctxPerDev: use spec.network.interfaces[].vmxnet3 or advancedProperties instead`),
					},
				),
			)
		})

		Context("Network interface advancedProperties validation", func() {
			DescribeTable("should validate NIC advancedProperties", doTest,
				Entry("should allow non-conflicting advancedProperties",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
								Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
									{
										Name: "eth0",
										Type: vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3,
										AdvancedProperties: []common.KeyValuePair{
											{Key: "custom.nic.setting", Value: "value1"},
											{Key: "user.network.config", Value: "value2"},
										},
									},
								},
							}
						},
						expectAllowed: true,
					},
				),
				Entry("should reject first-class NIC properties (bare key)",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
								Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
									{
										Name: "eth0",
										Type: vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3,
										AdvancedProperties: []common.KeyValuePair{
											{Key: "ctxPerDev", Value: "1"},
										},
									},
								},
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg(`spec.network.interfaces[0].advancedProperties[0].key: Forbidden: ctxPerDev: use the corresponding first-class field in spec.network.interfaces[].vmxnet3 instead`),
					},
				),
				Entry("should reject first-class NIC properties (device-prefixed)",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
								Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
									{
										Name: "eth0",
										Type: vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3,
										AdvancedProperties: []common.KeyValuePair{
											{Key: "ethernet0.ctxPerDev", Value: "1"},
										},
									},
								},
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg(`spec.network.interfaces[0].advancedProperties[0].key: Forbidden: ethernet0.ctxPerDev: use the corresponding first-class field in spec.network.interfaces[].vmxnet3 instead`),
					},
				),
				Entry("should reject generic ethernet device-scoped keys",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
								Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
									{
										Name: "eth0",
										Type: vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3,
										AdvancedProperties: []common.KeyValuePair{
											{Key: "ethernet1.customSetting", Value: "value"},
										},
									},
								},
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg(`spec.network.interfaces[0].advancedProperties[0].key: Forbidden: ethernet1.customSetting: use the bare key name without the network device prefix`),
					},
				),
				Entry("should reject system reserved network device properties",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
								Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
									{
										Name: "eth0",
										Type: vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3,
										AdvancedProperties: []common.KeyValuePair{
											{Key: "present", Value: "TRUE"},
										},
									},
								},
							}
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.network.interfaces[0].advancedProperties[0].key: Forbidden: present: this key is reserved for the system"),
					},
				),
			)
		})

		Context("VMXNet3 validation", func() {
			setupVMXNet3Test := func(ctx *unitValidatingWebhookContext, interfaceType vmopv1.VirtualMachineNetworkInterfaceType, pnicFeatures []vmopv1.PNICQueueFeature) {
				ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
					Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{
							Name: "eth0",
							Type: interfaceType,
							VMXNet3: &vmopv1.VirtualMachineNetworkInterfaceVMXNet3Spec{
								PNICFeatures: pnicFeatures,
							},
						},
					},
				}
			}

			DescribeTable("should validate PNICFeatures", doTest,
				// Valid values
				Entry("should allow enum values",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							setupVMXNet3Test(ctx, vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3,
								[]vmopv1.PNICQueueFeature{vmopv1.PNICQueueFeatureLargeReceiveOffload, vmopv1.PNICQueueFeatureReceiveSideScaling})
						},
						expectAllowed: true,
					},
				),
				Entry("should allow power-of-2 integers",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							setupVMXNet3Test(ctx, vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3,
								[]vmopv1.PNICQueueFeature{"1", "2", "4", "8", "16", "1024"})
						},
						expectAllowed: true,
					},
				),

				// Invalid values
				Entry("should reject zero",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							setupVMXNet3Test(ctx, vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3,
								[]vmopv1.PNICQueueFeature{"0"})
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.network.interfaces[0].vmxnet3.pnicFeatures[0]: Invalid value: \"0\": must be a known enum value (LargeReceiveOffload, ReceiveSideScaling) or a power-of-2 integer (1,2,4,8,16,32,...)"),
					},
				),
				Entry("should reject non-power-of-2 integers",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							setupVMXNet3Test(ctx, vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3,
								[]vmopv1.PNICQueueFeature{"3"})
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.network.interfaces[0].vmxnet3.pnicFeatures[0]: Invalid value: \"3\": must be a known enum value (LargeReceiveOffload, ReceiveSideScaling) or a power-of-2 integer (1,2,4,8,16,32,...)"),
					},
				),
				Entry("should reject non-integers",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							setupVMXNet3Test(ctx, vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3,
								[]vmopv1.PNICQueueFeature{"abc"})
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.network.interfaces[0].vmxnet3.pnicFeatures[0]: Invalid value: \"abc\": must be a known enum value (LargeReceiveOffload, ReceiveSideScaling) or a power-of-2 integer (1,2,4,8,16,32,...)"),
					},
				),
				Entry("should reject VMXNet3 config with SRIOV type",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							setupVMXNet3Test(ctx, vmopv1.VirtualMachineNetworkInterfaceTypeSRIOV,
								[]vmopv1.PNICQueueFeature{vmopv1.PNICQueueFeatureLargeReceiveOffload})
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.network.interfaces[0].vmxnet3: Forbidden: vmxnet3 configuration is only allowed when type is VMXNet3"),
					},
				),
			)

			setupCoalescingTest := func(ctx *unitValidatingWebhookContext, scheme vmopv1.CoalescingScheme, params string) {
				ctx.vm.Spec.Network = &vmopv1.VirtualMachineNetworkSpec{
					Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
						{
							Name: "eth0",
							Type: vmopv1.VirtualMachineNetworkInterfaceTypeVMXNet3,
							VMXNet3: &vmopv1.VirtualMachineNetworkInterfaceVMXNet3Spec{
								CoalescingScheme: &scheme,
								CoalescingParams: &params,
							},
						},
					},
				}
			}

			DescribeTable("should validate CoalescingParams", doTest,
				Entry("should allow valid 32-bit uint with RateBasedCoalescing",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							setupCoalescingTest(ctx, vmopv1.CoalescingSchemeRateBasedCoalescing, "100")
						},
						expectAllowed: true,
					},
				),
				Entry("should reject non-integer with RateBasedCoalescing",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							setupCoalescingTest(ctx, vmopv1.CoalescingSchemeRateBasedCoalescing, "abc")
						},
						expectAllowed: false,
						validate:      doValidateWithMsg("spec.network.interfaces[0].vmxnet3.coalescingParams: Invalid value: \"abc\": must be a valid 32-bit unsigned integer when coalescingScheme is RateBasedCoalescing"),
					},
				),
				Entry("should allow params string with non-RateBasedCoalescing",
					testParams{
						setup: func(ctx *unitValidatingWebhookContext) {
							setupCoalescingTest(ctx, vmopv1.CoalescingSchemeStatic, "64,64,64")
						},
						expectAllowed: true,
					},
				),
			)
		})

	})

	// The VMServiceClasslessVM extraConfig validation context above always uses an
	// update context (oldVM != nil) even when called from unitTestsValidateCreate.
	// This Context exercises the same validation on the create path (oldVM == nil).
	Context("VMServiceClasslessVM extraConfig validation - create path", func() {
		var ctx *unitValidatingWebhookContext

		doTest := func(args testParams) {
			doTestWithContext(ctx, args)
		}

		BeforeEach(func() {
			ctx = newUnitTestContextForValidatingWebhook(false) // create context: oldVM is nil

			pkgcfg.SetContext(ctx, func(config *pkgcfg.Config) {
				config.Features.VMServiceClasslessVM = true
			})

			bypassUpgradeCheck(&ctx.Context, ctx.vm)
		})

		DescribeTable("should validate VM advanced extraConfig on create", doTest,
			Entry("should allow non-reserved extraConfig keys",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
							ExtraConfig: []common.KeyValuePair{
								{Key: "user.custom.setting", Value: "value1"},
								{Key: "custom.app.config", Value: "value2"},
							},
						}
					},
					expectAllowed: true,
				},
			),
			Entry("should reject first-class VMX keys on create",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
							ExtraConfig: []common.KeyValuePair{
								{Key: "numa.vcpu.preferHT", Value: "TRUE"},
							},
						}
					},
					expectAllowed: false,
					validate:      doValidateWithMsg(`spec.advanced.extraConfig[0].key: Forbidden: numa.vcpu.preferHT: use the corresponding first-class field in spec.advanced instead`),
				},
			),
			Entry("should reject vmservice.* prefix on create",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
							ExtraConfig: []common.KeyValuePair{
								{Key: "vmservice.test.key", Value: "value"},
							},
						}
					},
					expectAllowed: false,
					validate:      doValidateWithMsg(`spec.advanced.extraConfig[0].key: Forbidden: vmservice.test.key: this key is reserved for the system`),
				},
			),
			Entry("should reject guestinfo. prefix on create",
				testParams{
					setup: func(ctx *unitValidatingWebhookContext) {
						ctx.vm.Spec.Advanced = &vmopv1.VirtualMachineAdvancedSpec{
							ExtraConfig: []common.KeyValuePair{
								{Key: "guestinfo.myKey", Value: "value"},
							},
						}
					},
					expectAllowed: false,
					validate:      doValidateWithMsg(`spec.advanced.extraConfig[0].key: Forbidden: guestinfo.myKey: this key is reserved for the system`),
				},
			),
		)
	})
}

// portSettingNameUpdateSetup returns a setup function for an update of a VM's
// only network interface, which is connected to a VPC network, from the old to
// the new port setting name. An empty name leaves the field unset.
func portSettingNameUpdateSetup(
	oldName, newName string) func(*unitValidatingWebhookContext) {

	newSpec := func(portSettingName string) *vmopv1.VirtualMachineNetworkSpec {
		return &vmopv1.VirtualMachineNetworkSpec{
			Interfaces: []vmopv1.VirtualMachineNetworkInterfaceSpec{
				{
					Name: "eth0",
					Network: &common.PartialObjectRef{
						TypeMeta: metav1.TypeMeta{
							APIVersion: "crd.nsx.vmware.com/v1alpha1",
							Kind:       "Subnet",
						},
						Name: "vpc-subnet",
					},
					PortSettingName: portSettingName,
				},
			},
		}
	}

	return func(ctx *unitValidatingWebhookContext) {
		ctx.oldVM.Spec.Network = newSpec(oldName)
		ctx.vm.Spec.Network = newSpec(newName)
	}
}
