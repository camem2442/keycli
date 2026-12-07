---
status: accepted
date: 2026-10-24
---
# 0003 ai-core keychain read adapter

Reads are **read-only** and follow the same rules as ai-core `keychain.py`. Legacy items are not migrated automatically.

## kc name → lookup

| kc name | Meaning |
|---|---|
| `openai` | provider `openai`, slot 1 (primary) |
| `groq#3` | provider `groq`, slot 3 (`groq_api_key_3`) |

Only the providers `gemini`, `groq`, `cerebras`, `openai` and `anthropic` are resolved through ai-core.

## Keychain (read)

- Service: `local.study.ai.<provider>` (lowercase provider)
- Account: slot 1 → `<provider>_api_key`, then `<provider>_api_key_1`; slot n (2–10) → `<provider>_api_key_<n>`
- Legacy (gemini, groq): `local.study.lecturetranscriber.<provider>`, account `<provider>_api_key` or `<PROVIDER>_API_KEY`
- Call: `security find-generic-password -s SVC -a ACCT -w` (secrets never go into argv; kc uses stdin/`RunWithStdin` with no `-w` value)
- exit 44 → not found (exit 2). Other failures → read error (exit 1 or 3). With `AI_CORE_NO_KEYCHAIN=1`, keychain lookup is skipped.

## Environment variables (same priority as ai-core)

1. `<PROVIDER>_API_KEYS` (comma-separated, first value)
2. `<PROVIDER>_API_KEY`

## kc-only write namespace

Human-facing `set`/`rm` use only the `kc.secret.<name>` service (ai-core `local.study.ai.*` is rejected).

## Tuning

The provider list and prefix can be changed via `service_prefix` under `[backend.work]` and a config extension (M2).
