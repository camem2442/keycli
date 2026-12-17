# kc documentation index

| Question | Canonical source |
|---|---|
| Commands, output and exit codes | [contracts/cli.md](contracts/cli.md) |
| Layers, extension points, folder layout | [contracts/architecture.md](contracts/architecture.md) |
| Store (backend) behavior and priority | [contracts/backends.md](contracts/backends.md) |
| External backend plugin protocol | [contracts/plugin-protocol.md](contracts/plugin-protocol.md) |
| Mac → cloud transfer | [contracts/transfer.md](contracts/transfer.md) |
| Security model and limits | [contracts/security-model.md](contracts/security-model.md) |
| Secret file delivery to HostLink | [contracts/secret-file-delivery-v1.md](contracts/secret-file-delivery-v1.md) |
| Why we decided this way | [decisions/0001-design-choices.md](decisions/0001-design-choices.md) · [0006 OpenCode execution modes](decisions/0006-opencode-execution-modes.md) · [0007 store bytes](decisions/0007-file-store-opaque-bytes.md) · [0008 atomic writes](decisions/0008-atomic-state-writes.md) · [0009 derived name policy](decisions/0009-derived-secret-policy.md) |
| Architecture audit (2026-12-05) | [reviews/2026-12-05-architecture-audit.md](reviews/2026-12-05-architecture-audit.md) |
| **Current roadmap, PR audit, G1–G6** | [planning/keycli-current-roadmap-2026-11-16.md](planning/keycli-current-roadmap-2026-11-16.md) |
| Historical implementation roadmap | [planning/roadmap.md](planning/roadmap.md) |
| v0.8 multi-agent common auth acceptance | [planning/v08-multi-agent-auth-infrastructure.md](planning/v08-multi-agent-auth-infrastructure.md) |
| v0.8.0 release conditions (CLI stabilization) | [planning/v080-release-gate.md](planning/v080-release-gate.md) |
| v0.8.0 release evidence and Cursor pilot | [planning/v080-release-evidence.md](planning/v080-release-evidence.md) |
| Mac TUI and Cursor verification matrix | [planning/v08-mac-tui-cursor-acceptance.md](planning/v08-mac-tui-cursor-acceptance.md) |
| Coding agent setup | [guides/agents.md](guides/agents.md) |
| Secret kinds (`kind`) and one-time codes (TOTP) | [guides/one-time-codes.md](guides/one-time-codes.md) |
| Apple Passwords CSV round trip | [guides/apple-passwords-csv.md](guides/apple-passwords-csv.md) |
| 1Password → keycli migration (replacement) | [guides/1password-migration.md](guides/1password-migration.md) |
| Agent browser login (Chrome CDP) | [contracts/agent-login-v1.md](contracts/agent-login-v1.md) · [guides/agent-login.md](guides/agent-login.md) |
| Apple Passwords, 1Password and CDP research | [reviews/2026-12-05-agent-login-research.md](reviews/2026-12-05-agent-login-research.md) |
| Passkey broker contract | [contracts/passkey-v1.md](contracts/passkey-v1.md) |
| OTP contract (TOTP/HOTP/Steam) | [contracts/otp-v1.md](contracts/otp-v1.md) |
| Passkey and 2FA implementation plan | [planning/keycli-passkey-2fa-2026-12-05.md](planning/keycli-passkey-2fa-2026-12-05.md) |
| Why auto-fill and periodic output (S3) is deferred | [planning/keycli-otp-s3-watch-20261126.md](planning/keycli-otp-s3-watch-20261126.md) |
| v0.9/v0.10 source landing evidence | [reviews/2026-11-10-v010-source-landing/README.md](reviews/2026-11-10-v010-source-landing/README.md) |
| Prior-art implementation research | [reviews/2026-10-24-prior-art.md](reviews/2026-10-24-prior-art.md) |

Reading order: README → cli → architecture → backends → transfer → security-model.
