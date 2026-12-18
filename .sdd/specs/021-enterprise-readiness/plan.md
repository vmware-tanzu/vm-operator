# Implementation Plan: Enterprise Readiness (VCF 9.1.3)

- **Spec**: [`spec.md`](./spec.md)
- **Epic**: vmop-4541, vmop-4542, vmop-4543, vmop-4549, vmop-4550
- **Date**: 2026-12-15

## Summary

Deliver the five VCF 9.1.3 enterprise readiness initiatives for VM Operator, one phase per initiative. The clear text secrets phase is first because the audit is done and the first fix is implemented; the other phases begin with an analysis task whose findings feed the wiki page and the follow-up fixes.

## Technical context

- **Go version**: as in the root `go.mod`.
- **API version(s) touched**: none. No CRD, field, condition, or webhook change.
- **Modules touched**: root module only (`pkg/util`, `pkg/util/vsphere/task`, `pkg/util/vsphere/client`, `pkg/providers/vsphere/...`, `pkg/vmconfig/...`, two controllers for message text (`controllers/virtualmachinegroup`, `controllers/virtualmachinewebconsolerequest`), two controllers that store the disk UUID in lower case (`controllers/virtualmachine/volume`, `controllers/virtualmachine/volumebatch`), and one validator error message in `webhooks/unifiedstoragequota/validation`). `internal` below is `pkg/providers/vsphere/internal`.
- **New dependencies**: none.

## Constitution check

| Rule | Status | Notes |
|------|--------|-------|
| API compatibility | OK | No API change. |
| Thin controllers | OK | Controller changes are limited to message text in the VirtualMachineGroup and WebConsoleRequest controllers and lower-casing `diskUUID` in the volume and volumebatch controllers; the rest of the logic is in `pkg/`, plus one webhook error message. |
| Provider abstraction | OK | No controller reaches vSphere directly. |
| Testing: one test file per package, labels | OK | New specs go in the existing `_test.go` files with the existing labels. |
| E2E sync | OK, pending confirmation | Redaction is visible only in operator logs. The filled-in condition and event messages are visible on a Supervisor, but the existing E2E specs assert only condition status and reasons, which are unchanged. The case-insensitive disk UUID comparisons cannot be exercised on a Supervisor without a case difference between CNS and vCenter, so they have unit coverage only. |
| Import aliases and grouping | OK | Verified by `make lint-go` before merge. |
| No internal URLs or ticket prefixes | OK | `vmop-NNN` and `WIKI page` only. |

## Project structure

Clear text secrets phase:

```
pkg/util/configspec.go                          # SanitizeConfigSpec; SafeConfigSpecToString redacts
pkg/providers/vsphere/internal/sanitize.go      # SanitizeCustomizationSpec, Redacted
pkg/providers/vsphere/internal/log.go           # LogSanitized
pkg/providers/vsphere/vmlifecycle/bootstrap.go  # bootstrap logs use LogSanitized
pkg/providers/vsphere/resources/vm.go           # Reconfigure and Customize logs
pkg/providers/vsphere/vmprovider_vm.go          # create ConfigSpec log
pkg/providers/vsphere/vmlifecycle/create_fastdeploy.go
pkg/providers/vsphere/contentlibrary/content_library_provider.go  # download session ID and URL
pkg/providers/vsphere/vmprovider_vmsnapshot.go  # task info and VM in errors
pkg/providers/vsphere/virtualmachine/backup.go  # VM in errors
pkg/providers/vsphere/virtualmachine/cleanup.go # task info in errors
pkg/util/vsphere/task/task.go                   # SafeTaskInfoString
pkg/util/vsphere/client/client.go               # SafeURLString
webhooks/unifiedstoragequota/validation/unifiedstoragequota_validator.go  # raw configSpec in an error
```

The sanitizers live below both `resources` and `vmlifecycle` because `vmlifecycle` imports `resources`, so `resources` cannot call into `vmlifecycle`. `SanitizeConfigSpec` has no dependency on the `internal` package and lives in `pkg/util`; `SanitizeCustomizationSpec` needs the `internal` cloud-init identity type and lives in `internal`.

Error message phase (message text only; reasons unchanged):

```
pkg/providers/vsphere/vmprovider_utils.go                              # ImageReady NotSet message and error
controllers/virtualmachinegroup/virtualmachinegroup_controller.go      # GroupLinked NotFound message
controllers/virtualmachinewebconsolerequest/                           # "VirtualMachine Not Found" event message, v1 and v1alpha1
```

Case sensitivity phase (disk UUIDs are normalized to lower case where they are read from CNS and vCenter; `status.volumes[].diskUUID` is stored in lower case):

