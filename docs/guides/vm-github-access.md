# GitHub access in a development VM

Start with the repository checkout supplied by the environment, if any. Use
the repository owner and name from the work request. If a new Git read or API
call is needed, inspect the existing credentials in that environment:

```sh
kc auth github-check OWNER/REPOSITORY --via git
kc auth github-check OWNER/REPOSITORY --via api --account EXPECTED-LOGIN
kc auth github-check OWNER/REPOSITORY --account EXPECTED-LOGIN --require-private
kc auth github-check OWNER/REPOSITORY --local-only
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
| `local_helper_present` / `local_helper_unobserved` | The exact HTTPS URL was resolved without connecting. Git configuration contains or does not reveal a matching helper. It was never invoked. Headers, platform-provided access and the helper's actual credential still need a live check. |
| `environment_credential_present` / `local_auth_unverified` | The gh executable was found and the process environment either contains an authentication variable or has no such observation. An existing gh login may still be present. gh was never run. |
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
`--local-only` and `--offline` return exit 3 with JSON on stdout. The local
mode checks Git configuration and gh availability without a remote request.
The offline mode starts neither tool. Treat `mode`, `observed_at`, and the
requested account, repository ID, Git ref and SHA as observation context.
The result is not a signed Work or host receipt. There is no cached success,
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


## Private repository with a scoped credential

Use a private KeyCLI profile dedicated to the approved environment. When
GitHub supplies a single-repository read credential locally, the existing
env backend or an already approved local store can supply it to KeyCLI.
For an existing GitHub App installation token use a mapping of this form:

```toml
[git."github.com"]
secret = "github"
username = "x-access-token"
repository = "OWNER/REPOSITORY"
```

Use a per-command Git helper and path selection. This allows a trusted
checkout to keep its own global helper configuration.

```sh
git -c credential.helper= -c 'credential.helper=!kc git-credential' \
  -c credential.useHttpPath=true -c credential.interactive=false \
  -c http.followRedirects=false ls-remote --exit-code -- \
  https://github.com/OWNER/REPOSITORY.git refs/heads/main
```

Use `--git-ref refs/heads/main --expect-head SHA` to bind a Git read to an
exact branch and commit. The default without `--git-ref` is symbolic HEAD.
The receipt records the explicit `git_ref` and observed `git_head`.
A different resulting commit returns `head_mismatch` with exit 5. The
probe holds when Git cannot return a single exact ref.

For App API access use an existing installation token in the same trusted
environment. `kc exec --require --only github -- kc auth github-check
OWNER/REPOSITORY --via api --installation-repository-id ID` forwards only the
selected KeyCLI entry. The standard GitHub aliases include `GH_TOKEN`.
The installation check uses the read-only installation repository list.
It requires exactly one visible repository matching the expected name and
numeric ID, and requires private visibility. A broader scope is refused.
The result proves observed visibility. Confirm the specific App installation,
permitted operations, expiry and issuer separately. User actor `--account`
is intentionally unavailable in this installation mode. A user credential
uses the regular account and private visibility check instead.

If an existing token is rejected, stop and resolve it through its approved
issuer. Where a trusted issuer exists, minting a new short-lived,
repository-only installation token is a separate authorized operation.
A rejected observation does not distinguish expiration from revocation.
GitHub can revoke an installation token at `DELETE /installation/token`.
For a user token, remove it in GitHub settings and remove the corresponding
local entry or delivery configuration. KeyCLI does not call issuance or
revocation endpoints from this diagnostic.
