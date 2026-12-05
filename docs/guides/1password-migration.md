# 1Password에서 keycli로 이전

keycli는 1Password를 연동 대상이 아니라 **대체 대상**으로 둔다. `op`/SDK/
Connect 백엔드는 만들지 않고, 1Password 8의 CSV 내보내기를 한 번 가져온다.

## 1. 1Password에서 내보내기

1Password 8 → **File > Export** → 계정 선택 → **CSV** → 저장.

- CSV는 **평문**이다. 이메일·클라우드에 두지 말고, 가져온 뒤 삭제한다.
- CSV에는 Login/Password 항목만 들어간다. Secure Note, 카드, 신원, 첨부파일,
  커스텀 필드, 패스키는 포함되지 않는다.
- SSO로 잠금 해제하는 계정은 관리자가 내보내기를 막았을 수 있다.
- 1Password 8의 실제 헤더는 `Title,Url,Username,Password,OTP,Favorite,Archived,Tags,Notes`
  순서다. keycli는 이 철자와 `Website`·`OTPAuth`·`One-Time Password` 변형을 모두 읽는다.
- **폴더/보관함 구조는 CSV에 없다.** vault·folder는 내보내기에 실리지 않으므로
  keycli로 옮길 수 없다(필요하면 이름 접두사로 직접 구분한다). `Tags`·`Favorite`도
  읽기만 하고 저장하지 않는다.

## 2. 미리보기

```bash
kc import --format 1password-csv \
  --input-file ~/Downloads/1password.csv \
  --allow-plaintext --dry-run
```

출력에서 이름 충돌(`--force` 필요)과 건너뛴 archived 항목 수를 확인한다.

## 3. 가져오기

```bash
kc import --format 1password-csv \
  --input-file ~/Downloads/1password.csv \
  --allow-plaintext
```

| 동작 | 기본값 |
|---|---|
| 비밀번호 | `kind=login` 값 |
| URL / Username | 전용 메타데이터 (`ls --json`에 표시) |
| OTP | `NAME.otp` + `kind=otp` — **1password-csv는 기본 보관** |
| Notes | 보관하지 않음 (`--keep-notes`로 포함, `ls --json`에 노출됨) |
| Archived | 건너뜀 (`--include-archived`로 포함) |
| 기존 이름 | `--force` 없이는 덮어쓰지 않음 |
| OTP 없는 행 | 경고 후 비밀번호만 가져옴 |

### 결과 요약 (`--report`)

에이전트나 스크립트로 옮길 때는 카운트 전용 JSON을 받는다. 이름·URL·값은
포함되지 않으므로 로그에 남겨도 된다.

```bash
kc import --format 1password-csv --input-file ~/Downloads/1password.csv \
  --allow-plaintext --report
```

```json
{
  "v": 1,
  "source": "1password",
  "dry_run": false,
  "rows": 42,
  "imported": 45,
  "skipped": {"archived": 3, "no_password": 1, "verification_codes": 0},
  "otp": {"stored": 4, "not_stored": 0},
  "renamed": 2,
  "conflicts": 0
}
```

- `rows`: 입력 행 수(archived 포함)
- `imported`: 실제로 쓴 항목 수(로그인 + `NAME.otp`)
- `skipped.archived` / `no_password` / `verification_codes`: 각각 건너뛴 이유
- `otp.stored` / `not_stored`: seed 저장/미저장
- `renamed`: 같은 제목이 겹쳐 `-2` 등으로 바뀐 수
- `conflicts`: `--force` 없이는 덮어쓸 수 없는 기존 이름 수
- `--dry-run --report`를 함께 쓰면 쓰기 없이 같은 요약을 받는다.

가져오기 후:

```bash
kc ls --json | jq '.items[] | select(.kind=="login")'
rm ~/Downloads/1password.csv
```

## 4. 이전 후 설정

- 브라우저 로그인 자동화는 사이트별로 승인한다:
  `kc login approve github.com --credential <이름>`
  ([가이드](agent-login.md))
- Apple Passwords를 함께 쓴다면 `kc export --format csv --output-file …`로
  keycli → Apple 방향 복사본을 만든다
  ([가이드](apple-passwords-csv.md)).
- 1Password 구독 해지 전에 최소 1회 실제 로그인·OTP·복구 경로를 확인한다.

## 이전되지 않는 것

- 패스키 (1Password 데스크톱 CSV에도 없음)
- 공유 그룹, 폴더/보관함 구조(CSV에 없음), 첨부파일, 커스텀 필드, 보안 질문,
  2FA 백업 코드
- Tags·Favorite 값(읽지만 저장하지 않음)
- 1Password Watchtower·브라우저 확장 UI

이 항목이 필요하면 1Password를 유지하거나 각 사이트에서 새로 등록해야 한다.
