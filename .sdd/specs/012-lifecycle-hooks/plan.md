# Implementation Plan: Blocking Lifecycle Hooks

- **Spec**: [`spec.md`](./spec.md)
- **Model**: [`model.md`](./model.md)
- **Research**: [`research.md`](./research.md)
- **Epic**: vmop-3377
- **Date**: 2026-08-24
- **Status**: Draft

## Summary

Implements [`spec.md`](./spec.md): VM Operator pauses and resumes four `VirtualMachine` checkpoints — Create, PowerStateChange, Delete, ResourceDelete — by consuming the externally-owned `lifecycle.vcfa.vmware.com` CRDs, without reconciling any of them. Every checkpoint calls `pkg/lifecycle.GetOrCreateLifecycleState`, which creates the VM's owner-referenced `LifecycleState` if `LifecycleSubscribedStages` lists any hooked stage (§3), then the shared `pkg/lifecycle.ReconcileStage`, which pauses, holds, or resumes only that stage (§1, §2) and reports it through the `LifecycleHookReady` condition. A `LifecycleState` watch mapped by owner reference re-triggers the VM when its hooks resolve (§4). On every startup, with the capability enabled, VM Operator also publishes its own `LifecycleStages` instance so the Lifecycle Operator knows which stages exist (§7).

## Technical context

- **Go version**: repo default (root `go.mod`).
- **API version touched**: `api/v1alpha6` — one additive condition type and five reasons; no field change, no version bump.
- **Modules touched**: root module (`api/`, `config/`, `controllers/`, `pkg/`) and a new `external/lifecycle` module (own `go.mod`, no third-party deps).
- **Feature flag**: `pkgcfg.FromContext(ctx).Features.LifecycleHooks`, set only from the `supports_vm_service_lifecycle_hooks` capability (spec G6). That capability depends on one the Lifecycle Framework enables when its package, including its CRDs, is installed, so the flag being set means the CRDs are present. A capability change restarts VM Operator (`pkgexit.Restart`), which re-evaluates startup publishing of `LifecycleStages` (§7).
- **Flag interactions**: none. Startup publishing (§7) runs in `main.go` before the manager and is likewise independent of `AsyncSignalEnabled`. The watch is informer-backed, not a `cource` channel, so it does not depend on `AsyncSignalEnabled`. The Create gate sits in `createOrUpdateVirtualMachine`, which both the blocking and the async (`AsyncSignalEnabled && AsyncCreateEnabled`) create paths call.

## Constitution check

| Rule | Status | Notes |
|---|---|---|
| API compatibility | OK | One new condition type and its reasons only. |
| Controllers are thin | OK | Gate logic in `pkg/lifecycle`; the controller and provider only call it. |
| No controller calls vSphere directly | OK | Create, PowerStateChange and Delete gates live in `pkg/providers/vsphere`; ResourceDelete gates a Kubernetes action (finalizer removal). |
| Non-`vmoperator.vmware.com` controllers outside `controllers/` | OK | No new controller; `LifecycleState` is read and patched, never reconciled. |
| External APIs under `external/` | OK | New `external/lifecycle` module, like `external/byok`. |
| Mappers use a field index | OK | `EnqueueRequestForOwner` resolves the VM from `ownerReferences`; no `List`, no index. |
| RBAC markers | OK | §6. |
| E2E ships with the behavior | OK | All four stages are cluster-observable; see "E2E". |
| Feature flag rollout documented | OK | Capability-gated; see "Rollout / migration". |
| Startup behavior follows existing pattern | OK | `initLifecycleStages()` mirrors `initCRDs()` (after `initFeatures()`, gated on `Features`); logic lives in `pkg/lifecycle`, not `main.go` (§7). |

No constitutional rule is bent. "Complexity tracking" lists deviations from repository defaults.

## Project structure

### New files

```
external/lifecycle/                  # new module, vendored types only
  go.mod
  api/v1alpha1/
    doc.go
    groupversion_info.go
    lifecyclestages_types.go         # CreateOrPatch target (startup)
    lifecyclestate_types.go          # Get/Create/Patch target
    lifecyclesubscribedstages_types.go  # cached Get only
    lifecyclehook_types.go           # envtest fixtures only
    naming.go                        # LifecycleStateName,
                                     # SubscribedStagesName, vendored
    zz_generated.deepcopy.go

pkg/lifecycle/
  stages.go                          # PublishStages: desired
                                     # vmoperator-stages + CreateOrPatch
  stages_test.go
  stage.go                           # ReconcileStage,
                                     # GetOrCreateLifecycleState,
                                     # AbandonStages,
                                     # MarkUnknown,
                                     # ReleaseLifecycleState,
                                     # ErrHooksBlocked,
                                     # StatusChangedPredicate
  stage_test.go

config/crd/external-crds/            # make generate-external-manifests;
                                     # envtest only
  lifecycle.vcfa.vmware.com_lifecyclestages.yaml
  lifecycle.vcfa.vmware.com_lifecyclestates.yaml
  lifecycle.vcfa.vmware.com_lifecyclesubscribedstages.yaml
  lifecycle.vcfa.vmware.com_lifecyclehooks.yaml

test/builder/fakelifecycle/          # test-only fake Lifecycle Operator

test/e2e/vmservice/vmservice/virtualmachine/
  vm_lifecycle_hooks.go
```

