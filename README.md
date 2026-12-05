# keycli (`kc`)

**Product Goal:** AI 코딩 에이전트와 사람이 토큰·API 키·키체인 암호를 승인 창이나 복사·붙여넣기 없이 필요할 때 바로 꺼내 쓰게 하는, macOS와 헤드리스 Linux 공용 터미널 도구.

> **개발 소스(2026-11-16):** [main 2897465f](https://github.com/camem2442/keycli/commit/2897465f7abd9ca205d774c42c26cd95d5b9899a)에 v0.9/v0.10 소스를 #69로 통합하고 Linux post-merge CI를 통과했다. 정식 v0.10 릴리스나 공급자 운영 인수는 아님. [현행 로드맵·PR 13건·G1~G6](docs/planning/keycli-current-roadmap-2026-11-16.md) 참고.

> 상태: **v0.8.0** [출시](https://github.com/camem2442/keycli/releases/tag/v0.8.0) — 공통 인증 CLI 안정화(정책 deny·alias 충돌 거부·`policy_digest`·`exec --require`·import 덮어쓰기 거부), 로컬 기본 설치 pin([증거](docs/planning/v080-release-evidence.md)). Cloud Agent 기본 pin은 v0.7.2 유지. v0.7.0 운영 종결: [release gate](docs/planning/v07-release-gate.md). v0.8.0은 공통 인증 CLI 안정화 릴리스이며 출시 조건은 [release gate](docs/planning/v080-release-gate.md)에 있습니다. 에이전트별 운영 도입은 [로드맵](docs/planning/v08-multi-agent-auth-infrastructure.md)의 별도 소비자 조건이며 아직 끝나지 않았습니다.

> **MCP 보안 버전 구분:** 게시된 **v0.7.2**는 `kc mcp` 기본 도구를 메타데이터·진단으로 한정하고 비밀 값은 `--allow-secret-values`를 명시해야 합니다. **v0.7.1 이하의 MCP는 `get_secret`을 기본 노출**하므로 공유 에이전트에 연결하기 전 실제 설치 버전 확인이 필요합니다. 릴리스 바이너리의 Linux 다운로드·SHA256·격리 재설치 인수 근거는 [v072-release-evidence.md](docs/planning/v072-release-evidence.md)를 참조하세요.

## 사용 흐름 (설계)

```bash
# 사람: 한 번 저장
kc set openai --clip          # 클립보드 값을 저장하고 클립보드 비움
kc set github --kind token    # 종류 표시(login|token|key|otp|note), ls --json에 실림
kc set mybank --kind login --url https://bank.example --username me
kc link groq keychain:local.study.ai.groq

# 에이전트: 필요할 때 꺼냄
kc ls --json                  # 이름·출처 메타만 (정책 거부 이름은 기본 숨김)
kc audit --since 1h           # 읽기 감사 로그 (값 없음)
kc exec --only github -- gh pr list
kc rules --write AGENTS.md     # 에이전트 규칙 블록 삽입
kc doctor --json
kc mcp                      # v0.7.2 기본 메타데이터 전용, get_secret은 명시적 opt-in
kc interactive              # TTY에서 대화형 관리

# 사람: 복사
kc cp                         # 목록에서 골라 복사, 30초 뒤 자동 삭제
kc cp mybank_otp --otp        # 2FA 코드를 복사(30초 뒤 삭제)
kc otp mybank_otp             # 터미널에서만 코드 확인, 파이프는 --stdout 필요

# 에이전트 브라우저 로그인 (사이트별 1회 승인)
kc login approve github.com --credential gh-login
kc login --site github.com --cdp ws://127.0.0.1:9222/devtools/page/ID --json

# 맥 → 클라우드
kc push cursor --env-id … TOKEN   # Cursor 환경 시크릿
kc push gh --user MY_TOKEN        # gh secret (stdin)
kc push cloudflare --worker NAME TOKEN  # Worker secret (wrangler, stdin)
kc export --format dotenv A B       # 클립보드 dotenv
kc export A --to age1… | ssh vm kc import
kc export A --format csv --output-file /tmp/kc.csv --allow-plaintext  # Apple Passwords 가져오기용
kc import --format 1password-csv --input-file 1password.csv --allow-plaintext --dry-run  # 1Password 대체 이전
```

## 시작

| 질문 | 문서 |
|---|---|
| 에이전트 작업 규칙 | [AGENTS.md](AGENTS.md) |
| 현재 작업·인계 | [HANDOFF.md](HANDOFF.md) |
| 문서 목차 | [docs/README.md](docs/README.md) |
| CLI·출력·종료 코드 계약 | [docs/contracts/cli.md](docs/contracts/cli.md) |
| 아키텍처·확장 지점 | [docs/contracts/architecture.md](docs/contracts/architecture.md) |
| 외부 백엔드 플러그인 | [docs/contracts/plugin-protocol.md](docs/contracts/plugin-protocol.md) |
| 보안 모델과 한계 | [docs/contracts/security-model.md](docs/contracts/security-model.md) |
| 에이전트별 설정 | [docs/guides/agents.md](docs/guides/agents.md) |
| v0.8 공통 인증 인수 계획 | [v08-multi-agent-auth-infrastructure.md](docs/planning/v08-multi-agent-auth-infrastructure.md) |

## 이름

저장소·패키지 이름은 `keycli`, 명령은 `kc`. 설치 시 `kc`와 `keycli` 두 이름을 모두 제공한다. 근거는 [결정 0001](docs/decisions/0001-design-choices.md).

## 언어·의존성

순수 Go(`CGO_ENABLED=0`). 값 조회 경로(`get`/`exec`/`cp`/`export`)는 네트워크를 쓰지 않는다. 네트워크는 `target` push, `set` 시점 provider 검증, `auth`·`rotation`·`effectgateway`처럼 별도 계약을 가진 명령에만 있다. cobra, filippo.io/age, BurntSushi/toml, atotto/clipboard. macOS 키체인은 `/usr/bin/security` 직접 호출.

## 설치

**Cloud / Linux (권장, 인증 불필요):** GitHub Release 바이너리 또는 `go install`:

```bash
curl -fsSL https://raw.githubusercontent.com/camem2442/keycli/main/scripts/install.sh | bash
# 또는
go install github.com/camem2442/keycli/cmd/kc@latest
```

`scripts/install.sh` 기본은 `v0.8.0`이며 `KC_INSTALL_REF=v0.7.2`로 이전 태그에 롤백할 수 있다. release 바이너리 경로(curl·`gh release download`)는 릴리스 `SHA256SUMS`와 대조한 뒤에만 설치하며, 합계 파일이 없거나 불일치하면 중단한다. `gh release download`는 `gh` 로그인 시 선택 경로.

**Mac (로컬 개발):** `bash scripts/lifecycle.sh build-dev --install` → `~/.local/bin/kc` (+ `keycli` symlink). 검증: `./verify.sh --suite release`.

**Cursor Cloud Agent:** `bash scripts/cloud-install.sh` (기본 릴리스 `v0.7.2` + SHA256, `kc doctor --json`). 상세: [docs/guides/cloud-agent.md](docs/guides/cloud-agent.md).

**제거:** `bash scripts/lifecycle.sh uninstall`

## Linux 빠른 시작

```bash
# age identity: 없으면 ~/.kc/receiver.key(0600)에 만들고, 있으면 그대로 사용한다.
# --print-identity는 identity(비밀값)를 stdout으로 낸다 — 로그에 남기지 말 것.
export KC_KEY="$(go run ./cmd/kc init --print-identity 2>/dev/null)"

# 또는 age-keygen(1)으로 생성한 identity 한 줄을 KC_KEY에 넣기

printf 'my-token' | kc set demo
kc get demo
kc ls --json
```

`kc init`(별칭 `keygen`)은 `KC_KEY` → `~/.kc/receiver.key` → 키체인 `kc.age` 순으로 **기존 identity**를 찾아 그 공개 recipient(`age1…`)를 stdout에 출력한다. identity가 없을 때만 새로 만든다. 따라서 스크립트에서 recipient가 필요하면 `kc init`을 반복해도 같은 값이 나온다.

macOS에서는 `KC_KEY` 대신 키체인 항목 `kc.age` / 계정 `kc`에 age identity를 저장할 수 있다(**NOT VERIFIED**: 실 Mac).

테스트 전용: `config.toml`에 `allow_test_hooks = true` 또는 `-tags=kc_testhooks` 빌드일 때만 `KC_SECURITY`, `KC_TEST_KEYCHAIN`, `KC_CLIP_*` 오버라이드가 동작한다. 실제 클립보드를 쓰는 clip 테스트는 `kc_testhooks` 태그에서만 컴파일되므로 태그 없는 `go test ./...`는 클립보드를 건드리지 않는다. Linux CI는 [cmd/fakesecurity](cmd/fakesecurity)를 `KC_SECURITY`로 가리킨다.

## License

[MIT](LICENSE)
