# Promotion and snapshot backing semantics

## API contract

The requested [vSphere 8.0 programming-guide page](https://techdocs.broadcom.com/us/en/vmware-cis/vsphere/vsphere-sdks-tools/8-0/web-services-sdk-programming-guide/virtual-machine-management/linked-virtual-machines/promoting-a-virtual-machine-s-disk.html) returned HTTP 403 during investigation. The [official vSphere 8.0 API reference](https://dp-downloads.broadcom.com/api-content/apis/API_VMA_001/8.0/html/vim.VirtualMachine.html#promoteDisks) documents:

- With unlink enabled, shared backings are copied for the target VM.
- Consolidation applies only to backings that are neither shared nor associated with snapshots.
- Promotion of a powered-on VM requires that VM to have no snapshots. This is an operation precondition, not a prohibition on powered-on VMs having snapshots.

Consequently, promotion does not mean unconditional flattening of every snapshot boundary. Snapshot-associated backings may legitimately remain. Offline API capabilities are broader than the current VM Operator policy.

## Interpretation for inherited chains

For a deployed chain `base <- image delta <- clone delta`, the active disk has a non-nil parent regardless of depth. VM Operator already detects it as a promotion candidate if the disk is not in the target VM's snapshot layout. The ancestry alone does not establish that the target VM has a snapshot. The API, rather than a filename heuristic, handles copying shared ancestry and permitted consolidation.

This is conditional on the imported image actually retaining that chain. The presence of snapshots in a source VM does not prove that an OVF export/import preserves its snapshot tree. No such preservation assumption is made by the tests.

VM Operator currently excludes disks listed in its own snapshot layout from promotion and additionally blocks online promotion when the VM has a current snapshot. This fix preserves those restrictions. Supporting offline promotion of target-owned snapshot chains would require separate acceptance criteria and real-vSphere validation, including snapshot readability and revert behavior; removing the filters based solely on the API's capabilities would be premature.

## Validation limits

The simulator tests exercise a second ancestor for both FlatVer2 and SeSparse, verifying that promotion is requested and stale parent backings do not report completion. They do not prove ESXi file consolidation or preservation of a source snapshot. The E2E table exercises the registration race in all three promotion modes using a real linked-clone precondition. Its hardware run against the patched operator remains outstanding.

## Live vCenter experiment (2026-10-30)

Validated on vCenter 9.2.0, API version 9.1.2.0, using disposable VMs created with govc. A powered-off source VM had a 32 MB disk and two snapshots. Two linked clones were created from its second snapshot. PromoteDisks was invoked with unlink enabled through govmomi, because the installed govc did not expose that operation.

| Case | Before promotion | After promotion | Source snapshots |
| --- | --- | --- | --- |
| Online clone, no own snapshots | Three backing levels | One backing; VM powered on | Both names and managed-object IDs unchanged |
| Offline clone with its own snapshot | Four backing levels | Two backings; target snapshot name and managed-object ID unchanged | Both names and managed-object IDs unchanged |

The offline clone successfully reverted to its retained snapshot and powered on afterward. All three disposable VMs were destroyed, and an inventory query confirmed no experiment VMs remained.

This confirms that an inherited multi-level chain is promotable and that a target-owned snapshot can leave a legitimate parent backing after offline promotion. It supports retaining the distinction between linked-clone ancestry and the target VM's snapshot layout. These are API-level tests, not validation of the worktree's operator changes: the cluster's deployed operator image differed from the local worktree. The disks were empty; snapshot identity and API operation checks do not substitute for guest-data integrity tests or validation of an actual OVF import.