### Modified files

```
main.go                              # + initLifecycleStages(), after
                                     #   initCRDs()
Makefile                             # + external/lifecycle paths in
                                     #   generate-go and
                                     #   generate-external-manifests
config/crd/external-crds/README.md   # + the lifecycle CRDs
pkg/manager/manager.go               # + lifecyclev1.AddToScheme
pkg/config/config.go                 # + Features.LifecycleHooks
pkg/config/capabilities/capabilities.go
                                     # + CapabilityKeyLifecycleHooks,
                                     #   + case in
                                     #   updateCapabilitiesFeaturesFromCRD
api/v1alpha6/virtualmachine_types.go # + LifecycleHookReady and its
                                     #   four stage reasons and
                                     #   EvaluationFailed
controllers/virtualmachine/virtualmachine/virtualmachine_controller.go
                                     # RBAC, LifecycleState watch,
                                     # ResourceDelete
                                     # gate, Delete event suppression
pkg/providers/vsphere/vmprovider_vm.go
                                     # Create, Delete and
                                     # PowerStateChange gates
pkg/util/vsphere/vm/power_state.go   # IsRestartDue split out of
                                     # RestartAndWait
test/builder/fake.go                 # + LifecycleState in KnownObjectTypes
```

Envtest needs no extra wiring: `test/builder/test_suite.go` loads all of `config/crd/external-crds`.

## API / CRD strategy

- **Additive**: one condition type in `api/v1alpha6`, `VirtualMachineConditionLifecycleHookReady`, with reasons `CreateStage`, `PowerStateChangeStage`, `DeleteStage`, `ResourceDeleteStage`, `EvaluationFailed`. Conditions are not versioned fields, so no conversion work.
- **Vendored schema**: `external/lifecycle` mirrors the Lifecycle Operator's published API unchanged, including `LifecycleStages`, which VM Operator writes.
- **Generation** (outputs checked in): `make generate-go` and `make generate-external-manifests` for `LifecycleStages`, `LifecycleState`, `LifecycleSubscribedStages` and `LifecycleHook`.
- **CRD install**: none. The lifecycle CRDs are not in `config/crd`'s embedded `External` set, so `pkgcrd.Install` never installs them; envtest loads the directory directly. The Lifecycle Framework installs its CRDs and only then enables the capability `supports_vm_service_lifecycle_hooks` depends on. The watch and cached `Get`s are registered only with `Features.LifecycleHooks` set, so they never start against a missing CRD. Startup publishing (§7) is gated the same way.

## Controller / webhook impact

### 1. `pkg/lifecycle.ReconcileStage`

`ReconcileStage(ctx, k8sClient, vm, state, stageName) (Result, error)`

- **Leaf package**: called from both `controllers/virtualmachine/virtualmachine` and `pkg/providers/vsphere`, which do not import each other.
- **`state`**: the VM's `LifecycleState` from `GetOrCreateLifecycleState` (§3), or `nil` meaning no hook. `ReconcileStage` never fetches it, so the call site works on one in-memory copy across its calls.
- **`vm`**: only `vm.Status.Conditions` is mutated, via `conditions.Set`; the caller's patch persists it. `LifecycleHookReady` gets `reason=<stageName>Stage` and the status and message from model.md "New `VirtualMachine` API surface". It is not written when the stage has no hook.
- **Writes** patch `state` in place with `MergeFromWithOptimisticLock` against `state.DeepCopy()`, so `state` holds the new `resourceVersion` afterwards. A `409` is returned as a plain error and retried by the caller's requeue. A stale copy can delay a stage but never let it run early (model.md "Stale copies").
- **Capability off**: returns `Proceed=true`; no `LifecycleState` access. A `LifecycleHookReady` left from before is not touched.
- **Evaluation failure**: when `GetOrCreateLifecycleState` or a pause/release write fails at a checkpoint with anything other than a `409`, the call site sets `LifecycleHookReady` `Unknown`, `reason=<stageName>Stage`, message `Could not evaluate <stageName> hooks: <error>` (`lifecycle.MarkUnknown`), and returns the error, so the action stays held and is retried. A `409` writes no condition. `GetOrCreateLifecycleState` itself covers the case where no stage is known (§3): a deferred step sets `Unknown` with `reason=EvaluationFailed`, message `Could not evaluate lifecycle hooks: <error>`, on a non-`409` error, and removes the condition on success while it still carries `EvaluationFailed`, so a VM that never reaches a checkpoint keeps no stale `Unknown`. The call site does nothing extra. At a checkpoint, `MarkUnknown` then replaces `EvaluationFailed` with the stage reason.

