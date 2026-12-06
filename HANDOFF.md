# HANDOFF — keycli (`kc`)

## 2026-12-06 — 다중 계정 로그인 브로커 + 실제 provider 수용

- **#160**: 승인 키 `HOST`/`HOST#ACCOUNT`, `--account`(login·status·revoke·approve),
  `sites --json`의 `account`. 라벨은 keycli 내부 값이며 사이트로 보내지 않는다.
  같은 credential·origin 재승인은 `--force` 없이 `otp_path`만 추가할 수 있다.
- **#161**: 분할 OTP 입력(Cloudflare)은 `Input.insertText`를 버린다. OTP는 문자별
  key event로 입력한다. 실제 Cloudflare 2단계에서 6/6 채워짐 확인.
- **#162**: Naver `name=id`·한국어 라벨 감지, Google `/challenge/pk`를 패스키 단계로
  인식, `otp_path`가 비밀번호 필드도 드러낼 수 있게 확장, 제출 실패 직후 Turnstile
  재확인(0.5초). 가이드 카탈로그에 Google 경로 추가.
- **실제 수용**: Cloudflare mocktimer24(PASS, TOTP), Cloudflare camem2442(사람이
  Turnstile 후 PASS), Google camem2442(PASS, 패스키→비밀번호 경로), Google
  alpachacao(FAIL, 저장 비밀번호 거부), Google mocktimer24(HOLD, 2FA),
  Naver alpachacao(HOLD, CAPTCHA), Naver camem2442(NOT RUN). 증거:
  `_management/evidence/keycli/2026-12-06-login-otp-path`.
- **승인 상태**: Google 3계정 `otp_path=["다른 방법 시도","비밀번호 입력"]`,
  origin `https://accounts.google.com`; Cloudflare 2계정 origin
  `https://dash.cloudflare.com`; Naver 2계정 origin `https://nid.naver.com`.
- **설치본**: `v0.8.0-247-g76c9e90`.
- **NOT VERIFIED**: Google alpachacao 비밀번호 갱신 후 재로그인, Google
  mocktimer24 2FA, Naver 두 계정, 다른 Chrome/호스트.

## 2026-12-06 — kc login CDP 엔드포인트 해석 + 설치본 갱신

- **#154**: `kc login --cdp`가 loopback DevTools HTTP 엔드포인트
  (`http://127.0.0.1:9222`)를 받는다. `/json/list`에서 승인 registrable
  domain에 속한 page를 **정확히 하나** 고를 때만 진행하고, 0개이거나 둘
  이상이면 후보만 나열하고 exit 64로 끝난다. 엔드포인트가 돌려준 ws URL도
  loopback page 검증을 다시 통과한다. `kc login status`도 같은 형식이다.
- **설치본 교체**: `~/.local/bin/kc` `v0.8.0-107-g919685d` →
  `v0.8.0-229-g398de0d` (`scripts/lifecycle.sh build-dev --install`). 이전
  빌드는 `~/.local/libexec/kc-rollback/kc-v0.8.0-107-g919685d`에 보관했다
  (sha256 `eaf79a0b…`). 이전 설치본에는 `kc login`이 없었다.
- **실제 Chrome 158 스모크**: 합성 로그인 페이지 + 격리 HOME/KC_CONFIG +
  일회용 프로필로 `--cdp http://127.0.0.1:9333`을 실행해 `ok`, 이어서
  `kc login status` `signed_in`을 2회 연속 확인했다. `[guard]
  window_onscreen=False`. 증거:
  `_management/evidence/keycli/2026-12-06-login-endpoint-smoke`.
- **쿠키·세션 귀속**: 저장소는 브라우저 프로필(browser-console 소유)이다.
  keycli는 쿠키를 읽거나 쓰거나 내보내지 않고, 만료는 `kc login status`
  관측으로만 다룬다. [agent-login-v1.md](docs/contracts/agent-login-v1.md)에
  명시했다. 승인은 keycli config, 계정 판정은 관찰 스킬 소유다.
- **NOT VERIFIED**: 실제 provider 로그인, 다른 Chrome 버전, 2FA·패스키 흐름.

## 2026-12-06 — 열린 PR 재감사 (로드맵 G1)

`main` `8d0edf5` 기준으로 열린 PR 20건을 다시 조회해 각 PR의 변경 blob을
현재 `main`과 비교했다. 전부 Draft였고 Ready는 없었다.

- **정확 대체 확인 후 close**: **#71** Draft 큐 방지는 현재 `test.yml`이 Draft
  이벤트에 job을 배정하지 않는 범위(`isolated-source`의 `workflow_dispatch`/main
  조건)에서는 대체된다. 다만 `cancel-in-progress: false`는 실행 중인 이전
  revision을 취소하지 않으므로 "정확 대체"는 **Draft 자동 배정 방지** 범위다.
  **#70** Flip3 고정 HEAD 경로는 self-hosted 실행 중단과 Infra #529 소유
  방침으로 대체됐다. **#45** `ci_guard.go`는 CLI 그룹 분리 때 파일과 함께
  제거되어 유지할 포맷 수정이 없다.
- **rebase 후 병합**: **#90** `verify.sh --suite release`가 호스트 아키텍처의
  Linux 바이너리(arm64/amd64)를 실행하도록 수정 — ARM64 러너에서 amd64
  실행 때문에 `--suite all`이 실패하던 문제. **#89** `kc import`의 새 이름을
  `SetIfAbsent`로 원자 생성 — 사전 목록 검사와 쓰기 사이에 동시 writer가
  만든 이름을 덮어쓰지 않는다. rebase 중 `main`이 먼저 넣은 CSV importer와
  `secretmeta.Preserve` 메타 보존은 유지하고, 신규 이름에만 원자 생성을
  적용했다. 두 PR 모두 required `verify` 성공 후 병합(`bd64d9d`, `d146e26`).
  **병합은 경로 인수 완료가 아니다**:
  - `verify.yml`은 unit/docs/policy와 ARM64 교차 빌드를 실행하지만, 변경된
    `run_release`의 ARM64 `verify-mcp-binary.sh` 실행은 하지 않는다. 네이티브
    ARM64 Linux에서 같은 후보의 `verify.sh --suite release`는 **NOT VERIFIED**다.
  - #89는 새 이름을 file store에, `--force` 기존 이름을 `Resolver.Set`
    (첫 writable backend)에 쓴다. 백엔드가 섞인 설정에서 한 번의 import가
    두 저장소에 갈릴 수 있고, `createImports`는 I/O·lock 실패도 "동시 생성"으로
    진단하며, 정규화 후 같은 이름이 되는 입력은 fresh map에서 하나가 사라진다.
    세 항목 모두 후속 수정 대상으로 남긴다.
