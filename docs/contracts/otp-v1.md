---
status: draft
owner: delivery
date: 2026-12-05
scope: OTP generation contract (TOTP, HOTP, Steam); no provider acceptance
---

# keycli OTP 계약 v1

`kc otp`·`kc cp --otp`·`kc exec --otp`·`kc login`이 같은 일회용 코드 규칙을
쓴다. seed는 secret backend에만 있고, 이 문서는 값이 아니라 **동작**을 고정한다.

## 1. 입력 형식

| 입력 | 해석 |
|---|---|
| `otpauth://totp/...` | RFC 6238. `algorithm`(SHA1/256/512), `digits`(6–8), `period`(1–300) |
| `otpauth://hotp/...` | RFC 4226. `counter`(0 이상, 기본 0) |
| `...&encoder=steam` (totp) | Steam Guard. secret은 Base64, SHA1·30초·5자 고정 |
| bare Base32 | TOTP 기본값(SHA1, 6자, 30초) |

- query 값은 `%XX`를 디코딩하되 `+`는 그대로 둔다(Base64 secret).
- Steam secret은 **Base64 전용**이다. Base32 폴백을 두지 않는다. Base32
  문자열도 Base64로 유효하게 디코딩되어 조용히 다른 키가 될 수 있기 때문이다.
- 오류 메시지는 seed를 반복하지 않는다.

## 2. HOTP 카운터

HOTP는 카운터를 재사용하면 같은 코드가 반복되므로, 코드를 내보내기 **전에**
카운터를 예약하고 영속화한다.

- 상태 파일: `~/.kc/otp-state.json` (**0600**, temp+rename, `flock`).
- 상태 키는 `Resolver.CanonicalName`을 소문자로 접은 값이다. alias와 canonical,
  `Bank.otp`와 `bank.otp`가 같은 카운터/step을 공유한다.
- 스키마: `{"v":1,"entries":{"NAME":{"counter":N,"step":S,"updated_at":"…"}}}`
- 사용 카운터 = `max(저장된 counter, URI counter)`. URI가 앞서면 건너뛰고,
  URI가 뒤처져도 되감지 않는다.
- 손상되었거나 버전이 다르면 **덮어쓰지 않고** 실패한다.
- 코드를 내보내는 단계(클립보드·자식 프로세스·브라우저 입력)가 실패해도 카운터는
  이미 소비된다. 코드를 건너뛰는 방향이라 재사용보다 안전하다.
- 상태 파일을 백업에서 되돌리면 카운터도 되돌아간다. 이는 서버가 최종
  판정자이며, keycli는 같은 파일 안에서 단조 증가만 보장한다.

## 3. TOTP 재사용

TOTP는 서버가 재사용을 거부하는 것이 최종 방어선이다. keycli는 보조로
마지막으로 내보낸 step을 기록한다.

- `kc otp --fresh`는 이미 내보낸 step이면 코드를 출력하지 않고
  exit 3(`blocked`)과 `retry in Ns`를 낸다.
- 기본값은 off다. 사람이 같은 코드를 다시 보는 것은 정상이다.
- `kc login`은 실행마다 코드를 새로 계산하며, HOTP면 카운터를 전진시킨다.
- `--at`은 TOTP/Steam에만 적용되고 HOTP에서는 usage 오류다.
- `--fresh`와 `--at`은 함께 쓸 수 없다(미래 step을 예약하면 현재 step이 막힌다).

## 4. 출력 경계

- `kc otp`는 TTY에서만 코드를 출력하고, 파이프에는 `--stdout` 없이 쓰지 않는다.
- `kc cp --otp`는 클립보드로만 보내고 stdout에 쓰지 않는다.
- `kc exec --otp`는 자식 환경변수로만 주입한다.
- `kc login`은 코드를 출력하지 않는다.

## 5. 알려진 한계

- 시계 드리프트는 보정하지 않는다. 필요하면 `--at`으로 계산 시각을 지정한다.
- Steam Guard의 기기 승인·거래 확인은 지원하지 않는다.
- HOTP/Steam seed를 다른 기기와 동기화하지 않는다.
- 실제 provider 로그인 수용은 **NOT VERIFIED**다.
