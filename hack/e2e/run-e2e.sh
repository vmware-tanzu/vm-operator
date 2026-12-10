#!/usr/bin/env bash

################################################################################
# Script: run-e2e.sh
# Description: Orchestrates E2E testing for vmservice using either the Ginkgo 
#              CLI or a precompiled test binary.
#
# Calling Context:
#   This script is designed to be called from the Makefile via the targets:
#     - 'make test-e2e-ginkgo' (uses ginkgo CLI)
#     - 'make test-e2e-prebuilt' (uses pre-compiled binary)
#
# Usage: ./run-e2e.sh [mode]
#        mode: "ginkgo" (default) - uses ginkgo CLI to compile and run.
#              "prebuilt" - executes an existing compiled test binary.
#
# Environment Variables (usually passed by Makefile):
#   TEST_FOCUS          - Regex to filter specific tests to run.
#   TEST_SKIP           - Regex to skip specific tests.
#   LABEL_FILTER        - Ginkgo label filter expression.
#   FLAKE_ATTEMPTS      - Number of times to retry flaky tests.
#   E2E_NAMESPACE       - The K8s namespace to target for testing.
#   GINKGO_TIMEOUT      - Ginkgo suite timeout (default: 2h). Ginkgo uses this to
#                         shut down gracefully and write the JUnit report. Set this
#                         below the CI container wall-clock limit so Ginkgo exits
#                         cleanly before the container scheduler kills the process.
#   ROOT_DIR            - Project root directory (defaults to ./).
#   GINKGO_BIN          - Path to the ginkgo executable (for ginkgo mode).
#   E2E_PREBUILT_BINARY - Path to the compiled test binary (for prebuilt mode).
#   E2E_ARTIFACT_FOLDER - Directory to store test results/logs.
#   TEST_CALLBACK_URL   - Optional HTTP endpoint to POST the overall result to
#                         once the run completes. No-op when unset.
################################################################################

set -o errexit
set -o nounset
set -o pipefail

# Source callback.sh for report_callback. Guarded (rather than an
# unconditional source) so a missing sibling file can't take down the whole
# script before any test output is produced; report_result below already
# no-ops when report_callback isn't defined.
_SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
if [ -f "${_SCRIPT_DIR}/callback.sh" ]; then
    # shellcheck source=./callback.sh
    source "${_SCRIPT_DIR}/callback.sh"
fi

# Isolated testbeds keep a jumphost tunnel open for the whole run (opened by
# setup-testbed-env.sh, owned by E2E_ISOLATED_STATE_DIR). It must outlive the
# tests and support-bundle collection. The pipeline (TEST_CALLBACK_URL set, one
# run per container) owns the tunnel and releases it on exit or interrupt. A
# local developer who sourced the setup script may run several make targets (or
# several at once) against one tunnel, so teardown is opt-in there: set
# E2E_STOP_TUNNEL=true, or run "hack/e2e/isolated.sh stop" when finished.
# Inert (no state dir) on ordinary testbeds.
if [ -f "${_SCRIPT_DIR}/isolated.sh" ]; then
    # shellcheck source=./isolated.sh
    source "${_SCRIPT_DIR}/isolated.sh"
fi
stop_isolated_tunnel() {
    if declare -F _iso_stop_tunnel >/dev/null 2>&1; then
        _iso_stop_tunnel || true
    fi
}
if [ "${E2E_STOP_TUNNEL:-${TEST_CALLBACK_URL:+true}}" = "true" ]; then
    trap stop_isolated_tunnel EXIT
fi

# An interrupt must not skip support-bundle collection or the result callback.
# Ctrl-C reaches the whole foreground process group, so Ginkgo gets it directly
# and shuts down gracefully (writing its report and running AfterSuite); these
# traps only record the signal so the script carries on with the bundle and
# callback once Ginkgo returns, and then exits with the conventional status
# (130/143). A trap on a signal sent to this script alone runs when the
# foreground command finishes.
E2E_SIGNAL_EXIT=0
trap 'E2E_SIGNAL_EXIT=130' INT
trap 'E2E_SIGNAL_EXIT=143' TERM

