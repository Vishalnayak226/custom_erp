---
title: HR & Payroll
section: Module Handbooks
order: 90
summary: Track employees, attendance and leave, then run payroll against a configured salary structure and post it straight to the GL.
audience: HR manager, admin
last_verified: 2026-12-03
screens: [hr]
screen_sections: [hr=setting-up-an-employee]
doc_id: DOC-70777B422A
type: procedure
status: draft
owner: documentation-maintainer
approvers: [documentation-maintainer, documentation-maintainer]
applies_to: source documentation; scoped release acceptance required
authority: canonical
confidentiality: internal
review_by: 2027-03-03
supersedes: none
superseded_by: none
verification_scope: metadata and lifecycle classification; domain acceptance pending
topic_type: how-to
module: hr-payroll
task: HR & Payroll
prerequisites: Signed-in account with permission for the described task; observe the article prerequisites
---

# HR & Payroll

HR here is two layers that build on each other. The bottom layer — Employee,
Attendance, Leave — is plain record-keeping: who works here, were they in
today, did their leave get approved. The top layer — salary structures,
payroll runs, loans — is a real payroll *processing* engine that reads that
bottom layer to compute what to pay, and posts the result straight to the
general ledger. A separate, older **Payroll Export** exists for a business
that runs payroll in outside software and just needs the attendance/leave
numbers handed over; it never touches the GL and keeps working unchanged
whether or not you also use the processing engine.

Each page below is its own entry in the **HRM** menu: My Requests,
Attendance, Leave, Shift Roster, Payroll, Payroll Export, Loans/Advances,
Onboarding/Offboarding, Appraisals, Training, Grievances.

## Setting up an employee

> [!WHAT]
> The Employee record is created under **Setup → Master Data → Employee**.
> **Employee ID**, **Name**, **Status** and **Department** are required.

> [!WHY]
> **Department** is where the person's work is counted, and the **Linked ERP
> User ID** makes the Employee's status control login access. A payslip cannot
> be posted without the **Bank Account Number**.

> [!USECASE]
> A new cashier joins a Nashik store. You add the Employee with the Department
> and Location, add the **Bank Account Number** and **Bank IFSC**, and link
> the ERP user so deactivating the Employee also stops the login.

> [!HOW]

1. Open **Setup → Master Data → Employee** and add the employee.
2. Fill **Employee ID**, **Name**, **Status** and **Department**, and pick the
   **Location**.
3. Add the **Bank Account Number** and **Bank IFSC** if the person is paid
   through payroll.
4. Set **Linked ERP User ID** so that deactivating the employee also stops the
   login, then save.

**Setup → Master Data → Employee**: **Employee ID**, **Name**, **Status**
(Active/Inactive) and **Department** are required — Designation, Location,
Reporting Manager and a linked ERP User ID are optional. **Department** and
**Location** are picked from the Department and Location lists (Stage 93.9),
so every person maps to a team and a home store from day one; an employee
saved before this with a typed department is asked to pick one at its next
save. Three of these matter beyond record-keeping:

- **Department** is where the person's work is counted: a payslip posts to
  the employee's department, and their location's cost center.
- **Linked ERP User ID** is what makes an Employee's status control login
  access: deactivate the Employee and the linked user account is
  deactivated with it on the same save, no separate step. The linked user
  also takes the employee's **department** on every save — HR leads, so the
  Users screen shows it as *from HR* and does not change it there. An
  Employee with no linked user is unaffected either way.
