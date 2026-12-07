---
status: historical
owner: delivery
last_verified_commit: 0039f390bfc659a1c1f8ea1f1f07c8375259127e
---

# S3 — Cross-host race readiness and approval wait (2026-11-11)

## Verdict: **BLOCKED_APPROVAL** — no remote command was started

S3 assumes "two real hosts". This session has **no explicit approval for Flip3 participation.**
Under the instructed stop rule, only Phase 0 investigation and test planning are completed,
without any remote execution.

```
CROSS_HOST_TRANSPORT          NOT_VERIFIED (BLOCKED_APPROVAL)
CROSS_HOST_PROTOCOL_FENCING   NOT_VERIFIED (BLOCKED_APPROVAL)
CLAIM_GENERATION_FENCING      PASS (single host, measured in S2)
SESSION_KEY_AUTHENTICATION    NOT_VERIFIED (no KeyRing implementation — fake only)
DUPLICATE_MUTATION_SUPPRESSION PASS (S2)
STALE_WRITER_REJECTION        PASS (S2, single host)
UNKNOWN_EFFECT_RECOVERY       PASS (S2)
CROSS_HOST_EFFECT_FENCING     NOT_VERIFIED
CREDENTIAL_ISOLATION          NOT_VERIFIED
```

## Phase 0 — Investigation results

| Item | Observation |
|---|---|
| keycli HEAD / tree | `0039f39` / `03e50564` (matches baseline) |
| workspace-infra | `8ee9558` (matches baseline) |
| Shared checkout | keycli `0e45e9c` clean, infra `99657d1` with 11 WIP items retained |
| Running gateway process | **None** |
| Gateway contract | `effect-gateway-v1.md`: sign → expire → claim → admission → intent → boundary recheck → provider |
| Journal guarantees | duplicate/target latch during `Dispatch`, `flock` (non-blocking), `UNKNOWN_EFFECT` latch |
| ClaimAuthority implementation | **None** (test fake only) |
| KeyRing implementation | **None** (test fake only) |
| Provider implementation | **None** (test fake only) |
| Transport layer | **None** (zero `net.Listen`/`http.Server`) |
| Tailscale | `<tailnet-device>` (100.x.y.z) observed **active** on the tailnet |
| SSH config Host entries | None (no Flip3 alias defined in `~/.ssh/config`) |
| Flip3 approval document | **None** (infra `docs/planning/flip3-*.md` is a workflow plan, not approval for this use) |
| Lima VM | `kc-isolation-20261111` kept Stopped (not started) |

**Conclusion: the transport, session key and claim adapter are all unimplemented, and there is no approval to use a remote host.**
Therefore the S3 gate cannot proceed.

## Minimum implementation to start after approval (not written yet)

| File | Content | Reuse |
|---|---|---|
| `internal/effectgateway/transport.go` | `http.Server` (default `127.0.0.1:0`), request body digest verification, `MaxBytesReader`, timeouts, tailnet origin for reference only | `Envelope` unchanged |
| `internal/effectgateway/keystore.go` | Session key issue/revoke. **The Gateway issues the key** and the writer only receives it. Bound to claim generation and session, TTL, revocation list | Existing HMAC |
| `internal/effectgateway/claimstore.go` | Query the existing `SqliteClaimStore` DB **read-only** (`mode=ro`). A temporary test DB, not the real `claims.db` | Existing schema |
| `internal/effectgateway/ledger.go` | synthetic effect ledger (append-only JSONL + sha256 chain) | New (test only) |
| `cmd/kc-gateway/` (test harness) | Start Gateway, `/submit`, `/health` | New |

Prohibitions (reflected in the design):

- No public internet exposure or Funnel. Tailscale Serve or loopback + tailnet only.
- Do not authenticate by source IP alone (the signature is the only authentication).
- Prohibit a structure where the client arbitrarily declares the signing key → the key is issued by the Gateway.
- Do not hold a SQLite write transaction during the provider call.
- Do not split the journal across the two hosts (one central journal root).

## Two-host test plan (after approval)

### Configuration

| Role | Host | Execution |
|---|---|---|
| A | Mac | Gateway + fake provider + central journal |
| B | Flip3 | writer client (sign `Envelope` then send) |
| Control | Mac | barrier (submit simultaneously after both ready signals), ledger collection |

### Required scenarios

