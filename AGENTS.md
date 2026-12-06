# keycli (`kc`) — 에이전트 작업 규칙

## 공통 정책 바인딩

- 잠금 파일: [`dependencies/workspace-policy-lock.json`](dependencies/workspace-policy-lock.json)
- 로컬 바인딩: `../../../workspace-infra` (`~/Developer/programs/utils/keycli` 기준)
- `source_commit`: `652dec3cde2b93aa42432d57bb4ae7e6b804ed38`
- 해시 불일치 시 자동 fallback 금지 → **BLOCKED**. infra 경로가 없으면 **NOT VERIFIED**.

상태 단어: **COMPLETE / PARTIAL / BLOCKED / DEFERRED / NOT VERIFIED**만 사용. 실행하지 않은 검사는 PASS가 아니다.

## 다중 에이전트 세션과 배포 자격증명 경계

작업 시작 전 [세션 루트 소비자 계약](docs/guides/session-roots.md)에서 독립 worktree·기존 Goal/Writer·원격 효과를 구분한다. MockTimer 관련 Cloudflare 권한은 [배포 자격증명 경계](docs/guides/mocktimer-production-custody.md)에만 정의하며 일반 에이전트에 발급하지 않는다. 이 링크는 실행기 설치·토큰 구성 변경·실제 배포의 증거가 아니다.

## 불변식

1. 비밀 값은 argv·로그·커밋·문서·테스트 fixture에 남기지 않는다. 키체인 쓰기는 `security -i` stdin으로 넘긴다.
2. 에이전트용 출력(`get` 값, `ls --json` 스키마 v1)과 종료 코드는 [CLI 계약](docs/contracts/cli.md)이 고정한다. 필드 **추가는 호환**으로 보아 `v`를 유지하고, 삭제·의미 변경만 `v`를 올린다.
3. 본체는 CGO 없이 동작한다. 로컬 저장소의 `ls/get/exec/cp`는 기본적으로 오프라인이다. 원격 비밀 조회 또는 사용은 사용자가 명시적으로 등록·승인한 경로에서만 허용한다. 대상·작업·권한을 제한하고 종단점 인증, 전송 보호, 시간 제한, 폐기 및 실패 시 차단을 설계·검증한다. 자동 연결이나 다른 원격 경로로의 무단 fallback은 금지한다. 이 정책 문구는 원격 기능이 이미 구현·검증되었다는 뜻이 아니다. 에이전트 브라우저 로그인(`kc login`)도 같은 원칙을 따른다: `kc login approve`로 사람이 승인한 registrable domain에서만 동작하고, 비밀번호·OTP 코드를 에이전트 출력·로그에 남기지 않으며, CAPTCHA·패스키·OTP seed 없음은 사람에게 인계한다.
4. 실제 사용자 키체인·`~/.kc` 저장소를 테스트에서 건드리지 않는다. 키체인은 가짜 구현으로 Linux에서 테스트한다.
5. `ai-core`의 `local.study.ai.*` 키체인 항목은 **읽기만** 한다. 쓰기·삭제 금지.

## 검증 (구현 후 예정)

`bash verify.sh --suite <docs|policy|unit|backend|release|all>`. 변경 범위의 suite만 실행한다. Linux CI에서 `./verify.sh --suite all` 통과 시 해당 범위 **COMPLETE**; mac-smoke·실 Mac·서드파티 플러그인 실연동은 **NOT VERIFIED**.

## Goal 편입과 다음 선택

계획 판단은 [의미 기반 Goal 편입·수렴 정본](https://github.com/camem2442/workspace-infra/blob/5bcb5796559282d06a87b15dfb3adf703140a100/docs/planning/autonomous-dev-cycle-2026-11-24.md#goal-placement-and-convergence)을 따른다.

- 새 작업은 관련 기존 Goal의 결과·완료 기준·소유 범위와 비교한다. 같은 결과의 구현·수정·CI 재시도·main 정합·병합·인수는 기존 Goal/WorkItem에서 마무리한다.
- 선택적 개선은 현재 완료 기준을 보존하는 후속으로 분리한다. 독립 결과나 기존 범위를 부당하게 넓히는 요구는 신규 Goal 제안이 가능하며, D2의 사용자 승격 전에는 실행 목표로 선택하지 않는다.
- 열린 Goal 수·신규 제안 수·종료 수와 그 비율은 관측값이다. 생성 금지·수량 제한·무관한 Goal 종료 조건으로 사용하지 않는다.
- 완료하거나 해당 효과가 보류되면 원래 소유자가 기존 로드맵의 승인된 다음 적격 Goal을 선택하거나 인계한다. 실제 상태와 Claim/Writer 충돌을 재확인하고, 관리 대상·승인 범위·효과·예산·종료 조건을 넘어 수행하지 않는다.

이 절은 계획 편입·선택 규칙이다. 기존 정책 잠금, 제품 검증, 실행 권한과 운영 인수 조건을 유지한다.
