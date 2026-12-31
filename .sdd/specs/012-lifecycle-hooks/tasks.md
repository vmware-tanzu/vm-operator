# Tasks: Blocking Lifecycle Hooks

- **Spec**: [`spec.md`](./spec.md)
- **Plan**: [`plan.md`](./plan.md)
- **Epic**: vmop-3377

<!--
This file lists only the tasks implemented by the change set that contains it.
Each implementation PR adds its own section(s) here, so the spec PR carries no
tasks.md. Remaining work is derived from plan.md's "Controller / webhook impact"
and "Test strategy" sections.

TODO: fill in [vmop-NNN] tags once story/sub-task tickets are filed under vmop-3377.
-->

## Setup

- [x] T002 [P] Add `LifecycleState` types (`api/v1alpha1/lifecyclestate_types.go`) matching the Lifecycle Operator's published schema (target identity via owner reference and labels, no `spec.target`), plus generated deepcopy
- [x] T007 Generate the external CRD manifests (`make generate-external-manifests`) into `config/crd/external-crds/lifecycle.vcfa.vmware.com_{lifecyclestates,lifecyclesubscribedstages,lifecyclehooks}.yaml`; envtest only — VM Operator does not install these CRDs in production, the Lifecycle Operator's package does
- [x] T008 Vendor the `LifecycleHook` and `LifecycleSubscribedStages` types (`lifecyclehook_types.go`, `lifecyclesubscribedstages_types.go`, plus generated deepcopy) in `external/lifecycle/api/v1alpha1/`; `LifecycleSubscribedStages` is the `Get`-only data source for creating a `LifecycleState` — types are vendor-only; VM Operator does not watch or list either type
- [x] T009 [P] Vendor `LifecycleStateName(kind, uid)` and `SubscribedStagesName(group, kind)` naming helpers (`external/lifecycle/api/v1alpha1/naming.go`) so VM Operator and the Lifecycle Operator derive the same object names independently
- [x] T010 Vendor the `LifecycleStages` type (`lifecyclestages_types.go`, plus generated deepcopy) in `external/lifecycle/api/v1alpha1/` and generate `config/crd/external-crds/lifecycle.vcfa.vmware.com_lifecyclestages.yaml` (envtest only); VM Operator writes this type at startup (`plan.md` §7)

## Library (`pkg/lifecycle`)

Nothing outside `pkg/lifecycle` calls the library in this change set, so it has no runtime effect with the capability on or off. Tests set `Features.LifecycleHooks` in the context and use the fake client; no cluster or capability rollout is needed.

- [x] T011 Add `pkg/lifecycle/stage.go` basics: `lifecycleStateFinalizer`, stage name constants, and `ErrHooksBlocked` (`pkgerr.NoRequeueNoErr`); use `vmopv1.GroupName` for `TargetGroup` and the vendored `LifecycleStateName` and `SubscribedStagesName` helpers
- [x] T012 Add `GetOrCreateLifecycleState` (`plan.md` §3): capability off → `nil`; cached `Get` with binding verification (target labels and `metav1.IsControlledBy`) and finalizer adoption; `LifecycleSubscribedStages` lookup; owner-referenced `Create` with every listed stage at `(false, false)`; `AlreadyExists` → `RequeueError`; namespace-terminating rejection → `nil`. Superseded by T065: the get-or-create is now internal to `ReconcileStage`
- [x] T013 Add `ReconcileStage` (`plan.md` §1): the decision table with optimistic-lock pause and release, the single `LifecycleHookReady` condition, `HooksReady=True/HookFailed` released but still returning `ErrHooksBlocked`, with the `LifecycleState` finalizer kept, the hook-failed message retained while the old status entry lingers, ResourceDelete finalizer removal only when proceeding, and capability-off passthrough
- [x] T014 [P] Add `AbandonStages`: read the VM's existing `LifecycleState` once, never creating it, and release every named paused stage in a single write without running its action, setting the condition `True`; no-op when there is no `LifecycleState`, a stage is not paused, or the capability is off
- [x] T015 [P] On an evaluation failure `ReconcileStage` sets `LifecycleHookReady` `Unknown` with the stage reason and `Could not evaluate <Stage> hooks: <error>`; write nothing for a `409`
- [ ] T016 [P] Document the manual cleanup in the user documentation: before disabling the capability, delete the VMs or remove the finalizer `vmoperator.vmware.com/lifecyclestate` from every `LifecycleState`. The release itself is part of `ReconcileStage(ResourceDelete)` (T058)
- [x] T017 [P] Add exported `StatusChangedPredicate` for the `LifecycleState` watch (`plan.md` §4)
- [x] T018 [P] Add `pkg/lifecycle/stages.go`: `PublishStages` with the desired `vmoperator-stages` defined in Go, applied with `CreateOrPatch` through an uncached client (T060), a no-op when the capability is off, short bounded backoff, returning the error so the caller can log and continue; add the `+kubebuilder:rbac` marker for `lifecyclestages` (get, create, patch) and regenerate manifests. Not wired into `main.go` here
- [x] T019 Add `pkg/lifecycle/{lifecycle_suite_test.go,stage_test.go}` covering every decision-table row including the `HookFailed` release-and-retry loop and ResourceDelete keeping the finalizer on `HookFailed`, optimistic-lock conflicts, evaluation failure, abandon, release (including an unbound object, and capability off making no read and no write), capability-off call counts via an `interceptor.Funcs` on the client counting `Get`, `Create` and `Patch` of `LifecycleState` and `LifecycleSubscribedStages`, and the predicate
- [x] T020 [P] Add `pkg/lifecycle/stages_test.go` covering create, drift overwrite, unchanged object not written, capability off, and publish failure

