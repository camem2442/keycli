## What

<!-- One or two sentences: the user-visible change. -->

## Why

<!-- The failure mode, audit finding, or linked issue. -->

## Verification

This repository has no merge-blocking CI: the only workflow job is intentionally
disabled for public self-hosted execution, and `main` is unprotected. Paste
evidence for the exact HEAD you are asking to merge.

- [ ] `./verify.sh --suite unit` (or the narrowest affected suite) on `<sha>`
- [ ] `go test -tags=kc_testhooks ./...` when a shared package changed
- [ ] `GOOS=linux GOARCH=arm64 go build ./...`
- [ ] Manual acceptance (browser, device, provider, OS) — command, environment, result

### Result

```
<commands and final result>
```

## Risk / rollback

<!-- What could break, and how to revert. -->
