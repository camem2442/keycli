---
status: proposed
owner: delivery
date: 2026-12-05
scope: research, architecture and phased plan; no implementation
keycli_main: 154c004
---

# KeyCLI Passkey and 2FA Implementation Plan (2026-12-05)

As the next step after `kc login` (Chrome CDP), this document lays out how far
keycli should take **passkeys (WebAuthn)** and the remaining 2FA methods.
This document is a plan; none of the items have been implemented or verified yet.

## 1. Goals and non-goals

Goals:

- In an RP (registrable domain) approved by a human via `kc passkey approve`,
  the agent completes passkey registration and login.
- Keep private keys only in the keycli store and never leave them in agent
  output, logs or argv.
- Support HOTP, Steam Guard and drift/reuse prevention in addition to TOTP.

Non-goals:

- **Importing** passkeys already in iCloud Keychain, Chrome or 1Password
  (there is no export API).
- Automatically approving push 2FA or SMS 2FA. They are device-bound, so they
  are handed off as `needs_user`.
- Bot-detection bypass that defeats the browser. If a site refuses, report `failed`.

## 2. Research evidence

| Fact | Evidence | Design impact |
|---|---|---|
| The CDP `WebAuthn` domain provides a ctap2 virtual authenticator, `Credential.privateKey` is **P-256 PKCS#8 (base64)**, and `getCredentials` returns `signCount`, `userHandle` and `userName` | [CDP WebAuthn](https://chromedevtools.github.io/devtools-protocol/tot/WebAuthn/) (verified in browser_protocol.json) | keycli can act as the authenticator and hold keys itself |
| `automaticPresenceSimulation` defaults to true, `isUserVerified` defaults to false (option) and `setUserVerified` defaults to true | the same document | Without an approval gate, "user presence" disappears → per-RP approval is required |
| `/usr/bin/security` handles only generic/internet passwords and **has no EC key generation or signing command** (`create-keypair` is rsa/dh/dsa/fee) | local `security help` | SecKey signing needs a native helper |
| Touch ID ACL can only be set with `SecAccessControl` + `LAContext`, and the Data Protection keychain requires entitlements/provisioning profiles of a signed app | [Apple: Accessing Keychain Items with Face ID or Touch ID](https://developer.apple.com/documentation/localauthentication/accessing-keychain-items-with-face-id-or-touch-id), [kSecUseDataProtectionKeychain](https://developer.apple.com/documentation/security/ksecusedataprotectionkeychain) | P1 is a generic secret, P2 is a signing helper |
| macOS 14+ supports third-party credential managers (AutoFill extension) | [passkeys.dev device support](https://passkeys.dev/device-support/) | Proper Safari/Chrome integration is possible in P3 |
| `go-webauthn` supports Go 1.26/1.27, keycli uses **Go 1.22** | [go-webauthn](https://github.com/go-webauthn/webauthn) | Implement a minimal verifier ourselves instead of adding it as a runtime dependency |
| Duo Push also requires user approval on the device, and number matching is standard | [Duo Auth API](https://duo.com/docs/authapi) | push is not an automation target |

## 3. Architecture

```text
kc CLI
 ├─ internal/passkey
 │   ├─ model.go      Credential metadata (not secret)
 │   ├─ store.go      ~/.kc/passkeys.json (0600, atomic write)
 │   ├─ approval.go   config [passkey."HOST"] approval + Authorize gate
 │   ├─ authenticator.go  CDP WebAuthn virtual authenticator
 │   ├─ runner.go     register/login sequence
 │   └─ result.go     status, reason, exit code
 │   (verify.go when offline assertion verification becomes necessary)
 ├─ internal/cdp      shared CDP client extracted from login
 └─ backend            private keys (PKCS#8) go to the existing secret store
     ├─ keychain       current: login keychain generic password
     └─ file/age       offline environments
```

### 3.1 Data model

Metadata is not secret but is sensitive, so it goes in `~/.kc/passkeys.json` (0600).
Only private keys go into the secret backend. The keychain backend does not store
`Kind/URL/Username` metadata, so a separate file is required.

```json
{
  "v": 1,
  "credentials": [{
    "rp_id": "github.com",
    "credential_id": "base64url",
    "user_handle": "base64url",
    "user_name": "octocat",
    "alg": -7,
    "public_key_cose": "base64",
    "sign_count": 1,
    "backup_eligible": false,
    "secret": "passkey-github.com-1a2b3c4d",
    "created_at": "2026-12-05T00:00:00Z",
    "last_used_at": "2026-12-05T00:00:00Z"
  }]
}
```

The secret name is `passkey-<normalized RP>-<RPhash8>-<credentialhash8>`. Even if
normalization is lossy, the RP hash distinguishes it. When an RP has several
credentials, login requires `--user-name`.

### 3.2 CDP sequence

```text
common: WebAuthn.enable
      addVirtualAuthenticator{protocol:ctap2, transport:internal,
        hasResidentKey:true, hasUserVerification:true,
        isUserVerified:true, automaticPresenceSimulation:true}

register: check approval → click the site's "create passkey"
          → poll getCredentials (10s) → store the new credential
          → record publicKeyCose, signCount, userHandle

login:    check approval → addCredential{stored PKCS#8, rpId, userHandle, signCount}
          → click "sign in with passkey"
          → observe signCount increase or URL change
          → update signCount, mark the credential suspect on failure
```

- Find the site's passkey button by text/aria patterns (`passkey`, `security key`,
  `지문`, `Face ID`), and if it is not found return
  `needs_user:passkey_button_not_found`.
- The `WebAuthn` domain is valid only while CDP is attached. If the browser
  restarts, re-inject with `addCredential` on the next run.

### 3.3 Three levels of key protection

| Stage | Storage | Signing | Touch ID | Note |
|---|---|---|---|---|
| P1 | keychain generic secret (PKCS#8) | Go `crypto/ecdsa` | none | possible today, CGO-free |
| P2 | SecKey(EC) in keychain | signed helper (XPC) | `biometryCurrentSet` | helper signing and notarization required |
| P3 | DP keychain + access group | Credential Provider extension | system prompt | Safari/Chrome integration |

Residual risk of P1: a process in the same user session that passes the `security`
ACL can read the key. This is the same level as the current password storage and
is narrowed in P2.

### 3.4 P2 signing constraints (added by 2026-12-05 research)

Facts that must be confirmed before committing to P2:

- Data Protection keychain `kSecAttrAccessControl` (`.userPresence`,
  `.biometryCurrentSet`) works only in apps **with a signature and provisioning
  profile**. An unsigned or ad-hoc signed CLI receives `-34018` from `SecItemAdd`
  ([Apple Forums 794851](https://developer.apple.com/forums/thread/794851),
  [721649](https://developer.apple.com/forums/thread/721649)).
- Secure Enclave keys (`kSecAttrTokenIDSecureEnclave`) also require a registered
  App ID ([Apple Forums 728150](https://developer.apple.com/forums/thread/728150)).
- By contrast, item ACLs of the legacy file-based keychain work even for ad-hoc
  signed binaries, but that is an app trust ACL, not a biometric prompt
  ([lox/keyring-keychain](https://github.com/lox/keyring-keychain)).

Therefore the P2 start condition is **(a)** confirming the user's Developer ID
signing identity and notarization path, or **(b)** narrowing the scope to what the
legacy ACL alone satisfies. Neither has been confirmed yet, so P2's Touch ID
guarantee is **NOT VERIFIED**.

### 3.4 2FA handling

| Method | Handling | Status |
|---|---|---|
| TOTP | existing `internal/totp` implementation | Done |
| HOTP | store/increment a counter, reject reuse | P2 |
| Steam Guard | 5-character custom alphabet | P2 |
| Drift | allow ±1 step, record the last used step | P2 |
| push/SMS | `needs_user:push_required` / `sms_required` | policy |
| Passkey | `kc passkey login` | P1 |

## 4. CLI contract (draft)

| Command | Behavior | Output/exit |
|---|---|---|
| `kc passkey approve HOST [--origin URL] [--yes]` | approve an RP (TTY default) | 0 |
| `kc passkey revoke HOST` | remove approval and metadata (key deletion is `--delete-key`) | 0 |
| `kc passkey sites` | list of approvals (no values) | 0 |
| `kc passkey register --site HOST --cdp URL [--json]` | register | `registered` / `needs_approval`(3) / `failed` |
| `kc passkey login --site HOST --cdp URL [--json]` | login | `asserted` / `needs_user`(3) / `denied`(5) |
| `kc passkey list [--json]` | RP, user and signCount only | 0 |

Reason strings are fixed and stable: `not_approved`, `rp_mismatch`,
`no_credential`, `passkey_button_not_found`, `attestation_required`,
`sign_count_regression`, `cdp_unavailable`, `timeout`.

## 5. Security boundary and failure modes

1. Approval is bound to the exact `https` origin and RP ID. Recheck if the page URL changes.
2. Private keys are sent only over loopback CDP and never left in stdout, logs or argv.
   Do not create `kc passkey export`.
3. Since UV is satisfied in software, **the approval gate is the compensating control**.
   An RP without approval fails with `needs_approval`.
4. If `signCount` decreases, return `needs_user` fail-closed and mark the credential
   as suspect.
5. Hand off RPs that require attestation with `attestation_required`.
6. Reject CDP when it is not loopback or is `devtools/browser` (same as the existing login).

## 6. Implementation stages

### P1 — Software authenticator (about 1 week)

Progress (2026-12-05): approval and storage foundations plus CDP register/login are implemented.
`kc passkey approve|revoke|sites|list|register|login`, model/store/approval/authorize/authenticator/runner/result/audit
in `internal/passkey`, the shared `internal/cdp` client, and config `[passkey."HOST"]`.
Real provider registration/login and offline assertion verification are still **NOT VERIFIED**.

- `internal/cdp`: extract dial/call/eval from `internal/login/cdp.go`, keep login regression tests
- `internal/passkey`: model/store/approval/cdp/verify/result
- `internal/config`: add `PasskeySite` (`[passkey."HOST"]`)
- `internal/cli/passkey.go` + root registration
- `docs/contracts/passkey-v1.md`, `docs/guides/passkey.md`
- tests: fake CDP (WebAuthn domain), local RP fixture (register→verify→login),
  redaction, approval rejection, signCount regression

Acceptance criteria:

- After registering on a local RP, login still works after restarting the process.
- The assertion verifies against the stored public key (rpIdHash, UP/UV, origin, signCount).
- An unapproved RP returns `needs_approval` (exit 3), with 0 keys, signatures or userHandles in logs.
- `go test -tags=kc_testhooks ./...` PASS, `verify.sh --suite docs/policy` PASS.

### P2 — Keychain hardening and OTP reinforcement (about 1 week)

- `cmd/kc-keychain-helper` (Swift) + XPC: EC key create/sign/delete, Touch ID prompt
- `internal/keychainhelper`: `needs_user:keychain_helper_missing` without the helper
- HOTP/Steam, drift, reuse prevention
- update `docs/contracts/security-model.md`

Progress (2026-12-05):

- **OTP reinforcement complete**: HOTP (RFC 4226), Steam Guard (`encoder=steam`),
  counter/step persistence in `~/.kc/otp-state.json` (0600), `kc otp --fresh`.
  The contract is [otp-v1](../contracts/otp-v1.md).
- **Keychain helper BLOCKED**: two things overlap.
  1. This Mac's code-signing identities are only `local.k Code Signing` (self-signed)
     and `Apple Development`, with **no Developer ID Application** (2026-12-05
     `security find-identity -v -p codesigning`). The Data Protection keychain
     ACL requires a provisioning profile and fails with `-34018`.
  2. More fundamentally, CDP `WebAuthn.addCredential` **requires handing the PKCS#8
     private key to the browser**. A non-extractable Secure Enclave/`SecKey` key
     cannot be placed on this path, so the P2 design where "the helper signs" is
     incompatible with the current CDP approach. The only thing Touch ID can gate
     is **the moment the key is exported**.

  Therefore the actual Touch ID implementation path is the P3 Credential Provider
  (the key signs inside the system). For P2, either (a) gate key export with Touch
  ID after obtaining an Apple Developer App ID/provisioning, or (b) keep the P1
  approval gate (`auto=false`). Both are still **NOT VERIFIED**.

Decision (2026-12-05): follow the **default recommendation**.

- Do not implement P2 Touch ID now. Per-use biometric authentication conflicts with
  the goal of "agent autonomous login", and session unlock also requires an App
  ID/provisioning.
- Keep the P1 approval gate (`auto=true` default, `--no-auto` exception) as the daily path.
- Separate P3 Credential Provider for **humans using passkeys directly in Safari/Chrome**.
  Do not use it for the agent login path.
- The next priority is real provider acceptance.

### P3 — Credential Provider (several weeks)

- app bundle + `ASCredentialProviderViewController` extension, notarization
- Safari/Chrome measurement on device, Touch ID per assertion
- distribution and update paths require separate approval from the existing release gate

## 7. Risks and NOT VERIFIED

- Whether real providers (GitHub etc.) accept registration by the CDP virtual
  authenticator, and what their AAGUID/attestation policy is, is **NOT VERIFIED**.
- Whether Chrome actually invokes third-party credential providers on macOS is **NOT VERIFIED**.
- Entitlement and distribution constraints when using the Data Protection keychain
  with a signing helper are **NOT VERIFIED**.
- Whether the `WebAuthn` domain is always available in headless Chrome is **NOT VERIFIED**.
- The failure rate when a site requires UV/attestation cannot be measured with fixtures.

## 8. Decisions (2026-12-05)

1. **Autonomy after UV approval.** `kc passkey approve --no-auto` can require
   confirmation on every run. The approval gate is the compensating control.
2. **P1 key protection is a generic secret.** Store PKCS#8 in the existing
   keychain/file backend. Attach Touch ID in the P2 signing helper.
3. **Do not add a CBOR runtime dependency.** P1 uses only the credential returned by
   CDP, derives the public key from the private key and records it with minimal CBOR
   encoding. If offline assertion verification becomes necessary, consider a minimal
   decoder then.
4. **Safari is out of scope until P3.** Support only Chrome+CDP.

## 9. References

- [CDP WebAuthn domain](https://chromedevtools.github.io/devtools-protocol/tot/WebAuthn/)
- [Chrome DevTools WebAuthn panel](https://developer.chrome.com/docs/devtools/webauthn)
- [WebAuthn Level 3](https://www.w3.org/TR/webauthn-3/)
- [passkeys.dev device support](https://passkeys.dev/device-support/)
- [Apple ASCredentialProviderViewController](https://developer.apple.com/documentation/authenticationservices/ascredentialproviderviewcontroller)
- [go-webauthn](https://github.com/go-webauthn/webauthn) (server-side verification reference, not a runtime dependency)
