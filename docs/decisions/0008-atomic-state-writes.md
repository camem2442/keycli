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
3. 잠금은 **쓰기 구간**을 직렬화한다. 승인처럼 읽고-수정-쓰는 명령은 `config.Update(home, fn)`을 쓴다. `Update`는 잠금 안에서 현재 파일을 다시 읽고 `fn`을 적용한 뒤 원자적으로 쓴다. 잠금 밖에서 미리 읽은 값으로 전체 문서를 덮어쓰는 `config.Save`는 호출자가 merge를 보장할 때만 쓴다.
4. 디렉터리 fsync가 플랫폼·파일시스템에서 지원되지 않으면(`EINVAL`, `ENOTSUP`) 무시한다. rename 자체는 이미 원자적이다.

## 결과

- 크래시·동시 쓰기에서도 상태 파일은 이전 문서 또는 새 문서 중 하나로 남는다.
- `link`, `login`, `passkey`, `setup-git`의 config 변경은 `Update`를 거치므로 서로 다른 항목을 동시에 승인해도 한쪽이 사라지지 않는다.
- 서로 같은 키를 동시에 바꾸는 경우에는 마지막 쓰기가 이긴다. 이는 사용자 의도 충돌이므로 merge 대상이 아니다.
- 변경이 없으면 `fn`이 `config.ErrNoChange`를 반환해 파일을 다시 인코딩하지 않는다. 재실행이 사용자가 추가한 주석이나 Go 구조체에 없는 필드를 지우지 않는다.
- 새 상태 파일은 같은 헬퍼를 재사용할 수 있다.
