---
status: accepted
date: 2026-12-05
---
# 0009 — 정책은 실제 조회 이름으로 평가하고 파생 이름을 문서화한다

## 맥락

- `middleware = ["policy"]`의 allowlist는 resolver가 조회하는 **이름**에 적용된다.
- `kc login`은 비밀번호 외에 OTP seed를 `<canonical credential>.otp`로 읽고, `kc passkey`는 개인키를 `passkey-<rp>-<hash>-<hash>`로 읽는다.
- 사용자가 `[policy.agent.codex] allow = ["github"]`처럼 별칭 하나만 허용하면, 로그인·패스키는 승인 게이트를 통과한 뒤에도 정책에서 `denied`(exit 5)로 끝난다. 계약 문서에는 이 상호작용이 없었다.
- 반대로 파생 이름을 사이트 승인만으로 정책에서 면제하면, 읽기 정책을 우회하는 새 권한이 생긴다.

## 결정

1. 정책은 **실제 조회 이름**으로 평가한다. 파생 이름을 위한 암묵적 상속·면제는 두지 않는다.
2. `agent-login-v1.md`, `passkey-v1.md`, `cli.md`에 파생 이름과 필요한 allow 패턴을 명시한다.
   - 로그인 OTP: `<credential>.otp` (또는 명시한 `otp` 값)
   - 패스키 키: `passkey-…`
   - 예: `allow = ["gh-login", "gh-login.otp", "passkey-*"]`
3. 정책은 **읽기 가드레일**이다. `set`, `rm`, `login approve`, `passkey approve` 같은 쓰기·승인 명령은 정책 대상이 아니며, 그 권한은 config를 소유한 사람과 TTY 승인 규칙이 담당한다.
4. 동작을 회귀 테스트로 고정한다(`TestPolicyDerivedSecretNamesFollowTheAllowlist`).

## 고려한 대안

- **사이트 승인 상속**: `[login."github.com"]`/`[passkey."github.com"]`이 있으면 파생 이름 읽기를 정책에서 허용. 구현은 간단하지만, 읽기 정책을 우회하는 두 번째 권한 축이 생기고 감사·설명이 어려워진다.
- **정책 별칭에 파생 이름 자동 등록**: config 로드 시 `gh-login.otp`를 alias에 넣는 방식. 사용자가 명시하지 않은 이름이 허용 목록에 생기므로 거부한다.

## 결과

- 좁은 allowlist에서 로그인·패스키가 조용히 실패하지 않도록 계약과 예시가 안내한다.
- 운영자는 파생 이름을 명시적으로 허용해야 한다. 이는 장황하지만 읽기 권한이 한 곳에서 보인다.
- 쓰기·승인 권한은 계속 정책 밖이며, 이 문서는 그 경계를 명시할 뿐 새로운 권한을 만들지 않는다.
