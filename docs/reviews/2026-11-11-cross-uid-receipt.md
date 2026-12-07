---
status: historical
owner: delivery
last_verified_commit: bf7a8b3ea50844b5312d1abfddf10ad982a16af7
---

# S1 — Cross-UID isolation receipt (PASS)

Verified with **real kernel UIDs** on the approved new Lima VM. This was the item that was
impossible locally on the Mac because there is no peer UID execution privilege.

## Execution environment

| Item | Value |
|---|---|
| VM | `kc-isolation-20261111` (Lima 2.2.1, `vz`, aarch64) |
| Guest | Ubuntu 26.04 (resolute), kernel `7.0.0-34-generic` |
| Resources | 1 CPU / 1 GiB / 8 GiB (sparse) |
| Accounts | `kcowner` uid **1000**, `kcpeer` uid **1001** (created inside the VM) |
| Host | macOS 27.2, no peer UID execution privilege (`sudo -n` unavailable) |

## Experiment 1 — POSIX canary (two real users)

| Check | Result |
|---|---|
| `P1` owner (`kcowner`) reads canary | **PASS** |
| `N1` peer (`kcpeer`) reads canary | **DENIED** (`Permission denied`) |
| `N2` peer directory listing | **DENIED** |
| `N3` peer writes to journal directory | **DENIED** |
| `N4` symlink (`/tmp/kc-canary-link` → canary) bypass | **DENIED** |
| `N5` canary string absent from peer output | **PASS** |
| peer process real UID | **1001** (`kcpeer`) |

Permissions: directory `0700 kcowner`, file `0600 kcowner`.

## Experiment 2 — standard harness (`scripts/isolation-canary.sh --execute`)

```
cross_uid_read               PASS
cross_uid_directory_listing  PASS
canary_absent_from_output    PASS
same_uid_boundary            APPLICATION_LEVEL_ONLY
status=PASS scope=cross-uid-read-only
```

The harness does not read the real user Keychain, `~/.kc`, or provider tokens, and uses only a synthetic canary. Inside the VM, `sudo -n -u nobody` works, so `--execute` functioned as-is.

## Experiment 3 — unauthorized access to the journal root

| Check | Result |
|---|---|
| `kcowner` appends to journal root (`0700`) | **PASS** |
| `kcpeer` append | **DENIED** |
| `kcpeer` mkdir | **DENIED** |
| `kcpeer` read | **DENIED** |
| `kcpeer` chmod | **DENIED** |

## Gate

```
CROSS_UID_SECRET_ISOLATION = PASS  (scope: kc-isolation-20261111)
CROSS_UID (mac-local)      = NOT_APPLICABLE (no peer UID privilege)
```

## Honest scope

- This shows that, **inside the VM**, separate UIDs cannot access each other's files.
- The Mac host (where the agent actually runs) is still a single UID, and isolation in that environment is
  `NOT_VERIFIED`. The VM result is not carried over to the Mac.
- No provider credentials were used (0 mutations, 0 GETs).

## Reproduction

```bash
limactl start kc-isolation-20261111
limactl copy scripts/isolation-canary.sh kc-isolation-20261111:/tmp/
limactl shell kc-isolation-20261111 -- sudo bash /tmp/isolation-canary.sh --execute
```
