# SDD Index — vm-operator

This is the directory index for all Spec-Driven Development artifacts.

> **Rule for agents**: Before working on or reviewing any non-trivial change, check the specs table below. If the feature has a spec, read it — the spec is authoritative for intended behavior, acceptance criteria, and implementation decisions. If code and spec diverge, the spec wins (update one or the other in the same PR).

---

## Memory — repository-wide rules

Read the universal rules before making or reviewing any change, then load task-specific guidance according to the table. Files already loaded into context do not need to be read again. These triggers also apply to planning and diff-only reviews: read the relevant guidance directly when no matching source file is opened. Load additional guidance as the task expands.

| File | When to read | What it covers |
|------|--------------|----------------|
| [constitution.md](memory/constitution.md) | Universal. | Non-negotiables: SDD, API compatibility, controller/webhook design, testing rules, ticket and wiki masking, repository layout and Go modules |
| [architectural-standards.md](memory/architectural-standards.md) | Universal. | Naming, import grouping, import aliases, error handling, copyright header, context/logger/feature-flag usage, comment grammar |
| [operator-best-practices.md](memory/operator-best-practices.md) | Work involving `controllers/`, `pkg/providers/`, `pkg/vmconfig/`, `pkg/errors/`, `pkg/patch/`, `pkg/util/kube/cource/`, or `services/`; reconciliation, conditions, or controller-runtime behavior elsewhere. | Canonical reconcile loop, finalizer management, fan-out patching, VM update reconcile order, `WithVCOpID`, error semantics, mapper/watch patterns, channel sources |
| [testing-standards.md](memory/testing-standards.md) | Planning, writing, editing, or reviewing Go tests or shared test helpers. | External `_test` package, Ginkgo labels, suite/unit/integration patterns, test builders, fake provider, no `time.Sleep` |
| [e2e-testing.md](memory/e2e-testing.md) | Planning, writing, editing, running, or reviewing E2E tests and their helpers or configuration under `test/e2e/`. | E2E test structure, labels, helpers, make targets |
| [e2e-sync-with-changes.md](memory/e2e-sync-with-changes.md) | Universal. | When E2E coverage is mandatory and what must ship together |
| [sdd-standards.md](memory/sdd-standards.md) | Planning or reviewing non-trivial work; creating, editing, or reviewing SDD artifacts. | SDD workflow: when it applies, required artifacts, task format, ticket tagging, roles referenced in specs |
| [commit-message-standards.md](memory/commit-message-standards.md) | Universal. | Imperative mood, 50-char capitalized subject, 72-char body wrap |
| [pull-request-standards.md](memory/pull-request-standards.md) | Universal. | Title emoji prefix, authoring rules for humans and AI agents, required and optional PR template sections, release-note block |

---

## Specs — per-feature artifacts

Each spec lives under `specs/NNN-slug/`. Standard artifacts: `spec.md` (behavior + acceptance criteria), `plan.md` (technical approach), `tasks.md` (ordered task list), `research.md` (investigation log), `model.md` (API surface, if applicable).

