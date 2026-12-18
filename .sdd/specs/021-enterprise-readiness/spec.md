# Feature Specification: Enterprise Readiness (VCF 9.1.3)

- **Feature branch**: `topic/brito-rafa/enterprise-readiness`
  - **Fork**: `brito-rafa/vm-operator`
  - **PR target**: `vmware-tanzu/vm-operator`
- **Created**: 2026-12-15
- **Status**: In Progress
- **Epic**: vmop-4541, vmop-4542, vmop-4543, vmop-4549, vmop-4550
- **Design docs**: WIKI page 3168713068 — "9.1.3 Enterprise Readiness"

---

This spec covers VM Operator's share of the VCF 9.1.3 enterprise readiness initiatives. Each initiative is tracked for VM Operator by one story:

| Initiative | Story |
|------------|-------|
| Error message standardization (phase 2) | vmop-4541 |
| Clear text password removal (phase 2) | vmop-4542 |
| Case sensitivity (phase 2) | vmop-4543 |
| Ports and protocol inventory and governance (phase 2) | vmop-4549 |
| URL whitelist and automated source of truth | vmop-4550 |

## Goals

### Clear text secrets (vmop-4542)

- VM Operator MUST NOT write passwords, API keys, tokens, session IDs, or other secrets in clear text to any log or to any output captured as logs, including CI and test output and debug traces. The only exception is the existing `LOG_SENSITIVE_DATA=true` troubleshooting opt-in described below, which is off by default.
- When an object that may carry a secret is logged (a vSphere configuration or customization spec, a bootstrap payload, an error that embeds an object), the secret values MUST be masked before the write, using the redaction placeholder the code base already uses.
- Masking MUST be on by default. VM Operator already has a parameter for this, the `LOG_SENSITIVE_DATA` environment variable of the VM Operator process. This work reuses that parameter and does not add a new one. Before this change it governed only the bootstrap logs (the customization reconfigure and the customization spec); it MUST now govern every log of a vSphere configuration or customization spec, the content library download session ID and download URL logs, and the raw VM class `spec.configSpec` in the unified storage quota validator error.
  - It is read when VM Operator starts. An operator MAY set it to `true` on the VM Operator deployment and restart to turn masking off. This is the only way to emit unmasked values, and it MUST default to off when the variable is unset.
  - With `LOG_SENSITIVE_DATA` set to `true`, VM Operator logs the full, unmasked specs, exactly as it did before this change, so that support and engineers can troubleshoot with complete logs.
  - The parameter is intended for short-lived troubleshooting only. Logs captured while it is on contain secrets and MUST be handled as sensitive data. No manifest in this repository sets it, and it MUST stay off in production.
- Production code MUST NOT contain hardcoded default secrets. Test code is exempt.
- The analysis and findings MUST be captured on the 9.1.3 Enterprise Readiness wiki page.

### Error message standardization (vmop-4541)

- New and changed code SHOULD have error messages that are informative, free of typos and grammar errors, and free of obsolete product or component names.
- Remaining "contact support" error messages, typos, and obsolete brand or component names in VM Operator MUST be fixed.
- Silent or cryptic failures (raw stack traces, unmapped codes, failures with no user-visible cause) MUST be replaced by messages that state the cause and, where one exists, the remediation.

### Case sensitivity (vmop-4543)

- VM Operator MUST handle FQDNs, DNS names, host names and certificate aliases without failing on mixed case.
- VM Operator MUST treat cluster names as case sensitive, as vSphere does, so that clusters differing only in case remain distinct.
- VM Operator MUST accept UUIDs in any case on input and MUST NOT depend on the case of UUIDs it stores or emits.
- Operating-system user names SHOULD follow the rules of the target operating system.

### Ports and protocols (vmop-4549)

- The listening ports and protocols used by VM Operator components MUST be inventoried in a port manifest.
- A change that opens a new port MUST update the manifest in the same change and MUST reference an approved security review.
- Ports observed at run time that are absent from the manifest MUST be reported as errors, and manifest ports never observed MUST be reported as warnings.

### URL whitelist (vmop-4550)

- Every external (outbound internet) URL VM Operator needs MUST be listed in a machine-readable configuration file that serves as the single source of truth for customer firewall documentation and for testing.
- Internal, intra-component traffic is out of scope for this list.

## Non-goals

- Re-architecting how VM Operator authenticates to vCenter or how it stores credentials.
- Removing the opt-in that logs sensitive data for troubleshooting.
- Tracking or whitelisting internal (intra-component) communication.
- The VCF-wide tooling (log scanners, code-scanning skills, the ports portal, the CI gates). VM Operator consumes them and does not build them.
- Retroactively scrubbing logs that were already emitted by earlier releases.

## User stories / acceptance criteria

### CSP admin

- **Given** a VM is created with cloud-init user data, a Sysprep identity, or user-configurable vApp properties containing a password, **When** the operator logs at any verbosity with the sensitive-data opt-in off, **Then** no operator log line contains the password or the user data.
- **Given** a VM reconfigure or customization fails, **When** the error is logged or surfaced on the VM, **Then** the message states the cause and does not embed a secret.

- **Given** a CSP admin needs complete logs to troubleshoot a VM, **When** they set `LOG_SENSITIVE_DATA` to `true` on the VM Operator deployment and the operator restarts, **Then** the logs contain the full unmasked specs until the parameter is removed or set back to `false`.

### Platform engineer

- **Given** a pull request that logs an object carrying secrets, **When** the unit tests run, **Then** a test fails unless the value is masked.
- **Given** `LOG_SENSITIVE_DATA` is unset or `false`, **When** the operator logs these objects, **Then** secret values are masked.
- **Given** `LOG_SENSITIVE_DATA` is `true`, **When** the operator logs the same objects, **Then** values are emitted unmasked, as before this change, and only then.
- **Given** a change that opens a new listening port, **When** it is reviewed, **Then** the port manifest is updated in the same change.
- **Given** the CNS-reported disk UUID in `status.volumes[].diskUUID` differs from the vCenter disk UUID only by letter case, **When** the VM status, boot order, unmanaged volume cleanup or schema upgrade is reconciled, **Then** the two are treated as the same disk and the stored `diskUUID` value is left exactly as it was.
- **Given** a condition or event that reports a missing image, group member or VM, **When** it is shown to a user, **Then** its message states what is missing, not only a reason code.

### Partner engineer

- **Given** the URL configuration file, **When** documentation or a test needs the list of external URLs VM Operator uses, **Then** it reads that file and no other source.
