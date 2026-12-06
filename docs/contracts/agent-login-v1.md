---
status: partial
owner: delivery
---
# Agent browser login (v1, Chrome CDP)

`kc login`는 승인된 사이트에서만 브라우저 로그인 폼을 채운다. 목적은
에이전트에게 비밀 값을 주는 것이 아니라, **에이전트가 사람에게 묻지 않고
로그인을 끝내되 값은 에이전트 컨텍스트·로그·argv에 남기지 않는 것**이다.

이 문서는 P1 소스 계약과 P2 추가분(결과 판정, `kc login status`, 같은
origin iframe)을 다룬다. headless Chrome + 로컬 합성 로그인 폼(top-level,
same-origin iframe)은 **PASS**, 실제 provider 사이트 로그인과 Safari 27 MCP,
Apple Passwords 직접 읽기는 **NOT VERIFIED**다. 1Password는 연동 대상이 아니라
**대체 대상**이며, CSV 이전 가져오기는 소스·단위 테스트 **COMPLETE**,
실제 1Password 내보내기 파일 검증은 **NOT VERIFIED**다.

## 허용 목록

`~/.config/kc/config.toml`의 `[login."HOST"]` 항목이 곧 허용 목록이다.
`kc login approve`만 이 항목을 쓴다.

```toml
[login."github.com"]
credential = "gh-login"      # kc 저장소의 로그인 비밀번호
otp = "gh-login.otp"        # 선택: seed 항목 (기본 <canonical credential>.otp)
origin = "https://github.com"
username = "octocat"        # 선택: 로그인 메타데이터보다 우선
approved_at = "2026-12-05T00:00:00Z"
auto = true                 # false면 매 실행마다 사람 승인 필요
otp_path = ["More options", "Authenticator app"]  # 선택: 2단계 방법 선택 클릭 순서
```

- `otp_path`는 **보이는 컨트롤의 정확한 텍스트**만 받는다(최대 5단계, 각 1-80자).
  비밀번호 제출 뒤 패스키가 기본으로 제시되어 코드 필드가 숨은 사이트에서,
  사용자가 승인한 클릭 순서로 코드 필드를 드러낸다. 한 단계라도 정확히
  일치하는 보이는 컨트롤이 없으면 추측하지 않고 `needs_user:otp_path_missing`으로
  끝난다. 이 순서는 비밀번호 단계 **이전에는 실행되지 않는다**.

- 같은 사이트에 계정이 여럿이면 키를 `HOST#ACCOUNT`로 쓴다. `ACCOUNT`는
  keycli 안에서만 쓰는 라벨(1-40자, 영문·숫자·`. _ - @ +`)이며 사이트로
  전송되지 않는다. `#`이 없는 키는 기존 단일 계정 승인과 같다.

```toml
[login."google.com"]              # --account 없는 기본 승인
credential = "accounts.google.com-alpachacao-gmail.com"

[login."google.com#camem2442"]    # 같은 사이트의 두 번째 계정
credential = "accounts.google.com-camem2442-gmail.com"
```

- `kc login --site HOST --account ACCOUNT`, `kc login status --account`,
  `kc login revoke HOST --account`가 같은 키를 고른다. `--account`를 빼면
  `#` 없는 키를 쓴다.
- `HOST`는 **registrable domain**(eTLD+1)만 허용한다. `www.github.com`
  같은 하위 도메인을 승인하려 하면 `github.com`을 안내한다.
- IDN/punycode(`xn--`), IP, URL, 포트, 경로는 승인 키가 될 수 없다.
- 승인 항목이 없으면 `kc login`은 아무 것도 읽지 않고
  `needs_approval`(exit 3)로 끝난다.
- `auto = false`는 "최초 1회"가 아니라 **매 실행** 사람 확인을 요구한다.

## 파생 secret 이름과 정책

`kc login`이 읽는 이름은 승인 항목에서 유도된다.

| 읽기 | 이름 | 예 |
|---|---|---|
| 비밀번호 | `credential` | `gh-login` |
| OTP seed | `otp` 또는 `<canonical credential>.otp` | `gh-login.otp` |