## Controller: watch, adopt, release (`controllers/virtualmachine/virtualmachine`)

An independently testable slice. With the capability on and a `LifecycleState` bound to a VM, VM Operator reconciles the VM when the `LifecycleState` status changes, adopts it by adding its finalizer, logs its name, and removes its finalizer when the VM is deleted. No stage is paused or held: the Create, PowerStateChange, Delete and ResourceDelete gates are not part of this change set, so no VM operation is blocked.

- [x] T021 Add `+kubebuilder:rbac` markers for `lifecyclestates` (get, list, watch, create, patch, delete) and `lifecyclesubscribedstages` (get, list, watch) to `virtualmachine_controller.go`; regenerate `config/rbac/role.yaml` with `make generate-manifests`
- [x] T022 Do not add an `APIReader` field or `NewReconciler` parameter: with the capability off nothing is read on delete, so the `Reconciler` needs no API reader; revert the existing unit-test caller
- [x] T023 Add the `LifecycleState` watch to `AddToManager`, gated on `Features.LifecycleHooks`: `EnqueueRequestForOwner` with `lifecycle.StatusChangedPredicate{}`
- [x] T024 `ReconcileNormal`: after the pause-annotation and VM-finalizer-add returns, call `GetOrCreateLifecycleState` once so a `LifecycleState` is adopted (finalizer added) before a checkpoint is reached, since namespace deletion removes objects without it; return its error, with a comment saying so; add `EvaluationFailed` to `api/v1alpha6/virtualmachine_types.go`; `GetOrCreateLifecycleState` sets `LifecycleHookReady` `Unknown/EvaluationFailed` (`Could not evaluate lifecycle hooks: <error>`) on a non-`409` error and removes it on success while it still carries that reason, in a defer registered after the capability check (`plan.md` §3), so no call site handles it. Superseded by T065 and T066, which move adoption to the provider and remove `EvaluationFailed`
- [x] T025 `ReconcileDelete`: after the pause and `delete.check` early returns and before the VM finalizers are removed, release the VM's `LifecycleState`. With the capability off nothing is read or written. An error is returned and the VM finalizers are kept. Superseded by the ResourceDelete gate, which does the release (T046, T058)
- [x] T026 Add unit tests to `virtualmachine_controller_unit_test.go` (`testlabels.Controller`): adoption adds the finalizer; creation on the first reconcile when a stage is subscribed; an unbound `LifecycleState` returns a retryable error with no provider call and sets `LifecycleHookReady` `Unknown/EvaluationFailed`, which a later successful `ReconcileNormal` removes, while a stage reason is left alone; `Create` returning `AlreadyExists` requeues after 1s; delete removes only VM Operator's finalizer and keeps others; capability off leaves the `LifecycleState` untouched on both `ReconcileNormal` and `ReconcileDelete` (the VM finalizers are still removed), asserted on outcome only, with no call counter (call counts live in `pkg/lifecycle`, T019); error keeps the VM finalizers. The adoption, creation and evaluation-failure cases are superseded by T067
- [x] T027 [P] Add an envtest case (`testlabels.EnvTest`) in the controller's intg test: a `LifecycleState` status change re-queues the owning VM; VM Operator's own `spec` write does not; the suite keeps the capability on, and the existing create, update and delete specs also run with it set to `false` on the suite context, making no `LifecycleState` call (`plan.md` "VM controller intg suite")

