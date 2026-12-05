## What

<!-- One or two sentences: the user-visible change. -->

## Why

<!-- The failure mode, audit finding, or linked issue. -->

## Verification

The `verify` check runs the format/vet/unit, docs and policy suites, a macOS
cross-vet and the Linux ARM64 build on every PR. It does not cover browsers,
devices, providers or a macOS GUI. Paste local evidence for the exact HEAD you
are asking to merge, especially for those.

- [ ] `verify` check is green on `<sha>`
- [ ] `./verify.sh --suite unit` (or the narrowest affected suite) when the change is not fully covered by CI
- [ ] Manual acceptance (browser, device, provider, OS) — command, environment, result

### Result

```
<commands and final result>
```

## Risk / rollback

<!-- What could break, and how to revert. -->