- **남은 Draft 15건**: #25·#29·#46·#59·#61·#62·#63·#83·#86·#88·#91·#95·
  #101·#106·#42. 이들은 단일 파일 수정이 아니라 v0.9/v0.10 provider·hostbridge
  기능 계열이거나(예: #63 Cloudflare 토큰 만료 인자 추가는 함수 시그니처 변경),
  정책 채택 결정이 필요한 문서(#42는 `source_commit`만 올려 lock 해시와
  어긋난다)다. 각 main 재구성과 검증 전에는 Draft/HOLD로 둔다.
- 검증: 두 병합 PR 모두 `./verify.sh --suite unit|docs|policy` 로컬 PASS +
  required `verify` PASS. `isolated-source`는 SKIPPED. 위 ARM64 release smoke와
  #89의 백엔드 혼합 경로는 실행하지 않았다.

## 2026-12-05 — 아키텍처 감사 후속 (#122~#126)

- 감사 기록: [reviews/2026-12-05-architecture-audit.md](docs/reviews/2026-12-05-architecture-audit.md)
- **#122** `fix(file)`: 새 값을 `value_b64`로 저장하고 기존 `value` 텍스트는
  호환 읽기. 비UTF-8 DER 손상 클래스를 제거했다([ADR 0007](docs/decisions/0007-file-store-opaque-bytes.md)).
- **#123** `fix(state)`: `internal/statefile`의 temp+fsync+rename+sidecar flock을
  `config.Save`, `passkey.Save`, `otpstate.Save`에 적용([ADR 0008](docs/decisions/0008-atomic-state-writes.md)).
- **#124** `fix(passkey)`: 동시 로그인의 out-of-order 쓰기에서도 저장 signCount가
  역행하지 않도록 최댓값을 유지한다.
- **#125** `refactor`: `internal/site` 추출로 `passkey → login` 의존을 제거하고,
  `secretmeta`가 `*app.App` 대신 `*resolve.Resolver`를 받는다.
- **#126** `docs`: PR 검증 증거 템플릿, 파생 secret 이름 정책
  ([ADR 0009](docs/decisions/0009-derived-secret-policy.md)), architecture.md
  재작성, README 네트워크 문장 정정, 감사 기록.
- **#127** `refactor(resolve)`: `backend.SourceProvider`/`SourceNamer`로
  Resolver의 구체 backend 타입 switch를 제거하고 `Link.GetWithSource` 추가.
- **#128** `test`: `cdp.ValidateURL`·`secretmeta` 병합 테스트 추가,
  미사용 `middleware.Item` 제거.
- **#130** `ci`: GitHub-hosted `verify` job(gofmt·vet·unit·Linux ARM64 build)을
  추가하고 `main`의 required check로 지정했다. `isolated-source`는 계속 skip.
- **#131** `refactor(cli)`: delivery/auth를 `internal/cli/deliverycmd`,
  rotation을 `internal/cli/rotationcmd`로 분리하고 공용 오류 타입을
  `internal/cli/cliutil`로 옮겼다.
- **#132** `fix(logs)`: `internal/logfile`로 login/passkey/audit 로그를
  5MiB에서 `.1`로 회전. `networkSkip` 인라인, `plugin list`에 `Interactive`
  표시, doctor/interactive 테스트 추가.
- **#134** `fix(config)`: `config.Update`가 쓰기 잠금 안에서 현재 파일을 다시
  읽고 merge한다. 동시 승인이 서로를 덮어쓰지 않는다.
- **#135** `refactor(resolve)`: `backend.TransferStore`로 `FileStore()`의 구체
  타입을 제거하고, `middleware`가 `config.CanonicalName`을 재사용한다.
- **#136** `fix(config)`: `config.ErrNoChange`로 무변경 `setup-git` 재실행이
  사용자 TOML(주석·미모델 필드)을 다시 쓰지 않는다.
- **#137** `fix(logfile)`: 회전을 단일 `os.Rename`으로 바꿔 실패 시 현재 로그와
  이전 아카이브를 모두 보존한다.
- **#138** `test(cli)`: 실제 `newRoot` 조립에서 rotation이 secret store를 열지
  않는 회귀를 고정한다.
- **#139** `ci(verify)`: required `verify`가 기존 isolated-source 게이트의
  docs/policy/unit 범위와 macOS cross-vet, Linux ARM64 빌드를 모두 실행한다.
  `rg` 없는 runner를 위한 grep fallback 포함.
- **#140** `refactor(cli)`: plugin/MCP 명령을 `plugincmd`/`mcpcmd`로 분리.
- **#141** `refactor(cli)`: `get/set/ls/rm/cp/exec`를 `secretcmd`로 분리하고
  `readCtx`·클립보드·OTP 파생을 `cliutil`/`cliputil`/`otputil`로 옮겼다.
- 검증: `go test -tags=kc_testhooks ./...`, `./verify.sh --suite
  unit|docs|policy`, `GOOS=darwin` vet, `GOOS=linux GOARCH=arm64 go build ./...`.
  #139부터 required `verify`가 이 전체 범위를 실행한다. 이전 PR의
  `verify` 성공은 당시의 좁은 검사 범위에 한정된다. #139 병합 커밋
  `43289351`의 `main` 검사는 취소됐고, 후속 `main` `e39ea8b8`에서
  전체 범위가 통과했다.
- **#143** `feat(logs)`: 로그 보존을 `.1`·`.2` 2세대로 확장하고
  `AppendLineKeep`으로 보존 개수를 지정할 수 있게 했다.
- **#144** `test(coverage)`: `interactive` 프롬프트를 reader/writer 주입형으로
  바꿔 파싱을 테스트하고, 뷰포트·렌더·복사·목록 로직을 분리해 커버했다.
  `login` 2단계(cross-origin/timeout/otp 실패)·결과·origin 규칙과 `site`
  origin 테스트를 추가했다. interactive 12→34.9%, login 74.2→78.9%,
  site 0→86.5%. `PromptChoice`는 하나의 buffered reader를 재사용해 파이프
  다중 입력 유실도 고쳤다.
- **#145** `fix(logfile)`: 회전 보장을 "활성 로그는 항상 보존, 아카이브
  세트는 부분 진행 가능"으로 정정하고, 두 번째 rename 실패 주입 테스트와
  `keep=1` 기존 `.2` 보존 테스트를 추가했다.
- **#146** `test(interactive)`: `RunManager`·`PickSecret` 키 루프를
  `managerState`/`pickerState` + 순수 `handleManagerKey`/`handlePickerKey`로
  분리했다. 이동·페이지·필터 입력·단축키·상태 초기화/유지 순서를 테스트해
  interactive 34.9→51.0%. TTY 입출력 셸 자체는 여전히 분리 대상이다.
- **#147** `refactor(interactive)`: 마법사의 이름→선택→값/메모→만료일
  프롬프트가 하나의 `promptSession`(단일 buffered reader)을 쓰도록 묶어
  파이프 다중 입력 유실 경계를 없앴다. 클립보드·비밀번호 입력을 주입식으로
  바꿔 `runSetWizard`를 파이프로 테스트했다. 닫힌 입력(EOF)에서 필수
  이름 프롬프트가 무한 재시도하던 경계를 `ErrCanceled`로 멈추고, `kc set`은
  취소를 정상 종료로 처리한다. interactive 51.0→63.5%.
- **#148** `test(interactive)`: `RunManager`/`PickSecret` 루프가 `console`
  인터페이스(터미널 판정·raw 모드·크기·키 읽기·쓰기)를 받도록 분리했다.
  스크립트 콘솔로 선택·복사·필터·해제·종료·취소·읽기 오류·raw 오류를
  실제 루프 경로에서 테스트해 interactive 64.1→80.3%. 실제 TTY 렌더링과
  `PromptPassword`는 여전히 NOT VERIFIED다.
- **#149** `test(interactive)`: 상세 보기의 메타데이터 로드·헤더·값
  마스킹/공개 렌더를 순수 함수로 분리하고, `PromptPassword`에 터미널
  리더를 주입할 수 있게 했다. interactive 80.3→83.1%. 남은 0%는 실제
  터미널 래퍼와 `viewSecretDetails`의 대화형 셸뿐이다.
- **#150** `test(cli)`: secret 명령의 root 계약 스모크를 추가했다. 실제
  root 조립에서 명령 등록/help, `get --no-newline`, `ls --json`/`--all`,
  agent policy deny가 exit 5와 stdout 비노출로 이어지는지 확인한다.
- **감사 P2 해소**: 프로덕션 `config.Save` 호출자는 없다(그룹 명령은 모두
  `Update`, `Save`는 테스트 시드 전용).
- **PTY 스모크 (2026-12-06, `main` `32eb964`, macOS, 합성·격리 HOME)**:
  `script` pty에서 실제 바이너리로 다음을 실행했고 모두 exit 0이었다.
  작성자 1회 실행이며 독립 재실행 증거는 아니다.
  - 관리자: 열기/종료, 커서 hide/show와 clear가 실제 pty에 기록됨.
  - 상세 보기: 기본 마스킹으로 합성 값이 출력에 없음.
  - 마법사 보안 입력: `PromptPassword`가 에코 없이 읽고 저장·조회됨.
    저장 후 `kc get wizarddemo`가 합성 값을 출력한 것은 의도된 성공 조건.
  - `kc get` 무인자 선택: 선택한 합성 값을 stdout에 출력(의도된 동작).
  - 삭제: 확인 프롬프트 후 목록에서 사라짐.
  `PATH`를 비워 클립보드 읽기를 피했고 `HOME`/`KC_CONFIG`는 임시
  디렉터리만 사용했다.
- **실제 터미널 수용 (2026-12-06, `main` `1606c36`)**: Terminal.app에서
  `kc get` 선택, 관리자 상세 마스킹, 마법사 보안 입력(에코 없음)·저장·조회,
  삭제 확인을 수행해 4/4 PASS로 기록했다. 영수증은
  `native-acceptance.receipt.v2` VALID(원본 SHA-256
  `6f32f3c98856791d43ffb74c29f56dc50f93bac71d54b3fe8b44290726e85222`)다.
  이 VALID와 4/4는 작성자 실행 보고이며 독립 수용은 아니다. 원본·로그·캡처는
  저장소 밖 호스트 증거로 보관한다. `production_config`는
  false다(격리 HOME, `allow_test_hooks`로 클립보드 읽기 비활성).
- **남음**: 클립보드 경로, 독립 재실행, 다른 터미널 에뮬레이터는
  `not_proven`이다. 감사 P3의 실제 터미널 수동 확인 항목은 Terminal.app
  4개 케이스 범위에서 닫았다.
- **NOT VERIFIED**: 실제 provider(GitHub 등) 브라우저 로그인, Safari/iPhone,
  Credential Provider, macOS 실기기 수용은 이번 변경 범위가 아니다.

## 2026-12-05 — 패스키 P1 + 2FA P2, 실제 Chrome 검증

- **패스키 P1** (#116, #117): `internal/cdp`(최소 CDP), `internal/passkey`
  (모델·저장·승인·`Authorize`·가상 authenticator·runner),
  `kc passkey register|login|approve|list|remove`. PKCS#8 키는 secret backend,
  메타데이터는 `~/.kc/passkeys.json`(0600). 승인 origin 재확인, COSE 공개키
  바인딩, signCount 단조 증가, suspect 처리, 실패 시 차단.
- **2FA P2** (#118): `internal/totp`(RFC 4226/6238, Steam Guard), `internal/otpstate`
  (0600, temp+rename, flock), `kc otp`, `cp --otp`, `exec --otp`, `login` OTP.
  `--fresh` 재사용 차단, Steam secret은 Base64 전용, 상태 키는 canonical 소문자.
- **실제 Chrome 검증** (#119): headless Chrome 158 + 로컬 RP(`localhost`)에서
  등록→리로드→assertion **PASS**(`KC_CHROME_SMOKE=1`, CI는 skip). 이 과정에서
  Chrome CDP가 `credentialId`를 표준 Base64(padding)로 주고받는 반면 메타데이터는
  base64url을 가정하던 불일치를 찾아 수정했다(직전 main `28ba2f5`은 그런 행을
  `Load`에서 거부해 등록 결과를 다시 읽지 못했다). `Load`·`Upsert`·`Save`가 표기를
  정규화하고, strict Base64만 받으며, suspect/signCount 대조는 `rp_id`까지 본다.
- **발견·수정**: 실제 CLI 수용에서 파일 backend가 시크릿을 JSON 문자열로
  저장해 PKCS#8 DER의 비UTF-8 바이트를 U+FFFD로 치환, 등록한 키가 로그인에서
  `private_key_invalid`로 깨지는 문제를 찾았다. 이제 개인키를 base64 텍스트로
  저장하고 읽을 때 디코딩한다(키체인·파일 모두 안전). 단위 테스트는
  메모리 fake라 이 경로를 못 잡았고, 실제 Chrome 수용에서 드러났다.
- **실제 외부 사이트 수용**: 공개 연습 사이트
  `practicetestautomation.com`(문서화된 테스트 계정, 개인 계정 아님)에서
  실제 HTTPS + browser-console Chrome으로 `kc login` **`ok`**,
  `/logged-in-successfully/` 이동, `kc login status` **`signed_in`**을 확인했다.
  이 페이지는 `<form>` 없이 버튼 핸들러로 제출하므로, submit 스크립트가
  폼이 없을 때 비밀번호 필드의 가장 가까운 컨테이너에서 정확한 submit
  라벨의 버튼만 클릭하도록 보강했다. SSO(`Continue with Google`)와 페이지
  수준 쿠키 배너는 클릭하지 않는다.
- **결정**: P2 Touch ID는 보류한다(Developer ID/App ID 없음, CDP는 키 반출 필요).
  P1 승인 게이트를 일상 경로로 유지하고, P3 Credential Provider는 사람이
  Safari/Chrome에서 직접 쓰는 용도로 분리한다.
- 검증: 전체 `go test -tags=kc_testhooks ./...`, `-race`(otpstate/totp/cli),
  `verify.sh --suite docs|policy`, Linux build, 실제 Chrome 로컬 RP **PASS**.
- **NOT VERIFIED**: 실제 provider(GitHub 등) 등록·로그인, Linux CI 전체 suite,
  Safari/iPhone, Credential Provider.

## 2026-12-05 — 1Password CSV 이전 마무리 (`--report`)

P1(#108)의 1Password 대체 경로를 마무리했다.

- `kc import --report`가 카운트 전용 JSON을 stdout에 쓴다: `rows`, `imported`,
  `skipped{archived,no_password,verification_codes}`, `otp{stored,not_stored}`,
  `renamed`, `conflicts`. 이름·URL·값은 포함하지 않으며 `--dry-run --report`도 된다.
- 1Password 8 실제 내보내기 헤더 순서(`Title,Url,Username,Password,OTP,Favorite,
  Archived,Tags,Notes`)를 합성 fixture(`internal/opcsv/testdata/1password8-export.csv`)로
  고정했다. 따옴표 안 쉼표·개행 Notes·비밀번호 앞뒤 공백·archived·한글 제목을 포함한다.
- 폴더/보관함 구조는 CSV에 없고, Tags·Favorite는 읽기만 하고 저장하지 않는다고
  계약·가이드에 명시했다.
- 검증: `go test -tags=kc_testhooks ./internal/cli ./internal/opcsv` **PASS**,
  `verify.sh --suite docs`·`policy` **PASS**. 실제 사용자 1Password 내보내기 파일
  검증은 **NOT VERIFIED**(fixture는 합성 값).

## 2026-12-05 — 에이전트 브라우저 로그인 P2 (결과 판정·세션 상태·iframe)

P1(#108) 후속. `kc login`이 제출 후 verdict를 판정하고, `kc login status`가
자격증명 읽기 없이 세션 상태를 보고한다. 같은 origin iframe 폼을 지원한다.

- 결과 판정: `ok`(세션 표시+URL 변경), `rejected`(보이는 오류 alert, exit 1),
  그 외 `filled`+`reason`(`login_unconfirmed`/`still_on_form`).
  `--outcome-wait`(기본 2초). 오류 문구는 브라우저 안에서만 불리언으로 평가하고
  출력·로그에 남기지 않는다.
- `kc login status --site --cdp [--json]`:
  `signed_in|signed_out|mfa_prompt|captcha|unknown`. 입력·클릭·전송 없음,
  자격증명 접근 없음. 감사는 `login.status` 이벤트.
- iframe: top + same-origin frame(깊이 3)에서 필드 탐색. cross-origin iframe은
  검사하지 않고 `needs_user:iframe_cross_origin`으로 인계. 제출은 폼 submit
  컨트롤 클릭 → `requestSubmit` → `Enter` 순(Enter만 쓰면 iframe 폼 제출이
  top 문서로 라우팅되는 것을 실제 Chrome에서 확인했다).
- 검증: `go test -tags=kc_testhooks ./internal/login ./internal/cli` **PASS**,
  `verify.sh --suite docs`·`policy` **PASS**, headless Chrome 158 + 로컬 합성
  서버(same-origin iframe 로그인 → 303 → sign-out 링크)에서 `kc login` **`ok`**,
  서버 POST 수신, `login status` **`signed_in`**, `~/.kc/login.log`에 값 0건.
  실제 provider 사이트 로그인은 **NOT VERIFIED**.
- 계약·가이드: [agent-login-v1.md](docs/contracts/agent-login-v1.md),
  [agent-login.md](docs/guides/agent-login.md), [cli.md](docs/contracts/cli.md).

## 2026-12-05 — 에이전트 브라우저 로그인 P1 (Chrome CDP)

사용자 결정(2026-12-05): **Chrome CDP 먼저**, **사이트별 최초 1회 사람 승인 +
승인 후 allowlist 자율**. Apple Passwords는 사람용 자동 입력을 유지하고
keycli와는 CSV 왕복만 한다. 1Password는 **대체 대상**이다 — `op`/SDK/Connect
연동은 만들지 않고, 이전은 1Password CSV 내보내기 → keycli import 경로로만
검토한다(헤더 매핑 미구현).

- 추가: `internal/login`(사이트/allowlist, registrable-domain origin 검증,
  최소 CDP 클라이언트, 입력 시퀀스, 2단계 OTP, `filled`/`needs_user` 상태,
  `~/.kc/login.log` JSONL 감사), `internal/cli/login.go`
  (`kc login`, `approve`, `revoke`, `sites`), config `[login."HOST"]`.
- 안전 경계: `--cdp`는 loopback `devtools/page`만. 브라우저의 실제
  `location.href`로 origin 검증(https·승인 origin과의 정확한 일치·표준 포트).
  에이전트 입력 URL은 신뢰하지 않음. CAPTCHA/passkey/OTP seed 없음은
  `needs_user`(exit 3), 정책 거부는 `denied`(5). 값·OTP 코드·페이지 텍스트를
  stdout/로그/argv에 남기지 않음. `filled`는 제출 완료이며 로그인 성공 판정이 아님.
- 승인: `kc login approve HOST --credential NAME`(TTY 필요, `--yes`는 사용자
  스크립트용). `auto=false`는 매 실행 재승인. 승인 게이트는 보안 경계가 아닌
  가드레일이다.
- 1Password 대체: `internal/opcsv`(Title/Url|Website/Username/Password/OTP|OTPAuth/
  One-Time Password/Favorite/Archived/Tags/Notes 헤더 허용) + `kc import
  --format 1password-csv`. `--keep-otp`는 이 형식에서 기본 on, archived는 기본
  제외, Notes는 기본 미보관. `internal/cli/import_1password_test.go` PASS.
- 검증: `go test -tags=kc_testhooks ./...` **PASS**(Go 1.27.3, macOS; 가짜 CDP
  서버로 채우기·OTP·origin 거부·CAPTCHA·passkey·OTP 없음·값 비노출),
  `verify.sh --suite docs`·`policy` **PASS**, `GOOS=linux GOARCH=amd64|arm64
  go build ./...` **PASS**, `GOTOOLCHAIN=go1.22.12 go build ./...` **PASS**.
  Go 1.22로 빌드한 테스트 바이너리는 이 macOS에서 `dyld: missing LC_UUID`로
  실행 불가(기존 환경 문제, 코드 아님). `kc audit` 경로는 기존 미들웨어를
  그대로 사용한다.
- 실 Chrome 스모크 **PASS**(headless Chrome + 로컬 합성 로그인 폼): `kc login`이
  `filled` 반환, 서버가 `username=octocat&password=…` POST 수신, `~/.kc/login.log`에
  값 없음. 초기 `about:blank` 지연 로드에서 origin 검증이 실패하던 문제를
  `waitForDocument`/`waitForFields`로 수정하고 회귀 테스트를 추가했다.
- 리뷰 반영: 승인 origin **정확 일치** 강제(하위 도메인·다른 포트 거부), 비밀번호
  직전 origin 재확인(사용자 이름 없는 폼 포함), 재승인 `--force` 요구와
  `auto=false` 보존, 1Password 비밀번호/OTP 공백 보존, 죽은 `window.top` 검사
  제거(iframe 미지원 명시). `docs/contracts/cli.md` 표·오래된 서술 수정.
- 브랜치: `feat/agent-login-cdp-20261205` (로컬 6커밋: feat login, feat import,
  docs, late-document fix, review hardening, docs 기록). 작업 트리 clean.
  **PR #108로 `main`에 병합 완료**(`23eda48`, 32파일, `+3097 / −29`). 위 브랜치
  서술은 병합 전 작성 시점의 상태이며, 남은 일은 코드가 아니라 아래 인수 검증이다.
- 병합 후 잔여 인수: 실제 provider 스모크(일회용 계정+사용자 승인), Linux CI
  `verify.sh --suite all`, 실제 1Password 내보내기 파일 검증, `browser-console`
  재설치 확인(workspace-infra #1369 병합 뒤).
- **NOT VERIFIED**: 실제 provider 사이트 로그인(일회용 계정 필요), Linux CI `verify.sh --suite all`,
  Safari 27 MCP, computer-use(AX) 어댑터, 1Password 연동(대체 대상이라 비목표),
  Apple Passwords
  직접 읽기(BLOCKED: Data Protection keychain/서명/헬퍼 제약), 패스키 자동화
  (BLOCKED). provider 사이트 스모크는 일회용 계정과 사용자 승인 후에만 한다.
- 조사·계약·가이드: [research](docs/reviews/2026-12-05-agent-login-research.md),
  [agent-login-v1](docs/contracts/agent-login-v1.md),
  [guide](docs/guides/agent-login.md).

## 2026-11-26 — 시크릿 종류(`kind`)와 일회용 코드(S2)

시크릿에 **종류**를 붙였다: `kc set --kind login|token|key|otp|note`, 그리고
`--kind login`에서만 `--url`·`--username`. `kind`·`url`·`username`은 file store에만
저장되고 `kc ls --json`에 **값이 있을 때만** 실린다(스키마 v1의 하위 호환 추가). 미분류
항목은 지금까지와 똑같이 필드를 생략한다.

- Apple CSV 왕복이 좋아졌다: 가져오기는 `kind=login`·`url`·`username`을 전용 필드로
  저장하고(이전에는 note 문자열), 내보내기는 그 필드로 URL·Username 셀을 채운다.
  `--keep-otp`는 `kind=otp`인 `NAME.otp`로 저장하고, 내보낼 때 `NAME` 행의 `OTPAuth`
  셀로 합친다. 짝이 없는 seed는 이름 없이 개수만 보고한다.
- **일회용 코드(S2)**: `internal/totp`(RFC 6238, SHA1/256/512, 6–8자리, HOTP 거부)를
  추가하고 `kc otp NAME [--stdout] [--at RFC3339]`·`kc cp NAME --otp`·
  `kc exec --otp NAME -- CMD`를 붙였다. `kc otp`는 **stdout이 TTY일 때만** 출력하고
  파이프에는 `--stdout`을 요구한다(`op item get --otp`와 다른 선택). `kc exec`의 기본
  전체 주입은 `kind=otp` 항목을 건너뛴다 — seed가 자식 env로 새지 않게.
- 오류 메시지는 seed를 반복하지 않고, `totp.Config`는 `String`/`GoString`이 redacted다.
- 메타데이터 병합은 CLI(`internal/secretmeta`)에서 하고, 기준 레코드는 **쓰기 백엔드**가
  가진 것이다(env처럼 앞에서 이름을 가리는 읽기 전용 백엔드가 아님). file store는 받은
  값을 그대로 쓴다. 플래그 없이 같은 이름을 다시 저장(교체)해도 `kind`·`url`·`username`은 유지되고,
  `--url ""`처럼 명시한 빈 값은 지운다. `--kind none`은 미분류로 되돌린다. `login`이 아닌
  kind로 바꾸면 `url`·`username`은 지워진다. age 복원·마법사도 기존 분류를 보존한다.
- `kind=otp`는 새 저장이든 교체든 provider 검증을 건너뛴다(seed를 외부 API로 보내지 않음).
- `kc export NAME.otp --format csv`처럼 seed만 지정하면 0행 CSV를 성공으로 쓰지 않고,
  짝이 되는 로그인 이름을 안내하며 실패한다.
- S3(`--watch`, QR 재표시, 자동 채움)는 만들지 않고 이유·재검토 조건을
  [계획](docs/planning/keycli-otp-s3-watch-20261126.md)에 남겼다.
- 계약·가이드: [cli.md](docs/contracts/cli.md), [transfer.md](docs/contracts/transfer.md),
  [apple-passwords-csv.md](docs/guides/apple-passwords-csv.md),
  [one-time-codes.md](docs/guides/one-time-codes.md).
- **병합·설치본(2026-11-28)**: PR #103 → main `27e992b`, PR #104 → main `d98c459`로
  병합됐고 두 원격 브랜치는 삭제했다. `~/.local/bin/kc`는 병합된 main에서 재빌드한
  `v0.8.0-105-gd98c459`(go1.22.12, `CGO_ENABLED=0`)다. 교체 전 바이너리 두 개
  (`v0.10.0(352e12d)`, `v0.8.0-101-g7b65707`)는 `~/.local/share/keycli-backups/`에 있다.
  교체 전후 `~/.kc/store.age` 해시·mtime이 동일함을 확인했다.
- 검증: `internal/totp` RFC 벡터·파서 **PASS**, `internal/cli` **PASS**,
  `internal/integration`의 kind/CSV 왕복/`otp`/`exec --otp`/`cp --otp` **PASS**(합성 값).
  `verify.sh --suite docs`·`policy` **PASS**. `--suite unit`은 이 macOS에서 Go 1.22로 빌드한
  cgo 동적 바이너리가 `dyld: missing LC_UUID`로 죽어 실행 불가다 — `import "net"`만 있는
  최소 프로그램으로 재현했고 Go 1.27은 정상이라 환경 문제로 확정했다. 실행은 로컬 Go,
  gofmt·vet은 1.22로 확인했다.
- 병합된 exact source `d98c459`에서 `go test -tags=kc_testhooks ./...`와
  `verify.sh --suite docs`·`policy`, `gofmt`·`go vet` **PASS**. `scripts/mac-smoke.sh`도
  실제 로그인 키체인에서 **PASS**(테스트 항목 생성·읽기 2회·재빌드 읽기·`ls --json`·`cp`·
  ai-core 읽기 전용·`kc.age` 왕복·`kc link`·`setup-git`·sandbox exit 3, 정리 후 잔여 0).
- 추가 실측: TOTP를 독립 Python 구현과 218개 대조(불일치 0), 실제 pty/파이프 TTY 경계,
  독립 TOTP 검증기에 코드 제출(200)·오답 거부(401)·seed 비주입, 실제 로그인 키체인에서
  set/get/교체/ls/rm. macOS Passwords 앱은 가져오기 안내·파일 패널까지 확인했으나 실제
  가져오기는 세션 간섭으로 **BLOCKED**(사용자 볼트 무변경). 실제 provider 로그인·자동 채움:
  **NOT VERIFIED**.

## 2026-11-26 — Apple Passwords CSV 양방향

`kc export --format csv --output-file F --allow-plaintext`와
`kc import --format csv [--input-file F] --allow-plaintext [--dry-run] [--keep-otp]`를
추가했다. 근거: Passwords 앱은 CSV 가져오기만 제공하고 CLI·스크립팅 인터페이스가 없어
(`sdef` -192) 파일 경로만 가능하다. 형식은 `Title,URL,Username,Password,Notes,OTPAuth`
이고 Apple은 검증 코드를 label 없는 `otpauth://totp?secret=…`로 쓴다. 표준
`encoding/csv`는 인용 필드 안의 CRLF를 LF로 바꾸고 CRLF 출력 모드에서 홑 `\r`을 버려
바이트가 달라지므로 `internal/applecsv`에 보존 코덱을 두었다.

- 평문 출력은 `0600`·`O_EXCL`·stdout 금지, `--allow-plaintext` 없으면 거부.
- 가져오기는 기존 이름을 `--force` 없이 덮어쓰지 않고, 비밀번호 없는 행은 건너뛴다.
- `OTPAuth`는 기본 미보관(note 필드는 `ls --json`으로 읽히므로 seed를 넣지 않는다),
  `--keep-otp`면 `NAME.otp` 시크릿.
- 계약·가이드: [cli.md](docs/contracts/cli.md), [transfer.md](docs/contracts/transfer.md),
  [apple-passwords-csv.md](docs/guides/apple-passwords-csv.md).
- Linux CI: 코덱·CLI 가드·왕복 **PASS**(합성 값). 실제 Passwords 앱 가져오기·자동완성·
  Touch ID 프롬프트는 **NOT VERIFIED**.

## 2026-11-21 — GitCoord owner 서명 키 보관

GitCoord owner attestation용 Ed25519 키를 생성해 `kc set
gitcoord_owner_ed25519`로 보관했다(파일 `~/.config/gitcoord-owner/ed25519.pem`,
`0600`). key id `owner-camem2442-gitcoord-2026-11`, 공개키 지문
`sha256:2cf5ae70…`. 용도는 `workspace-infra/tooling/gitcoord_owner_attestation.py`
서명 하나뿐이며 API 토큰·SSH 키가 아니다. 어디 있는지·어떻게 쓰는지는
[보관 기록](docs/reviews/2026-11-21-gitcoord-owner-signing-key.md)이 정본이다.
Apple Passwords(iCloud) 사본도 2026-11-21에 CSV 가져오기로 만들었다 —
항목 `GitCoord owner attestation key`, 사용자 이름
`owner-camem2442-gitcoord-2026-11`, 메모에 PEM. 가져오기용 CSV는 즉시
삭제했고, 앱에는 CLI/스크립팅 인터페이스가 없어 이후 읽기는 사람만 할 수 있다.

## 2026-11-16 — 현재 계획 정본·PR 감사

현재 main `2897465f`는 #69로 v0.10 **소스만** 통합, [post-merge CI](https://github.com/camem2442/keycli/actions/runs/43695782808) 두 Job 성공. 정식 릴리스·Mac 설치 pin은 v0.8.0 유지. 열린 PR 13개와 main 531경로의 blob을 비교해 중복·역사적 검증·독립 변경을 분리했다. 현재 구현 격차와 G1~G6 의존성은 [2026-11-16 정본](docs/planning/keycli-current-roadmap-2026-11-16.md) 참조. 아래 2026-11-15 이하 원본 기록은 변경 없이 보존한다. 운영 효과/설치/CI dispatch 없음.

## 2026-11-15 — PR #69 소스 통합·R0 시작 회귀 수정

사용자는 #69 소스 병합과 두 저장소 main 조합의 합성 연동 확인을 승인했다.
Ready 후 Bugbot이 찾은 `cmd/kc-gateway-r0/main.go`의 `Lstat` 오류 변수 가림을
수정했다. 정상 신규 출력도 항상 거부되던 문제이며, 다섯 경로의 subprocess
시작 검사를 추가했다. 원본 `c2ffd8a3` + 새 테스트의 Linux ARM64 실행에서
정상 경로 실패를 재현했다. 수정본·정확 HEAD CI·병합 후 결과는
[PR #69](https://github.com/camem2442/keycli/pull/69)와 호스트 증거
`_management/evidence/keycli-pr69-main-integration-20261115/`가 소유한다.
테스트 대기·미실행은 성공이 아니다. 이 수정은 운영 인수나 릴리스가 아니며
실 Keychain/provider·설치 pin·M4.6 활성화·기존 PR/branch 삭제는 범위 밖이다.

## 2026-11-10 — v0.9/v0.10 소스 랜딩 후보 (MERGE_HOLD)

Draft PR #47~#63(검증 전용 #54/#57/#61 제외)의 고유 변경분만으로 후보 Tree
`ee735340`(`landing/keycli-v010-source-history-20261110` @ `80bdd82b`, 22커밋)를
재구성했다. `main 4c972d98` 기준이며 #61 CI Run `42787409731`(Go 1.22.12 linux/amd64,
`verify.sh --suite all`, 37 pkg ok)과 **코드 동등**이다. 유일한 차이는
`docs/guides/credential-rotation-lifecycle.md` 1건으로, 후보가 #56의 K10-04R 절을 보존한다.
`internal/rotation`(K10)은 아직 CLI에 배선되지 않아 사용자 표면 변화는
`kc delivery plan|status`, `kc auth probe`(offline)뿐이다.

- 상세·재현: [소스 랜딩 증거](docs/reviews/2026-11-10-v010-source-landing/README.md)
- 판정: `SOURCE_PARITY=PASS(문서 1건 drift)` · `INTEGRATION_CI=REUSED_VERIFIED(코드 동등)` ·
  `MAIN_LANDING=CANDIDATE_READY` · `TRUSTED_HOST=SOURCE_PARTIAL` ·
  `PROVIDER_LIVE=NOT_VERIFIED` · `RELEASE=BLOCKED`
- 블로커: PR 생성·병합·태그 권한(사용자 결정), mac-smoke 미실행, WI-KC-02 미구현
- 이번 작업의 실제 외부 효과: push/PR/merge/tag 0, provider mutation 0, Keychain·`~/.kc` 변경 0
## 2026-11-08 — 정책·전송 계층 마감

PR #30–#39로 `deny`, 거부 사유, `policy show|validate`, Cursor Cloud allowlist 파일럿, alias 실 PUT, `kc push cloudflare`, import 덮어쓰기 거부를 닫았다. 요약과 NOT VERIFIED 목록은 [마감 문서](docs/reviews/2026-11-08-policy-lifecycle-closeout.md)가 소유한다. 다음은 P5(검증 통합)와 P6(v0.8.0 제안)이다.

## 2026-11-08 — policy deny + 라이브 적용 검증

`[policy.agent.*] deny = [...]`를 추가했다(PR #30, `b69c3b6`). Cursor Cloud 단일 VM 파일럿은 릴리스 `v0.7.2`로 **allowlist 계약 PASS**(A/B/C = 0/5/2, 허용일 때만 자식 실행, 합성 시크릿만) — [영수증](docs/reviews/2026-11-08-kc-cursor-cloud-p3-01.md). `policy_digest` 재현·`pin_match`·`deny` 기능·실제 provider 자격증명은 **NOT VERIFIED**. `deny`는 `allow`보다 먼저 평가되고, 잘못된 글로브는 진단 명령(`doctor`/`policy`/`rules`)을 제외한 모든 명령에서 명시적으로 거부되며(PR #32) 평가 단계에서도 fail-closed다. Mac 로컬 `cursor` 기준으로 `get`/`exec`/`ls`/`policy check` 네 경로의 허용·거부·오류를 합성 probe로 확인했다([검증](docs/reviews/2026-11-08-policy-deny-live-enforcement.md)). 다중 에이전트 동시 적용·Cloud Agent·`kc push` 경로는 **NOT VERIFIED**이며, 이 정책은 보안 경계가 아닌 **실수 방지 가드레일**이다. `kc policy show`(적용 규칙·출처·강제 여부)와 `kc policy validate`(전체 패턴 사전 검증)를 추가했다. Cursor Cloud 별칭 경유 실 PUT → 목록 → DELETE 왕복은 합성 값으로 **COMPLETE**([영수증](docs/reviews/2026-11-08-kc-p4-cursor-alias-put.md)); `--repos` 범위·충돌·상한·GUI 주입은 **NOT VERIFIED**. `kc push cloudflare`는 일회성 Worker에 실 PUT 후 삭제까지 **COMPLETE**([영수증](docs/reviews/2026-11-08-kc-p4-cloudflare-push.md)); 범위·한도·롤백은 **NOT VERIFIED**. Editor 토큰은 자기 자신을 삭제할 수 없어 발급 주체로 회수해야 한다. 만료·회전·정리 소유권은 [문서](docs/reviews/2026-11-08-credential-lifecycle-ownership.md)로 고정했고, unguarded `kc import`는 기존 이름 덮어쓰기를 **거부**하며(`--force` 필요) 만료 없음 경고를 남긴다. 자동 갱신·전역 스윕은 비목표다.

## 2026-10-26 — 공통 정책 채택

정책 lock을 `652dec3c`로 명시적으로 갱신했다. [의미 차이·검증 범위](docs/reviews/2026-10-26-workspace-policy-adoption.md) 참조. 제품/운영 인수와 별개인 로컬 문서 변경이다. NEXT CONTEXT: 기존 제품 작업 경계를 유지하며 다음 범위를 결정한다.

## Product Goal

[README.md](README.md) 참조.

## Current Work Goal

**v0.8.0 출시 범위 재정의 (2026-11-08):** v0.8.0은 모든 에이전트 운영 인수 버전이 아니라 **공통 인증 CLI 안정화 릴리스**다. 출시 차단 조건(정확한 소스 Linux CI·게시 자산 checksum·실 바이너리 합성 스모크·롤백)과 후속 **소비자 도입 조건**(에이전트별 1턴·Mac GUI/Keychain·공급자 전송)을 [v0.8.0 release gate](docs/planning/v080-release-gate.md)로 분리했다. 이전 로드맵 §4.E의 조건은 삭제하지 않고 대체 표시했으며, 소비자 조건의 현재 상태(NOT VERIFIED/PARTIAL)는 그대로다.

**v0.8.0 출시: COMPLETE** (릴리스 gate 범위만, [증거](docs/planning/v080-release-evidence.md)) — tag `v0.8.0` → `ad30607`, Linux CI·게시 checksum·Mac `kc-darwin-arm64` 합성 스모크 PASS. Mac `~/.local/bin/kc` 한 경로만 v0.8.0으로 교체, 이전 빌드는 `~/.local/libexec/kc-rollback/`에 보존. 로컬 설치 pin `v0.8.0`, Cloud pin `v0.7.2` 유지. 첫 소비자 파일럿은 Cursor local(감사 로그상 최다 사용): 지갑 자격증명을 에이전트 deny에 추가, 거부/누락/허용 합성 확인 PASS. 다음: Cursor 실제 작업 1턴 영수증, 운영 효과 토큰 범위 축소(CF cutover 종료 후), 나머지 에이전트는 필요 시 연결.

**v0.8.0 다중 에이전트 공통 인증 인수(소비자 도입): PARTIAL** (2026-11-07). 구현 정본과 운영 인수를 분리하고, [v08 로드맵](docs/planning/v08-multi-agent-auth-infrastructure.md)에 따라 MCP 안전 기본값·Mac TUI/DB 보호·Cursor/Claude/Codex 1턴·Cloudflare 실전 검증을 개별 Goal로 관리합니다. 기본 설치 pin은 **v0.7.2**이며, 릴리스의 Linux 바이너리 다운로드·SHA256·격리 재설치 MCP 인수는 **COMPLETE**([증거](docs/planning/v072-release-evidence.md))입니다. 실제 Mac GUI와 Codex/Claude 1턴 E2E, Cloudflare 운영 도입은 여전히 **NOT VERIFIED**입니다. v0.7.1 이하 바이너리의 MCP는 `get_secret`을 기본 노출하므로 공유 클라이언트에서 사용하지 않습니다.

### 이전 Goal — v0.7.0 운영 종결

**v0.7.0 출시 + operational close: COMPLETE** (2026-10-29 기준, [release gate](docs/planning/v07-release-gate.md)에 정의된 범위만). tag [`v0.7.0`](https://github.com/camem2442/keycli/releases/tag/v0.7.0). 운영 근거: [v07-operational-evidence.md](docs/planning/v07-operational-evidence.md).

- Mac mac-smoke·`kc push cursor` 실 PUT·목록·DELETE — **COMPLETE** (KC-55)
- Mac `kc push gh` (`camem2442/keycli`, `--app actions`) dry-run/set/delete — **COMPLETE** (KC-55); 다른 `--app`·`--user` 범위는 **NOT VERIFIED**
- Cloud Agent build·Activate·fresh VM smoke — **COMPLETE** (KC-40)
- `cursor_api_key` alias — 구현 **COMPLETE** (KC-57 `c14354d`); Mac alias 해석 + `--dry-run` **COMPLETE** (KC-59); alias 경유 실 PUT **NOT VERIFIED**
- OpenCode 서비스 경로(KC-22) — PR #11 CLOSED, [ADR 0006](docs/decisions/0006-opencode-execution-modes.md)로 `--standalone` 기본

실사용 증거: Mac Cursor·git push·OpenCode standalone, Cloud Agent VM. Codex/Claude 1턴은 **NOT VERIFIED**.

열린 일: KC-25(gh 401, 재현 시에만). 선택: Mac `/Users/k/bin/kc` 재설치, Codex/Claude E2E, infra Goal.

## 마일스톤 (M1–M6, 2026-10-29)

구현 vs 운영. `git-credential` 실 push ≠ `kc push cursor/gh` Secret API 전송.

| 마일스톤 | 구현 | 운영 성숙도 |
|----------|------|-------------|
| M1 CLI 코어 | **COMPLETE** | 실사용 가능 |
| M2 Keychain·Link | **COMPLETE** | Mac GUI 실사용 |
| M3 Clip·CP | **COMPLETE** | `kc cp` 실측(KC-20); export dotenv clip 경로는 integration만 |
| M4 Git·Rules·Doctor | **COMPLETE** | Git 실사용(B-1); 소비자별 인수 차이 |
| M4.5 Push·Export·Import | **PARTIAL** | Mac 실 전송 **COMPLETE**(KC-55: `push cursor`, `push gh --app actions`); gh 다른 범위·Cursor 팀 엔드포인트·alias 경유 실 PUT **NOT VERIFIED** |
| M5 External | **COMPLETE** | 프로토콜·Linux CI; 서드파티 플러그인 실연동 별개 |
| M6 Audit·Policy | **COMPLETE** | 드릴·CI; 강한 OS 격리 아님 |

## 상태 (2026-10-28)

| 영역 | 상태 | 근거 |
|---|---|---|
| P0 릴리스 차단 7건 | **COMPLETE** | 구현·Linux `./verify.sh --suite all`·실 Mac mac-smoke·`exec` 노출(B-2)·clip `cp` 자동삭제 실측(KC-20, SJ Mac 2026-10-25) ([roadmap P0](docs/planning/roadmap.md)) |
| P1 계약·보안 정합성 9건 | **COMPLETE** | P1-1~P1-9 구현·Linux CI·mac-smoke ([roadmap P1](docs/planning/roadmap.md)) |
| P2 운영·문서 6건 | **COMPLETE** | `main` merge·Actions green·tag `v0.6.0` ([roadmap P2](docs/planning/roadmap.md)) |
| `kc wire opencode-vertex` | **COMPLETE** | PR #7 merge; `internal/opencode`, `internal/cli/wire.go`, CLI·agents 가이드; Mac `--dry-run`·Linux unit·CI |
| M1–M6 (요약) | 위 표 | M4.5만 **PARTIAL** (push 범위 일부 미검증); 나머지 구현 **COMPLETE** |
| M6 audit + policy middleware | **COMPLETE** | Linux `./verify.sh --suite all`; 호출부 보정은 P1-2·P1-7 |
| git credential 호스트 매핑 (`[git."HOST"]`, `setup-git --host`) | **COMPLETE** | P1-1 반영, `c4b09ea` 커밋·mac-smoke·설치본 검증 통과 |
| `kc audit` / `kc policy check` | **COMPLETE** | 단위·integration |
| [0005-m6-audit-policy-middleware.md](docs/decisions/0005-m6-audit-policy-middleware.md) | **COMPLETE** | |
| mac-smoke (Darwin) | **COMPLETE** | 2026-10-25 실 Mac(GUI 로그인·keychain unlocked)에서 `KC="$PWD/dist/kc" bash scripts/mac-smoke.sh` 통과 |
| 샌드박스 종료 3 (실 Mac) | **COMPLETE** | `sandbox-exec` 안 `security` exit 44 + `... parameters ... not valid` → exit 3 매핑, 회귀 테스트 추가 |
| Cursor Cloud 실 push | **COMPLETE** | B-1(SJ Mac 2026-10-25): `origin.cursor.com`·`kc git-credential`만으로 `context-platform` push |
| gh 실 push | **COMPLETE** | B-1: `github.com`·`kc git-credential`만으로 `keycli` push (`setup-git`·`github` 시크릿) |
| 에이전트 실사용 + 정책 운영 | **NOT VERIFIED** | |
| OpenCode CLI turn (`kc wire` 후 실 `opencode`) | **PARTIAL** | KC-15/KC-18: `kc exec --only vertex-byok-proxy,PROXY_API_KEY -- opencode run --standalone` 1턴 OK; 백그라운드 `opencode run`(non-standalone)은 NOT VERIFIED |
| `exec` 환경 키체인 항목 노출 | **COMPLETE** | B-2(SJ Mac 2026-10-25): throwaway `kc.secret.*`, `kc exec -- env`에서 시크릿·`KC_*` 누출 없음 |
| clip 자동삭제 실측 | **COMPLETE** | KC-20: `KC_CP_CLEAR_SECONDS=4`·throwaway `kc cp` 후 delay 경과 시 클립보드에 시크릿 미유지 |
| 설치본 `~/.local/bin/kc` | **COMPLETE** | Mac: `KC_INSTALL_REF=v0.7.0 bash scripts/install.sh` (sha256 verified, KC-55 2026-10-28). `/Users/k/bin/kc`는 KC-57 이전 빌드일 수 있음 — 재설치는 선택 작업 |
| v0.7.0 operational close | **COMPLETE** | KC-55(Mac)·KC-40(Cloud)·KC-57/59(alias, dry-run) — [v07-operational-evidence.md](docs/planning/v07-operational-evidence.md) |
| TTL 캐시 / rate limit / masking / 1Password | **DEFERRED** | roadmap |

## 검증

```bash
# Linux
./verify.sh --suite all

# macOS 단위/integration (태그 필수)
go test -tags=kc_testhooks ./...
./verify.sh --suite mac-smoke   # P0-2 이후, 실 Mac
```

태그 없는 `go test ./...`는 클립보드 테스트를 컴파일하지 않으므로 안전하다. 실제 클립보드 경로를 검증하려면 `-tags=kc_testhooks`로 실행한다(가짜 clipboard 사용).

## NEXT CONTEXT

v0.7.0 [GitHub Release](https://github.com/camem2442/keycli/releases/tag/v0.7.0)과 operational close(KC-55·KC-40·KC-57/59)까지 완료.

1. v0.7 이후 남은 일: KC-25(gh 401, 재현 시), Codex/Claude 1턴 E2E(**NOT VERIFIED**), 에이전트+정책 1회, alias 경유 실 PUT·gh 다른 `--app` 범위(**NOT VERIFIED**). 선택: Mac `/Users/k/bin/kc` 재설치, infra Goal. OpenCode 백그라운드 서비스는 ADR 0006으로 기본 경로에서 제외.
2. 실 Mac mac-smoke는 2026-10-25 통과했다(keychain 쓰기/읽기·rebuild 읽기·`ls --json`의 `kc.secret.*`·ai-core keychain 읽기·`kc.age` 왕복·link·setup-git·샌드박스 종료 3). 재실행 시에도 **SSH 세션에서는 불가**: `launchctl managername=Background` + 잠긴 login keychain 때문에 `security -i`가 `-25308 User interaction is not allowed`로 실패한다. Mac의 GUI 로그인 세션에서 keychain을 해제한 뒤 `KC="$PWD/dist/kc" bash scripts/mac-smoke.sh`로 실행한다.
3. P2-6: **COMPLETE** — `c4b09ea`(코드)·`39a19c3`(문서), 설치본 `~/.local/bin/kc` 재빌드·mac-smoke 통과. `main` @ `v0.6.0` 설치본은 `bash scripts/lifecycle.sh build-dev --install` 또는 release 바이너리로 맞춘다.
P1/P2에서 바뀐 동작(스크립트 주의):

- `ls`는 기본으로 값을 읽지 않는다. stale 표시는 `kc ls --stale`(원장에 있는 이름만 읽음).
- `exec` 자식 환경에서 `KC_KEY`·`KC_AGENT`를 제거한다.
- `set --clip`은 저장 성공 후에만 클립보드를 비운다. 파이프 입력의 끝 개행 1개는 제거된다.
- `github.com`은 config에 없어도 암묵 기본으로 동작하되 시크릿이 없으면 무응답. `setup-git`은 매핑을 명시적으로 기록한다.
- keychain 쓰기는 항상 `kc.secret.<name>`, `kc.age`는 예약.
- 정책은 `middleware = [..., "policy"]`가 있을 때만 `ls` 표시와 `get` 거부에 함께 적용된다.
- `doctor --json`의 `kc_age`는 identity 출처(`env`/`file`/`keychain`/`missing`/`locked`/`blocked`), `identity_path`는 file일 때만.
- `scripts/install.sh`는 release 바이너리를 `SHA256SUMS`와 대조한 뒤에만 설치한다.
- `push`는 원장을 한 번에 기록한다(`ledger.RecordAll`).

주의: `kc init`은 이제 기존 identity(`KC_KEY` → `~/.kc/receiver.key` → `kc.age`)의 recipient만 출력한다. 스크립트에서 identity 자체가 필요하면 `kc init --print-identity`를 쓰고 출력을 로그에 남기지 않는다.

## Cursor wire safety repair candidate — 2026-10-31

Base main 1f0224e contains the original PR #14 Cursor wire bytes. This separate repair propagates process-observation errors (only pgrep exit 1 is normal no-match), DB read failures and failed quit requests; SQL INSERT uses JSON encoding and reads open SQLite read-only. Invalid URL structures are rejected and Updated is set only after a successful write. Regression cases cover missing-row JSON escaping, corrupt DB preservation, process observation errors/timeouts and URL validation. No operating Cursor DB, process, installed binary or credentials were modified.

Local Go compilation/gofmt/owning verifier are NOT RUN: this review executor has no functioning Go toolchain or sqlite3 CLI. Earlier protected Python SQLite reproduction demonstrated the original JSON defect but is not Go test evidence. The existing PR workflow is the next verification path; its exact-head result and SQLite-dependent skips must be checked before merge. Original PR #14 and local evidence remain preserved.