## PowerStateChange gate (`pkg/providers/vsphere`)

With the capability on and a hook registered for `PowerStateChange`, power-on, power-off, suspend and a due restart are held until the hooks resolve; only the power operation is skipped, so the rest of `updateVirtualMachine`, including snapshot create, still runs. With the capability off, or no hook registered, behavior is unchanged.

- [x] T028 [vmop-3849] Split `vmutil.IsRestartDue` out of `RestartAndWait` (`pkg/util/vsphere/vm/power_state.go`) so `restart()` and the gate share one definition of "due" (VM powered on, `desiredLastRestartTime` newer than the ExtraConfig last restart, not in the future)
- [x] T029 [P] [vmop-3849] Add `IsRestartDue` unit tests to `pkg/util/vsphere/vm/power_state_test.go`: due, not due (older and equal), future time, powered off, nil config; confirm `RestartAndWait` behavior is unchanged
- [x] T030 [vmop-3849] `ReconcilePowerState`: inside `if setPowerState` and before `SetPowerState`, call `lifecycle.ReconcileStage(PowerStateChange)`; blocked returns `nil` (not `ErrHooksBlocked`). The existing VMGroups apply-power-state-time block moves unchanged into `reconcileApplyPowerStateTime` to keep `ReconcilePowerState` under the `gocyclo` limit
- [x] T031 [vmop-3849] In `pkg/providers/vsphere/vmprovider_vm.go`, have `ReconcilePowerState` return early when `IsRestartDue` is false. Call `RestartAndWait` only after `ReconcileStage` allows the restart
- [x] T032 [vmop-3849] `ReconcilePowerState`: one `defer`, registered after the `isVMPaused` and `HasVMRunningTask` returns, calls `AbandonStages(PowerStateChange)` unless the local `powerChangeWanted` is set (at `setPowerState`, when a restart is due, and at the `CheckAnnotationPowerOn` skip) or `retErr` is already non-nil, so an error return keeps the hold; its own error becomes `retErr`
- [x] T033 [vmop-3849] Add unit tests to `pkg/providers/vsphere/vmprovider_vm_lifecyclehooks_test.go`, registered from the `vmprovider_vm_test.go` index (`testlabels.VCSim`): blocked power-on, power-off, suspend and due restart issue no power task while the rest of the update, including snapshot create, still runs; restart not due does not pause; on, off and restart pause independently; release lets the operation proceed; reverting `spec.powerState` abandons the hold and the next request pauses afresh; early returns and a return with an error, such as an unparsable `nextRestartTime`, keep the hold; capability off is unchanged; `LifecycleHookReady` is `False` with reason `PowerStateChangeStage` while paused
- [x] T034 [P] [vmop-3849] Add an envtest case (`testlabels.EnvTest`) in the VM controller's intg test: a power state change waits for the `HooksReady` flip and re-pauses on the next change
- [ ] T035 [P] [vmop-3849] Add E2E coverage in `test/e2e/vmservice/vmservice/virtualmachine/vm_lifecycle_hooks.go`: power-on, power-off and restart are each held until the hook resolves

## Create gate (`pkg/providers/vsphere`)

With the capability on and a hook registered for `Create`, VM creation in vCenter is held until the hooks resolve, for both the blocking and the async create paths. With the capability off, or no hook registered, behavior is unchanged.

