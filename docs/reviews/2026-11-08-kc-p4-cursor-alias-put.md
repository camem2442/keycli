# P4 — Real PUT verification via Cursor alias (2026-11-08, macOS)

Scope: whether `kc push cursor` **resolves a name designated as an alias to the canonical name** and
actually PUTs it, and whether checking the list and deletion round-trip as well. Closes the "only alias dry-run confirmed" gap left over from v0.7.0.

- Binary: `kc version v0.7.2-44-g0c94333 (0c94333)`
- Environment: Cursor Cloud env `52cae156-cf87-11f1-89ee-7aa6f0729b11`
- Value: **synthetic** (`pilot-alias-<epoch>`), not a real credential
- Canonical name: `kc_pilot_alias_target` / alias: `kc_pilot_alias`

## Method

1. Store the synthetic secret under the canonical name (`kc set --no-verify`).
2. Add only `kc_pilot_alias_target = ["kc_pilot_alias"]` to `[alias]` in a copy of the live config and
   branch it via `KC_CONFIG` (the canonical config is not changed).
3. `kc push cursor --dry-run` with the alias → confirm the resolved name.
4. **Real PUT** with the same alias.
5. Confirm the name via the list API (values are not read).
6. After `DELETE`, confirm it disappeared from the list.
7. Delete the local synthetic secret and the temporary config.

## Results

| Step | Result |
| --- | --- |
| dry-run resolution | `kc: [dry-run] cursor push kc_pilot_alias_target → env 52cae156…` |
| Real PUT | exit **0** |
| List query | `['kc_pilot_alias_target']` — **the canonical name, not the alias** |
| DELETE | HTTP **200** |
| List after deletion | `still_present=False` |
| Local cleanup | `kc rm` exit 0, temporary config removed |

Key point: the PUT name is `kc_pilot_alias_target`, not `kc_pilot_alias`. In other words, the push path
uses the resolver's canonical name.

## Limits

- Single environment (1 env), 1 synthetic value. `--repos` scope restriction, `secret_name_ambiguous`, and the limit (1000) path are **NOT VERIFIED**.
- Deletion was performed by calling the API directly, not a CLI command (there is no DELETE in `kc push`). The delete permission and path were confirmed this time, but are not in the `kc` command surface.
- Actual injection in the Cursor Cloud GUI (exposing environment variables when the agent runs) is **NOT VERIFIED**.

## Status

| Item | Status |
| --- | --- |
| alias → canonical resolution (push path) | **COMPLETE** |
| Real PUT → list → DELETE round-trip | **COMPLETE** |
| Scope restriction, conflict, limit, GUI injection | **NOT VERIFIED** |
