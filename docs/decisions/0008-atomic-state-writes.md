---
status: accepted
date: 2026-12-05
---
# 0008 — 상태 파일은 원자적으로 쓰고 sidecar 잠금을 쓴다

## 맥락

- `config.toml`은 사람이 소유한 trust input이다. 승인 항목·정책·실행 명령이 들어 있으므로 잘린 파일이나 중간 상태가 남으면 이후 명령이 승인을 잃거나 잘못 실행될 수 있다.
- 기존 `config.Save`는 `os.WriteFile`로 대상 파일을 직접 덮어썼다. 반면 `store.age`, `passkeys.json`, `otp-state.json`은 이미 temp+rename을 썼지만 디렉터리 fsync와 공용 헬퍼가 없었다.
- 승인 명령은 시작 시 읽은 전체 config를 다시 쓰므로 동시에 두 명령이 실행되면 마지막 쓰기가 이길 수 있다.

## 결정

1. `internal/statefile`에 `WriteAtomic`(temp → chmod → fsync → rename → best-effort 디렉터리 fsync)과 `WithLock`(sidecar `path+".lock"`에 `flock`)을 둔다.
2. `config.Save`, `passkey.Save`, `otpstate.Save`는 이 헬퍼를 사용한다.
3. 잠금은 **쓰기 구간**을 직렬화한다. 호출자가 더 일찍 읽은 내용을 기준으로 전체 문서를 다시 쓰는 경우, 잠금만으로 lost update가 사라지지는 않는다. 이 한계는 `config.Save` 주석과 이 ADR에 명시한다.
4. 디렉터리 fsync가 플랫폼·파일시스템에서 지원되지 않으면(`EINVAL`, `ENOTSUP`) 무시한다. rename 자체는 이미 원자적이다.

## 결과

- 크래시·동시 쓰기에서도 상태 파일은 이전 문서 또는 새 문서 중 하나로 남는다.
- config를 읽고-수정-쓰는 명령은 여전히 짧은 구간에서 서로의 변경을 덮어쓸 수 있다. 섹션 단위 merge나 `Update(fn)` API는 후속 작업이다.
- 새 상태 파일은 같은 헬퍼를 재사용할 수 있다.