- [x] T036 [vmop-3565] `createOrUpdateVirtualMachine`: after `getVM` returns `foundVM == nil` and `getCreateArgs` succeeds, and before the vSphere create (the blocking `createVirtualMachine` call, or the async goroutine start), call `lifecycle.ReconcileStage` with `lifecycle.StageCreate`; blocked returns `lifecycle.ErrHooksBlocked`, which the controller emits as `CreatePending`, not `CreateFailure`. Gating after the prerequisites keeps a transient network, policy or image cache failure from re-running the hooks. Key off `getVM`, not `Status.UniqueID`, because snapshot revert wipes `Status` for an existing VM
- [x] T037 [vmop-3565] Add unit tests to `pkg/providers/vsphere/vmprovider_vm_test.go` (`testlabels.VCSim`): no hook creates; blocked returns `ErrHooksBlocked` and issues no vSphere create; `LifecycleHookReady` is `False` with reason `CreateStage` while paused and `True` after release; `foundVM != nil`, including wiped `Status` after revert, never reaches the gate; a `getCreateArgs` failure does not pause; a failed vSphere create after release pauses again; capability off is unchanged
- [x] T038 [P] [vmop-3565] Add envtest cases (`testlabels.EnvTest`) in the VM controller's intg test: the VM is not created before the Create `HooksReady` flip; the `LifecycleState` is created with every subscribed stage at `(false, false)`; a `LifecycleState` carrying `Delete` is created at the Create checkpoint
- [ ] T039 [P] [vmop-3565] Add E2E coverage in `test/e2e/vmservice/vmservice/virtualmachine/vm_lifecycle_hooks.go`: a VM with a Create hook stays uncreated with `LifecycleHookReady=False` until the hook resolves, then is created with no other trigger; with no hooks, behavior is unchanged

## Delete gate (`pkg/providers/vsphere`, VM controller)

With the capability on and a hook registered for `Delete`, deletion of the vSphere VM is held until the hooks resolve. With the capability off, or no hook registered, behavior is unchanged.

- [x] T040 [vmop-3850] `DeleteVirtualMachine`: after the `paused.ByAdmin` handling and before `virtualmachine.DeleteVirtualMachine`, call `lifecycle.ReconcileStage` with `lifecycle.StageDelete`; blocked returns `lifecycle.ErrHooksBlocked`. No vSphere VM keeps the existing early `nil` return before the gate, so Delete passes. With `SkipDeletePlatformResourceKey` the VM is only unregistered, so Delete is not evaluated
- [x] T041 [vmop-3850] `ReconcileDelete`: suppress the deferred `EmitEvent(..."Delete"...)` when the returned error is `ErrHooksBlocked`; other delete errors still emit `DeleteFailure` and each VM gets exactly one `DeleteSuccess`. Do not use `filterNoRequeueErr`
- [x] T042 [vmop-3850] Add unit tests to `pkg/providers/vsphere/vmprovider_vm_lifecyclehooks_test.go` (`testlabels.VCSim`): blocked returns `ErrHooksBlocked` and `virtualmachine.DeleteVirtualMachine` is not called; released or no entry is unchanged; no vSphere VM returns `nil` before the gate and creates no `LifecycleState`; capability off is unchanged; `LifecycleHookReady` is `False` with reason `DeleteStage` while paused
- [x] T043 [vmop-3850] Add unit tests to `virtualmachine_controller_unit_test.go` (`testlabels.Controller`): no events while blocked; one `DeleteSuccess` across the blocked-then-released sequence; an unsupported-connection-state `NoRequeueError` still emits `DeleteFailure`; the existing `SkipDeletePlatformResourceKey` case already shows the provider, and so the gate, is not called
- [x] T044 [P] [vmop-3850] Add an envtest case (`testlabels.EnvTest`) in the VM controller's intg test: a day-2 `Delete` hook created after the VM exists blocks deletion until `HooksReady`
- [ ] T045 [P] [vmop-3850] Add E2E coverage in `test/e2e/vmservice/vmservice/virtualmachine/vm_lifecycle_hooks.go`: deleting a VM with a `Delete` hook keeps the vSphere VM until the hook resolves, then deletes it; `Delete` hooked alone

## ResourceDelete gate (VM controller)

With the capability on and a hook registered for `ResourceDelete`, removal of VM Operator's finalizer is held until the hooks resolve, after Delete has resolved. With the capability off, or no hook registered, behavior is unchanged.

