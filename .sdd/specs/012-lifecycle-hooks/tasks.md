# Tasks: Blocking Lifecycle Hooks

- **Spec**: [`spec.md`](./spec.md)
- **Plan**: [`plan.md`](./plan.md)
- **Epic**: vmop-3377

<!--
This file lists only the tasks implemented by the change set that contains it.
Each implementation PR adds its own phase(s) here, so the spec PR carries no
tasks.md. Remaining work is derived from plan.md's "Controller / webhook impact"
and "Test strategy" sections.

TODO: fill in [vmop-NNN] tags once story/sub-task tickets are filed under vmop-3377.
-->

## Phase 1 — Setup

- [x] T001 Scaffold `external/lifecycle` module (`go.mod`, `api/v1alpha1/{doc.go,groupversion_info.go}`) mirroring `external/byok`'s structure
- [x] T002 [P] Add `LifecycleState` types (`api/v1alpha1/lifecyclestate_types.go`) matching the Lifecycle Operator's published schema (target identity via owner reference and labels, no `spec.target`), plus generated deepcopy
- [x] T003 [P] Add `pkgcfg.Features.LifecycleHooks` in `pkg/config/config.go`
- [x] T004 Wire the `supports_vm_service_lifecycle_hooks` capability to `pkgcfg.Features.LifecycleHooks` in `pkg/config/capabilities/capabilities.go`, mirroring the existing `BringYourOwnEncryptionKey` capability-driven wiring
- [x] T005 [P] Add the single `VirtualMachineConditionLifecycleHookReady` condition type and its four stage reason constants (`VirtualMachineLifecycleHookReady{Create,PowerStateChange,Delete,ResourceDelete}StageReason`) to `api/v1alpha6/condition_consts.go`, matching the Lifecycle Operator framework's collapsed single-condition model
- [x] T006 Register `lifecyclev1.AddToScheme` in `pkg/manager/manager.go` and `test/builder/fake.go`
- [x] T007 Generate the external CRD manifests (`make generate-external-manifests`) into `config/crd/external-crds/lifecycle.vcfa.vmware.com_{lifecyclestates,lifecyclesubscribedstages,lifecyclehooks}.yaml`; envtest only — VM Operator does not install these CRDs in production, the Lifecycle Operator's package does
- [x] T008 Vendor the `LifecycleHook` and `LifecycleSubscribedStages` types (`lifecyclehook_types.go`, `lifecyclesubscribedstages_types.go`, plus generated deepcopy) in `external/lifecycle/api/v1alpha1/`; `LifecycleSubscribedStages` is the `Get`-only data source for `GetOrCreateLifecycleState` — types are vendor-only; VM Operator does not watch or list either type
- [x] T009 [P] Vendor `LifecycleStateName(kind, uid)` and `SubscribedStagesName(group, kind)` naming helpers (`external/lifecycle/api/v1alpha1/naming.go`) so VM Operator and the Lifecycle Operator derive the same object names independently
- [x] T010 Vendor the `LifecycleStages` type (`lifecyclestages_types.go`, plus generated deepcopy) in `external/lifecycle/api/v1alpha1/` and generate `config/crd/external-crds/lifecycle.vcfa.vmware.com_lifecyclestages.yaml` (envtest only); VM Operator writes this type at startup (`plan.md` §7)

## Phase E2E — End-to-end tests

Per `plan.md` "E2E" and `e2e-sync-with-changes.md`. All specs carry `Label("experimental")` until validated on a real Supervisor. Depends on the gate call sites, watch, and startup publishing landing (see `plan.md` §2, §4, §7); the Lifecycle Operator must be installed on the test Supervisor.

The Lifecycle Operator owns `LifecycleSubscribedStages`, `LifecycleState` `spec.stages[]` entries and `HooksReady`. The tests only play the end user's hook: they register a `LifecycleHook` and report its result by updating its own `status.stages[].hooks[]` entry in the VM's `LifecycleState`. There is no background loop; a test reports a result with one synchronous call (`ReportHook`) at the point it wants the hook to complete.

