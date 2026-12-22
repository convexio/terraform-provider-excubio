---
page_title: "excubio_team_members Resource - Excubio"
description: |-
  The members of a team managed by hand, with their roles.
---

# excubio_team_members (Resource)

The members of a team that are managed by hand, with their roles, as one
list: the resource is authoritative for them, so a member added by hand
in the UI is removed at the next apply. A member who came through the
team's IdP group stays a member; listing them sets their role. One
resource per team. Removing a member removes them from the team's layers
and fallback lists; destroying the resource removes every member added by
hand.

A rotation that names the members follows them when its `team` is this
resource's `team` (the cloud refuses people who aren't members,
`rotation.not_member`).

## Example Usage

```terraform
resource "excubio_team_members" "ops" {
  team = excubio_team.ops.slug
  members = [
    { person_id = data.excubio_person.lead.id, role = "team-admin" },
    { person_id = data.excubio_person.responder.id, role = "member" },
  ]
}
```

## Schema

### Required

- `team` (String) The team's slug; a new one replaces the resource.
- `members` (Attributes Set) The members:
  - `person_id` (String) The person's id (data source `excubio_person`).
  - `role` (String) `member`, `rotation-manager` or `team-admin`.

### Read-Only

- `id` (String) The team's slug.

## Import

The members added by hand are imported.

```shell
tofu import excubio_team_members.ops ops
```
