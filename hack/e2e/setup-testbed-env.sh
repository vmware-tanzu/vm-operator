#!/usr/bin/env bash
#
# Setup testbed environment for vm-operator E2E tests.
#
# When executed directly, prints "export VAR=value" lines to stdout so the
# caller can copy/paste them or apply them all at once with eval:
#
#   eval "$(./hack/e2e/setup-testbed-env.sh ./testbedinfo.json)"
#
# When sourced, variables are set directly in the caller's shell without
# contaminating it with strict-mode shell options (set -u, set -e, etc.).
#
# Usage:
#   # Direct execution — prints export lines to stdout, progress to stderr:
#   ./hack/e2e/setup-testbed-env.sh ./testbedinfo.json
#   eval "$(./hack/e2e/setup-testbed-env.sh ./testbedinfo.json)"
#   eval "$(./hack/e2e/setup-testbed-env.sh https://example.com/testbed.json)"
#
#   # Source into the current shell (sets variables directly):
#   source ./hack/e2e/setup-testbed-env.sh ./testbedinfo.json
#
#   # Enable E2E kubeconfig setup, HTTP proxy, and KMS key providers:
#   source ./hack/e2e/setup-testbed-env.sh ./testbedinfo.json --e2e
#   eval "$(./hack/e2e/setup-testbed-env.sh ./testbedinfo.json --e2e)"
#

# ---------------------------------------------------------------------------
# Source detection.
# The shebang always runs the script as bash, so BASH_SOURCE[0] == $0 when
# executed directly.  When sourced from bash or zsh the two values diverge
# (or BASH_SOURCE[0] is unset in zsh).
# ---------------------------------------------------------------------------
if [[ "${BASH_SOURCE[0]:-}" == "${0}" ]]; then
    _SOURCED=false
    # Strict mode is safe inside a subprocess; never enable it when sourced
    # because set -u and set -e would contaminate the caller's shell.
    set -euo pipefail
else
    _SOURCED=true
fi

# ---------------------------------------------------------------------------
# Retry configuration.
# ---------------------------------------------------------------------------
# SSH to vCenter (decryptK8Pwd.py): Supervisor may still be initialising when
# the e2e runner starts, so allow a generous window.
_DECRYPT_RETRY_ATTEMPTS=6
_DECRYPT_RETRY_INITIAL_DELAY=10   # seconds; doubles each attempt (~5 min total)

# SCP kubeconfig from Supervisor control-plane VM.
_KUBECONFIG_RETRY_ATTEMPTS=5
_KUBECONFIG_RETRY_INITIAL_DELAY=5 # seconds; doubles each attempt (~2.5 min total)

# kubectl-vsphere plugin download + unzip (Supervisor may serve a 503 or return
# a truncated zip during cluster initialisation).
_KUBECTL_VSPHERE_RETRY_ATTEMPTS=5
_KUBECTL_VSPHERE_RETRY_INITIAL_DELAY=5 # seconds; doubles each attempt (~2.5 min total)

# ---------------------------------------------------------------------------
# Module-level helpers.
# All progress/diagnostic output goes to stderr so stdout stays clean for the
# "export VAR=value" lines (which the caller can pipe through eval).
# ---------------------------------------------------------------------------
_log()  { printf '%s\n'          "$*" >&2; }
_warn() { printf 'Warning: %s\n' "$*" >&2; }
# _err records its message in _LAST_ERR (used as the callback syndrome if
# setup fails) in addition to printing it.
_LAST_ERR=""
_err()  { _LAST_ERR="$*"; printf 'Error: %s\n' "$*" >&2; }

# _find_sibling_script_dir <marker_file>
#
# Resolves the directory containing this script by checking BASH_SOURCE[0] /
# $0 first (works when executed or sourced from a known path), falling back
# to a pwd-relative search for callers that source this file via a dynamic
# path (e.g. "source ./hack/e2e/setup-testbed-env.sh" from the repo root).
_find_sibling_script_dir() {
    local -r marker="$1"
    local d=""
    if [[ -n "${BASH_VERSION:-}" ]]; then
        d="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
    elif [[ -n "${ZSH_VERSION:-}" ]]; then
        d="$(cd "$(dirname "$0")" && pwd)"
    fi
    if [[ -z "${d}" || ! -f "${d}/${marker}" ]]; then
        local _d
        for _d in "$(pwd)/hack/e2e" "$(pwd)"; do
            if [[ -f "${_d}/${marker}" ]]; then
                d="${_d}"
                break
            fi
        done
    fi
    printf '%s' "${d}"
}

# Source callback.sh so a fatal setup failure can report itself via
# report_callback before returning. Best-effort: if it can't be found, the
# entry point below simply skips reporting.
_CALLBACK_SCRIPT_DIR="$(_find_sibling_script_dir "callback.sh")"
if [[ -n "${_CALLBACK_SCRIPT_DIR}" ]]; then
    # shellcheck source=./callback.sh
    source "${_CALLBACK_SCRIPT_DIR}/callback.sh"
fi

# Isolated testbed connectivity (jumphost discovery, SOCKS/SSH tunnel). Sourced
# unconditionally but inert unless the testbed is isolated.
if [[ -n "${_CALLBACK_SCRIPT_DIR}" && -f "${_CALLBACK_SCRIPT_DIR}/isolated.sh" ]]; then
    # shellcheck source=./isolated.sh
    source "${_CALLBACK_SCRIPT_DIR}/isolated.sh"
fi

# _report_setup_failure reports the most recent _err message as a "Failed"
# callback. Setup failures happen before run-e2e.sh ever runs (the two are
# chained with "&&" in the E2E container's entrypoint), so without this the
# callback URL would never hear anything but the container's bare exit code.
_report_setup_failure() {
    if typeset -f report_callback >/dev/null 2>&1; then
        report_callback "Failed" "${_LAST_ERR}"
    fi
    # A failed setup never reaches run-e2e.sh, which would otherwise own the
    # tunnel teardown, so release the jumphost tunnel here, but only one this
    # invocation opened: a tunnel inherited from an earlier setup in the same
    # shell is left alone. This is done after the callback, which may itself
    # be sent through the tunnel.
    if [[ "${_ISO_STARTED}" == "true" ]] && typeset -f _iso_stop_tunnel >/dev/null 2>&1; then
        _iso_stop_tunnel
    fi
    return 0
}