### Setup

- [x] T101 Add `LifecycleHooksCapabilityName = "supports_vm_service_lifecycle_hooks"` to `test/e2e/vmservice/consts/consts.go`
- [x] T102 [P] Add the `external/lifecycle` module to `test/e2e/go.mod` (`require` + `replace`) and register `lifecyclev1.AddToScheme` in `test/e2e/vmservice/common/scheme.go`
- [x] T103 [P] Add intervals to `test/e2e/vmservice/config/wcp.yaml` (e.g. `wait-lifecycle-stage-blocked`, `wait-lifecycle-stage-released`, `wait-vmop-restart`)
- [x] T104 Add the hook executor identity: a temporary `ServiceAccount`, `Role` and `RoleBinding` in the test namespace, created in setup and removed via `DeferCleanup`. The role grants `get`, `list`, `watch` on `lifecycle.vcfa.vmware.com/lifecyclestates` and `get`, `patch`, `update` on `lifecyclestates/status`, and `create`, `get`, `list`, `delete` on `lifecyclehooks`, so the identity that creates a hook (its `ownedBy`) is the one that reports its result; nothing else. The identity is a `ServiceAccount` token (`TokenRequest`). Build a second controller-runtime client that authenticates as this identity (token or impersonation) and use it only for hook status writes. [NEEDS CLARIFICATION: whether the Lifecycle Operator's admission restricts `hooks[]` writes to the entry's `ownedBy` identity, which is copied from the `LifecycleHook`'s created-by annotation; if so the same identity must also create the hooks (T105)]
- [x] T105 Add lib helpers in a new `test/e2e/vmservice/lib/lifecycle/`: `RegisterHook(ns, stage, name)` creates a `LifecycleHook` for `(vmoperator.vmware.com, VirtualMachine, <stage>)` as the executor identity and waits, read-only, for the stage to appear in `LifecycleSubscribedStages` `lss-1b52874a51e98527`; `GetLifecycleState(vm)` using `LifecycleStateName("VirtualMachine", uid)`; `WaitForStageHooks(vm, stage)` waits for the Lifecycle Operator to list the hook in `status.stages[].hooks[]`; `WaitForLifecycleHookReady(vm, status, reason, message)`
- [x] T106 Add `ReportHook(vm, stage, hookName, state, message)` in `lib/lifecycle/`: one status patch, as the executor identity, setting only that hook's `hooks[]` entry to `InProgress`, `Succeeded` or `Failed` (state machine `Pending` → `InProgress` → terminal). It never writes `HooksReady`, `spec.stages[]` or `LifecycleSubscribedStages`. `ReportHook` first waits for the hook to be listed, so no `ReportHookAfter` helper is needed.
- [x] T107 [P] Add helper to restart VM Operator and wait for it to be ready, and to read `LifecycleStages` `vmoperator-stages`. The suite does not toggle the capability; the capability-off spec (T112) runs only where it is already off.
- [x] T108 Create `test/e2e/vmservice/vmservice/virtualmachine/vm_lifecycle_hooks.go` with `VMLifecycleHooksSpecInput`/`VMLifecycleHooksSpec`; `BeforeEach` skips unless infra is WCP and the Lifecycle Operator's CRDs are installed; the capability-enabled specs skip unless the capability is on (`skipper.SkipUnlessSupervisorCapabilityEnabled`) and the capability-off spec skips unless it is off (`skipper.SkipUnlessSupervisorCapabilityDisabled`); both run T104 setup, and removes hooks and the temporary identity via `DeferCleanup`
- [x] T109 Register a `Context("VM-LIFECYCLE-HOOKS", ...)` in `test/e2e/vmservice/vmservice_test.go`
- [x] T110 Enable the Event Service Supervisor Service, which runs the Lifecycle Operator, before the specs run: `lifecycle.EnableEventService` in `lib/lifecycle/eventservice.go`, called from the `VM-LIFECYCLE-HOOKS` `BeforeEach` with the new `WCPClient` spec input. Idempotent: returns at once when the `lifecyclehooks.lifecycle.vcfa.vmware.com` CRD already exists. Otherwise it reads the Carvel YAML from `EVENT_SERVICE_YAML` (not kept in this repo), takes the service ID and version from it, registers the service or version and activates it (tolerating "already exists" and "already active"), installs it on the Supervisor the kubeconfig points at through the supervisor-scoped API with `--accept-unverified-service true` (the deprecated cluster-scoped API cannot accept unverified images), and waits for the CRD (`wait-event-service-enabled` in `wcp.yaml`). The service is left enabled afterward.

### Specs

- [x] T111 Stage catalog (SC-011): `vmoperator-stages` exists with exactly Create, PowerStateChange, Delete, ResourceDelete; deleted + VM Operator restart restores it
- [x] T112 [P] Capability off (SC-005): with hooks registered, VM create/power/delete are unchanged, `LifecycleHookReady` is absent and no `LifecycleState` is created. Runs only where the capability is already off; "no `LifecycleStages` published" is not asserted because an object left by an earlier enabled run is inert and indistinguishable.
- [x] T113 No hooks (SC-004): VM create, power cycle and delete work, `LifecycleHookReady` absent, no `LifecycleState` created
- [x] T114 Create stage (US1): VM not created in vSphere, `LifecycleHookReady=False/CreateStage` with waiting message; `ReportHook(Succeeded)` creates the VM and flips to `True`
- [x] T115 [P] PowerStateChange (US2): power-on, power-off, suspend, and restart (`spec.nextRestartTime`) each held while other spec changes still converge; each resumes on `ReportHook(Succeeded)`
- [x] T116 [P] Delete and ResourceDelete (US3): delete held at `DeleteStage` then `ResourceDeleteStage`; also with only one of the two hooked; VM and `LifecycleState` gone after both hooks report `Succeeded`
- [x] T117 Hook failure (US4): `ReportHook(Failed)` for all hooks (`HooksReady=True/HookFailed`) releases the hold, the action does not run, condition `False` with hook-failed message; once the Lifecycle Operator clears the status entry the stage pauses again. Also two hooks with one `Failed` and one still `Pending` (`False/HookFailed`): stage stays held, hook-failed-waiting message
- [x] T118 [P] Hook registered later: resolved Create hook, then new Delete hook; VM Operator adopts the `LifecycleState` (finalizer added) and VM delete blocks on Delete
- [x] T119 Namespace deletion (US3 scenario 5, SC-007): namespace stays `Terminating` with VM and `LifecycleState` retained and condition `False` until the hook reports `Succeeded`; then both are removed. Add single-VM delete with the same hook for contrast
- [x] T120 [P] Abandoned holds: held power-off cancelled by reverting `spec.powerState`; held Create then VM delete. Stage's `status.stages[]` entry removed and condition `True`, without any `ReportHook` call
- [x] T121 [P] Hook deleted while its stage is paused: condition and finalizer follow whatever the Lifecycle Operator does with `HooksReady`
- [x] T122 [P] Condition diagnosability (US5): waiting, hook-failed-waiting, hook-failed-proceeded, and success messages match `spec.md` US5; no condition in a hook-free namespace
- [ ] T123 [P] Dependent resources (SC-008, SC-009): ReplicaSet does not exceed `spec.replicas` while Create is held; a `VirtualMachineService` does not route to a VM whose power-on is held. [NEEDS CLARIFICATION: in scope for this PR, or follow-up?]

### Docs

- [ ] T124 Document the `lifecycle-hooks` label, the Lifecycle Operator prerequisite (including `EVENT_SERVICE_YAML`, see T110), the temporary hook-executor role and the capability-gating behavior in `test/e2e/README.md`
- [ ] T125 Compile-check: `cd test/e2e && go vet ./...`; run on a testbed with `make test-e2e LABEL_FILTER="lifecycle-hooks"`
