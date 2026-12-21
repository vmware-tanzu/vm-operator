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