| `LifecycleState` | Stage's `spec.stages[]` entry | `workflowPaused` | Stage's `status.stages[]` entry | Action | `Proceed` |
|---|---|---|---|---|---|
| `nil` | — | — | — | no condition write | `true` |
| found | absent | — | — | no condition write | `true` |
| found | present | `false` | present | **previous hold still being cleared**: do not pause; condition `False`, waiting (or the hook-failed message while the entry is `HooksReady=True/HookFailed`) | `false` |
| found | present | `false` | absent | pause: patch `(true, false)`; condition `False`, waiting | `false` |
| found | present | `true` | absent, or `HooksReady` not `True` | condition `False`, waiting or hook-failed by `HooksReady`'s reason | `false` |
| found | present | `true` | `HooksReady=True`, reason not `HookFailed` | release: patch `(false, true)` (ResourceDelete: same write also removes `lifecycleStateFinalizer`); condition `True` | `true` |
| found | present | `true` | `HooksReady=True/HookFailed` | release: patch `(false, true)` so the Lifecycle Operator clears the entry; finalizer kept; condition `False`, `<Stage> hook failed`; the next reach re-pauses | `false` |

- **Switches** follow the Lifecycle Operator's transition table: pause → `(true, false)`, release → `(false, true)`; admission rejects anything else.
- **No stage branching in the decision**: pause, wait and release are the same for every stage. Reaching a checkpoint after a release is a new hold, including a retry of a failed create, delete or finalizer patch. The one stage-specific step is ResourceDelete's finalizer removal in the release write, for namespace-deletion protection.
- **Abandon**: a paused stage whose action is no longer needed is released, `(false, true)`, without running the action and whatever `HooksReady` says (`AbandonStages`, §3). The Lifecycle Operator's contract allows this and requires it instead of leaving the stage paused.
- **Waiting** (previous hold still being cleared, paused-not-ready) relies on the `LifecycleState` status watch; there is no timed requeue (model.md "Wakeups").
- **ResourceDelete releases and, when it proceeds, removes the finalizer in one write** (kept on `HookFailed`), because a separate release patch would conflict with the Lifecycle Operator's status-entry removal (model.md "Releasing at `ResourceDelete`").
- VM Operator never adds or repairs `spec.stages[]` entries. Hooks registered later are the Lifecycle Operator's: it patches the stage into an existing `LifecycleState`, or creates the object.

### 2. Call sites

| Stage | Where | When blocked |
|---|---|---|
| Create | `createOrUpdateVirtualMachine`, after `getVM` returns `foundVM == nil` and `getCreateArgs` succeeds, before the vSphere create (`createVirtualMachine`, or the goroutine start for an async create) | return `lifecycle.ErrHooksBlocked` |
| PowerStateChange | `reconcilePowerState`, inside `if setPowerState` before `SetPowerState`, and before `RestartAndWait` when a restart is due | return `nil` — skip only the power op |
| Delete | `DeleteVirtualMachine`, before `virtualmachine.DeleteVirtualMachine` | return `lifecycle.ErrHooksBlocked` |
| ResourceDelete | `ReconcileDelete`, before `controllerutil.RemoveFinalizer` | return `nil` — VM finalizer kept |

