---
status: accepted
date: 2026-10-24
---
# 0002 M1 implementation notes

## config defaults

Even with `env` in `order`, the env backend was not instantiated when there was no `[backend.env]` entry. The default config now declares a backend of type `env`.

## keychain write namespace

ai-core items (`local.study.ai.*`) are read-only. Human-facing `set`/`rm` write only to the `kc.secret.<name>` service. Reads try both `local.study.ai.<name>` and `kc.secret.<name>`. macOS `security` behavior is **NOT VERIFIED**.

## age file key (macOS)

Linux supports only `KC_KEY`. Reading the age key from the macOS keychain is **DEFERRED** in M1 (**NOT VERIFIED**).

## link command

Excluded from the CLI as a roadmap M2 item. Only the keychain backend is in M1.
