# Security policy

KeyCLI handles credentials. Use a currently supported stable release and check its release notes; release candidates are not stable releases. The documented trust model is in [security-model.md](docs/contracts/security-model.md).

Use a dedicated least-privilege credential, select only the intended names with `kc exec --only <name> --require -- <command>`, and keep MCP secret-value access disabled unless a trusted client explicitly needs it. A child process receiving an environment variable can read it; KeyCLI's same-user policy is a guardrail, not an operating-system sandbox. Do not share real credentials, OTP seeds, logs containing secret values, private paths or account identifiers in issues or PRs.

For suspected security issues, use GitHub's private vulnerability reporting if enabled for this repository; otherwise request a private reporting channel from the maintainer without posting exploit details, credentials or proof containing real data. Provide affected version, minimal synthetic reproduction and impact. Please coordinate disclosure and rotate any exposed credentials through their issuer.

Public checksums provide integrity relative to the published checksum; they do not on their own establish independently verified build provenance.
