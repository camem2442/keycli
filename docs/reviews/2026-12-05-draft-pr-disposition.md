---
status: accepted
owner: delivery
date: 2026-12-05
scope: open Draft PR disposition; no product code change
keycli_main: 7345460
---

# Draft PR 처분 기록 (2026-12-05)

`main` `7345460` 기준 열린 PR **25건 전부 Draft**를 처분했다. 이 문서는
남긴 20건의 보존 이유와 재개 조건을 기록한다.

## 방법

- PR별 브랜치를 로컬로 fetch하고, `origin/main` `7345460`과의 관계를 Git 객체로만 비교했다.
  - **PR head가 `main`의 조상인가**: fast-forward/merge commit으로 포함됐다는 증거.
    squash 병합은 다른 SHA를 만들므로 이 검사만으로 병합을 판정하지 않는다.
    (merge-base가 `main`의 조상인 것은 모든 PR에서 참이므로 판정 근거가 아니다.)
  - PR이 바꾼 경로의 blob이 `main`과 동일/상이/없는가: **내용 동등성** 판정.
    "동일"은 병합의 증거가 아니고, "상이"도 누락의 증거가 아니다.
  - `git merge-tree`로 현재 `main`에 충돌 없이 합쳐지는가: rebase 난이도만 본다.
- GitHub API는 PR 목록 1회와 종료 5건에만 썼다. 25건 전체 파일 조회를 반복하지 않았다.
- **완전 중복은 0건**이었다. 위 신호를 모두 통과해 "이미 `main`과 같은 내용"이라고
  말할 수 있는 PR이 없었고, 아래 5건은 **설계 대체(superseded)** 근거로 닫았다.

검증 한계: 이 기록은 로컬 `verify.sh --suite docs`와 Git 객체 비교에 근거한다.
원격 `isolated-source` 체크는 이 PR에서 `SKIPPED`였으며, 원격 CI PASS나
제품 동작 검증이 아니다.

## 종료 5건 (superseded)

| PR | 사유 |
|---|---|
| [#81](https://github.com/camem2442/keycli/pull/81) Apple Passwords bounded import | `main`의 `internal/applecsv` + `kc import`가 더 완전한 경로를 이미 제공. 단일 레코드·Mac 전용 가드 명령은 채택되지 않음 |
| [#85](https://github.com/camem2442/keycli/pull/85) Apple/1Password 경계 문서 | [2026-12-05 리서치](2026-12-05-agent-login-research.md)가 같은 경계와 결정을 기록 |
| [#82](https://github.com/camem2442/keycli/pull/82) browser/passkey intent gate | 2026-12-05 결정은 `kc login approve` 기반이고 패스키 자동화를 하지 않는다([계약](../contracts/agent-login-v1.md)) |
| [#84](https://github.com/camem2442/keycli/pull/84) owner Chrome session + 2FA adapter | 같은 결정이 Chrome CDP `kc login` + `needs_user` 인계로 대체 |
| [#87](https://github.com/camem2442/keycli/pull/87) Chrome owner service-worker guard | #84의 폐기된 브리지에 속한 가드 |

브랜치는 삭제하지 않았다. 재개가 필요하면 새 `main`에서 rebase 후 새 PR로 올린다.

## 보존 20건

| PR | 성격 | 현재 판정 | 재개 조건 |
|---|---|---|---|
| [#106](https://github.com/camem2442/keycli/pull/106) D1 Preview runtime release | 기능 | **HOLD** · 2026-12-05 rebase·테스트 PASS | workspace-infra #1134 병합 + `keycli_gateway_authority`에 `cloudflare-d1` resource/operation 추가 |
| [#101](https://github.com/camem2442/keycli/pull/101) MockTimer version binding review | 리뷰 | HOLD | #1134 수렴 |
| [#86](https://github.com/camem2442/keycli/pull/86) MockTimer custody | 기능 | HOLD | #1134 수렴, 운영 등록 별도 승인 |
| [#83](https://github.com/camem2442/keycli/pull/83) owner-only TOTP / no-extra-Mac-user 2FA | 기능 | HOLD · 종료 후보 | #82/#84/#87과 독립 스택(9 커밋). 목적은 채택 경로(`kc login`이 TOTP를 직접 채움)와 겹치므로 다음 감사에서 종료 여부 판단 |
| [#91](https://github.com/camem2442/keycli/pull/91) G4 C1 builder 결정 문서 | 문서 | 후보 | G4 재개 시 리뷰 후 Ready |
| [#95](https://github.com/camem2442/keycli/pull/95) OAuth nested module | 모듈 | 후보 | 모듈 경계·버전 정책 리뷰 |
| [#90](https://github.com/camem2442/keycli/pull/90) native release smoke | 수정 | **revive 후보** · 충돌 없음 | rebase 후 `verify.sh --suite release` 확인 |
| [#89](https://github.com/camem2442/keycli/pull/89) import 원자성 | 수정 | 충돌 | `--report` 이후 `import.go` 기준 재구성 |
| [#88](https://github.com/camem2442/keycli/pull/88) default Worker stage | 기능 | HOLD | DEV Gateway authority 정렬 |
| [#71](https://github.com/camem2442/keycli/pull/71) Draft zero-queue | CI | 충돌 · HOLD | 공용 classifier 소유 경계 확인 |
| [#70](https://github.com/camem2442/keycli/pull/70) Flip3 runner | CI | 충돌 · HOLD | 미등록 전용 runner 등록 없이는 금지 |
| [#63](https://github.com/camem2442/keycli/pull/63) K10-06 token expiry | 기능 | 충돌 · HOLD | 최신 main에서 재구성, provider 의미 비교 |
| [#62](https://github.com/camem2442/keycli/pull/62) K10-05 journal fixture | 테스트 | 충돌 · HOLD | 동일 |
| [#61](https://github.com/camem2442/keycli/pull/61) K09/K10 integration | 검증 전용 | 충돌 · DO NOT MERGE | 재사용 금지, 역사 기록 |
| [#59](https://github.com/camem2442/keycli/pull/59) CF Free-only gate | 기능 | 충돌 · HOLD | 최신 provider 계약과 의미 비교 |
| [#46](https://github.com/camem2442/keycli/pull/46) v0.9 계획 | 문서 | 충돌 · 역사 | 필요 부분만 현행 정본으로 이전 |
| [#45](https://github.com/camem2442/keycli/pull/45) CI pre-dispatch guard | 기능 | 후보 | infra 공용 guard와 소유 중복 확인 |
| [#42](https://github.com/camem2442/keycli/pull/42) Solo Maintainer policy pin | 정책 | 후보 | 정책 lock 재자격화 후 판단 |
| [#29](https://github.com/camem2442/keycli/pull/29) recipient attestation | 보안 경로 | 충돌 · HOLD | 별도 trust issuer Goal |
| [#25](https://github.com/camem2442/keycli/pull/25) set-verify rehearsal | 검증 전용 | 충돌 · DO NOT MERGE | 역사 기록 |

## 다음 감사 규칙

1. 이 표는 2026-12-05 시점의 판정이며 이후 `main` 변경을 자동 반영하지 않는다.
2. "blob 동일"은 병합 근거가 아니다. 재개 시 항상 새 `main`에서 rebase하고
   해당 변경 범위의 테스트를 다시 실행한다.
3. 닫힌 PR을 되살릴 때는 새 브랜치·새 PR로 올린다. 과거 CI 성공은 현재 HEAD의
   근거가 아니다.
