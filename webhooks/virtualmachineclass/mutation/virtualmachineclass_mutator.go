// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package mutation

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"

	admissionv1 "k8s.io/api/admission/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	ctrlmgr "sigs.k8s.io/controller-runtime/pkg/manager"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	vmopv1 "github.com/vmware-tanzu/vm-operator/api/v1alpha6"
	"github.com/vmware-tanzu/vm-operator/pkg/builder"
	pkgcfg "github.com/vmware-tanzu/vm-operator/pkg/config"
	pkgctx "github.com/vmware-tanzu/vm-operator/pkg/context"
	"github.com/vmware-tanzu/vm-operator/pkg/util/classcpu"
	"github.com/vmware-tanzu/vm-operator/pkg/util/classzone"
)

const (
	webHookName = "default"
)

// +kubebuilder:webhook:path=/default-mutate-vmoperator-vmware-com-v1alpha6-virtualmachineclass,mutating=true,failurePolicy=fail,groups=vmoperator.vmware.com,resources=virtualmachineclasses,verbs=create;update,versions=v1alpha6,name=default.mutating.virtualmachineclass.v1alpha6.vmoperator.vmware.com,sideEffects=None,admissionReviewVersions=v1;v1beta1
// +kubebuilder:rbac:groups=vim.vmware.com,resources=configtargets,verbs=get;list;watch

// AddToManager adds the webhook to the provided manager.
func AddToManager(ctx *pkgctx.ControllerManagerContext, mgr ctrlmgr.Manager) error {
	hook, err := builder.NewMutatingWebhook(
		ctx, mgr, webHookName,
		NewMutatorWithMinCPUFrequency(mgr.GetClient(), cpuMinFrequencyFn(ctx)))
	if err != nil {
		return fmt.Errorf("failed to create mutation webhook: %w", err)
	}
	mgr.GetWebhookServer().Register(hook.Path, hook)

	return nil
}

// cpuMinFrequencyFn returns the function that reads the minimum host CPU
// frequency the VM provider cached, or nil if there is no provider.
func cpuMinFrequencyFn(ctx *pkgctx.ControllerManagerContext) func() uint64 {
	if ctx.VMProvider == nil {
		return nil
	}
	return ctx.VMProvider.CPUMinFrequencyMHz
}

// NewMutator returns the package's Mutator. It has no source for the minimum
// host CPU frequency when the classless VM capability is disabled, see
// NewMutatorWithMinCPUFrequency.
func NewMutator(c client.Client) builder.Mutator {
	return NewMutatorWithMinCPUFrequency(c, nil)
}

// NewMutatorWithMinCPUFrequency returns the package's Mutator. If the classless
// VM capability is enabled it reads the minimum host CPU frequency from the
// ConfigTargets. Otherwise it calls minCPUFrequencyMHz, which returns zero until
// the frequency is known.
func NewMutatorWithMinCPUFrequency(c client.Client, minCPUFrequencyMHz func() uint64) builder.Mutator {
	return mutator{
		client:             c,
		converter:          runtime.DefaultUnstructuredConverter,
		minCPUFrequencyMHz: minCPUFrequencyMHz,
	}
}

type mutator struct {
	client             client.Client
	converter          runtime.UnstructuredConverter
	minCPUFrequencyMHz func() uint64
}

