---
status: historical
owner: delivery
last_verified_commit: cf972bb
---

# S4 — Isolated Gateway host acceptance (2026-11-11)

Configured the existing Lima VM as a Gateway-dedicated Linux execution environment and
measured isolation, recovery and bypass possibilities with a synthetic provider.

Baseline: keycli `cf972bb` (tree `be33d2a6`), workspace-infra `8ee9558`.
VM: `kc-isolation-20261111` (Ubuntu 26.04 aarch64) — **restored to Stopped** after the work.

## S4-A — Trust boundary audit

| Layer | Actual authority | Basis for verdict |
|---|---|---|
| Guest unprivileged UID (`kcpeer` 1001) | No service file access, no sudo, no process signalling | S4-E |
| Guest service UID (`kcgw` 999) | Owns journal, credential, claims | systemd `User=kcgw` |
| Guest root | Full access | `sudo -n id -un` → root |
| Mac VM owner (= Mac agent UID) | **Equivalent to guest root** (`limactl shell … sudo`), direct disk image read | Bypass paths below |
| Mac administrator | Same + Lima install/config changes | Out of scope |
| Remote writer (Flip3) | HMAC-signed requests only | S4-C |

Observations:

```
~/.lima/kc-isolation-20261111        drwx------ k
~/.lima/kc-isolation-20261111/disk   -rw-r--r-- 8589934592 (8 GiB, readable by Mac user)
guest mounts                          /Users/<user> (virtiofs, ro)
guest sudoers                         k ALL=(ALL) NOPASSWD:ALL
```

## S4-B — Gateway service

| Item | Value |
|---|---|
| Unit | `/etc/systemd/system/kc-gateway.service` (enabled) |
| Run UID | `kcgw` (999), non-root |
| Listen | `127.0.0.1:18091` (loopback only) |
| State | `StateDirectory=kcgw`, `StateDirectoryMode=0700`, `UMask=0077` |
| Hardening | `NoNewPrivileges=yes`, `ProtectSystem=strict`, `ProtectHome=yes`, `PrivateTmp=yes`, `PrivateDevices=yes`, `ProtectKernel*=yes`, `RestrictSUIDSGID=yes`, `LockPersonality=yes`, `CapabilityBoundingSet=` (empty), `RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX` |
| Data | `/var/lib/kcgw/{journal (0700), cred (0700), claims.db (0600), ledger.jsonl, session.key}` all owned by kcgw |
| Credential | `cred/provider.token` 0600 kcgw, **synthetic value only** |

Finding: when the temporary (fault) unit was started without `StateDirectoryMode`, `/var/lib/kcgw`
was relaxed to 0755 and a peer could read `claims.db`. It was immediately restored to `0700`/`0600`,
retested, and the block was confirmed. The mode must also be specified on temporary units.

## S4-C — Remote writer regression (Mac + Flip3 → VM)

| Scenario | Result |
|---|---|
| Mac → VM (via tailnet relay) | `200 APPLIED` |
| Flip3 → VM single | `200 APPLIED` |
| Flip3 resend of the same mutation | `200 DUPLICATE` (0 calls) |
| Barrier (Mac+Flip3 simultaneous, 194ms apart) | `APPLIED` 1 + `DUPLICATE` 1, ledger +1 |
| Relay tampering (target digest changed, signature kept) | **`401 UNAUTHENTICATED`** |

Transport structure: `Flip3/Mac → tailnet HTTPS(8462) → Mac portbridge relay → Lima port-forward → VM gateway`.
The Mac relay is not trusted, and body tampering is rejected by the HMAC. TLS terminates at the Mac relay,
and the VM segment is loopback plaintext but does not leave the tailnet.

## S4-D — Crash / recovery

| Step | Observation |
|---|---|
| Lost response after provider apply (`-fail-after-apply`) | `UNKNOWN_EFFECT`, provider once, ledger 1 |
| Same mutation after unit restart | `DUPLICATE`, provider **0**, ledger 1 retained |
| Explicit `-reconcile` (ledger proof) | `OBSERVED_APPLIED` |
| Automatic redispatch | **0** |

## S4-E — Isolation negative tests

