---
status: proposed
owner: delivery
date: 2026-12-05
scope: research, architecture and phased plan; no implementation
keycli_main: 154c004
---

# KeyCLI 패스키·2FA 구현 계획 (2026-12-05)

`kc login`(Chrome CDP)의 다음 단계로 **패스키(WebAuthn)** 와 남은 2FA 수단을
어디까지 keycli가 맡을지 정리한다. 이 문서는 계획이며, 어떤 항목도 아직
구현·검증되지 않았다.

## 1. 목표와 비목표

목표:

- 사람이 `kc passkey approve`로 승인한 RP(registrable domain)에서
  에이전트가 패스키 등록·로그인을 끝낸다.
- 개인키는 keycli 저장소에만 두고 에이전트 출력·로그·argv에 남기지 않는다.
- TOTP에 더해 HOTP·Steam Guard와 드리프트/재사용 방지를 지원한다.

비목표:

- iCloud Keychain·Chrome·1Password에 이미 있는 패스키의 **가져오기**
  (내보내기 API가 없다).
- push 2FA·SMS 2FA 자동 승인. 기기 바인딩이므로 `needs_user`로 인계한다.
- 브라우저를 뚫는 봇 탐지 우회. 사이트가 거부하면 `failed`로 보고한다.

## 2. 조사 근거

