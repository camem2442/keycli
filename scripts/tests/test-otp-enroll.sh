#!/usr/bin/env bash
# Tests for scripts/otp-enroll.sh. The value and the code must never reach
# stdout, and a rejected clipboard must survive so the human keeps their copy.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
SCRIPT="$ROOT/scripts/otp-enroll.sh"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

clip="$WORK/clip"
kc_calls="$WORK/kc-calls"
seed_written="$WORK/seed"

: >"$clip"
: >"$kc_calls"
cat >"$WORK/kc" <<FAKE
#!/usr/bin/env bash
set -eu
case "\$1" in
  set)
    name="\$2"; shift 2
    [ "\${1:-}" = "--kind" ] || { echo "missing --kind" >&2; exit 9; }
    [ "\${2:-}" = "otp" ] || { echo "wrong kind" >&2; exit 9; }
    cat >"$seed_written"
    printf 'set %s\n' "\$name" >>"$kc_calls"
    ;;
  otp)
    cat "$WORK/\$2.code" ;;
  *) echo "unexpected kc \$*" >&2; exit 9 ;;
esac
FAKE
chmod +x "$WORK/kc"

export KC="$WORK/kc"
export OTP_ENROLL_PASTE="$WORK/paste"
export OTP_ENROLL_COPY="$WORK/copy"
cat >"$WORK/paste" <<'FAKE'
#!/usr/bin/env bash
cat "$OTP_TEST_CLIP"
FAKE
cat >"$WORK/copy" <<'FAKE'
#!/usr/bin/env bash
cat >"$OTP_TEST_CLIP"
FAKE
chmod +x "$WORK/paste" "$WORK/copy"
export OTP_TEST_CLIP="$clip"

run() { bash "$SCRIPT" "$@"; }
failures=0
check() {
  local label="$1"; shift
  if "$@"; then
    echo "ok   $label"
  else
    echo "FAIL $label" >&2
    failures=$((failures + 1))
  fi
}

# store: a spaced, lowercase key is normalized, saved, and the clipboard cleared.
printf 'abcd efgh ijkl mnop qrst uvwx yz23 4567' >"$clip"
out="$(run store accounts.example.com-lab.otp)"
check "store reports no key" test "$(printf '%s' "$out" | grep -c 'ABCDEFGH')" -eq 0
check "store normalized to 32 chars" test "$(cat "$seed_written")" = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"
check "store cleared the clipboard" test -z "$(cat "$clip")"
check "store recorded one set" test "$(wc -l <"$kc_calls" | tr -d ' ')" -eq 1

# store: a URL is refused and the clipboard is left for the human.
: >"$kc_calls"
printf 'https://example.com/not-a-key' >"$clip"
if run store accounts.example.com-lab.otp >/dev/null 2>&1; then
  echo "FAIL store accepted a URL" >&2; failures=$((failures + 1))
else
  echo "ok   store refused a URL"
fi
check "refused URL keeps the clipboard" test -f "$clip"
check "refused URL made no kc call" test ! -s "$kc_calls"

# store: invalid Base32 and a short key are refused.
printf 'abcd efgh ijkl mnop 0000' >"$clip"
check "store refused non-Base32" bash -c "! bash '$SCRIPT' store n >/dev/null 2>&1"
printf 'abcd' >"$clip"
check "store refused a short key" bash -c "! bash '$SCRIPT' store n >/dev/null 2>&1"

# check: the code goes to the clipboard and only its length is printed.
printf '123456' >"$WORK/code"
printf '123456' >"$WORK/accounts.example.com-lab.otp.code"
out="$(run check accounts.example.com-lab.otp)"
check "check copied the code" test "$(cat "$clip")" = "123456"
check "check hid the code" test "$(printf '%s' "$out" | grep -c '123456')" -eq 0
check "check reported the length" test "$(printf '%s' "$out" | grep -c '6 digits')" -eq 1

# check: a non-numeric code is refused and the clipboard is unchanged.
printf '%s' '------' >"$WORK/code"
printf '%s' '------' >"$WORK/numeric.otp.code"
printf 'keep-me' >"$clip"
check "check refused a non-numeric code" bash -c "! bash '$SCRIPT' check numeric.otp >/dev/null 2>&1"
check "refused code keeps the clipboard" test "$(cat "$clip")" = "keep-me"

if [ "$failures" -ne 0 ]; then
  echo "otp-enroll: $failures failure(s)" >&2
  exit 1
fi
echo "otp-enroll: 14 checks passed"
