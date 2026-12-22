---
page_title: "excubio_team Resource - Excubio"
description: |-
  A team of the tenant.
---

# excubio_team (Resource)

A team of the tenant. Creating and deleting one needs the scope `config`
without a team; deleting it deletes its rotations, stakeholders and
memberships, and is refused (`rotation.in_use`) while a rotation of it has
incidents within their retention, is another team's escalation target or
a hub's Watch rotation. The team `excubio` is the cloud's own.

## Example Usage

```terraform
resource "excubio_team" "ops" {
  slug = "ops"
  name = "Operations"
  mail = "ops@example.com"
}
```

## Schema

### Required

- `slug` (String) a-z, 0-9 and -, 1 to 64 characters, not starting or ending with -. It can't change: a new slug replaces the team.
- `name` (String) The team's name, without leading or trailing white space.

### Optional

- `mail` (String) The team's e-mail address.
- `idp_group` (String) The identity provider's group whose people become members at their login, as `member`.

### Read-Only

- `id` (String) The slug.

## Import

```shell
tofu import excubio_team.ops ops
```
