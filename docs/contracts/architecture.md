---
status: implemented
---
# 아키텍처

이 문서는 현재 소스의 구조를 설명한다. 각 기능의 동작 계약은
[cli.md](cli.md), [agent-login-v1.md](agent-login-v1.md),
[passkey-v1.md](passkey-v1.md), [otp-v1.md](otp-v1.md)가 정본이다.

## 계층과 의존 방향

```mermaid
flowchart TD
  CLI["cmd/kc → internal/cli"] --> APP["internal/app: 그래프 조립"]
  APP --> R["internal/resolve"]
  R --> MW["internal/middleware (audit·policy)"]
  R --> B["backend 레지스트리"]
  B --> E[env] & F["file (age)"] & K["keychain"] & X["kc-backend-*"]
  CLI --> LOGIN["internal/login"]
  CLI --> PK["internal/passkey"]
  CLI --> OTP["internal/totp + otpstate"]
  LOGIN --> CDP["internal/cdp"]
  PK --> CDP
  LOGIN --> SITE["internal/site"]
  PK --> SITE
  CLI --> T["internal/target"]
  T --> LEDGER["internal/ledger"]
  CLI --> DEL["delivery · auth · rotation"]
  DEL --> EG["effectgateway · hostbridge · effectclient"]
  CLI --> VER["internal/verify"]
```

- `config → resolve → backend`가 코어다. 코어는 브라우저 로그인·패스키를 모른다.
- `login`과 `passkey`는 `cdp`와 `site`만 공유한다. `passkey`는 `login`에 의존하지 않는다.
- `secretmeta`는 `resolve.Resolver`만 받는다(앱 그래프 의존 없음).
- `delivery`·`auth`·`rotation`·`effectgateway`는 별도 실행면이며 코어 읽기 경로와 분리되어 있다. `cmd/kc-gateway`, `cmd/kc-effectclient`, `cmd/kc-gateway-r0`가 그 진입점이다.
- `cmd/keycli`는 기존 이름의 별칭 바이너리다. `cmd/kc`와 같은 `internal/cli`를 쓴다.

## 하위 시스템

| 영역 | 패키지 | 계약·비고 |
|---|---|---|
| 비밀 저장·조회 | `backend`, `resolve`, `middleware`, `secretmeta`, `statefile` | [cli.md](cli.md), [plugin-protocol.md](plugin-protocol.md) |
| 브라우저 로그인 | `login`, `cdp`, `site` | [agent-login-v1.md](agent-login-v1.md) |
| 패스키 | `passkey`, `cdp`, `site` | [passkey-v1.md](passkey-v1.md) |
| OTP | `totp`, `otpstate` | [otp-v1.md](otp-v1.md) |
| 전송·배포 | `target`, `ledger`, `delivery`, `auth` | target push, delivery journal |
| 회전·효과 | `rotation`, `effectgateway`, `effectclient`, `hostbridge`, `authoritybinding` | 운영 효과·Writer/Generation |
| 검증 | `verify` | set 시점 provider 검증 |
| 가져오기 | `opcsv`, `applecsv`, `agebundle`, `exportrecv` | CSV·age 번들 |
| 출력·진단 | `clip`, `interactive`, `doctor`, `rules`, `mcp`, `plugin` | TTY·MCP·플러그인 |

## 상태 파일

| 경로 | 내용 | 쓰기 |
|---|---|---|
| `~/.config/kc/config.toml` | 승인·정책·별칭 (사람 소유 trust input) | `config.Update`: flock 안에서 다시 읽고 merge, 원자 쓰기, 0600 |
| `~/.kc/store.age` | age 암호화 비밀 저장소 | temp+fsync+rename, sidecar flock |
| `~/.kc/passkeys.json` | 패스키 메타데이터 (개인키 없음) | `statefile.WriteAtomic` + flock, 0600 |
| `~/.kc/otp-state.json` | HOTP counter·마지막 step | `statefile.WriteAtomic` + flock, 0600 |
| `~/.kc/audit.log` | 읽기 감사 (값·해시 없음) | `logfile` append, 5MiB마다 회전, 최근 2개(`.1`·`.2`) 보존 |
| `~/.kc/login.log`, `~/.kc/passkey.log` | 사이트·상태·PID (값·코드 없음) | `logfile` append, 5MiB마다 회전, 최근 2개(`.1`·`.2`) 보존 |
| `~/.kc/ledger.json` | 전송 기록·HMAC | temp+rename |
| `~/.kc/delivery-journal/` | delivery 적용 기록 | journal store |

파일 저장소의 새 값은 `value_b64`(base64)로 저장하고 `value`는 과거 평문
호환 필드로만 읽는다([ADR 0007](../decisions/0007-file-store-opaque-bytes.md)).
상태 파일 쓰기 계약은 [ADR 0008](../decisions/0008-atomic-state-writes.md)에 있다.

## 네트워크 경계

값 조회 경로(`get`/`exec`/`cp`/`export`)는 네트워크를 쓰지 않는다. 네트워크가
필요한 기능은 별도 명령·계약으로 분리되어 있다.

- `target` push: cursor API, `gh secret set`, 외부 target
- `set` 시점 provider 검증(`internal/verify`)
- `auth`·`rotation`·`identity`: provider API·OIDC·WIF
- `effectgateway`·`hostbridge`: 운영 효과 전달
- `login`·`passkey`: loopback CDP만 사용

정책·감사는 읽기 경로에만 적용된다. 네트워크 기능의 승인은 각 명령의 계약을
따른다.

