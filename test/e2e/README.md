# VM Operator E2E Test Framework

This directory contains the End-to-End (E2E) test framework for VM Operator, providing comprehensive testing capabilities.

## Overview

The E2E framework validates VM Operator functionality by:
- Creating and managing VirtualMachine resources in real Kubernetes clusters
- Interacting with actual vSphere infrastructure 
- Testing feature functionality across different networking topologies (VDS/NSX)
- Validating integration with WCP components and services

## Architecture

```
test/e2e/
├── vmservice/              # Main test suite for VM Service functionality
│   ├── config/            # Test configuration files (wcp.yaml)
│   ├── vmservice/         # Core VM lifecycle and feature tests
│   │   └── virtualmachine/ # VM-specific test scenarios
│   ├── vmserviceapp/      # Application deployment tests
│   ├── lib/               # Test libraries and helpers
│   ├── common/            # Shared test utilities
│   └── consts/            # Test constants and labels
├── framework/             # Core testing framework components
├── infrastructure/        # Infrastructure interaction (vSphere, WCP)
│   └── vsphere/          # vSphere-specific clients and utilities
├── manifestbuilders/      # Test manifest generation utilities
├── utils/                 # General test utilities
└── testutils/            # Additional testing utilities
```

## Quick Start

### Prerequisites

1. **Access to a WCP cluster** with VM Operator deployed
2. **vSphere environment** with proper permissions
3. **Kubeconfig** for the WCP supervisor cluster
4. **Go 1.26+** installed locally

### Configuration

1. **Set up the env** for your WCP cluster:
The following will export all the required environment variables
required for the test and download the kubeconfig from the Supervisor cluster.
The kubeconfig will be stored under a unique `~/.kube/<wcpIp>.kubeconfig.<random>`
file (exported as both `KUBECONFIG` and, with `--e2e`, `E2E_KUBECONFIG_PATH`,
which the E2E test reads from). The unique filename means concurrent local
runs (e.g. against two testbeds, or two runs against the same testbed in
separate terminals) won't stomp on each other's kubeconfig.

```bash
source ./hack/e2e/setup-testbed-env.sh <testbedInfo.json> --e2e
```

2. **Running Tests**

#### All E2E Tests
```bash
make test-e2e
```

Use `make test-e2e` (auto-detects), `make test-e2e-prebuilt`, or `make test-e2e-ginkgo`. The first uses `./e2e-tests` at the repo root when present (e.g. slim E2E image). Override the binary path with `E2E_PREBUILT_BINARY=/path/to/binary`.

#### Test Categories

**Smoke Tests** (quick validation):
```bash
make e2e-smoke
```

**Core Functional Tests** (comprehensive functionality):
```bash
make e2e-core
```

**Extended Functional Tests** (advanced features):
```bash
make e2e-extended
```

