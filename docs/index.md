---
page_title: "Provider: Excubio"
description: |-
  A tenant's teams, members, rotations and hubs in the Excubio cloud.
---

# Excubio Provider

The provider manages a tenant's objects in the Excubio cloud through its
API: teams, their members, rotations and hub registrations, with the
people and the tenant as data sources. It takes a tenant from nothing to
"hub enrolled and someone on call" without the cloud UI
([examples/tenant](../examples/tenant/main.tf)).

A hub's own spec (sources, routing, webhooks, secrets) is not the
provider's: it changes through the hub's change sets and `excubio`,
under the hub's approvals. People are not created either: they come from
the identity provider at their first login, and each person keeps their
own contacts and notification rules.

## Example Usage

```terraform
terraform {
  required_providers {
    excubio = {
      source = "convexio/excubio"
    }
  }
}

# Or EXCUBIO_ENDPOINT and EXCUBIO_TOKEN.
provider "excubio" {
  endpoint = "https://acme.excubio.example"
  token    = var.excubio_token
}
```

## Authentication

The provider calls the API with a service-account token of the cloud
(`exk_…`) with the scope `config`: it reaches the teams, their members,
rotations and hubs, and reads people, the tenant's settings and its
numbers, and nothing else (no tokens, tenant roles, support access, audit
or incidents). A tenant admin creates it in the cloud UI (Access, API
tokens: service account, Configuration, an expiry) or with
`excubio token create opentofu --cloud --service-account --scope config --expires +90d`;
it expires within a year, and the next one replaces it before then. The
value is shown once; keep it in a secret store and pass it as
`EXCUBIO_TOKEN` or a sensitive variable. The cloud audits every change
with the token as actor. `config:<team>` limits it to one team's
configuration; creating, listing and deleting teams and the hubs need
`config` without a team. The
scopes and their limits are in the Excubio repository's
`docs/architecture.md` §10.

## Behaviour

- Every write carries an `Idempotency-Key`, so a retry after a lost answer
  changes nothing twice; `429`, `503` and `idempotency.in_progress` are
  retried.
- A refused request fails with the API's problem code, its detail and
  the request's id, which finds it in the cloud's log.
- Reads detect changes made elsewhere: an object deleted in the cloud is
  planned to be created again, a changed attribute to be changed back.
  What the cloud doesn't read back (a hub's Watch fallback numbers, a
  rotation's handset number) is not compared.

## Schema

### Optional

- `endpoint` (String) The tenant's URL, `https://<tenant>.<cloud host>`; default `EXCUBIO_ENDPOINT`.
- `token` (String, Sensitive) The API token; default `EXCUBIO_TOKEN`.
- `ca_cert_file` (String) Optional path to a PEM CA certificate bundle appended to system roots for self-hosted deployments; default `EXCUBIO_CA_CERT`.
