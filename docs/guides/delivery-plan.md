# Delivery Plan

`kc delivery plan --profile NAME [--config PATH] [--json]` checks the target and scope of a
credential delivery request locally. Profile names must match exactly. The default file is
`~/.config/kc/delivery.toml`. Write it as a regular file and apply `chmod 600`. The file size
limit is 1 MiB. `--config` specifies the Delivery file path. The existing `KC_CONFIG` is used
only for KeyCLI aliases and policy metadata.

```toml
schema_version = 1

[profiles.cloudflare_dev]
provider = "cloudflare-workers"
account_alias = "fixture-account"
worker = "fixture-worker"
environment = "staging"
source = "fixture_source"
destination = "FIXTURE_DESTINATION"
effect = "inactive-version"

[profiles.github_openai]
provider = "github-actions-wif"
repository = "example/fixture"
ref = "refs/heads/main"
workflow_ref = "example/fixture/.github/workflows/probe.yml@refs/heads/main"
environment = "ci"
audience = "https://api.openai.com/v1"
wif_provider_alias = "github-fixture"
service_account_alias = "ci-fixture"

[profiles.oracle_ci]
provider = "oci-instance-wif"
tenancy_alias = "fixture-tenancy"
instance_alias = "fixture-instance"
identity_domain_alias = "fixture-domain"
wif_provider_alias = "oci-fixture"
service_account_alias = "oci-service"
```

The file records only the target and aliases. Plan reads the configuration without
initializing an App or Resolver. It checks every field of the profile and the per-provider
scope, and resolves the Cloudflare source with the existing KeyCLI alias rules. If a source is
rejected by a mandatory policy or an alias is ambiguous, it exits with an error.

`v` in the JSON is 1. `plan_id` is the digest of the normalized output including the target,
effect and policy metadata. `static_validation` is the configuration check result and
`remote_verification` is `NOT VERIFIED`. `unverified` marks the items that need follow-up
observation, such as the real identity, provider capabilities and permissions.
`authoritative`, `acceptance_claim` and `authorizes_execution` are always false.

Creating a plan exits 0, usage or profile selection errors exit 64, and configuration read,
validation or policy pre-check errors exit 1.

GitHub Actions Secret delivery is planned with a `github-actions-secret` profile, separate from
WIF. In that case the expected effect is `immediate-secret-update`.

```toml
[profiles.github_org_secret]
provider = "github-actions-secret"
scope = "organization"
organization = "example"
selected_repository_ids = [19, 2]
source = "fixture_credential"
destination = "FIXTURE_DESTINATION"
effect = "immediate-secret-update"
```

`scope = "repository"` requires `repository = "example/fixture"`. `scope = "environment"` adds
`environment` in the same repository. `scope = "organization"` requires an organization and one
or more distinct positive repository IDs. You cannot mix scopes or select the whole
organization. The actual binding of account, repository and environment, and the Secret write,
are verified in the later authentication and execution stages.

## GitHub Actions WIF synthetic claim check

Check the claim conditions of a GitHub Actions WIF profile with `kc auth probe --profile github_openai --offline --claims fixture.json [--config PATH] [--json]`. `fixture.json` is a hand-made synthetic JSON as below; store it as a regular file and apply `chmod 600`.

```json
{
  "iss": "https://token.actions.githubusercontent.com",
  "aud": "https://api.openai.com/v1",
  "repository": "example/fixture",
  "ref": "refs/heads/main",
  "workflow_ref": "example/fixture/.github/workflows/probe.yml@refs/heads/main",
  "environment": "ci",
  "event_name": "workflow_dispatch"
}
```

If all 7 string claims match, it exits 0. `claims_matched` in the JSON output is true and
`authentication` is `NOT VERIFIED`. If the fixture is malformed or a value does not match, it
exits 1 and does not print the input values in the error. This path only compares synthetic
claims; signature verification, token exchange and use are separate real acceptance items.

## Execution boundary of an approved host

A GitHub WIF registered host binds the profile alias and audience, the OpenAI mapping ID, the
GitHub repository/owner ID, the workflow SHA and the exact subject. It requests a token in the
OIDC environment of the approved GitHub Actions job, confirms the returned claims, and then
uses the official OpenAI HTTP exchange. A failed exchange does not fall back to a long-lived API
key. Tokens and absolute expiry instants are kept only in process memory. See the
[host registration and execution contract](../contracts/github-openai-wif-v1.md).

A GitHub Secret write re-confirms the immutable ID matching the scope, encrypts with the scope's
public key using sealed-box, and attempts a single PUT. An organization write proceeds only when
it has looked up that the selected repository IDs belong to the approved organization. GitHub's
name-based write paths offer no CAS guarantee, so the host controls concurrent changes.

The host executor links every writer of the same target to the same journal. It attempts the
effect only after `INTENT_WRITTEN` and `DISPATCHED` are synchronized. A lost response or an
interruption stays `UNKNOWN_EFFECT` and blocks new operations on the same target.
`ACKNOWLEDGED` is the provider response status. Independent acceptance of the secret value
delivery is confirmed with separate evidence. Journal reconciliation requires a read-only
observation bound to the same operation and target.

`kc delivery status --operation-id ID [--json]` reads the local state from
`~/.kc/delivery-journal`. The CLI's plan, probe and status are local query paths. Real
operational acceptance that links the trusted host's authority verification with provider
verification is separate.
