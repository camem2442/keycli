# Contributing

Describe the user problem and a small reproducible change. Use a branch and PR; include a synthetic regression test for behavior changes. Preserve documented CLI output and exit-code contracts; flag breaking changes explicitly rather than silently changing existing consumers.

Run `bash verify.sh --suite unit`, `bash verify.sh --suite docs` and `bash verify.sh --suite policy` for applicable changes. Do not use a real Keychain, user store, cloud credential, production provider or private host in tests. Use existing fake backends and temporary directories. Report the exact test commands and any tests not run. Do not publish releases or dispatch private runner jobs as part of an ordinary contribution.

For security reports, follow [SECURITY.md](SECURITY.md); never attach real secret values. Keep patches narrowly scoped and preserve third-party attribution.