## 확장 지점

1. **Backend 인터페이스** — `Get/List/Set/Delete` + `Capabilities{CanWrite, CanList, Interactive, NeedsNetwork, Available}`. 각 종류가 `init()`에서 자체 등록. 설정은 **이름 붙인 인스턴스**.
2. **Resolver** — 별칭·순서를 config에서 읽음. 우선순위: 플래그 > `KC_*` 환경변수 > config. 읽기 경로에 미들웨어 체인을 건다.
3. **미들웨어** — `func(next Lookup) Lookup`. 내장 `audit`(JSONL), `policy`(에이전트 allowlist). 정책은 읽기 이름 기준이며 쓰기·승인은 대상이 아니다([ADR 0009](../decisions/0009-derived-secret-policy.md)).
4. **Target 인터페이스** — 보내기 전용. 내장 `cursor`·`gh`, 외부 `kc-target-*`.
5. **Ledger** — 보낸 기록 `{name, target, hmac, exported_at}`. HMAC 키는 암호화 파일 안에 있다.
6. **출력 어댑터** — 클립보드: pbcopy / wl-copy·xclip(atotto) / OSC 52.
7. **외부 확장** — 하위 명령 `kc-<name>`, 백엔드 `kc-backend-<name>`([plugin-protocol.md](plugin-protocol.md)). config `[backend.*]` + `type = "external"`로만 실행.

## 폴더 구조

```
cmd/kc/                  진입점, 오류→종료 코드 매핑
cmd/keycli/              같은 CLI의 별칭 바이너리
cmd/kc-gateway/          운영 게이트웨이
cmd/kc-effectclient/     효과 클라이언트
cmd/kc-gateway-r0/       R0 호스트브리지 하네스
internal/cli/            명령 트리 조립과 비밀 명령
internal/cli/cliutil/    명령 그룹 공용 오류 타입·read context
internal/cli/cliputil/   클립보드 복사·자동 삭제 공용
internal/cli/deliverycmd/  offline delivery·auth 명령 그룹
internal/cli/mcpcmd/       MCP stdio 서버 명령
internal/cli/otputil/     OTP 코드 파생 공용
internal/cli/plugincmd/    외부 backend plugin 명령
internal/cli/rotationcmd/  credential rotation 명령 그룹
internal/cli/secretcmd/   get/set/ls/rm/cp/exec 비밀 명령
internal/app/            의존성 그래프 조립
internal/config/         ~/.config/kc/config.toml
internal/resolve/        별칭·순서·읽기 체인
internal/backend/        인터페이스·레지스트리·env|file|keychain|external
internal/middleware/     audit·policy 래퍼
internal/statefile/      원자 쓰기·sidecar 잠금
internal/logfile/        로그 append·크기 회전
internal/site/           registrable domain·origin 규칙
internal/login/          로그인 브로커 (script·runner·audit)
internal/passkey/        WebAuthn 브로커 (authenticator·runner·store)
internal/totp/           HOTP·TOTP·Steam
internal/otpstate/       counter·step 상태
internal/cdp/            최소 Chrome DevTools Protocol 클라이언트
internal/secretmeta/     덮어쓰기 시 메타데이터 보존
internal/target/         보내기 (cursor|gh|external)
internal/ledger/         전송 기록
internal/delivery/       배포 계획·journal
internal/auth/           OAuth·WIF
internal/rotation/       자격증명 회전
internal/effectgateway/  효과 게이트웨이
internal/hostbridge/     호스트 브리지
internal/verify/         provider 검증
internal/clip/           클립보드 어댑터
```

## 설정 예시

```toml
order = ["link", "env", "store", "work"]

[backend.store]
type = "file"
path = "~/.kc/store.age"

[backend.work]
type = "keychain"
service_prefix = "local.study.ai"   # ai-core 항목 읽기 전용

[backend.link]
type = "link"

[link.myapp]
type = "keychain"
service = "other.app.service"
account = "default"

[backend.vault]
type = "external"
plugin = "1password"
timeout = "15s"

[alias]
github = ["gh", "GITHUB_TOKEN", "GH_TOKEN"]
```

## 검증 게이트

PR은 `.github/workflows/verify.yml`의 `verify` job을 required check로 둔다.
이 job은 표준 GitHub-hosted Ubuntu runner에서 `verify.sh --suite unit|docs|policy`,
`GOOS=darwin GOARCH={arm64,amd64} go vet ./...`, `GOOS=linux GOARCH=arm64 go build ./...`를
실행한다. 기존 isolated-source 게이트가 돌리던 docs/policy/unit 범위를 유지하고
macOS cross-vet과 Linux 빌드를 더한다. 공개 저장소의 표준 runner는 무료다.

기존 `.github/workflows/test.yml`의 `isolated-source` job은 공개
self-hosted 실행을 피하기 위해 계속 skip된다. 이 job의 skip은 검증을 뜻하지
않으므로, 브라우저·기기·provider 수용은 PR에 명령·환경·결과를 별도로 남긴다.

## 알려진 한계

- 정책은 같은 UID 프로세스를 막는 보안 경계가 아니다([security-model.md](security-model.md)).
- `config.toml`은 사람이 소유한 trust input이며, 일부 섹션은 실행 권한을 준다.
- 읽기-수정-쓰기 명령은 짧은 구간에서 서로의 config 변경을 덮어쓸 수 있다(ADR 0008).
- “네트워크 없음”은 **값 조회 경로**에 한정된다. target·verify·auth·rotation·effect 기능은 네트워크를 쓴다.