func (m mutator) Mutate(ctx *pkgctx.WebhookRequestContext) admission.Response {
	modified, err := m.vmClassFromUnstructured(ctx.Obj)
	if err != nil {
		// The caller sent a value that does not decode, such as a malformed
		// quantity. Clients retry a server error, so report a bad request.
		return admission.Errored(http.StatusBadRequest, err)
	}

	var wasMutated bool

	switch ctx.Op {
	case admissionv1.Create:
		wasMutated = dropElevatedKeys(&modified.Spec)
		if SetIdentity(modified) {
			wasMutated = true
		}
		if m.applyDefaults(ctx, modified) {
			wasMutated = true
		}
	case admissionv1.Update:
		oldObj, err := m.vmClassFromUnstructured(ctx.OldObj)
		if err != nil {
			return admission.Errored(http.StatusInternalServerError, err)
		}
		// Only an update that changes the spec is defaulted, so metadata-only
		// writes, such as finalizer removal, stay untouched.
		specChanged := !apiequality.Semantic.DeepEqual(modified.Spec, oldObj.Spec)
		if SetControllerName(modified, oldObj) {
			wasMutated = true
		}
		// A typed default supplies the raw key's value, so remove the raw key.
		if dropElevatedKeys(&modified.Spec) {
			wasMutated = true
		}
		// A class written before spec.externalID and spec.name existed has
		// neither, so fill them on its next update.
		if SetIdentity(modified) {
			wasMutated = true
		}
		if specChanged && m.applyDefaults(ctx, modified) {
			wasMutated = true
		}
	case admissionv1.Delete, admissionv1.Connect:
		// No mutation is performed for these operations.
	}

	if ctx.Op == admissionv1.Create || ctx.Op == admissionv1.Update {
		if m.backfillZoneDefaults(ctx, modified) {
			wasMutated = true
		}
	}

	if !wasMutated {
		return admission.Allowed("")
	}

	rawModified, err := json.Marshal(modified)
	if err != nil {
		return admission.Errored(http.StatusInternalServerError, err)
	}
	return admission.PatchResponseFromRaw(ctx.RawObj, rawModified)
}

// applyDefaults defaults the fields the class mutating webhook owns when the
// VMServiceClasslessVM capability is enabled, and reports whether it changed
// any. Today that is only unlistedFieldPolicy. The webhook does not set the
// memory reservation lock for a class that attaches devices: whether a
// class's default VM is fully reserved is a validation (vmop-4325), because
// requests.memory equal to the size is an equally valid way to meet it.
// Number ranges are never completed.
func (m mutator) applyDefaults(
	ctx *pkgctx.WebhookRequestContext,
	vmClass *vmopv1.VirtualMachineClass) bool {

	if !pkgcfg.FromContext(ctx).Features.VMServiceClasslessVM {
		return false
	}
	// A class that is being deleted only has its finalizers removed.
	if !vmClass.DeletionTimestamp.IsZero() {
		return false
	}

	spec := &vmClass.Spec
	if spec.UnlistedFieldPolicy == "" {
		spec.UnlistedFieldPolicy = vmopv1.UnlistedFieldPolicyDeny
		return true
	}

	return false
}

// zoneStep resolves the defaults of a class that depend on zone data, which may
// not be available when the class is written. It reports whether it changed
// the class, and whether it resolved everything it is responsible for, which is
// false if it had to leave something unresolved because zone data was missing.
type zoneStep func(
	ctx *pkgctx.WebhookRequestContext,
	class *vmopv1.VirtualMachineClass) (mutated, resolved bool)

// zoneSteps returns the steps that resolve the zone-dependent defaults. To
// default a new field from zone data, add a step here and bump
// ClassZoneBackfillVersion in pkg/constants, so that classes written before it are not
// ready until they are written again.
func (m mutator) zoneSteps() []zoneStep {
	return []zoneStep{
		m.resolveLegacyCPUStep,
	}
}

// backfillZoneDefaults runs every zone step and stamps the class with the
// current zone backfill version if they all resolved, otherwise it removes the
// stamp. The stamp tells a VM that the class is ready, and the class
// controller writes a class that lacks it again once zone data is available.
// It reports whether it changed the class.
func (m mutator) backfillZoneDefaults(
	ctx *pkgctx.WebhookRequestContext,
	class *vmopv1.VirtualMachineClass) bool {

	var (
		mutated  bool
		resolved = true
	)
	for _, step := range m.zoneSteps() {
		stepMutated, stepResolved := step(ctx, class)
		mutated = mutated || stepMutated
		resolved = resolved && stepResolved
	}

	if classzone.SetBackfilled(&class.ObjectMeta, resolved) {
		mutated = true
	}
	return mutated
}

