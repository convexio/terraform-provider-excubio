---
page_title: "excubio_hub_service_account Resource - Excubio"
description: |-
  A Hub service account. Replacement or deletion removes its bindings and tokens.
---

# excubio_hub_service_account (Resource)

A Hub service account. Replacement or deletion removes its bindings and tokens.

## Example Usage

```terraform
resource "excubio_hub_service_account" "bot" {
  display_name = "Alert annotator"
}
```

## Schema

### Required

- `display_name` (String) Display name. Renaming replaces the account.

### Read-Only

- `created_at` (String) Creation time in RFC 3339 format.
- `id` (String) Service account UUID.

## Import

```shell
tofu import excubio_hub_service_account.bot 00000000-0000-0000-0000-000000000001
```