# parse_json_report reads a Ginkgo JSON report (written by --json-report) and
# emits a JSON array of per-test results suitable for the subtest_details field
# of a test callback payload. Each element has "testcasename" and "result".
# Ginkgo's report distinguishes a spec that was excluded by the label/focus
# filter (State "skipped" with no Failure) from one that called Skip() with a
# reason at runtime (State "skipped" with a non-empty Failure.Message) or was
# declared PIt/PDescribe (State "pending"); the former never executed at all
# and is out of scope for this run (e.g. a "core"-labeled spec when only
# "smoke" was requested), so it is dropped entirely rather than reported as
# "Not_Run" — including it would pad the denominator with specs this run
# never intended to touch, making an intentionally-scoped run (e.g. smoke
# only) look like most of the suite failed to execute. The latter two map to
# "SKIPPED" since they were in scope but a runtime decision skipped them.
# Any spec with a non-empty Failure.Message also gets a "syndrome" on its
# subtest_details entry — the callback API's per-subtest field for a short
# synopsis of why it failed or was skipped. This covers both failed specs
# (the assertion/error message) and runtime-skipped specs (the Skip()
# reason, e.g. "feature flag XYZ disabled"), giving a skip a propagated
# reason instead of a bare "SKIPPED" with no context. Failure.Message is
# Gomega's/Ginkgo's full output (often an object diff or YAML dump running
# well past 1024 characters), so it is truncated to 1024 characters as a
# hygiene measure matching the top-level "syndrome" field's documented cap,
# even though the per-subtest field itself has no server-enforced length
# limit.
parse_json_report() {
    local json_file="${1}"
    jq '[.[0].SpecReports[] |
        select(.State != "skipped" or (.Failure != null and .Failure.Message != "")) |
        ((.ContainerHierarchyTexts + [.LeafNodeText]) | map(select(. != "")) | join(" ")) as $fulltext |
        ("[" + .LeafNodeType + "]" + (if $fulltext != "" then " " + $fulltext else "" end)
            + (if (.LeafNodeLabels | length) > 0 then " [" + (.LeafNodeLabels | join(", ")) + "]" else "" end)
        ) as $name |
        {
            testcasename: $name,
            result: (
                if .State == "failed" then "FAIL"
                elif .State == "passed" then "PASS"
                elif .State == "pending" then "SKIPPED"
                elif .State == "skipped" then "SKIPPED"
                else "INVALID"
                end
            )
        } + (if (.Failure.Message // "") != ""
             then {syndrome: (.Failure.Message[0:1024])}
             else {} end)
    ]' "${json_file}"
}

