package server

import (
	"net/http"
	"strings"

	"wholeops_erp/engines"
)

// Ask 336: the warehouse and shipping floor actions name their record by id or
// code. Hiding another store's records from the lists did not stop a store user
// picking, packing, counting or invoicing them by sending the id, so each
// action now holds the record to the read rule its list uses
// (documentReadRule). A record the session cannot see is answered as not
// found, as the generic document API answers it (49.4.7); one that does not
// exist passes, and the action answers it in its own words.

// requireRecordInScope reports whether the action on doctype/id may go on.
// When it may not, the response is written. A record that carries no store is
// held to the one that does (engines.ScopeRecords), and a code more than one
// store uses (a bin) passes when any of its records is the session's.
func requireRecordInScope(w http.ResponseWriter, r *http.Request, doctype, id, action string) bool {
	if strings.TrimSpace(id) == "" || engines.HasFullAccess(r.Header.Get("Resolved-Role")) {
		return true
	}
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	records, err := engines.ScopeRecords(tenantID, doctype, id)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Failed to resolve the access scope for this session")
		return false
	}
	if len(records) == 0 {
		return true
	}
	for _, rec := range records {
		rule, err := sessionReadRule(r, tenantID, rec.Doctype)
		if err != nil {
			writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Failed to resolve the access scope for this session")
			return false
		}
		if rule.seesEveryRow() || rule.visible(rec.Data) {
			return true
		}
	}
	refuseAsNotFound(w, r, tenantID, r.Header.Get("Resolved-User-ID"), action, doctype, id)
	return false
}

// requireRecordsInScope holds every id of a list (the tasks a wave takes).
func requireRecordsInScope(w http.ResponseWriter, r *http.Request, doctype string, ids []string, action string) bool {
	for _, id := range ids {
		if !requireRecordInScope(w, r, doctype, id, action) {
			return false
		}
	}
	return true
}

// requireStoreInScope holds an action that names a store (start a count,
// build a wave, place a hold) to the session's working store, with the words
// a record added for another store is refused with. doctype is the record the
// action makes, whose scope says which roles work across stores.
func requireStoreInScope(w http.ResponseWriter, r *http.Request, doctype, store string) bool {
	store = strings.TrimSpace(store)
	if store == "" {
		return true
	}
	scope, err := engines.ResolveSessionScope(r.Header.Get("Resolved-Tenant-ID"), doctype, engines.SessionScope{
		Role: r.Header.Get("Resolved-Role"), UserID: r.Header.Get("Resolved-User-ID"), LocationCode: r.Header.Get("Resolved-Location")})
	if err != nil {
		writeAPIError(w, r, "GLOBAL-0011", "")
		return false
	}
	if named := engines.LocationOutOfScope(doctype, scope, map[string]interface{}{"location": store, "location_code": store}); named != "" {
		writeAPIErrorDetail(w, r, "GLOBAL-0011", "", engines.LocationOutOfScopeMessage(named, scope.LocationCode))
		return false
	}
	return true
}
