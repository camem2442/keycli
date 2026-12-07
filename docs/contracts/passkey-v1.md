---
status: draft
owner: delivery
date: 2026-12-05
scope: passkey approval, storage and browser sequence; no real-provider acceptance
---

# Passkey broker v1 (draft)

This is the contract by which `kc passkey` performs WebAuthn registration and
login on approved RPs. Private keys exist only in the keycli store and only
status goes to agent output.

## 1. Approval model

Approval is a **guardrail, not a security boundary**. TTY input or `--yes` is not
proof of owner authority. Therefore every path that reads a key independently
verifies the following.

1. A `[passkey."HOST"]` approval entry exists.
2. The `location.origin` reported by the browser matches the approved origin
   **exactly** (scheme, host, port, excluding the trailing slash).
3. If `auto=false`, human confirmation is obtained on every run. Without
   confirmation, the key is not read.

`internal/passkey.Authorize` is this gate, and if `Deps.Authorize` is nil,
registration and login fail closed.

The page may navigate between approval time and key use, so immediately before
reading or writing a key it reads `location.origin` **again** and compares it with
the approved origin (`Deps.Origin`). If they differ, it does not touch the key and
returns `denied`/`origin_mismatch`.

## 2. Reference binding

Metadata lives in `~/.kc/passkeys.json` (0600) and private keys live in the
secret backend. The mere ability to read the file does not make a key reference
trustworthy.

- Private keys are stored as PKCS#8 DER in **base64 text**. The file backend now
  stores values as opaque bytes (`value_b64`)
  ([ADR 0007](../decisions/0007-file-store-opaque-bytes.md)), so DER corruption
  is prevented at the store level, but the application-layer base64 notation is
  kept for compatibility with existing entries and the keychain path. Base64 text
  round-trips losslessly in any backend.
- The secret name is derived in the form
  `passkey-<rp>-<rp hash 8>-<cred hash 8>` and must match the
  `SecretName(rp_id, credential_id)` value **exactly**. Otherwise it is rejected
  at the load step (blocking another credential or a plain secret reference). RPs
  whose normalization is lossy (`a.b` and `a-b`) still get different RP hashes,
  so the names do not collide.
- The policy middleware evaluates this **derived name** when reading the key. A
  narrow allowlist must include `passkey-*` or that name, and `kc passkey
  approve|remove` are human commands that write config, not a policy read path
  ([ADR 0009](../decisions/0009-derived-secret-policy.md)).
- `public_key_cose` is **required**. If it is empty or not base64url, it is
  rejected at the load step.
- At login it derives the public key (COSE) from the stored private key and
  compares it with `public_key_cose`. If they differ, it does not hand the key to
  the browser and ends with `failed`/`key_mismatch`.

## 3. Browser sequence

Common: `WebAuthn.enable` → `WebAuthn.addVirtualAuthenticator`
(ctap2, internal, resident, UV, `isUserVerified=true`,
`automaticPresenceSimulation=true`).

| action | sequence |
|---|---|
| register | approval gate → snapshot existing credentials → click the create-passkey control → poll `getCredentials` → **verify the RP ID equals the approved site** → **re-check origin** → store PKCS#8 and record metadata |
| login | approval gate → load metadata → **re-check origin** → load key → verify COSE match → `addCredential` → click the passkey login control → observe `signCount` increase (or a URL change for a credential without a counter) → update signCount |

It is valid only while CDP is attached; after a browser restart it re-injects via
`addCredential`.

## 4. States and exit codes

| status | meaning | exit |
|---|---|---|
| `registered` | new credential stored | 0 |
| `asserted` | signing completed with the stored credential | 0 |
| `needs_approval` | RP not approved | 3 |
| `needs_user` | no button, timeout, no credential, ambiguous credential, consent required, signCount regression | 3 |
| `denied` | origin mismatch, policy refusal, user declined consent | 5 |
| `failed` | key/metadata/CDP error | 1 |

Reason strings: `not_approved`, `origin_mismatch`, `consent_required`,
`consent_declined`, `no_credential`, `ambiguous_credential`,
`suspect_credential`, `sign_count_regression`, `passkey_button_not_found`,
`timeout`, `private_key_invalid`, `key_mismatch`, `secret_unavailable`,
`metadata_read_failed`, `cdp_unavailable`.

For a credential with a counter, only an **increase** counts as success. A page
transition alone does not prove a signature. If the counter decreases or
disappears, it marks the credential `suspect` and does not use it again until it
is re-registered.

Even if concurrent logins observe counters 6 and 7 and the write order is
reversed, the stored value keeps the **maximum**. This prevents a late write with
a smaller value from overwriting and making the next login look like a regression
(`advanceSignCount`).

If an RP has multiple **usable** credentials, `--user-name` is required
(`needs_user`/`ambiguous_credential`). A `suspect` credential is selected only
when nothing usable exists and is reported as `suspect_credential`.

## 5. Storage format

```json
{"v":1,"credentials":[{"rp_id":"github.com","credential_id":"…",
 "user_handle":"…","user_name":"…","alg":-7,"public_key_cose":"…",
 "sign_count":3,"secret":"passkey-github-com-1a2b3c4d-5e6f7a8b",
 "created_at":"…","last_used_at":"…","suspect":false}]}
```

`credential_id` is stored in metadata as **unpadded base64url**. Chrome 158's CDP
`WebAuthn` exchanges standard Base64 (with padding), so it converts at the
boundary. `Load`, `Upsert` and `Save` normalize to unpadded base64url, so identity
comparison (`Find`, `Upsert`, signCount matching) and the stored file see the same
value. Values with embedded whitespace and non-canonical Base64 are rejected.
Files whose secret names were built from a pre-normalization notation are rejected
fail-closed by `Validate` (passkeys are not yet released, so there is no real
migration target).

A `sign_count` of `-1` means the authenticator does not provide a counter, and
every assertion reports 0 (the CDP `Credential.signCount` contract). In that case
login success is judged only by page transition and the value is not overwritten
with 0.

Credentials created by CDP always have a counter and Chrome always sends the
`signCount` field. A missing field is read as 0. So `-1` is valid only in metadata
that keycli inserted or imported directly, and in the normal registration path a
counter increase is required.

The audit log `~/.kc/passkey.log` (0600) records only
`passkey.approve|revoke|register|login` events plus site, the first 8 characters
of the credential, status, reason, agent and pid. There are no key, signature or
user handle fields.

## 6. Limitations

- UV is satisfied in software. The approval gate is the compensating control.
- Attestation defaults to `none`, and RPs that require attestation fail.
- Existing passkeys in iCloud/Chrome/1Password cannot be imported.
- It works only on Chrome+CDP. Safari integration is planned.
- Real provider registration and login are still **NOT VERIFIED**.
- The register→assertion path against a local RP page (`localhost`, real Chrome)
  was checked in the `KC_CHROME_SMOKE=1` test.
