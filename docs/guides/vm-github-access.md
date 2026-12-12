# GitHub access in a development VM

Start with the repository checkout supplied by the environment, if any. Use
the repository owner and name from the work request. If a new Git read or API
call is needed, inspect the existing credentials in that environment:

```sh
kc auth github-check OWNER/REPOSITORY --via git
kc auth github-check OWNER/REPOSITORY --via api --account EXPECTED-LOGIN
kc auth github-check OWNER/REPOSITORY --account EXPECTED-LOGIN --require-private
kc auth github-check OWNER/REPOSITORY --offline
```

Run this from a trusted directory with trusted Git configuration and tools.
The Git check requires the canonical GitHub HTTPS URL and disables URL
redirects. It uses the configured helper or header for that URL. A Git URL
rewrite is refused. Checkouts backed by SSH or a provider-specific transport
can still be used through their original owner path.

The API check uses the active GitHub.com credential selected by `gh`, including
a credential already provided through its environment. The GitHub viewer and
repository are read in one query so the account and repository observations
are bound to one request. Supply the expected account for user-specific work.
Use `--require-private` when the task expects a private repository. This
requires an API check. A public or otherwise non-private result returns
`visibility_mismatch`; unavailable visibility leaves the repository
unverified. An account, repository or visibility mismatch holds Git in the
combined check. An API
refusal, interruption or ambiguous response also holds Git because the
configured helper may reuse that same credential. If `gh` is missing and
neither an API account nor private visibility was required, the combined
check can still attempt Git.
Use `--via git` for a separately established HTTPS read path. Do not
select that path solely because an API credential was rejected. A
successful API check does not identify the credential used by Git.

| Result | Meaning |
|---|---|
| `git: head_readable` | Git read HEAD over HTTPS. A public repository may be readable anonymously. A repository without HEAD returns `head_unavailable`. |
| `api.status: repository_readable` | The API viewer could read the requested repository metadata. `account_verified` is true only after a match with the supplied account. |
| `api.viewer_permission` | GitHub's reported viewer role when available. Token permissions, branch rules and approval for a specific operation require their own checks. |
| `write_authorized: false` | This command has no authority to approve a write. |
| `offline_no_probe` | Explicit offline mode. No Git or gh process starts, and there is no current credential observation. |
| `held_for_api_binding` or `held_after_api_failure` | No Git probe ran. Keep the original account/target evidence and check the existing credential owner before any new attempt. |
| `credential_unavailable` | The tool explicitly required authentication with prompting disabled. |
| `authentication_rejected` | API HTTP 401. The provider rejected the existing credential. The response does not distinguish expiry, revocation or other invalidity. |
| `api_refused` or `rate_limited` | The provider returned HTTP 403 or 429. Do not turn refusal into account mismatch, missing repository, or an instruction to sign in. |
| `transport_unavailable` or `probe_interrupted` | A recognized connection failure or a locally interrupted probe. No authentication conclusion follows. |
| `probe_failed` or `viewer_unverified` | The probe failed without a verified result. Check connectivity, the existing credential and the repository scope with the original owner. Raw tool errors are suppressed to avoid leaking credential-bearing URLs or headers. |

The JSON result is versioned. Exit 0 means the requested checks succeeded.
Exit 3 means a requested observation is unavailable. Exit 5 indicates a
known account, repository or visibility mismatch. Exit 64 indicates invalid input.
`--offline` returns exit 3 with JSON on stdout. There is no cached success,
retry, credential rotation, or alternate login route in KeyCLI. The receipt
records GitHub access only. It cannot establish an existing Codex ChatGPT
login, browser session, host identity, WorkItem binding or permission to
attach a Work result.

## Choosing the existing path

- Codex Cloud uses its connected repository checkout first. Verify fresh Git
  and API access independently if the task needs them. A checkout and a browser
  session have separate lifetimes.
- Personal UTM and remote Linux accounts use existing credentials local to
  that account. If the supplied environment has no credential, keep using the
  authorized checkout or request the specific read through its authenticated
  owner environment. A new credential needs an approved repository and
  credential owner with a secure storage and revocation path.
- Shared or disposable workers use an environment-provided credential scoped
  to the job. A GitHub App installation token can be scoped to repositories
  and permissions. Installation credentials without a verifiable user viewer
  need the issuer's own identity check and can use the independent Git probe.
- Mac can perform an approved read with its existing credential helper or
  `gh` session. Deliver the requested result through the authorized path.
  `kc serve` is a purpose-specific HMAC service.

This check does not sign in, install helpers, switch accounts, copy secrets,
or send a Git write. Normal configured Git helpers retain their own credential
cache behavior. Browser login, API access and Git access are separate. To end
access, revoke the credential or session through its issuer and repeat only
the corresponding read check to confirm the effect.
