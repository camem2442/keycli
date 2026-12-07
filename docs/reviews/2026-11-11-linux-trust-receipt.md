---
status: historical
owner: delivery
last_verified_commit: bf7a8b3ea50844b5312d1abfddf10ad982a16af7
---

# S4 — Linux Trusted Host receipt (partial PASS)

Used the same isolation VM (`kc-isolation-20261111`) as an independent Linux environment. No OCI VM
was obtained, and no new paid resources were created.

## Execution environment

| Item | Value |
|---|---|
| Guest | Ubuntu 26.04, kernel `7.0.0-34-generic`, aarch64 |
| Go | `go1.22.12 linux/arm64` (installed inside the VM) |
| Run user | `kcowner` (uid 1000, non-root, no sudo) |
| Source | keycli `bf7a8b3` tree (sent by `tar` from the host) |

## Verification items

| # | Item | Method | Result |
|---|---|---|---|
| 1 | Real separate Linux UID | `kcowner`/`kcpeer` (1000/1001) | **PASS** |
| 2 | File and directory ownership isolation | 0700/0600 + peer attempts | **PASS** (S1 receipt) |
| 3 | Least-privilege execution | Go tests as a non-root user | **PASS** |
| 4 | Secret access denied | peer canary read | **DENIED** |
| 5 | Unauthorized journal write denied | peer append/mkdir/chmod | **DENIED** |
| 6 | HostBridge permission boundary | `go test ./internal/hostbridge/` | **PASS** (Linux/arm64) |
| 7 | Fail-closed on failure | including journal unsafe-storage and unknown-effect tests | **PASS** |
| 8 | Stale writer blocked (single host) | `STALE_GENERATION`/`DUPLICATE` tests | **PASS** |
| 9 | cross-host effect fencing | no separate gateway | **NOT_VERIFIED** |

## Execution log (non-root)

```
go version go1.22.12 linux/arm64
ok  github.com/camem2442/keycli/internal/hostbridge        0.029s
ok  github.com/camem2442/keycli/internal/delivery/journal  0.018s
ok  github.com/camem2442/keycli/internal/identity/ociwif   0.006s
```

## Gate

```
LINUX_ISOLATION_VERIFIED(host=kc-isolation-20261111) = PASS
TRUSTED_HOST_ELIGIBLE(host=kc-isolation-20261111)    = PASS (limited to the conditions below)
TRUSTED_HOST_ELIGIBLE(host=mac-local)                = NOT_VERIFIED
CROSS_HOST_EFFECT_FENCING                            = NOT_VERIFIED
OCI_VM_EFFECTS                                       = 0
```

`kc-isolation-20261111` is now a Linux host on which "separate UID + file isolation + non-root execution + fail-closed"
is proven. However, **because it is not a host that actually holds provider credentials**, it is not
the basis for Provider Live acceptance.

## Why it is not carried over to the Mac

The Mac host is still a single UID and has no peer execution privilege. Items that passed in the VM
are not promoted to the Mac's `TRUSTED_HOST`.

## Remaining

1. cross-host **effect fencing**: single gateway implementation (S2) + 2-host contention (S3).
2. Real provider credential isolation: re-run the same procedure on a host that holds credentials.
3. For OCI/Linux operational acceptance, use the same procedure as-is under separate approval.

## Reproduction

```bash
limactl start kc-isolation-20261111
limactl shell kc-isolation-20261111 -- sudo -u kcowner bash -lc \
  'cd /srv/kc-src && PATH=/usr/local/go/bin:$PATH go test ./internal/hostbridge/... ./internal/delivery/journal/...'
```
