---
status: accepted
date: 2026-12-05
---
# 0007 — The file store keeps secret values as opaque bytes

## Context

- The `backend.Backend` contract handles values as `[]byte`. But the default `file` store (`~/.kc/store.age`) put values in a JSON **string** field (`"value"`).
- `encoding/json` replaces invalid UTF-8 bytes in a string field with U+FFFD. Non-text values such as DER private keys, certificates and encrypted blobs are silently corrupted during storage.
- In the 2026-12-05 passkey acceptance, a private key changing from 138 bytes to 229 bytes broke login, and this code path was the cause. The workaround at the time was wrapping the key as Base64 text in the passkey layer, which was not a root fix but a workaround by one consumer.
- The keychain uses hex and external backend plugins use `value_base64`, yet **the default path was the weakest**.

## Decision

1. Add `value_b64` (standard Base64) to `secretRecord`, and **new writes always use only this field.**
2. `value` is read only as the plaintext compatibility field written by older builds. Nothing writes it anymore.
3. `Get` Base64-decodes `value_b64` when present, and otherwise reads `value` as UTF-8 bytes. If the Base64 is corrupt it **fails with an error** instead of substituting an empty value.
4. The store-level contract is "secrets are opaque bytes". Consumer-specific encodings (such as the passkey Base64 wrapping) can stay separate from the store contract.

## Outcome

- Existing text items keep reading without migration. From the next overwrite they are stored as `value_b64`.
- New binary secrets round-trip without corruption (`TestFileStoreRoundtripBinaryValue`).
- Past values that are already corrupted cannot be recovered. Those items must be set again.
- The JSON storage format becomes harder for humans to read, but the store is age ciphertext anyway, so readability was never part of the contract.
