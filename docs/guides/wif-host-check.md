---
status: partial
owner: delivery
---

# OpenAI WIF check for a registered host

`kc auth wif-check` uses the short-lived OpenAI token issued to an approved GitHub Actions or
OCI Compute workload to retrieve the metadata of one registered model. Pin the SHA-256 of the
registration file and the SHA-256 of the verified `kc` binary in the approved workload's
execution configuration. The registration file is a `0600` regular file owned by the workload
account, placed at a path other accounts cannot write. If you recompute the registration hash
from job inputs and use that as the approved value, the file's provenance cannot be verified.

```bash
kc auth wif-check --registration /absolute/path/registration.json \
  --registration-sha256 "$APPROVED_WIF_REGISTRATION_SHA256"
```

The registration JSON requires the following six fields.

| Field | Value |
| --- | --- |
| `v` | the integer `1` |
| `provider` | `github-actions-wif` or `oci-instance-wif` |
| `delivery_toml` | a string containing the entire [Delivery profile TOML](delivery-plan.md) |
| `model` | the OpenAI model ID whose retrieval is approved |
| `approved_until` | RFC 3339 instant when the job approval expires |
| `binding` | the per-provider object below |

GitHub's `binding` contains `Profile`, `Audience` and `Binding`. `Binding` contains
`ProviderAlias`, `ServiceAccountAlias` and `Mapping`, and `Mapping` contains `ProviderID`,
`ServiceAccountID`, the numeric `RepositoryID` and `RepositoryOwnerID`, `WorkflowSHA` and
`Subject`. Grant `id-token: write` to the approved `workflow_dispatch` job.
[GitHub host contract](../contracts/github-openai-wif-v1.md)

OCI's `binding` contains `Profile`, `TenancyAlias`, `InstanceAlias`, `IdentityDomainAlias`,
`ProviderAlias`, `ServiceAccountAlias`, `Region`, `IdentityDomainEndpoint`, `Issuer`,
`Audience`, `TenancyOCID`, `InstanceOCID`, `DomainID`, `ProviderID` and `ServiceAccountID`. Run
it on a registered commercial OC1 Compute instance.
[OCI host contract](../contracts/oci-openai-wif-v1.md)

Do not put tokens or API keys in the registration object. The success JSON records the
registration file hash, the provider, the model ID, the HTTP status and the expiry of the
exchanged credential. This result verifies permission to retrieve that model's metadata.
Permission for model inference and the actual server rejection after the token expires are
separate operational verification items.
[OpenAI model retrieval contract](https://developers.openai.com/api/reference/resources/models/methods/retrieve)