# _retry_with_backoff <max_attempts> <initial_delay_seconds> <description> <cmd> [args...]
#
# Runs <cmd> [args...] up to <max_attempts> times with exponential backoff
# starting at <initial_delay_seconds>.  Returns 0 on the first success, or 1
# after all attempts are exhausted.
_retry_with_backoff() {
    local -r max_attempts="$1"
    local -r initial_delay="$2"
    local -r description="$3"
    shift 3

    local attempt=1
    local delay="${initial_delay}"
    while (( attempt <= max_attempts )); do
        if "$@"; then
            return 0
        fi
        if (( attempt < max_attempts )); then
            _warn "${description} failed (attempt ${attempt}/${max_attempts}); retrying in ${delay}s..."
            sleep "${delay}"
            delay=$(( delay * 2 ))
        fi
        (( attempt++ ))
    done
    _warn "${description} failed after ${max_attempts} attempts"
    return 1
}

# Export a variable and, when running as a subprocess, also emit an eval-safe
# "export VAR=value" line to stdout.
_export() {
    local -r _n="$1" _v="$2"
    export "${_n}=${_v}"
    if [[ "${_SOURCED}" == "false" ]]; then
        printf 'export %s=%q\n' "${_n}" "${_v}"
    fi
}

# Unset a variable and, when running as a subprocess, also emit an eval-safe
# "unset VAR" line to stdout.
_unexport() {
    unset "$1"
    if [[ "${_SOURCED}" == "false" ]]; then
        printf 'unset %s\n' "$1"
    fi
}

# Whether this invocation opened an isolated-testbed jumphost tunnel. Reset on
# every run, since a sourced script shares globals with earlier sources.
_ISO_STARTED=false

# Common SSH options shared across all sshpass/ssh/scp invocations.
_SSH_OPTS=(
    -o StrictHostKeyChecking=no
    -o UserKnownHostsFile=/dev/null
    -o PubkeyAuthentication=no
    -o PreferredAuthentications=password
)

