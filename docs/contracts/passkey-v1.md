---
status: draft
owner: delivery
date: 2026-12-05
scope: passkey approval, storage and browser sequence; no real-provider acceptance
---

# 패스키 브로커 v1 (초안)

`kc passkey`가 승인된 RP에서 WebAuthn 등록·로그인을 수행하는 계약이다.
개인키는 keycli 저장소에만 있고 에이전트 출력에는 상태만 나간다.

## 1. 승인 모델

승인은 **보안 경계가 아니라 가드레일**이다. TTY 입력이나 `--yes`는 소유자
권한의 증명이 아니다. 따라서 키를 읽는 모든 경로는 다음을 독립적으로 확인한다.

1. `[passkey."HOST"]` 승인 항목이 있다.
2. 브라우저가 보고한 `location.origin`이 승인 origin과 **정확히** 일치한다
   (scheme·host·port, 끝 슬래시 제외).
3. `auto=false`면 실행마다 사람 확인을 받는다. 확인이 없으면 키를 읽지 않는다.

`internal/passkey.Authorize`가 이 게이트이며, `Deps.Authorize`가 nil이면
등록·로그인은 fail-closed로 실패한다.

승인 시점과 키 사용 시점 사이에 페이지가 이동할 수 있으므로, 키를 읽거나
쓰기 직전에 `location.origin`을 **다시** 읽어 승인 origin과 비교한다
(`Deps.Origin`). 다르면 키를 건드리지 않고 `denied`/`origin_mismatch`다.

## 2. 참조 결속

메타데이터는 `~/.kc/passkeys.json`(0600)에 있고 개인키는 secret backend에 있다.
파일을 읽을 수 있다는 사실만으로 키 참조를 신뢰하지 않는다.

- 개인키는 PKCS#8 DER을 **base64 텍스트**로 저장한다. 파일 backend는 이제
  값을 불투명 바이트(`value_b64`)로 저장하므로([ADR 0007](../decisions/0007-file-store-opaque-bytes.md))
  DER 손상은 저장소 수준에서 막혔지만, 기존 항목·키체인 경로와의 호환을 위해
  애플리케이션 계층의 base64 표기를 유지한다. base64 텍스트는 어떤 backend에서도
  손실 없이 왕복한다.
- secret 이름은 `passkey-<rp>-<rp해시8>-<cred해시8>` 형식으로 유도하며,
  `SecretName(rp_id, credential_id)` 값과 **정확히** 일치해야 한다. 다르면
  로드 단계에서 거부한다(다른 credential·일반 비밀 참조 차단). 정규화가
  손실되는 RP(`a.b`와 `a-b`)도 RP 해시가 달라 이름이 겹치지 않는다.
- 정책 미들웨어는 키를 읽을 때 이 **유도된 이름**으로 평가한다. 좁은
  allowlist는 `passkey-*` 또는 해당 이름을 포함해야 하며, `kc passkey
  approve|remove`는 config를 쓰는 사람 명령이라 정책 읽기 경로가 아니다
  ([ADR 0009](../decisions/0009-derived-secret-policy.md)).
- `public_key_cose`는 **필수**다. 비어 있거나 base64url이 아니면 로드 단계에서
  거부한다.
- 로그인 시 저장된 개인키에서 공개키(COSE)를 유도해 `public_key_cose`와
  비교한다. 다르면 브라우저에 키를 넘기지 않고 `failed`/`key_mismatch`로 끝낸다.

## 3. 브라우저 시퀀스

공통: `WebAuthn.enable` → `WebAuthn.addVirtualAuthenticator`
(ctap2, internal, resident, UV, `isUserVerified=true`,
`automaticPresenceSimulation=true`).

| 동작 | 순서 |
|---|---|
| register | 승인 게이트 → 기존 credential 스냅숏 → 패스키 생성 컨트롤 클릭 → `getCredentials` 폴링 → **RP ID가 승인 site와 같은지 확인** → **origin 재확인** → PKCS#8 저장 + 메타데이터 기록 |
| login | 승인 게이트 → 메타데이터 로드 → **origin 재확인** → 키 로드 → COSE 일치 확인 → `addCredential` → 패스키 로그인 컨트롤 클릭 → `signCount` 증가 관찰(또는 카운터 없는 credential이면 URL 변경) → signCount 갱신 |

CDP가 붙어 있는 동안만 유효하며, 브라우저 재시작 뒤에는 `addCredential`로
다시 주입한다.

