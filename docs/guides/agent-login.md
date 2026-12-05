# 에이전트 브라우저 로그인

Chrome DevTools Protocol(CDP)로 승인된 사이트의 로그인 폼을 채운다.
에이전트는 `filled`/`needs_user` 상태만 받고 비밀번호·OTP 코드는 받지 않는다.

계약 정본: [agent-login-v1.md](../contracts/agent-login-v1.md).

## 1. 사용자: 사이트 승인 (최초 1회)

```bash
# 로그인 비밀번호와 OTP seed가 이미 저장돼 있어야 한다
kc set gh-login --kind login --url https://github.com --username octocat
kc set gh-login.otp --kind otp        # 선택

kc login approve github.com --credential gh-login
kc login sites
```

- `approve`는 터미널에서 실행한다. 비대화형 스크립트는 `--yes`를 명시한다.
- 승인은 `~/.config/kc/config.toml`의 `[login."github.com"]`에 기록된다.
- `kc login revoke github.com`으로 즉시 제거한다.
- `--no-auto`로 승인하면 매 실행마다 사람 확인이 필요하다.

## 2. 에이전트: 로그인

Chrome을 디버깅 포트로 띄운 뒤 페이지 대상 URL을 얻는다.

```bash
open -na "Google Chrome" --args --remote-debugging-port=9222 --user-data-dir=/tmp/kc-chrome
curl -s http://127.0.0.1:9222/json/list | jq -r '.[] | select(.type=="page") | .webSocketDebuggerUrl'
```

로그인 페이지로 이동한 뒤:

```bash
kc login --site github.com --cdp 'ws://127.0.0.1:9222/devtools/page/ABC…' --json
```

결과:

```json
{"v":1,"status":"filled","site":"github.com"}
```

사람이 필요하면:

```json
{"v":1,"status":"needs_user","site":"github.com","reason":"captcha"}
```

에이전트 처리 규칙:

- `filled`: 제출 완료. 로그인 성공 여부는 페이지에서 별도로 확인한다.
- `needs_user`: 브라우저를 사용자에게 보여주고 이유를 전달한다.
  `passkey`/`captcha`/`otp_missing`은 자동 우회하지 않는다.
- `needs_approval`: 사용자에게 `kc login approve …`를 요청한다.
- `denied`: 정책 변경 없이 재시도하지 않는다.

## 3. 확인과 문제 해결

```bash
kc login --site github.com --dry-run --json   # 값 읽기·CDP 연결 없음
kc login sites --json                         # 승인 목록
kc login approve github.com --credential gh --force --yes   # 기존 승인 변경
kc audit --since 1h                           # 자격증명 읽기 감사
```

| 증상 | 원인 |
|---|---|
| `needs_approval` | 사이트 미승인 또는 `auto=false` |
| `failed` + `origin_mismatch` | 브라우저가 승인된 **정확한** origin이 아님 |
| `needs_user` + `origin_changed` | 비밀번호 입력 직전에 페이지가 다른 origin으로 이동 |
| `needs_user` + `no_password` | 로그인 폼이 iframe 안에 있거나 아직 렌더링되지 않음 |
| `failed` + `cdp_unreachable` | `--cdp`가 loopback 페이지 대상이 아님 |
| `needs_user` + `no_username` | `--username` 또는 `kind=login` 메타데이터 필요 |
| `needs_user` + `otp_missing` | OTP seed 항목이 없음 (`--otp`로 지정) |
| `filled`인데 로그인 안 됨 | 사이트 검증·리다이렉트·2단계 정책 차이 |

## 4. 하지 않는 것

- Apple Passwords 직접 읽기: macOS의 Data Protection keychain과 서명
  entitlement, Safari 자동화 창 격리 때문에 불가능하다. CSV 왕복을 쓴다.
- 패스키 자동화: 내보내기/자동 입력 API가 없다. 사람이 Touch ID로 끝낸다.
- 1Password 연동: 하지 않는다. keycli가 1Password를 대체한다. 이전은
  `kc import --format 1password-csv`로 한 번 옮긴다
  ([가이드](1password-migration.md)). `op` 서비스 계정·SDK·Connect
  백엔드는 만들지 않는다.
