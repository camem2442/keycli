# Exchanging with Apple Passwords CSV

`kc` exchanges secrets with the Apple Passwords app **only via CSV files**. The app has no
CLI or scripting interface (`sdef` -192), and there is no iCloud web Passwords app. Both
directions produce a plaintext file, so an explicit approval flag is required.

## Format

| Column | Content |
|---|---|
| `Title` | kc uses the secret name |
| `URL` | URL of `--kind login` items (an empty cell otherwise) |
| `Username` | Username of `--kind login` items (an empty cell otherwise) |
| `Password` | Secret value |
| `Notes` | note of the file store |
| `OTPAuth` | If a `kind=otp` item (`NAME.otp`) exists, its URI. Apple writes it as a label-less `otpauth://totp?secret=…&algorithm=SHA1&digits=6&period=30` |

Apple writes 6 cells on every row, and empty fields go out as empty cells. kc's CSV codec
preserves CRLF inside quoted fields (standard `encoding/csv` converts it to LF, and in CRLF
output mode it drops a lone `\\r`).

## kc → Apple Passwords

```bash
kc export github gitcoord_owner_ed25519 \
  --format csv --output-file /tmp/kc-passwords.csv --allow-plaintext

# Passwords app: File > Import Passwords from File > choose the file > Import > Delete
```

- `--output-file` is required, `0600`, and it does not overwrite an existing file (`O_EXCL`).
- No stdout or TTY output. Only the row count and the deletion instruction remain on stderr.
- Cannot be combined with `--to`, `--to-github`, `--stdout` or `--verified-recipient`.
- If a value is not UTF-8 (a binary secret), it is rejected naming that secret.
- Only items stored with `kc set NAME --kind login --url … --username …` fill the URL and
  Username cells. Unclassified items go out as empty cells as before, the same as Bad
  credentials and manual entry.
- `kind=otp` items (`NAME.otp`) are merged into the `OTPAuth` cell of the `NAME` row rather
  than as a separate row (because Apple attaches verification codes to the login item). If
  there is no matching login row, it reports on stderr, without names, how many could not be
  written.

Delete the file after importing. The Passwords app also offers a delete button right after
importing.

## Apple Passwords → kc

```bash
# Passwords app: File > Export All Passwords to File > Passwords.csv
kc import --format csv --input-file ~/Downloads/Passwords.csv --allow-plaintext --dry-run
kc import --format csv --input-file ~/Downloads/Passwords.csv --allow-plaintext
```

- It refuses without `--allow-plaintext`. It also accepts stdin (omit `--input-file`).
- `Title` → name: lowercased, `[a-z0-9._-]` kept, everything else folded to `-`. Duplicates
  within the same file become `-2`, `-3`.
- `Password` → value, `kind=login`. `URL` and `Username` are stored as **dedicated fields**,
  not as a note string (`url` and `username` in `kc ls --json`, only when present). That way a
  CSV round trip does not freeze the username and URL into note text. Apple's `Notes` cell is
  **not kept by default** — it is readable by agents via `kc ls --json`, and people put
  recovery codes and seeds there. Specify `--keep-notes` if you need it.
- CSV stores only into the configured local file store, and does not fall back to another backend.
- Existing names are refused without `--force` (the same rule as importing an age bundle).
  `--force` also replaces only the conflicting names included in the plan. Names are resolved
  to canonical before writing, so an alias (`gh` → `github`) is caught as a conflict too. The
  `-2` suffix created by duplicates inside the file keeps rising until it no longer collides
  with an existing name.
- `--dry-run` reports only the names and the names that need `--force`, and does not fail even
  when there are conflicts.
- Rows with an empty password are skipped and only counted.
- `OTPAuth` is **not kept by default**. Note fields are readable by agents via
  `kc ls --json`, so do not put a 2FA seed there. If you pass `--keep-otp`, it is stored as a
  `NAME.otp` secret (`kind=otp`). To generate codes from a stored seed, see
  [one-time codes](one-time-codes.md).
- `--dry-run` reports only the names to write and writes nothing.
- The `username=… | url=…` strings left in the note of items imported by an older version are
  not moved to the dedicated fields automatically. Re-specify them with
  `kc set NAME --kind login --url … --username …` if needed (beware that overwriting the same
  name changes the value).
- When you re-import the same name with `--force`, the CSV is the source of truth. If that
  row's `URL` and `Username` cells are empty, the existing values are cleared as well (an
  empty cell is not interpreted as "no change").

## What is lost

| Item | Reason |
|---|---|
| passkey | Not carried in CSV (the app does not export it) |
| Items pending deletion | Excluded from the export |
| Second and later URLs per item | Only the first URL is kept |
| Wi-Fi passwords, shared groups (except groups I created) | The app does not export them |

## Verification status

- Linux CI: `internal/applecsv` codec, CLI guards, round-trip import **PASS** (synthetic values only).
- kind/url/username round trip and `OTPAuth` merging: Linux integration test **PASS** (synthetic values).
- Real macOS Passwords app: **confirmed** up to the menu `File > Import Passwords from File…`
  → guidance sheet → standard open panel showing kc's 6-column CSV. Actually running the
  import, creating items, `OTPAuth` recognition and deletion are **BLOCKED** by session
  interference (app switching, screen overlay) — autofill and Touch ID prompts are also
  **NOT VERIFIED**.