| # | Slug | Title | Status | Epic |
|---|------|-------|--------|------|
| 000 | [sdd](specs/000-sdd/) | VM Operator Specification Driven Development | In Progress | vmop-3820 |
| 001 | [environment-browser](specs/001-environment-browser/) | Environment Browser | In Progress | vmop-3331 |
| 002 | [vm-extraconfig-reconcile](specs/002-vm-extraconfig-reconcile/) | VM ExtraConfig Reconciliation — E2E Coverage (`spec.md`/`plan.md` pending) | In Progress | vmop-3782 |
| 003 | [compute-config-reconcile](specs/003-compute-config-reconcile/) | VM Compute Configuration Reconciliation | In Review | vmop-3388 |
| 004 | [nic-extraconfig-reconcile](specs/004-nic-extraconfig-reconcile/) | NIC ExtraConfig Reconciler — E2E Coverage (`spec.md`/`plan.md` pending) | In Progress | vmop-3782 |
| 005 | [ipv6-template-funcs](specs/005-ipv6-template-funcs/) | Differentiate IPv4/IPv6 vApp/Sysprep template functions (V1alpha6) | In Progress | vmop-1152 |
| 006 | [tag-controller-for-affinity](specs/006-tag-controller-for-affinity/) | Tag CRD + Tag Controller for Affinity | In Progress | vmop-3882 |
| 007 | [vm-eviction-policy](specs/007-vm-eviction-policy/) | VM Eviction Compute Policies (`AutomaticVMEvictionPolicy`, `BestEffortRestartPolicy`) | Draft | vmop-4057, vmop-4058, vmop-4059 |
| 008 | [nic-unit-numbers](specs/008-nic-unit-numbers/) | NIC Unit Numbers | In Progress | vmop-3982 |
| 009 | [virtualmachinereplicaset](specs/009-virtualmachinereplicaset/) | `VirtualMachineReplicaSet` Functional Test Coverage (`tds.md`/`test-plan.md` in place of `spec.md`/`plan.md`) | In Progress | vmop-1701 |
| 010 | [veeam-e2e-backup-restore](specs/010-veeam-e2e-backup-restore/) | Use Veeam for Backup/Restore E2E Tests | In Progress | vmop-4013 |
| 011 | [snapshot-disk-list](specs/011-snapshot-disk-list/) | Expose Disk List in VirtualMachineSnapshot (CSI Backup API) | In Review | vmop-52730 |
| 012 | [lifecycle-hooks](specs/012-lifecycle-hooks/) | Blocking Lifecycle Hooks for `VirtualMachine` | Draft | vmop-3377 |
| 013 | [spq-webhook-watch](specs/013-spq-webhook-watch/) | Consolidate storage quota webhook CA propagation | Draft | vmop-4310 |
| 014 | [vmgroup-power-ordering](specs/014-vmgroup-power-ordering/) | VM Group Power-On and Power-Off Ordering (stateless staged release; `PowerOnDelay` and `PowerOffDelay` count from completion of the previous group) | Draft | vmop-4060 |
| 015 | [vmclass-v2](specs/015-vmclass-v2/) | Flex VM Classes (`VirtualMachineClass` v2) — range-based classes VMs edit within, `unlistedFieldPolicy`, zones, `externalID`, reserved profiles; replaces `VirtualMachineConfigPolicy`; [TDS](specs/015-vmclass-v2/tds.md) and [test plan](specs/015-vmclass-v2/test-plan.md); design in WIKI page 3118085463 | In Progress | vmop-4034, vmop-4038, vmop-4039, vmop-4040, vmop-4041, vmop-4201, vmop-4312 |
| 016 | [byo-network-interface](specs/016-byo-network-interface/) | Bring Your Own Network Interface CR | In Progress | vmop-2530 |
| 017 | [e2e-isolated-testbeds](specs/017-e2e-isolated-testbeds/) | E2E Support for Isolated Testbeds | In Progress | vmop-4430 |
| 018 | [vmim-infra-migration-status](specs/018-vmim-infra-migration-status/) | VirtualMachineInfraMigration Status on VirtualMachine, and VM and attached PVC encryption under a VolumeAttributesClass | Draft | vmop-3432 |
| 019 | [dhcp-overrides](specs/019-dhcp-overrides/) | CloudInit DHCP Route Overrides | Draft | TBD |
| 020 | [vac-spu-reporting](specs/020-vac-spu-reporting/) | VM VolumeAttributesClass Storage Usage Reporting (design in WIKI page 3144875461, step 2) | Draft | vmop-3432 |
| 021 | [enterprise-readiness](specs/021-enterprise-readiness/) | Enterprise Readiness (VCF 9.1.3): clear text secrets in logs, error messages, case sensitivity, ports and protocols, URL whitelist; design in WIKI page 3168713068 | In Progress | vmop-4541, vmop-4542, vmop-4543, vmop-4549, vmop-4550 |

### Finding the right spec

- Working on a feature? Match the affected CRD, controller, or package against the spec titles above and read that spec's `spec.md` and `plan.md` before writing code.
- Reviewing a PR? Check whether the changed files correspond to an in-progress spec. If so, verify the change is consistent with the spec's acceptance criteria and task list.
- Starting new work? If no spec exists yet and the change is non-trivial, create one under `specs/NNN-slug/` before writing code (see [sdd-standards.md](memory/sdd-standards.md)).