`middleware = ["audit", "policy"]`에서 정책은 **실제 조회 이름**으로 평가된다.
에이전트 allowlist가 `github` 같은 별칭만 허용하면 승인 게이트를 통과해도
자격증명 읽기에서 `denied`(exit 5)가 된다. 자격증명과 파생 이름을 함께
허용한다.

```toml
[policy.agent.codex]
allow = ["gh-login", "gh-login.otp"]
```

`kc login approve`/`revoke`는 config를 쓰는 사람 명령이며 정책 읽기 경로가
아니다. 정책은 **읽기 가드레일**이지 쓰기·승인 권한이 아니다. 결정 배경은
[ADR 0009](../decisions/0009-derived-secret-policy.md)에 있다.

## origin 검증

에이전트가 준 URL은 신뢰하지 않는다. `kc login`은 CDP로 브라우저의 실제
`location.href`를 읽어 다음을 확인한다.

1. `https` (개발용 `http`는 `--allow-http` + localhost만).
2. 승인된 origin과 **정확히** 같다(scheme·host·port). `kc login approve`의
   `--origin`은 참고 값이 아니라 강제 값이다. 예를 들어
   `https://github.com`을 승인하면 `https://gist.github.com`,
   `https://github.com:8443`, `http://github.com`은 거부한다.
3. 승인된 origin 자체가 사이트 소속인지도 다시 확인한다(설정 파일을 손으로
   고쳐 다른 도메인을 넣어도 동작하지 않는다).
4. 승인된 origin의 **경로**는 고정하지 않는다. 로그인 페이지 경로가 바뀌어도
   같은 origin이면 동작한다.
5. 비밀번호 입력 **직전**에 항상 origin을 다시 확인한다(사용자 이름 필드가
   없는 폼 포함). 바뀌면 비밀번호를 넣지 않고 `needs_user:origin_changed`로
   끝낸다.

같은 origin의 iframe 안에 있는 로그인 폼은 지원한다(깊이 3까지). iframe의
문서는 top 문서와 같은 JS 컨텍스트에서만 읽고, 각 문서의 origin은 브라우저가
강제한다. **cross-origin iframe은 검사하지 않는다**: 비밀번호 필드를 찾지
못했는데 cross-origin iframe이 있으면 `needs_user:iframe_cross_origin`으로
사람에게 넘긴다(내용을 추측하거나 다른 origin에 값을 넣지 않는다).

## 채우기 순서

1. top 문서와 같은 origin iframe에서 `input[type=password]`와 그 앞의 사용자
   이름 필드를 찾는다.
2. CAPTCHA(`g-recaptcha`, `h-captcha`, `turnstile`, `[data-sitekey]`)가 있으면
   `needs_user:captcha`로 끝낸다.
3. 비밀번호 필드가 없고 passkey 단서가 있으면 `needs_user:passkey`.
4. 사용자 이름 필드가 있는데 채울 이름이 없으면 `needs_user:no_username`.
5. 사용자 이름 → 비밀번호를 `Input.insertText`로 입력한다.
6. 폼의 **submit 컨트롤**을 클릭한다(없으면 `requestSubmit`, 그다음 `Enter`).
   `<form>`이 없는 페이지는 비밀번호 필드의 **가장 가까운 상위 컨테이너**에
   있는, 정확한 submit 라벨(`submit`/`sign in`/`log in`/`continue`/`next`/
   `verify` 등)의 보이는 버튼만 클릭한다. SSO(`Continue with Google` 등)와
   페이지 수준 배너는 클릭하지 않고, 해당 버튼이 없으면 `Enter`로 돌아간다.
   iframe 안 폼에는 키 이벤트가 top 문서로 라우팅될 수 있어 Enter만 쓰지 않는다.
7. 같은 화면에 OTP 필드가 있으면 코드를 입력한다. 없으면 `--otp-wait`
   (기본 6초) 동안 두 번째 단계 코드 필드를 기다린다.
