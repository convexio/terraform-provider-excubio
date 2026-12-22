---
page_title: "excubio_rotation Resource - Excubio"
description: |-
  A rotation of a team with its layers, escalation and grouping.
---

# excubio_rotation (Resource)

A rotation of a team: its layers, escalation, grouping and the rest of
the cloud's rotation, replaced as a whole on every change. The people of
its layers and `gap_fallback` must be members of the team
(`rotation.not_member`). A change is applied only while the rotation is
at the version last read (`rotation.version_conflict` otherwise: refresh
and apply again). Overrides, swaps, absences and punch-ins are operational
and stay out.

The cloud stores a layer's people in a cyclic order: when they change, it
re-anchors the layer at the start of the current shift and continues the
order from the person on call. The provider treats an order that starts
elsewhere as the same, and leaves `anchor`, when it isn't set, to the
cloud. The cloud reads times back in UTC and durations in its own units;
the provider keeps the configuration's spelling of the same time or
duration.

## Example Usage

```terraform
resource "excubio_rotation" "primary" {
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
  }, {
    name         = "office hours"
    pattern      = "daily"
    handover     = "07:00"
    mode         = "all"
    starts_at    = "2026-11-02T07:00:00+01:00"
    people       = [data.excubio_person.lead.id]
    restrictions = [{ days = ["mon", "tue", "wed", "thu", "fri"], from = "07:00", to = "17:00" }]
  }]

  escalation = {
    levels      = [{ target = "on-call", after = "15m" }, { target = "rotation:team-lead", after = "30m" }]
    repeat      = 1
    ack_timeout = "4h"
  }
}
```

## Schema

### Required

- `team` (String) The team's slug; a new one replaces the rotation.
- `slug` (String) Unique in the team; a new one replaces the rotation.
- `name` (String) The rotation's name.
- `timezone` (String) The IANA time zone of all its times.
- `layers` (Attributes List) Evaluated top-down; the first that covers a time decides:
  - `name` (String, required)
  - `pattern` (String, required) `daily`, `weekly` or `custom`.
  - `length` (String) `custom` only, and required there: whole days (`2d`) or whole hours (`12h`).
  - `handover` (String) Local hand-over time `HH:MM`; required except for hour patterns, whose anchor sets the hand-overs.
  - `handover_day` (Number) `weekly` only: 1 (Monday) to 7; default the anchor's weekday.
  - `mode` (String) `one` (default), `all` or `punch`.
  - `min_on_duty` (Number) Punch layers: people punched in at least.
  - `max_duty` (String) Punch layers: the longest punch-in, `1m` to `7d`.
  - `people` (List of String, required) The people's ids in order.
  - `starts_at` (String, required) The start of coverage, RFC 3339.
  - `ends_at` (String) The end of coverage, after `starts_at`.
  - `anchor` (String) The start of the pattern; default `starts_at`, then where the cloud re-anchors the layer.
  - `restrictions` (Attributes List) Windows the layer covers:
    - `days` (Set of String) The weekdays a window starts on, `mon` … `sun`.
    - `from` (String) `HH:MM`.
    - `to` (String) `HH:MM`; before `from`: the next day; equal: 24 hours.
  - `calendar_id` (String) A holiday calendar of the tenant.
  - `holidays` (String) `uncovered` (default), `only` or `ignore`.

### Optional

- `escalation` (Attributes) Without levels: one level, `on-call` for 30 min.
  - `levels` (Attributes List) In order:
    - `target` (String) `on-call`, `next-in-layer`, `rotation:<slug>`, `rotation:<team>/<slug>` or `person:<id>`.
    - `after` (String) How long the level lasts without a response, `1m` to `24h`.
  - `repeat` (Number) Repeats of the levels, 0 (default) to 5.
  - `ack_timeout` (String) How long an acknowledgement holds, `15m` to `7d`.
- `grouping` (Attributes) Grouping of alerts into incidents:
  - `window` (String) Default `10m`.
  - `storm_incidents` (Number) Incidents within `storm_window` that start a storm; default 3.
  - `storm_window` (String) Default `5m`.
- `min_media` (Set of String) Media every person on call must have: `push`, `sms`, `voice`.
- `gap_fallback` (Set of String) People paged in a gap, members of the team.
- `resolve_message` (Boolean) Whether the people paged are told when the incident resolves; default true.
- `number_test` (Attributes) A weekly test message to the people on call:
  - `days` (Set of String) `mon` … `sun`.
  - `time` (String) Local `HH:MM`.
- `handset` (Attributes) A phone passed on at hand-over:
  - `number` (String, Sensitive) E.164. The cloud doesn't read it back, so a change made elsewhere is not seen.
  - `number_masked` (String, read-only) The number as the cloud shows it.
  - `media_chain` (Attributes List) At least one step:
    - `medium` (String) `sms` or `voice`.
    - `wait` (String) The wait before the step, `0m` (default) to `30m`.

### Read-Only

- `id` (String) `team/slug`.
- `version` (String) The rotation's version.

## Import

```shell
tofu import excubio_rotation.primary ops/primary
```
