---
status: implemented
---
# 맥 → 클라우드 전송 계약

원칙: **필요한 토큰만, 대상별로.** 저장소 전체 + `KC_KEY` 동기화는 하지 않는다([결정 0001](../decisions/0001-design-choices.md)).

## 경로 우선순위

1. **플랫폼 시크릿 → env 백엔드** (기본). 클라우드에 kc 저장소·`KC_KEY` 불필요.
2. **`kc push <target>`**: 공식 API/CLI로 맥에서 직접 등록.
3. **`kc export --format dotenv`**: `.env` 붙여넣기만 지원하는 플랫폼용. 클립보드로만, 자동 삭제, 화면 출력 금지.
4. **age 암호화 전달** (`kc export --to` → `kc import`): 플랫폼 시크릿 기능이 없는 VM·컨테이너용.

## push 대상

| 대상 | 방식 | 기본값 | 비고 |
|---|---|---|---|
| `cursor` | Cursor Cloud Agents API `PUT /v1/environments/{id}/secrets/{name}` | 타입 `runtime_secret`, `--repos`로 범위 제한 | API 키: resolver 이름 `cursor-api-key`(기본 alias: `cursor_api_key`, git `[git."origin.cursor.com"]`와 동일) 또는 `KC_CURSOR_API_KEY`. 환경 ID: `--env-id` 또는 `KC_CURSOR_ENVIRONMENT_ID`. [공식 문서](https://cursor.com/docs/cloud-agent/api/endpoints) — Basic `API_KEY:` 인증, JSON body `value`/`type`/`repos`. `409 secret_name_ambiguous`, 값 1–4096바이트, 환경당 1000개. Linux httptest **PASS**; Cloud egress·401 계약 **PARTIAL** (KC-49); 성공 PUT·목록·DELETE Mac **COMPLETE** (KC-55, [증거](../planning/v07-operational-evidence.md)); `cursor_api_key` alias 경유는 dry-run만(KC-59). 팀 단위 엔드포인트: **NOT VERIFIED** |
| `gh` | `gh secret set NAME -f -` (dotenv 한 줄을 stdin) `[--user] [--repos …] --app codespaces\|actions\|agents` | `--app codespaces` | argv에 값 없음. fake `gh` 테스트 **PASS**; `--repos … --app actions` 실 호출 **PASS** (KC-49, Cloud); Mac `--repos camem2442/keycli --app actions` set/delete **COMPLETE** (KC-55, [증거](../planning/v07-operational-evidence.md)); `--user`+`codespaces`는 토큰 권한에 따라 **BLOCKED** 가능; Mac 다른 `--app`·`--user` **NOT VERIFIED** |
| `cloudflare` | `wrangler secret put NAME --name WORKER [--env E] [--config PATH]` (값 원문을 stdin) | `--worker` 또는 `--wrangler-config` 필수 | argv·로그에 값 없음, 실패 시 stderr에서 값 마스킹. 바이너리: `wrangler` 또는 테스트 훅 `KC_WRANGLER_BIN`. fake wrangler 테스트 **PASS**; 실 `wrangler` 호출·Cloud/Mac 실연동 **NOT VERIFIED** |

## export 형식

| 대상 플랫폼 | 형식 | 근거 |
|---|---|---|
| Codex Cloud, Claude Code 웹 | `--format dotenv` (클립보드) | 두 플랫폼 모두 `.env` 붙여넣기 지원 |
| Cursor | push 우선, 일괄 붙여넣기는 **NOT VERIFIED** | |
| Apple Passwords (macOS·iOS) | `--format csv` (평문 파일, `0600`·`O_EXCL`) | 앱은 CSV 가져오기만 제공하고 CLI·스크립팅 인터페이스가 없다 |

`--stdout`은 stdout이 TTY가 **아닐 때만** dotenv 출력. TTY에서는 클립보드만.

`--to-github USER`는 `https://github.com/USER.keys` 를 가져온다. **push 외 유일한 네트워크 사용** (export 시).

## Apple Passwords (CSV)

Apple Passwords 앱은 `File > Import Passwords from File`로 CSV를 읽고,
`File > Export All Passwords to File`로 6열 CSV(`Title,URL,Username,Password,Notes,OTPAuth`)를
쓴다. 두 경로 모두 **평문**이며 앱에는 CLI·스크립팅 인터페이스가 없다(`sdef` -192,
[iCloud 웹 앱 없음](../reviews/2026-11-21-gitcoord-owner-signing-key.md)). 그래서 kc는
파일로만 주고받는다.

```bash
kc export github --format csv --output-file /tmp/kc.csv --allow-plaintext
# Passwords: File > Import Passwords from File > /tmp/kc.csv > Import > Delete kc.csv

kc import --format csv --input-file ~/Downloads/Passwords.csv --allow-plaintext --dry-run
kc import --format csv --input-file ~/Downloads/Passwords.csv --allow-plaintext
```

한계와 손실:

| 항목 | 동작 |
|---|---|
| passkey | CSV에 없다(앱이 내보내지 않음) |
| 삭제 대기 항목 | 내보내기에서 빠진다 |
| 항목당 두 번째 이후 URL | 첫 URL만 남고 나머지는 표시 없이 사라진다 |
| 검증 코드 | Apple은 label 없는 `otpauth://totp?secret=…`로 쓴다. 기본 미보관, `--keep-otp`면 `kind=otp`인 `NAME.otp` 시크릿. 내보낼 때는 `NAME` 로그인 행의 `OTPAuth` 셀로 합쳐진다 |
| 값의 CRLF | kc는 바이트를 보존하는 자체 CSV 코덱을 쓴다(표준 `encoding/csv`는 인용 필드 안의 CRLF를 LF로 바꾼다) |
| Notes 셀 | 기본 미보관. `ls --json`으로 읽히는 메타데이터라 복구 코드·seed가 들어 있을 수 있다. `--keep-notes`로만 포함 |
| URL·Username | note가 아니라 `kind=login` 항목의 전용 필드(`url`, `username`)로 왕복한다. 미분류 항목은 빈 셀 |
| alias 이름 | `Resolver.Set`이 canonical로 바꾸므로 충돌 검사도 canonical로 한다(`gh` → `github`) |

`kc export --format csv`는 `kind=login` 항목의 URL·Username과, 짝이 맞는 `kind=otp` 항목이 있으면 그 `OTPAuth`를 채운다. 미분류 항목은 이 세 셀이 빈 셀이고 kc note만 Notes에 들어간다.
그래서 가져온 항목은 웹사이트 자동완성 대상이 아니다. 실제 Passwords 앱에서의
가져오기·자동완성 결과는 **NOT VERIFIED**다.

## age 전달

```bash
# 클라우드: 수신자 키 확보
kc init                       # 기존 identity(KC_KEY → receiver.key → kc.age)의 age1… 공개키만 stdout; 없으면 새로 만들어 receiver.key에 저장
kc init --print-identity      # identity(비밀값)를 stdout으로 — 스크립트용, 로그 금지
# 맥
kc export github openai --to age1...
kc export github --to-github <user>
# 클라우드
kc import < bundle.age
```

수신자 우선순위: `--to` → `--to-github`. SSH 수신자 사용 시 stderr 경고(암호문에 공개키 태그).

## 변경 추적

- 맥 로컬 원장 `~/.kc/ledger.json`: `{name, target, hmac, exported_at}`. HMAC 키는 암호화 파일 저장소의 `ledger_hmac_key` 필드. 원장 갱신과 store의 read-modify-write는 전용 `.lock` 파일 flock으로 프로세스 간 직렬화한다. `push`는 한 번의 `push`에서 여러 시크릿을 한 번의 load/save로 기록한다(`ledger.RecordAll`).
- `kc status`:보낸 뒤 값이 바뀐 항목. `kc ls --stale`은 `*` 및 `stale_export` (JSON)를 표시하며, 원장에 있는 이름만 읽는다.

## 단계별 가용성

| 환경 | 시크릿이 없는 단계 |
|---|---|
| Claude Code 웹 | 설정 스크립트 (환경변수 비어 있음) |
| Codex Cloud 구버전 | 에이전트 단계 (설정 단계에서만 존재) |
| Codespaces | 빌드 단계, dev container feature |

env에 값이 없으면 종료 코드 2와 함께 phase hint(설정·빌드 단계)를 stderr에 덧붙인다.

## 권장 운영

클라우드용 토큰은 맥용과 **따로 발급**하고 권한을 더 좁게. 한쪽 폐기가 다른 쪽에 영향 없게.

## 검증된 값으로 단일 항목 가져오기 (후보)

수신자는 `kc init`이 출력한 공개 수신자를 **독립적인 신뢰 경로로** 송신자에게 확인한다. 송신자가 번들을 만든 후 번들 SHA-256도 별도의 인증된 경로로 전달한다. 공개키 문자열이나 같은 채널에서 받은 해시만으로 환경 또는 송신자의 신원이 증명되지는 않는다. 받은 암호문은 신뢰할 수 있는 파일 채널에서만 취급하며, 평문이나 개인키를 출력하지 않는다.

송신 시 `kc export <이름> --to <수신자> --verified-recipient <독립 확인한 수신자> --output-file <새 암호문 파일>`은 비밀을 읽기 전에 두 공개 수신자를 비교하고 X25519 형식인지 확인한다. 암호문은 표준 출력 대신 새 파일에만 기록하며 파일은 0600으로 생성하고 기존 파일·심볼릭 링크를 덮어쓰지 않는다. 실패 시 미완성 암호문 파일이 남을 수 있으므로 전송하지 말고 확인한다. 이 옵션은 항목 하나만 허용하고 `--to-github`, dotenv와 함께 사용할 수 없다. 비교는 별도로 확인된 값을 전제로 하며 이 자체가 송신자나 수신자를 인증하지 않는다. 옵션 없는 기존 export에는 적용되지 않는다.

`kc import --verified-recipient <확인된 공개 수신자> --expected-sha256 <확인된 번들 해시> --expected-name <예상 단일 항목> < bundle.age`는 세 값을 모두 요구한다. 현재 X25519 identity의 공개 수신자를 대조하고, 크기가 제한된 번들의 해시를 확인한 뒤 복호화한다. 기대한 항목이 정확히 하나일 때만 로컬 file store에 저장하며, 이미 같은 이름이 있으면 덮어쓰지 않는다. 이 세 값 중 일부만 설정하면 실패한다. 플래그가 없는 import는 이 수신자·해시·단일 항목 검증을 하지 않지만, 기존 이름 덮어쓰기는 역시 거부하며 새 이름은 원자적으로 생성한다. 따라서 사전 목록 검사 후 동시 writer가 같은 이름을 먼저 만들어도 그 값을 덮어쓰지 않는다.

이 기능은 전송, 송신자 인증, 수신 호스트 신원 보증, 토큰 만료·회수를 자동으로 구현하지 않는다. 환경과 저장소에 접근할 수 있는 프로세스, 노출 위험, 설정 수명과 폐기를 별도로 관리해야 한다.
