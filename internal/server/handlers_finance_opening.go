package server

import (
	"encoding/json"
	"net/http"

	"wholeops_erp/engines"
)

// Item 340.10: opening balances from Tally. Preview reads the file and writes
// nothing; Send keeps it as the company's one opening and sends it to
// Approvals, where HR/Admin decides it. There is no approve call here.

type tallyOpeningBody struct {
	Content  string `json:"content"`
	AsOn     string `json:"as_on"`
	FileName string `json:"file_name"`
}

func handleTallyOpeningPreview(w http.ResponseWriter, r *http.Request) {
	tenantID, _, _, _ := financeActor(r)
	r.Body = http.MaxBytesReader(w, r.Body, 8<<20)
	var body tallyOpeningBody
	if !decodeFinanceBody(w, r, &body) {
		return
	}
	res, err := engines.PreviewTallyOpening(tenantID, body.Content, body.AsOn)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(res)
}

func handleTallyOpeningSend(w http.ResponseWriter, r *http.Request) {
	tenantID, userID, _, role := financeActor(r)
	r.Body = http.MaxBytesReader(w, r.Body, 8<<20)
	var body tallyOpeningBody
	if !decodeFinanceBody(w, r, &body) {
		return
	}
	res, err := engines.SendTallyOpening(tenantID, userID, role, body.Content, body.AsOn, body.FileName)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(res)
}

func handleTallyOpeningStatus(w http.ResponseWriter, r *http.Request) {
	tenantID, _, _, _ := financeActor(r)
	res, err := engines.GetTallyOpening(tenantID)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(res)
}
