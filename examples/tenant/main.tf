# A tenant from nothing to an enrolled hub and someone on call: a team,
# its members, a weekly rotation with escalation, and a hub that pages
# it, whose enrolment token goes to the hub's `excubio-hub init`; and a
# hub the vendor runs, which its installation provisions.

variable "lead" {
  description = "E-mail address or login of the team's lead, who has signed in once"
  type        = string
}

variable "responder" {
  description = "E-mail address or login of a second person on call"
  type        = string
}

variable "first_admin_subject" {
  description = "IdP subject of the first admin of the hub the vendor runs"
  type        = string
}

variable "watch_fallback_numbers" {
  description = "Numbers Watch texts when it can't page the rotation, E.164"
  type        = list(string)
  sensitive   = true
}

data "excubio_person" "lead" {
  email = var.lead
}

data "excubio_person" "responder" {
  email = var.responder
}

resource "excubio_team" "ops" {
  slug = "ops"
  name = "Operations"
  mail = "ops@example.com"
}

resource "excubio_team_members" "ops" {
  team = excubio_team.ops.slug
  members = [
    { person_id = data.excubio_person.lead.id, role = "team-admin" },
    { person_id = data.excubio_person.responder.id, role = "member" },
  ]
}

resource "excubio_rotation" "primary" {
  # The members' team, so the rotation follows its members.
  team     = excubio_team_members.ops.team
  slug     = "primary"
  name     = "Operations on call"
  timezone = "Europe/Berlin"

  layers = [{
    name         = "weekly"
    pattern      = "weekly"
    handover     = "09:00"
    handover_day = 1
    starts_at    = "2026-11-02T09:00:00+01:00"
    people       = [data.excubio_person.lead.id, data.excubio_person.responder.id]
  }]

  escalation = {
    levels = [
      { target = "on-call", after = "15m" },
      { target = "next-in-layer", after = "15m" },
      { target = "person:${data.excubio_person.lead.id}", after = "30m" },
    ]
    repeat = 1
  }

  gap_fallback = [data.excubio_person.lead.id]
}

resource "excubio_hub" "dc1" {
  name                   = "dc1"
  watch_rotation         = excubio_rotation.primary.id
  watch_fallback_numbers = var.watch_fallback_numbers
  rotations              = ["ops/*"]
  # Change it to issue a new enrolment token.
  enrolment_token_trigger = "1"
}

resource "excubio_hub" "prod" {
  name                   = "prod"
  hosting                = "vendor"
  admin_subject          = var.first_admin_subject
  watch_rotation         = excubio_rotation.primary.id
  watch_fallback_numbers = var.watch_fallback_numbers
  rotations              = ["ops/*"]
}

output "prod_url" {
  value = excubio_hub.prod.url
}

output "enrolment_token" {
  value     = excubio_hub.dc1.enrolment_token
  sensitive = true
}
