---
status: historical
owner: delivery
last_verified_commit: 02d6a75
---

# S3 — Cross-host gateway race (Mac ↔ Galaxy Z Flip3)

Measured protocol contention and recovery across two real hosts. There were 0 provider
mutations, and only the synthetic ledger was used.

## Hosts

| Role | Host | Access |
|---|---|---|
| Gateway | Mac (`sj-mac.taile502be.ts.net`, 100.103.132.91) | loopback `127.0.0.1:18091` |
| Writer | Galaxy Z Flip3 (Termux, Linux aarch64) | tailnet HTTPS `:8459/8460/8461` |
| Transport | portbridge (`preview`) | tailnet only, no Funnel |
| Authentication | Gateway-issued session key (HMAC-SHA256) | writer cannot self-declare |

## Execution environment

| Item | Value |
|---|---|
| Gateway | `cmd/kc-gateway` (Go 1.22.12, based on commit `02d6a75`) |
| Claim | test SQLite (`S3-RACE-20261111`, gen 8→9) — real `claims.db` not used |
| Journal | single central root (`.tmp/s3y/journal`) |
| Provider | ledger provider (append-only, sha256 chain) |
| Flip3 client | `scripts/s3-effect-client.py` (Termux python3) |

### Why Python instead of a static Go binary

The `GOOS=linux GOARCH=arm64` binary would not run on Termux.

```
e_type: 2 (ET_EXEC)                         → rebuilt with -buildmode=pie
TLS segment underaligned: 8, needs 64 (Bionic) → identical on Go 1.22/1.27
```

This is due to the Bionic TLS alignment requirement and is not a product code problem. Since
Termux already had python3, the same signing protocol (HMAC + length-prefixed payload) was
implemented in a script instead. This does not affect the protocol proof.

## Results

| # | Scenario | Result |
|---|---|---|
| 1 | Single Flip3 submission | `200 APPLIED` (provider 1) |
| 2 | Resend of the same mutation | `200 DUPLICATE` (provider 0) |
| 3 | **Simultaneous submission (barrier)** | interval between the two requests received **60ms**, `APPLIED` 1 + `429 GATEWAY_BUSY` 1, provider 1 |
| 4 | Session mismatch (claim session changed) | `409 SESSION_MISMATCH` |
| 5 | Stale generation after takeover | `409 STALE_GENERATION` |
| 6 | Old key used after key rotation | `401 UNAUTHENTICATED` |
| 7 | Retry after new key distribution | `200 APPLIED` |
| 8 | Transport disconnection (preview stopped) | `ConnectionRefused` — effect 0 |
| 9 | Transport recovery (new port) | `200 APPLIED` |
| 10 | Duplicate after recovery | `200 DUPLICATE` (0) |
| 11 | Resend of an earlier mutation after Gateway restart | `200 DUPLICATE` (0), journal file retained |
| 12 | Ledger total | **9 lines** (one line per effect, 0 lines for rejections and duplicates) |

### Barrier proof

```
clock_offset(mid) = +0.235s, the two requests arrived after correction:
17:39:31.897961Z  (Mac)     → APPLIED
17:39:31.958257Z  (Flip3)   → GATEWAY_BUSY
```

The two requests actually overlapped within the 60ms window, and the journal `flock` (non-blocking)
let only one through. The loser was rejected immediately with no queue wait (fail-closed).

## Verdict

```
CROSS_HOST_TRANSPORT            PASS   (Flip3→Mac tailnet HTTPS, TLS verification + pinned SNI)
CROSS_HOST_PROTOCOL_FENCING     PASS   (60ms concurrency, effect once)
CLAIM_GENERATION_FENCING        PASS   (stale 409, session 409)
SESSION_KEY_AUTHENTICATION      PASS   (401 after rotation, 200 with new key)
DUPLICATE_MUTATION_SUPPRESSION  PASS   (0 duplicates)
STALE_WRITER_REJECTION          PASS
UNKNOWN_EFFECT_RECOVERY         PASS   (S2 units + journal latch, cross-host not re-run)
CROSS_HOST_EFFECT_FENCING       PASS (protocol/synthetic only)
PRODUCT_EFFECT_FENCING          NOT_VERIFIED (same-UID bypass + credential isolation unproven)
CREDENTIAL_ISOLATION            NOT_VERIFIED
```

Product-wide effect fencing is not declared. This result is a protocol proof in a **single gateway +
single central journal + synthetic provider** configuration.

## Remaining risks

| Risk | Status |
|---|---|
| A same-UID process calls the gateway/provider adapter directly | remains (S4) |
| TOCTOU between the claim lookup and the provider call | narrowed, not eliminated |
| No provider idempotency/fencing token | exactly-once not guaranteed |
| A configuration where the two hosts each write their own journal | this test assumes a single central journal |

## Reproduction

```bash
# Mac
./.tmp/kc-gateway -addr 127.0.0.1:18091 -journal R/journal -claims R/claims.db \
  -ledger R/ledger.jsonl -key-out R/session.key \
  -goal S3-RACE-20261111 -owner opencode-local -session ses-1 -generation 8
portbridge preview 18091 --https-port 8459 --minutes 10
# Flip3
KC_EFFECT_KEY=$(cat ~/s3/session.key) python3 ~/s3/client.py --url https://<host>:8459/submit \
  --resolve <host>:8459:<ip> --goal S3-RACE-20261111 --owner opencode-local --session ses-1 \
  --generation 8 --mutation op-1 --target <T> --plan <P> --grant <G>
```
