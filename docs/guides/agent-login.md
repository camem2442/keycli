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
- 2단계가 패스키를 기본으로 제시해 코드 필드가 숨는 사이트는
  `--otp-path`로 방법 선택 클릭 순서를 승인한다. 아래 5절 참고.
- 한 사이트에 계정이 여럿이면 `--account`로 라벨을 붙인다. 라벨은 keycli
  안에서만 쓰고 사이트로 보내지 않는다. 라벨은 출력과 감사 로그에 남을 수
  있으므로 이메일 대신 `primary` 같은 별칭을 쓴다. `status`의 계정 라벨은
  요청값이며, 현재 로그인 계정의 신원을 확인한 값은 아니다.

```bash
kc login approve example.com --credential demo-primary --account primary
kc login approve example.com --credential demo-secondary --account secondary

kc login --site example.com --account primary --cdp http://127.0.0.1:9222 --json
kc login status --site example.com --account secondary --cdp http://127.0.0.1:9222
```

## 2. 에이전트: 로그인

세션이 유지되는 **전용 프로필**로 Chrome을 띄운다. browser-console 스킬과 같은
프로필을 쓰면 콘솔 자동화와 로그인 브로커가 같은 세션을 공유한다.

```bash
open -na "Google Chrome" --args --remote-debugging-port=9222 \
  --user-data-dir="$HOME/.local/share/browser-console/profile"
```

로그인 페이지로 이동한 뒤, **HTTP 엔드포인트만 넘긴다**. `kc`가
`/json/list`에서 승인 사이트에 속한 페이지를 스스로 고른다.

```bash
kc login --site github.com --cdp http://127.0.0.1:9222 --json
```

- 정확히 한 페이지가 그 사이트에 속하면 그 탭을 쓴다.
- 페이지가 없거나 둘 이상이면 **추측하지 않고** 후보 목록과 함께 exit 64로 끝난다.
  그때는 `webSocketDebuggerUrl`을 직접 지정한다:
  `kc login --site github.com --cdp 'ws://127.0.0.1:9222/devtools/page/ABC…'`.
- `--cdp`는 loopback만 허용한다. 원격 호스트·browser target·userinfo는 거부한다.
- 세션(쿠키)은 **이 프로필**에 남는다. `kc`는 쿠키를 읽거나 저장하지 않는다.
  첫 로그인만 사람이 하면 이후에는 같은 프로필로 세션이 이어진다.

결과:

```json
{"v":1,"status":"filled","site":"github.com"}
```

사람이 필요하면:

```json
{"v":1,"status":"needs_user","site":"github.com","reason":"captcha"}
```

### browser-console과 함께

browser-console 스킬이 이미 Chrome을 띄워 두었다면 같은 프로필·탭을 그대로 쓴다.

```bash
S=~/.agents/skills/browser-console/scripts
PY=~/.local/share/browser-console/venv/bin/python
$PY $S/browser.py launch --url https://github.com/login
kc login --site github.com --cdp http://127.0.0.1:9222 --json
$PY $S/browser.py minimize
```

- 로그인은 프로필에 남으므로 다음 실행에서는 `kc login`이 폼을 바로 채운다.
- `browser.py quit`은 이 프로필의 Chrome만 종료한다.

에이전트 처리 규칙:

- `ok`: 페이지가 폼을 벗어나고 세션 표시를 보여 로그인 완료를 확인했다.
- `filled`: 제출은 완료됐지만 verdict가 없다(`login_unconfirmed`/`still_on_form`).
  성공으로 단정하지 말고 `kc login status`로 확인한다.
- `rejected`: 페이지가 인증 실패를 표시했다(exit 1). 같은 값으로 재시도하지
  말고 사용자에게 자격증명을 확인받는다.
- 2단계 페이지가 코드만 요구하면 `kc login`을 다시 실행하면 된다. 이 실행은
  비밀번호를 읽지 않고 OTP만 채운다.
- `needs_user`: 브라우저를 사용자에게 보여주고 이유를 전달한다.
  `passkey`/`captcha`/`otp_missing`/`iframe_cross_origin`은 자동 우회하지 않는다.
- `needs_approval`: 사용자에게 `kc login approve …`를 요청한다.
- `denied`: 정책 변경 없이 재시도하지 않는다.

## 3. 세션 상태 확인

```bash
kc login status --site github.com --cdp http://127.0.0.1:9222 --json
```

```json
{"v":1,"status":"signed_in","site":"github.com"}
```

`signed_in`/`signed_out`/`mfa_prompt`/`captcha`/`unknown` 중 하나를 보고한다.
`mfa_prompt`는 코드 입력뿐 아니라 WebAuthn·보안 키 단계도 포함한다.