// resolveLegacyCPUStep is the zoneStep for the CPU of a legacy class. It is
// resolved unless cores are recorded for a request or limit that has no
// frequency, see vmopv1.ClassLegacyCPUUnresolved.
func (m mutator) resolveLegacyCPUStep(
	ctx *pkgctx.WebhookRequestContext,
	class *vmopv1.VirtualMachineClass) (bool, bool) {

	mutated := m.resolveLegacyCPU(ctx, class)
	return mutated, !vmopv1.ClassLegacyCPUUnresolved(&class.Spec, class.Annotations)
}

// resolveLegacyCPU turns the CPU, in cores, that an older API version wrote
// into a frequency, and reports whether it changed the class.
//
// A conversion cannot do this because it cannot read the minimum host CPU
// frequency, so it records the cores in the legacy CPU annotation and leaves
// the frequency unset. This sets the frequency to the cores at the current
// minimum host frequency and records that frequency in the annotation, so that
// a later conversion to an older version reads the cores back without it. A
// frequency that a v1alpha6 writer set with no cores gets the current minimum
// recorded in the same way. If the minimum is not known yet the class is left
// as it is, and a later write resolves it.
func (m mutator) resolveLegacyCPU(ctx *pkgctx.WebhookRequestContext, class *vmopv1.VirtualMachineClass) bool {
	legacy := vmopv1.ParseClassLegacyCPU(class.Annotations)
	// A ConfigSpec allocation is already a frequency, and no older API reads
	// it in cores.
	if vmopv1.ClassCPUAllocationInConfigSpec(&class.Spec, legacy) &&
		legacy.Requests.MHz == 0 && legacy.Limits.MHz == 0 {

		return false
	}

	var (
		requests = class.Spec.Resources.Requests.CPUFrequency
		limits   = class.Spec.Resources.Limits.CPUFrequency
	)

	if !needsMinHostCPUMHz(requests, legacy.Requests) &&
		!needsMinHostCPUMHz(limits, legacy.Limits) &&
		!isStaleLegacyCPU(requests, legacy.Requests, false) &&
		!isStaleLegacyCPU(limits, legacy.Limits, true) {

		return false
	}

	// Look up the minimum host CPU frequency only if it is needed.
	var (
		minMHz       int64
		minMHzLoaded bool
	)
	getMinMHz := func() int64 {
		if !minMHzLoaded {
			minMHzLoaded = true
			minMHz = m.getMinHostCPUMHz(ctx)
		}
		return minMHz
	}

	before := legacy
	class.Spec.Resources.Requests.CPUFrequency, legacy.Requests = resolveLegacyCPUValue(
		requests, legacy.Requests, false, getMinMHz)
	class.Spec.Resources.Limits.CPUFrequency, legacy.Limits = resolveLegacyCPUValue(
		limits, legacy.Limits, true, getMinMHz)

	if legacy == before &&
		class.Spec.Resources.Requests.CPUFrequency == requests &&
		class.Spec.Resources.Limits.CPUFrequency == limits {

		return false
	}

	vmopv1.SetClassLegacyCPU(&class.ObjectMeta, legacy)
	return true
}

// hasDefault reports whether the frequency range has a default, which is what
// converts to and from cores. A limit without one means no limit.
func hasDefault(freq *vmopv1.CPUFrequencyRange) bool {
	return freq != nil && freq.Default != nil
}

// needsMinHostCPUMHz reports whether the value needs the minimum host CPU
// frequency, see vmopv1.ClassLegacyCPUValue.NeedsMinHostMHz.
func needsMinHostCPUMHz(freq *vmopv1.CPUFrequencyRange, value vmopv1.ClassLegacyCPUValue) bool {
	return value.NeedsMinHostMHz(freq)
}

// isStaleLegacyCPU reports whether the value records a frequency that the class
// no longer has: a v1alpha6 writer cleared it, or made a limit unlimited.
func isStaleLegacyCPU(freq *vmopv1.CPUFrequencyRange, value vmopv1.ClassLegacyCPUValue, limit bool) bool {
	if value.MHz == 0 {
		return false
	}
	if freq == nil {
		return true
	}
	return limit && !hasDefault(freq)
}

