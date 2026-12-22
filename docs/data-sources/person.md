---
page_title: "excubio_person Data Source - Excubio"
description: |-
  A person of the tenant by e-mail address or login.
---

# excubio_person (Data Source)

A person of the tenant by their exact e-mail address or login. People
come from the identity provider at their first login; one who never
signed in is not found. Pseudonymised people (in no team and without a
tenant role) are not found either.

## Example Usage

```terraform
data "excubio_person" "lead" {
  email = "lead@example.com"
}
```

## Schema

### Required

- `email` (String) The exact e-mail address or login.

### Read-Only

- `id` (String) The person's id.
- `display_name` (String) The person's name.
