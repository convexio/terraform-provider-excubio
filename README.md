# terraform-provider-excubio

The OpenTofu and Terraform provider manages Hub access and Cloud
teams, their members, rotations and hub registrations, with people and
the tenant as data sources. Its documentation is in [docs](docs/index.md)
in the registry's layout; [examples/tenant](examples/tenant/main.tf) takes
a tenant from nothing to an enrolled hub and someone on call. It is
released with Excubio and follows the Hub and Cloud APIs of the same version
(`docs/api/hub.yaml` and `docs/api/cloud.yaml`). It has the same licence as
Excubio.

## Boundary

Configure Cloud, Hub or both. Hub specs use change sets and approvals.
Import Hub service accounts and role bindings by UUID, and persistent
service-account tokens by `<service_account_id>/<token_id>`. The ephemeral
token variant revokes on Close after use in each plan or apply.

| Resource / data source | API |
|---|---|
| [`excubio_hub_service_account`](docs/resources/hub_service_account.md) | `createServiceAccount`, `getUser`, `deleteServiceAccount` |
| [`excubio_hub_role_binding`](docs/resources/hub_role_binding.md) | `createRoleBinding`, `getRoleBinding`, `deleteRoleBinding` |
| [`excubio_hub_service_account_token`](docs/resources/hub_service_account_token.md) | `createApiToken`, `listApiTokens`, `revokeApiToken` |
| [`excubio_hub_service_account_token`](docs/ephemeral-resources/hub_service_account_token.md) (ephemeral) | `createApiToken`, `revokeApiToken` |
| `excubio_team` | `createTeam`, `getTeam`, `updateTeam`, `deleteTeam` |
| `excubio_team_members` | `setTeamMembers`, `getTeam` |
| `excubio_rotation` | `createRotation`, `getRotation`, `replaceRotation` (`If-Match`), `deleteRotation` |
| `excubio_hub` | `createHub`, `getHub`, `updateHub`, `issueEnrolmentToken`, `revokeHub` |
| `excubio_person` | `searchPeople` |
| `excubio_tenant` | `getTenantSettings`, `listSenderNumbers` |

## Authentication

Set `EXCUBIO_HUB_ENDPOINT` and `EXCUBIO_HUB_TOKEN` to the management URL and
a Hub-wide admin token. Pass each temporary token directly to a write-only
consumer. See [authentication](docs/index.md#authentication) for the separate
Cloud credential.

## Build

`mise run terraform-provider` in the Excubio repository builds it for
linux amd64 and arm64 and darwin arm64 into `dist/terraform-provider`:
the zips, `SHA256SUMS` and manifest of a registry release, and
`mirror/`, a filesystem or network mirror of them. A configuration installs
it from the mirror with an OpenTofu CLI configuration such as:

```hcl
provider_installation {
  filesystem_mirror {
    path    = "/opt/excubio/terraform-provider/mirror"
    include = ["registry.opentofu.org/convexio/excubio"]
  }
  direct {
    exclude = ["registry.opentofu.org/convexio/excubio"]
  }
}
```

The source address `convexio/excubio` is `Address` in `main.go`, which the
build reads.

## Tests

`go test ./...` runs the unit tests. With `TF_ACC=1` the acceptance tests
run OpenTofu (`TF_ACC_TERRAFORM_PATH`) against the Hub and Cloud of the Excubio
repository's UI tests, every answer checked against the API document
(`mise run test-terraform-provider`), or against another cloud named by
`EXCUBIO_ENDPOINT`, `EXCUBIO_TOKEN` and `EXCUBIO_TEST_PEOPLE`
(`internal/provider/acc_test.go`).
