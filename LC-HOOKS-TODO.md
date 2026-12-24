# Lifecycle Hooks TODO

Follow-ups from the lifecycle hooks rework. Spec: [`.sdd/specs/012-lifecycle-hooks`](.sdd/specs/012-lifecycle-hooks/).

## 1. Release any other paused stage in `ReconcileStage`

**Agreed design**: WIKI page 3143162934 requires releasing any outstanding Create or PowerStateChange hold before Delete is evaluated, so this is a deviation, not only a cleanup.

**Problem**: deleting a VM while a power change is held can leave two stages paused at once. `reconcileStage` (`pkg/lifecycle/stage.go`) only changes the stage it was called for, so when Delete pauses, PowerStateChange stays paused until `finalizeState` runs at ResourceDelete. Until then its hook owners keep working on a power change that will never happen. The same applies to a held Create when the VM is deleted and ResourceDelete is hooked. `spec.md` (User Story 4, scenario 7) says at most one stage is blocked at a time.

**Change**: reaching a checkpoint means any other paused stage's action will no longer run, so have `reconcileStage` release every other paused stage, in the same write as its own pause or release.

- [x] Release the other paused stages in the pause and release writes.
- [x] Handle a checkpoint whose stage has no hook. It returns today without a write, so with Delete not hooked, a held PowerStateChange would still wait for ResourceDelete. It needs a write only when another stage is paused.
- [x] Decide what `LifecycleHookReady` shows when an unhooked checkpoint releases another stage. It is `True` with the released stage's reason, as for any abandoned hold.
- [x] Drop the planned `AbandonStages` call in `ReconcileDelete` (`plan.md` §2 "Abandon call sites", `tasks.md` "Not in this change set"). `reconcilePowerState` still needs `AbandonStages` for a reverted `spec.powerState`, where no checkpoint is reached, but it can then take a single stage name.
- [x] Tests: delete with PowerStateChange held, with Delete hooked and not hooked; delete with Create held and ResourceDelete hooked.
- [x] Update `plan.md`, `model.md` and `tasks.md`.

## 2. Decide when `DeleteSuccess` is emitted

`LifecycleStages` publishes `DeleteSuccess` as the Delete stage's event, but `ReconcileDelete` emits no Delete event while ResourceDelete is held. The event therefore fires only once ResourceDelete resolves, not when the vSphere VM is gone.

- [ ] Decide whether consumers need the event as soon as the vSphere VM is deleted. If so, it must still be emitted only once, although `DeleteVirtualMachine` returns success again on every later pass.

## 3. "Not found" error on the last delete pass

**Symptom**: when a VM with a ResourceDelete hook is finally deleted, the controller logs `patch failed` and `Reconciler error` with `"<vm>" not found`. The VM is deleted correctly, and the retry finds no VM and stops, so the only cost is the error log and the reconcile error metric. `DeleteSuccess` is already emitted by then.

**Cause**: with `WithStatusOptimisticLock`, `pkg/patch.Helper` writes status, then metadata, then conditions. On the last pass the metadata write removes the last finalizer, so the API server deletes the VM. The conditions write then fails, because releasing the hold also changed `LifecycleHookReady` from `False` to `True`. A VM with only a Delete hook can hit the same thing, because its last pass can also release the hold. If another finalizer still holds the VM, the conditions write succeeds.

The patch order is already on `main`, but the same envtest suite there logs no such error. Lifecycle hooks expose it by changing a condition on the pass that removes the finalizer.

- [x] In the VM controller's deferred patch, drop `NotFound` when the VM has a deletion timestamp: `apierrorsutil.FilterOut(err, apierrors.IsNotFound)`, as `controllers/vspherepolicy/tag/tag_controller.go` does. Keep reporting it for a VM that is not being deleted.
- [x] Test: releasing ResourceDelete on the last pass returns no error.

The same message during the "Delete VirtualMachine" test cleanup is a test artifact: the `AfterEach` clears the finalizers itself while the controller is still reconciling the delete. It fails at the metadata write, not the conditions write.

