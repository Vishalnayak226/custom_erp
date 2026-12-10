---
doc_id: KB-TASK-48-001
title: Dock appointments
type: procedure
status: draft
owner: warehouse-process-owner
approvers: [qa-owner, documentation-maintainer]
audience: dock planner, warehouse supervisor
applies_to: source release 0.1.0; configured tenant permissions
authority: canonical
confidentiality: internal
last_verified: 2026-12-09
review_by: 2027-03-09
supersedes: none
superseded_by: none
verification_scope: field and button names checked against the screen source on 2026-12-09 (ask 497, item 491.4); customer role, device and business acceptance pending
section: Module Handbooks
order: 61
summary: Dock appointments with saved-state checks and exception recovery.
screens: [appointment-calendar]
screen_sections: [appointment-calendar=schedule-an-appointment]
topic_type: how-to
module: warehouse
task: Dock appointments
prerequisites: Active dock door, service window, carrier and trailer reference
failure_behavior: Reload the saved record before retrying an uncertain operation; retain the reference and escalate refusals.
---

# Dock appointments

Use **Appointment Calendar** to schedule inbound or outbound work at a dock door.

## Schedule an appointment

> [!WHAT]
> Appointment Calendar is where you book inbound or outbound work at a dock
> door for a date and time window.

> [!WHY]
> The plan shows which door is used when. A refused capacity or service-window
> check stops two jobs being booked into the same slot.

> [!USECASE]
> A carrier is due at Bhiwandi on Friday morning. You open **New
> Appointment**, pick the door, set **Type**, **Carrier**, **Trailer No** and
> the start and end time, then save. The booking shows against that door and
> date.

> [!HOW]

1. Select the date. Use the arrow buttons to move by a day, or **Switch to Week** to review the week by door.
2. Choose **New Appointment**. Enter **Dock Door**, **Type**, **Carrier**, **Trailer No**, **Date**, **Start (HH:MM)** and **End (HH:MM)**.
3. Check the physical door, operating window and planned duration with the dock supervisor. Choose **Save**.
4. Verify that the appointment appears against the intended door and date. Keep its reference with the inbound or outbound work order.

## Resolve an exception

If no active doors appear, have the administrator configure **Dock Doors** before scheduling. A refused capacity or service-window check needs a valid door or time; do not invent a second door record to bypass it. If Save times out, reload the calendar and look for the appointment before submitting again.

The calendar is a plan. Physical arrival and movement belong on the [Yard Board](yard-board.md); a saved appointment alone is not a check-in or goods receipt.

These steps were reviewed against the current screen source. Customer role, device and business acceptance remain release-review activities.
