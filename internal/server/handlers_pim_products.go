package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"wholeops_erp/engines"
)

// Ask 500: PIM's Products list and one product's page (500.2, 500.4). Both
// only read; whoever may read designs sees them. Filling a field, saving
// content, adding photos and publishing go through their existing endpoints,
// each with its own permission. The engine is engines/pim_products.go.

func handleListPIMProducts(w http.ResponseWriter, r *http.Request) {
	if !requireDocPermission(w, r, "ProductFamily", "read", "You do not have permission to see designs") {
		return
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	list, err := engines.ListPIMProducts(r.Header.Get("Resolved-Tenant-ID"), strings.TrimSpace(q.Get("stage")), q.Get("q"), limit, offset)
	if err != nil {
		writeEngineError(w, r, err, http.StatusInternalServerError)
		return
	}
	_ = json.NewEncoder(w).Encode(list)
}

func handleGetPIMProduct(w http.ResponseWriter, r *http.Request) {
	if !requireDocPermission(w, r, "ProductFamily", "read", "You do not have permission to see designs") {
		return
	}
	p, err := engines.GetPIMProduct(r.Header.Get("Resolved-Tenant-ID"), r.PathValue("design"))
	if err != nil {
		writeImageError(w, r, err) // not on the list is 404, the rest 422
		return
	}
	_ = json.NewEncoder(w).Encode(p)
}
