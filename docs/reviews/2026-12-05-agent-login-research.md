---
status: accepted
owner: delivery
date: 2026-12-05
scope: research and P1 decision; no real-site or provider acceptance
---
# 에이전트 브라우저 로그인 조사 (Apple Passwords · 1Password · CDP)

## 질문

1. Apple Passwords와 1Password의 기능을 keycli가 어디까지 인수할 수 있는가.
2. 맥에서는 Apple Passwords 자동 입력을 사람이 계속 쓰되, browser-console /
   computer-use 에이전트가 사용자에게 인증을 요구하지 않고 웹 로그인을
   끝낼 수 있는가.

## 결론

- **Apple Passwords를 에이전트가 직접 읽는 것은 불가능하다.** 저장소가
  Data Protection keychain(iCloud Keychain)이고, 서드파티 프로세스는 서명
  entitlement와 사용자 존재(Touch ID) 없이 읽을 수 없다. macOS 26부터는
  역공학 헬퍼도 allowlist 브라우저가 아니면 실행 즉시 SIGKILL된다. Safari
  자동화 창도 AutoFill 데이터에 접근하지 못한다.
- **1Password는 서비스 계정으로 무인 읽기가 가능하지만, 채택하지 않는다.**
  `op` CLI/Go SDK, vault 범위·읽기 전용·시간/일 rate limit. 데스크톱 앱
  연동은 Touch ID 세션(10분 유휴/12시간) 때문에 무인 에이전트에 부적합하다.
  사용자 결정(2026-12-05)은 **1Password를 활용하는 것이 아니라 keycli가
  대체하는 것**이다. `op` 백엔드·서비스 계정 연동은 비목표다.
- **에이전트 로그인의 핵심은 비밀 노출이 아니라 채우기 브로커다.** Chrome
  CDP에는 비밀번호 관리자 autofill API가 없으므로, keycli가 승인된
  사이트에서 직접 타이핑하고 에이전트에는 상태만 돌려줘야 한다.

## 근거

### Apple Passwords