8. 비밀번호 제출 뒤 패스키 단계가 보이면 `otp_path`가 설정된 경우에만 그
   순서대로 보이는 컨트롤을 클릭해 코드 필드를 찾는다. 설정이 없거나 단계가
   없으면 `needs_user`로 넘긴다.
9. 비밀번호 필드 없이 OTP 필드만 있는 페이지(이전 실행에서 넘어간 2단계)는
   **코드만** 입력·제출한다. 이 경로는 비밀번호를 읽지 않는다.
10. OTP seed가 없으면 `needs_user:otp_missing`으로 사람에게 넘긴다.

페이지 관찰은 일시적 실패를 흡수한다. 평가 오류는 250ms 간격으로 최대 3회,
필드 포커스는 최대 2초까지 기다린다. 이 재시도는 origin·자격증명 판정을
바꾸지 않는다.

## 결과 판정

제출 후 `--outcome-wait`(기본 2초) 동안 페이지를 관찰해 verdict를 고른다.
판정은 **보수적**이며 페이지 텍스트·URL은 출력하지 않는다.

| verdict | 근거 |
|---|---|
| `ok` | 비밀번호 필드가 사라지고, 페이지 URL이 제출 전과 달라지고, 같은 origin에 sign-out 같은 세션 표시가 보인다 |
| `rejected` | 보이는 alert/error 요소에 인증 실패 문구가 있다 (`login_error`) |
| `filled` | 제출은 됐지만 위 근거가 없다. `reason`은 `login_unconfirmed` 또는 `still_on_form` |

- URL 변경만으로는 `ok`가 아니다. 세션 표시가 함께 있어야 한다.
- 오류 문구는 브라우저 안에서 불리언으로만 평가하고, 텍스트를 결과·로그에
  남기지 않는다.
- 새로 나타난 CAPTCHA·passkey·OTP 요구는 `needs_user`로 되돌린다.

## 세션 상태(`kc login status`)

`kc login status --site HOST --cdp WS`는 **자격증명을 읽지 않고** 페이지가
지금 무엇을 보여주는지만 보고한다.

| 상태 | 의미 |
|---|---|
| `signed_in` | 비밀번호 필드 없음 + 세션 표시(sign-out 등) |
| `signed_out` | 보이는 비밀번호 필드가 있음 |
| `mfa_prompt` | 비밀번호 대신 코드 입력 또는 WebAuthn·보안 키 단계를 요구 |
| `captcha` | CAPTCHA 표시 |
| `unknown` | 폼도 세션 표시도 없음(cross-origin iframe 포함) |

origin 검증은 `kc login`과 동일하며, 승인 목록에 없는 사이트는
`needs_approval`(exit 3)이다. 이 명령은 입력·클릭·전송을 하지 않는다.

## 출력과 종료 코드

| 상태 | 의미 | exit |
|---|---|---|
| `ok` | 제출 후 세션 표시와 URL 변경으로 로그인 완료를 확인 | 0 |
| `filled` | 비밀번호(+OTP) 입력·제출 완료, verdict 없음 | 0 |
| `rejected` | 페이지가 인증 실패를 표시 | 1 |
| `needs_approval` | 승인 목록에 없음 / `auto=false` | 3 |
| `needs_user` | CAPTCHA·passkey·cross-origin iframe·origin 변경·OTP seed 없음·`otp_path` 단계 없음 | 3 |
| `denied` | 미들웨어 정책이 자격증명 읽기를 거부 | 5 |
| `failed` | CDP·페이지 조작 실패 | 1 |
| usage | 잘못된 `--site`/`--cdp`/플래그 | 64 |

`rejected`는 `failed`와 같은 exit 1을 쓰지만 `--json`의 `status`로 구분한다.
`rejected`를 받은 에이전트는 같은 값으로 재시도하지 않고 사람에게 알린다.

`--json`은 `{"v":1,"status":"…","site":"…","reason":"…"}`를 stdout에 쓴다.
값·OTP 코드·페이지 텍스트·실제 URL은 출력하지 않는다.

## 감사