- **`state`**: every call site gets it from `GetOrCreateLifecycleState`. The controller and provider each fetch their own copy from the cache, so a write in `ReconcileDelete` before the Delete checkpoint (adoption, abandon) makes the provider's pause fail with a `409` once; the next pass completes it. Never early, one extra reconcile.
- **`ErrHooksBlocked`** is `pkgerr.NoRequeueNoErr("waiting for lifecycle hooks")`, matched with `errors.Is`.
- **Create keys off `getVM`, not `Status.UniqueID`**: snapshot revert wipes `Status` for a VM that still exists, and `getVM` still finds it via `Spec.InstanceUUID`.
- **Create gates after `getCreateArgs`**: the hooks fire only once the create can actually run. Prerequisites such as the network interface, image cache, policy and placement fail transiently; a gate before them would pause again on every retry, because a released stage's status entry is cleared and the next reach is a new hold. A failure in the vSphere create itself still re-pauses (below). The gate follows `ctxop.MarkCreate`, so a blocked create is emitted by the controller as `CreatePending` (a `NoRequeueError` on create), not `CreateFailure`.
- **PowerStateChange returns `nil`, not `ErrHooksBlocked`**: `updateVirtualMachine` stops at a `NoRequeueError` from the power step, which would skip snapshot create (G2).
- **Restart**: `RestartAndWait`'s due check (`spec.nextRestartTime` newer than the last restart recorded in ExtraConfig, and not in the future) is split out as `vmutil.IsRestartDue`, so the gate runs only when a restart will happen.
- **Delete events**: `ReconcileDelete` sets a local `hooksBlocked` flag when the provider returns `ErrHooksBlocked` or the ResourceDelete gate blocks, and its deferred `EmitEvent(ctx.VM, "Delete", ...)` emits nothing while it is set. Other delete errors still emit `DeleteFailure`; each VM gets one `DeleteSuccess`, emitted by the pass that finishes the delete. The `ErrDelete` pass (Ordering) and a held ResourceDelete emit nothing, so the event is never repeated. Not `filterNoRequeueErr`: it would turn existing `DeleteFailure` warnings into `DeleteSuccess`.
- **ResourceDelete proceed**: call `ReleaseLifecycleState`, which reads the existing `LifecycleState` itself, then remove the VM finalizers. With the capability off it is not called, so a delete makes no `LifecycleState` read (§3).
- **Adoption without a checkpoint**: `ReconcileNormal` and `ReconcileDelete` also call `GetOrCreateLifecycleState` once, after their pause-annotation early returns, so a `LifecycleState` the Lifecycle Operator creates gets VM Operator's finalizer on the reconcile its watch triggers, even when no checkpoint is reached.
- **Abandon call sites**:
  - `reconcilePowerState`: one `defer`, registered after the `isVMPaused`/`HasVMRunningTask` returns, calls `AbandonStages(PowerStateChange)` unless a local `powerChangeWanted` is set or `retErr` is already non-nil; its own error becomes `retErr`. `powerChangeWanted` is set where `setPowerState` is true, where a restart is due, and at the `CheckAnnotationPowerOn` skip (power-on still wanted). Every later return without an error, including the `On`/`On` ones and any added later, is covered; earlier returns ("cannot decide now") and any return with an error, such as an unparsable `nextRestartTime` or an `IsRestartDue` failure, keep the hold, and the next clean reconcile abandons it if the change is still not wanted. The gates call one private provider helper (get-or-create, `ReconcileStage`, `MarkUnknown`) at `if setPowerState` and before `RestartAndWait`.
  - `ReconcileDelete`, before the Delete checkpoint: abandon Create and PowerStateChange.
  - ResourceDelete's final write (the release, or `ReleaseLifecycleState` when ResourceDelete has no hook) also releases any other paused stage, e.g. Delete when the vSphere VM disappeared out of band.
- **Power reversal** (a different power change requested while one is held): the hold is reused, since the State does not record its direction. Accepted limitation.
- **Ordering**: ResourceDelete is never evaluated before Delete resolves, and when a Delete hold was released it is evaluated on the next reconcile, not in the same pass. `DeleteVirtualMachine` returns the sentinel `ErrDelete` (`pkgerr.NoRequeueNoErr`, like `ErrCreate`) when its Delete gate released a hold and it destroyed the vSphere VM; `ReconcileDelete` then returns a `pkgerr.RequeueError` before the ResourceDelete gate. The deferred patch persists `LifecycleHookReady=True/DeleteStage` first, so a consumer waiting on Delete is never left waiting while ResourceDelete holds the VM. The next pass finds no vSphere VM and evaluates ResourceDelete. With no Delete hold, ResourceDelete is evaluated in the same pass.
- **No vSphere VM on delete**: `DeleteVirtualMachine` already returns `nil` when `getVM` finds nothing, before the gate. The Delete stage therefore passes; a stage left paused by an earlier checkpoint (such as Create) was already abandoned at the start of `ReconcileDelete`. `ResourceDelete` is still evaluated, and releasing VM Operator's finalizer lets GC remove the `LifecycleState`.
- **`SkipDeletePlatformResourceKey`**: the vSphere VM is only unregistered, so Delete is not evaluated; ResourceDelete still is.
- **Retries**: a retried vSphere create, vSphere delete, power operation or VM finalizer patch after a release pauses again (no stage branching, §1); hooks must be idempotent.

### 3. Helpers

**`GetOrCreateLifecycleState(ctx, k8sClient, vm) (*lifecyclev1.LifecycleState, error)`** — called at every checkpoint and once per `ReconcileNormal`/`ReconcileDelete` (§2):

1. Capability off → `nil`.
2. Cached `Get` of `LifecycleStateName("VirtualMachine", vm.UID)` in the VM's namespace, the name the Lifecycle Operator also uses.
   - Found: verify the binding — labels, and the VM as controller owner (`metav1.IsControlledBy`, matched by UID); terminating only if it carries `lifecycleStateFinalizer`. A mismatch returns a plain error (retried with backoff); its stages are never read.
   - Found without `lifecycleStateFinalizer` and not terminating (adoption): add it under the optimistic lock, other finalizers kept; a `409` is returned and retried.
   - Return it.
3. `NotFound`: cached `Get` of `SubscribedStagesName("vmoperator.vmware.com", "VirtualMachine")` in the namespace; `NotFound` → `nil` (G5).
4. `Create` the `LifecycleState` with `controllerutil.SetControllerReference(vm, state, scheme, controllerutil.WithBlockOwnerDeletion(false))`, the `target-group`/`target-kind` labels, `lifecycleStateFinalizer`, and every listed stage at `(false, false)`. Return the created object.
5. `AlreadyExists` (another creator won, or the cache is behind) → `pkgerr.RequeueError{After: time.Second}`, so the next pass re-reads it; never `nil`.
6. Rejected because the namespace is terminating (`apierrors.HasStatusCause(err, corev1.NamespaceTerminatingCause)`) → `nil`, the accepted race in model.md "Namespace-deletion protection".

