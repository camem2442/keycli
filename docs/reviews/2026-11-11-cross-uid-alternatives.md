---
status: historical
owner: delivery
---

# Survey of cross-UID verification alternatives (Q2)

> **Follow-up (2026-11-11):** the user allowed a new Lima VM, and it **PASSED with real kernel UIDs**
> on `kc-isolation-20261111` ([S1 receipt](2026-11-11-cross-uid-receipt.md)).
> The analysis below remains as the answer to "is this possible locally on the Mac without creating an account".

Question: can cross-UID isolation be safely verified on this Mac **without creating a separate macOS account**?

Conclusion: **No.** Producing a kernel-enforced UID boundary requires running as a different UID, and
that privilege does not exist in this environment. The apparent alternatives are not actual boundaries.

## Measured environment

| Item | Observation |
|---|---|
| Current user | `k` (uid 501) |
| Local account list | `daemon`, `k`, `nobody`, `root` — **only 1 regular user account** |
| `sudo -n` | `sudo: a password is required` (not passwordless) |
| macOS | 27.2 (build 26B123) |
| `sandbox-exec` | present. `(allow default)` works; `(deny default)` gives `execvp ... Operation not permitted` |
| Lima | `limactl` installed, **`study-apps-ci` VM is Running** (owned by another project, aarch64, 2CPU/2GiB) |

## Verdict per candidate

| Candidate | What it actually proves | Verdict | Reason |
|---|---|---|---|
| Add a regular standard account | A real kernel UID boundary | **Not possible (this scope)** | Account creation requires admin authentication, forbidden in this work |
| `sudo -u nobody` | Real UID boundary | **Not possible** | No passwordless sudo |
| `sandbox-exec` profile | Path/behavior restriction of the running process | **Unsuitable (not a boundary)** | A profile only takes effect if **the runner applies it**. A compromised agent can simply run without the profile, and since it is the same UID it reads the files anyway |
| Keychain `-T` ACL | Per-item app access restriction (+ user prompt) | **Partial** | Applies only to keychain items. Cannot protect provider tokens delivered via env/file, and depends on prompts so it is unsuitable for automated verification |
| `security create-keychain` temporary keychain | An isolated test store | **Valid as a tool** | Creating/deleting a temporary file keychain does not touch the real user keychain (measured: create/delete exit 0). However, it does not prove a UID boundary |
| Flip3 PRoot | Virtualized UID | **Unsuitable** | Not kernel UID isolation (the same as the user's point). For writer-conflict and restart verification only |
| Create a new Lima VM | Real Linux UID boundary | **Executed (PASS)** | Downloads a ~600MB image, 8GiB sparse. No admin privilege required |
| Existing `study-apps-ci` VM | Linux UID boundary | **On hold** | Owned and operated by another project. Use requires owner approval |

## What the measurements confirmed

```
owner=k uid=501  file_owner=k  mode=600
same-UID read: READ_ALLOWED          ← no isolation (of course)
sandbox-exec (deny default): execvp denied, exit 71
sandbox-exec (allow default): hi
security create-keychain (temp): exit 0, delete-keychain: exit 0
```

That is, **with the same UID the canary can be read as-is**, and the sandbox only takes effect
"when we launch the child process under that profile". This is an execution wrapper, not agent isolation.

## Recommended order (by cost and privilege)

| Rank | Method | Required privilege | Cost | Residual risk |
|---|---|---|---|---|
| 1 | User (admin) creates 1 standard account → run the canary in a separate session | 1 admin approval | 0 | None (real UID boundary) |
| 2 | New Lima VM (`vz`, Debian/Ubuntu) → different UIDs inside the VM | No admin needed | Image download, disk | Host↔VM boundary needs separate confirmation |
| 3 | Reuse the existing `study-apps-ci` VM | Owner approval | 0 | Risk of interference with another runner's state |
| 4 | Flip3 (PRoot) | None | 0 | **Not UID isolation** — for writer contention only |

## Immediately runnable alternative verification (not a boundary, auxiliary)

- `scripts/isolation-canary.sh` remains valid as-is. As soon as peer UID execution permission exists,
  a single `--execute` yields PASS/FAIL.
- Item ACL behavior can be experimented with using a `security` temporary keychain, but this is app-level
  protection and is not promoted as UID isolation evidence.

## Verdict

```
CROSS_UID_SECRET_ISOLATION = NOT_VERIFIED
reason = no permission to execute as a separate UID (account creation and sudo policy changes are out of scope)
next condition = 1 standard account (admin approval) or a new Lima VM
```

Account creation or sudo policy changes were **not performed automatically**, and will not be
performed within this work scope going forward either. If the user approves, it closes immediately with `isolation-canary.sh --execute`.
