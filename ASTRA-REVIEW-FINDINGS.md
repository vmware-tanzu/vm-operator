# ASTRA review findings for VM lifecycle hooks

The review identified **2 P1 findings and 7 P2 findings**. Commit `4bc06838c` fixed the restart hook bypass (finding 2). The remaining P1 finding concerns a finalizer race that can leave a namespace stuck in `Terminating`.

The original review considered the design PDF and the decisions in [LC-HOOKS-TODO.md](LC-HOOKS-TODO.md). It reported that the focused lifecycle, provider, power-state and controller tests passed, including the `LifecycleState` envtest cases. Real-cluster E2E coverage was explicitly deferred.

## P1 findings

### 1. Prevent re-adoption after ResourceDelete releases the State

[stage.go, lines 166–170](pkg/lifecycle/stage.go#L166-L170) · [Finalizer release contract](.sdd/specs/012-lifecycle-hooks/model.md#L71-L72)

Removing VM Operator's `LifecycleState` finalizer triggers another reconcile because `StatusChangedPredicate.Update` accepts updates without that finalizer. The State informer can observe the release before the VM informer observes successful removal of the VM finalizer. The controller can then read a stale deleting VM, re-add the State finalizer and start another `ResourceDelete` hold. Once the VM disappears, no controller path remains to remove the State finalizer. This can block deletion of both the State and its namespace indefinitely.

Before re-adopting a State for a deleting VM, use an uncached read to confirm that the same VM still exists and carries VM Operator's finalizer. Test both outcomes of the VM finalizer patch. A successful patch must prevent re-adoption even with stale VM data. A failed patch must still allow the legitimate retry.

### 2. Prevent a restart from bypassing PowerStateChange (fixed)

[vmprovider_vm.go, lines 1793–1819](pkg/providers/vsphere/vmprovider_vm.go#L1793-L1819) · [power_state.go, lines 564–613](pkg/util/vsphere/vm/power_state.go#L564-L613) · [US2, scenario 4](.sdd/specs/012-lifecycle-hooks/spec.md#L92)

The provider previously called `RestartAndWait` even when the first `IsRestartDue` check skipped the `PowerStateChange` hook. The restart helper fetched fresh vSphere properties and checked the time again. If the answer changed from false to true, the helper could reboot or reset the VM without waiting for a registered hook.

**Reproduced in vcsim after the "Emit event on hook failure" commit.** The [mutating webhook](webhooks/virtualmachine/mutation/virtualmachine_mutator.go#L457-L465) converts `spec.nextRestartTime: "now"` to a timestamp using its own clock. To model a webhook clock slightly ahead of the controller, the test set the timestamp directly on a powered-on VM with a registered PowerStateChange stage and no `HooksReady` signal. Each trial called the provider once and recorded property reads, `ResetVM_Task` requests, the stage flags and vSphere's `vmservice.lastRestartTime`.

The bypass occurred with a deliberately delayed property response and again in 3 of 16 trials with no added response delay. Those trials targeted offsets of 2–3.25 ms around the timing boundary. They do not estimate production frequency. The following trace shows one reconcile (`d0310419`) without added delay.

| Time (UTC) | Observation |
| --- | --- |
| 19:59:43.513926 | The provider logged that the restart timestamp was still in the future and skipped the hook. |
| 19:59:43.513930 | The restart helper requested fresh VM properties. |
| 19:59:43.513995 | The requested restart became due. |
| 19:59:43.514171 | The property read returned. |
| 19:59:43.514206 | The provider sent `ResetVM_Task`. The simulator subsequently recorded the new restart time. |

The stage remained unpaused and unresumed, `LifecycleHookReady` was absent, and the provider returned `ErrRestart`. In the already-due control, the provider paused the stage and left the restart time unchanged. A direct call to `ReconcileStage` while the hook was pending returned `ErrHooksBlocked`. [finishPowerStateHold](pkg/providers/vsphere/vmprovider_vm.go#L1687-L1712) converts that result to `nil` so unrelated update work can continue.

**Fix and verification.** The provider now returns early on `!due`. The [regression test](pkg/providers/vsphere/vmprovider_vm_lifecyclehooks_test.go#L550-L579) makes the two checks disagree by recording the requested restart only in the local VM copy. It verifies that vCenter’s `vmservice.lastRestartTime` stays unchanged until the hook releases and then matches the requested timestamp. Repeating the timing experiment with the fix produced zero resets before the timestamp, zero while the hook was pending, and one after `HooksReady=True`. The experiment drove those reconciles explicitly. The fix preserves the existing requeue policy.

## P2 findings

### 3. Clear stale evaluation failures when no hook exists

[stage.go, lines 286–309](pkg/lifecycle/stage.go#L286-L309) · [US4, scenarios 5–6](.sdd/specs/012-lifecycle-hooks/spec.md#L129-L130)

A transient read failure for `LifecycleState` or `LifecycleSubscribedStages` sets `LifecycleHookReady=Unknown`. A successful retry that finds no State or no entry for the stage can proceed without clearing that condition. A created or powered-on VM can still appear to be waiting on hook evaluation.

Clear the recovered `Unknown` condition only when it belongs to the stage being retried. Cover both missing-State and missing-stage cases, and verify that an earlier hooked stage's result survives an unhooked checkpoint.

### 4. Keep hook failure events within the Kubernetes limit

[stage.go, lines 382–386](pkg/lifecycle/stage.go#L382-L386) · [US4, scenario 3](.sdd/specs/012-lifecycle-hooks/spec.md#L127)

`HooksReady.message` permits up to 32,768 characters. The recorder forwards the full message plus a prefix. The review confirmed in envtest that the API rejected an `events.k8s.io/v1` Event with a 1,025-character note. A long failure message can therefore lose its warning event, and the next hold overwrites the condition containing the diagnostic.

Truncate the fully formatted note to the 1,024-byte limit while preserving valid UTF-8. Test notes at and just over the limit, including a multibyte character at the cutoff. Verify that the API accepts the warning event.

### 5. Emit DeleteSuccess only after the VM finalizer write succeeds

[virtualmachine_controller.go, lines 735–740](controllers/virtualmachine/virtualmachine/virtualmachine_controller.go#L735-L740) · [Delete event guarantee](.sdd/specs/012-lifecycle-hooks/plan.md#L167)

The deferred event runs as `ReconcileDelete` returns, before `Reconcile` persists the VM finalizer removal. If that patch fails after `ResourceDelete` releases, the controller has already announced success. A retry can start another hold and emit a second success.

Emit `DeleteSuccess` after the finalizer patch succeeds. Extend the failed-patch test to assert zero success events after the failure and exactly one after the successful retry.

### 6. Bound the duration of startup publication

[main.go, lines 212–215](main.go#L212-L215) · [Startup failure handling](.sdd/specs/012-lifecycle-hooks/plan.md#L242)

`PublishStages` runs synchronously before the manager starts. Its background context and client provide no request deadline. `retry.OnError` limits attempts and backoff, but a single stalled API request can still block every controller and webhook from starting.

Give publication a bounded context or configure a client timeout. Test a stalled request and confirm that startup logs the failure and continues.

### 7. Exercise PowerStateChange in the four-stage integration test

[virtualmachine_controller_intg_test.go, lines 559–568](controllers/virtualmachine/virtualmachine/virtualmachine_controller_intg_test.go#L559-L568) · [Sequencing test plan](.sdd/specs/012-lifecycle-hooks/plan.md#L332)

The test named `never passes a stage early` registers all four stages but deletes the VM as soon as Create resumes. The fake provider evaluates Create again on updates and never exercises PowerStateChange. The test can pass even if a power operation bypasses its hook.

Track whether the fake has created the VM. Request a power transition, assert that it stays pending until `HooksReady=True`, then verify that it completes before testing Delete and ResourceDelete in sequence.

### 8. Retain VM controller coverage with LifecycleHooks disabled

[virtualmachine_controller_suite_test.go, line 38](controllers/virtualmachine/virtualmachine/virtualmachine_controller_suite_test.go#L38) · [Capability-off test plan](.sdd/specs/012-lifecycle-hooks/plan.md#L331)

The suite enables `LifecycleHooks` globally to register the watch. The existing create, update and delete scenarios now run only with the feature enabled, leaving the disabled behavior untested in this suite.

Run those scenarios with `Features.LifecycleHooks=false` on `suite.Context` as well. Restore the suite configuration after each case. The registered watch may requeue the VM, but reconciliation with the capability disabled must make no `LifecycleState` calls.

### 9. Link shipping tasks to lifecycle hook stories

[Lifecycle hook tasks](.sdd/specs/012-lifecycle-hooks/tasks.md#L130-L131) · [SDD ticket requirement](.sdd/memory/sdd-standards.md#L394)

Completed tasks [T021 and T023](.sdd/specs/012-lifecycle-hooks/tasks.md#L43-L45), [T052](.sdd/specs/012-lifecycle-hooks/tasks.md#L97), [T060](.sdd/specs/012-lifecycle-hooks/tasks.md#L107), and [T068 and T069](.sdd/specs/012-lifecycle-hooks/tasks.md#L130-L131) lack individual story or sub-task references. The header identifies the epic, but it leaves the work for each task unlinked.

Add the corresponding `[vmop-NNN]` tag to each shipping-code task and verify that each referenced story or sub-task belongs to the lifecycle hooks epic.