## 4. 상태와 종료 코드

| status | 의미 | exit |
|---|---|---|
| `registered` | 새 credential 저장 완료 | 0 |
| `asserted` | 저장된 credential로 서명 완료 | 0 |
| `needs_approval` | RP 미승인 | 3 |
| `needs_user` | 버튼 없음·타임아웃·자격증명 없음·모호한 자격증명·consent 필요·signCount 회귀 | 3 |
| `denied` | origin 불일치·정책 거부·사용자가 consent 거부 | 5 |
| `failed` | 키/메타데이터/CDP 오류 | 1 |

이유 문자열: `not_approved`, `origin_mismatch`, `consent_required`,
`consent_declined`, `no_credential`, `ambiguous_credential`,
`suspect_credential`, `sign_count_regression`, `passkey_button_not_found`,
`timeout`, `private_key_invalid`, `key_mismatch`, `secret_unavailable`,
`metadata_read_failed`, `cdp_unavailable`.

카운터가 있는 credential은 **증가**만 성공으로 본다. 페이지 전환만으로는
서명을 증명하지 못한다. 카운터가 줄거나 사라지면 credential을 `suspect`로
표시하고 다시 등록할 때까지 사용하지 않는다.

동시 로그인이 카운터 6과 7을 관찰하고 쓰기 순서가 뒤집혀도 저장 값은
**최댓값**을 유지한다. 늦게 끝난 쓰기가 더 작은 값을 덮어써 다음 로그인이
회귀처럼 보이는 것을 막는다(`advanceSignCount`).

같은 RP에 **사용 가능한** credential이 여럿이면 `--user-name`이 필요하다
(`needs_user`/`ambiguous_credential`). `suspect` credential은 사용 가능한
것이 없을 때만 선택되어 `suspect_credential`로 보고된다.

## 5. 저장 형식

```json
{"v":1,"credentials":[{"rp_id":"github.com","credential_id":"…",
 "user_handle":"…","user_name":"…","alg":-7,"public_key_cose":"…",
 "sign_count":3,"secret":"passkey-github-com-1a2b3c4d-5e6f7a8b",
 "created_at":"…","last_used_at":"…","suspect":false}]}
```

`credential_id`는 메타데이터에 **unpadded base64url**로 저장한다. Chrome 158의
CDP `WebAuthn`은 표준 Base64(padding 포함)로 주고받으므로 경계에서 변환한다.
`Load`·`Upsert`·`Save`가 표기를 unpadded base64url로 정규화하므로 identity
비교(`Find`, `Upsert`, signCount 대조)와 저장 파일이 같은 값을 본다. 공백이
섞인 값과 비정규 Base64는 거부한다. 정규화 이전 표기로 secret 이름을 만든
파일은 `Validate`에서 fail-closed로 거부한다(패스키는 아직 배포되지 않아
실제 마이그레이션 대상이 없다).

`sign_count`가 `-1`이면 인증자가 카운터를 제공하지 않는 것이며, 매 assertion이
0을 보고한다(CDP `Credential.signCount` 계약). 이 경우 로그인 성공 판정은
페이지 전환으로만 하고 값을 0으로 덮어쓰지 않는다.

CDP가 만든 credential은 항상 카운터를 가지며 Chrome은 `signCount` 필드를
항상 보낸다. 필드가 없으면 0으로 읽는다. 따라서 `-1`은 keycli가 직접 넣거나
가져온 메타데이터에만 유효하고, 일반 등록 경로에서는 카운터 증가가 필수다.

감사 로그 `~/.kc/passkey.log`(0600)는 `passkey.approve|revoke|register|login`
이벤트와 site·credential 앞 8자·status·reason·agent·pid만 기록한다. 키·서명·
user handle 필드는 없다.

## 6. 한계

- UV는 소프트웨어로 충족된다. 승인 게이트가 보상 통제다.
- attestation은 기본 `none`이며, attestation을 요구하는 RP는 실패한다.
- iCloud/Chrome/1Password의 기존 패스키는 가져올 수 없다.
- Chrome+CDP에서만 동작한다. Safari 통합은 계획 단계다.
- 실제 provider 등록·로그인은 아직 **NOT VERIFIED**다.
- 로컬 RP 페이지(`localhost`, 실제 Chrome)로 등록→assertion 경로는
  `KC_CHROME_SMOKE=1` 테스트에서 확인했다.
