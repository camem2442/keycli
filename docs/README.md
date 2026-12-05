# kc 문서 목차

| 질문 | 정본 |
|---|---|
| 명령·출력·종료 코드 | [contracts/cli.md](contracts/cli.md) |
| 계층·확장 지점·폴더 구조 | [contracts/architecture.md](contracts/architecture.md) |
| 저장소(백엔드) 동작과 우선순위 | [contracts/backends.md](contracts/backends.md) |
| 외부 백엔드 플러그인 프로토콜 | [contracts/plugin-protocol.md](contracts/plugin-protocol.md) |
| 맥 → 클라우드 전송 | [contracts/transfer.md](contracts/transfer.md) |
| 보안 모델·한계 | [contracts/security-model.md](contracts/security-model.md) |
| 왜 이렇게 정했나 | [decisions/0001-design-choices.md](decisions/0001-design-choices.md) · [0006 OpenCode 실행 모드](decisions/0006-opencode-execution-modes.md) · [0007 저장소 바이트](decisions/0007-file-store-opaque-bytes.md) · [0008 원자 쓰기](decisions/0008-atomic-state-writes.md) · [0009 파생 이름 정책](decisions/0009-derived-secret-policy.md) |
| 아키텍처 감사(2026-12-05) | [reviews/2026-12-05-architecture-audit.md](reviews/2026-12-05-architecture-audit.md) |
| **현행 로드맵·PR 감사·G1~G6** | [planning/keycli-current-roadmap-2026-11-16.md](planning/keycli-current-roadmap-2026-11-16.md) |
| 역사적 구현 로드맵 | [planning/roadmap.md](planning/roadmap.md) |
| v0.8 다중 에이전트 공통 인증 인수 | [planning/v08-multi-agent-auth-infrastructure.md](planning/v08-multi-agent-auth-infrastructure.md) |
| v0.8.0 출시 조건(CLI 안정화) | [planning/v080-release-gate.md](planning/v080-release-gate.md) |
| v0.8.0 릴리스 증거·Cursor 파일럿 | [planning/v080-release-evidence.md](planning/v080-release-evidence.md) |
| Mac TUI·Cursor 검증 매트릭스 | [planning/v08-mac-tui-cursor-acceptance.md](planning/v08-mac-tui-cursor-acceptance.md) |
| 코딩 에이전트 설정 | [guides/agents.md](guides/agents.md) |
| 비밀 종류(`kind`)와 일회용 코드(TOTP) | [guides/one-time-codes.md](guides/one-time-codes.md) |
| Apple Passwords CSV 왕복 | [guides/apple-passwords-csv.md](guides/apple-passwords-csv.md) |
| 1Password → keycli 이전(대체) | [guides/1password-migration.md](guides/1password-migration.md) |
| 에이전트 브라우저 로그인(Chrome CDP) | [contracts/agent-login-v1.md](contracts/agent-login-v1.md) · [guides/agent-login.md](guides/agent-login.md) |
| Apple Passwords·1Password·CDP 조사 | [reviews/2026-12-05-agent-login-research.md](reviews/2026-12-05-agent-login-research.md) |
| 패스키 브로커 계약 | [contracts/passkey-v1.md](contracts/passkey-v1.md) |
| OTP 계약 (TOTP/HOTP/Steam) | [contracts/otp-v1.md](contracts/otp-v1.md) |
| 패스키·2FA 구현 계획 | [planning/keycli-passkey-2fa-2026-12-05.md](planning/keycli-passkey-2fa-2026-12-05.md) |
| 자동 채움·주기 출력(S3) 보류 이유 | [planning/keycli-otp-s3-watch-20261126.md](planning/keycli-otp-s3-watch-20261126.md) |
| v0.9/v0.10 소스 랜딩 증거 | [reviews/2026-11-10-v010-source-landing/README.md](reviews/2026-11-10-v010-source-landing/README.md) |
| 선행 구현 조사 | [reviews/2026-10-24-prior-art.md](reviews/2026-10-24-prior-art.md) |

읽기 순서: README → cli → architecture → backends → transfer → security-model.
