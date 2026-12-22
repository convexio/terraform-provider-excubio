---
page_title: "excubio_hub Resource - Excubio"
description: |-
  A hub's registration in the cloud: one the customer runs with its enrolment token, or one the vendor runs.
---

# excubio_hub (Resource)

A hub's registration in the cloud: its name, the rotation allowlist and
the rotation and numbers Watch pages when the hub is silent. The hub's
own spec is not the provider's.

- `hosting = "self"` (the default): the customer runs the hub, and its
  enrolment token is what `excubio-hub init` takes within 24 h.
- `hosting = "vendor"`: the cloud places the hub on an installation of
  the vendor (the one the tenant's settings name, else a shared one),
  which provisions and enrols it; there is no enrolment token. Creating
  it waits, at most `provisioning_timeout`, until its `state` is no
  longer `provisioning`, and fails with the installation's
  `provisioning_error` when it is `failed`. A hub that failed or took
  too long stays in the state, tainted, and the next apply replaces it.
  `host_label` names its URL `https://<host_label>.<hub domain>`;
  `admin_subject` is the IdP subject of its first admin, whom the
  installation makes `admin`, required with a service-account token
  (the provider's, [index](../index.md)).

The cloud shows an enrolment token once: the provider keeps the token of
the creation in the state (sensitive) and issues a new one when
`enrolment_token_trigger` changes, for a hub the customer runs that
enrols again (a new certificate, after a revocation or a restore). After
an import it is null.

Destroying the resource decommissions the hub (revoked, left out of
Watch's hubs). The cloud keeps a decommissioned hub: its name stays
taken, and the rotation it names for Watch can't be deleted
(`rotation.in_use`), so a configuration that destroys a hub and its
Watch rotation together fails at the rotation. A decommissioned hub is
gone for the provider.

## Example Usage

```terraform
resource "excubio_hub" "dc1" {
  name                    = "dc1"
  watch_rotation          = excubio_rotation.primary.id
  watch_fallback_numbers  = var.watch_fallback_numbers
  rotations               = ["ops/*"]
  enrolment_token_trigger = "1"
}

resource "excubio_hub" "prod" {
  name                   = "prod"
  hosting                = "vendor"
  host_label             = "acme-prod"
  admin_subject          = var.first_admin_subject
  provisioning_timeout   = "20m"
  watch_rotation         = excubio_rotation.primary.id
  watch_fallback_numbers = var.watch_fallback_numbers
}
```

## Schema

### Required

- `name` (String) Unique in the tenant, decommissioned hubs included, at most 100 characters. It can't change: a new name replaces the hub.
- `watch_rotation` (String) `team/rotation` that Watch pages for the hub.
- `watch_fallback_numbers` (List of String, Sensitive) 1 to 10 E.164 numbers Watch texts when it can't page the rotation. The cloud doesn't read them back, so a change made elsewhere is not seen.

### Optional

- `rotations` (Set of String) The allowlist: globs over `team/rotation` the hub may page and receives (`ops/*`), at most 500; empty by default.
- `hosting` (String) `self` (default) or `vendor`. A change replaces the hub.
- `host_label` (String) `hosting = "vendor"` only: a DNS label, unique within the installation; unset, the cloud's default (the tenant's slug and the hub's name). A change replaces the hub.
- `admin_subject` (String) `hosting = "vendor"` only: the IdP subject of the hub's first admin; taken at the creation, not read back.
- `provisioning_timeout` (String) `hosting = "vendor"`: how long the creation waits for the provisioning, such as `30m` (the default).
- `enrolment_token_trigger` (String) `hosting = "self"` only: any value; a change issues a new enrolment token.

### Read-Only

- `id` (String) The hub's id.
- `enrolment_token` (String, Sensitive) The token (`exe_…`) of the creation or of the last trigger change.
- `enrolment_token_expires_at` (String) When it ends.
- `version` (String) The version the hub last reported; null until it enrolled.
- `revoked_at` (String) When its certificate was revoked; null while it is valid.
- `url` (String) The URL of a hub the vendor runs; null for one the customer runs.
- `state` (String) `not_enrolled`, `provisioning`, `enrolled`, `failed`, `revoked` or `decommissioned`.
- `provisioning_error` (String) Why the installation failed to provision the hub (`state = "failed"`); null otherwise.

## Import

By id or by name. The fallback numbers and a vendor-run hub's
`admin_subject` come from the configuration at the next apply.

```shell
tofu import excubio_hub.dc1 dc1
```
