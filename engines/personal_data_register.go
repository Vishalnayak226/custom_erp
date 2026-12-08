package engines

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"wholeops_erp/db"
)

// Stage 49.6.2 - data minimization: the field-purpose register.
//
// data_classification.go (49.6.1) classifies data by CATEGORY; it says nothing
// about the individual fields a doctype collects, and most personal fields
// (a customer's phone, gender or anniversary, a driver's phone at the gate)
// belong to no sensitive-field category at all. This is the field-by-field
// answer to "why do we still collect this": one row per personal or
// personal-looking doctype field, with its purpose, the basis it rests on,
// how long it stays and who reads it.
//
// Scope: every field of the three doctypes that ARE people (Customer,
// Employee, Salesman), and every field elsewhere whose name looks like
// personal data (personalDataFieldPattern). Business data that only looks
// personal - a store's address, the company's bank account - is listed too,
// as BasisNotPersonal, so the decision is written down rather than assumed.
// TestStage4962EveryPersonalFieldHasARegisteredPurpose (DB-backed) fails when
// a doctype gains a matching field with no row here, or a row names a field
// that no longer exists. Employee-linked records whose fields are already
// classified by category (Payslip, SalaryStructure, EmployeeLoan, Grievance,
// and DisciplinaryCase as a whole - 170.20) are governed by
// data_classification.go, not repeated here; fields kept only
// inside a document's JSON without a doctype_fields row are listed apart, in
// personalDataJSONOnly (49.6.2).
//
// Review is the minimization question a row leaves for the privacy owner -
// a field that has a purpose today but where collecting less looks possible.
// Nothing here deletes or stops collecting anything unless the owner decided
// it: 49.6.2a answered the five questions the sweep raised (the rows marked
// 49.6.2a), and personalFieldClearings is the one field cleared on a timer.
// Personal data outside any doctype - a security event's address and device
// (Stage 49.11.2) - is personalDataSystemColumns, cleared the same way.

// Legal bases. These name the DPDP Act 2023's grounds in plain words; which
// clause of section 7 a "statutory" or "employment" field rests on is for
// counsel to confirm (Stage 47.16 header).
const (
	BasisConsent     = "consent"               // DPDP s.6 - given for a stated purpose, can be withdrawn
	BasisVoluntary   = "voluntary-for-purpose" // given by the person for the transaction itself (s.7 legitimate use)
	BasisEmployment  = "employment"            // held about staff for employment purposes (s.7 legitimate use)
	BasisStatutory   = "statutory"             // a law requires it on the record (GST, income tax, Companies Act)
	BasisNotPersonal = "not-personal"          // a business's own data that only looks personal
)

// PersonalDataField is one row of the register.
type PersonalDataField struct {
	Kind       string // identity, contact, address, demographic, preference, financial, consent, commercial, record, business
	Purpose    string
	LegalBasis string
	Retention  string
	Readers    string
	Review     string // a minimization question for the privacy owner; "" when none
}

// personalDataFieldPattern is what "looks like personal data" means for a
// field name: a contact, address, identity, demographic or financial token as
// a whole word of the snake_case name, or a person-name field.
var personalDataFieldPattern = regexp.MustCompile(`(?i)(^|_)(phone|mobile|whatsapp|sms|email|address|pincode|zip|city|dob|birth|anniversary|gender|pan|aadhaar|aadhar|gstin|bank|ifsc|passport|voter|driving|license|licence|vehicle|uan|esic|salary|father|mother|spouse|religion|caste|blood|medical|health|biometric|photo|signature|ip|latitude|longitude|username|consent)($|_)|(^|_)account_(no|number)$|(^|_)(customer|driver|party|contact|employee|recipient|consignee|nominee|guardian|first|last|full|middle|person)_name$`)

// personDoctypes are the doctypes whose every field is about a person.
var personDoctypes = map[string]bool{"Customer": true, "Employee": true, "Salesman": true, "Applicant": true}

// Retention answers shared by many rows.
const (
	retainCustomer  = "privacy.personal: until consent withdrawal or account closure, then anonymised (privacy_rights.go)"
	retainEmployee  = "employment end, then the statutory HR retention [needs decision: 47.16.2]"
	retainPayroll   = "hr.payroll: employment end, statutory payroll retention, then anonymised"
	retainVendor    = "finance.bank / vendor relationship end [needs decision: 47.16.2]"
	retainRecord    = "kept with the document for its statutory period (GST 72 months, Companies Act 8 years) [needs decision: 47.16.4]"
	retainShipment  = "kept with the order / shipment record for its statutory period [needs decision: 47.16.4]"
	retainUser      = "while the schedule or request exists; removed with it"
	retainBusiness  = "life of the business record"
	readersPOS      = "every operational role (POS and CRM look-up)"
	readersManager  = "Store Manager and Super Admin (sensitive_fields.go)"
	readersAdmin    = "Super Admin only (sensitive_fields.go)"
	readersHR       = "HR and Super Admin"
	retainApplicant = "the hiring decision, then the HR recruitment retention [needs decision: 47.16.2]"
	readersOps      = "warehouse, dispatch and store roles"
	readersFinance  = "finance roles and Super Admin"
	// 49.6.2a (owner decisions, 2026-10-29).
	readersSalesmanManagers = "the roles that manage salesmen - Store Manager / Store Supervisor, Setup Operator - and Super Admin / Admin (sensitive_fields.go)"
	retainGatePassPhone     = "cleared 90 days after the gate pass is made (personalFieldClearings, the hourly retention sweep)"
)