**Backup/Restore Tests** (real backups and restores with Veeam Backup & Replication; needs a Veeam server that can reach the testbed's vCenter on port 443 and its ESXi hosts on port 902, directly or, on an isolated testbed, through the relay described below):
```bash
VEEAM_SERVER=<vbr-host> VEEAM_USERNAME=<user> VEEAM_PASSWORD=<password> \
  make e2e-backup-restore
```

The tests are skipped only when `VEEAM_SERVER` is unset. When it is set, a server that cannot be reached, speaks no supported REST API version, or rejects the credentials fails the tests, so a misconfigured suite is visible instead of passing silently. The Veeam client never uses `HTTP_PROXY`/`HTTPS_PROXY`, which `setup-testbed-env.sh` points at the testbed gateway.

Before the first test, the suite registers the testbed vCenter with Veeam by its PNID, using the vCenter administrator credentials, unless Veeam already manages it. With the relay (below), when `VCSA_IP` holds an address rather than a name (as `setup-testbed-env.sh` sets it), the PNID is read from the vCenter `VirtualCenter.FQDN` setting instead, because an isolated vCenter's certificate only names its PNID ("Remote certificate name mismatch"). After the last test it removes the registration and its credentials again, but only if it added them; an existing registration is never changed, except as described for isolated testbeds below. A failed registration fails the tests.

##### Backup/restore on isolated testbeds (Veeam relay)

On an [isolated testbed](#isolated-testbeds-hacke2eisolatedsh), Veeam cannot reach the vCenter or the ESXi hosts: they sit on the private network behind the jumphost, the vCenter PNID (a `*.nimbus.internal` name) only resolves inside the testbed, and the jumphost's Nimbus port mappings neither cover ESXi port 902 (NBD disk transfer) nor keep the PNID, which Veeam's certificate check requires. The suite therefore relays the testbed to the Veeam host through the E2E runner, which reaches the testbed through the jumphost tunnel. The relay is on when the tunnel is up (`E2E_ISOLATED_STATE_DIR` is set), or as `VEEAM_RELAY` says.

Before the first test the suite logs in to the Veeam host over SSH and, as an administrator:

1. Takes the relay lease: a lock file (`%ProgramData%\vmop-e2e\veeam-relay.lock`) that names the holding run and carries a timestamp the run refreshes while its relay is up. Isolated testbeds reuse addresses and PNIDs, so only one relay can be up at a time. A run takes the lease when it is free, under an exclusive open of the file, or reclaims it once its timestamp has gone stale (5 minutes without a refresh), so a run that died frees the lease once it stops refreshing, with no cleanup of its own and without sshd having to notice the dropped connection. Another run waits for up to `wait-veeam-relay-lock` (1 hour) and names the run holding it. The wait counts against `GINKGO_TIMEOUT` (2 hours by default), so raise both if more than one isolated pipeline at a time is expected.
2. Removes whatever an earlier relay left behind, adds the vCenter and ESXi addresses as `/32` addresses on a dedicated loopback adapter, adds hosts-file entries for the PNID (and for ESXi hosts vCenter knows by name), and forwards the vCenter and every ESXi host on 902 with Windows port proxy to SSH remote forwards. The runner dials the real address through the jumphost tunnel, so Veeam talks to the testbed by its real names and addresses. The vCenter is offered on port `10443`, not 443, and registered with that port: on Veeam Backup & Replication 13 the Veeam Reverse Proxy Service, the server's gateway for consoles, sign-in, and Enterprise Manager, holds 443 exclusively on every address of the Veeam host. ESXi 443 is not relayed, since Veeam does not use it for hosts it manages through vCenter.
3. Removes a vCenter registration the suite added in an earlier run for the same PNID, and that run's `vmop-e2e-*` jobs and backups: with the lease held, it belongs to a run that died or lost its lease, and it points at a vCenter that is gone. If Veeam is still running a backup or restore for that run, removing it may fail, and this run's setup fails with it; closing that gap is task T030.

Setting the relay up and removing it each act only while the lock file still names this run, re-checked on the Veeam host, so a run that lost the lease while paused changes nothing. The run also confirms the lease on the Veeam host before each Veeam request that changes something, and stops for good once another run holds it, or once the Veeam host has not confirmed the lease for 4.5 minutes: its remaining Veeam steps fail at once. While its lease is still trusted, it still deletes the Veeam objects it created: with no new check for 2.5 minutes after the last confirmation, so that a delete reaches Veeam before another run could take the lease, which covers a dropped SSH connection, and after a new check later; once the lease is lost, it leaves them to the run that holds it, which removes them if its vCenter has the same PNID. After the last test the relay removes everything it added and releases the lease. Backup data flows Veeam host → runner → jumphost → ESXi, so backups and restores are slower than on a routed testbed. From a laptop on VPN a restore of the suite's VM moved about 0.5 MB/s and took about 30 minutes: set `VEEAM_SESSION_TIMEOUT` (for example `60m`), and keep the laptop from sleeping (`caffeinate -i make …`), since sleep drops the relay's SSH connection. A dropped SSH connection to the Veeam host is not re-established; the remaining Veeam operations fail, except the deletes of the run's own objects described above.

One-time setup of the Veeam host (as an administrator):

```powershell
# OpenSSH server.
Add-WindowsCapability -Online -Name OpenSSH.Server~~~~0.0.1.0
Set-Service sshd -StartupType Automatic; Start-Service sshd
# ClientAliveInterval is no longer required for relay-lease recovery: a
# dead run's lease is reclaimed once its timestamp goes stale. Keeping
# "ClientAliveInterval 60" and "ClientAliveCountMax 3" in
# C:\ProgramData\ssh\sshd_config (then Restart-Service sshd) still drops a
# dead runner's SSH session promptly, which is good hygiene.

# A dedicated loopback adapter named vmop-e2e-loopback, e.g. with devcon:
#   devcon install %windir%\inf\netloop.inf *msloop
# then rename the new "Microsoft KM-TEST Loopback Adapter":
Rename-NetAdapter -InterfaceDescription 'Microsoft KM-TEST Loopback*' `
  -NewName vmop-e2e-loopback
Set-DnsClient -InterfaceAlias vmop-e2e-loopback `
  -RegisterThisConnectionsAddress $false

# Windows port proxy needs the IP Helper service.
Set-Service iphlpsvc -StartupType Automatic; Start-Service iphlpsvc
```

Do not move the Veeam Reverse Proxy Service off 443 to make room: consoles and other Veeam components connect through it. The relay removes every `/32` address on that adapter, so do not use it for anything else. Port `10443` must be free on the Veeam host. Inbound SSH (`22`) must be reachable from the runners, like the REST API (`9419`). The jobs let Veeam pick the backup proxy, and only the Veeam host itself can reach a relayed testbed, so the built-in VMware backup proxy on the Veeam host must be its only VMware backup proxy.

#### Focused Test Execution

**Run specific test patterns**:
```bash
make test-e2e TEST_FOCUS="VM-HARDWARE"
```

#### Flex VM Classes

The `flex-vm-classes` label selects every Flex VM Classes spec (`vmservice/vmservice/flexvmclasses/`, `Context("FLEX-VM-CLASSES")`; spec `.sdd/specs/015-vmclass-v2/`). The specs are `experimental`, so select them explicitly:

```bash
make test-e2e LABEL_FILTER="flex-vm-classes && experimental"
```

Each spec pairs new behavior with coverage of the existing behavior it must not break: classes created through the VI admin API, the v1alpha5 API, older API writers, and objects created before an operator upgrade. New Flex VM Classes stories should add their specs to this package and keep that pairing. Specs for classes with min/max ranges are added with the v2 class API (T912, vmop-4327), because no supported path authors range classes before it.

**Exercise a real operator upgrade**: the staged upgrade specs (`UpgradeSpec`) create legacy fixtures against the old operator, then verify them against the candidate operator. Run the prepare phase against the old operator, upgrade that same testbed with the external deployment runner, then run verify against the candidate operator. Both invocations must use the same existing supervisor namespace and unique run ID. Each fixture is a legacy class created through the VI admin API (a best-effort class and a guaranteed class with CPU and memory reservations; later stories add cases) with a powered-on v1alpha5 VM. The prepare phase stores the fixture identities, the VMs' vCenter MOIDs and their realized hardware and allocations in a ConfigMap in that namespace, and intentionally leaves the VMs and classes running. The verify phase removes the fixtures only after every check succeeds, and retains them on failure for diagnosis. The specs do not perform the operator upgrade themselves. The runner must prepare that namespace's configured storage class and content library association, with the configured Photon image fully downloaded. Staged upgrade setup uses baseline-compatible APIs and skips the common warmup VMs; it neither creates nor deletes the persistent namespace.

```bash
E2E_NAMESPACE=<existing-namespace> FLEX_UPGRADE_RUN_ID=<unique-dns-label> FLEX_UPGRADE_PHASE=prepare \
  make test-e2e TEST_FOCUS="prepares legacy Flex VM Classes fixtures for an operator upgrade" LABEL_FILTER="flex-vm-classes && experimental"

# Upgrade the operator on the same testbed here.

E2E_NAMESPACE=<existing-namespace> FLEX_UPGRADE_RUN_ID=<same-unique-dns-label> FLEX_UPGRADE_PHASE=verify \
  make test-e2e TEST_FOCUS="verifies legacy Flex VM Classes fixtures after an operator upgrade" LABEL_FILTER="flex-vm-classes && experimental"
```

The run ID must be a DNS label no longer than 31 characters. The prepare invocation uses v1alpha5 VM creation and VMClass API reads, along with the baseline-compatible VI admin class provisioning path. For every case, verify checks that the class UID is unchanged, the converted v1alpha6 `spec.resources`, that the v1alpha5 view still returns the original legacy fields, that the existing VM's UID, MOID, power state, hardware and allocations are unchanged, that a new v1alpha6 VM from the class realizes the same values, and that an edit through the VI admin API after the upgrade (as a not-yet-upgraded vCenter would make) is reflected in the v1alpha6 view. The device case (`dv`) is API-only: it creates no VM, because its devices need GPU or passthrough hardware the testbed doesn't have, and checks that the legacy vGPU and DirectPath I/O lists convert to named default items and still read back unchanged through v1alpha5. When the staged upgrade phase variable is set, the other Flex VM Classes specs skip themselves.

The `cp` case also covers CPU and memory presets. The VI admin API creates a class whose `configSpec` has two cores per socket and explicit disabled CPU hot-add, CPU hot-remove and memory hot-add. Prepare checks the realized values on the powered-on VM. The baseline stores the class at v1alpha6 without typed policies, so verify first checks that a plain read after the upgrade still shows the raw keys and no typed policies, that the existing VM's configuration is unchanged, and that a new v1alpha6 VM from the class realizes the presets in vSphere through the provider. After the VI admin edit, which is an older-API write and converts the class, verify checks that each preset is in exactly one place with its original value, either a typed policy (promoted when the edit changes anything else in the `configSpec`) or the raw `configSpec` key (restored as stored when it does not), never both and never neither. The case avoids host-specific CPU feature prerequisites; broader boolean combinations, conversion edge cases and powered-on update restrictions are covered by unit and integration tests. The scenario compiles but has not been executed on a Supervisor.

Precompiled `./e2e-tests`: pass `-e2e.*` and `--ginkgo.*` in one contiguous argument list (as `make test-e2e-prebuilt` does). Do **not** put `--` between them; otherwise `--ginkgo.focus`, `--ginkgo.label-filter`, etc. are ignored and nearly all specs still run.

**Skip specific tests**:
```bash
make test-e2e TEST_SKIP="encryption|snapshot"
```

**Label-based filtering**:
```bash
make test-e2e LABEL_FILTER="networking && !encryption"
```

**Flake retry**:
```bash
make test-e2e FLAKE_ATTEMPTS=3
```

**Use specific namespace**:
```bash
E2E_NAMESPACE=my-test-ns make e2e-smoke
```

**Combine multiple options**:
```bash
E2E_NAMESPACE=debug-ns TEST_FOCUS="VM-HARDWARE" FLAKE_ATTEMPTS=2 make e2e-core
```

## Test Categories and Labels

Tests are organized using Ginkgo labels for easy filtering:

### Core Labels
- `smoke` - Quick validation tests
- `core-functional` - Core feature tests
- `extended-functional` - Advanced feature tests
- `experimental` - Excluded from all CI targets; requires infrastructure unavailable in the standard `vds_standard_medium` testbed (e.g. encryption-capable storage)
- `backup-restore` - Backup/restore tests that need an external backup server. Run only by `make e2e-backup-restore` (and the matching CI suite); excluded from the smoke, core, and extended targets. While these tests also carry `experimental`, the `backup-restore` filter still selects them so they can be validated in their own suite.
- `veeam` - The `backup-restore` tests that use Veeam Backup & Replication. They run in order and share one Veeam connection and vCenter registration.
- `flex-vm-classes` - The Flex VM Classes specs. Each new-behavior check is paired with an existing-behavior (regression) check. Run them with `make test-e2e LABEL_FILTER="flex-vm-classes && experimental"`.
- `boot-disk-capacity` - The tests for `spec.advanced.bootDiskCapacity`. Run them with `make test-e2e LABEL_FILTER="boot-disk-capacity"`.
- `flex-vm-classes` - The Flex VM Classes specs. Each new-behavior check is paired with an existing-behavior (regression) check. Run them with `make test-e2e LABEL_FILTER="flex-vm-classes && experimental"`.

## Configuration

### Main Configuration File

The primary configuration is in `vmservice/config/wcp.yaml`:

### Environment Variables

| Variable | Description | Default | Makefile Support |
|----------|-------------|---------|------------------|
| `NETWORK` | Networking topology (vds/nsx) | `vds` | ❌ |
| `STORAGE_CLASS` | Storage class for VMs | `wcpglobal-storage-profile` | ❌ |
| `E2E_KUBECONFIG_PATH` | Supervisor kubeconfig path (set by `setup-testbed-env.sh --e2e`; a unique file per invocation avoids concurrent local runs stomping on each other) | `~/.kube/wcp-config` | ❌ |
| `E2E_NAMESPACE` | Fixed namespace for tests | Random namespace | ✅ |
| `TEST_FOCUS` | Ginkgo focus pattern | All tests | ✅ |
| `TEST_SKIP` | Ginkgo skip pattern | No skips | ✅ |
| `LABEL_FILTER` | Ginkgo label filter | No filter | ✅ |
| `FLAKE_ATTEMPTS` | Retry count for flaky tests | No retries | ✅ |
| `VEEAM_SERVER` | Veeam B&R REST API: `host`, `host:port`, or `https://host:port` (port defaults to `9419`) | Unset (backup/restore tests skip) | ❌ |
| `VEEAM_USERNAME` / `VEEAM_PASSWORD` | Veeam B&R credentials | Unset | ❌ |
| `VEEAM_REPOSITORY` | Name of the backup repository the tests' jobs write to | First repository | ❌ |
| `E2E_RUN_ID` | ID folded into the names of Veeam jobs (`vmop-e2e-<run-id>-<vm>`) so runs sharing a server don't collide | Random | ❌ |
| `VEEAM_SESSION_TIMEOUT` | How long one Veeam backup or restore may run (Go duration) | `20m` | ❌ |
| `VEEAM_RELAY` | `auto`, `true`, or `false`: relay an isolated testbed to the Veeam host (see "Backup/restore on isolated testbeds") | `auto` (on when the jumphost tunnel is up) | ❌ |
| `VEEAM_SSH_ADDRESS` | SSH server of the Veeam host for the relay: `host` or `host:port` | `VEEAM_SERVER`'s host, port `22` | ❌ |
| `VEEAM_SSH_USERNAME` / `VEEAM_SSH_PASSWORD` | Administrator of the Veeam host for the relay | `VEEAM_USERNAME` / `VEEAM_PASSWORD` | ❌ |
| `VEEAM_LOOPBACK_ADAPTER` | Dedicated loopback adapter on the Veeam host for the relay | `vmop-e2e-loopback` | ❌ |
| `FLEX_UPGRADE_PHASE` | `prepare` creates the legacy Flex VM Classes fixtures; `verify` checks them after the external operator upgrade | Unset | ❌ |
| `FLEX_UPGRADE_RUN_ID` | Unique DNS label used for fixture names and the cross-run checkpoint; must be identical in both phases | Unset | ❌ |

#### Namespace Management

The `E2E_NAMESPACE` variable controls which Kubernetes namespace the tests use. It's automatically passed through all Makefile targets to the test configuration.

**Default behavior** (random namespace):
```bash
make e2e-smoke  # Creates random namespace like "vmservice-e2e-abc123"
```

**Fixed namespace** (reuse existing namespace):
```bash
make e2e-smoke E2E_NAMESPACE=my-test-ns  # Uses "my-test-ns" namespace
```

**Benefits of fixed namespace**:
- Faster test execution (no namespace creation/deletion)
- Easier debugging 
- Shared test environment setup
- Consistent test isolation

## Writing New Tests

### Test Structure

Follow the established patterns in `vmservice/vmservice/virtualmachine/`:

```go
var _ = Describe("My Feature", Label("my-feature"), func() {
    var (
        ctx          context.Context
        vm           *vmopv1.VirtualMachine
        vmKey        types.NamespacedName
    )

    BeforeEach(func() {
        // Setup test environment
        vm = &vmopv1.VirtualMachine{
            ObjectMeta: metav1.ObjectMeta{
                Name:      "test-vm",
                Namespace: namespace,
            },
            Spec: vmopv1.VirtualMachineSpec{
                // VM specification
            },
        }
    })

    When("feature is enabled", func() {
        It("should work correctly", func() {
            // Test implementation
            vmoperator.CreateVirtualMachine(ctx, config, clusterProxy, vm, input.SkipCleanup)
            
            Eventually(func(g Gomega) {
                g.Expect(client.Get(ctx, vmKey, vm)).To(Succeed())
                g.Expect(vm.Status.Phase).To(Equal(vmopv1.Created))
            }).Should(Succeed())
        })
    })
})
```

### Best Practices

1. **Use descriptive test names** that explain the scenario
2. **Apply appropriate labels** for filtering
3. **Use Eventually/Consistently** for async operations
4. **Register cleanup when creating resources** with `DeferCleanup` helpers
5. **Test both positive and negative cases**
6. **Use manifest builders** for complex objects
7. **Validate status conditions** and events

### Helper Libraries

#### Capability checks (`vmservice/skipper`)

Suite setup snapshots capabilities in `config.SupervisorCapabilities`; treat the map as read-only. Use `SkipUnlessSupervisorCapabilityEnabled(config.SupervisorCapabilities, capabilityName)` before expensive setup in `BeforeEach`. Capability changes take effect on the next suite run.

#### VM Operations (`lib/vmoperator`)

Prefer a direct `vmopv1.VirtualMachine` literal for ordinary VM fixtures. Use `CreateVirtualMachine` to create it and immediately register failure diagnostics and deferred cleanup. Pass the same cluster proxy used by the test's kubectl operations: its client loads that proxy's kubeconfig and current context, without overriding the Kubernetes user. When refactoring an existing fixture, preserve its API version using the corresponding versioned Go type.

When a VM hardware spec (`vmservice/virtualmachine/vm_hardware.go`, including "Adding/Deleting controllers") fails, its VM cleanup also saves a `vm-support` bundle for the VM, before the VM is deleted (or kept, with `SkipCleanup`). Other specs do not collect bundles; add `vmoperator.CollectVMSupportBundle` to a spec's dumps to opt in. The bundle comes from the ESX host that currently runs the VM, via `https://<host>/cgi-bin/vm-support.cgi`, and includes the VM's `vmware.log`. It is written to `<e2e.artifactFolder>/vm-hardware/vm-support-bundles/<namespace>-<vm>-<timestamp>.tgz`. Authentication is a vCenter-issued service ticket, falling back to `ESX_USER`/`ESX_PWD` when set. Requests honor `HTTPS_PROXY`, so isolated testbeds work through the gateway. Collection is best effort: a failure is logged and never changes the spec result or skips cleanup.

```go
vm := &vmopv1.VirtualMachine{
    ObjectMeta: metav1.ObjectMeta{
        Name:      "test-vm",
        Namespace: namespace,
    },
    Spec: vmopv1.VirtualMachineSpec{
        ClassName:    "best-effort-small",
        ImageName:    imageName,
        StorageClass: storageClassName,
        PowerState:   vmopv1.VirtualMachinePowerStateOn,
    },
}
vmoperator.CreateVirtualMachine(ctx, config, clusterProxy, vm, input.SkipCleanup)
vmoperator.WaitForVirtualMachineCreation(ctx, config, clusterProxy.GetClient(), vm.Namespace, vm.Name)
```

Use `PowerOnVirtualMachineAndWait`, `PowerOffVirtualMachineAndWait`, and `SuspendVirtualMachineAndWait` to change an existing VM's power state and wait for its status:

```go
vmoperator.PowerOffVirtualMachineAndWait(ctx, config, client, namespace, vmName)
vmoperator.PowerOnVirtualMachineAndWait(ctx, config, client, namespace, vmName)
vmoperator.SuspendVirtualMachineAndWait(
    ctx, config, client, namespace, vmName,
    vmopv1.VirtualMachinePowerOpModeHard,
)
```

`SuspendVirtualMachineAndWait` patches the suspend mode and desired power state together. `UpdateVirtualMachinePowerStateAndWait` accepts a `vmopv1.VirtualMachinePowerState` when only the power state needs to change. Power-state update helpers use the retrying patch helper described below. For other spec or metadata changes, `PatchVirtualMachine(ctx, client, namespace, vmName, func(vm *vmopv1.VirtualMachine) error)` fetches the existing VM and applies the callback's changes as a plain merge patch. Append `ctrlclient.MergeFromWithOptimisticLock{}` after the callback to opt into optimistic locking. It returns errors, including NotFound and conflicts, without ever creating a VM.

Use `PatchVirtualMachineWithRetry` when the patch has to survive contention. It re-fetches the latest VM and re-applies the callback while the patch fails with a conflict -- only produced when you pass `ctrlclient.MergeFromWithOptimisticLock{}`. Anything else, e.g. a webhook rejection or NotFound, fails fast without retrying, and conflict retries are bounded by a short backoff so a spec's wait intervals still cover real convergence. Brief API-server blips and momentarily unreachable webhooks need no handling here: every e2e client is wrapped by the retrying controller-runtime client (`framework.NewRetryableClient`), which already re-issues calls that fail with a transient connectivity error, so this helper leaves that class of error to it instead of nesting a second retry budget on top of it. The callback may run more than once against freshly fetched VMs, so it must be idempotent: an append-style mutation should first check whether the entry is already present. Pass `MergeFromWithOptimisticLock{}` when the mutation replaces a whole map or list that controllers also write -- `metadata.annotations`/`metadata.labels`, finalizers, `spec.network.interfaces`, or a wholesale `spec.advanced` assignment -- since a merge patch replaces those containers and a concurrent controller write would be lost without the precondition; skip it for scalar spec fields, where the precondition cannot prevent a lost update and only manufactures conflicts against the status churn of a reconciling VM. The power-state helpers (`UpdateVirtualMachinePowerState` and `SuspendVirtualMachineAndWait`) use this variant.

#### Manifest Builders (`manifestbuilders`)

Avoid introducing `VirtualMachineYaml` just to rename API fields, and set bootstrap configuration with typed API literals rather than inline YAML. The typed `VirtualMachineA5` constructor builds only the VM; build its PVCs with `PersistentVolumeClaims` and create them separately. Use `manifestbuilders.ToYAML` when a test specifically needs a YAML document, such as a kubectl validation test.

#### Infrastructure Access (`infrastructure/vsphere`)
Use `vcenter.NewVimClientFromKubeconfigWithLogout` from spec bodies and `BeforeEach`/`BeforeAll` blocks. It registers a `DeferCleanup` that logs the session out, so do not add a logout yourself. Use the plain `NewVimClientFromKubeconfig` only where the caller manages the session lifetime, such as suite setup.

```go
vcClient := vcenter.NewVimClientFromKubeconfigWithLogout(ctx, kubeconfigPath)
```

### Debug Mode

**Enable verbose output**:
```bash
make test-e2e GINKGO_ARGS="-v --trace"
```

**Test-specific debugging**:
```go
By("Debug checkpoint: VM creation")
framework.Logf("VM status: %+v", vm.Status)
```

### Isolated testbeds (`hack/e2e/isolated.sh`)

On an isolated Nimbus testbed the vCenter, Supervisor, and ESXi hosts sit on a private network that is only reachable through a single perimeter jumphost. The runner needs no privileged routing, `sshuttle`, or `CAP_NET_ADMIN`, and works as an arbitrary unprivileged UID. `setup-testbed-env.sh` treats a testbed as isolated when either signal is present, in a direct `testbedInfo.json` or a UTS `deliverable_blob`: the network list holds a jumphost entry (a `network[]` entry with a `gateway` and `username`), or an isolated network prefix is declared (`isolatedNetworkOptions.networkPrefix`, top-level or under `testbed_spec`, or the management network's `network_prefix`) and the vCenter address lies inside it. The prefix may be one to three octets (`172.21`, `172.21.1`) or a CIDR (`172.21.1.0/24`). An `isolatedNetworkOptions` block alone is not enough, since Nimbus emits it on ordinary testbeds too. Before the first vCenter call, setup:

1. Discovers the jumphost from that `network[]` entry. This is distinct from the in-testbed external gateway VM that fronts guest workloads.
2. Opens one authenticated SSH ControlMaster to the jumphost that also serves a SOCKS5 listener on a free local port. A background supervisor relaunches the master (same socket and port) if the connection drops and then re-adds the recorded port forwards, so the exported environment stays valid. A forward whose local port was taken in the meantime is logged and skipped instead of taking the tunnel down. In-flight connections are lost across a reconnect, a silently dead link is noticed after about 45 seconds (`ServerAliveInterval`), and the supervisor gives up after 5 consecutive connection attempts that each lasted under a minute (bad password, unreachable jumphost); the failure is visible in `supervisor.log` in the state directory.
3. Exports `ALL_PROXY=socks5h://127.0.0.1:<port>` (used by the Go SSH dialer, `curl`, and `govc`) and `E2E_SSH_CONFIG`, an ssh_config that multiplexes `ssh`/`scp` to private hosts over the master (`ProxyCommand ssh -W`). `NO_PROXY` exempts `localhost`, `.broadcom.net`, `.vmware.com`, and the hosts of `TEST_CALLBACK_URL`, `TESTBED_DATA_URL`, and a URL testbed source, which the runner reaches directly.
4. Discovers the external gateway VM on the isolated management network and exports its identity as `GATEWAY_IP`/`GATEWAY_VM_*`. Until step 5 succeeds, `HTTP(S)_PROXY` are the SOCKS tunnel; the gateway's own address is never used as the proxy address.
5. After Squid is installed on the external gateway, forwards a local port on the master to it and points `HTTP(S)_PROXY` at `http://127.0.0.1:<port>`. This is needed because `kubectl exec`/`attach`/`port-forward` reject a `socks5h://` proxy over both WebSocket and SPDY ("unknown scheme" / "proxy URL scheme not supported"), while an HTTP CONNECT proxy carries them. If the forward cannot be verified, setup warns that streaming will not work and leaves `HTTP(S)_PROXY` on SOCKS (REST still works).

The tunnel lives in a per-run `/tmp/e2e-iso.*` directory and on a dynamic port, and no files outside that directory (no `~/.ssh/config`) are written, so concurrent runs do not interfere. `run-e2e.sh` keeps the tunnel up through support-bundle collection and the result callback. In the pipeline (`TEST_CALLBACK_URL` set) it then stops the tunnel, also on interrupt. For local runs the tunnel is left up so several `make e2e-*` targets can share it; set `E2E_STOP_TUNNEL=true` to stop it after a run, or stop it by hand with `E2E_ISOLATED_STATE_DIR=/tmp/e2e-iso.XXXXXX ./hack/e2e/isolated.sh stop`. A failed setup stops the tunnel it opened (after reporting the failure callback), but never one left by an earlier setup. Stopping a tunnel also unsets the variables it exported (`E2E_ISOLATED_STATE_DIR`, `E2E_SSH_CONFIG`, `E2E_MGMT_*`, and the proxy variables). Running setup again in the same shell replaces the earlier isolated state: once the new testbed has loaded, the old tunnel is stopped and its variables are cleared, so a later non-isolated testbed does not inherit them. `E2E_ISOLATED` and `E2E_JUMPHOST_*` are only ever read, never exported by setup.

`run-e2e.sh` does not stop at an interrupt: Ctrl-C reaches Ginkgo, which shuts down gracefully, and the script then still collects the support bundle and sends the result callback before exiting with status 130 (143 for `SIGTERM`).

Required connectivity failures (jumphost login, tunnel to vCenter) stop setup with a message. Ordinary testbeds are unaffected.

| Variable | Purpose |
|----------|---------|
| `E2E_ISOLATED` | `true`/`false` forces isolated mode on or off instead of auto-detecting it |
| `E2E_STOP_TUNNEL` | `true` stops the tunnel when `run-e2e.sh` exits (default on when `TEST_CALLBACK_URL` is set) |
| `E2E_JUMPHOST_IP`, `E2E_JUMPHOST_USERNAME`, `E2E_JUMPHOST_PASSWORD` | Override the jumphost found in the testbed JSON |

### Jenkins Files Mirror

The Jenkins spec downloads `jenkins_2.580.1_all.deb` inside the guest VM. The download is checked against a pinned SHA-256 before it is installed. Setting `E2E_FILES_MIRROR_URL` to a files mirror base URL makes the guest try `$E2E_FILES_MIRROR_URL/jenkins/` first, accepting its self-signed certificate. A value that is not an absolute `http` or `https` URL fails the spec. Unset uses the public Jenkins sites only.

| Variable | Purpose | Default |
|----------|---------|---------|
| `E2E_FILES_MIRROR_URL` | Base URL of a files mirror serving `jenkins/jenkins_2.580.1_all.deb` | Unset (public sites only) |

### Encryption Key Provider Setup (`hack/e2e/kms.sh`)

`setup-testbed-env.sh --e2e` runs `hack/e2e/kms.sh` to register the `gce2e-native` and `gce2e-standard` key providers in vCenter. `gce2e-standard` needs an external PyKMIP server: the testbed's dedicated PyKMIP server if there is one, otherwise the gateway VM. `kms.sh install` configures both providers; `kms.sh setup` configures only `gce2e-native`, and is used when no PyKMIP server can be set up.

If the last attempt fails, `kms.sh` exits non-zero and `setup-testbed-env.sh` fails too and therefore stops before any test runs, including the tests that do not use encryption. The provider is left registered so that it can be inspected.

Parameters:

| Variable | Description | Default |
|----------|-------------|---------|
| `KMS_MAX_ATTEMPTS` | Total number of deployment attempts | `4` |
| `KMS_GREEN_TIMEOUT` | Seconds to wait for `gce2e-standard` to become green after each attempt | `120` |
| `KMS_RETRY_DELAY` | Seconds to wait after the first failed attempt before the next one. The wait doubles after each further failure, so the default of four attempts waits 30s, 60s, and then 120s | `30` |
| `SSH_CONNECT_TIMEOUT` | Seconds to wait for each SSH connection to the PyKMIP host or gateway VM | `30` |
| `PIP_INDEX_URL` | Full index URL, including the scheme | Unset (public PyPI) |

## Development Workflow

1. **Write tests** following established patterns
2. **Add appropriate labels** for categorization
3. **Test locally** with `make test-e2e TEST_FOCUS="MyFeature"`
4. **Clean up artifacts** with `make clean` before Docker builds
5. **Update documentation** for new test categories

### Cleanup and Optimization

**Remove build artifacts** before Docker operations:
```bash
make clean  # Removes *.test binaries, coverage files, and build artifacts
```

## Integration Points

- **VM Operator Controllers** - Tests controller reconciliation
- **vSphere APIs** - Validates infrastructure integration  
- **WCP Services** - Tests platform service interactions
- **Kubernetes APIs** - Validates CRD and webhook behavior
- **Feature Gates** - Tests feature flag functionality

This E2E framework ensures VM Operator reliability across diverse environments and use cases, providing confidence in production deployments.
