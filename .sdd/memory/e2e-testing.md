# E2E Tests (`test/e2e`)

**Product + E2E together:** `.cursor/rules/e2e-sync-with-changes.mdc` (always on) — add, update, or delete E2E tests alongside related code changes.

**Canonical documentation:** `test/e2e/README.md` — prerequisites, architecture, env vars, labels, debugging, and writing patterns. Prefer updating that README when workflows change; keep this rule as a short pointer plus the commands used most often.

## Running tests

**Environment setup** (kubeconfig written to a unique file, exported as `KUBECONFIG` and `E2E_KUBECONFIG_PATH`, so concurrent local runs don't stomp on each other's kubeconfig, vars exported — see README for `testbedInfo.json` or a remote URL):

```bash
source ./hack/e2e/setup-testbed-env.sh <testbedInfo.json|URL> --e2e
```

**Makefile targets** (from repo root):

| Goal | Command |
|------|---------|
| Full E2E | `make test-e2e` |
| Smoke | `make e2e-smoke` |
| Core | `make e2e-core` |
| Extended | `make e2e-extended` |
| Backup/restore (Veeam) | `make e2e-backup-restore` (needs `VEEAM_SERVER` etc., see README) |

**Prebuilt vs compile:** `make test-e2e` auto-detects `./e2e-tests` vs `test-e2e-ginkgo`. Prebuilt binaries need `-e2e.*` and `--ginkgo.*` in **one** argv block (no `--` separator); splitting with `--` drops Ginkgo filters.
The prebuild binary is really intended to be used by the E2E Docker container to make it slim. You should really use the ginkgo cli locally.

**Common filters** (passed through Makefile — see README for full list):

```bash
make test-e2e TEST_FOCUS="PATTERN"
make test-e2e TEST_SKIP="a|b"
make test-e2e LABEL_FILTER="smoke && !encryption"
make test-e2e FLAKE_ATTEMPTS=3
E2E_NAMESPACE=my-ns make e2e-smoke
make test-e2e GINKGO_ARGS="-v --trace"
```

Config file: `test/e2e/vmservice/config/wcp.yaml`. Env vars such as `NETWORK`, `STORAGE_CLASS`, `E2E_NAMESPACE`, `TEST_FOCUS`, etc. are documented in the README table.

## Writing tests

- Follow layouts and examples under `test/e2e/vmservice/` (e.g. `vmservice/virtualmachine/`).
- Use Ginkgo `Label(...)` with the project’s label scheme (`smoke`, `core-functional`, `extended-functional`, feature labels — see README).
- **New tests and significant changes to existing E2E tests must include `"experimental"` in their `Label(...)` until validated on a real WCP cluster.** The `experimental` label excludes tests from all CI runs. Remove it once the test has been verified on hardware.
- Capability names: use the `CapabilityKey*` constants from `pkg/config/capabilities` (e.g. `capabilities.CapabilityKeyVMServiceClasslessVM`) — do not inline capability strings in spec files or redefine them in `test/e2e`. If a capability has no constant there, add it to `pkg/config/capabilities` first.
- Prefer helpers in `lib/vmoperator`, `manifestbuilders`, and `infrastructure/vsphere` rather than ad-hoc API calls.
- Async behavior: `Eventually` / `Consistently`, not sleeps — same spirit as controller tests; details and snippets are in the README.
- **Assertions:** use Gomega directly. When the actual value is an `err` variable, use `Expect(err).ToNot(HaveOccurred(), "operation context")`. When the actual value is a function call, use `Expect(f()).To(Succeed(), "operation context")`. Use Ginkgo's `Fail` when there is no error value, and mark assertion helpers with `GinkgoHelper()` so failures point at the caller.

### Structure and manifests

- **Avoid inline closures** (`func(...) { ... }` assigned to a variable) inside `Describe` / `Context` unless they are clearly the smallest way to express a one-off and would not read cleaner as a few lines at the call site or a **package-level** helper in the same test package. Prefer inlining the steps in `It` / `BeforeEach`, or extending **`manifestbuilders`** / **`createPvcsFromSpec`**-style helpers so PVC and VM shapes stay consistent with the rest of the suite.
- **PVCs**: Build volume claims with `createPvcsFromSpec` (or the same `manifestbuilders.PVC` fields it fills) and **`manifestbuilders.GetPersistentVolumeClaimYaml`** when you need a **standalone** PVC document (e.g. apply the PVC before the VM so admission can resolve the claim). It and `manifestbuilders.PersistentVolumeClaims` both build the claim with `manifestbuilders.PersistentVolumeClaim`, so YAML and typed claims stay identical.
- **VM Operator manifests are typed**: `manifestbuilders` builds VM Operator objects (and PVCs, Subnets, SubnetSets, ConfigMaps, Secrets, EncryptionClasses, SecurityPolicies, and ResourceQuotas) as real API types and renders them with `manifestbuilders.ToYAML`; there are no `.yaml.in` templates for them. Each `Get*Yaml` wrapper has a typed constructor (e.g. `PersistentVolumeClaim`) that emits the same API version. Add new fields to the constructor, not to a template, and keep emitting the version the wrapper already uses.
- **Ordinary VM fixtures**: Prefer direct `vmopv1.VirtualMachine` literals with `vmoperator.CreateVirtualMachine` over an intermediate `VirtualMachineYaml`. Preserve the existing API version when refactoring fixtures, using versioned API types where needed. Set bootstrap configuration (cloud-init, Sysprep) with typed API literals, not inline YAML. When a test needs a VM and its PVCs, build the VM with `VirtualMachineA5` and the claims with `PersistentVolumeClaims`, and create them separately; use `manifestbuilders.ToYAML` when a test needs YAML.
- **Apply path**: If `controller-runtime` `Create` on a PVC fails against CSI mutation webhooks (e.g. TLS timeout), use **`clusterProxy.ApplyWithArgs`** with the rendered YAML so the same path as `kubectl apply` is used.

When adding new categories, labels, or Makefile variables, **update `test/e2e/README.md`**.