- [x] T046 [vmop-3851] `ReconcileDelete`: after the Delete step and the stale-PVC OwnerRef cleanup, and before the finalizer removal, call `lifecycle.ReconcileStage(StageResourceDelete)`; blocked returns `lifecycle.ErrHooksBlocked` with the VM finalizers kept, so the deferred `Delete` event is not emitted (T041) and the VM still gets one `DeleteSuccess`. Straight-line ordering means it is never evaluated before Delete resolves, and it runs also when Delete is skipped (`SkipDeletePlatformResourceKey`) or the vSphere VM is already gone
- [x] T049 [vmop-3851] Add unit tests to `virtualmachine_controller_unit_test.go` (`testlabels.Controller`): VM finalizer kept and no event while blocked; evaluated only after Delete resolves; resume and release in one `LifecycleState` write, before the VM finalizer is removed; other finalizers kept and one `DeleteSuccess` across the sequence; a failed finalizer patch after resume re-pauses. Capability off leaving the `LifecycleState` alone is already covered by T026
- [x] T050 [P] [vmop-3851] Add an envtest case (`testlabels.EnvTest`) in the VM controller's intg test: with hooks on all four stages none passes early, and once both finalizers clear the VM is gone and the `LifecycleState` no longer carries VM Operator's finalizer (envtest has no garbage collector to delete it)
- [ ] T051 [P] [vmop-3851] Add E2E coverage in `test/e2e/vmservice/vmservice/virtualmachine/vm_lifecycle_hooks.go`: the VM and the Kubernetes resource remain after the vSphere VM is deleted until the `ResourceDelete` hook resolves; `ResourceDelete` hooked alone

## Startup publishing (`main.go`)

With the capability on, every start applies `vmoperator-stages`. With it off, nothing is applied or deleted.

- [x] T052 `main.go`: add `initLifecycleStages()` after `initCRDs()`; build a client from a scheme with `lifecyclev1`, call `lifecycle.PublishStages`; log and continue on error, never exit
- [ ] T053 [P] Add an envtest case (`testlabels.EnvTest`) for `PublishStages` against the real `LifecycleStages` CRD: creates `vmoperator-stages` with the four stages; a deleted object or a removed stage is restored by the next call, and an edited stage is left as is
- [ ] T054 [P] Add E2E coverage in `test/e2e/vmservice/vmservice/virtualmachine/vm_lifecycle_hooks.go` (SC-011): with the capability on, `vmoperator-stages` exists with the four stages after startup, and is restored after deletion plus a VM Operator restart; with it off, VM Operator creates no `LifecycleStages` object

## Simplification

No new behavior: one library call per checkpoint, and no requeue to expose an intermediate condition.

- [x] T058 [vmop-3851] `pkg/lifecycle/stage.go`: `ReconcileStage(ctx, k8sClient, vm, stageName) error` does the get-or-create, the decision and the `Unknown` condition, returning `ErrHooksBlocked` while held; for `ResourceDelete` it also removes VM Operator's `LifecycleState` finalizer, hooked or not. Remove `Result`, `MarkUnknown`, `ReleaseLifecycleState` and the provider's `reconcileLifecycleStage` and `abandonPowerStateChange` helpers. The condition is set once per pass, so a repeated evaluation failure no longer changes `lastTransitionTime`
- [x] T059 [vmop-3851] `ReconcileDelete`: evaluate ResourceDelete in the pass that released Delete; remove `ErrDelete` and its requeue. Suppress the Delete event from the returned error, with no local flags
- [x] T060 [P] `PublishStages`: use `controllerutil.CreateOrPatch` and `retry.OnError`, and take one client
- [x] T061 [vmop-3851] Move the `pkg/lifecycle`, provider and VM controller tests to the new signature; cover an unhooked `ResourceDelete` and a repeated evaluation failure
- [x] T062 [vmop-3851] `ReconcileDelete`: emit no Delete event for a conflict, since evaluating ResourceDelete in the pass that released Delete can conflict after the vSphere delete succeeded. Unit test: a conflict on the `LifecycleState` write emits no event, and the retry emits one `DeleteSuccess`

## Release holds that no longer apply

Deleting a VM while Create or a power change is held releases that hold at the first delete checkpoint, instead of at ResourceDelete.

