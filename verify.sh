#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$ROOT"

suite="all"
if [[ "${1:-}" == "--suite" ]]; then
  suite="${2:?usage: verify.sh --suite <name>}"
fi

run_gofmt() {
  unfmt="$(gofmt -l .)"
  if [[ -n "$unfmt" ]]; then
    echo "gofmt needed on:" >&2
    echo "$unfmt" >&2
    exit 1
  fi
}

run_vet() {
  go vet ./...
}

run_vet_darwin() {
  GOOS=darwin GOARCH=arm64 go vet ./...
  GOOS=darwin GOARCH=amd64 go vet ./...
}

run_unit() {
  go test -tags=kc_testhooks ./...
}

run_backend() {
  go test -tags=kc_testhooks ./internal/backend/... ./internal/resolve/...
}

run_keychain() {
  go test -tags=kc_testhooks ./internal/backend/keychain/...
}

run_clip() {
  go test -tags=kc_testhooks ./internal/clip/...
}

run_integration() {
  go test -tags=kc_testhooks ./internal/integration/...
}

run_docs() {
  for f in README.md HANDOFF.md AGENTS.md docs/contracts/*.md docs/guides/cloud-agent.md; do
    [[ -f "$f" ]] || { echo "missing $f" >&2; exit 1; }
  done
  bash -n "$ROOT/scripts/cloud-install.sh"
  bash -n "$ROOT/scripts/cloud-clone-ai-core.sh"
  bash -n "$ROOT/scripts/install.sh"
  bash -n "$ROOT/scripts/check-rules.sh"
  bash "$ROOT/scripts/check-rules.sh"
  python3 -B "$ROOT/scripts/check-docs.py" --self-test
  python3 -B "$ROOT/scripts/check-docs.py"
  python3 -B "$ROOT/scripts/audit-public.py" self-test
  python3 -B "$ROOT/scripts/release-supply-chain.py" self-test
  bash -n "$ROOT/scripts/verify-mcp-binary.sh"
  bash -n "$ROOT/scripts/otp-enroll.sh"
  bash "$ROOT/scripts/tests/test-otp-enroll.sh"
  bash "$ROOT/scripts/tests/test-device-debt.sh"
  python3 -B "$ROOT/scripts/tests/test-dev-cas-pilot.py"
  python3 -B "$ROOT/scripts/tests/test-dev-release-strict.py"
  python3 -B "$ROOT/scripts/tests/test-dev-cas-native-e2e.py"
  bash -n "$ROOT/scripts/verify-dev-release.sh"
  python3 -B "$ROOT/scripts/tests/test-ci-noqueue-source.py"
  python3 -B "$ROOT/scripts/tests/test-g4-free-release-contract.py"
}

run_policy() {
  local scan_status
  local pattern='AGE-SECRET-KEY-|ghp_[A-Za-z0-9]{20,}|sk-[A-Za-z0-9]{10,}'
  # rg is not installed on every runner/agent. Fall back to grep -E, skipping
  # .git and binary files so the scan stays useful without new tooling.
  if command -v rg >/dev/null 2>&1; then
    if rg -n "$pattern" --glob '!verify.sh' .; then
      echo "possible secret pattern in tree" >&2
      exit 1
    else
      scan_status=$?
    fi
  else
    if grep -rEnI --exclude=verify.sh --exclude-dir=.git --exclude-dir=dist "$pattern" .; then
      echo "possible secret pattern in tree" >&2
      exit 1
    else
      scan_status=$?
    fi
  fi
  if [[ "$scan_status" -ne 1 ]]; then
    echo "secret pattern scan failed (exit $scan_status)" >&2
    exit 1
  fi
}

run_release() {
  bash "$ROOT/scripts/lifecycle.sh" release
  for asset in bom.cdx.json THIRD-PARTY-NOTICES.txt; do
    [[ -f "$ROOT/dist/$asset" ]] || {
      echo "verify.sh: release asset missing: $asset" >&2
      exit 1
    }
  done
  python3 -B "$ROOT/scripts/release-supply-chain.py" verify --file "$ROOT/dist/bom.cdx.json"
  # Exercise the built Linux release binary, not just its Go unit-test source.
  # The smoke runs the artifact, so it must match the host architecture: an
  # amd64 binary on arm64 (or the reverse) needs emulation and is not native
  # acceptance.
  local bin=""
  case "$(uname -s)/$(uname -m)" in
    Linux/x86_64) bin=kc-linux-amd64 ;;
    Linux/aarch64 | Linux/arm64) bin=kc-linux-arm64 ;;
  esac
  if [[ -z "$bin" ]]; then
    echo "verify.sh: release smoke requires a native Linux host ($(uname -s)/$(uname -m)); artifacts were built but not executed" >&2
    exit 1
  fi
  bash "$ROOT/scripts/verify-mcp-binary.sh" "$ROOT/dist/$bin"
}

run_mac_smoke() {
  bash "$ROOT/scripts/mac-smoke.sh"
}

case "$suite" in
  all)
    run_docs
    run_policy
    run_gofmt
    run_vet
    run_vet_darwin
    run_unit
    run_release
    run_mac_smoke
    ;;
  docs) run_docs ;;
  policy) run_policy ;;
  unit)
    run_gofmt
    run_vet
    run_unit
    ;;
  backend)
    run_gofmt
    run_vet
    run_backend
    ;;
  keychain)
    run_keychain
    ;;
  clip)
    run_clip
    ;;
  integration)
    run_integration
    ;;
  release)
    run_release
    ;;
  mac-smoke)
    run_mac_smoke
    ;;
  *)
    echo "unknown suite: $suite" >&2
    exit 1
    ;;
esac

echo "verify.sh: suite=$suite ok"
