# Single-repository GitHub App issuer

KeyCLI can run a Linux foreground process that issues short-lived GitHub App
tokens for one registered private repository. Provision an independent
non-root service UID, one non-root caller UID, a local Unix socket group, and
owner-controlled state. The caller and service UIDs must differ. Use a
dedicated App owned by the repository account. Its installation must use
selected repositories and grant Contents read and Metadata read. Confirm the
complete selected list with the installation owner. GitHub's App JWT
membership endpoint proves that one named repository is included and does not
list the whole selection.

## Owner registration

Provide an owner-only JSON config with these keys:

- Positive numeric `app_id`, `installation_id`, `caller_uid` and `socket_gid`.
- Absolute `socket`, `private_key_file` and `state_dir`.
- A `scope` object containing the positive `account_id` and `repository_id`,
  canonical `repository` in owner/name form, `private: true`, `contents: "read"`
  and `metadata: "read"`. The account ID and the owner of `repository` must
  identify the same GitHub account.

The config and RSA PEM must be single-link regular files with mode 0600 under
the issuer's 0700 directories. The issuer state directory must be 0700.
The socket directory must be issuer-owned and must prevent writes from the
consumer group. The socket is 0660 and both peers check kernel UIDs. The
service is an explicitly started foreground process with a Unix socket. It
requires no device login, shared shell, network listener, or ambient personal
credential.

The caller uses an independent binding JSON and a KeyCLI Git profile with an
explicit HTTPS credential mapping:

```toml
[git."github.com"]
repository = "example-owner/private-project"
```

The flat binding schema is `keycli.github-issuer-binding.v1`. Include the
owner-config scope fields at the top level alongside `app_id`,
`installation_id`, `caller_uid`, `issuer_uid`, `issuer_socket`, `ref` (exactly
`refs/heads/main`), `boot_sha256` (SHA-256 of the trimmed verified Linux boot
ID), and `expected_sha` (independently pinned main commit). Use the same
approved binding in the issuer preflight and the caller check. Binding files
contain identifiers and paths and should come from the trusted operator.

```sh
kc auth github-issued-read --check-binding --binding "$BINDING"
kc auth github-issuer --preflight --binding "$BINDING" --config "$OWNER_JSON"
kc auth github-issuer --check-registration --binding "$BINDING" --config "$OWNER_JSON"
```

The first check validates the binding offline. The second compares custody,
boot and configuration. The optional registration check runs as the issuer
while the service is stopped and uses App-JWT GET requests for the App,
installation, and repository membership. None of these checks authorize
execution or request an installation token. After the owner approves the
execution and custody boundaries, the service owner starts the foreground
issuer with `kc auth github-issuer --config "$OWNER_JSON"`.

## Read and reuse

The issuer verifies the owner-pinned app, installation, account and repository
against the caller's binding before any mint. It checks the authenticated
App owner and permissions, installation account and permissions,
`suspended_at:null`, selected mode, and membership of the registered
repository using fixed GitHub HTTPS endpoints. A mint includes only the
registered repository ID and read permissions. It checks the response's
selection, one private repository, permissions and expiration. A separate
repository list signed in with the token must confirm the same scope before
the issuer returns the lease. HTTPS Date is required for successful provider
responses and credential bodies are excluded from errors.

```sh
KC_CONFIG="$PROFILE" kc auth github-issued-read --binding "$BINDING" > observation.json
kc auth github-issued-read --binding "$BINDING" --verify-receipt \
  --receipt-sha256 "$TRUSTED_OBSERVATION_SHA256" < observation.json
```

Run these in the registered Linux caller's context. The read checks GitHub's
exact REST main reference and independently reads that same branch through
Git with the same lease. Git runs outside existing checkouts with system
and global configuration disabled and uses a pinned helper. The helper can
only revalidate the already-issued lease for that explicit repository and
HTTPS path. It cannot mint a substitute or supply an ambient credential in
issuer mode. A failure produces no receipt.

Send the original stdout bytes and trusted hash over the approved execution
handoff. Default receipt verification checks the binding, byte digest, exact
SHA and freshness locally. It accepts a 90-second observation window and
requires more than a minute of remaining lease life. For a consuming action
that requires current authority, add `--revalidate-lease` to the verifier.
That option asks the issuer to check only the exact prior lease against its
live registration and GitHub. A replacement, withdrawal, expiry or rejection
fails. After expiry, explicitly start a new read with the approved binding
to obtain a fresh observation and, when necessary, a new lease.

## Revocation and recovery

During operation the broker checks that its protected owner config still
matches the starting registration. Withdrawal, a replacement scope, or an
unreadable owner registration disables the process as soon as observed. A
withdrawal observed during provider prechecks prevents a mint. Withdrawal
observed after sending a mint keeps the pending marker and withholds the
token. Stop the issuer before updating or restoring owner credentials and
configuration. For immediate key revocation at GitHub, revoke the signing
key there. Tokens already sent are independently subject to GitHub token
revocation and expiration. Guaranteeing installation-wide exclusivity after
setup is an owner-controlled responsibility; the issuer never mints an
unrestricted token to inspect it.

The issuer coalesces overlapping requests and performs normal renewal near
expiry when a caller explicitly requests a read. Bound revalidation cannot
initiate renewal. A rejected cached lease holds instead of automatically
minting a replacement. The journal marker is created before the mint request
and persists if the effect is uncertain, incomplete or overbroad. Graceful
shutdown retains the state lock until any outstanding issuance settles.
Reconcile the provider outcome or verified full expiry through the owner
before resuming. Restarting does not clear a pending marker.