- [x] T063 [vmop-3851] `pkg/lifecycle/stage.go`: `ReconcileStage` releases every other paused stage in the same write as its own change, and sets `True` with the released stage's reason when its own stage has no hook. Replace `AbandonStages` with `AbandonStage`, which takes one stage and is used only by `ReconcilePowerState`; `ReconcileDelete` needs no abandon call
- [x] T064 [vmop-3851] Unit tests: another paused stage with the checkpoint's stage ready to hold, still being cleared, waiting, unhooked, and conflicting (`stage_test.go`); delete with PowerStateChange held, with Delete hooked and not hooked (`testlabels.VCSim`); delete with Create held and ResourceDelete hooked (VM controller)

## Adopt only between checkpoints

A `LifecycleState` that cannot be read or validated no longer stops the VM's whole reconcile, and VM Operator creates one only when a checkpoint is reached.

- [x] T065 [vmop-3851] `pkg/lifecycle/stage.go`: replace `GetOrCreateLifecycleState` with `AdoptLifecycleState`, which only adds the finalizer, ignores a `409` and writes no condition; `ReconcileStage` keeps the get-or-create internally. `StatusChangedPredicate` passes any update that leaves the object without the finalizer, so an ignored `409` is retried. Remove `EvaluationFailed` from `api/v1alpha6/virtualmachine_types.go`
- [x] T066 [vmop-3851] Remove the call from `ReconcileNormal`; `updateVirtualMachine` calls `AdoptLifecycleState` before its first step and accumulates an error instead of returning it
- [x] T067 [vmop-3851] Tests: adoption, the ignored `409`, creation through a checkpoint and the predicate (`stage_test.go`); adoption with no power change and before an early return, and an unbound `LifecycleState` that holds only the power change (`testlabels.VCSim`); `ReconcileNormal` reaching the provider with an unbound `LifecycleState` (VM controller)

## Merge the published stages

An older VM Operator starting during an upgrade no longer removes stages that a newer one added.

- [x] T068 [P] `pkg/lifecycle/stages.go`: `PublishStages` adds its missing stages to `vmoperator-stages`, updates descriptions and keeps the other stages, with an optimistic-lock patch instead of `CreateOrPatch`. For any other difference it writes nothing and emits a `DeclarationMismatch` Warning event. Tests in `stages_test.go`: unknown stage kept, missing stage added, description updated, each kind of mismatch, and a stage added between the read and the write
- [x] T069 `main.go`: call `initLifecycleStages()` after `initManager()` and pass the manager's event recorder

## No false signals from a retry

A checkpoint that only has to run again no longer looks like a failure on the VM.

- [x] T070 [vmop-3851] `pkg/lifecycle/stage.go`: on `AlreadyExists`, return `ErrHooksBlocked` instead of a `RequeueError`, so `LifecycleHookReady` is not set to `Unknown`. `StatusChangedPredicate` passes every create, so the watch replaces the timed requeue. Tests: `stage_test.go`, and a `LifecycleState` that already has the finalizer reconciles the VM (`testlabels.EnvTest`)
- [x] T071 [vmop-3851] `pkg/lifecycle/stage.go`: return a write conflict as `ErrHooksConflict`, which is a hold that requeues, so the VM controller reports no failure and needs no conflict check, including the one T062 added. `ReconcilePowerState` returns it instead of `nil`. Tests: events for a create, an update and a delete (VM controller); a power change that conflicts (`testlabels.VCSim`)

## Report a failed hook with an event

The next hold replaces the hook-failed message on `LifecycleHookReady`, so a failure was easy to miss.

- [x] T072 [vmop-3851] `pkg/lifecycle/stage.go`: when `ReconcileStage` releases a hold on `HooksReady=True/HookFailed`, emit a `<Stage>HookFailed` Warning event on the VM with the recorder from the context. Tests in `stage_test.go`: one event for each failed hold, none while the previous hold is being cleared, and none for a conflict until the retry

## Not in this change set

Tracked for follow-up PRs, derived from `plan.md`'s "Controller / webhook impact" and "Test strategy" sections:

- `test/builder/fakelifecycle/` (test-only fake Lifecycle Operator)
- `test/e2e/vmservice/vmservice/virtualmachine/vm_lifecycle_hooks.go`