- **Bank Account Number** and **Bank IFSC** (added for payroll) are not
  required to create an Employee, but a payslip cannot be posted without
  them — see [Posting a payslip](#posting-a-payslip) below.

A duplicate **Employee ID** is rejected outright (`HRPAYR-0149`). An
**Exit Date** earlier than **Date of Joining** is rejected the same way
(`HRPAYR-0156`) — always a typo, not a real employment history.

## Attendance and leave

> [!WHAT]
> Attendance records one row per employee per day. Leave is a separate request
> and approval record.

> [!WHY]
> Payroll reads only **Approved** leave. A request still Applied or Rejected
> has no effect on pay.

> [!USECASE]
> A cashier submits 2 days of Sick leave. A Store Manager or HR/Admin approves
> it, and only then does payroll use it.

> [!HOW]

1. Mark **Attendance**: one row per employee per day (Present, Absent, Late,
   Leave, Holiday or Weekly Off).
2. Raise a **Leave** request (Casual, Sick, Earned or Unpaid, with a day
   count). A Store Manager or HR/Admin approves it.
3. To use shifts, define a **Shift** under Setup, then assign employees on the
   **Shift Roster** page.

**Attendance** records one row per employee per day: Present, Absent, Late,
Leave, Holiday or Weekly Off. **Leave** is a separate request/approval
record (Casual, Sick, Earned or Unpaid, with a day count) that a Store
Manager or HR/Admin approves — a Cashier login can *submit* their own leave
request but not approve it, the same self-service shape every other
employee-facing role in this system uses. Payroll only ever reads
**Approved** leave; a request still sitting Applied or already Rejected has
no effect on pay.

**Shifts and the roster** are a separate opt-in layer: define a **Shift**
(start/end time, break minutes) under Setup, then assign employees to one
via **ShiftAssignment** on **Shift Roster**. An employee with at least one
roster assignment is checked against it going forward (`HR-0269` if
attendance is marked with no shift assigned that day) — an employee who has
never been rostered is simply never checked, so adopting shifts is
per-employee, not all-or-nothing.

## Payroll Export — for external payroll software

**HRM → Payroll Export** (`GET /api/v1/hr/payroll-export`, a date range) is
the older, simpler path: it does not compute pay or touch the GL at all — it
totals each employee's Present/Absent/Late days and Approved leave days for
the period and hands that back as a flat export, for you to feed into
whatever payroll software or accountant you already use. It keeps working
exactly the same whether or not you ever configure a salary structure for
the processing engine below.

## Running payroll — the processing engine

This path computes an actual payslip from a configured salary structure,
rather than just exporting attendance totals for someone else to price.

### 1. Configure a salary structure

**Setup → Master Data → Salary Structure**, one Active row per employee:
**Basic**, **HRA**, **Other Allowances**, plus the statutory deduction
rates — **PF % of Basic**, **ESI % of Gross**, **Professional Tax (flat)**
— and an **Effective From** date. Payroll always reads the employee's
*latest* Active structure as of the run, so a raise is a new row, not an
edit to the old one. Running payroll for an employee with no Active
structure at all is refused (`HRPAYR-0154`).

**ESI is conditional, not a flat percentage of every payslip**: it only
applies if gross pay is at or under a configurable ceiling
(`hr.esi_wage_ceiling`, **Settings → Configuration**, default ₹21,000) —
matching India's real statutory ESI applicability rule. Above the ceiling,
ESI is simply zero for that employee.

### 2. Preview, then run

`GET /api/v1/hr/salary-components` (an employee id) returns gross pay and
the PF/ESI/PT breakdown without creating anything — a preview before
committing to a run.

**HRM → Payroll → Run Payroll** (`POST /api/v1/hr/run-payroll`, employee +
period) computes and saves a **Draft Payslip**:

1. Confirms attendance exists for the employee in that period at all —
   refused with `HRPAYR-0150` otherwise, since payroll without attendance
   isn't a shortfall to silently zero out, it's a period nobody has
   regularized yet.
2. Computes gross pay and statutory deductions from the salary structure
   above, less **loss of pay**: the days marked **Absent** on Attendance plus
   approved **Unpaid** leave in the period (Stage 132.20). Basic, HRA and other
   allowances - and the PF and ESI worked out on them - are paid for
   *paid days ÷ calendar days*; PT stays the state's flat amount. A day with
   nothing recorded counts as worked, so a business that does not mark
   attendance every day is never docked by mistake. The payslip shows
   `period_days`, `lop_days`, `paid_days`, `full_month_gross` and
   `lop_amount`.
3. Estimates TDS-on-salary via the same TDS engine vendor-invoice TDS
   uses, against a seeded `SALARY` TDS section (a flat, illustrative
   monthly-equivalent default — a real deployment retunes the threshold and
   rate to its own statutory numbers, the same generic doctype-table edit
   any other TDS section uses).
4. Deducts this month's share of every Active loan the employee has (see
   [Loans against salary](#loans-against-salary)), each capped at its own
   remaining balance so a loan's last installment can never over-deduct.
5. Nets everything down to **Net Pay** (floored at zero) and saves the
   result as a Draft `Payslip` — nothing is posted to the GL yet.

### Posting a payslip

> [!WHAT]
> **Post to GL** on the Payroll page books a Draft payslip to the ledger. It is
> a separate step from computing it.

> [!WHY]
> Computing a payslip and paying it are not the same action. Posting needs a
> **Bank Account Number**, a locked accounting period refuses it, and a posted
> payslip cannot be posted again.

> [!USECASE]
> You review a Draft payslip for a store employee, then choose **Post to GL**.
> If the period is locked or the bank number is missing, the post is refused.

> [!HOW]

1. Check that the employee has a **Bank Account Number** on file.
2. On **HRM → Payroll**, review the Draft payslip.
3. Click **Post to GL**. A locked accounting period refuses it.

**HRM → Payroll → Post to GL** (`POST /api/v1/hr/post-payslip`) is a
separate, explicit step — computing a payslip and disbursing it are
deliberately not the same action. Posting requires the employee to have a
**Bank Account Number** on file (`HRPAYR-0155`) — a payslip can be computed
and reviewed without one, but not actually marked ready to pay. Posting also
respects whichever accounting period the payslip's period-end date falls
in: a locked period refuses the post (`HRPAYR-0153`) the same way it refuses
any other backdated posting.

The GL entry debits **Salary Expense** for the gross amount and credits
**Salary Payable** for net pay, plus **PF/ESI/PT/TDS Payable** for whichever
deductions are non-zero, and **Staff Loans Receivable** for any loan
deduction taken — a single balanced multi-credit entry, same shape as the
existing vendor-TDS posting. Only a Draft payslip can be posted; posting is
refused outright once it's already Posted.

## Loans against salary

**HRM → Loans/Advances**, one `EmployeeLoan` record per loan: **Principal
Amount** and **Monthly Deduction**, created as Draft. **Disburse Loan**
(`POST /api/v1/hr/disburse-loan`) moves it to Active — debiting **Staff
Loans Receivable** and crediting Cash/Bank for the principal, and setting
**Outstanding Balance** to the full principal — a loan cannot be disbursed
twice (refused once Active or Closed). From there, every payroll run for
that employee automatically deducts that month's share (capped at whatever
remains) and reduces the outstanding balance; a loan whose balance reaches
zero closes itself, with no separate "close this loan" action needed.

## Onboarding & offboarding

**HRM → Onboarding/Offboarding** (`OnboardingChecklist`): one record per employee per
direction (Onboarding or Offboarding), holding a checklist of tasks and a
document locker as plain JSON lists — a lightweight tracker, not a workflow
engine with its own approval chain.

## Appraisals, training and grievances

All three are entries under **HRM → HR administration**, each with its own
steps (User Guide §9E):

- **Appraisals** — choose the **Appraisal cycle** (set up under **Manage
  cycles**). **Start** opens an employee's appraisal with the cycle's KRAs;
  enter the self ratings (1-5) and click **Submit for review**. A reviewer
  other than the submitter enters manager ratings and comments, then clicks
  **Approve review** or **Return for changes** (with a reason).
- **Training** — choose the **Training program** (set up under **Manage
  programs**). **Enrol** an employee (or tick several and **Enrol
  selected**), then **Record result** to set Completed or Failed, the date
  and an optional score.
- **Grievances** — an employee raises one from **My Requests → Submit Grievance**.
  A Super Admin opens the case, writes the **Resolution Notes** and chooses
  **Resolve - actioned** or **Close - no action**. A Store Manager sees only
  that a case exists, not what it says.

## Self-service

A Cashier-role login with a **Linked ERP User ID** on their own Employee
record can submit their own Leave requests and read (but not edit) their own
Payslip, EmployeeLoan and ShiftAssignment history — `GET /api/v1/hr/my-employee`
resolves the logged-in user's own Employee record so a self-service screen
can prefill and scope requests without them needing to know their own
employee code. It returns an empty result rather than an error for a login
with no linked Employee at all (e.g. an admin account that isn't itself
staff).

## Reports

**Attendance Summary** (**Reports → HR**) — present/absent/late/leave/
holiday/weekly-off counts and an attendance percentage, per employee, for a
date range. Exports and schedules like any other registered report.

## Error codes reference

| Code | Meaning |
|---|---|
| `HRPAYR-0149` | Employee ID already exists. |
| `HRPAYR-0150` | No attendance recorded for this employee in the payroll period — regularize attendance before running payroll. |
| `HRPAYR-0151` | Leave requested exceeds the employee's leave balance. |
| `HRPAYR-0152` | Leave request overlaps an existing leave record for the same employee. |
| `HRPAYR-0153` | The accounting period this posting falls in is locked. |
| `HRPAYR-0154` | No Active Salary Structure configured for this employee. |
| `HRPAYR-0155` | Employee has no bank account on file — required before a payslip can be posted. |
| `HRPAYR-0156` | Date of Exit is earlier than Date of Joining. |
| `HR-0267` | Login blocked — the linked Employee is Inactive. |
| `HR-0268` | Attendance marked from a device/location that doesn't match what's expected. |
| `HR-0269` | Attendance marked with no shift assigned for that day, for an employee who has at least one roster assignment on file. |

## Troubleshooting

**"No Active Salary Structure configured" when running payroll.** Create
one under Setup → Master Data → Salary Structure with today's date on or
before **Effective From**, status Active. Payroll always uses the latest
Active row, so an old Inactive one won't be picked up.

**Payroll refuses to run, citing missing attendance.** The employee has zero
Attendance rows inside the period you asked for — mark attendance (or
confirm the date range) before running payroll again.

**A payslip won't post — "bank account on file" error.** Add the employee's
Bank Account Number under their Employee record. The payslip itself can
still be computed and reviewed without it; only posting requires it.

**A loan deduction seems to have stopped early.** Check the loan's
Outstanding Balance — a loan closes itself automatically once its balance
reaches zero, and a closed loan is no longer deducted from.

**An employee can't log in even though their password is correct.** Check
their linked Employee record's Status — an Inactive Employee's linked user
account is deactivated automatically, and re-activating the Employee is
what restores login (`HR-0267`).

## What is not here yet

**No progressive income-tax slab engine.** TDS-on-salary is a single flat
rate/threshold pair on a seeded `SALARY` TDS section, an illustrative
default meant to be retuned per deployment — not a full slab-based
computation.

**Onboarding/offboarding checklists are plain lists**, not a guided,
step-gated workflow — nothing stops you marking a task done out of order or
skipping the document locker entirely.