| 사실 | 근거 | 설계 영향 |
|---|---|---|
| CDP `WebAuthn` 도메인이 ctap2 가상 인증자를 제공하고, `Credential.privateKey`는 **P-256 PKCS#8(base64)**, `getCredentials`가 `signCount`·`userHandle`·`userName`을 돌려준다 | [CDP WebAuthn](https://chromedevtools.github.io/devtools-protocol/tot/WebAuthn/) (browser_protocol.json 확인) | keycli가 인증자 역할을 하고 키를 직접 보관할 수 있다 |
| `automaticPresenceSimulation` 기본 true, `isUserVerified` 기본 false(옵션)·`setUserVerified` 기본 true | 같은 문서 | 승인 게이트 없이는 "사람 확인"이 사라진다 → RP별 승인 필수 |
| `/usr/bin/security`는 generic/internet password만 다루고 **EC 키 생성·서명 명령이 없다**(`create-keypair`는 rsa/dh/dsa/fee) | 로컬 `security help` | SecKey 서명은 네이티브 헬퍼가 필요 |
| Touch ID ACL은 `SecAccessControl` + `LAContext`로만 설정되고, Data Protection keychain은 서명된 앱의 entitlement/provisioning profile이 필요 | [Apple: Accessing Keychain Items with Face ID or Touch ID](https://developer.apple.com/documentation/localauthentication/accessing-keychain-items-with-face-id-or-touch-id), [kSecUseDataProtectionKeychain](https://developer.apple.com/documentation/security/ksecusedataprotectionkeychain) | P1은 generic secret, P2는 서명 헬퍼 |
| macOS 14+는 third-party credential manager(AutoFill 확장)를 지원 | [passkeys.dev device support](https://passkeys.dev/device-support/) | P3에서 Safari·Chrome 정식 통합 가능 |
| `go-webauthn`은 Go 1.26/1.27 지원, keycli는 **Go 1.22** | [go-webauthn](https://github.com/go-webauthn/webauthn) | 런타임 의존으로 추가하지 않고 최소 검증기를 직접 구현 |
| Duo Push도 사용자 승인은 기기에서 이뤄지고 number matching이 표준 | [Duo Auth API](https://duo.com/docs/authapi) | push는 자동화 대상이 아님 |

## 3. 아키텍처

```text
kc CLI
 ├─ internal/passkey
 │   ├─ model.go      Credential 메타데이터(비밀 아님)
 │   ├─ store.go      ~/.kc/passkeys.json (0600, 원자적 쓰기)
 │   ├─ approval.go   config [passkey."HOST"] 승인 + Authorize 게이트
 │   ├─ authenticator.go  CDP WebAuthn 가상 인증자
 │   ├─ runner.go     register/login 시퀀스
 │   └─ result.go     상태·이유·종료 코드
 │   (verify.go는 assertion 오프라인 검증이 필요해질 때)
 ├─ internal/cdp      login에서 추출한 공용 CDP 클라이언트
 └─ backend            개인키(PKCS#8)는 기존 secret 저장소
     ├─ keychain       현재: login keychain generic password
     └─ file/age       오프라인 환경
```

### 3.1 데이터 모델

메타데이터는 비밀이 아니지만 민감하므로 `~/.kc/passkeys.json`(0600)에 둔다.
개인키만 secret backend에 넣는다. keychain 백엔드는 `Kind/URL/Username`
메타데이터를 저장하지 않으므로 별도 파일이 필요하다.

```json
{
  "v": 1,
  "credentials": [{
    "rp_id": "github.com",
    "credential_id": "base64url",
    "user_handle": "base64url",
    "user_name": "octocat",
    "alg": -7,
    "public_key_cose": "base64",
    "sign_count": 1,
    "backup_eligible": false,
    "secret": "passkey-github.com-1a2b3c4d",
    "created_at": "2026-12-05T00:00:00Z",
    "last_used_at": "2026-12-05T00:00:00Z"
  }]
}
```

secret 이름은 `passkey-<정규화 RP>-<RP해시8>-<credential해시8>`이다. 정규화가
손실돼도 RP 해시가 구분한다. 한 RP에 credential이 여럿이면 로그인에
`--user-name`이 필요하다.

### 3.2 CDP 시퀀스

```text
공통: WebAuthn.enable
      addVirtualAuthenticator{protocol:ctap2, transport:internal,
        hasResidentKey:true, hasUserVerification:true,
        isUserVerified:true, automaticPresenceSimulation:true}

register: 승인 확인 → 사이트의 "패스키 만들기" 클릭
          → getCredentials 폴링(10s) → 새 credential 저장
          → publicKeyCose·signCount·userHandle 기록

login:    승인 확인 → addCredential{저장된 PKCS#8, rpId, userHandle, signCount}
          → "패스키로 로그인" 클릭
          → signCount 증가 또는 URL 변경 관찰
          → signCount 갱신, 실패 시 credential suspect 표시
```

- 사이트의 패스키 버튼은 텍스트/aria 패턴(`passkey`, `security key`, `지문`,
  `Face ID`)으로 찾고, 찾지 못하면 `needs_user:passkey_button_not_found`.
- `WebAuthn` 도메인은 CDP가 붙어 있는 동안만 유효하다. 브라우저가 재시작되면
  다음 실행에서 `addCredential`로 다시 주입한다.

### 3.3 키 보호 3단계

| 단계 | 저장 | 서명 | Touch ID | 비고 |
|---|---|---|---|---|
| P1 | keychain generic secret (PKCS#8) | Go `crypto/ecdsa` | 없음 | 오늘 바로 가능, CGO-free |
| P2 | SecKey(EC) in keychain | 서명된 헬퍼(XPC) | `biometryCurrentSet` | 헬퍼 서명·notarization 필요 |
| P3 | DP keychain + access group | Credential Provider 확장 | 시스템 프롬프트 | Safari·Chrome 통합 |

P1의 잔여 위험: 같은 사용자 세션의 프로세스가 `security` ACL을 통과하면 키를
읽을 수 있다. 이는 현재 비밀번호 저장과 같은 수준이며, P2에서 좁힌다.

### 3.4 P2 서명 제약 (2026-12-05 조사 추가)

P2를 약속하기 전에 확인해야 할 사실:

- Data Protection keychain의 `kSecAttrAccessControl`(`.userPresence`,
  `.biometryCurrentSet`)은 **서명·provisioning profile이 있는 앱**에서만 동작한다.
  서명되지 않았거나 ad-hoc 서명된 CLI는 `SecItemAdd`에서 `-34018`을 받는다
  ([Apple Forums 794851](https://developer.apple.com/forums/thread/794851),
  [721649](https://developer.apple.com/forums/thread/721649)).
- Secure Enclave 키(`kSecAttrTokenIDSecureEnclave`)도 등록된 App ID가 필요하다
  ([Apple Forums 728150](https://developer.apple.com/forums/thread/728150)).
- 반면 legacy file-based keychain의 항목 ACL은 ad-hoc 서명 바이너리에서도
  동작하지만, 그것은 생체 인증 프롬프트가 아니라 앱 신뢰 ACL이다
  ([lox/keyring-keychain](https://github.com/lox/keyring-keychain)).

따라서 P2 착수 조건은 **(a)** 사용자의 Developer ID 서명 identity와
notarization 경로 확인, 또는 **(b)** legacy ACL만으로 만족하는 범위 축소다.
둘 중 어느 것도 아직 확인되지 않았으므로 P2의 Touch ID 보장은
**NOT VERIFIED**다.

### 3.4 2FA 처리

| 수단 | 처리 | 상태 |
|---|---|---|
| TOTP | `internal/totp` 기존 구현 | 완료 |
| HOTP | 카운터 저장·증가, 재사용 거부 | P2 |
| Steam Guard | 5자리 커스텀 알파벳 | P2 |
| 드리프트 | ±1 step 허용, 마지막 사용 step 기록 | P2 |
| push/SMS | `needs_user:push_required` / `sms_required` | 정책 |
| 패스키 | `kc passkey login` | P1 |

## 4. CLI 계약 (초안)

| 명령 | 동작 | 출력/종료 |
|---|---|---|
| `kc passkey approve HOST [--origin URL] [--yes]` | RP 승인(TTY 기본) | 0 |
| `kc passkey revoke HOST` | 승인·메타데이터 제거(키 삭제는 `--delete-key`) | 0 |
| `kc passkey sites` | 승인 목록(값 없음) | 0 |
| `kc passkey register --site HOST --cdp URL [--json]` | 등록 | `registered` / `needs_approval`(3) / `failed` |
| `kc passkey login --site HOST --cdp URL [--json]` | 로그인 | `asserted` / `needs_user`(3) / `denied`(5) |
| `kc passkey list [--json]` | RP·user·signCount만 | 0 |

이유 문자열은 안정적으로 고정한다: `not_approved`, `rp_mismatch`,
`no_credential`, `passkey_button_not_found`, `attestation_required`,
`sign_count_regression`, `cdp_unavailable`, `timeout`.

## 5. 보안 경계와 실패 모드

1. 승인은 정확한 `https` origin과 RP ID에 묶는다. 페이지 URL이 바뀌면 재확인.
2. 개인키는 loopback CDP로만 전송되고 stdout·로그·argv에 남기지 않는다.
   `kc passkey export`는 만들지 않는다.
3. UV를 소프트웨어로 충족시키므로 **승인 게이트가 보상 통제**다. 승인 없는
   RP는 `needs_approval`로 실패한다.
4. `signCount`가 줄면 fail-closed로 `needs_user`를 반환하고 credential을
   suspect로 표시한다.
5. attestation을 요구하는 RP는 `attestation_required`로 인계한다.
6. CDP가 loopback이 아니거나 `devtools/browser`면 거부한다(기존 login과 동일).

## 6. 구현 단계

### P1 — 소프트웨어 인증자 (약 1주)

진행 상황(2026-12-05): 승인·저장 기반과 CDP 등록/로그인까지 구현했다.
`kc passkey approve|revoke|sites|list|register|login`, `internal/passkey`의
model/store/approval/authorize/authenticator/runner/result/audit,
`internal/cdp` 공용 클라이언트, config `[passkey."HOST"]`.
실제 provider 등록·로그인과 assertion 오프라인 검증은 아직 **NOT VERIFIED**다.

- `internal/cdp`: `internal/login/cdp.go`에서 dial/call/eval을 추출, login 회귀 테스트 유지
- `internal/passkey`: model/store/approval/cdp/verify/result
- `internal/config`: `PasskeySite` 추가(`[passkey."HOST"]`)
- `internal/cli/passkey.go` + root 등록
- `docs/contracts/passkey-v1.md`, `docs/guides/passkey.md`
- 테스트: fake CDP(WebAuthn 도메인), 로컬 RP fixture(등록→검증→로그인),
  redaction, 승인 거부, signCount 회귀

수용 기준:

- 로컬 RP에서 등록 후 프로세스를 재시작해도 로그인된다.
- assertion이 저장된 공개키로 검증된다(rpIdHash, UP/UV, origin, signCount).
- 승인 없는 RP는 `needs_approval`(exit 3), 키·서명·userHandle이 로그에 0건.
- `go test -tags=kc_testhooks ./...` PASS, `verify.sh --suite docs/policy` PASS.

### P2 — 키체인 강화와 OTP 보강 (약 1주)

- `cmd/kc-keychain-helper`(Swift) + XPC: EC 키 생성/서명/삭제, Touch ID 프롬프트
- `internal/keychainhelper`: 헬퍼 없으면 `needs_user:keychain_helper_missing`
- HOTP/Steam·드리프트·재사용 방지
- `docs/contracts/security-model.md` 갱신

진행 상황(2026-12-05):

- **OTP 보강 완료**: HOTP(RFC 4226), Steam Guard(`encoder=steam`),
  `~/.kc/otp-state.json`(0600) 카운터/step 영속화, `kc otp --fresh`.
  계약은 [otp-v1](../contracts/otp-v1.md).
- **키체인 헬퍼 차단(BLOCKED)**: 두 가지가 겹친다.
  1. 이 Mac의 코드서명 identity는 `local.k Code Signing`(자체 서명)과
     `Apple Development`뿐이며 **Developer ID Application이 없다**(2026-12-05
     `security find-identity -v -p codesigning`). Data Protection keychain
     ACL은 provisioning profile이 필요해 `-34018`로 실패한다.
  2. 더 근본적으로, CDP `WebAuthn.addCredential`은 **PKCS#8 개인키를
     브라우저에 넘겨야** 한다. Secure Enclave/`SecKey` 비추출 키는 이 경로에
     넣을 수 없으므로 "헬퍼가 서명"하는 P2 설계는 현재 CDP 방식과 양립하지
     않는다. Touch ID로 게이트할 수 있는 것은 **키 반출 시점**뿐이다.

  따라서 Touch ID의 실제 구현 경로는 P3 Credential Provider(키가 시스템
  안에서 서명)다. P2에서는 (a) Apple Developer App ID/provisioning 확보 후
  키 반출을 Touch ID로 게이트하거나, (b) P1의 승인 게이트(`auto=false`)를
  유지한다. 둘 다 아직 **NOT VERIFIED**다.

결정(2026-12-05): **기본 권장**을 따른다.

- P2 Touch ID는 지금 구현하지 않는다. 매 사용 생체 인증은 "에이전트 자율
  로그인"이라는 목적과 충돌하고, 세션 언락도 App ID/provisioning이 필요하다.
- P1의 승인 게이트(`auto=true` 기본, `--no-auto` 예외)를 일상 경로로 유지한다.
- P3 Credential Provider는 **사람이 Safari/Chrome에서 직접 패스키를 쓰는 용도**로
  분리한다. 에이전트 로그인 경로에는 쓰지 않는다.
- 다음 우선순위는 실제 provider 수용이다.

### P3 — Credential Provider (수 주)

- 앱 번들 + `ASCredentialProviderViewController` 확장, notarization
- Safari/Chrome 실측, Touch ID per assertion
- 배포·업데이트 경로는 기존 release gate와 별도 승인

## 7. 위험과 NOT VERIFIED

- 실제 provider(GitHub 등)가 CDP 가상 인증자의 등록을 수락하는지, AAGUID·
  attestation 정책이 어떤지 **NOT VERIFIED**.
- Chrome이 macOS third-party credential provider를 실제로 호출하는지 **NOT VERIFIED**.
- Data Protection keychain을 서명 헬퍼로 쓸 때의 entitlement·배포 제약 **NOT VERIFIED**.
- headless Chrome에서 `WebAuthn` 도메인이 항상 사용 가능한지 **NOT VERIFIED**.
- 사이트가 UV/attestation을 요구할 때의 실패율은 fixture로 측정 불가.

## 8. 결정 (2026-12-05)

1. **UV는 승인 후 자율.** `kc passkey approve --no-auto`로 매 실행 확인을
   요구할 수 있다. 승인 게이트가 보상 통제다.
2. **P1 키 보호는 generic secret.** PKCS#8을 기존 keychain/file backend에
   저장한다. Touch ID는 P2 서명 헬퍼에서 붙인다.
3. **CBOR 런타임 의존은 추가하지 않는다.** P1은 CDP가 돌려주는 credential만
   사용하고, 공개키는 개인키에서 유도해 최소 CBOR 인코딩으로 기록한다.
   assertion 오프라인 검증이 필요해지면 그때 최소 디코더를 검토한다.
4. **Safari는 P3까지 범위 밖.** Chrome+CDP만 지원한다.

## 9. 참고

- [CDP WebAuthn 도메인](https://chromedevtools.github.io/devtools-protocol/tot/WebAuthn/)
- [Chrome DevTools WebAuthn 패널](https://developer.chrome.com/docs/devtools/webauthn)
- [WebAuthn Level 3](https://www.w3.org/TR/webauthn-3/)
- [passkeys.dev device support](https://passkeys.dev/device-support/)
- [Apple ASCredentialProviderViewController](https://developer.apple.com/documentation/authenticationservices/ascredentialproviderviewcontroller)
- [go-webauthn](https://github.com/go-webauthn/webauthn) (서버측 검증 참고, 런타임 의존 아님)