# report_result reports the overall pass/fail and per-test breakdown via
# report_callback (see callback.sh). Set TEST_CALLBACK_URL in the environment
# to enable reporting; when unset the callback is a no-op (safe for local
# runs).
report_result() {
    local exit_code="${1}"
    local json_report="${2:-}"

    if [ -z "${TEST_CALLBACK_URL:-}" ]; then
        return 0
    fi

    local result
    if [ "${exit_code}" -eq 0 ]; then
        result="Passed"
    else
        result="Failed"
    fi

    # Build per-test breakdown from the JSON report when available
    local subtest_details="[]"
    if [ -f "${json_report}" ]; then
        subtest_details=$(parse_json_report "${json_report}") || subtest_details="[]"
    fi

    # Build a top-level syndrome from the failed subtests' own syndromes, so
    # the overall result carries a short synopsis instead of a bare Failed.
    local syndrome=""
    if [ "${result}" = "Failed" ]; then
        syndrome=$(printf '%s' "${subtest_details}" | jq -r '
            [.[] | select(.result == "FAIL") | (.testcasename + ": " + (.syndrome // "no failure message"))] | join("; ")
        ')
    fi

    if declare -F report_callback >/dev/null 2>&1; then
        report_callback "${result}" "${syndrome}" "${subtest_details}"
    else
        echo "[run-e2e] WARNING: report_callback unavailable (callback.sh not found); skipping callback" >&2
    fi
}

# Inputs from Environment
MODE="${1:-ginkgo}" 
GINKGO_BIN="${GINKGO_BIN:-ginkgo}"
PREBUILT_BIN="${E2E_PREBUILT_BINARY:-}"
ROOT_DIR="${ROOT_DIR:-./}"
ARTIFACT_FOLDER="${E2E_ARTIFACT_FOLDER:-test_logs}"
REPORT_DIR="${ARTIFACT_FOLDER}"
# Ginkgo suite-level timeout. Ginkgo shuts down gracefully when this elapses,
# writing the JSON report and running AfterSuite cleanup before exiting.
# Keep this below the CI container wall-clock limit so the report is written
# before the container scheduler force-kills the process.
GINKGO_TIMEOUT="${GINKGO_TIMEOUT:-2h}"

# See "Optionally collect a WCP support bundle" below.
COLLECT_SUPPORT_BUNDLE_MODE="${COLLECT_SUPPORT_BUNDLE_MODE:-off}"

# Disable color output in CI env.
export GINKGO_NO_COLOR=${TEST_CALLBACK_URL:+TRUE}

# Define the flag prefix based on mode
# Prebuilt binaries require the "--ginkgo." prefix for ginkgo-specific flags
PREFIX=""
[ "$MODE" = "prebuilt" ] && PREFIX="ginkgo."

# 1. Initialize Ginkgo Args with verbosity, timeout, and json-report
# Logic: --[ginkgo.]v --[ginkgo.]timeout=... --[ginkgo.]json-report=...
GINKGO_ARGS=("--${PREFIX}v" "--${PREFIX}timeout=${GINKGO_TIMEOUT}" "--${PREFIX}json-report=${REPORT_DIR}/report.json")

# 2. Map Environment Variables to Ginkgo Flags
# Syntax: "ENV_VAR_NAME:flag-name"
FLAG_MAP=(
    "TEST_FOCUS:focus"
    "TEST_SKIP:skip"
    "LABEL_FILTER:label-filter"
    "FLAKE_ATTEMPTS:flake-attempts"
)

for pair in "${FLAG_MAP[@]}"; do
    ENV_VAR="${pair%%:*}"
    FLAG_NAME="${pair##*:}"
    
    # Check if the environment variable is set and not empty
    if [ -n "${!ENV_VAR:-}" ]; then
        GINKGO_ARGS+=("--${PREFIX}${FLAG_NAME}=${!ENV_VAR}")
    fi
done

# 3. Handle E2E Namespace
if [ -n "${E2E_NAMESPACE:-}" ]; then
    export E2E_NAMESPACE
fi

# 4. Define E2E specific arguments
E2E_ARGS="-e2e.e2e-config=${ROOT_DIR}test/e2e/vmservice/config/wcp.yaml -e2e.artifactFolder=${ARTIFACT_FOLDER}"

# 5. Execute (capture exit code so we can report it before exiting)
E2E_EXIT=0
if [ "$MODE" = "prebuilt" ]; then
    echo "Running E2E tests (prebuilt: $PREBUILT_BIN)..."
    echo "$PREBUILT_BIN $E2E_ARGS ${GINKGO_ARGS[*]}"
    # shellcheck disable=SC2086
    "$PREBUILT_BIN" $E2E_ARGS "${GINKGO_ARGS[@]}" || E2E_EXIT=$?
else
    echo "Running E2E tests (ginkgo CLI)..."
    echo "$GINKGO_BIN ${GINKGO_ARGS[*]} ./test/e2e/vmservice/... -- $E2E_ARGS"
    # shellcheck disable=SC2086
    "$GINKGO_BIN" "${GINKGO_ARGS[@]}" ./test/e2e/vmservice/... -- $E2E_ARGS || E2E_EXIT=$?
fi

# 6. Optionally collect a WCP support bundle from this suite's own pod,
# right after its tests finish, instead of waiting on a separate downstream
# job once every suite in the pipeline is done. Off by default (e.g. local
# runs); CI sets COLLECT_SUPPORT_BUNDLE_MODE via e2e job env_vars.
#   off         - never collect (default)
#   on-failure  - collect only when E2E_EXIT is non-zero
#   always      - collect regardless of outcome
if [ "${COLLECT_SUPPORT_BUNDLE_MODE}" = "always" ] || \
   { [ "${COLLECT_SUPPORT_BUNDLE_MODE}" = "on-failure" ] && [ "${E2E_EXIT}" -ne 0 ]; }; then
    if [ -n "${TESTBED_DATA_URL:-}" ] && [ -f "${_SCRIPT_DIR}/collect-support-bundle.sh" ]; then
        echo "[run-e2e] Collecting support bundle (COLLECT_SUPPORT_BUNDLE_MODE=${COLLECT_SUPPORT_BUNDLE_MODE})..."
        "${_SCRIPT_DIR}/collect-support-bundle.sh" --testbed-blob-url "${TESTBED_DATA_URL}" --output-dir "${ARTIFACT_FOLDER}" \
            || echo "[run-e2e] WARNING: support bundle collection failed; continuing" >&2
    else
        echo "[run-e2e] WARNING: COLLECT_SUPPORT_BUNDLE_MODE=${COLLECT_SUPPORT_BUNDLE_MODE} but TESTBED_DATA_URL is unset; skipping" >&2
    fi
fi

# 7. Save the isolated-testbed tunnel log (no-op on ordinary testbeds) into the
# artifacts. It shows whether and when the jumphost tunnel reconnected, which
# explains SSH and API failures that are otherwise only seen as an EOF. It is
# copied before the callback, which tells UTS the pod's work is complete.
if declare -F _iso_save_log >/dev/null 2>&1; then
    _iso_save_log "${ARTIFACT_FOLDER}"
fi

# 8. Report result last, once bundle collection (if any) is done, since the
# callback tells UTS the pod's work is complete.
report_result "${E2E_EXIT}" "${REPORT_DIR}/report.json"

# 9. Propagate the test suite's own exit code — bundle collection above never
# affects it — or the interrupt status if the run was interrupted.
if [ "${E2E_SIGNAL_EXIT}" -ne 0 ]; then
    exit "${E2E_SIGNAL_EXIT}"
fi
exit "${E2E_EXIT}"