- 자격증명/TOTP 읽기는 기존 미들웨어 감사(`~/.kc/audit.log`)를 통과한다.
- `kc login`은 `~/.kc/login.log`(0600)에 `login.fill`/`login.approve`/
  `login.revoke`/`login.status` 이벤트를 남긴다. 사이트·이름·상태·에이전트·PID만
  있고 값 필드는 스키마에 존재하지 않는다.
- `kc login approve`는 TTY에서 실행해야 한다. `--yes`는 사용자 스크립트용
  명시적 우회이며, 에이전트가 스스로 승인하는 것을 막는 보안 경계는 아니다.

## CDP 요구

- `--cdp`는 페이지 대상 `ws://127.0.0.1:PORT/devtools/page/ID` 또는 loopback
  DevTools HTTP 엔드포인트 `http://127.0.0.1:PORT`를 받는다. 엔드포인트를
  주면 `/json/list`에서 승인된 registrable domain에 속한 페이지를 **정확히
  하나** 골라 쓴다. 0개이거나 둘 이상이면 추측하지 않고 후보 목록과 함께
  exit 64로 끝난다. 엔드포인트가 돌려준 `webSocketDebuggerUrl`도 같은
  loopback 페이지 검증을 다시 통과해야 한다.
- 원격 호스트, `devtools/browser/…`, userinfo는 거부한다. 브라우저 대상에
  붙어 세션을 만드는 방식은 v1에서 지원하지 않는다.
- Chrome 예: `--remote-debugging-port=9222`로 띄운 뒤
  `kc login --site HOST --cdp http://127.0.0.1:9222`.
- 쿠키·세션의 저장소는 **브라우저 프로필**이다. keycli는 쿠키를 읽거나,
  쓰거나, 내보내거나, 따로 보관하지 않는다. 세션 만료는
  `kc login status`의 `signed_in`/`signed_out` 관측으로만 다룬다.

## 위협 모델과 한계

- **프롬프트 인젝션**: 페이지가 "다른 사이트로 로그인"을 유도해도 승인된
  registrable domain이 아니면 거부한다.
- **에이전트의 DOM 읽기**: 값은 로그인 대상 페이지의 입력 요소에 들어간다.
  CDP를 가진 에이전트는 이론상 DOM에서 읽을 수 있다. `kc login`은 값이
  에이전트의 **도구 출력**에 들어가지 않게 할 뿐, 신뢰된 에이전트의 DOM
  접근을 막는 보안 경계가 아니다. 더 강한 격리는 전용 브라우저 인스턴스와
  제한된 CDP 노출로만 가능하다(미구현).
- **패스키**: `kc login`은 패스키 화면을 자동 우회하지 않고
  `needs_user:passkey`로 넘긴다. 별도 계약 [passkey-v1.md](passkey-v1.md)의
  `kc passkey`는 승인된 RP에서 가상 authenticator로 등록·assertion을
  수행하지만, provider가 요구하는 user verification·하드웨어 키·CAPTCHA는
  사람이 끝내야 한다.
- **CAPTCHA·푸시 2FA·신규 기기 확인**: 사람이 끝내야 한다.
- **Apple Passwords**: Data Protection keychain/서명 entitlement/헬퍼 실행
  제약 때문에 에이전트가 직접 읽을 수 없다. keycli는 CSV 왕복만 지원한다.
- **1Password**: 연동하지 않는다. 사용자 결정(2026-12-05)에 따라 keycli가
  1Password를 **대체**한다. `op`/SDK/Connect 백엔드, 서비스 계정, 실시간
  동기화는 비목표다. 이전은 1Password CSV 내보내기 →
  `kc import --format 1password-csv`로 수행한다(헤더 별칭 매핑 구현). 데스크톱
  앱 연동은 Touch ID 세션이 필요해 무인 실행에도 부적합하다.

## 비목표

- 브라우저 확장/autofill UI 구현
- 패스키·CAPTCHA 자동 우회
- Apple Passwords·1Password 실시간 연동 (1Password는 대체 대상)
- Apple Passwords 실시간 읽기
- cross-origin iframe 내부 검사·자동 채움
- 제공자별 공식 로그인 확인 API 연동(관찰 휴리스틱만 제공)
- Safari 27 MCP 어댑터(P2)
