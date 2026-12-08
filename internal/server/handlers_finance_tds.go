package server

import (
	"encoding/json"
	"net/http"

	"wholeops_erp/engines"
)

// Item 340.8: TDS under the Income-tax Act 2025 - the monthly due list, the
// deposit (sent for approval by the page through /api/v1/approval/submit,
// like a payment run), its challan, and the vendors' Form 131 certificates.
// Form 140 is the registered report "tds-form-140".

func handleTDSDue(w http.ResponseWriter, r *http.Request) {
	rows, err := engines.TDSDueList(r.Header.Get("Resolved-Tenant-ID"), r.URL.Query().Get("fin_year"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"rows": rows, "today": engines.BusinessToday()})
}

func handleCreateTDSDeposit(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Month       string `json:"month"`
		Section     string `json:"section"`
		BankAccount string `json:"bank_account"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Month == "" || req.Section == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields 'month', 'section' and 'bank_account' are required")
		return
	}
	id, amount, err := engines.CreateTDSDeposit(r.Header.Get("Resolved-Tenant-ID"), req.Month, req.Section, req.BankAccount, r.Header.Get("Resolved-User-ID"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"id": id, "amount": amount, "status": "Draft"})
}

func handleRecordTDSChallan(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ChallanNo   string `json:"challan_no"`
		BSRCode     string `json:"bsr_code"`
		DepositDate string `json:"deposit_date"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields 'challan_no', 'bsr_code' and 'deposit_date' are required")
		return
	}
	id := r.PathValue("id")
	if err := engines.RecordTDSChallan(r.Header.Get("Resolved-Tenant-ID"), id, req.ChallanNo, req.BSRCode, req.DepositDate, r.Header.Get("Resolved-User-ID")); err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"id": id, "status": "Deposited"})
}

func handleTDSCertificates(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rows, err := engines.TDSCertificates(r.Header.Get("Resolved-Tenant-ID"), q.Get("fin_year"), q.Get("quarter"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"rows": rows})
}

func handleOpenTDSCertificate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Vendor  string `json:"vendor"`
		FinYear string `json:"fin_year"`
		Quarter string `json:"quarter"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Vendor == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields 'vendor', 'fin_year' and 'quarter' are required")
		return
	}
	id, err := engines.OpenTDSCertificate(r.Header.Get("Resolved-Tenant-ID"), req.Vendor, req.FinYear, req.Quarter, r.Header.Get("Resolved-User-ID"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"id": id})
}

func handleTDSCertificateReceived(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := engines.MarkTDSCertificateReceived(r.Header.Get("Resolved-Tenant-ID"), id, r.Header.Get("Resolved-User-ID")); err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"id": id, "status": "Received"})
}
