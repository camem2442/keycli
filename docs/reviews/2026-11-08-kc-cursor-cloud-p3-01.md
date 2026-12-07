# KC-CURSOR-CLOUD-P3-01 — Cursor Cloud pilot receipt review (2026-11-08)

- Gate: `KC-CURSOR-CLOUD-P3-01`
- Execution: Cursor Cloud, Linux VM (`cursor`, kernel 6.12.113+, x86_64)
- Binary: release `v0.7.2` / `kc-linux-amd64`
- Repository: `camem2442/keycli`
- Verdict: **PASS** (within the allowlist contract scope) — however, the two items below remain **NOT VERIFIED**

## 1. Submitted receipt

```json
{
  "head_sha": "167814a5f35567888240a347a19637c92dc3e933",
  "pin_sha": "043029f",
  "pin_match": false,
  "worktree_clean": true,
  "release_tag": "v0.7.2",
  "binary_sha256": "3702c11070bc4c53975b5e75eb85ff7d17cb45974e06581f541276c17ab7c458",
  "checksum_verified": true,
  "policy_digest": "sha256:9c9b1ef17b5fbde400d7f5da0e0e9b89c8165c42bbeee71009dd323e92045ade",
  "cases": [
    {"id": "A_allowed",   "name": "kc.policy.pilot",   "exit": 0, "child_ran": true},
    {"id": "B_forbidden", "name": "kc.policy.blocked", "exit": 5, "child_ran": false},
    {"id": "C_missing",   "name": "kc.policy.absent",  "exit": 2, "child_ran": false}
  ],
  "leak_check": {"synthetic_value_in_output": false, "synthetic_value_in_audit": false},
  "audit": {"records": 7, "outcomes": ["denied", "notfound", "ok"]},
  "cleanup": {"names_removed": true}
}
```

## 2. Independent confirmation

| Item | Method | Result |
| --- | --- | --- |
| `binary_sha256` | Downloaded the published `SHA256SUMS` directly and compared | **Match** — `3702c110…c458` |
| `release_tag` asset presence | `gh release view v0.7.2` | `kc-linux-amd64`, `SHA256SUMS` present |
| 3 cases | Compared receipt values with the prompt's expected values | A(0,true) / B(5,false) / C(2,false) **match** |
| audit outcome set | Expected `ok`/`denied`/`notfound` | **Match** |
| `policy_digest` | Recomputed allow-line normalization several ways | **Reproduction failed (NOT VERIFIED)** |
| `head_sha` | Compared against repository history | `167814a` = main before PR #30. Four commits behind `043029f` |

`dist/SHA256SUMS` (a local build artifact) and the published copy differ in value. This review was based on the **published release assets**.

## 3. Interpretation

- A/B/C confirm the core of the policy contract as-is: allow runs the child, while **deny (5) and missing (2) do not run the child**.
- Only synthetic secrets were used, and it was reported that the values did not remain in output or audit.
- `v0.7.2` is a binary from before the `deny` feature, so this PASS is limited to the **allowlist contract**.

## 4. NOT VERIFIED left open

1. **`policy_digest` not reproducible** — the receipt's hash could not be recomputed from the allow lines. The ambiguity in the prompt's "sorted lines" definition may be the cause. Printing the hash input as-is would close this.
2. **`pin_match=false`** — the repository was checked out at `167814a` rather than `043029f`. Since this pilot uses only the release binary the result is unaffected, but the receipt cannot be tied to a source commit.
3. Concurrent multi-agent application, the `deny` feature, real provider credentials, `kc push`, and Cloudflare changes — all **NOT VERIFIED**.

## 5. Verdict

| Item | Value |
| --- | --- |
| Gate | **PASS** (allowlist contract, single Linux VM) |
| Scope | Synthetic secrets, `kc exec --require --only` 3 cases |
| Remaining confirmation | `policy_digest` reproduction, `pin_match` alignment, separate round for `deny` |