## 4. Conflict after releasing Delete emits `DeleteFailure`

**Problem**: the simplification refactor removed the requeue after a released Delete hold, so ResourceDelete is now evaluated in the same pass, and `ReconcileStage` reads the `LifecycleState` from the cache. If the cache does not have the Delete release yet, or the Lifecycle Operator writes to the object in between, the next write fails with a 409. The retry succeeds and no stage runs early, but `ReconcileDelete` emits a `DeleteFailure` event for a VM that was deleted from vSphere. Envtest hits this because its fake vSphere delete is instant. A real delete takes longer, which makes it less likely but not impossible. Fix this before merging, since users can see the event.

**Fix**, in the deferred event of `ReconcileDelete` (tried earlier; the test below fails without it and passes with it). Item 9 later replaced the conflict check with `lifecycle.ErrHooksConflict`:

```go
// Delete held on lifecycle hooks is neither a success nor a failure,
// and a conflict is resolved by the retry.
if !lifecycle.IsHooksBlocked(reterr) && !apierrors.IsConflict(reterr) {
	r.Recorder.EmitEvent(ctx.VM, "Delete", reterr, false)
}
```

- [x] Do not emit a Delete event for a conflict, since the retry decides the outcome.
- [x] Unit test, with the hooked ResourceDelete cases in `virtualmachine_controller_unit_test.go`: pause once, set the hooks ready, and return one conflict from the `LifecycleState` patch. Expect the conflict error, the VM finalizer kept and no event; then the retry succeeds, removes the finalizer and emits one `DeleteSuccess`.

# Deviations from the agreed design

Found on 2026-12-22 by comparing WIKI page 3143162934 ("VM Operator integration with the lifecycle framework") with this branch. This was a read-through only; no tests were run for it. Item 1 above is also a deviation.

## 5. Retry after `HookFailed` (needs a decision)

**Page**: release the hold, do not run the operation, record the VM generation at which it failed, and evaluate the stage again only when the VM spec changes.

**Code**: `reconcileStage` holds again as soon as the Lifecycle Operator clears the stage's status, so the hooks re-run with no spec change. No generation is recorded. `spec.md` (User Story 4, scenario 3) chose this deliberately.

**The page contradicts itself**:

- Its condition table says "next reconcile would retry the hook", which is what the code does.
- Its failure policy says a failed Delete or ResourceDelete does not run, but its acceptance table says deletion proceeds. The code does not proceed.

- [ ] Agree with the page's owners on the retry trigger, and on what a failed Delete or ResourceDelete does.
- [ ] Update the page, or the code and `spec.md`, `plan.md` and `model.md`, to match.
- [ ] Align the failure message. The page has `<Stage> hook failed, waiting for VirtualMachine update: ...`; the code has `<Stage> hook failed: ...`.

## 6. Finalizer cleanup with the capability off (needs a decision)

**Page**: when a VM is deleted, VM Operator still removes its finalizer from the VM's `LifecycleState`, even with the capability off.

**Code**: `ReconcileStage` is a no-op with the capability off. The VM is deleted, but a leftover `LifecycleState` and its namespace can stay `Terminating` until someone removes the finalizer by hand. `spec.md` G6 on `main` matched the page; `85dacc575` on this branch reversed it to avoid a read on every VM delete.

**Recommendation**: follow the page. A stuck namespace is worse than one extra read per VM delete.

- [ ] Decide with the page's owners.
- [ ] If following the page: remove the finalizer on VM delete with the capability off, and tolerate the CRD not being installed. No `LifecycleState` informer runs in that case, so decide which client does the read.
- [ ] Restore G6 in `spec.md`, update `plan.md` and `model.md`, and change the unit test that expects the `LifecycleState` to be left alone.

## 7. An unreadable `LifecycleState` stops all reconciliation

**Page**: hold only the guarded operation and retry; unrelated reconciliation continues. The condition reason is always one of the four stage reasons.

