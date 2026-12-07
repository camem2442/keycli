---
status: implemented
---
# Mac → cloud transfer contract

Principle: **only the tokens needed, per target.** There is no whole-store + `KC_KEY` synchronization ([decision 0001](../decisions/0001-design-choices.md)).

## Path priority

1. **Platform secret → env backend** (default). No kc store or `KC_KEY` needed in the cloud.
2. **`kc push <target>`**: register directly from the Mac through the official API/CLI.
3. **`kc export --format dotenv`**: for platforms that only support pasting `.env`. Clipboard only, automatic deletion, never printed to the screen.
4. **age-encrypted transfer** (`kc export --to` → `kc import`): for VMs and containers without a platform secret feature.

## push targets

| target | method | default | notes |
|---|---|---|---|
| `cursor` | Cursor Cloud Agents API `PUT /v1/environments/{id}/secrets/{name}` | type `runtime_secret`, scoped with `--repos` | API key: resolver name `cursor-api-key` (default alias: `cursor_api_key`, same as git `[git."origin.cursor.com"]`) or `KC_CURSOR_API_KEY`. Environment ID: `--env-id` or `KC_CURSOR_ENVIRONMENT_ID`. [official docs](https://cursor.com/docs/cloud-agent/api/endpoints) — Basic `API_KEY:` auth, JSON body `value`/`type`/`repos`. `409 secret_name_ambiguous`, values 1–4096 bytes, 1000 per environment. Linux httptest **PASS**; Cloud egress and 401 contract **PARTIAL** (KC-49); successful PUT, list and DELETE on Mac **COMPLETE** (KC-55, [evidence](../planning/v07-operational-evidence.md)); going through the `cursor_api_key` alias is dry-run only (KC-59). Team-scoped endpoint: **NOT VERIFIED** |
| `gh` | `gh secret set NAME -f -` (one dotenv line on stdin) `[--user] [--repos …] --app codespaces\|actions\|agents` | `--app codespaces` | No value in argv. fake `gh` test **PASS**; real call with `--repos … --app actions` **PASS** (KC-49, Cloud); Mac set/delete with `--repos camem2442/keycli --app actions` **COMPLETE** (KC-55, [evidence](../planning/v07-operational-evidence.md)); `--user`+`codespaces` can be **BLOCKED** depending on token permissions; other `--app`/`--user` on Mac **NOT VERIFIED** |
| `cloudflare` | `wrangler secret put NAME --name WORKER [--env E] [--config PATH]` (value verbatim on stdin) | `--worker` or `--wrangler-config` required | No value in argv or logs; on failure the value is masked in stderr. Binary: `wrangler` or the test hook `KC_WRANGLER_BIN`. fake wrangler test **PASS**; real `wrangler` invocation and real Cloud/Mac integration **NOT VERIFIED** |

## export formats

| target platform | format | rationale |
|---|---|---|
| Codex Cloud, Claude Code web | `--format dotenv` (clipboard) | Both platforms support pasting `.env` |
| Cursor | push preferred, bulk paste is **NOT VERIFIED** | |
| Apple Passwords (macOS/iOS) | `--format csv` (plaintext file, `0600`·`O_EXCL`) | The app only offers CSV import and has no CLI or scripting interface |

`--stdout` writes dotenv to stdout **only when** stdout is **not** a TTY. On a TTY it uses the clipboard only.

`--to-github USER` fetches `https://github.com/USER.keys`. **The only network use other than push** (during export).

## Apple Passwords (CSV)

The Apple Passwords app reads CSV with `File > Import Passwords from File` and
writes a 6-column CSV (`Title,URL,Username,Password,Notes,OTPAuth`) with
`File > Export All Passwords to File`. Both paths are **plaintext**, and the app
has no CLI or scripting interface (`sdef` -192,
[no iCloud web app](../reviews/2026-11-21-gitcoord-owner-signing-key.md)). That is
why kc exchanges data through files only.

```bash
kc export github --format csv --output-file /tmp/kc.csv --allow-plaintext
# Passwords: File > Import Passwords from File > /tmp/kc.csv > Import > Delete kc.csv

kc import --format csv --input-file ~/Downloads/Passwords.csv --allow-plaintext --dry-run
kc import --format csv --input-file ~/Downloads/Passwords.csv --allow-plaintext
```

Limitations and losses:

| item | behavior |
|---|---|
| passkey | Not in the CSV (the app does not export it) |
| items pending deletion | Omitted from the export |
| second and later URLs per item | Only the first URL survives; the rest disappear without notice |
| verification code | Apple writes it as an unlabeled `otpauth://totp?secret=…`. Not stored by default; with `--keep-otp` it becomes a `NAME.otp` secret with `kind=otp`. On export it is merged into the `OTPAuth` cell of the `NAME` login row |
| CRLF in values | kc uses its own byte-preserving CSV codec (the standard `encoding/csv` turns CRLF inside quoted fields into LF) |
| Notes cell | Not stored by default. It is metadata readable through `ls --json`, so it may contain recovery codes or seeds. Included only with `--keep-notes` |
| URL/Username | Round-trips through dedicated fields (`url`, `username`) of the `kind=login` item, not the note. Unclassified items get empty cells |
| alias names | `Resolver.Set` converts them to canonical form, so collision checks also use the canonical form (`gh` → `github`) |

`kc export --format csv` fills the URL and Username of `kind=login` items and, when
a matching `kind=otp` item exists, its `OTPAuth`. Unclassified items leave these
three cells empty and only the kc note goes into Notes.
As a result, imported items are not candidates for website autofill. The import
and autofill results in the actual Passwords app are **NOT VERIFIED**.

## age transfer

```bash
# Cloud: obtain the recipient key
kc init                       # stdout only the age1… public key of the existing identity (KC_KEY → receiver.key → kc.age); if absent, create a new one and store it in receiver.key
kc init --print-identity      # identity (secret value) to stdout — for scripts, never log
# Mac
kc export github openai --to age1...
kc export github --to-github <user>
# Cloud
kc import < bundle.age
```

Recipient priority: `--to` → `--to-github`. When an SSH recipient is used, a warning goes to stderr (public-key tag in the ciphertext).

## Change tracking

- Mac local ledger `~/.kc/ledger.json`: `{name, target, hmac, exported_at}`. The HMAC key is the `ledger_hmac_key` field of the encrypted file store. Ledger updates and the store's read-modify-write are serialized across processes with a dedicated `.lock` file flock. A single `push` records multiple secrets with one load/save (`ledger.RecordAll`).
- `kc status`: items whose value changed after sending. `kc ls --stale` shows `*` and `stale_export` (JSON), and reads only the names present in the ledger.

## Availability by phase

| environment | phase where the secret is absent |
|---|---|
| Claude Code web | setup script (environment variables empty) |
| Older Codex Cloud | agent phase (exists only in the setup phase) |
| Codespaces | build phase, dev container feature |

When the value is absent from env, it appends a phase hint (setup or build phase) to stderr along with exit code 2.

## Recommended operation

Issue cloud tokens **separately** from Mac tokens and with narrower permissions, so that revoking one has no effect on the other.

## Importing a single item using verified values (candidate)

The recipient confirms the public recipient printed by `kc init` with the sender **through an independent trust path**. After the sender builds the bundle, it also delivers the bundle SHA-256 through a separate authenticated path. A public-key string, or a hash received over the same channel, does not by itself prove the identity of the environment or the sender. The received ciphertext is handled only over a trusted file channel, and neither plaintext nor the private key is ever printed.

On send, `kc export <name> --to <recipient> --verified-recipient <independently confirmed recipient> --output-file <new ciphertext file>` compares the two public recipients before reading the secret and verifies that they are in X25519 format. The ciphertext is written only to the new file instead of stdout, the file is created with 0600, and existing files and symbolic links are not overwritten. On failure an incomplete ciphertext file may remain, so do not transmit it and check it first. This option allows exactly one item and cannot be combined with `--to-github` or dotenv. The comparison presupposes separately confirmed values and does not itself authenticate the sender or recipient. It does not apply to existing exports without the option.

`kc import --verified-recipient <confirmed public recipient> --expected-sha256 <confirmed bundle hash> --expected-name <expected single item> < bundle.age` requires all three values. It matches the public recipient of the current X25519 identity, verifies the hash of a size-limited bundle, and then decrypts. It stores into the local file store only when exactly one expected item is present, and does not overwrite an existing name. Setting only some of the three values fails. An import without the flags does not perform this recipient, hash and single-item verification, but it still refuses to overwrite an existing name and atomically creates new names. Therefore, even if a concurrent writer creates the same name first after the pre-list check, it does not overwrite that value.

This feature does not automatically implement transport, sender authentication, recipient host identity assurance, or token expiry and revocation. The processes with access to the environment and store, the exposure risk, and the configuration lifetime and disposal must be managed separately.
