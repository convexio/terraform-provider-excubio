---
page_title: "excubio_tenant Data Source - Excubio"
description: |-
  The tenant's settings and numbers.
---

# excubio_tenant (Data Source)

The tenant of the provider's endpoint: its settings and the numbers its
messages come from.

## Example Usage

```terraform
data "excubio_tenant" "this" {}

output "sender_numbers" {
  value = [for n in data.excubio_tenant.this.numbers : n.number if n.part == "cloud"]
}
```

## Schema

### Read-Only

- `rotation_minimums` (Attributes) What every rotation should have; a rotation that misses one is reported, not refused:
  - `escalation_levels` (Number) Escalation levels at least; null: no minimum.
  - `number_test` (Boolean) Whether a number test is required.
  - `min_people` (Number) People at least; null: no minimum.
- `person_reporting` (String) `named`, `aggregated` or `off`.
- `contact_calling_codes` (Set of String) Country calling codes allowed for contact numbers and handsets, without +.
- `incident_retention_months` (Number) How long incidents are kept.
- `sms_ack_code` (Boolean) Whether an SMS reply acknowledges only with the incident's code.
- `numbers` (Attributes List) The sender and caller numbers (`part` `cloud`) and Watch's (`part` `watch`), which people save as contacts:
  - `number` (String) E.164.
  - `media` (Set of String) `sms`, `voice`.
  - `country` (String) Country calling code without +.
  - `part` (String) `cloud` or `watch`.
