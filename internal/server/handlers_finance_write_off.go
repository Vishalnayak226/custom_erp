package server

import (
	"encoding/json"
	"net/http"

	"wholeops_erp/engines"
)

// handleSalesInvoiceWriteOff (item 340.19) sends what is still open on one
// sales invoice to Approvals as a write-off, with the reason in the body. It
// cannot approve: HR/Admin decides it on Home, one at a time. When an
// approved write-off on the invoice had failed to post, it posts that one.
func handleSalesInvoiceWriteOff(w http.ResponseWriter, r *http.Request) {
	tenantID, userID, _, role := financeActor(r)
	var body struct {
		Reason string `json:"reason"`
	}
	if !decodeFinanceBody(w, r, &body) {
		return
	}
	res, err := engines.RaiseCustomerWriteOff(tenantID, r.PathValue("id"), userID, role, body.Reason)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(res)
}
