package engines

import (
	"database/sql"
	"fmt"
	"log"
	"time"
	"wholeops_erp/db"
)

// Stage 26.6.8: intercompany/cost-center/profit-center postings and
// reports - extends Stage 17.9's Department/CostCenter masters (zero
// validation function, never referenced in postings before this) into
// finance postings via PostDoubleEntry's new additive PostingOptions
// (engines/finance.go).

// validateCostCenterReferenceInSchema/validateDepartmentReferenceInSchema
// mirror ValidateLocationReference's exact validate-against-active-master
// pattern (engines/location_masters.go) - a transaction may only reference
// a code that exists in the master and is Active. Empty is always valid
// (both fields are optional). Schema-level (not tenantID-facing) since
// PostDoubleEntry/createJournalVoucherInSchema already have the schema and
// would otherwise pay a redundant db.GetTenantSchema round trip.
func validateCostCenterReferenceInSchema(schema, costCenter string) error {
	if costCenter == "" {
		return nil
	}
	var status string
	err := db.DB.QueryRow(fmt.Sprintf(
		`SELECT status FROM %s.documents WHERE doctype = 'CostCenter' AND id = $1 AND deleted_at IS NULL`, schema),
		costCenter).Scan(&status)
	if err == sql.ErrNoRows {
		return fmt.Errorf("cost center '%s' is not a registered CostCenter", costCenter)
	}
	if err != nil {
		return err
	}
	if status != "Active" {
		return fmt.Errorf("cost center '%s' is not Active", costCenter)
	}
	return nil
}

func validateDepartmentReferenceInSchema(schema, department string) error {
	if department == "" {
		return nil
	}
	var status string
	err := db.DB.QueryRow(fmt.Sprintf(
		`SELECT status FROM %s.documents WHERE doctype = 'Department' AND id = $1 AND deleted_at IS NULL`, schema),
		department).Scan(&status)
	if err == sql.ErrNoRows {
		return fmt.Errorf("department '%s' is not a registered Department", department)
	}
	if err != nil {
		return err
	}
	if status != "Active" {
		return fmt.Errorf("department '%s' is not Active", department)
	}
	return nil
}

// validateCostCenterReference/validateDepartmentReference are the
// tenantID-facing forms, for callers (e.g. PostDoubleEntry) that don't
// already have the schema resolved.
func validateCostCenterReference(tenantID, costCenter string) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	return validateCostCenterReferenceInSchema(schema, costCenter)
}

func validateDepartmentReference(tenantID, department string) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	return validateDepartmentReferenceInSchema(schema, department)
}

