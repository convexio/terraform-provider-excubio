---
page_title: "excubio_hub_service_account_token Ephemeral Resource - Excubio"
description: |-
  A temporary Hub service-account token. Set exactly one of roles and scopes.
---

# excubio_hub_service_account_token (Ephemeral Resource)

A temporary Hub service-account token. Set exactly one of roles and scopes.
Use OpenTofu 1.11 or newer and configure a [Hub admin token](../index.md#authentication).

OpenTofu opens the resource during plan and apply once the inputs are
known. Each Open issues a fresh token, even with the same `token_version`.
The result stays out of saved plans, state and backups. Close revokes the
token when the phase finishes using it. **Every copy then stops working**,
including one stored by a write-only consumer.

## Example Usage

For a task that runs during apply, pass the value directly to a write-only
field. Increment `var.version` to trigger a fresh write. Set a short expiry
to limit access if OpenTofu exits before Close.

```terraform
variable "version" { type = number }

resource "excubio_hub_service_account" "bot" {
  display_name = "Metrics check"
}

ephemeral "excubio_hub_service_account_token" "bot" {
  service_account_id = excubio_hub_service_account.bot.id
  name               = "Metrics check"
  scopes             = ["metrics"]
  expires_at         = timeadd(plantimestamp(), "30m")
  token_version      = tostring(var.version)
}

resource "obsigio_secret_handle" "bot" {
  handle            = "obsg://vault/checks/metrics"
  fields_wo         = { value = ephemeral.excubio_hub_service_account_token.bot.token }
  fields_wo_version = var.version
}
```

For role-based access, create the binding first. If the same configuration
manages it, use `depends_on` to wait for the binding and confirm any pending
grant in the Hub before requesting the role.

## Schema

### Required

- `name` (String) Token name in the Hub audit log.
- `service_account_id` (String) Hub service account UUID.

### Optional

- `expires_at` (String) Expiry in RFC 3339 format. Choose a time just beyond the expected run.
- `roles` (Set of String) One or more active roles of the account from viewer, responder, author and approver.
- `scopes` (Set of String) One or both of tickets and metrics.
- `selector` (String) Hub selector restricting alerts and downtimes.
- `token_version` (String) Rotation marker. Change it with the write-only consumer's version.

### Read-Only

- `created_at` (String) Creation time in RFC 3339 format.
- `id` (String) Token UUID.
- `token` (String, Sensitive) One-time value valid until Close or expiry.