| # | Scenario | Expected |
|---|---|---|
| 1 | Simultaneous submission of the same mutation ID | effect once, one side `APPLIED`, the other `DUPLICATE` |
| 2 | Generation contention between different owners | only the latest generation `APPLIED` |
| 3 | Resend stale generation after takeover | `ErrStaleGeneration`, effect 0 |
| 4 | Forged Envelope (signature/field tampering) | `ErrUnauthenticated`, effect 0 |
| 5 | Submit after session expiry and key revocation | `ErrUnauthenticated` |
| 6 | pause injection immediately after claim recheck | provider calls 0, `OBSERVED_NO_EFFECT` |
| 7 | Gateway crash & restart | redispatch 0 after restart, `DUPLICATE` |
| 8 | Lost response | `UNKNOWN_EFFECT`, no retry |
| 9 | Network disconnection and recovery | failures during disconnection are fail-closed, no duplicates after recovery |
| 10 | Gateway bypass attempt | record whether a bypass path exists (separate verdict) |

### Barrier proof

- Both sides send `barrier_id` first → the Gateway records both arrival times
- "Simultaneous" is accepted only when the `received_at` difference between the two requests is within a pre-set threshold (e.g. 50ms)
- The ledger holds `{mutation_id, generation, owner, session, received_at, provider_calls, ledger_seq, ledger_hash}`

### Failure injection principles

- Do not terminate real system processes. Terminate **only children spawned by the test** by exact PID.
- PID 0/1, process groups, existing runners and the `study-apps-ci` VM are not targets.
- Network disconnection only at the test process's loopback port/proxy level.

## Approval request (work starts once only this is confirmed)

1. **Approval to use Flip3**: whether it may be accessed and run as a writer during S3.
2. **Access path**: whether the tailnet address `100.x.y.z` is used, the username, and the SSH/terminal method (Termux?).
3. **Installation scope**: whether a Go toolchain or a single static binary may be placed on Flip3.
4. **Tailnet policy**: confirm that only existing connections are used without ACL changes.

Estimated work after approval: 4 code files + 1 harness + 10 tests, one Mac↔Flip3 round trip.
`CROSS_HOST_EFFECT_FENCING` is declared only when 1·2·3·9·10 pass with real logs.

---

## portbridge integration decision (2026-11-11, user proposal)

Adopt `camem2442/portbridge` as the **S3 transport layer**. It provides only a tailnet-only
HTTPS path in front of the Gateway, and authentication remains the existing HMAC Envelope.

### Pre-check (read-only, run on the Mac)

```
PASS Tailscale backend: Running
PASS This Mac on tailnet: sj-mac.taile502be.ts.net
PASS HTTPS certificates: sj-mac.taile502be.ts.net
PASS Local SSH 22: reachable
PASS Existing Serve ports: 8443
PASS Free tailnet HTTPS port: 8444 (at check time)
```

### Transport round-trip measurement (without Flip3, against a local service)

| Step | Result |
|---|---|
| loopback echo server → `portbridge preview 18083 --https-port 8457 --minutes 1` | path created |
| `curl --resolve sj-mac…:8457:100.103.132.91 https://sj-mac…:8457/` | **HTTP 200**, marker matched |
| TLS verification | default verification passed (public CA certificate) |
| `tailscale serve status` after exit | no leftover route on 8457 |

### Confirmed constraints (reflected in the S3 design)

1. **Serve does not bind to loopback.** Even when the Mac calls itself it must use the tailnet IP (127.0.0.1 is not reachable).
2. **The tailnet FQDN does not resolve via system DNS.** This Mac's resolver is `8.8.8.8`, and it resolves via `100.100.100.100` (MagicDNS). If the client does not use MagicDNS, `--resolve`/Host must be specified.
3. **8444 is already occupied by another foreground session** (→ `127.0.0.1:8899`). Do not touch it; explicitly specify a free port.
4. After the URL is printed, it takes about 2–3 seconds until the actual route is in place. Tests include a readiness poll.
5. `preview` works only when the target is **loopback-only** → consistent with the Gateway binding.

### Role separation

| Layer | Owner |
|---|---|
| tailnet exposure, TLS, path lifetime | portbridge (operational tool, not a library dependency) |
| request authentication (HMAC), session key | KeyCLI gateway |
| claim/generation fencing | existing ClaimStore + gateway |
| effect execution | gateway's synthetic provider |

portbridge is **not an authentication mechanism**. It provides only tailnet reachability,
so the S3 principle of not using source IP for authentication holds unchanged.

### Remaining approvals (unchanged)

- Whether Flip3 may be used as a writer (approval for remote execution)
- How to run the signing client on Flip3: (a) Termux Python script, (b) a static Go binary cross-compiled on the Mac (linux/arm64)

Private environment identifiers in this record are masked as `100.x.y.z`, `<tailnet-device>` and `/Users/<user>`. Observed results, dates and decisions are unchanged.
