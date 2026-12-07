---
status: implemented
---
# Cursor Cloud Agent environment (KC-40 / V07-A3)

The keycli Cloud Agent **build** installs release binaries only. Compiling from source
(`build-dev`) is for local development. The private **ai-core** is optional, and a clone
failure **does not fail the install**.

## At build time (`install`)

[`.cursor/environment.json`](../../.cursor/environment.json) in the repository root, or the
dashboard install command:

```bash
bash scripts/cloud-install.sh
```

What it does:

1. Runs [`scripts/install.sh`](../../scripts/install.sh) at `KC_INSTALL_REF` (default `v0.7.2`) — GitHub release + `SHA256SUMS` verification.
2. Puts `kc` in `~/.local/bin` and symlinks it into `/usr/local/bin` (login PATH).
3. `kc doctor --json` smoke (exit 0).

### Environment variables (dashboard Secrets / Variables)

| Variable | Required | Description |
|------|------|------|
| `KC_INSTALL_REF` | no | release tag to install (default `v0.7.2`). |
| `KC_CLOUD_CLONE_AI_CORE` | no | if `1`, attempt an ai-core clone during install. Default `0` (keycli only). |
| `KC_CLOUD_AI_CORE_DIR` | no | clone path (default `~/ai-core`). |
| `GITHUB_TOKEN` | with ai-core | read `camem2442/ai-core` with the `repo` scope. Never put the value in commits or logs. |

Use `GITHUB_TOKEN` only in the [x-access-token URL](https://docs.github.com/en/authentication/keeping-your-account-and-data-secure/managing-your-personal-access-tokens)
pattern (`scripts/cloud-clone-ai-core.sh`). A bare `https://github.com/...` clone may fail on a
private repo.

To use ai-core from the dashboard, add `camem2442/ai-core` to **Repository dependencies** so
the build and runtime token scopes match.

## For local development (not a build)

```bash
cd /path/to/keycli
bash scripts/lifecycle.sh build-dev --install
export PATH="$HOME/.local/bin:$PATH"
kc doctor --json
```

`build-dev` uses the working tree version string and is separate from the Cloud snapshot
**install** path.

## Runtime (agent session)

If ai-core was not included in the install:

```bash
export KC_CLOUD_CLONE_AI_CORE=1   # GITHUB_TOKEN is a dashboard Secret
bash scripts/cloud-clone-ai-core.sh
```

Or, if `kc` has a GitHub secret:

```bash
kc exec --only github -- git clone --origin github \
  https://github.com/camem2442/ai-core.git ~/ai-core
```

Verify:

```bash
test -f ~/ai-core/.cursor/rules/keycli.mdc
cd ~/ai-core && git remote -v   # the remote name is github
```

## Draft build verification

When verifying a PR branch (DB-managed environment):

```text
cursor-cloud-trigger-environment-build
  environmentJson.install = bash scripts/cloud-install.sh
  refs = [{ repoUrl: github.com/camem2442/keycli, ref: <branch> }]
```

After success, `propose-environment-json` plus dashboard **Save**. Mac install smoke is outside
the scope of this document (**NOT VERIFIED**).

## Related

- [agents.md](./agents.md) — `kc push cursor`, transfer
- Project store: `docs/cloud-ai-core-checkout.md`
