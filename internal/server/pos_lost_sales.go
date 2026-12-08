package server

// Item 323.17 (ask 331): "Asked, not in stock" at the till
// (engines/pos_lost_sales.go).

import (
	"encoding/json"
	"net/http"
	"wholeops_erp/engines"
)

// handlePOSLostSaleOffer: GET ?store=&sku= - whether the store records lost
// sales and the item's substitute.
func handlePOSLostSaleOffer(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	store := firstNonBlank(q.Get("store"), r.Header.Get("Resolved-Location"))
	out, err := engines.LostSaleOfferFor(r.Header.Get("Resolved-Tenant-ID"), q.Get("sku"), store)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Failed to check the store")
		return
	}
	_ = json.NewEncoder(w).Encode(out)
}

// handlePOSLostSale: POST {sku, location, qty, substitute} - at a store the
// user works at.
func handlePOSLostSale(w http.ResponseWriter, r *http.Request) {
	var req engines.LostSaleInput
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid request")
		return
	}
	req.Location = firstNonBlank(req.Location, r.Header.Get("Resolved-Location"))
	if !requireStoreAccess(w, r, req.Location) {
		return
	}
	out, err := engines.RecordLostSale(r.Header.Get("Resolved-Tenant-ID"), r.Header.Get("Resolved-Username"), req)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(out)
}