// personalFieldClearing is a personal field that is cleared from a record
// once it has served its purpose, while the record itself is kept.
type personalFieldClearing struct {
	Doctype, Field string
	Days           int // cleared this many days after the record was made
}

// personalFieldClearings (Stage 49.6.2a): a gate pass's driver phone is for
// reaching the driver about the dispatch, so it goes after 90 days; the gate
// pass, the driver's name and the vehicle stay with the dispatch record.
var personalFieldClearings = []personalFieldClearing{
	{Doctype: "GatePass", Field: "driver_phone", Days: 90},
}

// SweepPersonalFieldRetention clears every personalFieldClearings field that
// is past its days, and reports how many records lost it per "Doctype.field".
// It rides the hourly retention sweep (StartIntegrationLogRetentionSweeper),
// batched and held back by a legal hold like every retention delete.
func SweepPersonalFieldRetention(tenantID string) (map[string]int64, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	out := map[string]int64{}
	clearings := append([]personalFieldClearing{}, personalFieldClearings...)
	for i := range clearings {
		// 170.38: the retention_policies row sets the days; no row keeps the code default.
		clearings[i].Days = RetentionDays(tenantID, clearings[i].Doctype, clearings[i].Field, clearings[i].Days)
	}
	clearings = append(clearings, extraFieldClearings(tenantID)...)
	for _, c := range clearings {
		n, err := retentionClearField(tenantID, schema, c.Doctype, c.Field, c.Days)
		if err != nil {
			return out, err
		}
		if n > 0 {
			out[c.Doctype+"."+c.Field] = n
			LogAuditEvent(tenantID, "system", "PERSONAL_DATA_RETENTION", "Success",
				fmt.Sprintf("%s.%s cleared on %d record(s) made more than %d days ago (49.6.2a)", c.Doctype, c.Field, n, c.Days))
		}
	}
	// 49.6.2: a delivered or closed web-shop order's buyer e-mail, on the same tick.
	if n, err := clearDeliveredOrderEmails(tenantID, schema); err != nil {
		return out, err
	} else if n > 0 {
		out["SalesOrder.customer_email"] = n
		LogAuditEvent(tenantID, "system", "PERSONAL_DATA_RETENTION", "Success",
			fmt.Sprintf("SalesOrder.customer_email cleared on %d delivered or closed order(s) (49.6.2)", n))
	}
	// Stage 49.11.2: a security event's address and device, on the same tick.
	auditDays := RetentionDays(tenantID, "audit_logs", "source_ip", auditSourceRetentionDays)
	n, err := clearAuditSourceFields(tenantID, schema, auditDays)
	if err != nil {
		return out, err
	}
	if n > 0 {
		out["audit_logs.source_ip"] = n
		LogAuditEvent(tenantID, "system", "PERSONAL_DATA_RETENTION", "Success",
			fmt.Sprintf("audit_logs.source_ip and device cleared on %d event(s) older than %d days (49.11.2)", n, auditSourceRetentionDays))
	}
	// Stage 47.16.3: the address a user last signed in from, on the same tick.
	if n, err := clearUserSignInAddress(tenantID, schema, RetentionDays(tenantID, "users", "last_sign_in_ip", auditSourceRetentionDays)); err != nil {
		return out, err
	} else if n > 0 {
		out["users.last_sign_in_ip"] = n
		LogAuditEvent(tenantID, "system", "PERSONAL_DATA_RETENTION", "Success",
			fmt.Sprintf("users.last_sign_in_ip cleared on %d account(s) last signed in more than %d days ago (47.16.3)", n, auditSourceRetentionDays))
	}
	return out, nil
}

// clearDeliveredOrderEmails (49.6.2, owner's answer) removes the buyer's e-mail
// from a sales order once it is Delivered or Closed: it was there for order
// updates, and the Customer record keeps the address the person is reached at.
// Batched and held back by a legal hold like retentionClearField; the key is
// removed, so the change log row does not copy the address back out.
func clearDeliveredOrderEmails(tenantID, schema string) (int64, error) {
	if held, err := tenantLegalHold(tenantID); err != nil || held {
		return 0, err
	}
	stmt := fmt.Sprintf(`UPDATE %[1]s.documents SET data = data - 'customer_email', updated_at = CURRENT_TIMESTAMP, version = version + 1,
			updated_by = 'system', edit_reason = 'personal data retention'
		WHERE ctid IN (SELECT ctid FROM %[1]s.documents WHERE doctype = 'SalesOrder' AND data->>'customer_email' IS NOT NULL
			AND (data->>'order_status' IN ('Delivered', 'Closed') OR status IN ('Delivered', 'Closed')) LIMIT %[2]d)`, schema, retentionBatchRows)
	var total int64
	for i := 0; i < retentionMaxBatches; i++ {
		res, err := db.DB.Exec(stmt)
		if err != nil {
			return total, err
		}
		n, _ := res.RowsAffected()
		total += n
		if n < retentionBatchRows {
			break
		}
	}
	return total, nil
}