```
pkg/util/devices.go                                                                # DiskUUIDKey, the canonical (lower case) form
pkg/util/volumes/volumes_util.go                                                   # GetVolumeInfo lower-cases UUID, keeps RawUUID
controllers/virtualmachine/volume/volume_controller.go                             # status diskUUID written in lower case
controllers/virtualmachine/volumebatch/volumebatch_controller.go                   # status diskUUID written in lower case
pkg/providers/vsphere/vmlifecycle/update_status.go                                 # normalizes existing status UUIDs, plain comparisons
pkg/providers/vsphere/vmprovider_utils.go                                          # backup maps keyed by RawUUID
pkg/vmconfig/volumes/unmanaged/register/unmanagedvolumes_register.go               # cleanupVolumeStatus
pkg/vmconfig/bootoptions/bootoptions_reconciler.go                                 # boot disk match ignoring case
pkg/providers/vsphere/upgrade/virtualmachine/vm_schema_upgrade.go                  # PVC placement backfill
```

Other phases add a port manifest and a URL configuration file; their locations are decided by the analysis tasks.

## API / CRD strategy

None.

## Controller / webhook impact

None. No new reconciler, RBAC, or feature flag changes, and no webhook behavior change beyond one error message that no longer embeds the raw VM class `spec.configSpec` unless `LOG_SENSITIVE_DATA` is on. The existing `LogSensitiveData` setting (default false) stays the single switch. The error message phase changes the text of three conditions and events and nothing else; reconcile flow, reasons and requeue behavior are unchanged. The case sensitivity phase changes two existing reconcilers: the volume and volumebatch controllers store the CNS disk UUID in lower case and lower-case both sides when they match orphaned attachments; neither changes its reconcile flow.

## Test strategy

- Unit: `SafeConfigSpecToString` removes cloud-init user data and user-configurable vApp property values, keeps other values, and does not mutate its input; `SanitizeConfigSpec` redacts user data, vendor data and the OVF environment case-insensitively, leaves the metadata visible, and tolerates a nil ExtraConfig entry (`pkg/util/configspec_test.go`). `SanitizeCustomizationSpec` (including the Sysprep product ID and first-logon commands) and `LogSanitized` are covered in the new `pkg/providers/vsphere/internal` suite, to which the sanitizer specs moved from `vmlifecycle`. `SafeURLString` (`pkg/util/vsphere/client`), `SafeTaskInfoString` and `ErrorMessageFromTaskInfo` (`pkg/util/vsphere/task`) have their own unit specs.
- Error messages: specs assert the new `ImageReady` message and error and the group member `NotFound` message, and new `Reconcile` specs for both WebConsoleRequest controllers assert that the event names the VM.
- Case sensitivity: one spec per fixed comparison, each using a status or CNS value that differs from the vCenter disk UUID only by case, and each verified to fail without the fix: `update_status_test.go`, `bootoptions_reconciler_test.go`, `vm_schema_upgrade_test.go`, and the controller specs for the lower-case status value.
- Integration: none needed.
- E2E: none proposed; redaction is visible only in operator logs, and a CNS versus vCenter case difference cannot be produced on a Supervisor.

## Rollout / migration

- Feature flag: none. Behavior change is limited to log content.
- Troubleshooting: `LOG_SENSITIVE_DATA=true` on the VM Operator deployment restores the previous, unmasked logs. It is an existing parameter, added in an earlier change for the bootstrap logs only; this work extends it to the other spec logs rather than adding one. It is read at startup (`pkgcfg.FromEnv()` in `main.go`) into the `LogSensitiveData` config field (`pkg/config/env/env.go`, `pkg/config/env.go`, `pkg/config/config.go`), defaults to false, and is not set in any manifest in this repository. Every log of a ConfigSpec or CustomizationSpec goes through one helper, `LogSanitized` (`pkg/providers/vsphere/internal/log.go`), which takes the log level and a sanitize function, and sanitizes and serializes the spec only if the level is enabled and `LogSensitiveData` is off. The callers are `resources.Reconfigure` and `resources.Customize`, the bootstrap reconfigure and customize, the create ConfigSpec log, and `fastDeployCreateVM`. The same parameter also gates the content library download session ID and download URL logs and the raw `spec.configSpec` in the unified storage quota validator error; with it off, the content library download error returned to the caller carries only the host and the underlying error.
- Error messages: no flag. Only the text of three conditions and events changes; reasons are unchanged, so nothing that keys on them is affected.
- Case sensitivity: no flag. `status.volumes[].diskUUID` is now stored in lower case, where it was stored exactly as CNS (managed volumes) or vCenter (classic disks) reported it, so an existing VM's value changes case. Existing entries are converted in place on the next VM reconcile (`updateVolumeStatus`), and the volume and volumebatch controllers write lower case from then on. Consumers that compare `diskUUID` with a UUID from CNS or vCenter must ignore case. Where vCenter's case is significant (the exact-match disk lookup, the volume name generated for a classic disk without a spec volume, and the backup disk maps), the UUID as vCenter reports it is kept in `RawUUID`, so those values do not change.
- Release note: "VM Operator no longer writes cloud-init user data, Sysprep and Linux prep passwords, vApp property values, or content library session IDs and download URLs to its logs by default. Set the existing LOG_SENSITIVE_DATA environment variable to true on the VM Operator deployment, and restart it, to get the previous unmasked logs for troubleshooting."

## Complexity tracking

| Violation | Why needed | Simpler alternative rejected because |
|-----------|------------|--------------------------------------|
| None | | |
