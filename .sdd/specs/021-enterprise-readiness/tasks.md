# Tasks: Enterprise Readiness (VCF 9.1.3)

- **Spec**: [`spec.md`](./spec.md)
- **Plan**: [`plan.md`](./plan.md)
- **Epic**: vmop-4541, vmop-4542, vmop-4543, vmop-4549, vmop-4550

## Phase 1 — Clear text secrets

- [x] T001 [vmop-4542] Audit non-test code for secrets reaching logs and record findings (`.sdd/specs/021-enterprise-readiness/research.md`)
- [x] T002 [vmop-4542] Move `SanitizeConfigSpec` to `pkg/util` and make `SafeConfigSpecToString` redact (`pkg/util/configspec.go`)
- [x] T003 [vmop-4542] Move `SanitizeCustomizationSpec` to `internal` and update `vmlifecycle` callers (`pkg/providers/vsphere/internal/sanitize.go`, `pkg/providers/vsphere/vmlifecycle/bootstrap.go`)
- [x] T004 [vmop-4542] Redact the `Reconfigure` and `Customize` logs, honoring `LogSensitiveData` (`pkg/providers/vsphere/resources/vm.go`)
- [x] T005 [P] [vmop-4542] Redact the create ConfigSpec logs (`pkg/providers/vsphere/vmprovider_vm.go`, `pkg/providers/vsphere/vmlifecycle/create_fastdeploy.go`)
- [x] T006 [P] [vmop-4542] Unit tests for `SafeConfigSpecToString` redaction (`pkg/util/configspec_test.go`)
- [x] T007 [vmop-4542] Cover the sensitive bootstrap ExtraConfig keys (user data, vendor data, OVF environment), not only the first user-data key; the metadata stays visible because it carries the network configuration needed to debug (`pkg/util/configspec.go`, `pkg/util/configspec_test.go`)
- [x] T008 [P] [vmop-4542] Stop formatting the whole VM into error strings (`pkg/providers/vsphere/vmprovider_vmsnapshot.go`, `pkg/providers/vsphere/virtualmachine/backup.go`)
- [x] T009 [P] [vmop-4542] Confirm the vCenter client URL logs carry no credentials, with a unit test (`pkg/util/vsphere/client/client.go`)
- [ ] T010 [vmop-4542] Audit webhooks and `GetVirtualMachineBootstrap` for secrets in logs and errors (`webhooks/`, `pkg/providers/vsphere/vmprovider_utils.go`)
- [ ] T011 [vmop-4542] Run the hardcoded-default-secrets scan on production code and fix findings
- [ ] T012 [vmop-4542] Run the log scanner on the component pipeline logs and upload the result
- [x] T013 [P] [vmop-4542] Drop the raw VM class `spec.configSpec` from the parse error (`webhooks/unifiedstoragequota/validation/unifiedstoragequota_validator.go`)
- [x] T014 [P] [vmop-4542] Decide whether content library download session IDs and download URLs may be logged, and mask them if not, keeping the message text the VMC lint depends on (`pkg/providers/vsphere/contentlibrary/content_library_provider.go`)
- [x] T016 [P] [vmop-4542] Replace whole-TaskInfo dumps in errors with `SafeTaskInfoString` (`pkg/util/vsphere/task/task.go`, `pkg/providers/vsphere/vmprovider_vmsnapshot.go`, `pkg/providers/vsphere/virtualmachine/cleanup.go`)
- [x] T017 [vmop-4542] Add the `LogSanitized` helper, which takes the log level and a sanitize function, checks the log level and `LogSensitiveData`, and logs the (optionally sanitized) spec, and use it at every ConfigSpec and CustomizationSpec log (`pkg/providers/vsphere/internal/log.go`)
- [ ] T015 [vmop-4542] Record the analysis on the wiki page (WIKI page 3168713068)

## Phase 2 — Error message standardization

- [x] T020 [vmop-4541] Run the error-message audit and record findings (`.sdd/specs/021-enterprise-readiness/research.md`)
- [ ] T021 [vmop-4541] Fix "contact support" messages, typos, and obsolete names found by T020. The audit found no "contact support" messages; the 37 spelling, grammar and format-string findings remain
- [ ] T022 [vmop-4541] Replace silent or cryptic failures with messages that state the cause and remediation. The four empty-message cases are done (T023); the 84 messages with no stated cause or action remain
- [x] T023 [P] [vmop-4541] Fill the four empty condition and event messages found by T020: the VM `ImageReady` `NotSet` condition and its error, the VirtualMachineGroup member `GroupLinked` `NotFound` condition, and the "VirtualMachine Not Found" event in both WebConsoleRequest controllers; reasons unchanged (`pkg/providers/vsphere/vmprovider_utils.go`, `controllers/virtualmachinegroup/`, `controllers/virtualmachinewebconsolerequest/`)

## Phase 3 — Case sensitivity

- [x] T030 [vmop-4543] Identify identifiers affected by case handling and record findings (`.sdd/specs/021-enterprise-readiness/research.md`)
- [x] T031 [vmop-4543] Fix mixed-case failures for FQDN, DNS names, host names, and certificate aliases. The audit found no such comparison that fails on mixed case; the two benign ones (vCenter PNID, IPv6 nameserver de-duplication) are deliberately left unchanged, see `research.md`
- [x] T032 [vmop-4543] Keep cluster names case sensitive and accept UUIDs in any case, with unit tests. Cluster names need no change (clusters are matched by managed object ID). The disk UUID comparisons between CNS and vCenter now ignore case. `status.volumes[].diskUUID` is stored in lower case: `GetVolumeInfo` lower-cases the vCenter UUID (keeping `RawUUID`), the volume and volumebatch controllers write it lower case, and `updateVolumeStatus` converts existing entries. The boot options reconciler and the schema upgrade compare ignoring case. Each has a unit spec (`pkg/util/volumes/volumes_util.go`, `controllers/virtualmachine/volume/`, `controllers/virtualmachine/volumebatch/`, `pkg/providers/vsphere/vmlifecycle/update_status.go`, `pkg/vmconfig/bootoptions/bootoptions_reconciler.go`, `pkg/providers/vsphere/upgrade/virtualmachine/vm_schema_upgrade.go`)
- [ ] T033 [vmop-4543] Deferred: the NSX logical switch UUID lookup (`pkg/providers/vsphere/network/nsxt.go`) still compares case-sensitively. Both values are generated by NSX and no case difference was found; fix it if one is observed

## Phase 4 — Ports and protocols

- [ ] T040 [vmop-4549] Inventory listening ports and write the port manifest
- [ ] T041 [vmop-4549] Resolve discrepancies between the manifest and observed ports

## Phase 5 — URL whitelist

- [ ] T050 [vmop-4550] Inventory external URLs used by VM Operator
- [ ] T051 [vmop-4550] Publish the URL configuration file and consume it where documentation or tests need the list

## Phase Final — Polish

- [ ] T090 [vmop-4542] Add the release note for redacted logging
- [ ] T091 Update the INDEX status when the phases above are complete
