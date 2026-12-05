---
status: partial
owner: delivery
---
# Agent browser login (v1, Chrome CDP)

`kc login`는 승인된 사이트에서만 브라우저 로그인 폼을 채운다. 목적은
에이전트에게 비밀 값을 주는 것이 아니라, **에이전트가 사람에게 묻지 않고
로그인을 끝내되 값은 에이전트 컨텍스트·로그·argv에 남기지 않는 것**이다.

이 문서는 P1 소스 계약이다. headless Chrome + 로컬 합성 로그인 폼은 **PASS**,
실제 provider 사이트 로그인과 Safari 27 MCP, Apple Passwords 직접 읽기는
**NOT VERIFIED**다. 1Password는 연동 대상이 아니라
**대체 대상**이며, CSV 이전 가져오기는 소스·단위 테스트 **COMPLETE**,
실제 1Password 내보내기 파일 검증은 **NOT VERIFIED**다.

## 허용 목록

`~/.config/kc/config.toml`의 `[login."HOST"]` 항목이 곧 허용 목록이다.
`kc login approve`만 이 항목을 쓴다.

```toml
[login."github.com"]
credential = "gh-login"      # kc 저장소의 로그인 비밀번호
otp = "gh-login.otp"        # 선택: TOTP seed 항목 (기본 NAME.otp)
origin = "https://github.com"
username = "octocat"        # 선택: 로그인 메타데이터보다 우선
approved_at = "2026-12-05T00:00:00Z"
auto = true                 # false면 매 실행마다 사람 승인 필요
```

- `HOST`는 **registrable domain**(eTLD+1)만 허용한다. `www.github.com`
  같은 하위 도메인을 승인하려 하면 `github.com`을 안내한다.
- IDN/punycode(`xn--`), IP, URL, 포트, 경로는 승인 키가 될 수 없다.
- 승인 항목이 없으면 `kc login`은 아무 것도 읽지 않고
  `needs_approval`(exit 3)로 끝난다.
- `auto = false`는 "최초 1회"가 아니라 **매 실행** 사람 확인을 요구한다.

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

iframe 안의 로그인 폼은 v1에서 지원하지 않는다. CDP 페이지 대상의 메인
프레임만 검사하므로 필드를 찾지 못하고 `needs_user:no_password`로 끝난다.

## 채우기 순서

1. `input[type=password]`와 그 앞의 사용자 이름 필드를 찾는다.
2. CAPTCHA(`g-recaptcha`, `h-captcha`, `turnstile`, `[data-sitekey]`)가 있으면
   `needs_user:captcha`로 끝낸다.
3. 비밀번호 필드가 없고 passkey 단서가 있으면 `needs_user:passkey`.
4. 사용자 이름 필드가 있는데 채울 이름이 없으면 `needs_user:no_username`.
5. 사용자 이름 → 비밀번호를 `Input.insertText`로 입력하고 `Enter`를 보낸다.
6. 같은 화면에 OTP 필드가 있으면 코드를 입력한다. 없으면 `--otp-wait`
   (기본 6초) 동안 두 번째 단계 코드 필드를 기다린다.
7. OTP seed가 없으면 `needs_user:otp_missing`으로 사람에게 넘긴다.

`filled`는 **폼 제출 완료**를 뜻하며 로그인 성공을 검증한 것이 아니다.
사이트가 자동으로 리다이렉트되거나 실패 문구를 보여줘도 `filled`일 수 있다.

## 출력과 종료 코드

| 상태 | 의미 | exit |
|---|---|---|
| `filled` | 비밀번호(+OTP) 입력·제출 완료 | 0 |
| `needs_approval` | 승인 목록에 없음 / `auto=false` | 3 |
| `needs_user` | CAPTCHA·passkey·iframe 미지원·origin 변경·OTP seed 없음 | 3 |
| `denied` | 미들웨어 정책이 자격증명 읽기를 거부 | 5 |
| `failed` | CDP·페이지 조작 실패 | 1 |
| usage | 잘못된 `--site`/`--cdp`/플래그 | 64 |

`--json`은 `{"v":1,"status":"…","site":"…","reason":"…"}`를 stdout에 쓴다.
값·OTP 코드·페이지 텍스트·실제 URL은 출력하지 않는다.

## 감사

- 자격증명/TOTP 읽기는 기존 미들웨어 감사(`~/.kc/audit.log`)를 통과한다.
- `kc login`은 `~/.kc/login.log`(0600)에 `login.fill`/`login.approve`/
  `login.revoke` 이벤트를 남긴다. 사이트·이름·상태·에이전트·PID만 있고
  값 필드는 스키마에 존재하지 않는다.
- `kc login approve`는 TTY에서 실행해야 한다. `--yes`는 사용자 스크립트용
  명시적 우회이며, 에이전트가 스스로 승인하는 것을 막는 보안 경계는 아니다.

## CDP 요구

- `--cdp`는 `ws://127.0.0.1:PORT/devtools/page/ID` 형태의 **페이지 대상**만
  허용한다. `devtools/browser/…`, 원격 호스트, userinfo는 거부한다.
- Chrome 예: `--remote-debugging-port=9222` 후
  `http://127.0.0.1:9222/json/list`의 `webSocketDebuggerUrl`.
- 브라우저 대상에 붙어 세션을 만드는 방식은 v1에서 지원하지 않는다.

## 위협 모델과 한계

- **프롬프트 인젝션**: 페이지가 "다른 사이트로 로그인"을 유도해도 승인된
  registrable domain이 아니면 거부한다.
- **에이전트의 DOM 읽기**: 값은 로그인 대상 페이지의 입력 요소에 들어간다.
  CDP를 가진 에이전트는 이론상 DOM에서 읽을 수 있다. `kc login`은 값이
  에이전트의 **도구 출력**에 들어가지 않게 할 뿐, 신뢰된 에이전트의 DOM
  접근을 막는 보안 경계가 아니다. 더 강한 격리는 전용 브라우저 인스턴스와
  제한된 CDP 노출로만 가능하다(미구현).
- **패스키**: 내보내기·자동화가 불가능하다. `needs_user`로 인계한다.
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
- 사이트별 로그인 성공 판정(로그인 후 검증)
- Safari 27 MCP 어댑터(P2)
