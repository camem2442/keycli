# Contributing

Describe the user problem and a small reproducible change. Use a branch and PR; include a synthetic regression test for behavior changes. Preserve documented CLI output and exit-code contracts; flag breaking changes explicitly rather than silently changing existing consumers.

Run `bash verify.sh --suite unit`, `bash verify.sh --suite docs` and `bash verify.sh --suite policy` for applicable changes. Do not use a real Keychain, user store, cloud credential, production provider or private host in tests. Use existing fake backends and temporary directories. Report the exact test commands and any tests not run. Do not publish releases or dispatch private runner jobs as part of an ordinary contribution.

For security reports, follow [SECURITY.md](SECURITY.md); never attach real secret values. Keep patches narrowly scoped and preserve third-party attribution.

## First contribution

- Go 1.22 or later (see `go.mod`), Git, Bash and Python 3 are the development prerequisites; follow the actual CI toolchain when reproducing CI. Do not assume private workspace infrastructure or runner access is available.
- Start with [the documentation index](docs/README.md), the CLI contract and the security model. For documentation changes, run `bash verify.sh --suite docs` and `bash verify.sh --suite policy` from a checkout. For code changes, also run the applicable unit/backend suite. Report missing infrastructure as NOT VERIFIED rather than implying acceptance.
- Write public documentation in English; preserve exact runtime output, provider UI strings and quoted historical evidence. Document justified exceptions in `scripts/check-docs.py` rather than adding whole-file exemptions. `python3 scripts/check-docs.py --strict-links` is an optional diagnostic until its Markdown-link baseline is established.
- Use synthetic data and disposable directories only; do not run live provider, browser-login, Keychain, or release commands to demonstrate a contribution. Never post credential values, account identifiers, or private host details. A successful synthetic test does not establish operational provider acceptance.
- An ordinary public contribution needs no access to the maintainer's private infrastructure. If a required check depends on it, report the precise blocker; do not bypass it or weaken the product security contract.

For a credential-free Linux checkout, see the [public verification and audit recipe](docs/reviews/2026-12-07-public-source-history-release-audit.md). A source-check pass is not operational acceptance. The history and release audit commands are opt-in and emit redacted candidate counts; do not publish raw findings or run historical binaries.
