---
status: current
---
# Secret file delivery to HostLink (integration contract v1)

KeyCLI owns credential storage and injection. It does **not** own HostLink's
SSH private-key registry or add a generic secret-to-file command. The supported
integration for a host that requires a 0600 private-key file (HostLink scope
`identity_file` + `identity_sha256`) is:

1. store the key with `kc set NAME --kind key --no-verify < keyfile`;
2. resolve and inject it with `kc exec --only NAME --require -- ...`;
3. let an operation-owned launcher write the file from the injected env value;
4. start HostLink against that file, without HostLink calling or supervising
   `kc`.

## Launcher obligations

- Use a fresh operation-owned directory (0700) and do not reuse a work directory.
- Create the key file with `umask 077` or equivalent exclusive 0600 creation;
  refuse symlinks, existing files and multi-link targets.
- `kc set` removes one trailing newline from piped stdin. An OpenSSH private key
  needs its final newline, so the launcher must write `printf '%s\n'` (or the
  intended exact byte form) and compute `identity_sha256` over the bytes actually
  written to disk, not over the stored value.
- Keep the file for only the request lifetime and remove it with the work
  directory after the child exits. Revoke the stored copy with `kc rm NAME`.
- `--require` prevents starting the child when any named secret is missing or
  denied. The child receives the value as an environment variable for its
  lifetime; the same-UID exposure limits in [security model](security-model.md)
  still apply.

## Non-goals

- No `kc exec --secret-file`/`kc secret-file` or alternate credential store is
  introduced solely for HostLink. If a future owner needs KeyCLI-managed file
  creation, it must be a separate bounded contract with fail-closed path,
  permission, byte-semantics, and cleanup tests.
- KeyCLI does not configure sshd, register public keys, or manage HostLink
  scopes and profiles. `kc exec` writes no files and gives no file-mode or
  cleanup guarantee.

HostLink's concrete wrapper example and L1 measurement are maintained in its
[KeyCLI identity delivery guide](https://github.com/camem2442/hostlink/blob/main/docs/guides/keycli-identity-delivery.md).
Source/unit evidence is not real-device HostLink acceptance.