// resolveLegacyCPUValue returns the frequency and legacy value of one request
// or limit after resolving the cores that an older API version wrote.
func resolveLegacyCPUValue(
	freq *vmopv1.CPUFrequencyRange,
	value vmopv1.ClassLegacyCPUValue,
	limit bool,
	getMinMHz func() int64) (*vmopv1.CPUFrequencyRange, vmopv1.ClassLegacyCPUValue) {

	if isStaleLegacyCPU(freq, value, limit) {
		return freq, vmopv1.ClassLegacyCPUValue{}
	}
	if !needsMinHostCPUMHz(freq, value) {
		return freq, value
	}

	mhz := getMinMHz()
	if mhz <= 0 {
		return freq, value
	}

	if freq != nil {
		// A frequency a v1alpha6 writer set. Record the minimum it reads
		// back with.
		value.MHz = mhz
		return freq, value
	}

	cores, err := resource.ParseQuantity(value.Cores)
	if err != nil || cores.Sign() <= 0 {
		return freq, value
	}
	value.MHz = mhz
	return vmopv1.FixedClassCPUFrequency(vmopv1.ClassCPUCoresToFrequency(cores, mhz)), value
}

// getMinHostCPUMHz returns the minimum host CPU frequency, in MHz, or zero if it
// is not known, see classcpu.MinHostMHz.
func (m mutator) getMinHostCPUMHz(ctx *pkgctx.WebhookRequestContext) int64 {
	return classcpu.MinHostMHz(ctx, m.client, m.minCPUFrequencyMHz)
}

// dropElevatedKeys removes the raw ConfigSpec keys and extraConfig items that a
// typed default supplies, and reports whether it removed any.
func dropElevatedKeys(spec *vmopv1.VirtualMachineClassSpec) bool {
	dropped := vmopv1.DropElevatedClassConfigSpecKeys(spec)
	return vmopv1.DropElevatedClassExtraConfig(spec) || dropped
}

func (m mutator) For() schema.GroupVersionKind {
	return vmopv1.GroupVersion.WithKind(reflect.TypeOf(vmopv1.VirtualMachineClass{}).Name())
}

// vmClassFromUnstructured returns the VirtualMachineClass from the unstructured object.
func (m mutator) vmClassFromUnstructured(obj runtime.Unstructured) (*vmopv1.VirtualMachineClass, error) {
	vmClass := &vmopv1.VirtualMachineClass{}
	if err := m.converter.FromUnstructured(obj.UnstructuredContent(), vmClass); err != nil {
		return nil, err
	}
	return vmClass, nil
}

// SetIdentity sets an empty spec.externalID and spec.name to the class's
// metadata.name, which is the right value in every case where nothing else
// knows better: the id of a class in the system namespace is its name, the
// name of a class in any other namespace is its name, and a copy that arrives
// without the id of its source has no other id to use. It reports whether it
// changed the class.
func SetIdentity(class *vmopv1.VirtualMachineClass) bool {
	// A create that uses generateName reaches admission before the name is
	// chosen, so there is nothing to set yet; the next write sets it.
	if class.Name == "" {
		return false
	}
	var changed bool
	if class.Spec.ExternalID == "" {
		class.Spec.ExternalID, changed = class.Name, true
	}
	if class.Spec.Name == "" {
		class.Spec.Name, changed = class.Name, true
	}
	return changed
}

// SetControllerName preserves the original value of spec.controllerName if
// an attempt is made to set the field with a non-empty value to empty.
// Return true if the field was preserved, otherwise false.
func SetControllerName(newObj, oldObj *vmopv1.VirtualMachineClass) bool {
	if newObj.Spec.ControllerName == "" {
		if oldObj.Spec.ControllerName != "" {
			newObj.Spec.ControllerName = oldObj.Spec.ControllerName
			return true
		}
	}
	return false
}