// GetCostCenterPL groups Revenue/Expense gl_postings by cost_center (rows
// with no cost_center tagged land under "Unassigned") between [startDate,
// endDate] - the cost-center-wise counterpart to GetProfitAndLoss
// (engines/finance_reports.go), reading the column Stage 26.6.8
// adds where present.
func GetCostCenterPL(tenantID, startDate, endDate string) ([]map[string]interface{}, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	if startDate == "" || endDate == "" {
		return nil, fmt.Errorf("start and end are required")
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT COALESCE(p.cost_center, 'Unassigned') AS cost_center, a.account_type,
		       CASE WHEN a.account_type = 'Revenue' THEN COALESCE(SUM(p.credit), 0) - COALESCE(SUM(p.debit), 0)
		            ELSE COALESCE(SUM(p.debit), 0) - COALESCE(SUM(p.credit), 0) END AS amount
		FROM %s.gl_postings p JOIN %s.gl_accounts a ON a.account_code = p.account_code
		WHERE a.account_type IN ('Revenue', 'Expense') AND p.created_at >= public.erp_day_start($1::date) AND p.created_at < public.erp_day_start($2::date + 1)
		GROUP BY COALESCE(p.cost_center, 'Unassigned'), a.account_type
		ORDER BY cost_center, a.account_type`, schema, schema), startDate, endDate)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	totals := map[string]float64{}
	var out []map[string]interface{}
	for rows.Next() {
		var costCenter, accountType string
		var amountPaise int64
		if err := rows.Scan(&costCenter, &accountType, &amountPaise); err != nil {
			return nil, err
		}
		amount := PaiseToRupees(amountPaise)
		if accountType == "Revenue" {
			totals[costCenter] += amount
		} else {
			totals[costCenter] -= amount
		}
		out = append(out, map[string]interface{}{
			"cost_center": costCenter, "account_type": accountType, "amount": amount,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, costCenter := range sortedStringKeys(totals) {
		out = append(out, map[string]interface{}{
			"cost_center": costCenter, "account_type": "Net Profit", "amount": totals[costCenter],
		})
	}
	if out == nil {
		out = []map[string]interface{}{}
	}
	// Stage 93: codes are short now (CC00001), so each row also carries the
	// cost center's name - the store it was made for.
	attachMasterNames(schema, "CostCenter", "cost_center", "cost_center_name", out)
	return out, nil
}

// attachMasterNames puts each row's master record name beside its code
// (Stage 93) - one query for the whole report, a code with no record (the
// "Unassigned" bucket) left with a blank name.
func attachMasterNames(schema, doctype, codeKey, nameKey string, rows []map[string]interface{}) {
	names := map[string]string{}
	if nameRows, err := db.DB.Query(fmt.Sprintf(`SELECT id, COALESCE(data->>'name', '') FROM %s.documents WHERE doctype = $1`, schema), doctype); err == nil {
		for nameRows.Next() {
			var id, name string
			if nameRows.Scan(&id, &name) == nil {
				names[id] = name
			}
		}
		if err := nameRows.Err(); err != nil {
			log.Printf("attachMasterNames: rows: %v", err)
		}
		nameRows.Close()
	}
	for _, row := range rows {
		row[nameKey] = names[fmt.Sprint(row[codeKey])]
	}
}

// GetDepartmentPL (Stage 37.5.2) is GetCostCenterPL's exact shape for the
// Department dimension (Stage 26.6.8's own second whole-posting field) -
// department has never had a dimensioned P&L of its own before this, unlike
// cost_center. Kept as its own small function rather than parameterizing
// GetCostCenterPL, matching this codebase's established preference for two
// short, independently-readable functions over one generalized one.
func GetDepartmentPL(tenantID, startDate, endDate string) ([]map[string]interface{}, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	if startDate == "" || endDate == "" {
		return nil, fmt.Errorf("start and end are required")
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT COALESCE(p.department, 'Unassigned') AS department, a.account_type,
		       CASE WHEN a.account_type = 'Revenue' THEN COALESCE(SUM(p.credit), 0) - COALESCE(SUM(p.debit), 0)
		            ELSE COALESCE(SUM(p.debit), 0) - COALESCE(SUM(p.credit), 0) END AS amount
		FROM %s.gl_postings p JOIN %s.gl_accounts a ON a.account_code = p.account_code
		WHERE a.account_type IN ('Revenue', 'Expense') AND p.created_at >= public.erp_day_start($1::date) AND p.created_at < public.erp_day_start($2::date + 1)
		GROUP BY COALESCE(p.department, 'Unassigned'), a.account_type
		ORDER BY department, a.account_type`, schema, schema), startDate, endDate)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	totals := map[string]float64{}
	var out []map[string]interface{}
	for rows.Next() {
		var department, accountType string
		var amountPaise int64
		if err := rows.Scan(&department, &accountType, &amountPaise); err != nil {
			return nil, err
		}
		amount := PaiseToRupees(amountPaise)
		if accountType == "Revenue" {
			totals[department] += amount
		} else {
			totals[department] -= amount
		}
		out = append(out, map[string]interface{}{
			"department": department, "account_type": accountType, "amount": amount,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, department := range sortedStringKeys(totals) {
		out = append(out, map[string]interface{}{
			"department": department, "account_type": "Net Profit", "amount": totals[department],
		})
	}
	if out == nil {
		out = []map[string]interface{}{}
	}
	attachMasterNames(schema, "Department", "department", "department_name", out) // Stage 93
	return out, nil
}

// dimensionPLDrillDown (Stage 37.5.4) shows the Revenue/Expense gl_postings
// behind one GetCostCenterPL/GetDepartmentPL row - rowKey is the dimension
// value clicked (or "Unassigned" for the null bucket, matched with IS NULL
// rather than a literal string match against a value nothing is ever
// actually stored as).
func dimensionPLDrillDown(tenantID, dimensionColumn, dimensionValue, startDate, endDate string) ([]map[string]interface{}, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	if startDate == "" || endDate == "" {
		return nil, fmt.Errorf("start and end are required")
	}
	matchClause := fmt.Sprintf("p.%s = $3", dimensionColumn)
	args := []interface{}{startDate, endDate, dimensionValue}
	if dimensionValue == "Unassigned" {
		matchClause = fmt.Sprintf("p.%s IS NULL", dimensionColumn)
		args = []interface{}{startDate, endDate}
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT p.account_code, a.account_name, a.account_type, p.document_type, p.document_id, p.debit, p.credit, p.created_at
		FROM %s.gl_postings p JOIN %s.gl_accounts a ON a.account_code = p.account_code
		WHERE a.account_type IN ('Revenue', 'Expense') AND p.created_at >= public.erp_day_start($1::date) AND p.created_at < public.erp_day_start($2::date + 1) AND %s
		ORDER BY p.created_at ASC`, schema, schema, matchClause), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []map[string]interface{}
	for rows.Next() {
		var accountCode, accountName, accountType, docType, docID string
		var debitPaise, creditPaise int64
		var createdAt time.Time
		if err := rows.Scan(&accountCode, &accountName, &accountType, &docType, &docID, &debitPaise, &creditPaise, &createdAt); err != nil {
			return nil, err
		}
		out = append(out, map[string]interface{}{
			"account_code": accountCode, "account_name": accountName, "account_type": accountType,
			"document_type": docType, "document_id": docID,
			"debit": PaiseToRupees(debitPaise), "credit": PaiseToRupees(creditPaise), "created_at": createdAt,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if out == nil {
		out = []map[string]interface{}{}
	}
	return out, nil
}

func init() {
	RegisterReport(ReportDefinition{
		ID: "cost-center-pl", Label: "Cost Center P&L", Category: "Finance",
		Columns: []ReportColumn{
			{Key: "cost_center", Label: "Cost Center"}, {Key: "cost_center_name", Label: "Name"}, {Key: "account_type", Label: "Type"},
			{Key: "amount", Label: "Amount", Sensitive: true},
		},
		Params: []ReportParam{
			{Key: "start", Label: "From", Type: "date", Required: true},
			{Key: "end", Label: "To", Type: "date", Required: true},
		},
		Run: func(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
			return GetCostCenterPL(tenantID, params["start"], params["end"])
		},
		DrillDown: func(tenantID, rowKey string, params map[string]string) ([]map[string]interface{}, error) {
			return dimensionPLDrillDown(tenantID, "cost_center", rowKey, params["start"], params["end"])
		},
	})

	RegisterReport(ReportDefinition{
		ID: "department-pl", Label: "Department P&L", Category: "Finance",
		Columns: []ReportColumn{
			{Key: "department", Label: "Department"}, {Key: "department_name", Label: "Name"}, {Key: "account_type", Label: "Type"},
			{Key: "amount", Label: "Amount", Sensitive: true},
		},
		Params: []ReportParam{
			{Key: "start", Label: "From", Type: "date", Required: true},
			{Key: "end", Label: "To", Type: "date", Required: true},
		},
		Run: func(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
			return GetDepartmentPL(tenantID, params["start"], params["end"])
		},
		DrillDown: func(tenantID, rowKey string, params map[string]string) ([]map[string]interface{}, error) {
			return dimensionPLDrillDown(tenantID, "department", rowKey, params["start"], params["end"])
		},
	})
}
