---
page_title: "excubio_hub_role_binding Resource - Excubio"
description: |-
  Bind one Hub user or IdP group to a role. Changes replace the binding. Destroy removes it subject to Hub admin protections.
---

# excubio_hub_role_binding (Resource)

Bind one Hub user or IdP group to a role. Changes replace the binding. Destroy removes it subject to Hub admin protections.

## Example Usage

```terraform
resource "excubio_hub_role_binding" "bot" {
  user_id    = excubio_hub_service_account.bot.id
  role       = "responder"
  scope_team = "ops"
}
```

## Schema

### Required

- `role` (String) One of viewer, responder, author, approver, operator, admin or secret-admin.

### Optional

- `idp_group` (String) Group from the identity provider.
- `scope_team` (String) Team name. Omit for Hub-wide roles, including admin and secret-admin.
- `user_id` (String) User or service account UUID. Set exactly one of user_id and idp_group.

### Read-Only

- `id` (String) Binding UUID.
- `state` (String) Either active or pending. A second administrator confirms pending bindings in the Hub.

## Import

```shell
tofu import excubio_hub_role_binding.bot 00000000-0000-0000-0000-000000000001
```