| 사실 | 출처 |
|---|---|
| Passwords 앱 데이터는 Data Protection keychain이며 `security` CLI는 레거시 파일 키체인만 지원 | [Apple StackExchange](https://apple.stackexchange.com/questions/476247/does-passwords-app-have-a-cli), [Figment](https://figment.so/icloud-keychain-api) |
| 사용자 저장 비밀번호·패스키는 시스템 관리 access group에 있어 일반 앱이 읽을 수 없음. 접근에는 서명 entitlement + 사용자 존재 필요 | [Figment](https://figment.so/icloud-keychain-api), [Security framework 사례](https://pkg.go.dev/github.com/asnowfix/secret) |
| macOS 26+ 헬퍼는 allowlist 서명 브라우저만 실행 가능 | [apwh](https://github.com/bryanmatteson/keychain-tools/blob/main/apwh/README.md), [apw](https://github.com/bendews/apw) |
| Safari WebDriver/MCP 자동화 창은 AutoFill·방문 기록에 접근 불가 | [Apple WebDriver](https://developer.apple.com/documentation/webkit/about-webdriver-for-safari), [Safari MCP 정리](https://readus247.com/safari-mcp-server/) |
| 공식 스크립팅 경로는 File > Export(CSV) | [Apple Support](https://support.apple.com/guide/passwords/export-passwords-mchl35b12625/mac) |
| 패스키는 macOS 26+에서 사용자 시작 CXP 전송만 허용 | [WWDC25](https://developer.apple.com/videos/play/wwdc2025/279/) |

로컬 확인: macOS 27.2.1, `/usr/bin/safaridriver --mcp` 존재(Safari 27).
자동화 창이 AutoFill을 못 읽는다는 제약은 이 환경에도 그대로 적용된다.

### 1Password

| 경로 | 무인 | 범위 | 제약 |
|---|---|---|---|
| 데스크톱 앱 연동 | ❌ | 전 계정 | 터미널당 Touch ID, 10분 유휴/12시간 ([보안 모델](https://www.1password.dev/cli/app-integration-security)) |
| 서비스 계정 | ✅ | 지정 vault | Personal/Private/Employee 불가, rate limit ([CLI](https://www.1password.dev/service-accounts/use-with-1password-cli)) |
| Go SDK v0.5.0 | ✅ | resolve/resolveAll | Go 1.24 요구, 패스키 미지원 ([pkg.go.dev](https://pkg.go.dev/github.com/1password/onepassword-sdk-go)) |
| 브라우저 확장 autofill | ❌ | — | 공개 API 없음 |

로컬 확인: `op` 2.40.0, 1Password.app + Safari 확장 설치.
KeyCLI는 Go 1.22이므로 SDK 대신 `op` 셸 실행 백엔드가 현실적이다.

### 브라우저 자동화

- Chrome CDP는 입력 이벤트(`Input.insertText`, `Input.dispatchKeyEvent`)만
  제공하고 비밀번호 관리자 autofill 명령은 없다.
- Safari 27 MCP는 클릭·타이핑·DOM·스크린샷을 제공하지만 저장 비밀번호에는
  접근하지 못한다.
- 패스키는 CDP 가상 인증자가 테스트 전용이며 실제 iCloud/1Password 패스키는
  내보내기·자동화할 수 없다.
- CAPTCHA·푸시 2FA·신규 기기 확인은 사람 인계가 필요하다.

### 브라우저 선택 (2026-12-05)

**결정: Chrome stable + 역할별 전용 프로필을 그대로 쓴다.** 렌더링 엔진 교체,
경량 엔진(Lightpanda·Obscura), 에이전트 브라우저(Opera Neon)는 채택하지 않는다.

| 후보 | 판정 | 근거 |
|---|---|---|
| Chrome stable + 전용 `--user-data-dir` | **채택** | `browser-console`·`kc login`이 이미 이 표면으로 병합됨. Chrome 136+는 기본 프로필에서 디버깅 포트를 무시하므로 전용 프로필이 필수 |
| Chrome for Testing / Playwright Chromium | CI·합성 테스트만 | 버전 고정은 재현성에 유리하나, 실제 provider 로그인 판정을 PASS로 승격하지 않는다 |
| Lightpanda | 비채택 | 렌더링을 하지 않아 가시성 기반 outcome 판정이 성립하지 않음. 쿠키·세션이 실행 간 유지되는 기본 동작이 승인 origin 경계와 반대 |
| Obscura | 비채택(추출 용도 후보) | 자체 엔진이라 폼 제출·iframe·가시성 동작이 Chrome 실측과 다를 수 있음 |
| Opera Neon | 비채택 | Chromium 전체 + Opera 기능 + AI 레이어로 무게 이점이 없고, 월 $19.90 구독이 필요. `opera-browser-cli`는 automation flag를 기본으로 세팅한다 |

재검토 조건:

1. 대량 추출·CI에서 메모리가 실제 병목이 될 때 → 경량 엔진을 **추출 전용**으로 검토.
2. Chrome이 전용 프로필에서도 CDP를 막을 때 → 대안 표면 탐색.
3. 에이전트 네이티브 기능이 제품 요구가 될 때 → Neon 등 실험 후 수용 여부 판단.

주의: Chrome은 자동 업데이트된다. 아래 검증치는 Chrome 158 기준이므로,
주 버전이 바뀌면 로컬 합성 로그인 스모크(`ok`/`signed_in` 판정)를 재실행한다.

NOT VERIFIED: Lightpanda·Obscura로 `kc login` 스모크 실행, Neon의 CDP 연결과
automation flag 해제 후 로그인 동작. 위 표의 비채택 판정은 문서·소스 근거이며
실측 비교가 아니다.

## 결정 (2026-12-05)

1. **Chrome CDP 먼저.** `kc login --cdp`를 P1로 구현한다. Safari MCP는 P2.
2. **사이트별 최초 1회 사람 승인 + 승인 후 allowlist 자율.**
   `[login."HOST"]`가 허용 목록이며, `kc login approve`만 쓴다.
   `auto=false`는 매 실행 재승인이다.
3. **값은 에이전트에 주지 않는다.** `kc login`은 상태만 출력하고,
   비밀번호·OTP는 keycli 프로세스가 CDP로 입력한다.
4. **origin은 브라우저가 보고한 실제 URL로 검증한다.** registrable domain,
   https, 승인 origin과의 정확한 일치(scheme·host·port). 에이전트 입력 URL은
   신뢰하지 않는다. iframe 폼은 지원하지 않는다.
   → **P2에서 갱신**: 같은 origin iframe(깊이 3)은 지원하고, cross-origin은
   `needs_user:iframe_cross_origin`으로 인계한다. 현재 계약은
   [agent-login-v1.md](../contracts/agent-login-v1.md)를 따른다.
5. **자동 우회하지 않는다.** CAPTCHA/passkey/OTP seed 없음은 `needs_user`.
6. **Apple Passwords는 CSV 왕복만.** 실시간 읽기·autofill 자동화는 비목표.
7. **1Password는 대체 대상이다.** `op` 서비스 계정·SDK·Connect 백엔드를
   만들지 않는다. 이전은 1Password CSV 내보내기 → keycli
   `import --format 1password-csv` 경로로 구현했다(실제 내보내기 파일 검증은
   NOT VERIFIED).

### 1Password 대체 범위

- 대체: 로그인 자격증명, TOTP, note, URL/username, 저장소 이름공간.
- 대체하지 않음: 패스키, 공유 그룹, 첨부파일, Watchtower, 브라우저 확장 UI.
- 이전 경로: 1Password 8 CSV 내보내기 →
  `kc import --format 1password-csv`. 헤더 변형(`Url`/`Website`,
  `OTP`/`OTPAuth`/`One-Time Password`)을 허용하고, OTP는 기본 보관,
  archived는 기본 건너뛴다. [가이드](../guides/1password-migration.md)

## 구현 범위 (P1)

- `internal/login`: 사이트/allowlist, origin 검증, CDP 클라이언트,
  입력 시퀀스, OTP 후속 단계, 결과 상태, JSONL 감사.
- `kc login`, `kc login approve|revoke|sites`.
- `internal/opcsv` + `kc import --format 1password-csv`: 1Password를
  연동하지 않고 한 번 이전하는 경로(OTP 기본 보관, archived 기본 제외).
- 테스트: 가짜 CDP 서버로 채우기·OTP·origin 거부·CAPTCHA·passkey·
  OTP 없음·값 비노출. Linux CI에서 브라우저 없이 실행 가능.
- 문서: [agent-login-v1.md](../contracts/agent-login-v1.md),
  [agent-login.md](../guides/agent-login.md).

## 검증 상태

| 항목 | 상태 |
|---|---|
| 단위·가짜 CDP 통합 테스트 | PASS (로컬) |
| Linux CI (`verify.sh --suite all`) | NOT VERIFIED |
| 실제 Chrome + 로컬 합성 로그인 폼 | PASS (headless Chrome, `filled`, POST 수신, 로그에 값 없음) |
| 실제 provider 사이트 로그인 | NOT VERIFIED (일회용 계정 필요) |
| Safari 27 MCP 어댑터 | NOT IMPLEMENTED |
| 1Password `op`/SDK/Connect 연동 | NOT ADOPTED (대체 대상) |
| 1Password CSV 이전 가져오기 | COMPLETE (소스·단위 테스트); 실제 1Password 내보내기 파일 **NOT VERIFIED** |
| Apple Passwords 직접 읽기 | BLOCKED (플랫폼 제약) |
| 패스키 자동 로그인 | BLOCKED (플랫폼 제약) |
| computer-use(AX/CGEvent) 어댑터 | NOT IMPLEMENTED |

## 남은 위험

- 에이전트가 CDP로 로그인 후 DOM의 값을 읽을 수 있다. 브로커는 도구 출력
  노출만 막는다. 강한 격리는 전용 브라우저 인스턴스가 필요하다.
- `filled`는 로그인 성공이 아니다. 사이트별 성공 판정은 별도 계약이 필요하다.
- 승인 게이트는 TTY/`--yes` 가드레일이지 보안 경계가 아니다.
- 로컬 합성 폼은 확인했다. 실 사이트의 React controlled input·2단계
  리다이렉트·iframe 로그인은 provider 스모크 전까지 **NOT VERIFIED**다.
