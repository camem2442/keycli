#!/usr/bin/env bash
# Store or serve an authenticator (TOTP) enrollment step for an approved account.
#
# The setup key and the derived code are secrets. This script never prints
# either one: `store` reads the clipboard, normalizes Base32, hands the seed to
# `kc set` on stdin and clears the clipboard; `check` writes a fresh code to the
# clipboard so a human can paste it into the provider's verification field.
#
#   scripts/otp-enroll.sh store accounts.google.com-NAME.otp
#   scripts/otp-enroll.sh check accounts.google.com-NAME.otp
#
# Environment (tests override these):
#   KC                    kc binary (default: kc)
#   OTP_ENROLL_PASTE      clipboard read (default: pbpaste)
#   OTP_ENROLL_COPY       clipboard write (default: pbcopy)
set -euo pipefail

KC="${KC:-kc}"
PASTE="${OTP_ENROLL_PASTE:-pbpaste}"
COPY="${OTP_ENROLL_COPY:-pbcopy}"

fail() { echo "otp-enroll: $*" >&2; exit 1; }

usage() {
  cat <<'USAGE'
usage: otp-enroll.sh store NAME   store a Base32 setup key from the clipboard
       otp-enroll.sh check NAME   put a fresh code on the clipboard

The value is never printed. `store` refuses anything that is not Base32 after
whitespace and dash removal, and clears the clipboard only after a successful
save. `check` puts the code on the clipboard and reports its length only.
USAGE
}

clear_clipboard() {
  printf '' | "$COPY" >/dev/null 2>&1 || fail "the clipboard could not be cleared"
}

normalize() {
  printf '%s' "$1" | tr -d '[:space:]-' | tr '[:lower:]' '[:upper:]'
}

is_base32() {
  case "$1" in
    *[!A-Z2-7]*) return 1 ;;
  esac
  return 0
}

store() {
  local name="$1" raw clean len
  [ -n "$name" ] || fail "NAME is required"
  raw="$("$PASTE")" || fail "the clipboard could not be read"
  clean="$(normalize "$raw")"
  len="${#clean}"
  is_base32 "$clean" || fail "the clipboard is not a Base32 setup key; nothing stored"
  [ "$len" -ge 16 ] && [ "$len" -le 64 ] \
    || fail "the setup key has an unexpected length; nothing stored"
  if ! printf '%s' "$clean" | "$KC" set "$name" --kind otp; then
    fail "kc set failed; the clipboard was left untouched"
  fi
  clear_clipboard
  echo "stored $name ($len Base32 chars); clipboard cleared"
}

check() {
  local name="$1" code
  [ -n "$name" ] || fail "NAME is required"
  code="$("$KC" otp "$name" --stdout)" || fail "no code for $name"
  case "$code" in
    *[!0-9]*) fail "the code is not numeric; nothing copied" ;;
  esac
  [ "${#code}" -ge 6 ] && [ "${#code}" -le 8 ] \
    || fail "the code has an unexpected length; nothing copied"
  printf '%s' "$code" | "$COPY" >/dev/null 2>&1 || fail "the clipboard could not be written"
  echo "code for $name is on the clipboard (${#code} digits, rotates in 30s)"
}

case "${1:-}" in
  store) shift; store "${1:-}" ;;
  check) shift; check "${1:-}" ;;
  -h|--help|help) usage ;;
  *) usage >&2; exit 2 ;;
esac