// billingUnlessShipping (49.6.2, owner's answer) is the billing address worth
// keeping on an order: none when it is the shipping address the order holds.
func billingUnlessShipping(bill, ship string) string {
	norm := func(s string) string { return strings.Join(strings.Fields(strings.ToLower(s)), " ") }
	if norm(bill) == norm(ship) {
		return ""
	}
	return bill
}

// auditSourceRetentionDays is how long a security event keeps the address and
// device it came from: CERT-In's rolling 180 days of logs, then cleared while
// the event itself stays (Stage 49.11.2).
const auditSourceRetentionDays = 180

// personalDataSystemColumns (Stage 49.11.2) is the register for personal data
// the server writes into its own tables rather than a doctype - one row per
// "table.column", the same fields as personalDataRegister.
// TestStage49112SourceAndDeviceAreRegisteredAndCleared holds it to the schema.
var personalDataSystemColumns = map[string]PersonalDataField{
	"audit_logs.source_ip": pdField("identity", "Trace a security event to where it came from and tell an attack from a user's mistake (CERT-In log directions)",
		BasisStatutory, retainAuditSource, readersAudit),
	"audit_logs.device": pdField("identity", "The browser or tool family and operating system of a security event - no versions, never the raw user agent",
		BasisStatutory, retainAuditSource, readersAudit),
	"users.last_sign_in_ip": pdField("identity", "The address a person last signed in from, shown beside the last sign-in so an unfamiliar one stands out (CERT-In log directions, 47.16.3)",
		BasisStatutory, retainSignInAddress, readersAudit),
	"golive_records.created_by": pdField("identity", "Who answered, evidenced, waived or signed a go-live line - a sign-off must name a person (47.12.7, 49.17.3)",
		BasisEmployment, retainGoLiveRecord, readersGoLive),
	"notification_decisions.decided_by": pdField("identity", "Who decided whether to tell a regulator or customer about an incident - the record must name a person (49.12.5)",
		BasisStatutory, retainIncidentRecord, readersIncident),
	"notification_decisions.approver": pdField("identity", "The named legal or privacy approver of that decision, and who approved it (49.12.5)",
		BasisStatutory, retainIncidentRecord, readersIncident),
}

const (
	retainGoLiveRecord   = "kept with the go-live record as evidence; never swept"
	readersGoLive        = "the client's administrators (Go-live) and the platform operator"
	retainIncidentRecord = "kept with the incident record as evidence; never swept"
	readersIncident      = "the client's administrators (Settings > Monitoring > Security Events: Notification decisions) and the platform operator"
)

const retainSignInAddress = "cleared 180 days after that sign-in (auditSourceRetentionDays, the hourly retention sweep); kept while the client is under legal hold; the account row itself stays"

const (
	retainAuditSource = "cleared 180 days after the event (auditSourceRetentionDays, the hourly retention sweep); kept while the client is under legal hold; never archived"
	readersAudit      = "the client's administrators (Settings > Monitoring > Security Events: Trace a request, the evidence pack) and the platform operator"
)

