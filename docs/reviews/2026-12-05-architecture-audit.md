# keycli 아키텍처 감사 — 2026-12-05

- **대상**: `main` `7e6357e` (PR #119~#121 병합 후), 70 packages, 비테스트 약 30,900 LOC
- **방법**: 정적 의존 그래프(`go list`), 패키지별 LOC, 계약·보안 문서, 로컬 테스트·Linux 빌드
- **범위**: 읽기 전용 감사. 아래 “후속”은 2026-12-05에 실제로 병합된 변경이다.

## 요약

코어(`config → resolve → backend`)의 의존 방향은 깨끗하고 순환이 없다. 위험은
코어 밖으로 자란 실행면(브라우저·패스키·회전·게이트웨이)의 **경계**와 **검증
게이트**에 집중되어 있었다. 가장 실제 피해가 컸던 것은 파일 저장소의 바이너리
비밀 손상이었고, 가장 구조적인 것은 PR 검증이 사실상 비활성이라는 점이었다.

## 발견과 후속

| # | 심각도 | 발견 | 근거 | 후속 |
|---|---|---|---|---|
| F1 | High | PR 검증 게이트가 사실상 비활성. 유일한 job이 `&& false`로 skip되고 `main`은 unprotected. skip은 GitHub에서 success로 표시된다. | `.github/workflows/test.yml:43-44`; branch protection 404 | **부분**: PR 템플릿의 증거 규약 추가. runner/required check는 미해결 |
| F2 | High | 기본 파일 저장소가 값을 JSON 문자열로 저장해 비UTF-8 바이트를 U+FFFD로 손상. passkey 키가 base64 우회를 했다. | `backend/file/file.go` `secretRecord.Value string` | **수정** #122: `value_b64` + legacy 호환, ADR 0007 |
| F3 | High | 정책이 읽기 이름 기준인데 파생 이름(`<name>.otp`, `passkey-*`)과 쓰기/삭제가 계약에 없었다. 좁은 allowlist에서 로그인·패스키가 조용히 거부된다. | `resolve.go` lookup 래퍼, `login`·`passkey` 이름 유도 | **결정·문서·테스트**: ADR 0009. 암묵적 상속은 채택하지 않음 |
| F4 | Medium | `internal/cli`가 내부 44개 패키지를 import하고 4,701 LOC/37 파일. 명령 그룹 분리가 없다. | `internal/cli` | 미해결. external handshake는 실제로 `Available`까지 지연되므로 “즉시 플러그인 실행”은 과장 |
| F5 | Medium | config가 trust input인데 `os.WriteFile`로 직접 덮어써 크래시 시 잘릴 수 있었다. | `config/config.go` `Save` | **수정** #123: `statefile` 원자 쓰기 + flock. read-modify-write lost update는 남음 |
| F6 | Medium | signCount 갱신이 last-writer-wins라 동시 로그인에서 카운터가 역행할 수 있었다. | `passkey/runner.go` | **수정** #124: 최댓값 유지 + out-of-order 테스트 |
| F7 | Medium | Resolver가 구체 backend 타입(`env`/`link`/`keychain`)을 switch해 레지스트리 확장점을 침식한다. | `resolve.go` `getFromBackend` | **수정** #127: `SourceProvider`/`SourceNamer` 인터페이스, `Link.GetWithSource` |
| F8 | Medium-Low | `passkey → login` 전체 의존, `secretmeta → app` 역전, `canonicalForPolicy`가 `config.CanonicalName` 재구현. | `passkey/approval.go`, `secretmeta/secretmeta.go`, `middleware/policy.go` | **부분 수정** #125: `internal/site` 추출, `secretmeta`는 `resolve.Resolver`만 받음. canonical 중복은 남음 |
| F9 | Medium | 아키텍처 문서가 실제와 불일치. login/passkey/otp/rotation/effect 언급 0회, README의 “네트워크는 target만”도 부정확. | `architecture.md` 70줄, README | **수정**: architecture.md 재작성, README 네트워크 문장 정정 |
| F10 | Low | 상태 파일마다 temp+rename/flock 구현이 중복되고 로그 회전이 없다. | `passkey`, `otpstate`, `ledger`, `config` | **부분 수정** #123: `statefile` 공용화. 로그 회전은 미해결 |
| F11 | Low | `middleware.Item` 미사용, `networkSkip()` 항상 true, `Capabilities.Interactive`는 설정만 하고 읽지 않음. | 각 패키지 | **부분** #128: `middleware.Item` 제거. `networkSkip`/`Interactive`는 의도 확인 필요 |
| F12 | Low | `interactive` 984 LOC/테스트 1파일, `cdp`·`secretmeta`·`doctor` 단위 테스트 0, node 테스트는 node 없으면 skip. | 패키지별 LOC | **부분** #128: `cdp.ValidateURL`·`secretmeta` 병합 테스트 추가. `interactive`·`doctor`는 미해결 |

## 잘 지켜지는 경계

- **argv 비밀 금지**: 키체인 쓰기는 `security -i` stdin + hex, `kc set`은 stdin.
- **fail-closed**: 정책 glob 오류 시 deny-all, passkey `Authorize`/origin nil이면 실패, origin을 키 읽기/쓰기 직전 재확인, COSE 공개키 바인딩, signCount 단조.
- **감사**: login/passkey/audit 로그에 값·코드·페이지 텍스트가 없다.
- **계약**: CLI JSON v1, 종료 코드 0/1/2/3/4/5/64, 하위 시스템 계약 문서.
- **신뢰 경계**: `config.toml`이 trust input이고 같은 UID 프로세스는 막지 못한다는 점이 security-model에 명시.

## 남은 작업

1. **P0**: 실제 required check 또는 “증거 없는 병합 금지”를 강제하는 운영 규약. runner 복구 전에는 PR 템플릿이 유일한 장치다.
2. **P2**: CLI 명령 그룹 분리(F4), config 섹션 merge, `Resolver.FileStore()`의 구체 타입 제거.
3. **P3**: 로그 회전(F10), `networkSkip`/`Capabilities.Interactive` 정리(F11), `interactive`·`doctor` 테스트(F12).

## 감사 한계

- 정적 분석과 로컬 실행만 했다. 프로파일링, 다중 프로세스 경합 실험, 실제 provider 수용은 하지 않았다.
- `staticcheck`/`gosec`는 실행하지 않았고 `go vet`만 통과했다.
- CI가 비활성이므로 “PR에서 실행된 검증”은 없다. 인용한 PASS는 작업 트리 로컬 실행이다.