`unknown`은 "로그아웃됨"이 아니다. 사이트가 로그아웃 컨트롤을 지연 로드하거나
메뉴 안에 숨기면 로그인 상태여도 `unknown`이 나온다(예: GitHub 대시보드는
`meta[name=user-login]`만 있고 로그아웃 링크·폼이 DOM에 없다). 자동 재로그인
판정에서는 `signed_out`만 재시도 신호로 쓰고 `unknown`은 사람에게 넘긴다.
이 명령은 **자격증명을 읽지 않고** 페이지에 입력·클릭·전송을 하지 않는다.
`filled` 뒤 확인, 로그인 전 상태 점검에 쓴다.

콜드 로그인 페이지에서 페이지 평가가 한 번 실패하거나 필드가 곧 교체되는
경우(React hydration)는 내부에서 짧게 재시도한다. 그래도 실패하면
`failed` + `detect_failed`/`username_failed`로 보고한다.

## 4. 확인과 문제 해결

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
| `needs_user` + `no_password` | 같은 origin 문서에도 로그인 폼이 없음 |
| `needs_user` + `iframe_cross_origin` | 로그인 폼이 cross-origin iframe 안에 있음(사람이 처리) |
| `failed` + `cdp_unreachable` | `--cdp`가 loopback 페이지 대상이 아님 |
| `no open page belongs to this site` | 엔드포인트는 열렸지만 그 사이트 탭이 없음 — 먼저 로그인 페이지를 연다 |
| `2 pages belong to this site` | 같은 사이트 탭이 둘 이상 — `webSocketDebuggerUrl`을 직접 지정한다 |
| `needs_user` + `no_username` | `--username` 또는 `kind=login` 메타데이터 필요 |
| `needs_user` + `otp_missing` | OTP seed 항목이 없음 (`--otp`로 지정) |
| `needs_user` + `otp_path_missing` | `--otp-path` 단계가 화면에 없음 — 텍스트를 확인하거나 사람이 방법 선택 |
| `needs_user` + `captcha` | CAPTCHA·Cloudflare Turnstile. 제출 뒤 나타나는 위젯도 실패 문구 직후 재확인한다 |
| `filled` + `login_unconfirmed` | 제출 후 세션 표시·URL 변경 근거를 못 찾음 → `kc login status`로 확인 |
| `filled` + `still_on_form` | 제출 후에도 비밀번호 필드가 보임(검증 실패·JS 지연) |
| `rejected` | 페이지가 인증 실패를 표시 → 자격증명 수정 후 재시도 |

## 5. 사이트별 2단계 경로 카탈로그

일부 사이트는 2단계에서 **패스키를 기본**으로 제시하고 코드 입력을
`More options` 같은 메뉴 뒤에 숨긴다. 이때 `--otp-path`에 보이는 컨트롤의
정확한 텍스트를 순서대로 승인하면, keycli가 그 클릭만 수행하고 코드 필드가
나타나면 OTP를 채운다. 패스키 자체는 여전히 자동화하지 않는다.

```bash
kc login approve github.com --credential github.com-camem2442-gmail.com \
  --otp github.com-camem2442-gmail.com.otp \
  --otp-path "More options" --otp-path "Authenticator app" --yes
```

| 사이트 | `otp_path` | 확인일 | 비고 |
|---|---|---|---|
| `github.com` | `["More options", "Authenticator app"]` | 2026-12-06 | `/sessions/two-factor/webauthn` → `/sessions/two-factor/app`. 화면 문구가 바뀌면 `otp_path_missing`으로 안전하게 멈춘다. |
| `accounts.google.com` | `["다른 방법 시도", "비밀번호 입력"]` | 2026-12-06 | `/challenge/pk`(패스키) → `/challenge/selection` → `/challenge/pwd`. 2단계 인증이 걸린 계정은 이 경로로 비밀번호 단계가 없어 `otp_path_missing`으로 사람에게 넘긴다. |

- 단계는 **정확히 일치하는 보이는 컨트롤**만 클릭한다(부분 일치·숨은 요소 불가).
- 최대 5단계. 새 사이트는 실제 화면에서 문구를 확인한 뒤 추가하고 확인일을 남긴다.
- 문구가 바뀌면 추측하지 않고 `needs_user:otp_path_missing`으로 사람에게 넘긴다.

## 6. 하지 않는 것

- Apple Passwords 직접 읽기: macOS의 Data Protection keychain과 서명
  entitlement, Safari 자동화 창 격리 때문에 불가능하다. CSV 왕복을 쓴다.
- 패스키 자동화: 내보내기/자동 입력 API가 없다. 사람이 Touch ID로 끝낸다.
- 1Password 연동: 하지 않는다. keycli가 1Password를 대체한다. 이전은
  `kc import --format 1password-csv`로 한 번 옮긴다
  ([가이드](1password-migration.md)). `op` 서비스 계정·SDK·Connect
  백엔드는 만들지 않는다.