- Never `List`s or watches `LifecycleHook`.
- **`LifecycleHookReady`**: with the capability on, a defer registered after step 1 sets `Unknown/EvaluationFailed` on any non-`409` error (§1) and removes the condition on success when it carries that reason. Capability off writes nothing and leaves a leftover condition untouched. It never removes a stage reason.

**`AbandonStages(ctx, k8sClient, vm, stageNames...)`**:

- Reads the VM's existing `LifecycleState` once, never creating it, and releases every named paused stage in a single write.
- Stage paused → patch `(false, true)` under the optimistic lock and set `LifecycleHookReady` `True` with `reason=<stageName>Stage`; otherwise no-op.
- No `LifecycleState` or capability off → no-op.

**`ReleaseLifecycleState(ctx, k8sClient, vm, state)`**:

- **Capability off → no-op**: no read, no write. A read through an `APIReader` on every VM delete would cost a live `GET` on every Supervisor that never enabled the capability (G6). A `LifecycleState` left behind when the capability is turned off is cleaned up by the operator (see "Rollout / migration").
- With the capability on, removes `lifecycleStateFinalizer` and releases any other paused stage in one write under the optimistic lock; no-op if already absent (ResourceDelete's release write removes it when that stage has a hook). With a `nil` `state` it reads the object through the cache with `getState`'s binding and terminating checks, so an unbound object holds the VM, as at the checkpoints.
- `NotFound` → done; any other error keeps the VM finalizer and retries.
- Never deletes the `LifecycleState`; GC or the namespace controller does.

**Constant**: `lifecycleStateFinalizer` = `vmoperator.vmware.com/lifecyclestate`.

### 4. Watch

- `Watches(&lifecyclev1.LifecycleState{}, handler.EnqueueRequestForOwner(mgr.GetScheme(), mgr.GetRESTMapper(), &vmopv1.VirtualMachine{}), builder.WithPredicates(StatusChangedPredicate{}))`, gated on `Features.LifecycleHooks` — the same shape as the `PolicyEvaluation` watch.
- `StatusChangedPredicate` (exported; the controller package uses it): `Create` → true only without `lifecycleStateFinalizer` (Lifecycle-Operator-created, for adoption); `Generic` → false; `Delete` → true; `Update` → true only when `status` differs (`apiequality.Semantic.DeepEqual`). This drops VM Operator's own creates and `spec` writes.
- `LifecycleSubscribedStages` is never watched — one object covers every VM in the namespace. Its informer only backs the cached `Get`.

### 5. Webhooks

None.

### 6. RBAC

- `lifecyclestates`: get, list, watch, create, patch, delete. `delete` is never called; the `OwnerReferencesPermissionEnforcement` admission plugin requires it to set an owner reference. No `lifecyclestates/status` verbs. No `update` on `virtualmachines/finalizers`, since `blockOwnerDeletion` is always `false`.
- `lifecyclesubscribedstages`: get, list, watch.
- `lifecyclestages` (cluster-scoped): get, create, patch, from a `+kubebuilder:rbac` marker next to `PublishStages`; regenerate with `make generate-manifests`. No `delete`, since VM Operator never deletes it.
- None for `lifecyclehooks`.

### 7. Startup publishing of `LifecycleStages`

VM Operator applies `vmoperator-stages` itself on every start, so the Lifecycle Operator can discover the four stages without a packaging step (spec G6a, model.md "`LifecycleStages`").

- **Where**: `initLifecycleStages()` in `main.go`, called right after `initCRDs()` and before `initManager()`. `initFeatures()` has already resolved `Features.LifecycleHooks` by then. It builds a small client from a scheme with `lifecyclev1`, as `initCRDs()` and `initFeatures()` do, and calls `lifecycle.PublishStages`.
- **Gate**: `PublishStages` returns immediately when `Features.LifecycleHooks` is false: no get, create, patch or delete.
- **Operation**: `controllerutil.CreateOrPatch` on the cluster-scoped `vmoperator-stages`, setting `spec.target` and `spec.stages` to the desired value, defined in Go in `stages.go`. VM Operator owns the whole instance, so a drifted `spec` is overwritten; an unchanged object is not written. Every replica runs it and converges on the same constant value.
- **Failure**: log and continue, like `initCRDs()`, after a short bounded exponential backoff. A failed publish never blocks startup or VMs (G5); the only effect is that no hook can be registered for `VirtualMachine` until the next start.
- **Disabled**: nothing is applied and nothing is deleted. An instance left by an earlier enabled run is inert, because VM Operator then creates no `LifecycleState`.
- **Existing pattern**: `pkgcrd.Install` is the only other startup step that applies cluster objects based on `Features`. It handles CRDs and deletes on disable, so it is not extended. `CreateOrPatch` is already used by `vmprovider.go` and the policy reconciler.

## Reconcile flow

```mermaid
flowchart TD
    subgraph VMOp["VM Operator"]
        CREATE["Create gate<br/>createOrUpdateVirtualMachine"] --> GOC
        POWER["PowerStateChange gate<br/>reconcilePowerState"] --> GOC
        DEL["Delete gate<br/>DeleteVirtualMachine"] --> GOC
        RDEL["ResourceDelete gate<br/>ReconcileDelete<br/>#40;only after Delete resolves#41;"] --> GOC
        GOC["pkg/lifecycle.GetOrCreateLifecycleState<br/>#40;§3#41;"] --> RS
        RS["pkg/lifecycle.ReconcileStage<br/>#40;decision table, §1#41;"]
        RS -- "Proceed=true" --> GO([Run the guarded step])
        RS -- "Proceed=false" --> STOP([Skip only that step,<br/>LifecycleHookReady=False,<br/>reason=#60;Stage#62;Stage])
    end

    subgraph LCOp["Lifecycle Operator #40;external#41;"]
        HOOKS[Hooks run out of band] --> READY["status.stages#91;#93;<br/>HooksReady=True"]
        LATER["Hook registered later:<br/>create or patch LifecycleState"]
    end

    RS -- "spec.stages#91;#93;<br/>workflowPaused" --> HOOKS
    READY --> WATCH["Watches#40;LifecycleState#41;<br/>StatusChangedPredicate<br/>+ EnqueueRequestForOwner"]
    LATER --> WATCH
    WATCH -- "owning VM re-reconciles" --> GOC
```

## Test strategy

Per `testing-standards.md`: one `_test.go` and one `_suite_test.go` per package, external `_test` package, labels on the top-level `Describe`.

### Unit (`testlabels.Controller`)

`pkg/lifecycle/stage_test.go`, fake client with `lifecyclev1.AddToScheme`:

The library is unit-testable on its own, with no cluster and no capability rollout: tests set `Features.LifecycleHooks` in the context (on for the decision table, off for the no-op paths) and use the fake client with interceptors for conflicts and call counts.

- **`GetOrCreateLifecycleState`**:
  - No `LifecycleState` and no `LifecycleSubscribedStages` at `lss-1b52874a51e98527` → `nil`, nothing created.
  - Hooks listed → object created with the finalizer, `controller: true`, `blockOwnerDeletion: false`, and every listed stage at `(false, false)`, and returned; a second call returns the cached object with no write.
  - Cache `NotFound` but `Create` returns `AlreadyExists` → `RequeueError`, never `nil`.
  - `Create` rejected with `NamespaceTerminatingCause` → `nil`.
  - Gets `virtualmachine-<vm.UID>`: matching binding → returned; wrong labels, owner kind/UID, or terminating without the finalizer → error and its stages never read. A VM recreated with the same name gets its own State.
  - Lifecycle-Operator-created State without the finalizer → finalizer added, other finalizers kept; already carrying it → no patch; concurrent writer → conflict.
- **`ReconcileStage`**, every table row:
  - `nil` or entry absent → proceed, no write, `LifecycleHookReady` not written and an existing one unchanged.
  - Pause → `(true, false)`, also when starting from `(false, true)`, for every stage.
  - Previous hold still being cleared → no patch, no requeue.
  - Paused and `HooksReady` absent or `False/HooksPending` → blocked, waiting message; `False/HookFailed` → blocked, hook-failed message.
  - Release → `(false, true)`, `state` carries the new `resourceVersion`; condition `True` on `AllHooksSucceeded`/`NoHooksRegistered`, `False` with the hook-failed message and `Proceed=false` on `True/HookFailed`, finalizer kept. Next reach of any stage re-pauses once the status entry is gone and waits while it is present.
  - Create then pause in one pass with no intermediate read.
  - ResourceDelete release also removes the finalizer and releases any other paused stage in the same write, other finalizers kept; an object without the finalizer releases normally.
  - ResourceDelete on `True/HookFailed` releases without removing the finalizer.
  - A stale-copy or concurrently-modified pause/release → `409` returned, not retried internally, no condition written.
  - `GetOrCreateLifecycleState` or a pause/release failing with an API error or binding mismatch → error returned, `LifecycleHookReady` `Unknown` with the stage reason and error message, including at the first stage reached.
- **`ReleaseLifecycleState`**: removes only VM Operator's finalizer under the lock; finalizer absent or no `LifecycleState` → no patch and nothing created; a concurrent writer's finalizer → conflict, theirs kept. Capability off → no read and no write, counted by an `interceptor.Funcs` on the client; an unbound object with the capability on → error and the finalizer kept.
- **Capability off**: the four stage call sites make zero `LifecycleState`/`LifecycleSubscribedStages` calls, counted by an `interceptor.Funcs` on the fake client (`Get`, `Create`, `Patch`), not by the `APIReader`, in this package; the controller tests assert outcomes only and do not count calls; a leftover `LifecycleHookReady` is left unchanged.
- **`EvaluationFailed`**: reconcile-start get-or-create failing (non-`409`) → `Unknown/EvaluationFailed` and the error; `409` → no condition; success while the condition carries `EvaluationFailed` → removed; a stage reason is never removed.
- **`AbandonStages`**: paused, with `HooksReady` absent, `False` or `True` → `(false, true)`, condition `True`; several stages released in one write; not paused or no `LifecycleState` → no patch and nothing created.
- **`PublishStages`** (`pkg/lifecycle/stages_test.go`, fake client): absent → created with exactly the four stages; drifted `spec` → restored; already correct → no write; capability off → zero API calls (call-counting fake).
- **`StatusChangedPredicate`**: `Create` with the finalizer, `Generic` and spec-only `Update` filtered; `Create` without it, status `Update` and `Delete` pass.

`pkg/providers/vsphere/vmprovider_vm_lifecyclehooks_test.go`, registered from the `vmprovider_vm_test.go` index like the other per-topic files:

- **Create**: no hook → creates, no condition; blocked → `ErrHooksBlocked`, no vSphere create, condition blocked; `foundVM != nil`, including a wiped `Status` after revert, never reaches the gate; a `getCreateArgs` failure never pauses, and the stage pauses once its prerequisites succeed; a failed vSphere create after release pauses again.
- **Delete**: blocked → `ErrHooksBlocked`, `virtualmachine.DeleteVirtualMachine` not called; no entry → unchanged; released with a hook → the vSphere VM is destroyed and `ErrDelete` is returned; a failed delete after release pauses again; no vSphere VM → returns `nil` before the gate.
- **PowerStateChange**: blocked power-on, power-off, suspend and due restart issue no power task while the rest of the update, including snapshot create, still runs; a restart that is not due does not pause; the two directions pause independently; a held power change cancelled by reverting `spec.powerState` is abandoned, and the next request pauses afresh; a reconcile that returns an error before deciding, such as an unparsable `nextRestartTime`, keeps the hold.

`controllers/virtualmachine/virtualmachine/*_test.go`:

- **Adoption**: a Lifecycle-Operator-created State gets the finalizer on the next reconcile with no checkpoint reached.
- **Creation**: a namespace whose `LifecycleSubscribedStages` lists a stage gets a `LifecycleState` with the finalizer on the VM's first `ReconcileNormal`.
- **Failures at reconcile start**: an unbound `LifecycleState` → error returned (a retry, not terminal), no provider call, `Unknown/EvaluationFailed`; `Create` returning `AlreadyExists` → requeue after 1s, never treated as no hook.
- **Capability-off delete**: `ReconcileDelete` removes the VM finalizers and makes no `LifecycleState` read or write; a leftover `LifecycleState` is untouched.
- **Abandon on delete**: Create or PowerStateChange held when the VM is deleted → released before the Delete checkpoint, condition `True`.
- **ResourceDelete**: VM finalizer kept while blocked; evaluated only after Delete resolved, and on the next pass when a Delete hold was released (`ErrDelete` → requeue, `LifecycleHookReady=True/DeleteStage` persisted before ResourceDelete pauses); `ReleaseLifecycleState` called once, before `RemoveFinalizer`; a failed VM finalizer patch after release pauses `ResourceDelete` again.
- **Events**: none while a stage is blocked; one `DeleteSuccess` across the sequence, emitted when the Delete step completes; an unsupported-connection-state `NoRequeueError` still emits `DeleteFailure`.

### Integration (`testlabels.EnvTest`)

The Lifecycle Operator is stood in by test code (tier 1), or by `test/builder/fakelifecycle` (tier 2), which mirrors `LifecycleHook` create/delete into `LifecycleSubscribedStages` and into a new or existing `LifecycleState`'s `spec.stages[]`, and rejects non-canonical State names and switch transitions outside the Lifecycle Operator's table. Neither tier computes `HooksReady`; tests set it directly.

- **Startup publishing** (tier 1): `PublishStages` against the vendored `LifecycleStages` CRD creates `vmoperator-stages`; editing or deleting it and publishing again restores it.
- **Watch** (tier 1): a `HooksReady` flip re-queues the owning VM; VM Operator's own `spec` write does not; the Lifecycle Operator creating a status entry after a pause does; removing a status entry after a release does.
- **VM controller intg suite**: the watch registers once at startup, so the suite keeps `Features.LifecycleHooks` on. The existing create, update and delete specs also run with it set to `false` on the suite context for that spec, as the `WorkloadDomainIsolation` specs do, so the capability-off behavior stays covered (SC-005). The watch stays registered in that run; a re-queue is allowed and must make no `LifecycleState` call.
- **Sequencing** (tier 1): hooks on all four stages; the VM never passes a stage before its `HooksReady` flip; ResourceDelete is not paused until Delete resolves, and `LifecycleHookReady=True/DeleteStage` is persisted before it pauses; the `LifecycleState` is gone once both finalizers clear.
- **Initialization** (tier 1): `LifecycleSubscribedStages` lists `Create` and `Delete` → the object created on the VM's first reconcile already carries the `Delete` entry.
- **Hook registered later** (tier 2): VM created with no hooks and no condition; a new `Delete` hook makes `fakelifecycle` create the `LifecycleState`; VM Operator adds its finalizer without a VM change; deleting the VM blocks on Delete.

### E2E (mandatory, `e2e-sync-with-changes.md`)

New suite `test/e2e/vmservice/vmservice/virtualmachine/vm_lifecycle_hooks.go`, registered from `test/e2e/vmservice/vmservice_test.go`, with the real Lifecycle Operator installed.

- **Stage catalog** (SC-011): with the capability on, `vmoperator-stages` exists with the four stages after startup, and is restored after deletion plus a VM Operator restart; with it off, VM Operator creates no `LifecycleStages` object.
- **Baseline**: Create; PowerStateChange in both directions, suspend, and restart; Delete then ResourceDelete, including with only one of them hooked; no hooks in the namespace → no `LifecycleHookReady`; capability disabled with hooks registered → no behavior change (SC-005).
- **Hook failure**: a failed hook → the hold is released, the action does not run, `LifecycleHookReady` is `False` with the hook-failed message, and once the status entry is cleared the stage pauses again.
- **Hook registered later**: a resolved Create hook, then a new Delete hook; deleting the VM blocks on Delete.
- **Namespace deletion** (US3 scenario 5, SC-007): a Delete hook present at first reconcile; the namespace stays `Terminating` and the VM and `LifecycleState` remain, condition `False`, until the hook resolves; then both are deleted.
- **Single-VM delete** with the same hook, for contrast.
- **Abandoned holds**: a held power-off cancelled by reverting `spec.powerState`, and a held Create followed by VM delete; the stage's `status.stages[]` entry is removed and the condition is `True`.
- **Hook deleted while its stage is paused**: VM Operator's condition and finalizer follow whatever the Lifecycle Operator does with `HooksReady`.

## Rollout / migration

- **Capability gate**: new `CapabilityKeyLifecycleHooks` constant and `case` in `updateCapabilitiesFeaturesFromCRD`, the same wiring as `CapabilityKeyBringYourOwnKeyProvider`. The capability depends on the one the Lifecycle Framework enables at install.
- **No schema upgrade or backfill**: the feature is level-triggered; enabling the capability needs no migration. Startup publishing creates `vmoperator-stages` on the first start with the capability on, with no packaging step.
- **Turning the capability off**: VM Operator restarts, publishes nothing, and every checkpoint becomes a no-op; `vmoperator-stages` is left in place, inert; a leftover `LifecycleHookReady` remains as last written. `LifecycleState` objects stay, and VM Operator no longer removes its finalizer from them, so the user documentation tells the operator, before disabling the capability, to delete the VMs or remove the finalizer `vmoperator.vmware.com/lifecyclestate` from every `LifecycleState`; otherwise those objects and their namespace stay `Terminating`. The Lifecycle Operator may keep running hooks VM Operator no longer waits on.
- **Partner comms**: announce through the usual capability-gated feature process once the Lifecycle framework team confirms the contract.
- **Release notes**: with the first PR that enables a stage gate, naming `LifecycleHookReady`, its reasons and the capability.

## Complexity tracking

| Deviation | Why needed | Simpler alternative rejected because |
|---|---|---|
| New leaf package `pkg/lifecycle` | Called from both the VM controller and the vSphere provider, which do not import each other | Either caller's package would force a controller ↔ provider import |
| Depends on Lifecycle-Operator-owned `LifecycleSubscribedStages` | Zero-hook VMs must cost nothing (G5) | Watching `LifecycleHook` locally duplicates the Lifecycle Operator's matching logic (`research.md` Candidate 1) |
| Get-or-create at every checkpoint | VM Operator and the Lifecycle Operator can each reach a VM first | A single create point misses VMs whose first reconcile passed before a hook existed |
| Optimistic-lock patches on `spec.stages[]` and `metadata.finalizers` | Both lists have two writers | A plain merge patch replaces the list and silently drops the other writer's entry |
| `StatusChangedPredicate` on the watch | Only `status` changes and Lifecycle-Operator creates (adoption) carry information VM Operator lacks | No predicate re-reconciles the VM on its own creates and `spec` writes |
| VM Operator publishes its own cluster-scoped `LifecycleStages` | The Lifecycle Operator needs the stage catalog before any VM is reconciled, and VM Operator owns the stage names | Shipping YAML in the Lifecycle Operator's package splits ownership of the stage list from the code that implements the stages |
| Gate decided at each call site | PowerStateChange is only known inside `if setPowerState` or once a restart is due; ResourceDelete must wait for Delete | An upfront pass would duplicate that logic or pause stages that are not being reached |
