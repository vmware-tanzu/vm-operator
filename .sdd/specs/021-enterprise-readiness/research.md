# Research: Enterprise Readiness (VCF 9.1.3)

## Sources

- WIKI page 3168713068 — "9.1.3 Enterprise Readiness": the initiative table, asks, and open questions.
- Stories: vmop-4541 (error messages), vmop-4542 (clear text passwords), vmop-4543 (case sensitivity), vmop-4549 (ports and protocols), vmop-4550 (URL whitelist). Each story links to its VCF-wide initiative and epic internally.

## Clear text secrets audit (2026-12-15)

Method: search non-test Go code for log, print, and error-format calls that include secret-like terms or whole objects (`%+v`, `%#v`, ConfigSpec, CustomizationSpec, URLs), then read each hit.

Existing convention: `LogSensitiveData` (default false) gates unmasked logging; masked values are `***`. Previously only the bootstrap path (`logConfigSpec`, `logCustomizationSpec`) honored it.

Findings:

| Site | Risk | Status |
|------|------|--------|
| `Reconfigure` in `resources/vm.go` logged the whole ConfigSpec; `SafeConfigSpecToString` did not redact despite its name | High: cloud-init user data in clear text on every reconfigure | Fixed |
| `Customize` in `resources/vm.go` logged the CustomizationSpec at V(5) | Sysprep and Linux-prep passwords, cloud-init-prep user data | Fixed: also masks the Sysprep product ID and first-logon commands |
| Create ConfigSpec logged at V(4) in `vmprovider_vm.go` | Bootstrap ExtraConfig, if present at that point | Fixed |
| Create ConfigSpec logged in `create_fastdeploy.go` | Same; not confirmed whether bootstrap data is present yet | Fixed (defensive) |
| Whole `VirtualMachine` formatted with `%+v` into error strings in `vmprovider_vmsnapshot.go` and `virtualmachine/backup.go` | Low: object carries secret references, not values | Fixed: errors name the VM as namespace/name instead |
| `SanitizeConfigSpec` stops after the first user-data key and does not cover vendor data or the OVF environment | Medium | Fixed: user data, vendor data and the OVF environment are redacted, case-insensitively, with no early exit. The metadata is deliberately left visible: VM Operator generates it and its network configuration is needed to debug |
| vCenter client URL logged in keepalive handlers (`pkg/util/vsphere/client/client.go`) | Low: credentials are passed separately from the URL | Verified: the client URL is built from host and port only. Hardened: the logs now use `SafeURLString`, which strips any user information |
| `unifiedstoragequota_validator.go` error embeds the raw VM class `spec.configSpec` JSON when it cannot be parsed | Medium: admin-authored ExtraConfig could carry a secret, and the message reaches the user and the logs | Fixed: raw spec dropped from the message |
| Content library download session ID logged (`content_library_provider.go`), and the download URL logged on failure (`readerFromURL`) | Low to medium: session identifiers; the rule lists session IDs explicitly. The "Log message used by VMC LINT" comment means the message text must not change | Fixed: by default the session ID is not logged, and a download failure logs and returns only the host and the underlying error, not the URL (`readerFromURL`'s only caller, `RetrieveOvfEnvelopeFromLibraryItem`, logs and propagates the returned error); with `LogSensitiveData` on, both are logged as before. Message text unchanged |
| Task info formatted with `%+v` into errors (`vmprovider_vmsnapshot.go`, `virtualmachine/cleanup.go`) | Low: vSphere task metadata and fault text | Fixed: errors now carry the task key, state, and error message only (`SafeTaskInfoString`) |
| `watcher.go` logs a managed-object reference; `crypto_reconciler_pre.go` logs key identifiers | Low: identifiers, not secrets | Accepted |

Not covered by the audit: webhooks, `GetVirtualMachineBootstrap`, logging done inside controller-runtime or klog at high verbosity, the E2E code (which has its own redaction helper), and a hardcoded-default-secret scan.

## Re-scan with the fix in place (2026-12-15)

Same method, run again after the redaction change. Result: no remaining path logs a ConfigSpec, CustomizationSpec, or bootstrap payload unmasked while `LogSensitiveData` is off. The only unmasked calls are inside the `LogSensitiveData` branch. No HTTP, SOAP, or debug tracing is enabled in non-test code. The new findings above (VM class ConfigSpec in a webhook error, content library session IDs and URLs, task info dumps) were missed by the first pass.

## Error message audit (2026-12-17)

Method: 751 non-test, non-generated Go files in `api/`, `controllers/`, `webhooks/`, `pkg/`, `services/`, `cmd/` and `external/` (`test/` and `hack/` excluded). Repo-wide searches for message sites (`fmt.Errorf`, `errors.New`, `field.*`, webhook `Denied`/`Errored`, `conditions.MarkFalse`) matched about 1,700 sites, and none was a stack trace dump or a "contact support" string. Eight reviewers then each read the user-reachable sites in one slice: a webhook denial, a condition, an event, or an error that propagates to one. Errors that are only logged, or always wrapped by a caller with context, were not assessed. Findings use the audit tiers: P0-candidate (a known bad shape such as an empty message, with no customer report to confirm it), P1 (the only remedy is "contact support"), P2 (no stated cause or no stated action), P3 (spelling, grammar, format string defects).

Result: 125 findings. 4 P0-candidate, 0 P1, 84 P2, 37 P3. No message in the repository says "contact support".

| Finding | Status |
|---------|--------|
| `ImageReady=False` with reason `NotSet` and an empty message, and the error returned with it was the bare string `NotSet` (`pkg/providers/vsphere/vmprovider_utils.go`) | Fixed: the condition and the error now say that `spec.image` is not set and what to set it to |
| VirtualMachineGroup member `GroupLinked=False` with reason `NotFound` and an empty message (`controllers/virtualmachinegroup`) | Fixed: the message names the missing member and its namespace |
| "VirtualMachine Not Found" event with an empty message, in both WebConsoleRequest controllers (`controllers/virtualmachinewebconsolerequest`, including `v1alpha1`) | Fixed: the message names the VM and carries the underlying error. The event is raised on any failure to get the VM, not only NotFound, so the underlying error is what tells the cases apart. The reason string is unchanged |
| 84 messages with no stated cause or no stated action, and 37 spelling, grammar or format-string defects | Open. 41 of the 125 findings are in `pkg/providers/vsphere`, 29 in `webhooks/virtualmachine/validation` and 6 in `pkg/vmconfig/crypto` |

Reasons are unchanged in all three fixes, so nothing that keys on a condition or event reason is affected. Only the text changes.

Limits: the audit cannot confirm any finding as P0 without a customer report, which is why the four empty-message cases are labelled candidates. The P2 and P3 findings come from the reviewers' reading and were not each re-verified. Some destinations were inferred and not traced to a condition or event. In the top-level files of `pkg/providers/vsphere` (`vmprovider.go`, `vmprovider_vm.go` and others) several returned errors could not be traced to a user-visible destination and were left out, so that area is likely under-covered. `config/`, `docs/` and `test/` were not scanned.

## Case sensitivity audit (2026-12-18)

Method: the audit looked only for cross-system comparisons, meaning an identifier compared, keyed or looked up against a value from a different source (a Kubernetes object versus a vCenter, CNS, NSX or DNS value). A comparison between two values from the same source is not a finding. Entities audited: FQDN, hostname, DNS name, username and service account, certificate subject, UUID, service name and cluster name. Scope: production Go code on `main` at `655058c0a`, plus configuration, scripts and CI definitions.

Result: 8 findings, 6 on UUIDs, 1 on a vCenter hostname and 1 on an IPv6 nameserver address. None was tied to a customer report, and it was not confirmed that CNS, NSX or vCenter ever return a different case for these values. All five disk UUID findings compare the CNS-reported disk UUID (copied verbatim into `status.volumes[].diskUUID`) with the disk UUID read from vCenter, which the code already treats as case-insensitive in `update_status_hardware_validation.go` and in the E2E suite.

| ID | Site | Entity | Decision |
|----|------|--------|----------|
| VMO-CS-001, 002 | `pkg/providers/vsphere/vmlifecycle/update_status.go` | Disk UUID | Fixed: `GetVolumeInfo` lower-cases the vCenter UUID, and existing status UUIDs are lower-cased before they are compared |
| VMO-CS-003 | `pkg/vmconfig/volumes/unmanaged/register/unmanagedvolumes_register.go` (`cleanupVolumeStatus`) | Disk UUID | Fixed by normalizing the status value where it is written, so the comparison is unchanged |
| VMO-CS-004 | `pkg/vmconfig/bootoptions/bootoptions_reconciler.go` | Disk UUID | Fixed: both UUIDs are normalized before the comparison |
| VMO-CS-005 | `pkg/providers/vsphere/upgrade/virtualmachine/vm_schema_upgrade.go` | Disk UUID | Fixed |
| VMO-CS-006 | `pkg/providers/vsphere/network/nsxt.go` | NSX logical switch UUID | Not changed: both values are generated by NSX, no case difference was found, and the lookup is cached. Revisit if a difference is observed (T033) |
| VMO-CS-007 | `pkg/providers/vsphere/config/config.go` (`UpdateVcInConfigMap`) | vCenter PNID | Not changed: a case-only difference causes one redundant ConfigMap patch and no failure |
| VMO-CS-008 | `pkg/providers/vsphere/vmlifecycle/bootstrap.go` | IPv6 nameserver | Not changed: a case-only difference lists the same resolver twice. A correct fix compares parsed addresses, which is a larger change than the effect justifies |

The fix normalizes the UUID where it is read, as agreed in review, instead of lower-casing at every comparison. The volume and volumebatch controllers now write `status.volumes[].diskUUID` in lower case, `GetVolumeInfo` lower-cases the vCenter UUID, and `updateVolumeStatus` converts existing status entries in place. This changes the case of the stored value for existing VMs; no other part of the value changes. Three places still need the UUID exactly as vCenter reports it and use `RawUUID`: govmomi's `GetVirtualDiskInfoByUUID` (an exact match whose error is discarded, so a lower-cased value would silently zero the disk's usage and crypto status), the backup disk maps (looked up with the raw backing UUID), and the name generated for a classic disk without a spec volume (a hash of the UUID). The orphaned-attachment matching in the two volume controllers lower-cases both the CNS value and the status value, so it keeps working for entries that have not been converted yet. An earlier change (`a82a1d661`, "Mixed Case assessment and support") fixed other CNS attachment, cluster module UUID and privileged user comparisons on the comparison side, with a unit test per site.

Reviewed and not reported:

| Site | Why it is not a finding |
|------|-------------------------|
| `pkg/builder/auth.go` certificate common name compared with a constant | The other operand is a compile-time constant, not a second runtime source, and exact matching is the safer choice for authentication |
| `pkg/builder/auth.go` service account name compared with a privileged user list entry | Kubernetes forbids upper case in service account names, so only an operator typo can mismatch, and it fails closed. The SSO branch already uses `EqualFold` |
| `pkg/providers/vsphere/clustermodules` group name comparison | A free-form group label, not a cluster name. Clusters are matched by managed object ID, and cluster names stay case sensitive as this spec requires |
| Availability zone label used as a Zone or AvailabilityZone object name (`webhooks/virtualmachine/validation`) | Kubernetes object names are case sensitive, and a wrong-case label already gets a clear validation error |

Not confirmed: whether vCenter's search by UUID (`pkg/providers/vsphere/vcenter/getvm.go`) is case-insensitive, so that site was not reported.