# ---------------------------------------------------------------------------
# _load_testbed <source>
#
# Fetches or reads the testbed JSON, detects format (UTS deliverable_blob vs.
# direct), and populates:
#   testbed_data   — raw JSON as fetched
#   testbed_info   — the vc/networking blob (unwrapped from deliverable_blob
#                    when present, otherwise identical to testbed_data)
#
# Also defines _jq, a convenience wrapper that runs jq against testbed_info.
# It relies on dynamic scoping: testbed_info must be declared local in _main
# so that _jq can read it from any function in the call chain.
# ---------------------------------------------------------------------------
_load_testbed() {
    local -r source="$1"

    if [[ "${source}" =~ ^https?:// ]]; then
        _log "Fetching testbed data from: ${source}"
        # A tunnel left by an earlier setup in this shell may still own the
        # proxy variables (and may be dead); the testbed data host is
        # reachable directly, so do not route the fetch through it.
        local -a noproxy=()
        [[ -n "${E2E_ISOLATED_STATE_DIR:-}" ]] && noproxy=(--noproxy '*')
        if ! testbed_data=$(curl -fsSL ${noproxy[@]+"${noproxy[@]}"} "${source}" 2>/dev/null); then
            _err "Failed to fetch testbed data from ${source}"
            return 1
        fi
        _log "Fetched testbed data"
    else
        _log "Loading testbed file: ${source}"
        if [[ ! -f "${source}" ]]; then
            _err "File not found: ${source}"
            return 1
        fi
        testbed_data=$(< "${source}")
        _log "Loaded testbed data"
    fi

    if jq -e '.deliverable_blob' <<< "${testbed_data}" >/dev/null 2>&1; then
        _log "Detected UTS deliverable_blob format"
        testbed_info=$(jq -r '.deliverable_blob' <<< "${testbed_data}")
    else
        _log "Detected direct testbed format"
        testbed_info="${testbed_data}"
    fi

    _jq() { jq -r "$@" <<< "${testbed_info}"; }
}

# ---------------------------------------------------------------------------
# _parse_vc_credentials
#
# Reads testbed_info (via _jq) and populates:
#   vc_url, vc_root_password, vc_root_old_password,
#   vc_root_username, vc_vim_username, vc_vim_password
#
# Supports four JSON shapes in priority order:
#   1. .vc[] array  (VDS testbeds)
#   2. .vc{}  object (VPC testbeds)
#   3. .vcenter_* fields
#   4. Simple/fallback fields
# ---------------------------------------------------------------------------
_parse_vc_credentials() {
    if jq -e '.vc | type == "array" and length > 0' <<< "${testbed_info}" >/dev/null 2>&1; then
        _log "vCenter format: vc[] array"
        vc_url=$(_jq '.vc[0].ip4 // .vc[0].ip // .vc[0].vcenter_ip')
        vc_root_password=$(_jq '.vc[0].root_password // .vc[0].password // .vc[0].vcenter_password')
        vc_root_old_password=$(_jq '.vc[0].old_password // ""')
        vc_root_username=$(_jq 'if .vc[0].root_password then "root" else (.vc[0].username // .vc[0].vcenter_username // "administrator@vsphere.local") end')
        # vimUsername/vimPassword are the vSphere API (govc) credentials —
        # distinct from the SSH root credentials in username/password.
        vc_vim_username=$(_jq '.vc[0].vimUsername // .vc[0].username // "administrator@vsphere.local"')
        vc_vim_password=$(_jq '.vc[0].vimPassword // .vc[0].password')

    elif jq -e '.vc | type == "object" and length > 0' <<< "${testbed_info}" >/dev/null 2>&1; then
        _log "vCenter format: vc{} object"
        vc_url=$(_jq '.vc | to_entries | .[0].value | .ip4 // .ip // .vcenter_ip')
        vc_root_password=$(_jq '.vc | to_entries | .[0].value | .root_password // .password // .vcenter_password')
        vc_root_old_password=$(_jq '.vc | to_entries | .[0].value | .old_password // ""')
        vc_root_username=$(_jq '.vc | to_entries | .[0].value | if .root_password then "root" else (.username // .vcenter_username // "administrator@vsphere.local") end')
        vc_vim_username=$(_jq '.vc | to_entries | .[0].value | .vimUsername // .username // "administrator@vsphere.local"')
        vc_vim_password=$(_jq '.vc | to_entries | .[0].value | .vimPassword // .password')

    elif jq -e '.vcenter_ip' <<< "${testbed_info}" >/dev/null 2>&1; then
        _log "vCenter format: vcenter_* fields"
        vc_url=$(_jq '.vcenter_ip')
        vc_root_password=$(_jq '.vcenter_password')
        vc_root_old_password=$(_jq '.vcenter_old_password // ""')
        vc_root_username=$(_jq '.vcenter_username // "administrator@vsphere.local"')
        vc_vim_username="${vc_root_username}"
        vc_vim_password="${vc_root_password}"

    else
        _log "vCenter format: simple/fallback fields"
        vc_url=$(_jq '.vc_ip // .vcenter_ip // .testbed_ip')
        vc_root_password=$(_jq '.vc_password // .vcenter_password // .password')
        vc_root_old_password=""
        vc_root_username=$(_jq '.vc_username // .vcenter_username // .username // "administrator@vsphere.local"')
        vc_vim_username="${vc_root_username}"
        vc_vim_password="${vc_root_password}"
    fi

    if [[ -z "${vc_url}" || "${vc_url}" == "null" ]]; then
        _err "Could not extract vCenter IP from testbed data."
        _err "Top-level keys: $(jq -r 'keys | join(", ")' <<< "${testbed_info}" 2>/dev/null || echo '(invalid JSON)')"
        return 1
    fi
    if [[ -z "${vc_root_password}" || "${vc_root_password}" == "null" ]]; then
        _err "Could not extract vCenter root password from testbed data."
        return 1
    fi
    [[ -z "${vc_root_username}" || "${vc_root_username}" == "null" ]] && vc_root_username="root"

    _log "vCenter: ${vc_url}  (SSH: ${vc_root_username}, vSphere API: ${vc_vim_username})"
}

# ---------------------------------------------------------------------------
# _parse_pykmip_server
#
# Reads testbed_info (via _jq) and populates pykmip_ip, pykmip_username,
# pykmip_password from a dedicated PyKMIP server VM, when the testbed
# provisioned one.
#
# testbedInfo.json's genericVm schema varies by testbed: VDS testbeds surface
# it as a 'genericVm' array with a 'PyKMIPServer' type entry. NSX/vdnet
# testbeds deploy it as a plain 'vm' entry (name == "pykmip-server") instead —
# vdnet's testbed provisioning engine only resolves IP/placement generically
# for known VM-type keys like 'vm', so a custom top-level key never actually
# gets deployed. 'vm' is keyed by string id (e.g. "200") the same way
# '.vc'/'.nsxmanager' are, rather than as an array. A legacy top-level
# 'pykmipserver' key is also checked for backward compatibility with older
# testbedInfo.json output. Resolve the source object once so ip/username/
# password always come from the same entry.
#
# When present, this takes priority over installing pykmip on the external
# gateway VM (see _setup_gateway_and_proxy / kms.sh). Leaves pykmip_ip empty
# when no such VM exists so callers fall back to the gateway-install path.
# ---------------------------------------------------------------------------
_parse_pykmip_server() {
    pykmip_ip="" pykmip_username="" pykmip_password=""

    local kms_server
    kms_server=$(_jq -c '
        (.genericVm // [] | map(select(.type == "PyKMIPServer")))[0] //
        ([.vm // {} | to_entries[] | select(.value.name == "pykmip-server") | .value][0]) //
        (.pykmipserver // {} | if type == "array" then .[0] else (to_entries[0].value // empty) end) //
        empty
    ')
    if [[ -z "${kms_server}" || "${kms_server}" == "null" ]]; then
        return 0
    fi

    pykmip_ip=$(jq -r '.ip4 // .ip // empty' <<< "${kms_server}")
    if [[ -z "${pykmip_ip}" || "${pykmip_ip}" == "null" ]]; then
        pykmip_ip=""
        return 0
    fi
    pykmip_username=$(jq -r '.username // "root"' <<< "${kms_server}")
    pykmip_password=$(jq -r '.password // empty' <<< "${kms_server}")

    _log "PyKMIP server (testbedInfo.json): ${pykmip_ip} (user: ${pykmip_username})"
}

# ---------------------------------------------------------------------------
# _export_common_vars
#
# Exports all standard test-framework environment variables derived from the
# parsed vCenter credentials and networking type.
# Reads: vc_*, testbed_data (via dynamic scoping from _main).
# ---------------------------------------------------------------------------
_export_common_vars() {
    _export VC_URL               "${vc_url}"
    _export VC_ROOT_PASSWORD     "${vc_root_password}"
    _export VC_ROOT_OLD_PASSWORD "${vc_root_old_password}"
    _export VC_ROOT_USERNAME     "${vc_root_username}"
    _export VC_VIM_USERNAME      "${vc_vim_username}"
    _export VC_VIM_PASSWORD      "${vc_vim_password}"

    # Aliases expected by various test helpers and govc.
    _export VCSA_IP       "${vc_url}"
    _export SSH_USERNAME  "${vc_root_username}"
    _export SSH_PASSWORD  "${vc_root_password}"
    _export GOVC_USERNAME "${vc_vim_username}"
    _export GOVC_PASSWORD "${vc_vim_password}"
    _export VCSA_PASSWORD "${vc_vim_password}"

    # Honour a NETWORK value the caller already exported (e.g. the UTS
    # pipeline job spec) instead of overwriting it with the auto-detected
    # value below. Detection order: an explicit networking field, then
    # TESTBED_TOPOLOGY, then the presence of any populated NSX section
    # (NSX-T and VPC testbeds deploy NSX; VDS testbeds list the sections
    # empty or omit them), else "vds". VPC is the "nsx" topology. The NSX
    # sections live in testbed_info (inside deliverable_blob for UTS input);
    # only non-empty objects or arrays count.
    local networking_type networking_source nsx_sections
    nsx_sections=$(jq -r '
        [.nsxm, .nsxc, .nsxAutoEdge, .nsxmanager, .nsxcontroller, .nsxedge, .nsxpolicy]
        | map(select((type == "object" or type == "array") and length > 0)) | length
    ' <<< "${testbed_info}" 2>/dev/null) || nsx_sections=0
    networking_type=$(jq -r --argjson nsx "${nsx_sections:-0}" '
        .deliverable_blob.networking //
        .networking //
        (if .TESTBED_TOPOLOGY == "NIMBUS_NSXT" or $nsx > 0 then "nsx" else "vds" end)
    ' <<< "${testbed_data}" 2>/dev/null)
    [[ -n "${networking_type}" && "${networking_type}" != "null" ]] || networking_type="vds"
    if [[ -n "${NETWORK:-}" ]]; then
        networking_source="caller-supplied NETWORK"
    else
        networking_source="auto-detected from testbed data"
    fi
    _log "Networking topology: ${NETWORK:-${networking_type}} (${networking_source})"
    _export NETWORK "${NETWORK:-${networking_type}}"

    # Honour values already set in the environment; fall back to safe defaults.
    _export TEST_SKIP  "${TEST_SKIP:-}"
    _export TEST_TAGS  "${TEST_TAGS:-vmservice}"
    _export TEST_FOCUS "${TEST_FOCUS:-}"

    _log "Common environment variables exported"
}

# ---------------------------------------------------------------------------
# _decrypt_wcp_credentials
#
# Runs decryptK8Pwd.py on vCenter via SSH and stores the output in the
# caller's wcp_raw variable (dynamic scoping — must be declared local by the
# caller).  Returns 1 if the SSH fails or produces empty output so that
# _retry_with_backoff can treat it as a retriable failure.
# ---------------------------------------------------------------------------
_decrypt_wcp_credentials() {
    local _out
    _out=$(sshpass -p "${vc_root_password}" \
            ssh "${_SSH_OPTS[@]}" -o ConnectTimeout=30 -o LogLevel=ERROR \
            "${vc_root_username}@${vc_url}" \
            "/usr/lib/vmware-wcp/decryptK8Pwd.py") || return 1
    [[ -n "${_out}" ]] || return 1
    wcp_raw="${_out}"
}

# ---------------------------------------------------------------------------
# _ensure_sshpass
#
# Installs sshpass when missing. Must run before the first SSH connection,
# including the isolated-testbed jumphost tunnel.
# ---------------------------------------------------------------------------
_ensure_sshpass() {
    command -v sshpass >/dev/null 2>&1 && return 0
    _log "sshpass not found — attempting to install..."
    if command -v apt-get >/dev/null 2>&1; then
        { apt-get update -qq && apt-get install -y -qq sshpass; } >&2
    elif command -v yum >/dev/null 2>&1; then
        yum install -y -q sshpass >&2
    else
        _warn "sshpass unavailable and no recognised package manager found; SSH-based setup may fail"
    fi
}

# ---------------------------------------------------------------------------
# _reset_isolated_state
#
# A later setup in the same shell replaces whatever an earlier one left: its
# tunnel (if still running) is stopped and the variables it exported (proxy
# settings, ssh_config, management network) are unset, so this run starts from
# a clean environment. Runs only after the testbed has loaded and parsed, so a
# typo'd testbed path never tears down a working tunnel.
# ---------------------------------------------------------------------------
_reset_isolated_state() {
    [[ -n "${E2E_ISOLATED_STATE_DIR:-}" ]] || return 0
    typeset -f _iso_stop_tunnel >/dev/null 2>&1 || return 0
    _log "Replacing isolated-testbed state left by an earlier setup (${E2E_ISOLATED_STATE_DIR})"
    _iso_stop_tunnel
}

# ---------------------------------------------------------------------------
# _setup_isolated_connectivity <testbed_source>
#
# When the testbed is isolated, brings up the jumphost tunnel (see isolated.sh)
# before anything touches vCenter, and routes every later ssh/scp through it.
# A no-op on ordinary testbeds. Required: failure stops setup.
# Reads: testbed_info, testbed_data, vc_url. Sets: mgmt_ip_prefix, mgmt_cidr,
# _ISO_STARTED.
# ---------------------------------------------------------------------------
_setup_isolated_connectivity() {
    local -r testbed_source="$1"
    mgmt_ip_prefix="10." mgmt_cidr="10.0.0.0/8"
    typeset -f _iso_is_isolated >/dev/null 2>&1 || return 0

    local reason
    case "${E2E_ISOLATED:-}" in
        true|1|false|0) reason="forced by E2E_ISOLATED=${E2E_ISOLATED}" ;;
        *)  local prefix jump=no
            prefix="$(_iso_network_prefix "${testbed_info}")"
            [[ -n "${prefix}" ]] || prefix="$(_iso_network_prefix "${testbed_data}")"
            if [[ -n "$(_iso_jumphost_entry "${testbed_info}")" || -n "$(_iso_jumphost_entry "${testbed_data}")" ]]; then
                jump=yes
            fi
            reason="vCenter ${vc_url}; isolated network prefix \"${prefix:-none}\"; jumphost entry in network list: ${jump}" ;;
    esac
    if ! _iso_is_isolated "${vc_url}" "${testbed_info}" "${testbed_data}"; then
        _log "Testbed is NOT isolated (${reason}); connecting directly"
        return 0
    fi

    _log "Testbed is ISOLATED (${reason}); connecting through a jumphost tunnel"
    local iso_jump_ip iso_jump_user iso_jump_password
    _iso_parse_jumphost "${testbed_info}" "${testbed_data}" || return 1
    _ensure_sshpass

    # Hosts the runner reaches directly, never through the jumphost.
    local -a direct_urls=()
    local u
    for u in "${TEST_CALLBACK_URL:-}" "${TESTBED_DATA_URL:-}" "${testbed_source}"; do
        [[ "${u}" =~ ^https?:// ]] && direct_urls+=("${u}")
    done

    _iso_start_tunnel "${vc_url}" ${direct_urls[@]+"${direct_urls[@]}"} || return 1
    _ISO_STARTED=true
    _SSH_OPTS+=(-F "${E2E_SSH_CONFIG}")

    local net
    net="$(_iso_mgmt_network "${vc_url}" "${testbed_info}" "${testbed_data}")"
    mgmt_ip_prefix="${net%% *}" mgmt_cidr="${net##* }"
    _export E2E_MGMT_IP_PREFIX "${mgmt_ip_prefix}"
    _export E2E_MGMT_CIDR      "${mgmt_cidr}"
    _log "Isolated management network: ${mgmt_cidr}"
}

# ---------------------------------------------------------------------------
# _fetch_supervisor_access <enable_e2e>
#
# SSHes to vCenter to run decryptK8Pwd.py, downloads the supervisor kubeconfig,
# and patches it to use the real supervisor IP (instead of 127.0.0.1).
# Populates: wcp_ip, wcp_password (in _main's scope via dynamic scoping).
# Exports:   KUBECONFIG, E2E_KUBECONFIG_PATH (--e2e only)
# ---------------------------------------------------------------------------
_fetch_supervisor_access() {
    local -r enable_e2e="$1"

    _log "Retrieving WCP/Supervisor cluster credentials..."

    _ensure_sshpass

    local wcp_raw=""
    if ! _retry_with_backoff "${_DECRYPT_RETRY_ATTEMPTS}" "${_DECRYPT_RETRY_INITIAL_DELAY}" \
            "SSH to vCenter (decryptK8Pwd.py)" \
            _decrypt_wcp_credentials; then
        _err "Failed to retrieve WCP credentials from vCenter after ${_DECRYPT_RETRY_ATTEMPTS} attempts"
        return 1
    fi

    # Write into _main's local variables via dynamic scoping.
    wcp_password=$(grep "PWD:" <<< "${wcp_raw}" | sed -E 's/.*PWD: ([^ ]*).*/\1/')
    wcp_ip=$(grep "IP:"  <<< "${wcp_raw}" | sed -E 's/.*IP: ([^ ]*).*/\1/')

    if [[ -z "${wcp_ip}" || -z "${wcp_password}" ]]; then
        _err "Failed to parse Supervisor IP or password from vCenter output"
        return 1
    fi

    # Dual-stack testbeds report this as "IPv4,IPv6" (e.g.
    # "10.162.79.192,2604:b040:518:12f::4e"). scp/curl/sed below need a
    # single connectable host, so use the IPv4 address (the part before the
    # first comma); on a single-stack testbed there is no comma and this is
    # a no-op. WCP_IP / SUPERVISOR_CLUSTER_IP still export the raw,
    # comma-joined value for consumers that want both addresses.
    wcp_ip_primary="${wcp_ip%%,*}"

    _log "Supervisor IP: ${wcp_ip}"

    mkdir -p "${HOME}/.kube"

    # Unique-per-invocation filename, named for the supervisor (wcp_ip) this
    # kubeconfig actually targets rather than the vCenter (vc_url) — the
    # file is patched below to point at wcp_ip, not vc_url. The unique
    # suffix means concurrent local runs — two testbeds, or two runs
    # against the same testbed in separate terminals — each get their own
    # file instead of one racing to overwrite the other's mid-run. This is
    # the one file KUBECONFIG and (when --e2e is passed) E2E_KUBECONFIG_PATH
    # both point at; see the Exports comment above.
    local kubeconfig_dest
    if ! kubeconfig_dest="$(mktemp "${HOME}/.kube/${wcp_ip}.kubeconfig.XXXXXX")"; then
        _err "Failed to create a unique kubeconfig file under ${HOME}/.kube"
        return 1
    fi

    _log "Downloading kubeconfig to ${kubeconfig_dest}..."
    if ! _retry_with_backoff "${_KUBECONFIG_RETRY_ATTEMPTS}" "${_KUBECONFIG_RETRY_INITIAL_DELAY}" "SCP kubeconfig from supervisor" \
            sshpass -p "${wcp_password}" \
            scp "${_SSH_OPTS[@]}" -o ConnectTimeout=30 \
            "root@${wcp_ip_primary}:~/.kube/config" "${kubeconfig_dest}"; then
        _err "Failed to copy kubeconfig from supervisor cluster after retries"
        return 1
    fi

    # Replace 127.0.0.1 so the kubeconfig is usable from outside the cluster VM.
    case "${OSTYPE:-$(uname -s)}" in
        darwin*|Darwin) sed -i ""  "s/127.0.0.1/${wcp_ip_primary}/g" "${kubeconfig_dest}" ;;
        *)              sed -i     "s/127.0.0.1/${wcp_ip_primary}/g" "${kubeconfig_dest}" ;;
    esac

    _export KUBECONFIG "${kubeconfig_dest}"

    if [[ "${enable_e2e}" == "true" ]]; then
        # Point the E2E test suite at the same unique kubeconfig file as
        # KUBECONFIG (no separate copy needed — test/e2e/vmservice/config/
        # wcp.yaml's kubeconfigPath reads E2E_KUBECONFIG_PATH first, falling
        # back to the historical ~/.kube/wcp-config only for the manual,
        # non-scripted flow documented in test/e2e/vmservice/README.md,
        # which never goes through this script).
        _export E2E_KUBECONFIG_PATH "${kubeconfig_dest}"
    else
        _log "Skipping E2E kubeconfig setup (pass --e2e to enable)"
    fi
}

# ---------------------------------------------------------------------------
# _setup_kubectl_vsphere
#
# Downloads the supervisor-version-specific kubectl-vsphere plugin and
# prepends its bin directory to PATH.
# Reads: wcp_ip_primary (from _main's scope via dynamic scoping).
# ---------------------------------------------------------------------------
_setup_kubectl_vsphere() {
    if [[ -z "${wcp_ip_primary}" ]]; then
        _err "Cannot install kubectl-vsphere: WCP_IP not set"
        return 1
    fi

    _log "Installing kubectl-vsphere from supervisor ${wcp_ip_primary}..."
    local plugin_os
    case "$(uname -s)-$(uname -m)" in
        Darwin-arm64)  plugin_os="darwin-amd64" ;; # No arm64 binaries so use translation
        Darwin-x86_64) plugin_os="darwin-amd64" ;;
        *)             plugin_os="linux-amd64"  ;;
    esac

    local -r plugin_url="https://${wcp_ip_primary}/wcp/plugin/${plugin_os}/vsphere-plugin.zip"
    local -r extract_dir="/tmp/vsphere-plugin-$$"

    local curl_err
    if ! curl_err=$(curl --insecure --max-time 60 --retry 3 --retry-delay 5 -fsSLo vsphere-plugin.zip "${plugin_url}" 2>&1); then
        rm -f vsphere-plugin.zip
        _err "Failed to download kubectl-vsphere from ${wcp_ip_primary} (${plugin_os}): ${curl_err}"
        return 1
    fi

    mkdir -p "${extract_dir}"
    local unzip_out
    if command -v 7z &>/dev/null; then
        unzip_out=$(7z x vsphere-plugin.zip -o"${extract_dir}" -y 2>&1)
    elif command -v unzip &>/dev/null; then
        unzip_out=$(unzip -o vsphere-plugin.zip -d "${extract_dir}" 2>&1)
    else
        rm -f vsphere-plugin.zip
        _err "Failed to unzip kubectl-vsphere plugin: neither 7z nor unzip is available"
        return 1
    fi
    if [[ ${?} -ne 0 ]]; then
        local zip_size
        zip_size=$(wc -c < vsphere-plugin.zip 2>/dev/null || echo "unknown")
        rm -f vsphere-plugin.zip
        _err "Failed to unzip kubectl-vsphere plugin (zip size: ${zip_size} bytes): ${unzip_out}"
        return 1
    fi

    rm -f vsphere-plugin.zip
    export PATH="${extract_dir}/bin:${PATH}"
    # When not sourced, emit PATH so the caller's shell gets it too.
    # Use a literal $PATH so the user's current PATH is spliced in at eval
    # time rather than the subprocess's expanded copy.
    if [[ "${_SOURCED}" == "false" ]]; then
        printf 'export PATH=%q:$PATH\n' "${extract_dir}/bin"
    fi
    _log "kubectl-vsphere available at ${extract_dir}/bin"
}

# ---------------------------------------------------------------------------
# _probe_gateway_ssh <host>
#
# Tries vc_root_old_password then vc_root_password against the gateway VM.
# Writes _gw_password into the caller's scope (via dynamic scoping) on success,
# or returns 1 if neither password works.
# ---------------------------------------------------------------------------
_probe_gateway_ssh() {
    local -r host="$1"
    _gw_password=""

    local pw
    for pw in "${vc_root_old_password:-}" "${vc_root_password}"; do
        [[ -z "${pw}" ]] && continue
        if sshpass -p "${pw}" ssh -T "${_SSH_OPTS[@]}" -o ConnectTimeout=5 \
                "root@${host}" "echo ok" >/dev/null 2>&1; then
            _gw_password="${pw}"
            _log "Gateway SSH authenticated"
            return 0
        fi
    done
    _warn "Could not authenticate to gateway VM — skipping proxy and pykmip install"
    return 1
}

# ---------------------------------------------------------------------------
# _enable_gateway_tcp_forwarding <host> <password>
#
# Ensures sshd on the gateway VM allows TCP forwarding, restarting sshd only
# when a change was needed, and verifies the effective setting with sshd -T.
# The first occurrence of a keyword wins in sshd_config, so existing
# AllowTcpForwarding lines are rewritten in place and, when there are none, the
# directive is prepended ahead of any Match blocks. Returns 1 if the effective
# setting is still not "yes".
# ---------------------------------------------------------------------------
_enable_gateway_tcp_forwarding() {
    local -r host="$1" password="$2"
    local -r remote_script='
set -e
cfg=/etc/ssh/sshd_config
effective() { sshd -T 2>/dev/null | grep -qix "allowtcpforwarding yes"; }
if effective; then exit 0; fi
if grep -qiE "^[[:space:]]*#?[[:space:]]*AllowTcpForwarding" "$cfg"; then
  sed -i -E "s/^[[:space:]]*#?[[:space:]]*AllowTcpForwarding.*/AllowTcpForwarding yes/I" "$cfg"
else
  sed -i "1i AllowTcpForwarding yes" "$cfg"
fi
sshd -t
systemctl restart sshd
for _ in 1 2 3 4 5 6 7 8 9 10; do
  if effective; then echo changed; exit 0; fi
  sleep 1
done
exit 1
'
    _log "Ensuring SSH TCP forwarding is enabled on gateway VM..."
    local out
    if ! out=$(sshpass -p "$password" ssh -T "${_SSH_OPTS[@]}" "root@$host" \
            "bash -s" <<<"$remote_script" 2>&1); then
        _err "Could not enable AllowTcpForwarding on gateway VM $host: $out"
        return 1
    fi
    if [[ "$out" == *changed* ]]; then
        # Give the restarted sshd a moment before anything connects to it.
        sleep 5
        _log "✓ Enabled AllowTcpForwarding on gateway VM"
    else
        _log "✓ AllowTcpForwarding already enabled on gateway VM"
    fi
}

# ---------------------------------------------------------------------------
# _setup_kms_providers <script_dir> <govc_url> <cidr> <gw_password> <mode>
#
# Configures KMS key providers on vCenter.
# mode "full"        → pykmip install + gce2e-standard (KMIP) + gce2e-native
# mode "native-only" → gce2e-native only (no pykmip / gateway VM required)
# ---------------------------------------------------------------------------
_setup_kms_providers() {
    local -r script_dir="$1" govc_url="$2" cidr="$3" gw_password="$4" mode="$5"

    _log "Setting up KMS key providers (${mode})..."
    if [[ "${mode}" == "full" ]]; then
        if GOVC_USERNAME="${vc_vim_username}" GOVC_PASSWORD="${vc_vim_password}" \
                GATEWAY_VM_PASSWORD="${gw_password}" \
                "${script_dir}/kms.sh" install "${govc_url}" "${cidr}" >&2; then
            _log "✓ KMS: gce2e-standard (KMIP) + gce2e-native configured"
        else
            _err "KMS setup failed: kms.sh install did not configure gce2e-standard and gce2e-native (see the kms.sh log lines above)"
            return 1
        fi
    else
        if GOVC_USERNAME="${vc_vim_username}" GOVC_PASSWORD="${vc_vim_password}" \
                "${script_dir}/kms.sh" setup "${govc_url}" "${cidr}" >&2; then
            _log "✓ KMS: gce2e-native configured"
        else
            _err "KMS setup failed: kms.sh setup did not configure gce2e-native (see the kms.sh log lines above)"
            return 1
        fi
    fi
}

# ---------------------------------------------------------------------------
# _setup_gateway_and_proxy <script_dir>
#
# Uses govc to discover the external-gateway VM, probes its SSH password,
# applies a DNS fix for the Broadcom package mirror, installs the squid
# proxy, and exports HTTP_PROXY / related variables.
#
# Always finishes by calling _setup_kms_providers (full or native-only).
# Reads: vc_url, vc_vim_*, vc_root_*, wcp_ip (from _main via dynamic scoping).
# ---------------------------------------------------------------------------
_setup_gateway_and_proxy() {
    local -r script_dir="$1"
    # mgmt_cidr / mgmt_ip_prefix come from _main (dynamic scoping): 10.0.0.0/8
    # normally, the isolated network's /24 on an isolated testbed.

    if ! command -v govc >/dev/null 2>&1; then
        _warn "Skipping gateway/proxy and KMS setup: govc not found in PATH"
        return 0
    fi

    local -r govc_url="${vc_vim_username}:${vc_vim_password}@${vc_url}"
    _export GOVC_URL      "${govc_url}"
    _export GOVC_INSECURE "true"

    # Prefer a dedicated PyKMIP server supplied via testbedInfo.json (nimbus
    # genericVm entry, type == "PyKMIPServer") over installing pykmip on the
    # external gateway VM. When present, kms.sh installs/configures against
    # that host directly and gce2e-standard is available regardless of
    # whether the gateway VM itself is reachable.
    local kms_mode="native-only"
    if [[ -n "${pykmip_ip:-}" ]]; then
        _export PYKMIP_HOST_IP       "${pykmip_ip}"
        _export PYKMIP_HOST_USERNAME "${pykmip_username}"
        _export PYKMIP_HOST_PASSWORD "${pykmip_password}"
        _log "Using dedicated PyKMIP server from testbedInfo.json: ${pykmip_ip}"
        kms_mode="full"
    fi

    _log "Discovering gateway VM via govc..."
    local gateway_ip
    gateway_ip=$(GOVC_USERNAME="${vc_vim_username}" GOVC_PASSWORD="${vc_vim_password}" \
        "${script_dir}/proxy.sh" gateway "${vc_url}" "${mgmt_cidr}" 2>&1 \
        | grep "^${mgmt_ip_prefix//./\\.}" | grep -E "^[0-9.]+$" | head -1 || true)

    if [[ -z "${gateway_ip:-}" || "${gateway_ip}" == "null" ]]; then
        _warn "Could not find gateway VM (may not be a VDS testbed)"
        _setup_kms_providers "${script_dir}" "${govc_url}" "${mgmt_cidr}" "" "${kms_mode}" || return
        return 0
    fi

    _log "Gateway VM IP: ${gateway_ip}"

    local _gw_password=""
    if ! _probe_gateway_ssh "${gateway_ip}"; then
        _setup_kms_providers "${script_dir}" "${govc_url}" "${mgmt_cidr}" "" "${kms_mode}" || return
        return 0
    fi

    # Fix DNS for packages.vcfd.broadcom.net on the gateway VM.
    # The gateway's systemd-resolved has a known TCP-mode bug that breaks pip's
    # access to the internal Broadcom package mirror when resolving this host.
    local -r pkg_host="packages.vcfd.broadcom.net"
    local pkg_ip
    pkg_ip=$(sshpass -p "${_gw_password}" ssh -T "${_SSH_OPTS[@]}" \
        "root@${gateway_ip}" \
        "getent hosts ${pkg_host} 2>/dev/null | awk '{print \$1}' | head -1 || \
         python3 -c \"import socket; print(socket.gethostbyname('${pkg_host}'))\" 2>/dev/null || \
         true" 2>/dev/null || true)
    if [[ -n "${pkg_ip}" ]]; then
        local hosts_entry="${pkg_ip} ${pkg_host}"
        hosts_entry+=" vsphere-docker-virtual.${pkg_host}"
        hosts_entry+=" wcp-gc-docker-local.${pkg_host}"
        hosts_entry+=" vsphere-docker-dev-local.${pkg_host}"
        hosts_entry+=" vcf-kubernetes-service-dev-docker-local.${pkg_host}"
        sshpass -p "${_gw_password}" ssh -T "${_SSH_OPTS[@]}" "root@${gateway_ip}" \
            "sed -i '/${pkg_host}/d' /etc/hosts && echo '${hosts_entry}' >> /etc/hosts" \
            && _log "✓ DNS fix applied on gateway VM (${pkg_host} → ${pkg_ip})" \
            || _warn "Could not apply DNS fix on gateway VM"
    else
        _warn "Could not resolve ${pkg_host} on gateway VM — skipping DNS fix"
    fi

    # E2E specs reach VMs on VDS testbeds by tunnelling SSH through the gateway
    # VM (and Packer uses it as a bastion), which requires AllowTcpForwarding.
    # Enable it once here so specs never have to modify the gateway's sshd.
    _enable_gateway_tcp_forwarding "${gateway_ip}" "${_gw_password}" || return

    _log "Installing squid proxy on gateway VM..."
    GOVC_USERNAME="${vc_vim_username}" GOVC_PASSWORD="${vc_vim_password}" \
        GATEWAY_VM_PASSWORD="${_gw_password}" \
        "${script_dir}/proxy.sh" install "${vc_url}" "${mgmt_cidr}" >&2

    # Export proxy variables.  Tests that use HTTP_PROXY only need the gateway
    # IP for direct SSH (port 22) — they do not connect through squid (3128).
    # The runner's subnet is firewalled from 3128 even when squid is healthy,
    # so gating on nc to 3128 would give false negatives.
    if [[ "${_ISO_STARTED}" == "true" ]]; then
        # Isolated: the runner already reaches everything through the jumphost
        # tunnel (ALL_PROXY/NO_PROXY set by isolated.sh), so the gateway is not
        # used as the proxy address. GATEWAY_IP is the SSH identity of the
        # external gateway VM (guest access).
        # HTTP clients need an HTTP CONNECT proxy for Kubernetes streaming
        # (exec/attach/port-forward), which SOCKS cannot carry. Reuse the Squid
        # just installed on the gateway via a forward on the tunnel.
        if ! _iso_add_http_proxy "${gateway_ip}" 3128 "${vc_url}"; then
            _warn "Isolated: kubectl exec/attach/port-forward will NOT work (HTTP(S)_PROXY stays ${HTTPS_PROXY:-unset}); REST calls still do"
        fi
    else
        local no_proxy_val="localhost,127.0.0.1,${vc_url},${SUPERVISOR_CLUSTER_IP:-}"
        _export HTTP_PROXY          "${gateway_ip}:3128"
        _export HTTPS_PROXY         "${gateway_ip}:3128"
        _export NO_PROXY            "${no_proxy_val}"
        _export no_proxy            "${no_proxy_val}"
        _log "✓ HTTP_PROXY=${gateway_ip}:3128  NO_PROXY=${no_proxy_val}"
    fi
    _export GATEWAY_IP          "${gateway_ip}"
    _export GATEWAY_VM_USERNAME "${GATEWAY_VM_USERNAME:-root}"
    _export GATEWAY_VM_PASSWORD "${_gw_password}"

    # An isolated testbed's gateway VM has no general internet access, so
    # installing PyKMIP on it only works when pip is pointed at a reachable
    # mirror (PIP_INDEX_URL) or a dedicated PyKMIP VM exists. Otherwise skip the
    # KMIP provider up front rather than retrying a doomed install.
    local final_kms_mode="full"
    if [[ "${_ISO_STARTED}" == "true" && -z "${pykmip_ip:-}" && -z "${PIP_INDEX_URL:-}" ]]; then
        _warn "Isolated testbed: skipping the gce2e-standard (KMIP) provider; set PIP_INDEX_URL to a PyPI mirror reachable from the gateway VM to enable it"
        final_kms_mode="native-only"
    fi
    _setup_kms_providers "${script_dir}" "${govc_url}" "${mgmt_cidr}" "${_gw_password}" "${final_kms_mode}"
}

# ---------------------------------------------------------------------------
# _setup_e2e <script_dir>
#
# Orchestrates the --e2e steps: kubectl-vsphere install, gateway/proxy setup,
# and KMS key provider configuration.
# ---------------------------------------------------------------------------
_setup_e2e() {
    local -r script_dir="$1"
    _log "=== E2E Testbed Setup ==="
    if ! _retry_with_backoff "${_KUBECTL_VSPHERE_RETRY_ATTEMPTS}" "${_KUBECTL_VSPHERE_RETRY_INITIAL_DELAY}" \
            "Install kubectl-vsphere" _setup_kubectl_vsphere; then
        _err "Failed to install kubectl-vsphere after ${_KUBECTL_VSPHERE_RETRY_ATTEMPTS} attempts"
        return 1
    fi
    _setup_gateway_and_proxy "${script_dir}" || return
    _log "=== E2E Testbed Setup Complete ==="
}

# ---------------------------------------------------------------------------
# _main
#
# Parses arguments, runs the setup pipeline, and prints a summary.
# All "pipeline state" variables (testbed_data, vc_*, wcp_*, etc.) are
# declared local here so sub-functions can share them via dynamic scoping
# without leaking them into the caller's environment.
# ---------------------------------------------------------------------------
_main() {
    local testbed_source="" enable_e2e=false

    while [[ $# -gt 0 ]]; do
        case "$1" in
            --e2e)    enable_e2e=true; shift ;;
            --help|-h)
                cat >&2 <<'EOF'
Usage: setup-testbed-env.sh TESTBED_SOURCE [OPTIONS]

Arguments:
  TESTBED_SOURCE  Path to a local testbedinfo.json file or an HTTP(S) URL

Options:
  --e2e       Also export KUBECONFIG as E2E_KUBECONFIG_PATH, install
              kubectl-vsphere, set up the squid HTTP proxy, and configure
              KMS key providers
  -h, --help  Show this help and exit

Examples:
  # Print export lines to stdout (copy/paste or eval):
  ./hack/e2e/setup-testbed-env.sh ./testbedinfo.json
  eval "$(./hack/e2e/setup-testbed-env.sh ./testbedinfo.json)"

  # Source into the current shell:
  source ./hack/e2e/setup-testbed-env.sh ./testbedinfo.json
  source ./hack/e2e/setup-testbed-env.sh ./testbedinfo.json --e2e
EOF
                return 0
                ;;
            -*) _err "Unknown option: $1 (use --help)"; return 1 ;;
            *)  testbed_source="$1"; shift ;;
        esac
    done

    _log "=== VM Operator E2E Testbed Environment Setup ==="

    if [[ -z "${testbed_source}" ]]; then
        _err "Testbed source is required."
        _err "Usage: setup-testbed-env.sh TESTBED_SOURCE [--e2e]"
        return 1
    fi

    # Pipeline state: shared with sub-functions via dynamic scoping.
    local testbed_data="" testbed_info=""
    local vc_url="" vc_root_password="" vc_root_old_password=""
    local vc_root_username="" vc_vim_username="" vc_vim_password=""
    local wcp_ip="" wcp_ip_primary="" wcp_password=""
    local mgmt_ip_prefix="10." mgmt_cidr="10.0.0.0/8"
    local pykmip_ip="" pykmip_username="" pykmip_password=""

    _load_testbed "${testbed_source}"  || return
    _parse_vc_credentials              || return
    _parse_pykmip_server
    _export_common_vars
    _reset_isolated_state
    _setup_isolated_connectivity "${testbed_source}" || return
    _fetch_supervisor_access "${enable_e2e}" || return

    # Export WCP/supervisor under both naming conventions used in the test suite.
    _export WCP_IP                  "${wcp_ip}"
    _export WCP_PASSWORD            "${wcp_password}"
    _export SUPERVISOR_CLUSTER_IP   "${wcp_ip}"
    _export SUPERVISOR_CLUSTER_PASSWORD "${wcp_password}"

    if [[ "${enable_e2e}" == "true" ]]; then
        # Resolve the directory containing this script so we can find siblings
        # (proxy.sh, kms.sh).
        local script_dir
        script_dir="$(_find_sibling_script_dir "proxy.sh")"
        _setup_e2e "${script_dir}" || return
    fi

    # ------------------------------------------------------------------
    # Summary
    # ------------------------------------------------------------------
    _log ""
    _log "=== Setup Complete ==="
    _log "Source:    ${testbed_source}"
    if [[ "${enable_e2e}" == "true" ]]; then
        _log "E2E setup: enabled"
    else
        _log "E2E setup: disabled (pass --e2e to enable)"
    fi

    if [[ "${_SOURCED}" == "false" ]]; then
        _log ""
        _log "The export lines above have been printed to stdout."
        _log "Apply with:  eval \"\$(${0} ${testbed_source}${enable_e2e:+ --e2e})\""
    else
        _log ""
        _log "  VC_URL / VCSA_IP:           ${VC_URL}"
        _log "  VC_ROOT_USERNAME:           ${VC_ROOT_USERNAME}"
        _log "  VC_VIM_USERNAME (govc):     ${VC_VIM_USERNAME}"
        _log "  NETWORK:                    ${NETWORK}"
        _log "  KUBECONFIG:                 ${KUBECONFIG:-not set}"
        _log "  E2E_KUBECONFIG_PATH:        ${E2E_KUBECONFIG_PATH:-not set}"
        _log "  SUPERVISOR_CLUSTER_IP:      ${SUPERVISOR_CLUSTER_IP}"
        _log "  HTTP_PROXY:                 ${HTTP_PROXY:-not set}"
        _log "  GATEWAY_IP:                 ${GATEWAY_IP:-not set}"
    fi
    _log ""
}

# ---------------------------------------------------------------------------
# Entry point.
# Call _main and propagate its exit status correctly whether this script is
# being sourced or executed directly.
# ---------------------------------------------------------------------------
# Capture _main's exit status before reporting the failure: $? would otherwise
# be the status of _report_setup_failure, which is 0 even when _main failed.
if [[ "${_SOURCED}" == "true" ]]; then
    _main "$@" || { _main_rc=$?; _report_setup_failure; return "${_main_rc}"; }
else
    _main "$@" || { _main_rc=$?; _report_setup_failure; exit "${_main_rc}"; }
fi
