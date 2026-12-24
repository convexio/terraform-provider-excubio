---
page_title: "excubio_hub_service_account_token Resource - Excubio"
description: |-
  A persistent Hub service-account token. Set exactly one of roles and scopes.
---

# excubio_hub_service_account_token (Resource)

A persistent Hub service-account token. Set exactly one of `roles` and `scopes`.
Configure a [Hub admin token](../index.md#authentication).

Unlike the [ephemeral resource](../ephemeral-resources/hub_service_account_token.md)
(which revokes on Close), this managed resource keeps the token active after
`tofu apply` so external consumers such as secret stores can keep using it.
Destroying or replacing the resource revokes the token on the Hub. If the token
is revoked outside OpenTofu, the next plan recreates it.

Because the Hub shows the secret value once at creation time, OpenTofu stores
`token` in state as a sensitive attribute. Enable OpenTofu native `encryption {}`
for state and plans, and pass `token` into write-only consumer attributes (such
as `obsigio_secret_handle.fields_wo`). Change `token_version` together with the
consumer's rotation version to mint a fresh token and revoke the previous one.

## Example Usage

```terraform
variable "hub_token_version" {
  type    = number
  default = 1
}

resource "excubio_hub_service_account" "bot" {
  display_name = "ops-triage"
}

resource "excubio_hub_role_binding" "bot_responder" {
  user_id    = excubio_hub_service_account.bot.id
  role       = "responder"
  scope_team = "ops"
}

resource "excubio_hub_service_account_token" "bot" {
  service_account_id = excubio_hub_service_account.bot.id
  name               = "ops-triage"
  roles              = ["responder"]
  token_version      = tostring(var.hub_token_version)

  depends_on = [excubio_hub_role_binding.bot_responder]
}

resource "obsigio_secret_handle" "bot" {
  handle            = "obsg://vault/operations/excubio-hub"
  fields_wo         = { token = excubio_hub_service_account_token.bot.token }
  fields_wo_version = var.hub_token_version
}
```

## Schema

### Required

- `name` (String) Token name in the Hub audit log.
- `service_account_id` (String) Hub service account UUID.

### Optional

- `expires_at` (String) Expiry in RFC 3339 format.
- `roles` (Set of String) One or more active roles of the account from viewer, responder, author and approver.
- `scopes` (Set of String) One or both of tickets and metrics.
- `selector` (String) Hub selector restricting alerts and downtimes.
- `token_version` (String) Rotation marker. Change it to replace the token and revoke the previous one.

### Read-Only

- `created_at` (String) Creation time in RFC 3339 format.
- `id` (String) Token UUID.
- `token` (String, Sensitive) One-time token value shown at creation; null after import. Encrypt OpenTofu state.

## Import

```shell
tofu import excubio_hub_service_account_token.bot 00000000-0000-0000-0000-000000000001/00000000-0000-0000-0000-000000000002
```

Imported tokens have `token = null` because the Hub never returns a token's
plaintext after creation. Bump `token_version` to rotate an imported token.
