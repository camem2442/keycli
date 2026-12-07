# Migrating from 1Password to keycli

keycli treats 1Password as a **replacement target**, not an integration target. It does not
build an `op`/SDK/Connect backend; instead you import 1Password 8's CSV export once.

## 1. Export from 1Password

1Password 8 → **File > Export** → choose account → **CSV** → save.

- The CSV is **plaintext**. Do not put it in email or the cloud, and delete it after importing.
- The CSV contains only Login/Password items. Secure Notes, cards, identities, attachments,
  custom fields and passkeys are not included.
- Accounts unlocked via SSO may have exporting blocked by an administrator.
- 1Password 8's actual header order is
  `Title,Url,Username,Password,OTP,Favorite,Archived,Tags,Notes`. keycli reads this spelling
  and the `Website`, `OTPAuth` and `One-Time Password` variants.
- **Folder/vault structure is not in the CSV.** vaults and folders are not carried in the
  export, so they cannot be moved to keycli (distinguish them yourself with name prefixes if
  needed). `Tags` and `Favorite` are also only read, not stored.

## 2. Preview

```bash
kc import --format 1password-csv \
  --input-file ~/Downloads/1password.csv \
  --allow-plaintext --dry-run
```

From the output, check name conflicts (which need `--force`) and the number of skipped
archived items.

## 3. Import

```bash
kc import --format 1password-csv \
  --input-file ~/Downloads/1password.csv \
  --allow-plaintext
```

| Behavior | Default |
|---|---|
| Password | `kind=login` value |
| URL / Username | Dedicated metadata (shown in `ls --json`) |
| OTP | `NAME.otp` + `kind=otp` — **1password-csv keeps it by default** |
| Notes | Not kept (`--keep-notes` includes them, exposed in `ls --json`) |
| Archived | Skipped (`--include-archived` includes them) |
| Existing name | Not overwritten without `--force` |
| Rows without OTP | Warn, then import the password only |

### Result summary (`--report`)

When an agent or script performs the migration, take the counts-only JSON. It does not
contain names, URLs or values, so you may keep it in logs.

```bash
kc import --format 1password-csv --input-file ~/Downloads/1password.csv \
  --allow-plaintext --report
```

```json
{
  "v": 1,
  "source": "1password",
  "dry_run": false,
  "rows": 42,
  "imported": 45,
  "skipped": {"archived": 3, "no_password": 1, "verification_codes": 0},
  "otp": {"stored": 4, "not_stored": 0},
  "renamed": 2,
  "conflicts": 0
}
```

- `rows`: number of input rows (including archived)
- `imported`: number of items actually written (logins + `NAME.otp`)
- `skipped.archived` / `no_password` / `verification_codes`: reasons for each skip
- `otp.stored` / `not_stored`: seed stored / not stored
- `renamed`: number of items renamed to `-2` etc. because titles collided
- `conflicts`: number of existing names that cannot be overwritten without `--force`
- Using `--dry-run --report` together gives the same summary without writing.

After importing:

```bash
kc ls --json | jq '.items[] | select(.kind=="login")'
rm ~/Downloads/1password.csv
```

## 4. Setup after migration

- Approve browser login automation per site:
  `kc login approve github.com --credential <NAME>`
  ([guide](agent-login.md))
- If you also use Apple Passwords, make a keycli → Apple direction copy with
  `kc export --format csv --output-file …`
  ([guide](apple-passwords-csv.md)).
- Before cancelling the 1Password subscription, verify a real login, OTP and recovery path at
  least once.

## What is not migrated

- Passkeys (also absent from 1Password desktop CSV)
- Shared groups, folder/vault structure (absent from CSV), attachments, custom fields,
  security questions, 2FA backup codes
- Tags and Favorite values (read but not stored)
- 1Password Watchtower and the browser extension UI

If you need these items, keep 1Password or register them again on each site.