// PersonalDataSystemColumns returns the system-column register, sorted by key.
func PersonalDataSystemColumns() []string {
	out := make([]string, 0, len(personalDataSystemColumns))
	for k := range personalDataSystemColumns {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// clearAuditSourceFields nulls the address and device of audit rows older than
// days, in batches and never under a legal hold. Those rows are signed and
// stamped in naive UTC (utcStamp); neither column is in the signature or a
// checkpoint digest, so the evidence still verifies.
func clearAuditSourceFields(tenantID, schema string, days int) (int64, error) {
	if days <= 0 {
		return 0, nil
	}
	if held, err := tenantLegalHold(tenantID); err != nil || held {
		return 0, err
	}
	stmt := fmt.Sprintf(`UPDATE %[1]s.audit_logs SET source_ip = NULL, device = NULL
		WHERE ctid IN (SELECT ctid FROM %[1]s.audit_logs WHERE (source_ip IS NOT NULL OR device IS NOT NULL)
			AND created_at < $1::timestamp LIMIT %[2]d)`, schema, retentionBatchRows)
	cutoff := utcStamp(time.Now().AddDate(0, 0, -days))
	var total int64
	for i := 0; i < retentionMaxBatches; i++ {
		res, err := db.DB.Exec(stmt, cutoff)
		if err != nil {
			return total, err
		}
		n, _ := res.RowsAffected()
		total += n
		if n < retentionBatchRows {
			break
		}
	}
	return total, nil
}

func pdField(kind, purpose, basis, retention, readers string) PersonalDataField {
	return PersonalDataField{Kind: kind, Purpose: purpose, LegalBasis: basis, Retention: retention, Readers: readers}
}

func businessField(purpose string) PersonalDataField {
	return pdField("business", purpose, BasisNotPersonal, retainBusiness, "roles that read the master")
}

// personalDataRegister is doctype -> field -> row.
var personalDataRegister = map[string]map[string]PersonalDataField{
	"CustomOrderQuote": {
		"customer_name": pdField("identity", "Name on a custom order quote", BasisVoluntary, retainRecord, readersPOS),
	},
	"PurchaseOrder": {
		"ship_to_address": pdField("address", "Tell the vendor where to ship a drop-ship order", BasisVoluntary, retainShipment, readersOps),
	},
	"Customer": {
		// 148.43: brands this buyer may buy.
		"allowed_brands":         pdField("preference", "Brands this buyer may buy", BasisVoluntary, retainCustomer, readersPOS),
		"brand_restriction":      pdField("preference", "Whether another brand warns or is refused", BasisVoluntary, retainCustomer, readersPOS),
		"brand_restriction_from": pdField("preference", "First day the brand rule applies", BasisVoluntary, retainCustomer, readersPOS),
		"brand_restriction_to":   pdField("preference", "Last day the brand rule applies", BasisVoluntary, retainCustomer, readersPOS),
		// 148.31: how this buyer's orders roll up into a summary invoice.
		"summary_invoice":          pdField("preference", "Bill this buyer's orders on one summary invoice", BasisVoluntary, retainCustomer, readersPOS),
		"bill_to_customer":         pdField("preference", "Whose account the summary invoice bills", BasisVoluntary, retainCustomer, readersPOS),
		"group_by_customer_po":     pdField("preference", "Separate summary invoice per customer PO", BasisVoluntary, retainCustomer, readersPOS),
		"group_by_place_of_supply": pdField("preference", "Separate summary invoice per place of supply", BasisVoluntary, retainCustomer, readersPOS),
		// 148.4: which revenue account the buyer's sales post to.
		"customer_group": pdField("preference", "Posting group that picks the revenue account", BasisVoluntary, retainCustomer, readersPOS),
		// 148.3: credit-control settings on the buyer; the buyer's own terms, held with the master.
		"payment_term":  pdField("preference", "Default payment terms for the buyer's orders and invoices", BasisVoluntary, retainCustomer, readersPOS),
		"credit_stop":   pdField("preference", "Whether an invoice over the credit limit is refused (Yes) or only warned", BasisVoluntary, retainCustomer, readersPOS),
		"one_time":      pdField("preference", "Walk-in buyer kept out of credit exposure and history", BasisVoluntary, retainCustomer, readersPOS),
		"code":          pdField("identity", "Key every sale, invoice and loyalty entry refers to", BasisVoluntary, retainCustomer, readersPOS),
		"name":          pdField("identity", "Name on the bill and the customer look-up", BasisVoluntary, retainCustomer, readersPOS),
		"phone":         pdField("contact", "The till's customer look-up key; e-receipt and order updates", BasisVoluntary, retainCustomer, readersPOS),
		"phone_country": pdField("contact", "Dialling code that makes phone valid for messaging", BasisVoluntary, retainCustomer, readersPOS),
		"email":         pdField("contact", "E-receipt and order updates", BasisVoluntary, retainCustomer, readersPOS),
		"address":       pdField("address", "Delivery and the address printed on a B2B invoice", BasisVoluntary, retainCustomer, readersPOS),
		"address_line2": pdField("address", "Delivery and the address printed on a B2B invoice", BasisVoluntary, retainCustomer, readersPOS),
		"city":          pdField("address", "Delivery; CRM segment by city", BasisVoluntary, retainCustomer, readersPOS),
		"state":         pdField("address", "GST place of supply", BasisStatutory, retainCustomer, readersPOS),
		"state_code":    pdField("address", "GST place of supply (state code on the invoice)", BasisStatutory, retainCustomer, readersPOS),
		"pincode":       pdField("address", "Delivery serviceability and courier booking", BasisVoluntary, retainCustomer, readersPOS),
		// 49.6.2a (owner decision, 2026-10-29): asked for only when a bill is
		// over the Rule 114B threshold - Rs 2,00,000 a sale - by the till and
		// by checkout (CheckHighValueSale, POSOFF-0867); optional everywhere else.
		"pan":   pdField("identity", "Income-tax PAN, asked for only on a sale over the Rule 114B threshold (Rs 2,00,000 a bill; POSOFF-0867)", BasisStatutory, retainCustomer, readersPOS),
		"gstin": pdField("identity", "Buyer GSTIN on a B2B tax invoice", BasisStatutory, retainCustomer, readersPOS),
		// 49.6.2a (owner decision): marketing data, held on consent - optional
		// at capture and required nowhere (TestStage4962aMinimisationAnswers).
		"date_of_birth":       pdField("demographic", "Marketing: birthday offers and lifecycle campaigns (crm_lifecycle.go); held on consent, optional", BasisConsent, retainCustomer, readersManager),
		"date_of_anniversary": pdField("demographic", "Marketing: anniversary offers and lifecycle campaigns (crm_lifecycle.go); held on consent, optional", BasisConsent, retainCustomer, readersPOS),
		"gender":              pdField("demographic", "Marketing: CRM segments and the customer dashboard breakdown; held on consent, optional", BasisConsent, retainCustomer, readersPOS),
		"sizes":               pdField("preference", "Size preferences for clienteling and recommendations", BasisConsent, retainCustomer, readersPOS),
		"preferred_store":     pdField("preference", "Clienteling and CRM segment", BasisVoluntary, retainCustomer, readersPOS),
		"preferred_salesman":  pdField("preference", "Clienteling - who serves this customer", BasisVoluntary, retainCustomer, readersPOS),
		"tags":                pdField("preference", "CRM labels set by staff", BasisVoluntary, retainCustomer, readersPOS),
		"clevertap_segments":  pdField("preference", "Segments synced from the marketing platform", BasisConsent, retainCustomer, readersPOS),
		"loyalty_points":      pdField("commercial", "Loyalty balance the customer redeems", BasisVoluntary, retainCustomer, readersPOS),
		"loyalty_tier":        pdField("commercial", "Loyalty tier benefits at the till", BasisVoluntary, retainCustomer, readersPOS),
		"price_list_code":     pdField("commercial", "Customer-specific pricing", BasisVoluntary, retainCustomer, readersPOS),
		"credit_limit":        pdField("commercial", "Credit-sale control", BasisVoluntary, retainCustomer, readersPOS),
		"status":              pdField("record", "Active / inactive record state", BasisVoluntary, retainCustomer, readersPOS),
		"merged_into":         pdField("record", "Points a merged duplicate at the surviving customer", BasisVoluntary, retainCustomer, readersPOS),
		"walk_in":             pdField("record", "Marks a store's anonymous walk-in placeholder", BasisVoluntary, retainCustomer, readersPOS),
		"walk_in_store":       pdField("record", "The store a walk-in placeholder belongs to", BasisVoluntary, retainCustomer, readersPOS),
		"consent_sms":         pdField("consent", "Marketing consent for SMS (crm_consent.go send gate)", BasisConsent, retainCustomer, readersPOS),
		"consent_whatsapp":    pdField("consent", "Marketing consent for WhatsApp", BasisConsent, retainCustomer, readersPOS),
		"consent_email":       pdField("consent", "Marketing consent for e-mail", BasisConsent, retainCustomer, readersPOS),
		"consent_updated_at":  pdField("consent", "When consent last changed - proof for the consent record", BasisConsent, retainCustomer, readersPOS),
		"consent_source":      pdField("consent", "Where consent was given - proof for the consent record", BasisConsent, retainCustomer, readersPOS),

		// 146.2.5: a member stopped from earning / redeeming, with why, who and when.
		"loyalty_blocked":      pdField("commercial", "Stops this customer earning or redeeming loyalty points", BasisVoluntary, retainCustomer, readersPOS),
		"loyalty_block_reason": pdField("record", "Why the customer is blocked from loyalty (required to block, CUSTOM-0692)", BasisVoluntary, retainCustomer, readersPOS),
		"loyalty_blocked_by":   pdField("record", "Staff user who blocked the customer from loyalty", BasisVoluntary, retainCustomer, readersPOS),
		"loyalty_blocked_at":   pdField("record", "When the customer was blocked from loyalty", BasisVoluntary, retainCustomer, readersPOS),
	},
	"Employee": {
		"code":              pdField("identity", "Key for attendance, payroll and access", BasisEmployment, retainEmployee, readersHR),
		"name":              pdField("identity", "Name on HR records and payslips", BasisEmployment, retainEmployee, readersHR),
		"department":        pdField("record", "Reporting line and cost allocation", BasisEmployment, retainEmployee, readersHR),
		"designation":       pdField("record", "Job title on the HR record and on HR letters (49.6.2a: kept)", BasisEmployment, retainEmployee, readersHR),
		"location":          pdField("record", "Work location for attendance and store access", BasisEmployment, retainEmployee, readersHR),
		"reporting_manager": pdField("record", "Approval routing and the HR roster report", BasisEmployment, retainEmployee, readersHR),
		"user_id":           pdField("identity", "Links the employee to their sign-in account", BasisEmployment, retainEmployee, readersHR),
		"status":            pdField("record", "Active / exited record state", BasisEmployment, retainEmployee, readersHR),
		"date_of_joining":   pdField("record", "Service period for statutory benefits", BasisEmployment, retainEmployee, readersHR),
		"date_of_exit":      pdField("record", "Service period; final settlement", BasisEmployment, retainEmployee, readersHR),
		"bank_account_no":   pdField("financial", "Salary payment", BasisEmployment, retainPayroll, readersAdmin),
		"bank_ifsc":         pdField("financial", "Salary payment", BasisEmployment, retainPayroll, readersAdmin),
		// Ask 170: positions, statutory payroll, expense grade and project cost.
		"position":                pdField("record", "Place in the organisation chart (170.17)", BasisEmployment, retainEmployee, readersHR),
		"manager":                 pdField("record", "Direct manager: approval routing and the team view (170.17, 170.26)", BasisEmployment, retainEmployee, readersHR),
		"work_state":              pdField("record", "State whose labour welfare fund applies (170.23)", BasisEmployment, retainEmployee, readersHR),
		"grade":                   pdField("record", "Grade that sets expense limits (170.29)", BasisEmployment, retainEmployee, readersHR),
		"pan":                     pdField("identity", "PAN for TDS and Form 24Q (170.23)", BasisStatutory, retainPayroll, readersHR),
		"uan":                     pdField("identity", "UAN for the EPF ECR file (170.23)", BasisStatutory, retainPayroll, readersHR),
		"tax_regime":              pdField("financial", "Income-tax regime for monthly TDS (170.23)", BasisStatutory, retainPayroll, readersHR),
		"tax_declared_deductions": pdField("financial", "Declared deductions that lower TDS (170.23)", BasisStatutory, retainPayroll, readersAdmin),
		"cost_rate":               pdField("financial", "Hourly cost charged to projects from timesheets (170.31)", BasisEmployment, retainPayroll, readersAdmin),
	},
	// Ask 170.18: a job applicant, read by HR only.
	"Applicant": {
		"code":           pdField("identity", "Key for the applicant through the hiring stages", BasisVoluntary, retainApplicant, readersHR),
		"opening":        pdField("record", "The job opening applied for", BasisVoluntary, retainApplicant, readersHR),
		"applicant_name": pdField("identity", "Name on the application and the offer", BasisVoluntary, retainApplicant, readersHR),
		"email":          pdField("contact", "Reach the applicant about interviews and the offer", BasisVoluntary, retainApplicant, readersHR),
		"phone":          pdField("contact", "Reach the applicant about interviews and the offer", BasisVoluntary, retainApplicant, readersHR),
		"notes":          pdField("record", "Interview notes", BasisVoluntary, retainApplicant, readersHR),
		"status":         pdField("record", "Hiring stage", BasisVoluntary, retainApplicant, readersHR),
	},
	"Salesman": {
		"name":       pdField("identity", "Sales attribution and incentive", BasisEmployment, retainEmployee, readersPOS),
		"store":      pdField("record", "The store the salesman sells at", BasisEmployment, retainEmployee, readersPOS),
		"phone":      pdField("contact", "Reach the salesman about a customer or order", BasisEmployment, retainEmployee, readersSalesmanManagers),
		"is_default": pdField("record", "The store's default salesman at the till", BasisEmployment, retainEmployee, readersPOS),
		"status":     pdField("record", "Active / inactive record state", BasisEmployment, retainEmployee, readersPOS),
	},

	// --- Copies of a person's details on a transaction ---------------------
	"POSInvoice":   {"customer_phone": pdField("contact", "E-receipt and the bill look-up when the sale has no customer record", BasisVoluntary, retainRecord, readersPOS)},
	"SalesInvoice": {"customer_gstin": pdField("identity", "Buyer GSTIN on the tax invoice", BasisStatutory, retainRecord, readersFinance)},
	"SalesOrder": {
		"customer_name":          pdField("identity", "Deliver the order and print the label", BasisVoluntary, retainShipment, readersOps),
		"customer_phone":         pdField("contact", "Courier contact for the delivery", BasisVoluntary, retainShipment, readersOps),
		"shipping_address":       pdField("address", "Delivery address", BasisVoluntary, retainShipment, readersOps),
		"shipping_address_line2": pdField("address", "Delivery address", BasisVoluntary, retainShipment, readersOps),
		"shipping_city":          pdField("address", "Delivery address", BasisVoluntary, retainShipment, readersOps),
		"shipping_pincode":       pdField("address", "Delivery address and courier serviceability", BasisVoluntary, retainShipment, readersOps),
	},
	"LogisticsBooking": {"destination_pincode": pdField("address", "Courier rate and serviceability", BasisVoluntary, retainShipment, readersOps)},
	"DeliveryChallan": {
		"party_name":    pdField("identity", "Consignee on the delivery challan (GST Rule 55)", BasisStatutory, retainRecord, readersOps),
		"party_address": pdField("address", "Consignee address on the delivery challan", BasisStatutory, retainRecord, readersOps),
		"party_gstin":   pdField("identity", "Consignee GSTIN on the delivery challan", BasisStatutory, retainRecord, readersOps),
		"vehicle_no":    pdField("identity", "Vehicle on the challan / e-way bill", BasisStatutory, retainRecord, readersOps),
	},

	// --- Third parties at the dock ----------------------------------------
	"GatePass": {
		"driver_name":    pdField("identity", "Who took the goods out of the gate", BasisVoluntary, retainRecord, readersOps),
		"driver_phone":   pdField("contact", "Reach the driver about the dispatch", BasisVoluntary, retainGatePassPhone, readersOps),
		"vehicle_number": pdField("identity", "Vehicle that took the goods out", BasisVoluntary, retainRecord, readersOps),
	},
	"GRN":         {"vehicle_no": pdField("identity", "Vehicle that delivered the goods", BasisVoluntary, retainRecord, readersOps)},
	"GateEntry":   {"vehicle_number": pdField("identity", "Vehicle that brought the goods to the gate", BasisVoluntary, retainRecord, readersOps)},
	"YardCheckIn": {"driver_name": pdField("identity", "Who is in the yard", BasisVoluntary, retainRecord, readersOps)},
	"Trailer":     {"license_plate": pdField("identity", "Identify the trailer in the yard", BasisVoluntary, retainBusiness, readersOps)},

	// --- Staff addresses for reports and requests -------------------------
	"DashboardDigest":      {"recipient_email": pdField("contact", "Deliver the scheduled digest", BasisEmployment, retainUser, "the schedule's owner and Super Admin")},
	"ScheduledReport":      {"recipient_email": pdField("contact", "Deliver the scheduled report", BasisEmployment, retainUser, "the schedule's owner and Super Admin")},
	"PIMExportSchedule":    {"recipient_email": pdField("contact", "Deliver the scheduled export", BasisEmployment, retainUser, "the schedule's owner and Super Admin")},
	"PIMFeed":              {"recipient_email": pdField("contact", "Deliver the feed file", BasisEmployment, retainUser, "the feed's owner and Super Admin")},
	"PasswordResetRequest": {"target_username": pdField("identity", "Whose password a dual-control reset is for", BasisEmployment, retainUser, readersAdmin)},
	"AccessChangeRequest":  {"target_username": pdField("identity", "Whose access a maker-checker access change is for (49.2.1)", BasisEmployment, retainUser, readersAdmin)},

	// --- Suppliers (a sole proprietor's details are personal data) --------
	"Vendor": {
		"address":             pdField("address", "Supplier address on purchase orders and GST records", BasisVoluntary, retainVendor, readersFinance),
		"address_line2":       pdField("address", "Supplier address on purchase orders and GST records", BasisVoluntary, retainVendor, readersFinance),
		"city":                pdField("address", "Supplier address", BasisVoluntary, retainVendor, readersFinance),
		"pincode":             pdField("address", "Supplier address", BasisVoluntary, retainVendor, readersFinance),
		"contact_phone":       pdField("contact", "Reach the supplier about orders", BasisVoluntary, retainVendor, readersFinance),
		"contact_email":       pdField("contact", "Send purchase orders", BasisVoluntary, retainVendor, readersFinance),
		"gstin":               pdField("identity", "Supplier GSTIN for input-tax credit", BasisStatutory, retainVendor, readersFinance),
		"pan":                 pdField("identity", "Supplier PAN for the TDS return (Form 140) and certificates (Form 131)", BasisStatutory, retainVendor, readersFinance),
		"bank_account_number": pdField("financial", "Pay the supplier", BasisVoluntary, retainVendor, readersAdmin),
		"bank_ifsc":           pdField("financial", "Pay the supplier", BasisVoluntary, retainVendor, readersAdmin),
		// 168.3: onboarding flags that a document was seen; the documents are not kept here.
		"doc_gstin_checked":      businessField("Onboarding check that the GSTIN certificate was seen"),
		"doc_pan_checked":        businessField("Onboarding check that the PAN card was seen"),
		"doc_bank_proof_checked": businessField("Onboarding check that the bank proof was seen"),
	},
	// 170.36: a line of the GSTR-2B file.
	"Gstr2bLine": {"supplier_gstin": pdField("identity", "Supplier GSTIN from GSTR-2B, matched to vendor bills", BasisStatutory, retainRecord, readersFinance)},

	// --- The business's own data: listed so the decision is written down --
	"BankAccount": {
		"account_number": businessField("The company's own bank account"),
		"bank_name":      businessField("The company's own bank account"),
		"ifsc_code":      businessField("The company's own bank account"),
	},
	"AcquirerSettlement": {"bank_line": businessField("The company's bank statement line a card / UPI settlement matched")},
	"BankStatementLine":  {"bank_account": businessField("Which company account a statement line belongs to")},
	"BankPostingRule":    {"bank_account": businessField("Company account a bank-line posting rule applies to")},
	"TDSDeposit":         {"bank_account": businessField("Company account the TDS was paid from")},
	"CourierServiceArea": {"pincode_prefix": businessField("Areas a courier serves")},
	// 146.4.4: the centre of a pin-code area, for how far a store ships - not a person's location.
	"PinCode": {
		"latitude":  businessField("Centre of a pin-code area, for the store-to-customer shipping distance"),
		"longitude": businessField("Centre of a pin-code area, for the store-to-customer shipping distance"),
	},
	"LegalEntity": {
		"address":       businessField("Registered address on invoices"),
		"address_line2": businessField("Registered address on invoices"),
		"city":          businessField("Registered address on invoices"),
		"pincode":       businessField("Registered address on invoices"),
		"contact_phone": businessField("Company contact on invoices"),
		"email":         businessField("Company contact on invoices"),
		"gstin":         businessField("Seller GSTIN on invoices"),
		"bank_account":  businessField("Company bank details printed on invoices"),
		"bank_ifsc":     businessField("Company bank details printed on invoices"),
		"bank_name":     businessField("Company bank details printed on invoices"),
	},
	"TransferInvoice": { // 340.17: both sides are the company's own legal entities
		"from_gstin": businessField("Sending legal entity's own GSTIN on a stock transfer invoice"),
		"to_gstin":   businessField("Receiving legal entity's own GSTIN on a stock transfer invoice"),
	},
	"Location": {
		"address":       businessField("Store / warehouse address"),
		"address_line2": businessField("Store / warehouse address"),
		"city":          businessField("Store / warehouse address"),
		"pincode":       businessField("Store / warehouse address; courier pickup"),
		"contact_phone": businessField("Store contact"),
		"email":         businessField("Store contact"),
	},
}

// personalDataJSONOnly (49.6.2) holds personal values kept only inside a
// document's JSON (documents.data): written by a connector or an edit, with no
// doctype_fields row, so the schema-driven sweep above cannot see them.
// TestPersonalDataJSONOnlyRowsAreComplete keeps the list honest: a field that
// gains a doctype_fields row moves to personalDataRegister.
var personalDataJSONOnly = map[string]map[string]PersonalDataField{
	"SalesOrder": {
		// 49.6.2, owner's answers: the e-mail goes once the order is delivered;
		// a billing address equal to the shipping address is not stored.
		"customer_email": pdField("contact", "Order updates and the e-receipt for a web-shop order (Shopify sync)", BasisVoluntary,
			"until the order is Delivered or Closed; the hourly sweep then removes it (the Customer record keeps the address)", readersOps),
		"billing_address": pdField("address", "Billing address of a web-shop order when it differs from the shipping address; GST place of supply", BasisStatutory, retainShipment, readersOps),
		// 215.15: what the channel sent; customer_phone holds the cleaned copy.
		"customer_phone_as_received": pdField("contact", "The phone exactly as the channel sent it, beside the cleaned one the bill uses", BasisVoluntary, retainShipment, readersOps),
	},
}

// PersonalDataJSONOnlyQuestions lists the minimisation questions the JSON-only
// rows leave for the owner, as "Doctype.field: question", sorted. They are kept
// apart from PersonalDataReviewQuestions, which TestStage4962aMinimisationAnswers
// holds at zero. The owner answered the SalesOrder two (49.6.2), so it is empty;
// a new JSON-only field that raises a question lists it here.
func PersonalDataJSONOnlyQuestions() []string {
	var out []string
	for dt, fields := range personalDataJSONOnly {
		for f, row := range fields {
			if row.Review != "" {
				out = append(out, dt+"."+f+": "+row.Review)
			}
		}
	}
	sort.Strings(out)
	return out
}

// personalDataKinds and personalDataBases are the allowed vocabularies.
var (
	personalDataKinds = map[string]bool{"identity": true, "contact": true, "address": true, "demographic": true, "preference": true,
		"financial": true, "consent": true, "commercial": true, "record": true, "business": true}
	personalDataBases = map[string]bool{BasisConsent: true, BasisVoluntary: true, BasisEmployment: true, BasisStatutory: true, BasisNotPersonal: true}
)

// IsPersonalDataField reports whether the register must carry a row for
// doctype.field: a field of a person doctype, or a personal-looking name.
func IsPersonalDataField(doctype, field string) bool {
	return personDoctypes[doctype] || personalDataFieldPattern.MatchString(field)
}

// LookupPersonalDataField returns the register row for doctype.field.
func LookupPersonalDataField(doctype, field string) (PersonalDataField, bool) {
	if f, ok := personalDataRegister[doctype][field]; ok {
		return f, true
	}
	f, ok := personalDataJSONOnly[doctype][field]
	return f, ok
}

// PersonalDataReviewQuestions lists every row carrying a minimization
// question, as "Doctype.field: question", sorted.
func PersonalDataReviewQuestions() []string {
	var out []string
	for dt, fields := range personalDataRegister {
		for f, row := range fields {
			if row.Review != "" {
				out = append(out, dt+"."+f+": "+row.Review)
			}
		}
	}
	sort.Strings(out)
	return out
}

// clearUserSignInAddress (Stage 47.16.3) nulls users.last_sign_in_ip on
// accounts whose last sign-in is older than days. The sign-in time stays; never
// under a legal hold.
func clearUserSignInAddress(tenantID, schema string, days int) (int64, error) {
	if days <= 0 {
		return 0, nil
	}
	if held, err := tenantLegalHold(tenantID); err != nil || held {
		return 0, err
	}
	res, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.users SET last_sign_in_ip = NULL
		WHERE last_sign_in_ip IS NOT NULL AND (last_sign_in_at IS NULL OR last_sign_in_at < NOW() - make_interval(days => $1))`, schema), days)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}
