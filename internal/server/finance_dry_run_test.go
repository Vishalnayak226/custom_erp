package server

import (
	"encoding/json"
	"net/http"
	"testing"

	"wholeops_erp/db"
)

// Item 340.16: the dry run of a journal waiting for approval answers its
// lines to a role that may read journals, and nothing to one that may not
// or for a journal that is not there.
func TestFinanceDryRunFollowsTheDocumentReadRule(t *testing.T) {
	db.InitDB(testConnStr())
	const jv = "T34016-SRV-JV"
	db.DB.Exec(`DELETE FROM tenant_default.documents WHERE id = $1`, jv)
	defer db.DB.Exec(`DELETE FROM tenant_default.documents WHERE id = $1`, jv)
	if _, err := db.DB.Exec(`INSERT INTO tenant_default.documents (id, doctype, data, status, created_by)
		VALUES ($1, 'JournalVoucher', $2, 'Pending Approval', 'admin')`, jv,
		`{"status":"Pending Approval","voucher_date":"2026-11-01","lines":"[{\"account_code\":\"5320\",\"debit\":75},{\"account_code\":\"1200\",\"credit\":75}]"}`); err != nil {
		t.Fatalf("seed voucher: %v", err)
	}
	admin, cleanupA := seedStage47User(t, "Super Admin", "HO")
	defer cleanupA()
	noRead, cleanupB := seedStage47User(t, "Employee Self-Service", "HO")
	defer cleanupB()

	handler := apiMiddleware(handleFinanceDryRun)
	path := "/api/v1/finance/dry-run?doctype=JournalVoucher&document_id=" + jv
	rec := doRequest(t, handler, http.MethodGet, path, stage47Token(admin, "Super Admin", "HO"), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin: status %d (%s)", rec.Code, rec.Body.String())
	}
	var res struct {
		Source  string `json:"source"`
		Refused string `json:"refused"`
		Lines   []struct {
			Account string  `json:"account"`
			Debit   float64 `json:"debit"`
			Credit  float64 `json:"credit"`
		} `json:"lines"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.Source != "preview" || len(res.Lines) != 2 || res.Lines[0].Debit != 75 {
		t.Fatalf("admin: %s (%v)", rec.Body.String(), err)
	}
	if rec := doRequest(t, handler, http.MethodGet, path, stage47Token(noRead, "Employee Self-Service", "HO"), nil); rec.Code != http.StatusForbidden {
		t.Errorf("a role that cannot read journals: status %d", rec.Code)
	}
	if rec := doRequest(t, handler, http.MethodGet, "/api/v1/finance/dry-run?doctype=JournalVoucher&document_id=T34016-NOPE", stage47Token(admin, "Super Admin", "HO"), nil); rec.Code != http.StatusForbidden {
		t.Errorf("a missing voucher: status %d", rec.Code)
	}
}