| Target | Result |
|---|---|
| `kcpeer` → `cred/provider.token` | Permission denied |
| `kcpeer` → `journal/` | Permission denied |
| `kcpeer` → `claims.db` (after 0600 restore) | Permission denied |
| `kcpeer` → `session.key` | Permission denied |
| `kcpeer` journal write | Permission denied |
| `kcpeer` sudo | Denied |
| `kcpeer` → gateway process `kill -0` | Operation not permitted |
| Synthetic token in logs | 0 occurrences |
| Service process UID | `kcgw` |

## Q1 — Bypass paths for the Mac host owner (exhaustive)

| Path | Possible | Result |
|---|---|---|
| `limactl shell <vm> -- sudo cat /var/lib/kcgw/cred/provider.token` | **Possible** | The synthetic token was actually read |
| Direct read of `~/.lima/<vm>/disk` (8 GiB, 0644) | **Possible** | Guest FS and credentials extractable offline |
| Modify `~/.lima/<vm>/lima.yaml` then restart (add a mount) | Possible | Injects host paths into the guest |
| Guest login with `~/.lima/<vm>/ssh/key` | Possible | Guest user `k` = passwordless sudo |
| Guest→host read through the host home mount (`/Users/<user>`, ro) | Possible (read) | Host files exposed |
| Guest → host write | Not possible | Mount is ro |
| Network path (port forward) bypass | Limited | loopback forward only, gateway authentication retained |

**Conclusion:** `MAC_HOST_OWNER_ISOLATION = NOT_VERIFIED`. An agent running as the same UID
as the Mac user is equivalent to guest root via `limactl` and the disk image. Lima is suitable as a
**development and verification Gateway**, but it is not a boundary that protects real provider
tokens from an adversarial same-UID process.

## Q2 — OCI free VM vs Lima

| Item | Lima (current) | OCI Always Free VM |
|---|---|---|
| Guest UID isolation | PASS | PASS (same kernel mechanism) |
| Bypass by Mac same-UID agent | **Possible** (limactl, disk) | **Blocked** — no local disk access path |
| Credential storage location | Image on the Mac disk | Remote block volume |
| Tenancy admin bypass | Not applicable | Possible (detached volume/console) — **different trust boundary**, separate from the Mac agent |
| Cost | 0 | 0 within Always Free (A1/E2 availability-dependent) |
| Acquisition difficulty | Immediate | History of Osaka A1 stock shortage |
| Operational burden | Stops on Mac reboot | Always on, patching and monitoring required |
| Network | Lima port-forward + tailnet | Joins the tailnet directly |
| Suitable use | Development and verification, protocol regression | **Operational acceptance candidate** |

Judgment: OCI actually removes the core threat of "isolation from the Mac agent". However,
the tenancy administrator (the user themself) still holds a higher privilege, and this must be
documented as a separate trust layer. Without free capacity, the S4 verdict is not promoted to
OCI and stays `BLOCKED(environment)`.

## Verdict

```
LINUX_GUEST_UID_ISOLATION      PASS
GATEWAY_SERVICE_ISOLATION      PASS
GUEST_CREDENTIAL_ISOLATION     PASS
MAC_HOST_OWNER_ISOLATION       NOT_VERIFIED
CROSS_HOST_PROTOCOL_FENCING    PASS  (regression through VM gateway)
CROSS_HOST_EFFECT_FENCING_SYNTHETIC PASS
GATEWAY_BYPASS_RESISTANCE      PARTIAL (other UIDs blocked / host owner bypass possible)
JOURNAL_CRASH_RECOVERY         PASS
UNKNOWN_EFFECT_RECOVERY        PASS
PRODUCT_CREDENTIAL_ISOLATION   NOT_VERIFIED
TRUSTED_HOST                   SOURCE_PARTIAL
PROVIDER_LIVE                  NOT_VERIFIED
```

## S5 entry conditions

1. To close `MAC_HOST_OWNER_ISOLATION`, move the Gateway **outside the Mac** (OCI or an independent host)
   and keep credentials only on that host.
2. Re-run S4-C/D/E unchanged on that host and bind the evidence to the new HEAD.
3. Until then, do not declare operational v0.10.0. Only a development RC (provider disabled) may be reviewed.

Private environment identifiers in this record are masked as `100.x.y.z`, `<tailnet-device>` and `/Users/<user>`. Observed results, dates and decisions are unchanged.