**Code**: `ReconcileNormal` returns early when `GetOrCreateLifecycleState` fails, so nothing else is reconciled for that VM. It also sets the reason `EvaluationFailed`, which the page does not have.

**Change**: between checkpoints VM Operator only adopts a `LifecycleState`, and only a checkpoint creates one. The adoption moves from `ReconcileNormal` to the start of the provider's `updateVirtualMachine`.

- [x] Do not stop the reconcile when adoption fails. The error is accumulated, so the rest of the update runs and the VM is retried. The checkpoints evaluate the State again and hold their own operation.
- [x] Do not emit `UpdateFailure` for a conflict while adopting. It is ignored, and the watch now passes every update of a State without our finalizer, so the VM is reconciled again.
- [x] Drop `EvaluationFailed` from the API and `spec.md` (G4 and User Story 4, scenario 9).
- [x] Test: with an unbound `LifecycleState`, unrelated reconciliation continues and the guarded operation stays held.
- [ ] Ask the page's owners whether the framework creates a State for a VM that appears after the hook was registered. An imported, restored or failed-over VM already exists in vSphere, so it skips the Create checkpoint. Without a framework-created State it has none until its first power change or delete, and deleting its namespace before then bypasses its Delete and ResourceDelete hooks. Deleting only the VM is not affected.
- [ ] Ask them to correct two passages that contradict "at each lifecycle checkpoint": the Decisions table creates the State on the "first reconcile of a new VirtualMachine", and "What VM Operator reads" treats a missing State at a later checkpoint as no hooks.

## 8. `PublishStages` can remove stages

**Page**: create `vmoperator-stages` if it is missing and add missing stages; never remove or narrow a stage. The general page, WIKI page 3143162932, adds: a different description may be updated; for any other difference, change nothing and emit a `DeclarationMismatch` Warning event.

**Problem**: `PublishStages` overwrote the whole spec at every start, so an older version starting during an upgrade could remove stages that a newer one added.

- [x] Merge the desired stages into the existing list by name and keep unknown stages.
- [x] Decide whether a known stage whose fields were edited is restored. It is not, except for its description. The difference is reported with a `DeclarationMismatch` event.
- [x] Decide whether to find the declaration by `spec.target` and report a second one, as the general page says. No: VM Operator only looks at `vmoperator-stages`.
- [x] Use an optimistic lock, since the patch replaces the whole list and two versions can start at the same time.
- [x] Test: a stage VM Operator does not know is kept. Update `spec.md` (G6a, SC-011), `plan.md` and `model.md`.

## 9. Smaller differences

- [ ] **Finalizer name** (needs a decision before release, since a later rename needs a migration): the page has `vmoperator.vmware.com/vm-operator-state`; the code has `vmoperator.vmware.com/lifecyclestate`.
- [x] **`AlreadyExists` on create**: if the cache is behind or the framework creates the State first, the create returns `AlreadyExists`, and the VM briefly showed `Unknown` and retried after 1s. The stage is now held with no condition written and no timed requeue; the watch passes every create, so it reconciles the VM once the State is cached. (A checkpoint now uses the State it just created, as the page says, since item 7 removed the earlier create in `ReconcileNormal`.)
- [x] **Conflict at the Create or PowerStateChange checkpoint**: the retry resolves it, but the controller emitted `CreateFailure` or `UpdateFailure` first, like item 4 did for Delete. A conflict is now returned as `lifecycle.ErrHooksConflict`, a hold that requeues, so the controller reports no failure and does not check for conflicts itself. This also replaces the check item 4 added.
- [x] **`PowerStateChange` description**: the published text left out "resume".
- [ ] **`lifecyclestages` permissions**: the page lists get, list, watch, create and update; the code has get, create and patch, which is all it needs. Correct the page.

## 10. Open on the page

- [ ] The final list of stages is still under discussion.
- [ ] A different power change requested while a PowerStateChange hold is in place. The code reuses the existing hold, which `plan.md` records as an accepted limitation.
