package server

import (
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"custom_erp/db"
	"custom_erp/engines"
)

// The generic metadata-driven document engine (GET/POST/PUT/DELETE
// /api/v1/doc/:doctype), permission checks, labels/sequence/prefix config,
// audit/system logs, the Database Schema Design admin screens (DocType
// Builder internally), and industry switching.

// validResetFrequencies (24.21) is the exact 3-value set
// engines/numbering.go's sequence generator understands - anything else
// would otherwise be accepted at save time and only surface as a problem
// later, at sequence-generation time.
var validResetFrequencies = map[string]bool{
	"ANNUAL":  true,
	"MONTHLY": true,
	"NEVER":   true,
}

// validIndustryCodes (24.3) is shared between handleGetIndustries (the
// list a client can pick from) and handleSwitchIndustry (which must reject
// anything outside that same list before it touches the filesystem).
var validIndustryCodes = map[string]bool{
	"JEWELRY":       true,
	"FOOD_BEV":      true,
	"AUTO":          true,
	"CLOTHING":      true,
	"PHARMA":        true,
	"METAL":         true,
	"CONSTRUCTION":  true,
	"MEDICAL":       true,
	"SEMICONDUCTOR": true,
	"AGRICULTURE":   true,
}

// supplierRole is the limited-role login an outside supplier signs in as
// (Stage 26.4.10). Named here rather than repeated as a string literal
// because every one of the row-scoping checks below keys off it, and a typo
// in any one of them would silently disable that check.
const supplierRole = "Supplier"

// supplierScopeField is the field a scoped row is matched on - the Vendor
// code the submission belongs to.
const supplierScopeField = "supplier_code"

// scopeValueExpr renders a scope constraint's field list as the SQL
// expression the list query compares against (Stage 47.1.4). The field names
// come only from engines.doctypeScopes - a compile-time map of literals, not
// from any request input - so they are safe to interpolate; the VALUE is
// always a bound parameter.
//
// NULLIF maps an empty string to NULL so a row storing "" for its scope
// field is treated as missing rather than as a location/employee/owner
// literally named "" - the difference matters because a missing value is
// denied on a mandatory dimension.
func scopeValueExpr(fields []string) string {
	parts := make([]string, 0, len(fields))
	for _, f := range fields {
		parts = append(parts, fmt.Sprintf("NULLIF(data->>'%s','')", f))
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return "COALESCE(" + strings.Join(parts, ", ") + ")"
}

// madeOnOwnScreen names the doctypes handleGenericDoc refuses to write - each
// is made by its own screen. GET /api/v1/me/permissions sends it so no list or
// picker offers New for them (132.10 h). 245.4: the last three are never
// made by a person on a form - a user create or move files the first, a
// removal request the second, and the third is only a permission row - and
// their generic save always failed (an unknown User link, no form fields).
// 246.4: a courier booking is made by Book on OMS ▸ Ship, which checks the
// pincode, takes the AWB and links the packed task; one typed on the form
// had none of that. 424.6: a scheduled report is made on Reports ▸ Schedules;
// that form saves through this API (not refused here), so listing it only
// takes New off the Setup list, whose raw form had no time or end.
var madeOnOwnScreen = []string{"ScheduledReport", "StockMove", "OMSBill", "MRPChange", "InventoryAdjustment", "TradeChargeEntry", "VendorAdvance", "VendorRebateClaim", "CustomOrderQuote", "CarrierClaim",
	"AccessChangeRequest", "ClientDataRemoval", engines.DocumentReprintDoctype, "LogisticsBooking"}

// journalVoucherSaveAllowed is 57.26(c)'s rule: a journal voucher is a
// finance posting, saved only by a full-access role or one holding
// finance.post. GET /api/v1/me/permissions uses it too, so a role whose seed
// grant says create is not offered a New it cannot save (245.5).
func journalVoucherSaveAllowed(role string) bool {
	return engines.HasFullAccess(role) || engines.RoleHasCapability(role, "finance.post")
}

// columnProfileRefusal answers a column layout this role may not change
// (engines.ColumnProfileWriteAllowed, 276.2).
const columnProfileRefusal = "You can change only your own columns. An admin or Store Manager sets the default for everyone."

func handleGenericDocInner(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	role := r.Header.Get("Resolved-Role")
	userID := r.Header.Get("Resolved-User-ID")
	location := r.Header.Get("Resolved-Location")

	// Resolve parameters using Go 1.22 enhanced routing Value methods
	doctype := r.PathValue("doctype")
	id := r.PathValue("id")
	// Export payloads have a second, report-specific entitlement. Their
	// dedicated API rechecks it on download; generic CRUD must not expose
	// or forge the stored CSV via the broader reports-module permission.
	if doctype == "ReportExportJob" {
		writeAPIError(w, r, "GLOBAL-0011", "")
		return
	}
	// Stage 85.B: a StockMove is written only by Move Stock, which moves the
	// stock in the same transaction; a record made here would move nothing.
	if doctype == "StockMove" && r.Method != http.MethodGet {
		writeAPIError(w, r, "STKLOC-0865", "")
		return
	}
	// Stage 88.3.2: an OMS bill is a GST invoice issued at Pack; one typed or
	// changed here would carry a tax number no package backs.
	if doctype == "OMSBill" && r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusForbidden, "An OMS bill is made by OMS ▸ Pack and cannot be created or changed here.")
		return
	}
	// 73.4.2.6: a claim typed here would skip the one-open-claim-per-booking
	// check and could be set Settled for any amount.
	if doctype == "CarrierClaim" && r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusForbidden, "A carrier claim is raised and moved on OMS ▸ Freight.")
		return
	}
	// Stage 88.5: an MRP change or stock adjustment written here would never
	// reach the items or the stock.
	if (doctype == "MRPChange" || doctype == "InventoryAdjustment") && r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusForbidden, "MRP changes and stock adjustments are made on their Inventory pages.")
		return
	}
	// Stage 148.8: a charge entry is the receipt's once-only gate and the record
	// of its postings; deleting one would leave them behind and charge again.
	if doctype == "TradeChargeEntry" && r.Method != http.MethodGet {
		writeAPIError(w, r, "FIN-0894", "")
		return
	}
	// Stages 148.15 / 148.17: a typed advance carries money no bank posting backs
	// and could then pay a bill; a typed claim could reach a debit note.
	if doctype == "VendorAdvance" && r.Method != http.MethodGet {
		writeAPIError(w, r, "FIN-0926", "")
		return
	}
	if doctype == "VendorRebateClaim" && r.Method != http.MethodGet {
		writeAPIError(w, r, "PURCHA-5025", "")
		return
	}
	// Stage 148.36: a custom-order quote is made by the configurator, with the rate it used.
	if doctype == engines.CustomOrderQuoteDoctype && r.Method != http.MethodGet {
		writeAPIError(w, r, "SALESP-0768", "")
		return
	}

	// 26.4.10: a Supplier login is an OUTSIDE party. Doctype-level RBAC alone
	// would let every supplier read every other supplier's submissions, so
	// this role additionally gets row-level scoping to its own Vendor,
	// enforced at this one choke point every document read and write already
	// passes through rather than in each branch below. Resolved once here;
	// supplierCode stays "" for every internal role, which is what makes all
	// three checks below no-ops for everyone else.
	supplierCode := ""
	if role == supplierRole {
		var supErr error
		supplierCode, supErr = engines.SupplierCodeForUser(tenantID, userID)
		if supErr != nil {
			writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Failed to resolve the supplier for this account")
			return
		}
		// A Supplier account with no Vendor linked can reach nothing at all.
		// Failing closed matters more here than a helpful error: an unscoped
		// supplier session is precisely the cross-tenant-style leak this
		// scoping exists to prevent.
		if supplierCode == "" {
			writeAPIErrorGeneric(w, r, http.StatusForbidden, "This supplier account is not linked to a vendor yet. Ask your contact at the company to finish setting it up.")
			return
		}
	}

	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	// Stage 47.1.4: resolve this session's scope once, here, for the same
	// reason supplierCode is resolved once above - both halves of the check
	// (the list query's WHERE clause and the single-document object check)
	// must agree, and neither should re-derive it. ResolveSessionScope only
	// queries when the doctype actually declares a self dimension, so an
	// ordinary request pays nothing for this.
	docScope := engines.SessionScope{Role: role, UserID: userID, LocationCode: location}
	if r.Method == http.MethodGet || r.Method == http.MethodPost {
		// A read is scope-filtered, and (Stage 73.D.7) a write is held to
		// the session's own records where the doctype is self-scoped
		// (selfScopeWriteAllowed). Only a self-scoped doctype costs a query.
		docScope, err = engines.ResolveSessionScope(tenantID, doctype, docScope)
		if err != nil {
			writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Failed to resolve the access scope for this session")
			return
		}
	}

	// Extension token handling (Stage 14.17-14.20): a token issued by
	// SignExtensionToken has no role (it's not a user session) - it carries
	// Resolved-Scope-Doctype instead, and is authorized here explicitly
	// rather than falling through to checkPermission below (which would
	// just deny it, correctly but with a generic and less useful error).
	// Read-only, and only for the exact doctype it was scoped to - a hired
	// 3rd-party developer's extension can look up what it needs to react to
	// a hook, never write, never see another doctype or tenant.
	if r.Header.Get("Resolved-Purpose") == "extension" {
		scopeDoctype := r.Header.Get("Resolved-Scope-Doctype")
		if r.Method != http.MethodGet || doctype != scopeDoctype {
			writeAPIErrorGeneric(w, r, http.StatusForbidden, fmt.Sprintf("This token is scoped to read-only access on '%s'", scopeDoctype))
			return
		}
		// Falls through to the normal GET handling below with an empty
		// role - the location filter's "role != HR/Admin" branch still
		// applies (an extension token is never location-exempt), and no
		// module-gate/RBAC bypass beyond the doctype-scope check above.
	} else {
		// 1. RBAC permissions verification (skipped for a scoped extension
		// token, which was already authorized above on narrower terms).
		action := ""
		switch r.Method {
		case http.MethodGet:
			action = "read"
		case http.MethodPost:
			action = "create"
			if id != "" {
				action = "update"
			}
		case http.MethodDelete:
			action = "delete"
		case http.MethodPut, http.MethodPatch:
			// Not offered here (saves are POST), but checked as an update so a
			// role that may edit reaches 162.3's locked-record answer or the
			// 405 below, and one that may not gets a 403 - never a 500.
			action = "update"
		default:
			// Any other method: there is no action for the permission check
			// to look up, so say so before it.
			writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed on this endpoint")
			return
		}
		allowed, permErr := checkPermission(tenantID, role, doctype, action)
		if permErr != nil {
			writeAPIErrorGeneric(w, r, http.StatusInternalServerError, permErr.Error())
			return
		}
		if !allowed {
			writeAPIError(w, r, "GLOBAL-0011", "")
			return
		}
	}

	// Keep direct handler callers fail-closed as well as the middleware
	// boundary shared with metadata/import/reactivation routes.
	moduleKey, moduleErr := engines.ModuleForDoctype(tenantID, doctype)
	if moduleErr != nil {
		writeEngineError(w, r, moduleErr, http.StatusInternalServerError)
		return
	}
	if moduleErr = engines.RequireModules(tenantID, moduleKey); moduleErr != nil {
		writeEngineError(w, r, moduleErr, http.StatusServiceUnavailable)
		return
	}

	switch r.Method {
	case http.MethodGet:
		if id != "" {
			// Retrieve single document
			var dataStr string
			var status, createdBy string
			var version int
			readDoc := func() error {
				return db.DB.QueryRow(fmt.Sprintf(`
				SELECT data, status, version, COALESCE(created_by, '') FROM %s.documents
				WHERE doctype = $1 AND id = $2 AND deleted_at IS NULL`, schema), doctype, id).Scan(&dataStr, &status, &version, &createdBy)
			}
			err = readDoc()
			// Stage 76.6: an old long master code that was cleaned (a link
			// on an old printout) opens the record under its new code.
			if err == sql.ErrNoRows {
				if renamed := engines.RenamedMasterCode(tenantID, doctype, id); renamed != "" {
					id = renamed
					err = readDoc()
				}
			}
			if err == sql.ErrNoRows {
				writeAPIError(w, r, "GLOBAL-0004", "")
				return
			} else if err != nil {
				writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
				return
			}

			var dataMap map[string]interface{}
			if err := json.Unmarshal([]byte(dataStr), &dataMap); err != nil {
				// 24.18: a nil dataMap from a failed unmarshal would
				// otherwise panic on the assignment just below
				// ("assignment to entry in nil map").
				engines.LogSystemError(tenantID, r.Header.Get("Resolved-Correlation-ID"), "ERROR", r.URL.Path, fmt.Sprintf("corrupt stored data for %s %s: %v", doctype, id, err), "")
				writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Stored document data is corrupt")
				return
			}
			dataMap["id"] = id
			dataMap["status"] = status
			// 24.10: surfaced so a caller can round-trip it back as
			// expected_version on the next update - see the POST branch below.
			dataMap["version"] = version
			// 73.D.2: an employee reads their own grievance back.
			own := engines.OwnRecordScope(tenantID, doctype, engines.SessionScope{Role: role, UserID: userID, LocationCode: location})
			if dataMap, err = engines.FilterFieldsForSession(tenantID, role, doctype, dataMap, own); err != nil {
				writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
				return
			}

			// Scope validation, object level (Stage 47.1.4 - was a
			// location-only check inline here; engines/scope_policy.go now
			// owns which dimensions a doctype has and whether a missing
			// value means "not applicable" or "anomaly, deny"). A doctype
			// the registry does not know keeps exactly the pre-47.1.4
			// behavior below.
			//
			// 26.4.10: then the object-level half of supplier scoping - a row
			// that carries a supplier_code must match this session's. Stage
			// 73.D.20: both are the one documentReadRule (document_read_rule.go)
			// that attachments and purchase returns use too.
			rule := documentReadRule{doctype: doctype, role: role, location: location, supplierCode: supplierCode, scope: docScope}
			if !rule.visible(dataMap) || !engines.CreatorMayAccess(doctype, role, userID, createdBy) { // 73.D.9: a schedule is its creator's
				// Stage 49.4.7: answered exactly like a record that does not
				// exist, so the refusal never confirms one is there; the
				// refused read is still on the audit log, as GLOBAL-0011 was.
				refuseAsNotFound(w, r, tenantID, userID, "read", doctype, id)
				return
			}

			_ = json.NewEncoder(w).Encode(dataMap)
		} else {
			// Retrieve multiple documents (support search, location filtering, and custom query filters)
			searchQuery := r.URL.Query().Get("q")
			// BLD-033: sort=recent is opt-in - default order (ORDER BY id below,
			// unchanged) is what every existing caller gets; updated_at is only added
			// to the response when this is set, so an existing caller's JSON shape
			// stays untouched. The Home screen's "recent tasks" panel is the first
			// caller that needs "what did I touch last" rather than a stable order.
			sortRecent := r.URL.Query().Get("sort") == "recent"
			// Stage 49.4.6: the sort and filter vocabulary is an allowlist -
			// "recent" is the one sort order besides the default (by id), and
			// a filter is one equality on a field name that safeFilterKeyRe
			// accepts (below). Anything else is refused, never passed on.
			if v := r.URL.Query().Get("sort"); v != "" && !sortRecent {
				writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, fmt.Sprintf("Unknown sort %q: a list is in id order, or by last change with sort=recent", v))
				return
			}
			whereClause := " WHERE doctype = $1 AND deleted_at IS NULL"
			var args []interface{}
			args = append(args, doctype)
			argIndex := 2

			// Location filtering: non-admins can only see records for their location.
			// COALESCE covers both field names in use across doctypes ("location"
			// vs FulfillmentTask's "location_code") - matches the single-doc GET
			// check above, which does the same for the same reason. The "IS NULL"
			// half matters just as much as the match itself: plenty of doctypes
			// (MarketplaceSettlement, LogisticsBooking) have no location concept
			// at all, and SQL's NULL = $x is never true - without this, every
			// non-admin would silently see zero rows of any location-less
			// doctype, not "all of them" (which is the correct behavior for a
			// doctype with nothing to scope by).
			//
			// Stage 47.1.4 replaces that single clause for every doctype the
			// scope registry knows: location stays permissive where the
			// doctype declares it optional (the "not applicable" case the
			// paragraph above is really about), and becomes strict where the
			// doctype declares it mandatory - plus the self (employee) and
			// owner dimensions the old clause had no notion of. A doctype the
			// registry does not know (one built at runtime through the
			// Doctype Builder) keeps the original clause unchanged.
			if constraints, known := engines.ScopeConstraints(doctype, docScope); known {
				for _, c := range constraints {
					expr := scopeValueExpr(c.Fields)
					if c.Value == "" && !c.AllowMissing {
						// Fail closed: a session whose scope value could
						// not be resolved (no linked Employee record, no
						// owner) sees no row of this doctype rather than
						// every row of it.
						whereClause += " AND FALSE"
						continue
					}
					if c.NeedsMultiValue() { // 170.20 / 170.26: a list of readers or of a manager's team
						cond, cargs := c.SQLCondition(expr, argIndex)
						whereClause += " AND " + cond
						args = append(args, cargs...)
						argIndex += len(cargs)
						continue
					}
					if c.AllowMissing {
						whereClause += fmt.Sprintf(" AND (%s = $%d OR %s IS NULL)", expr, argIndex, expr)
					} else {
						whereClause += fmt.Sprintf(" AND %s = $%d", expr, argIndex)
					}
					args = append(args, c.Value)
					argIndex++
				}
			} else if !engines.HasFullAccess(role) {
				whereClause += fmt.Sprintf(" AND (COALESCE(data->>'location', data->>'location_code') = $%d OR COALESCE(data->>'location', data->>'location_code') IS NULL)", argIndex)
				args = append(args, location)
				argIndex++
			}
			// Stage 106.6: a transaction list follows the store picked in the
			// top bar ("All stores" sends no Resolved-Store-View).
			if r.Header.Get("Resolved-Store-View") == engines.StoreViewStore && location != "" {
				if fields, allowMissing := engines.StoreViewListFields(tenantID, doctype); len(fields) > 0 {
					match := make([]string, len(fields))
					for i, f := range fields {
						match[i] = fmt.Sprintf("data->>'%s' = $%d", f, argIndex) // fields from code, never input
					}
					if allowMissing {
						match = append(match, scopeValueExpr(fields)+" IS NULL")
					}
					whereClause += " AND (" + strings.Join(match, " OR ") + ")"
					args = append(args, location)
					argIndex++
				}
			}

			// 26.4.10: the list half of supplier scoping, same shape and same
			// IS NULL reasoning as the location filter directly above - a
			// doctype with no supplier_code (Item) stays fully listable, a
			// doctype that has one is narrowed to this supplier's own rows.
			if supplierCode != "" {
				whereClause += fmt.Sprintf(" AND (data->>'%s' = $%d OR data->>'%s' IS NULL)", supplierScopeField, argIndex, supplierScopeField)
				args = append(args, supplierCode)
				argIndex++
			}
			// Stage 73.D.9: a scheduled report / digest lists for its creator
			// (and a Super Admin) only - engines.CreatorMayAccess.
			if engines.CreatorOwnedDoctype(doctype) && !engines.HasFullAccess(role) {
				whereClause += fmt.Sprintf(" AND created_by = $%d", argIndex)
				args = append(args, userID)
				argIndex++
			}
			// 276.2: column layouts list the shared ones and the caller's own;
			// 370.7: and the ones saved for the caller's role.
			if doctype == engines.ReportColumnProfileDoctype && !engines.ColumnProfileManager(role) {
				whereClause += " AND " + engines.ColumnProfileReadFilter(argIndex)
				args = append(args, role, r.Header.Get("Resolved-Username"))
				argIndex += 2
			}

			// Dynamic search parameter filters check (WMS/OMS query filters)
			//
			// Stage 49.4.6: a filter is one equality on a field the doctype
			// declares (or its id / status). A name the doctype does not have -
			// an operator suffix (code__gt), a column guess - is refused with
			// 422, never matched to nothing. A doctype with no declared fields
			// (built at runtime) keeps the name-shape check alone.
			declaredFilterFields := map[string]bool{"id": true, "status": true}
			if metaFields, metaErr := engines.GetDocTypeMeta(tenantID, doctype); metaErr == nil {
				for _, f := range metaFields {
					declaredFilterFields[f.Fieldname] = true
				}
			}
			var hiddenFilterFields map[string]bool
			for key, vals := range r.URL.Query() {
				if key == "q" || key == "tenant_id" || key == "limit" || key == "offset" || key == "sort" || key == "count" || key == "q_fields" || key == "q_by" || key == "changed_since" || key == "cursor" || len(vals) == 0 {
					continue
				}
				if !safeFilterKeyRe.MatchString(key) {
					writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, fmt.Sprintf("Invalid filter parameter name: %q", key))
					return
				}
				// Stage 49.3.4: a field this role cannot read is no filter
				// either - an equality on it would tell which records hold a
				// value the response itself hides (cost_price=4321 for a
				// cashier). It answers like a field the doctype lacks.
				if hiddenFilterFields == nil {
					hiddenFilterFields = map[string]bool{}
					hidden, hiddenErr := engines.HiddenFieldsForRole(tenantID, role, doctype)
					if hiddenErr != nil {
						writeAPIErrorGeneric(w, r, http.StatusInternalServerError, hiddenErr.Error())
						return
					}
					for _, f := range hidden {
						hiddenFilterFields[f] = true
					}
				}
				if (len(declaredFilterFields) > 2 && !declaredFilterFields[key]) || hiddenFilterFields[key] {
					writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, fmt.Sprintf("Unknown filter %q: not a field of %s", key, doctype))
					return
				}
				// 267.1: a repeated filter is any of its values
				// (status=Requested&status=Approved) - still equality on the
				// same field, one bound value each, at most maxListFilterValues.
				if len(vals) > maxListFilterValues {
					writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, fmt.Sprintf("Filter %q has %d values; at most %d", key, len(vals), maxListFilterValues))
					return
				}
				holders := make([]string, len(vals))
				for i, v := range vals {
					holders[i] = fmt.Sprintf("$%d", argIndex)
					args = append(args, v)
					argIndex++
				}
				whereClause += fmt.Sprintf(" AND data->>'%s' IN (%s)", key, strings.Join(holders, ", "))
			}

			// BLD-034: the free-text search box now filters in SQL, over every
			// top-level field value (jsonb_each_text mirrors the old in-memory
			// "for _, val := range dataMap" loop's semantics - values, not
			// keys), instead of only against whatever LIMIT/OFFSET window the
			// pagination below happened to fetch. The previous approach could
			// silently miss a real match sitting past the current page - fine
			// at the small row counts this endpoint used to see, a correctness
			// bug now that BLD-034's dense-table work lets a caller page all
			// the way through a 100k+ row table.
			//
			// Fields this role cannot read are excluded from the scan, not
			// just from the response: the old in-memory search ran AFTER
			// FilterFieldsForRole redacted the row, so it never matched on a
			// hidden field either. Searching the raw column without this
			// exclusion would turn "does this document show up for this
			// search term" into an oracle for a redacted field's content.
			//
			// Stage 47.10 (ask 192): on the big masters the search also uses
			// a trigram index, pins an exact id / code / barcode match first
			// and, over 100k rows, covers the identity fields - all in
			// handlers_core_list_search.go.
			estimateWhere, estimateArgs := "", []interface{}(nil)
			var exactFirst []string
			if searchQuery != "" {
				hiddenFields, hiddenErr := engines.HiddenFieldsForRole(tenantID, role, doctype)
				if hiddenErr != nil {
					writeAPIErrorGeneric(w, r, http.StatusInternalServerError, hiddenErr.Error())
					return
				}
				hidden := map[string]bool{}
				for _, f := range hiddenFields {
					hidden[f] = true
				}
				baseWhere := whereClause
				// The term is bound first, so the count's estimate (which
				// stops at it) needs no other search argument.
				termArg := argIndex
				args = append(args, "%"+searchQuery+"%")
				argIndex++
				// Stage 94.24: q_fields=name,code limits the match to those
				// fields, so a picker typing "a" finds names with an "a" rather
				// than every row whose status reads "Active". Opt-in, like
				// sort=recent - every other caller keeps the any-field search.
				var fields []string // nil: every field
				qFields := strings.TrimSpace(r.URL.Query().Get("q_fields"))
				// Ask 297.4: a big transaction list is searched by number.
				byNumber := (qFields == "" || qFields == "@identity") && txnSearchByNumber(schema, doctype)
				if v := r.URL.Query().Get("q_fields"); v != "" {
					// Stage 127.7: @identity is the doctype's own identifying
					// fields - what every link picker now asks for.
					if strings.TrimSpace(v) == "@identity" {
						v = strings.Join(engines.SearchIdentityFields(tenantID, doctype), ",")
					}
					for _, f := range strings.Split(v, ",") {
						if f = strings.TrimSpace(f); f != "" {
							fields = append(fields, f)
						}
					}
				} else if masterSearchIsBig(schema, doctype) {
					fields = masterSearchFields[doctype]
				}
				var searchClause, prefilter string
				var visible []string
				// Ask 363.3/363.4: an Item search with q_by (all words, or one
				// field or attribute) - handlers_item_search.go.
				itemSearchBy := ""
				if doctype == "Item" {
					itemSearchBy = strings.TrimSpace(r.URL.Query().Get("q_by"))
				}
				if itemSearchBy != "" {
					s, byErr := itemSearchByClause(tenantID, schema, itemSearchBy, searchQuery, termArg, hidden, masterSearchIsBig(schema, doctype), &args, &argIndex)
					if byErr != nil {
						writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, byErr.Error())
						return
					}
					searchClause, prefilter, visible = s.clause, s.prefilter, s.exact
				} else if byNumber {
					args[termArg-1] = strings.TrimSpace(searchQuery)
					searchClause = fmt.Sprintf("id IN ($%d::text, upper($%d::text))", termArg, termArg)
					if doctype == "POSCart" {
						// A bill is also found by its printed number
						// (idx_documents_pos_bill_number). The ids are found
						// first, so the list reads them by key: an OR here
						// made the planner walk every bill (22 s at 1 crore).
						searchClause = fmt.Sprintf("id = ANY(ARRAY(SELECT $%[1]d::text UNION SELECT upper($%[1]d::text) UNION SELECT b.id FROM %[2]s.documents b WHERE b.doctype = 'POSCart' AND b.data->>'bill_number' IN ($%[1]d::text, upper($%[1]d::text))))", termArg, schema)
					}
					w.Header().Set("X-Search-Scope", searchScopeNumber)
				} else if fields == nil {
					keyExclusion := ""
					if len(hiddenFields) > 0 {
						placeholders := make([]string, len(hiddenFields))
						for i, f := range hiddenFields {
							placeholders[i] = fmt.Sprintf("$%d", argIndex)
							args = append(args, f)
							argIndex++
						}
						keyExclusion = fmt.Sprintf("kv.key NOT IN (%s) AND ", strings.Join(placeholders, ","))
					}
					searchClause = fmt.Sprintf("EXISTS (SELECT 1 FROM jsonb_each_text(data) kv WHERE %skv.value ILIKE $%d)", keyExclusion, termArg)
				} else {
					// A field this role cannot read is never searched: a match
					// on it would reveal what the response hides.
					seen := map[string]bool{}
					for _, f := range fields {
						if !hidden[f] && !seen[f] {
							seen[f] = true
							visible = append(visible, f)
						}
					}
					if len(visible) == 0 {
						searchClause = "FALSE"
					} else {
						searchClause = fieldsSearchClause(visible, termArg, &args, &argIndex)
						if prefilter = masterSearchPrefilter(doctype, visible, searchQuery, termArg); prefilter != "" {
							searchClause = "(" + prefilter + " AND " + searchClause + ")"
						}
					}
				}
				// Stage 76.6: an old long master code, typed from an old
				// printout, finds the record it was cleaned to.
				if renamed := engines.RenamedMasterCode(tenantID, doctype, strings.TrimSpace(searchQuery)); renamed != "" {
					searchClause = fmt.Sprintf("(%s OR id = $%d)", searchClause, argIndex)
					args = append(args, renamed)
					argIndex++
				}
				// Ask 272.1: the Design No finds the design's combinations.
				if doctype == "Item" && searchClause != "FALSE" && itemSearchBy == "" {
					if arm := itemDesignNumberClause(schema, fields, hidden, searchQuery, &args, &argIndex); arm != "" {
						searchClause = fmt.Sprintf("(%s OR %s)", searchClause, arm)
					}
				}
				whereClause += " AND " + searchClause
				if prefilter != "" {
					estimateWhere, estimateArgs = baseWhere+" AND "+prefilter, args[:termArg]
				}
				if searchClause != "FALSE" {
					// The filters before the search only: the page query
					// below keeps the whole where, so pinning just reorders,
					// and the search is not run a second time here.
					ids, exactErr := masterExactMatchIDs(schema, doctype, baseWhere, args[:termArg-1], visible, hidden, searchQuery)
					if exactErr != nil {
						writeAPIErrorGeneric(w, r, http.StatusInternalServerError, exactErr.Error())
						return
					}
					exactFirst = ids
				}
			}

			// 205.8: changed_since=<RFC3339> lists what changed at or after that
			// time, oldest change first, so an integration can pick up where it
			// stopped; cursor=<token from X-Next-Cursor> continues the page.
			changedSince := strings.TrimSpace(r.URL.Query().Get("changed_since"))
			changeCursor := strings.TrimSpace(r.URL.Query().Get("cursor"))
			syncOrder := changedSince != "" || changeCursor != ""
			if changedSince != "" {
				since, sinceErr := time.Parse(time.RFC3339, changedSince)
				if sinceErr != nil {
					writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "changed_since must be a time like 2026-11-16T09:30:00Z")
					return
				}
				whereClause += fmt.Sprintf(" AND updated_at >= $%d", argIndex)
				args = append(args, since)
				argIndex++
			}
			if changeCursor != "" {
				cut := strings.LastIndex(changeCursor, "|")
				cursorAt, cursorErr := time.Parse(time.RFC3339Nano, changeCursor[:max(cut, 0)])
				if cut < 0 || cursorErr != nil {
					writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "cursor is not one this list gave; start again without it")
					return
				}
				whereClause += fmt.Sprintf(" AND (updated_at, id) > ($%d, $%d)", argIndex, argIndex+1)
				args = append(args, cursorAt, changeCursor[cut+1:])
				argIndex += 2
			}

			// BLD-034: an exact total (over every filter above, before
			// LIMIT/OFFSET) is what lets the frontend show "X-Y of Z" and
			// disable "Next" correctly instead of guessing from the size of
			// whatever page it just fetched. Sent as a response header, not a
			// new field on the JSON array body, so this stays additive - every
			// existing caller of this endpoint (Link-field typeaheads,
			// reports, dropdowns, ...) keeps getting a bare array.
			//
			// Opt-in via count=true, like sort=recent above: the COUNT(*) is a
			// second real query (measured ~70ms on a 250k-row doctype even
			// index-assisted) that only the dense-table screen's own
			// pagination footer needs. Running it unconditionally would tax
			// every one of this endpoint's ~13 other callers - Link-field
			// typeaheads firing on every keystroke chief among them - for a
			// number none of them read.
			if r.URL.Query().Get("count") == "true" {
				// Stage 47.10 (4): counting stops past 10k matches; the total
				// is then the planner's estimate, flagged by
				// X-Total-Count-Estimated so the pager says "about".
				if estimateWhere == "" {
					estimateWhere, estimateArgs = whereClause, args
				}
				release := db.BindContext(r.Context()) // 283.3: a count the user left stops in Postgres
				totalCount, estimated, err := cappedListCount(schema, whereClause, args, estimateWhere, estimateArgs)
				release()
				if err != nil {
					writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
					return
				}
				w.Header().Set("X-Total-Count", strconv.FormatInt(totalCount, 10))
				if estimated {
					w.Header().Set("X-Total-Count-Estimated", "true")
				}
			}

			// Pagination: bounds the response even when the caller doesn't ask for a
			// specific page, so this endpoint can never return an unbounded result set.
			limit := defaultListLimitFor(tenantID)
			if v := r.URL.Query().Get("limit"); v != "" {
				if parsed, err := strconv.Atoi(v); err == nil && parsed > 0 {
					limit = parsed
				}
			}
			if maxLimit := maxListLimitFor(tenantID); limit > maxLimit {
				limit = maxLimit
			}
			offset := 0
			if v := r.URL.Query().Get("offset"); v != "" {
				if parsed, err := strconv.Atoi(v); err == nil && parsed >= 0 {
					offset = parsed
				}
			}
			query := fmt.Sprintf("SELECT id, data, status, updated_at, version FROM %s.documents%s", schema, whereClause)
			// Stage 47.10 (1): an exact id / code / barcode match leads.
			orderLead := ""
			if len(exactFirst) > 0 {
				placeholders := make([]string, len(exactFirst))
				for i, id := range exactFirst {
					placeholders[i] = fmt.Sprintf("$%d", argIndex)
					args = append(args, id)
					argIndex++
				}
				orderLead = fmt.Sprintf("(id IN (%s)) DESC, ", strings.Join(placeholders, ","))
			}
			if syncOrder {
				query += fmt.Sprintf(" ORDER BY updated_at, id LIMIT $%d OFFSET $%d", argIndex, argIndex+1)
			} else if sortRecent {
				// 267.3: id breaks a tie. Records saved in one transaction
				// share updated_at, and a sorted (not index-walked) plan
				// returns tied rows in an order that differs by page, so a
				// record could show twice and another never.
				query += fmt.Sprintf(" ORDER BY %supdated_at DESC, id DESC LIMIT $%d OFFSET $%d", orderLead, argIndex, argIndex+1)
			} else if offset > 0 {
				// Ask 297.4: a deep page picks its ids first, from the
				// (doctype, id) index alone, then reads only those rows -
				// page 10,000 of a million Items took 1.9 s reading and
				// sorting every row before it, and 95 ms this way.
				query = fmt.Sprintf("SELECT id, data, status, updated_at, version FROM %s.documents WHERE id IN (SELECT id FROM %s.documents%s ORDER BY %sid LIMIT $%d OFFSET $%d) ORDER BY %sid",
					schema, schema, whereClause, orderLead, argIndex, argIndex+1, orderLead)
			} else {
				query += fmt.Sprintf(" ORDER BY %sid LIMIT $%d OFFSET $%d", orderLead, argIndex, argIndex+1)
			}
			args = append(args, limit, offset)

			// 283.3: a list the user left stops in Postgres. lib/pq keeps
			// watching r.Context() until the rows are closed, so the binding
			// covers only this call and nothing below (the error log, the
			// sensitive-read audit) runs under it.
			release := db.BindContext(r.Context())
			rows, err := db.DB.Query(query, args...)
			release()
			if err != nil {
				writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
				return
			}
			defer rows.Close()

			docs := []map[string]interface{}{}
			var lastSyncAt time.Time
			var lastSyncID string
			own := engines.OwnRecordScope(tenantID, doctype, engines.SessionScope{Role: role, UserID: userID, LocationCode: location})
			for rows.Next() {
				var docID string
				var dataStr string
				var status string
				var updatedAt time.Time
				var version int
				if err := rows.Scan(&docID, &dataStr, &status, &updatedAt, &version); err != nil {
					writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
					return
				}

				var dataMap map[string]interface{}
				if err := json.Unmarshal([]byte(dataStr), &dataMap); err != nil {
					// 24.18: skip this one corrupt row rather than panicking
					// on the nil-map assignment below and failing the whole
					// list for every other, valid document.
					engines.LogSystemError(tenantID, r.Header.Get("Resolved-Correlation-ID"), "ERROR", r.URL.Path, fmt.Sprintf("corrupt stored data for %s %s: %v", doctype, docID, err), "")
					continue
				}
				dataMap["id"] = docID
				dataMap["status"] = status
				// 290.3: as the single read does (24.10), so an edit made from a
				// list row carries the version that row was read at.
				dataMap["version"] = version
				if sortRecent || syncOrder {
					dataMap["updated_at"] = updatedAt.Format(time.RFC3339)
				}
				lastSyncAt, lastSyncID = updatedAt, docID
				if dataMap, err = engines.FilterFieldsForSession(tenantID, role, doctype, dataMap, own); err != nil {
					writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
					return
				}

				docs = append(docs, dataMap)
			}
			// 49.11.1: a page of a sensitive doctype this role can read in
			// full is a security event; a user's own records are not.
			if len(own) == 0 {
				engines.LogSensitiveBulkRead(r.Context(), tenantID, userID, role, doctype, len(docs), r.URL.RawQuery)
			}
			engines.MarkUnknownRoles(tenantID, doctype, docs) // Stage 148.47
			if syncOrder && len(docs) > 0 && len(docs) >= limit {
				w.Header().Set("X-Next-Cursor", lastSyncAt.UTC().Format(time.RFC3339Nano)+"|"+lastSyncID)
			}
			_ = json.NewEncoder(w).Encode(docs)
		}

	case http.MethodPost:
		var payload map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid payload JSON")
			return
		}
		if err := engines.RejectRestrictedFieldWrites(tenantID, role, doctype, payload); err != nil {
			writeAPIErrorGeneric(w, r, http.StatusForbidden, err.Error())
			return
		}

		// 26.4.10: the write half of supplier scoping.
		//
		// On create, supplier_code is OVERWRITTEN from the session rather than
		// validated against it - a supplier never gets to choose whose name a
		// submission is filed under, even by accident. On update, the row's
		// stored supplier_code is what is checked: the payload's copy is
		// attacker-controlled, so trusting it would let a supplier re-target
		// someone else's record simply by posting the right id.
		if supplierCode != "" {
			if id == "" {
				payload[supplierScopeField] = supplierCode
			} else {
				var ownerCode string
				ownErr := db.DB.QueryRow(fmt.Sprintf(
					`SELECT COALESCE(data->>'%s', '') FROM %s.documents WHERE id = $1 AND doctype = $2 AND deleted_at IS NULL`,
					supplierScopeField, schema), id, doctype).Scan(&ownerCode)
				if ownErr != nil || (ownerCode != "" && ownerCode != supplierCode) {
					refuseAsNotFound(w, r, tenantID, userID, "update", doctype, id)
					return
				}
				payload[supplierScopeField] = supplierCode
			}
		}

		// Stage 73.D.9: someone else's schedule cannot be changed - checked on
		// the stored row before anything is validated, as supplier scope is
		// just above. (An update addressed by the payload's id is checked
		// where the prior row is loaded, below.)
		if id != "" && engines.CreatorOwnedDoctype(doctype) {
			var storedCreator string
			_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(created_by, '') FROM %s.documents WHERE id = $1 AND doctype = $2 AND deleted_at IS NULL`, schema), id, doctype).Scan(&storedCreator)
			if !engines.CreatorMayAccess(doctype, role, userID, storedCreator) {
				refuseAsNotFound(w, r, tenantID, userID, "update", doctype, id)
				return
			}
		}

		// Stage 73.D.7: the write half of self scope - a self-service user
		// writes only their own leave, grievance, expense claim...
		// (selfScopeWriteAllowed, document_read_rule.go).
		writeTarget := id
		if writeTarget == "" {
			if v, ok := payload["id"].(string); ok {
				writeTarget = strings.TrimSpace(v)
			}
		}
		switch selfScopeWriteAllowed(schema, doctype, writeTarget, docScope, payload) {
		case selfScopeOtherRecord:
			// Stage 49.4.7: a colleague's record is "not found", as on a read.
			refuseAsNotFound(w, r, tenantID, userID, "update", doctype, writeTarget)
			return
		case selfScopeRefused:
			writeAPIError(w, r, "GLOBAL-0011", "")
			return
		}

		// Stage 49.4.7: an update of a stored record this session cannot read
		// (another store's, another owner's) is refused before anything else
		// looks at it, and refused exactly as a missing record is - the same
		// documentReadRule the single-record GET applies.
		if writeTarget != "" {
			var storedStr, storedCreator string
			if scanErr := db.DB.QueryRow(fmt.Sprintf(`SELECT data, COALESCE(created_by, '') FROM %s.documents WHERE doctype = $1 AND id = $2 AND deleted_at IS NULL`, schema), doctype, writeTarget).Scan(&storedStr, &storedCreator); scanErr == nil {
				var stored map[string]interface{}
				_ = json.Unmarshal([]byte(storedStr), &stored)
				rule := documentReadRule{doctype: doctype, role: role, location: location, supplierCode: supplierCode, scope: docScope}
				if stored != nil && (!rule.visible(stored) || !engines.CreatorMayAccess(doctype, role, userID, storedCreator)) {
					refuseAsNotFound(w, r, tenantID, userID, "update", doctype, writeTarget)
					return
				}
				if doctype == engines.ReportColumnProfileDoctype && !engines.ColumnProfileWriteAllowed(role, r.Header.Get("Resolved-Username"), stored) {
					writeAPIErrorGeneric(w, r, http.StatusForbidden, columnProfileRefusal)
					return
				}
			}
		}

		// Purchase Requisitions are numbered by the server from Prefix Configs
		// (the PR series), not by a value typed into the generic form. Saving a
		// requirement also learns its description into the reusable master used
		// by the form's next type-ahead search. This is deliberately before
		// metadata validation because code is a mandatory field that is supplied
		// here for a new record.
		//
		// 57.26(d): a number drawn here or by the series below goes back when
		// the save is then refused, so a rejected save leaves no hole.
		docWritten := false
		var numberDraws []*engines.NumberDraw
		defer func() {
			if !docWritten {
				for _, d := range numberDraws {
					d.Release()
				}
			}
		}()
		if doctype == "PurchaseRequisition" {
			draw, err := engines.DrawPurchaseRequisition(tenantID, location, id == "", payload)
			if err != nil {
				writeEngineError(w, r, err, http.StatusUnprocessableEntity)
				return
			}
			numberDraws = append(numberDraws, draw)
		}
		// Stage 57.3: an HSN catalogue record's code (and id) is derived from
		// its number, for the same before-validation reason as PR's above.
		if doctype == "HSNCode" {
			if err := engines.PrepareHSNCode(id == "", payload); err != nil {
				writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
				return
			}
		}

		// Server-generated document numbers (Stage 30.6). Same contract as
		// PreparePurchaseRequisition just above, for the rest of the doctypes
		// whose create screens used to ask a human to type the number: the
		// number is drawn from the tenant's Prefix Configs series under a row
		// lock, never from the request. A no-op for any doctype without a
		// registered series, and for every update (id != "").
		//
		// Ordered before ValidateDocument for the same reason PR's is - the
		// fields it fills are mandatory, so they must be populated before the
		// mandatory-field check runs.
		numberDraw, err := engines.DrawDocumentNumber(tenantID, location, doctype, id == "", payload)
		if err != nil {
			writeEngineError(w, r, err, http.StatusUnprocessableEntity)
			return
		}
		numberDraws = append(numberDraws, numberDraw)
		// Stage 62: a design created from a PO's Add design arrives with no
		// code - number it from its Design/... series here (a code someone
		// typed is kept), since the master-code endpoint is admin-only.
		// Stage 65.3: Category, Product Type and Item Name are numbered the
		// same way (created inline from the PO too), an Item Name with no name
		// becomes "<Category> <Product Type>", and a design under an item name
		// takes its HSN / GST where its own are blank.
		// Stage 76.5: every master is numbered here now (V00001), with the
		// format confirmed from the New form's first record; the form no
		// longer fetches a number from the admin-only /api/v1/sequence.
		// A save refused after this point gives its number back, so codes
		// run V00001, V00002 ... without holes.
		// Stage 51.5: an Item under a parent design records its variant values
		// and is refused if that combination already exists - before the
		// number is drawn, so a duplicate takes none. Its Combination ID is
		// the next Item number, just below (Stage 117).
		if doctype == "Item" {
			if err := engines.PrepareItemVariantCode(tenantID, id == "", payload); err != nil {
				writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
				return
			}
		}
		codeBefore, _ := payload["code"].(string)
		if err := engines.PrepareMasterNumber(tenantID, location, doctype, id == "", payload); err != nil {
			writeEngineError(w, r, err, http.StatusUnprocessableEntity)
			return
		}
		masterNumbered := ""
		if codeAfter, _ := payload["code"].(string); strings.TrimSpace(codeBefore) == "" && codeAfter != "" {
			masterNumbered = codeAfter
		}
		defer func() {
			if masterNumbered != "" && !docWritten {
				engines.ReleaseMasterNumber(tenantID, doctype, masterNumbered)
			}
		}()
		if err := engines.PrepareItemNameFields(tenantID, doctype, payload); err != nil {
			writeEngineError(w, r, err, http.StatusUnprocessableEntity)
			return
		}

		if doctype == "Item" {
			// Stage 89: the item name fills category / type / HSN / GST, and a
			// new item takes the org's defaults (tax treatment, traceability,
			// shelf life) where it left them blank.
			if err := engines.PrepareItemDefaults(tenantID, id == "", payload); err != nil {
				writeEngineError(w, r, err, http.StatusUnprocessableEntity)
				return
			}
			// Stage 57.7: a new SKU gets its barcode now when the tenant issues
			// barcodes at SKU creation (engines/barcode_policy.go).
			engines.PrepareItemBarcode(tenantID, id == "", payload)
			// Stage 148.35: purchase unit and factor; the stock unit locks after the first movement.
			if err := engines.PrepareItemPackUnits(tenantID, id, payload); err != nil {
				writeEngineError(w, r, err, http.StatusUnprocessableEntity)
				return
			}
		}

		// Fill the derived half of any duplicate mandatory field pair
		// (Stage 30.5.6 - PurchaseOrder's vendor/vendor_id). Same position and
		// same reason as the numbering call above: both halves are mandatory,
		// so the copy has to happen before ValidateDocument runs. Applies to
		// updates as well as creates, since an edit that changes the vendor
		// must move both keys together or the two would drift apart.
		engines.PrepareMirroredFields(doctype, payload)
		if doctype == "VendorInvoice" { // Stage 148.19: a bill without a PO is the engine's, not a plain save's
			if err := engines.KeepExpenseBillMarks(tenantID, id, payload); err != nil {
				writeEngineError(w, r, err, http.StatusUnprocessableEntity)
				return
			}
		}
		engines.KeepServerSetFields148(tenantID, doctype, id, payload) // Stage 148.27 / 148.41
		engines.KeepEngineOnlyFields(tenantID, doctype, id, payload)   // Stage 148.31 / 148.32 / 148.37

		// A GRN's receiving location defaults from its PO's target warehouse
		// when the caller didn't supply one (Stage 30.2.1). Before metadata
		// validation for the same reason PreparePurchaseRequisition is: the
		// field it fills in is mandatory, so the default has to be in place
		// before the mandatory check runs.
		if doctype == "GRN" {
			// Stage 62: line POs (multi-PO, one vendor), PO rate vs invoice
			// rate, and the totals - first, so the header po_id the receiving
			// location defaults from is already resolved.
			// Stage 146.3.8: a receipt started from an inward gate entry carries its vendor, PO and transport.
			if err := engines.PrepareGRNGateEntry(tenantID, id == "", payload); err != nil {
				writeEngineError(w, r, err, http.StatusUnprocessableEntity)
				return
			}
			if id != "" {
				engines.KeepGRNBeforePOMarks(tenantID, id, payload) // Stage 148.38
			}
			// Stage 148.35: packs received become stock units before the receipt is priced.
			if err := engines.PrepareGRNPacks(tenantID, payload); err != nil {
				writeEngineError(w, r, err, http.StatusUnprocessableEntity)
				return
			}
			if err := engines.PrepareGRNPricing(tenantID, id == "", payload); err != nil {
				writeEngineError(w, r, err, http.StatusUnprocessableEntity)
				return
			}
			// Stage 94: a receipt in steps saves as Received - invoice
			// details required, the same vendor invoice refused twice.
			if err := engines.PrepareGRNSteps(tenantID, r.Header.Get("Resolved-User-ID"), id == "", payload); err != nil {
				writeEngineError(w, r, err, http.StatusUnprocessableEntity)
				return
			}
			// Stage 74.1.1: rejected / damaged lines carry a reason code.
			if err := engines.PrepareGRNReasons(tenantID, id == "", payload); err != nil {
				writeEngineError(w, r, err, http.StatusUnprocessableEntity)
				return
			}
			if err := engines.PrepareGRNReceipt(tenantID, payload); err != nil {
				writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Failed to resolve the receiving location from the purchase order")
				return
			}
			// Every SKU on a new GRN gets a batch number (blank lines only),
			// written onto the document so its stickers and stock posting
			// carry the same value (engines/wms_receiving.go).
			if err := engines.PrepareGRNBatchNumbers(tenantID, id == "", payload); err != nil {
				writeEngineError(w, r, err, http.StatusUnprocessableEntity)
				return
			}
			// Stage 89: the fields the org asks at the GRN (weights, purity),
			// required ones refused when missing (MASTER-0891).
			if err := engines.PrepareGRNItemValues(tenantID, payload); err != nil {
				writeEngineError(w, r, err, http.StatusUnprocessableEntity)
				return
			}
		}

		// Master record id = code invariant (2026-09-22 fix). Every Master
		// doctype's own identifying field is "code" (Vendor/Item/Customer/
		// Employee/...), and a Link field pointing at one of them - e.g.
		// PurchaseOrder.vendor - is submitted and validated by *id*
		// (verifyDocumentExists checks WHERE id = $2), never by code. Master
		// doctypes are never in documentNumberSeriesByDoctype, so
		// PrepareDocumentNumber above is a no-op for them and nothing else on
		// this path sets payload["id"]. Left alone, a freshly created Vendor
		// gets a random UUID id disconnected from its code, and every Link
		// field that points at it fails "record does not exist" forever, even
		// though the record is right there - db/migrations/migrations_stage24_addendum_
		// data_integrity.sql's own comment documents id=code as the assumed
		// invariant those Link conversions depended on. Restored once, here,
		// so every caller (UI, CSV import, API) gets it, not just the ones
		// that happen to pass id explicitly.
		//
		// Stage 51.8: the body of this moved into
		// engines.ApplyMasterIDCodeInvariant so the bulk CSV import path -
		// which the paragraph above claimed to cover, but which goes through
		// BulkImportCSV/importBatch and never reached this handler - runs the
		// identical rule rather than a second copy of it. A lookup failure is
		// deliberately not fatal: it leaves ids exactly as they were, which
		// is the pre-51.1 behavior, not a new failure mode for a save that
		// would otherwise succeed.
		if _, errInv := engines.ApplyMasterIDCodeInvariant(tenantID, doctype, id == "", payload); errInv != nil {
			engines.LogSystemError(tenantID, r.Header.Get("Resolved-Correlation-ID"), "WARN", r.URL.Path, fmt.Sprintf("could not resolve document_type for %s, left id as-is: %v", doctype, errInv), "")
		}

		// Stage 73.D.8: an update keeps every stored key the request did not
		// send. The record form sends only the fields this role can see and
		// the doctype declares, so replacing the record wiped fields hidden
		// from the role and the keys the server keeps on it (a posted
		// invoice's FX stamps, GST split, settlement / payment history,
		// outstanding). A key that is sent - even blank - still wins, so
		// clearing a field works as before. Merged before validation, so the
		// checks below see the whole record.
		if writeTarget != "" {
			var storedStr string
			if errStored := db.DB.QueryRow(fmt.Sprintf(`SELECT data FROM %s.documents WHERE doctype = $1 AND id = $2 AND deleted_at IS NULL`, schema), doctype, writeTarget).Scan(&storedStr); errStored == nil {
				var stored map[string]interface{}
				if json.Unmarshal([]byte(storedStr), &stored) == nil {
					for k, v := range stored {
						if _, sent := payload[k]; !sent {
							payload[k] = v
						}
					}
				}
			}
		}
		// Item 201.1: an Item Name's or Item's printed alias - made from the
		// name when blank or still the made one, a typed one kept (14 max).
		// Judged on the merged record, so an update that renames follows.
		if err := engines.PrepareItemAlias(tenantID, doctype, writeTarget, payload); err != nil {
			writeEngineError(w, r, err, http.StatusUnprocessableEntity)
			return
		}
		// Stage 49.5.6c: a key only the document's own action writes (a
		// production order's BOM-change acceptance) is not set, changed or
		// cleared by a save - the action-only statuses' rule, for a field.
		if err := engines.CheckActionOnlyFields(tenantID, doctype, writeTarget, payload); err != nil {
			writeEngineError(w, r, err, http.StatusUnprocessableEntity)
			return
		}
		// Stage 49.3.8a: a record is filed under the session's own store - a
		// new one naming another store is refused, as an update of another
		// store's record already is (49.4.7, above). Judged on the record as
		// it will be saved: defaults filled, an update merged with its stored
		// keys. The bulk uploads replay this save, so they are held too.
		if named := engines.LocationOutOfScope(doctype, docScope, payload); named != "" {
			engines.LogAuditEvent(tenantID, userID, "GLOBAL-0011", "Error", fmt.Sprintf("[GLOBAL-0011] save of %s naming store %s refused - session store %q", doctype, named, location))
			writeAPIErrorDetail(w, r, "GLOBAL-0011", "", engines.LocationOutOfScopeMessage(named, location))
			return
		}

		// Item 193.3: a transfer is saved only by someone who works at its
		// source or destination store (full-access roles pass).
		if doctype == "TransferOrder" {
			if err := engines.CheckTransferStoreAccess(tenantID, userID, "create", fmt.Sprint(payload["from_warehouse"]), fmt.Sprint(payload["to_warehouse"])); err != nil {
				writeEngineError(w, r, err, http.StatusUnprocessableEntity)
				return
			}
		}

		// 424.6: a scheduled report runs as the role it names; only a
		// full-access role may name a full-access one.
		if doctype == "ScheduledReport" && !engines.HasFullAccess(role) && engines.HasFullAccess(fmt.Sprint(payload["requested_role"])) {
			payload["requested_role"] = role
		}

		engines.StampStewardshipSource(doctype, payload, "ERP", userID) // 47.13.4

		// 2. Server-side metadata validation engine check
		err = engines.ValidateDocument(tenantID, doctype, payload)
		if err != nil {
			// Stage 25: ValidateDocument attaches a precise catalog code for
			// its known scenarios (mandatory/format/select/link, shared
			// across every doctype); anything else (metadata lookup
			// failure, etc.) falls back to generic, same as before.
			if verr, ok := err.(*engines.ValidationError); ok && verr.Code != "" {
				writeAPIErrorDetail(w, r, verr.Code, verr.SubFor, verr.Message)
			} else {
				writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
			}
			return
		}
		if doctype == "PurchaseRequisition" {
			description, _ := payload["description"].(string)
			if err := engines.EnsurePurchaseRequisitionDescription(tenantID, description); err != nil {
				writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
				return
			}
		}

		// ReportColumnProfile (Stage 28.3): a Universal (shared) column profile
		// can only be created or edited by privileged roles. 276.2: and anyone
		// else saves only a Personal profile under their own name (the stored
		// one is checked where it is loaded, above). Enforced here at the
		// generic-doc choke point so the client-side gate can't be bypassed by
		// a hand-crafted request.
		if doctype == engines.ReportColumnProfileDoctype && !engines.ColumnProfileWriteAllowed(role, r.Header.Get("Resolved-Username"), payload) {
			writeAPIErrorGeneric(w, r, http.StatusForbidden, columnProfileRefusal)
			return
		}

		// 57.26(c): a journal voucher is a finance posting. Its own route
		// already needs finance.post (140.12.9); the generic save asked only
		// for the doctype grant, which the shipped seed gives a Store Manager.
		if doctype == "JournalVoucher" && !journalVoucherSaveAllowed(role) {
			writeAPIErrorDetail(w, r, "GLOBAL-0011", "", "Journal vouchers are saved by a finance role.")
			return
		}

		// Expense claim controls (Stage 13.13c, MB 16.2): date window and
		// duplicate-bill check, only on creation of a new claim - not on
		// later edits to an existing one.
		if doctype == "ExpenseClaim" && id == "" {
			if err := engines.ValidateExpenseClaimControls(tenantID, payload); err != nil {
				writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
				return
			}
		}

		// Master Data business-rule validation (Stage 25 Batch 2; unified to
		// one generic call here 2026-08-19). ValidateMasterDataRules's own
		// switch is the doctype list - Item, Vendor, Customer, ProductContent,
		// Batch, SerialNumber, LottableConstraint, UOMConversion, and returns
		// nil untouched for every doctype not in it - so calling it
		// unconditionally on every save is exactly as safe as the three
		// separate per-doctype blocks this replaced, and closes them for
		// every doctype ADDED to that switch from here on without a fourth
		// (fifth, sixth, ...) copy of this same wiring.
		//
		// Found live, not in a test: Batch (42.1.2), SerialNumber (42.1.8),
		// LottableConstraint (42.1.7) and UOMConversion (42.1.10) all have a
		// real validateXMasterRules function wired into ValidateMasterDataRules's
		// switch and covered by a passing unit test that calls
		// ValidateMasterDataRules directly - but none of the four had ever
		// been reachable through this actual HTTP save path, because each was
		// added assuming (wrongly) that this choke point already called the
		// function generically the way Batch/SerialNumber's own doc comments
		// describe it. A duplicate (item, batch_no)/(customer, item,
		// attribute_key)/(item, from_uom, to_uom) row, or a self-converting
		// UOMConversion, saved clean through the real UI the entire time.
		//
		// effectiveID is the URL-path id on an update, or a client-supplied
		// payload["id"] on a create that sets one explicitly (e.g. "id: code",
		// this codebase's own convention), blank otherwise - a fresh
		// server-generated UUID can never collide with a stored sibling. Used
		// uniformly for every doctype now, including Vendor/Customer (whose
		// own rule functions never read docID at all, so this is not a
		// behaviour change for them).
		effectiveID := id
		if effectiveID == "" {
			if payloadID, exists := payload["id"]; exists && payloadID != nil {
				effectiveID = fmt.Sprintf("%v", payloadID)
			}
		}
		if doctype == "Item" {
			if err := engines.ValidateItemVariantUniqueness(tenantID, effectiveID, payload); err != nil {
				writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
				return
			}
		}
		if doctype == "ProductAttributeDef" || doctype == engines.ItemAttributeDoctype {
			engines.KeepLibraryAttributeIdentity(tenantID, effectiveID, payload) // Stage 81
		}
		if doctype == "Bin" {
			// 140.12.21: a bin's new zone is made with it, by someone who may make zones.
			if ok, _ := checkPermission(tenantID, r.Header.Get("Resolved-Role"), "Zone", "create"); ok {
				engines.EnsureBinZone(tenantID, r.Header.Get("Resolved-Username"), payload)
			}
		}
		engines.StampLoyaltyBlock(tenantID, effectiveID, r.Header.Get("Resolved-Username"), doctype, payload)
		if err := engines.ValidateMasterDataRules(tenantID, effectiveID, doctype, payload); err != nil {
			if verr, ok := err.(*engines.ValidationError); ok && verr.Code != "" {
				writeAPIErrorDetail(w, r, verr.Code, verr.SubFor, verr.Message)
			} else {
				writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
			}
			return
		}

		// GST enforcement (Stage 17.5): every non-empty PO items line must
		// resolve to an Item with hsn_code/gst_rate set; the computed
		// breakdown is stored on the document itself (no GL posting here -
		// PO creation posts no GL entries in this system, GRN receipt does).
		if doctype == "PurchaseOrder" {
			// Stage 49.3.4b: the GST breakdown and the totals, in
			// engines.ApplyPurchaseOrderTotals so a CSV import computes them
			// exactly as this save does.
			if err := engines.ApplyPurchaseOrderTotals(tenantID, payload); err != nil {
				writeEngineError(w, r, err, http.StatusUnprocessableEntity)
				return
			}
		}

		// Location master validation (Stage 17.9): the doctypes/fields where
		// this codebase's existing free-text location columns are actually
		// operational (stock movement/procurement, built or touched this
		// session) - not a blanket retrofit of every doctype that happens to
		// have a location-shaped field, which would be a much larger and
		// riskier change than this stage's confirmed decision called for.
		// Widened 24.37/18.2: Stage 18.1's Attendance/Asset/ExpenseClaim/
		// ProductionOrder "Location" typeahead fields were never wired into
		// this same choke point - every one of their existing live values
		// already matches a real Location id (verified against the dev DB
		// before enabling this), so no backfill was needed here, unlike the
		// Vendor/Item Link conversions added alongside this. The list lives in
		// engines so the form's Location picker reads the same one.
		for _, field := range engines.LocationReferenceFields[doctype] {
			locCode, _ := payload[field].(string)
			if locCode == "" {
				continue
			}
			canonical, err := engines.ResolveLocationReference(tenantID, locCode)
			if err != nil {
				writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, fmt.Sprintf("field %q: %v", field, err))
				return
			}
			// The picker may have sent the code or name; store the id,
			// which is what every earlier transaction stored.
			payload[field] = canonical
		}
		// Stage 93.9: the same for a person's department - picked from the
		// Department list, stored as its id.
		for _, field := range engines.DepartmentReferenceFields[doctype] {
			ref, _ := payload[field].(string)
			if ref == "" {
				continue
			}
			canonical, err := engines.ResolveDepartmentReference(tenantID, ref)
			if err != nil {
				writeEngineError(w, r, err, http.StatusUnprocessableEntity)
				return
			}
			payload[field] = canonical
		}

		// Setup Document ID and attributes
		docID := ""
		if id != "" {
			docID = id
		} else if payloadID, exists := payload["id"]; exists && payloadID != nil {
			docID = fmt.Sprintf("%v", payloadID)
		} else {
			docID = generateUUID()
		}

		// Re-approval-on-edit (Stage 13.8): capture the status this document
		// had *before* this write, so an edit to an already-Approved
		// approval-gated document can be forced back into the approval
		// queue after the upsert below, regardless of what status the
		// incoming payload itself claims. Stage 25 Batch 3 reuses this same
		// pre-write lookup (now also capturing the prior data, not just
		// status) for PurchaseOrder/ProductionOrder's own edit-gate checks
		// just below, rather than a second query.
		wasApproved := false
		var priorStatus string
		var priorData map[string]interface{}
		if docID != "" {
			var priorDataStr, priorCreatedBy string
			if errPrior := db.DB.QueryRow(fmt.Sprintf(`SELECT data, status, COALESCE(created_by, '') FROM %s.documents WHERE doctype = $1 AND id = $2`, schema), doctype, docID).Scan(&priorDataStr, &priorStatus, &priorCreatedBy); errPrior == nil {
				// Stage 73.D.9: someone else's schedule cannot be changed.
				if !engines.CreatorMayAccess(doctype, role, userID, priorCreatedBy) {
					writeAPIError(w, r, "GLOBAL-0011", "")
					return
				}
				wasApproved = priorStatus == "Approved"
				// 24.33: a failure here must not silently fall through with
				// priorData == nil - every edit-gate check downstream
				// (validatePurchaseOrderEditRules etc.) treats priorData ==
				// nil as "this is a create, nothing to gate", so swallowing
				// the error would let an invalid status transition through
				// on a row whose stored JSON happens to be corrupted.
				if err := json.Unmarshal([]byte(priorDataStr), &priorData); err != nil {
					writeAPIErrorGeneric(w, r, http.StatusInternalServerError, fmt.Sprintf("stored document %s data is corrupted: %v", docID, err))
					return
				}
			}
		}

		// Stage 25 Batch 3: GRN/PurchaseOrder/TransferOrder/ProductionOrder/
		// Employee/Leave transactional checks - same choke point as Batch
		// 2's ValidateMasterDataRules above, just for this stage's modules.
		// Stage 130.10 (78.3 c): typed dates within the client's window.
		if err := engines.ValidateDateLimits(tenantID, role, doctype, payload); err != nil {
			writeEngineError(w, r, err, http.StatusUnprocessableEntity)
			return
		}
		if err := engines.ValidateTransactionalRules(tenantID, doctype, docID, priorStatus, priorData, payload); err != nil {
			if verr, ok := err.(*engines.ValidationError); ok && verr.Code != "" {
				writeAPIErrorDetail(w, r, verr.Code, verr.SubFor, verr.Message)
			} else {
				writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
			}
			return
		}
		// Stage 148.10: a change to a listed vendor field waits for approval; the live value stays.
		if doctype == "Vendor" {
			engines.StampVendorOnboarding(tenantID, priorData, payload) // 168.3
		}
		var vendorFieldsHeld []string
		if doctype == "Vendor" && priorData != nil {
			held, err := engines.HoldVendorChanges(tenantID, docID, priorData, payload, userID, role)
			if err != nil {
				writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
				return
			}
			vendorFieldsHeld = held
		}

		// Stage 168.15: a changed value of a regulated attribute waits for approval; the stored value stays.
		attrValueHeld := false
		if doctype == "ProductAttributeValue" && priorData != nil {
			held, err := engines.HoldRegulatedAttributeChange(tenantID, priorData, payload, userID, role)
			if err != nil {
				writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
				return
			}
			attrValueHeld = held
		}

		// Optimistic locking (24.10): a caller can optionally include
		// expected_version (popped out before marshaling - not document
		// business data) to assert which version it last read. Omitted
		// (every existing caller today) preserves the exact prior
		// last-write-wins behavior; supplying it turns a stale concurrent
		// edit into a clear conflict instead of a silent overwrite.
		var expectedVersion *int
		if v, exists := payload["expected_version"]; exists {
			if n, ok := v.(float64); ok {
				iv := int(n)
				expectedVersion = &iv
			}
			delete(payload, "expected_version")
		}
		// Stage 73.2.8: a post-sale edit's reason belongs to its edit history,
		// not to the document - kept, then popped the same way.
		editReason, _ := payload["edit_reason"].(string)
		delete(payload, "edit_reason")
		// Stage 55.17a: a Customer's marketing consent changed on this save is
		// stamped with when and by whom (consent_updated_at / consent_source).
		engines.StampMarketingConsent(doctype, priorData, payload, userID)
		// Stage 146.3.14: who and when a bin or zone was blocked.
		engines.StampFlowBlock(doctype, priorData, payload, userID)
		// Stage 101: a Customer whose phone or email was erased is not
		// re-created, masked contacts are kept, profile fields record their
		// source, and changed consent ticks become ledger rows after the write.
		crmSave, crmSaveErr := engines.PrepareCRMCustomerSave(tenantID, doctype, role, id == "", priorData, payload,
			crmFirst(r.Header.Get("Resolved-Username"), userID), "form")
		if crmSaveErr != nil {
			writeEngineError(w, r, crmSaveErr, http.StatusUnprocessableEntity)
			return
		}
		// Stage 93.1 / 93.6: a location saved with no cost center gets one -
		// a same-name one linked, else CC00001 named after it - in place
		// before the single write below. Creates and edits alike: a
		// location's cost center is never blank.
		if doctype == "Location" {
			// Stage 108: a new location's blank Short / Facility Code is filled in.
			if id == "" {
				if err := engines.PrepareNewLocationCodes(tenantID, payload); err != nil {
					writeEngineError(w, r, err, http.StatusUnprocessableEntity)
					return
				}
			}
			if err := engines.PrepareLocationCostCenter(tenantID, docID, userID, payload); err != nil {
				writeEngineError(w, r, err, http.StatusUnprocessableEntity)
				return
			}
		}

		// Stage 130.10 (78.3 b, f, h): receipt timing, quote validity, the
		// input credit deadline - stamped on the record.
		engines.PrepareDayLimitStamps(tenantID, doctype, id == "", payload)

		// Stage 130.9 (72.D a): a new item starts as Draft when items need
		// release approval, and one still waiting is released only by it.
		if doctype == "Item" {
			if err := engines.PrepareItemRelease(tenantID, id == "", priorStatus, payload); err != nil {
				writeEngineError(w, r, err, http.StatusUnprocessableEntity)
				return
			}
		}
		// 403.4: with coupon approval on, a new coupon or a live one's new
		// terms wait as Draft and go to the approver once saved.
		voucherSubmit := false
		if doctype == "Voucher" {
			submit, err := engines.PrepareVoucherSave(tenantID, id == "", priorStatus, priorData, payload)
			if err != nil {
				writeEngineError(w, r, err, http.StatusUnprocessableEntity)
				return
			}
			voucherSubmit = submit
		}
		// Stage 130.16 (74.3.4): every template save is a version.
		if doctype == "PrintTemplate" {
			if err := engines.PreparePrintTemplateVersion(tenantID, docID, r.Header.Get("Resolved-User-ID"), id == "", priorData, payload); err != nil {
				writeEngineError(w, r, err, http.StatusUnprocessableEntity)
				return
			}
		}

		payloadBytes, _ := json.Marshal(payload)
		statusVal := "Active"
		if s, exists := payload["status"]; exists && s != nil {
			statusVal = fmt.Sprintf("%v", s)
		}

		// GLOBAL-0019 (ERP_LOOPHOLES_ANALYSIS.md Medium #9, "No Validation on
		// Document Status Transitions"): a plain create/update on an
		// approval-gated doctype must never be able to claim Approved/
		// Rejected directly - those states may only be reached through
		// SubmitForApproval/DecideApproval's own maker-checker/role/location
		// checks. This does NOT need a per-doctype valid-transition map (the
		// broader, genuinely open half of that finding, left for a future
		// business-rules decision) - approval-gated doctypes already have a
		// fully-defined state machine owned by the approval engine itself,
		// so "don't let a bare doc write short-circuit it" is enforceable
		// today with zero new business input. statusVal != priorStatus is
		// the guard: an edit that merely round-trips an already-Approved
		// document's unchanged status (the common "GET included status,
		// PUT sent the whole object back" pattern) still falls through here
		// exactly as before - the existing wasApproved/ResetToPendingOnEdit
		// logic below still forces it back to Pending Approval regardless.
		if isApprovalOnlyStatus(statusVal) && statusVal != priorStatus {
			if gated, errGate := engines.IsApprovalGated(tenantID, doctype); errGate == nil && gated {
				writeAPIErrorDetail(w, r, "GLOBAL-0019", "", fmt.Sprintf("Status %s is set only by the approval flow - save as Draft, then send it for approval.", statusVal))
				return
			}
		}
		// Stage 132.17: the same for a status that stands for stock or money
		// already moved - only the document's own action sets it, on a create
		// as much as on a change. Guide proved each one: a transfer saved as
		// Dispatched was received with nothing taken from the source, a claim
		// saved as Verified was paid unapproved, an invoice saved as Matched
		// was paid unmatched, an order saved as Material Issued completed
		// without using its materials. Engines write these statuses in SQL,
		// so none of them comes through here.
		if statusVal != priorStatus && isActionOnlyStatus(doctype, statusVal) {
			writeAPIErrorDetail(w, r, "GLOBAL-0019", "", fmt.Sprintf("Status %s is set only by the %s's own action, not by a save - save it, then use that action.", statusVal, doctype))
			return
		}

		// Extension before_save hooks (Stage 14.17-14.20): synchronous, and
		// a failure blocks the save outright - a 3rd-party pricing/
		// validation hook that doesn't run must not let this proceed with
		// an unreviewed value. No-op (zero network calls) when no hook is
		// registered for this doctype, which is the overwhelmingly common
		// case for every tenant that hasn't set one up.
		if errHook := engines.InvokeBeforeSaveHooks(tenantID, r.Header.Get("Resolved-User-ID"), doctype, docID, payload); errHook != nil {
			writeEngineError(w, r, errHook, http.StatusBadGateway)
			return
		}

		// Perform Upsert using parameterized parameters (SQL Injection Safe).
		// version = version + 1 on every successful write; the ON CONFLICT
		// DO UPDATE's WHERE clause (24.10) is what makes the write
		// conditional - it only ever evaluates on an actual conflict (an
		// update to a pre-existing row), never on a fresh create, and only
		// blocks the write when the caller supplied an expected_version that
		// no longer matches. NULL (no expected_version supplied) always
		// passes, so this is a no-op for every caller that doesn't opt in.
		//
		// 2026-10-10, two guards on the conflict path (found recording the SOP
		// BOM chapter): the existing row must be the same record type - ids
		// are unique across ALL doctypes in this table, so a create whose id
		// was another type's record used to overwrite that record's data; it
		// is now refused. And a create that reuses the id of a deleted record
		// brings it back with the new data - it used to report success while
		// the row stayed deleted and never appeared anywhere.
		// Stage 130.9 (72.D e): an edit records its editor and reason
		// (updated_by / edit_reason), which the audit trigger reads.
		// Stage 135.21: a create never lands on an existing goods receipt - a
		// client-supplied id of one upserted over it and re-ran the create-only
		// posting below (stock and item cost in twice, ledger and GL skipped
		// as replays). Refused here, at the write, so two creates at once
		// cannot both get through either.
		createOverGRN := id == "" && doctype == "GRN"
		// 57.26(j): a create never replaces a live record of its own type -
		// a typed code (or id) someone already uses is refused, not upserted
		// over it. Every screen edits through /{id}; the two PIM records keyed
		// by what they are about (item + attribute, item + language) are set
		// by saving them again, so they keep the upsert. A deleted record's
		// id still brings it back (2026-10-10).
		createOverLive := id == "" && !createSetsByKey[doctype]
		query := fmt.Sprintf(`
			INSERT INTO %s.documents (id, doctype, data, status, created_by, version)
			VALUES ($1, $2, $3, $4, $5, 1)
			ON CONFLICT (id) DO UPDATE SET
				data = EXCLUDED.data,
				status = EXCLUDED.status,
				updated_at = CURRENT_TIMESTAMP,
				updated_by = $5,
				edit_reason = NULLIF($8, ''),
				version = %s.documents.version + 1,
				deleted_at = CASE WHEN $7::bool THEN NULL ELSE %s.documents.deleted_at END
			WHERE %s.documents.doctype = EXCLUDED.doctype
			  AND ($6::int IS NULL OR %s.documents.version = $6)
			  AND NOT $9::bool
			  AND NOT ($10::bool AND %s.documents.deleted_at IS NULL)
			RETURNING version`, schema, schema, schema, schema, schema, schema)
		// 290.3: the version this write made goes back in the answer, so a
		// screen that saves again without reloading asks for that one. No row
		// back means the WHERE above refused the write.
		var savedVersion int
		saveErr := db.DB.QueryRow(query, docID, doctype, payloadBytes, statusVal, userID, expectedVersion, id == "", strings.TrimSpace(editReason), createOverGRN, createOverLive).Scan(&savedVersion)
		if saveErr != nil && saveErr != sql.ErrNoRows {
			if dup := engines.DuplicateKeyRefusal(tenantID, doctype, saveErr); dup != nil { // 140.14.1
				writeEngineError(w, r, dup, http.StatusConflict)
				return
			}
			writeAPIErrorGeneric(w, r, http.StatusInternalServerError, saveErr.Error())
			return
		}
		if saveErr == sql.ErrNoRows {
			if expectedVersion != nil {
				writeAPIErrorGeneric(w, r, http.StatusConflict, "This document was modified by someone else since you last loaded it - please refresh and try again")
			} else if createOverGRN {
				writeAPIErrorGeneric(w, r, http.StatusConflict, fmt.Sprintf("%q already exists - open that record to change it, or use a different number.", docID))
			} else if createOverLive && recordIsOfType(schema, docID, doctype) {
				writeAPIErrorGeneric(w, r, http.StatusConflict, fmt.Sprintf("%q already exists - open that record to change it, or use a different code.", docID))
			} else {
				writeAPIErrorGeneric(w, r, http.StatusConflict, fmt.Sprintf("%q is already used by a different kind of record. Use a different code.", docID))
			}
			return
		}
		docWritten = true
		crmSave.Commit(docID, id == "")
		engines.AuditFlowBlock(tenantID, doctype, priorData, payload, userID) // Stage 146.3.14, once the save is in
		// 201.2: items printing an item name's old alias print the new one.
		if doctype == "ItemName" {
			engines.FollowItemNameAlias(tenantID, docID, priorData, payload)
		}

		if doctype == "GRN" && id == "" { // Stage 146.3.8: the gate entry now has its receipt
			_ = engines.LinkGateEntryToGRN(tenantID, docID, func() string { s, _ := payload["gate_entry_id"].(string); return s }())
		}

		// Extension after_save hooks (Stage 14.17-14.20): fired async - the
		// save already committed, so a notification/sync hook's failure
		// can't roll it back and shouldn't slow down the response.
		engines.InvokeAfterSaveHooksAsync(tenantID, r.Header.Get("Resolved-User-ID"), doctype, docID, payload)

		// Stage 130.9 (72.D a): the new item goes to its approver at once.
		if doctype == "Item" && id == "" && statusVal == "Draft" && engines.ItemReleaseApprovalOn(tenantID) {
			if errSub := engines.SubmitForApproval(tenantID, "Item", docID, userID, role); errSub != nil {
				engines.LogSystemError(tenantID, r.Header.Get("Resolved-Correlation-ID"), "ITEM_RELEASE_SUBMIT_FAILED", r.URL.Path, errSub.Error(), "")
			} else {
				statusVal = "Pending Approval"
			}
		}

		if voucherSubmit && statusVal == "Draft" { // 403.4
			if errSub := engines.SubmitForApproval(tenantID, "Voucher", docID, userID, role); errSub != nil {
				engines.LogSystemError(tenantID, r.Header.Get("Resolved-Correlation-ID"), "COUPON_SUBMIT_FAILED", r.URL.Path, errSub.Error(), "")
			} else {
				statusVal = "Pending Approval"
			}
		}

		if wasApproved {
			if gated, errGate := engines.IsApprovalGated(tenantID, doctype); errGate == nil && gated {
				if errReset := engines.ResetToPendingOnEdit(tenantID, doctype, docID, userID, role, payload); errReset != nil {
					engines.LogSystemError(tenantID, r.Header.Get("Resolved-Correlation-ID"), "APPROVAL_RESET_FAILED", r.URL.Path, errReset.Error(), "")
				} else {
					// BLD-035: the row's real stored status just moved to
					// "Pending Approval" underneath statusVal (ResetToPendingOnEdit
					// writes it directly, not through the upsert above) - keep the
					// value this handler is about to report back in sync with it,
					// so the response below doesn't claim the pre-edit status while
					// the document actually dropped back into the approval queue.
					statusVal = "Pending Approval"
				}
			}
		}

		// Stage 130.9 (72.D e): one signed audit event per edit - who changed
		// which fields, and why - for every client.
		// 49.5.4 (b): the one choke point a CSV import shares.
		if priorData != nil && id != "" {
			engines.LogDocumentEdit(tenantID, userID, doctype, docID, priorData, payload, editReason)
		}

		// Stage 73.2.8: the edit history of an issued sale, now it is saved.
		if errEdit := engines.RecordPostSaleEdit(tenantID, doctype, docID, priorStatus, priorData, payload, userID, editReason); errEdit != nil {
			engines.LogSystemError(tenantID, r.Header.Get("Resolved-Correlation-ID"), "SALE_EDIT_HISTORY_FAILED", r.URL.Path, errEdit.Error(), "")
		}

		// PIM Product Profile auto-create (Stage 15.2, V2 §6.1 step 2):
		// "PIM profile is auto-created with status PIM Draft." Create-only
		// (id == "" means this request hit the create route, not update) -
		// EnsurePIMProductProfile itself is also idempotent (ON CONFLICT DO
		// NOTHING), so this is belt-and-suspenders, not load-bearing.
		if doctype == "Item" && id == "" {
			if errProfile := engines.EnsurePIMProductProfile(tenantID, docID); errProfile != nil {
				engines.LogSystemError(tenantID, r.Header.Get("Resolved-Correlation-ID"), "PIM_PROFILE_CREATE_FAILED", r.URL.Path, errProfile.Error(), "")
			}
		}

		// HR Access Link Hook (Stage 13.13a, MB 16.3): an Employee's
		// active/inactive status controls their linked ERP user's ability
		// to log in.
		if doctype == "Employee" {
			empUserID, _ := payload["user_id"].(string)
			empStatus, _ := payload["status"].(string)
			empExit, _ := payload["date_of_exit"].(string)
			priorEmpStatus, _ := priorData["status"].(string)
			priorEmpExit, _ := priorData["date_of_exit"].(string)
			if priorEmpStatus == "" {
				priorEmpStatus = priorStatus
			}
			if errSync := engines.SyncEmployeeAccessLink(r.Context(), tenantID, engines.EmployeeAccessChange{
				UserID: empUserID, Status: empStatus, ExitDate: empExit,
				PriorStatus: priorEmpStatus, PriorExitDate: priorEmpExit, Actor: r.Header.Get("Resolved-Username"),
			}); errSync != nil {
				engines.LogSystemError(tenantID, r.Header.Get("Resolved-Correlation-ID"), "ACCESS_LINK_SYNC_FAILED", r.URL.Path, errSync.Error(), "")
			}
			// Stage 93.9: HR leads - the linked user takes the employee's department.
			empDept, _ := payload["department"].(string)
			if errSync := engines.SyncUserDepartmentFromEmployee(tenantID, empUserID, empDept); errSync != nil {
				engines.LogSystemError(tenantID, r.Header.Get("Resolved-Correlation-ID"), "DEPARTMENT_SYNC_FAILED", r.URL.Path, errSync.Error(), "")
			}
		}

		// Attendance location-mismatch check (HR-0268, Stage 25 Batch 3): a
		// Warning catalog entry with Blocking:false - it logs/audits, it
		// never rejects the save (unlike the checks routed through
		// ValidateTransactionalRules above, which are all Blocking:true).
		if doctype == "Attendance" {
			if mismatched, msg := engines.CheckAttendanceLocationMismatch(tenantID, payload); mismatched {
				logForEntry(r, errorCatalog["HR-0268"], msg)
			}
		}

		// GRN Callback Hook: Automatically post received items to inventory ledger.
		// Stage 26.3.1: gated to id == "" (create-only), same convention as the
		// Item/PIM-profile create-only check above - this previously ran on
		// EVERY save including edits, so re-saving an existing GRN with its
		// same received_items (e.g. a future Approve/Cancel status-transition
		// action) would silently double-post the same qty into
		// inventory_availability a second time. GRN had no UI at all before
		// this stage's Workbench screen, so the bug was real but dormant
		// (unreachable) until now - closing it here rather than shipping a
		// screen that could newly trigger it.
		var grnNotes engines.GRNNotesResult
		// Stage 94: a receipt in steps posts nothing when it is saved - each
		// child posts at its MRP step (engines/grn_steps_post.go).
		if doctype == "GRN" && id == "" && engines.IsGRNStepFlow(payload) {
			engines.SyncGRNLineRows(tenantID, docID)
		}
		if doctype == "GRN" && id == "" && !engines.IsGRNStepFlow(payload) {
			locationCode, _ := payload["location"].(string)
			// GRN's own registered schema (db/migrations/migrations_phase3.sql) declares the mandatory
			// field as "received_items", a JSON-encoded string (same convention as BOM's
			// "components" field, engines/manufacturing.go fetchBOM) - not a raw "items"
			// array key, which was never part of GRN's declared schema and left this stock
			// posting silently unreachable for any caller filling in the actual mandatory field.
			var items []interface{}
			if receivedItemsStr, ok := payload["received_items"].(string); ok && receivedItemsStr != "" {
				if err := json.Unmarshal([]byte(receivedItemsStr), &items); err != nil {
					// 24.18: a malformed received_items previously failed
					// silently (items stayed nil, so the len(items) > 0
					// check below just skipped posting) - the GRN would
					// have saved successfully with zero stock effect and no
					// indication anything was wrong. Reject it instead.
					writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, fmt.Sprintf("received_items is not valid JSON: %v", err))
					return
				}
			}
			if locationCode != "" && len(items) > 0 {
				// Stage 26.5.2: QC-aware posting - accepted qty still lands
				// in `available` exactly as PostInventoryLedger always did;
				// rejected/damaged qty now routes to the qc_hold/damaged
				// buckets instead of being silently posted as available
				// alongside it (see engines/wms_receiving.go).
				// Stage 162.11: the inventory.stock_changed outbox row is written in
				// this same transaction.
				_, errLedger := engines.PostGRNReceiptAndPublish(tenantID, locationCode, items, userID, docID)
				if errLedger != nil {
					// Stage 30.2.1: this used to be a bare log.Printf, so a
					// failed stock post returned HTTP 200 "saved" - the
					// receipt counted against the PO (closing it to further
					// GRNs, PURCHA-0084) while no stock ever moved, and the
					// only trace was a line in the server log nobody reads.
					//
					// The document row is already committed by this point and
					// can't be rolled back into the same transaction, so the
					// receipt is reversed the way the domain already expresses
					// it - status Cancelled, which is a declared GRN status
					// and is exactly what fetchGRNReceivedQuantities excludes,
					// so the PO stays open for a real receipt. Then the caller
					// is told, instead of being congratulated.
					engines.LogSystemError(tenantID, r.Header.Get("Resolved-Correlation-ID"), "ERROR", r.URL.Path,
						fmt.Sprintf("GRN %s: stock posting failed, receipt cancelled: %v", docID, errLedger), "")
					if _, errCancel := db.DB.Exec(fmt.Sprintf(
						`UPDATE %s.documents SET status = 'Cancelled', data = jsonb_set(data::jsonb, '{posting_error}', to_jsonb($1::text), true), updated_at = CURRENT_TIMESTAMP WHERE doctype = 'GRN' AND id = $2`, schema),
						errLedger.Error(), docID); errCancel != nil {
						// Reversal itself failed - now the row really is
						// inconsistent, so say so loudly rather than reporting
						// the friendlier "nothing was posted" message below.
						engines.LogSystemError(tenantID, r.Header.Get("Resolved-Correlation-ID"), "CRITICAL", r.URL.Path,
							fmt.Sprintf("GRN %s: could not cancel after a failed stock post - the receipt counts against its PO but no stock moved: %v", docID, errCancel), "")
						writeAPIErrorGeneric(w, r, http.StatusInternalServerError, fmt.Sprintf("Goods receipt %s could not post to stock and could not be reversed automatically - cancel it manually before receiving again.", docID))
						return
					}
					writeAPIErrorGeneric(w, r, http.StatusInternalServerError, fmt.Sprintf("Goods receipt %s could not be posted to stock at %s, so it was cancelled and no stock was added. Check the location is active, then post the receipt again.", docID, locationCode))
					return
				}

				// Stage 51.6: barcode a received Item automatically if it
				// doesn't already have one - best-effort, see
				// EnsureItemBarcodes's own comment for why this never fails
				// the receipt itself.
				// Stage 57.7: the tenant's barcode policy - the permanent barcode
				// unless generation is off, plus a receipt-date barcode when on.
				engines.EnsureReceiptBarcodes(tenantID, docID, items)
				engines.MarkASNReceivedIfComplete(tenantID, docID)  // Stage 55.7
				engines.MatchCrossDockPlansForGRN(tenantID, docID)  // Stage 130.13 (80.7 g)
				engines.NotifyBuyerOfGRNRejections(tenantID, docID) // Stage 146.4.6(d)

				// Stage 62: the PO-vs-invoice price difference is settled by a
				// Debit Note / Vendor Credit Note raised and posted now - never a
				// hold. A note that cannot post is reported, the receipt stands.
				grnNotes = engines.PostGRNRateDifferenceNotes(tenantID, docID, userID, r.Header.Get("Resolved-Location"))
			}
			engines.SyncGRNLineRows(tenantID, docID) // Stage 94.1: the GRN register reads every receipt
		}
		// Stage 57.3: a saved Item's HSN teaches the HSN catalogue, so the next
		// New Item can pick it. Here, after the save has succeeded, so a rejected
		// Item never teaches it a code; and non-fatal - unlike the PR
		// description, the catalogue is never a reason an Item save fails.
		if doctype == "Item" {
			hsn, _ := payload["hsn_code"].(string)
			rate, _ := strconv.ParseFloat(fmt.Sprintf("%v", payload["gst_rate"]), 64)
			if errHSN := engines.EnsureHSNCode(tenantID, hsn, rate); errHSN != nil {
				engines.LogSystemError(tenantID, r.Header.Get("Resolved-Correlation-ID"), "WARN", r.URL.Path, fmt.Sprintf("could not learn HSN %q into the catalogue: %v", hsn, errHSN), "")
			}
		}
		if statusVal == "Cancelled" || statusVal == "Rejected" {
			engines.CancelWorkTasksForSource(tenantID, doctype, docID, userID) // 146.3.3
		}
		if doctype == "VendorInvoice" && statusVal == "Cancelled" { // Stage 148.1
			if rErr := engines.ReverseVendorBillDifference(tenantID, docID, userID); rErr != nil {
				engines.LogSystemError(tenantID, "", "ERROR", "vendor-bill-cancel", fmt.Sprintf("bill %s cancelled, difference not reversed: %v", docID, rErr), "")
			}
		}
		// BLD-035: this used to always report the literal "saved" regardless of
		// what the document's real resulting status was - a caller (the generic
		// dynamic form chief among them) had no truthful signal to distinguish a
		// plain Draft save from a save that quietly reset an edited Approved
		// document back to Pending Approval, and could never render an actual
		// business outcome like "Paid" from this response. statusVal already
		// tracks the value actually persisted above (including the Pending
		// Approval reassignment just above when a re-approval-on-edit reset ran).
		resp := map[string]any{
			"status":  statusVal,
			"id":      docID,
			"version": savedVersion, // 290.3
		}
		if grnNotes.DebitNoteID != "" {
			resp["debit_note_id"] = grnNotes.DebitNoteID
		}
		if grnNotes.VendorCreditNoteID != "" {
			resp["vendor_credit_note_id"] = grnNotes.VendorCreditNoteID
		}
		if doctype == "VendorInvoice" { // Stage 146.4.6(b): warn, never refuse
			if msg := engines.VendorInvoiceBeforePO(tenantID, payload); msg != "" {
				resp["warning"] = msg
				logForEntry(r, errorCatalog[engines.VendorInvoiceBeforePOCode], msg)
			}
		}
		if msg := engines.AssortmentWarnDocument(tenantID, doctype, docID, priorData, payload); msg != "" {
			resp["range_warning"] = msg
			logForEntry(r, errorCatalog["PIM-9240"], msg)
		}
		if grnNotes.Warning != "" {
			resp["notes_warning"] = grnNotes.Warning
		}
		if attrValueHeld {
			resp["held_fields"] = "value"
		}
		if len(vendorFieldsHeld) > 0 { // Stage 148.10: the form says what is waiting, or the edit looks lost
			resp["held_fields"] = strings.Join(vendorFieldsHeld, ", ")
		}
		_ = json.NewEncoder(w).Encode(resp)

	case http.MethodDelete:
		if id == "" {
			writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Document ID is required")
			return
		}

		var status, documentType, createdBy string
		err = db.DB.QueryRow(fmt.Sprintf(`SELECT d.status, m.document_type, COALESCE(d.created_by, '') FROM %s.documents d JOIN %s.doctype_meta m ON m.name = d.doctype WHERE d.id = $1 AND d.doctype = $2 AND d.deleted_at IS NULL`, schema, schema), id, doctype).Scan(&status, &documentType, &createdBy)
		if err == sql.ErrNoRows {
			writeAPIError(w, r, "GLOBAL-0004", "")
			return
		}
		if err != nil {
			writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
			return
		}
		if !engines.CreatorMayAccess(doctype, role, userID, createdBy) { // Stage 73.D.9
			refuseAsNotFound(w, r, tenantID, userID, "delete", doctype, id)
			return
		}
		// Stage 49.4.7: a record this session cannot read (another store's,
		// another employee's, another owner's) is not deleted either, and the
		// refusal reads exactly like a missing record.
		{
			var storedStr string
			if scanErr := db.DB.QueryRow(fmt.Sprintf(`SELECT data FROM %s.documents WHERE doctype = $1 AND id = $2 AND deleted_at IS NULL`, schema), doctype, id).Scan(&storedStr); scanErr == nil {
				var stored map[string]interface{}
				_ = json.Unmarshal([]byte(storedStr), &stored)
				rule := documentReadRule{doctype: doctype, role: role, location: location, supplierCode: supplierCode, scope: docScope}
				if stored != nil && !rule.visible(stored) {
					refuseAsNotFound(w, r, tenantID, userID, "delete", doctype, id)
					return
				}
				if doctype == engines.ReportColumnProfileDoctype && !engines.ColumnProfileWriteAllowed(role, r.Header.Get("Resolved-Username"), stored) {
					writeAPIErrorGeneric(w, r, http.StatusForbidden, columnProfileRefusal)
					return
				}
			}
		}
		if doctype == "PurchaseOrder" {
			// Stage 65.2 (the user, 2026-10-16: delete "any PO with no goods
			// received", for roles with Delete on Purchase Order): any status,
			// approved and sent included, until a goods receipt exists.
			receipts, rErr := engines.PurchaseOrderReceipts(tenantID, id)
			if rErr != nil {
				writeAPIErrorGeneric(w, r, http.StatusInternalServerError, rErr.Error())
				return
			}
			if len(receipts) > 0 {
				writeAPIErrorDetail(w, r, "PURCHA-0320", "", "Goods received on: "+strings.Join(receipts, ", "))
				return
			}
		} else if doctype == "ProductAttributeDef" || doctype == engines.ItemAttributeDoctype {
			// Stage 81: an attribute set up from the library is switched off, never deleted.
			if gErr := engines.CheckAttributeDelete(tenantID, id); gErr != nil {
				writeEngineError(w, r, gErr, http.StatusInternalServerError)
				return
			}
		} else if doctype == engines.StewardshipDoctype || doctype == "ProductAttributeValue" {
			// Stage 47.13.4: the register and a stewarded value keep their own rules on delete.
			if gErr := engines.CheckStewardshipDelete(tenantID, doctype, id, userID); gErr != nil {
				writeEngineError(w, r, gErr, http.StatusUnprocessableEntity)
				return
			}
			if doctype == "ProductAttributeValue" { // 168.12 / 168.15: a delete blanks the value
				if gErr := engines.CheckAttributeValueDelete(tenantID, id); gErr != nil {
					writeEngineError(w, r, gErr, http.StatusUnprocessableEntity)
					return
				}
			}
		} else if documentType == "Transaction" && postedDocumentStatuses[status] {
			// Stage 74.1.5: a posted document is undone by its own reversing
			// document, never deleted - its stock and GL rows would be orphaned.
			writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "An approved or posted document cannot be deleted - reverse it instead")
			return
		}
		if doctype == "VendorInvoice" {
			// Stage 148.1: a bill that goes away takes back the cost difference it booked.
			if rErr := engines.ReverseVendorBillDifference(tenantID, id, userID); rErr != nil {
				writeEngineError(w, r, rErr, http.StatusInternalServerError)
				return
			}
		}
		// updated_by names who deleted it in the record's audit row (406.3).
		_, err = db.DB.Exec(fmt.Sprintf("UPDATE %s.documents SET deleted_at = CURRENT_TIMESTAMP, updated_at = CURRENT_TIMESTAMP, updated_by = $3 WHERE id = $1 AND doctype = $2 AND deleted_at IS NULL", schema), id, doctype, userID)
		if err != nil {
			writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
			return
		}

		// The record's DELETE_ audit row is written by the update itself (406.2).
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "deleted"})

	default:
		// Stage 162.3: a PUT / PATCH on a locked record says why, once, here.
		if (r.Method == http.MethodPut || r.Method == http.MethodPatch) && id != "" {
			if msg := engines.LockedRecordMessage(tenantID, doctype, id); msg != "" {
				writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, msg)
				return
			}
		}
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed on this endpoint")
	}
}

// refuseAsNotFound (Stage 49.4.7, the disclosure rule) answers a record the
// session may not reach exactly as a record that does not exist - 404
// GLOBAL-0004 on a read, an update, a delete and an attachments list alike -
// so a refusal never confirms the record is there. The refusal itself stays
// on the audit log as GLOBAL-0011, which is what it answered before 49.4.7.
func refuseAsNotFound(w http.ResponseWriter, r *http.Request, tenantID, userID, action, doctype, id string) {
	engines.LogAuditEvent(tenantID, userID, "GLOBAL-0011", "Error", fmt.Sprintf("[GLOBAL-0011] out-of-scope %s of %s %s answered as not found", action, doctype, id))
	writeAPIError(w, r, "GLOBAL-0004", "")
}

// checkPermission is engines.RoleMayOnDoctype - one copy, which the CSV
// import's per-row check (Stage 49.3.4) reads too.
func checkPermission(tenantID string, role string, doctype string, action string) (bool, error) {
	return engines.RoleMayOnDoctype(tenantID, role, doctype, action)
}

func handleLabels(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")

	switch r.Method {
	case http.MethodGet:
		labels, err := engines.GetLabels(tenantID)
		if err != nil {
			writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
			return
		}
		_ = json.NewEncoder(w).Encode(labels)

	case http.MethodPost:
		if !requireHRAdmin(w, r, r.Header.Get("Resolved-Role")) {
			return
		}
		var req struct {
			OriginalText string `json:"original_text"`
			CustomText   string `json:"custom_text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid payload")
			return
		}
		if req.OriginalText == "" || req.CustomText == "" {
			writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields original_text and custom_text are required")
			return
		}

		err := engines.SaveLabel(tenantID, req.OriginalText, req.CustomText)
		if err != nil {
			writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
			return
		}
		// META-0202 (Stage 25.5): non-blocking - the save above already
		// committed, this only logs/audits a same-target-text collision so
		// an admin renaming two different concepts to the same word finds
		// out, without being stopped from doing it.
		if conflict, msg := engines.CheckLabelReplacementConflict(tenantID, req.OriginalText, req.CustomText); conflict {
			logForEntry(r, errorCatalog["META-0202"], msg)
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "saved"})

	case http.MethodDelete:
		if !requireHRAdmin(w, r, r.Header.Get("Resolved-Role")) {
			return
		}
		orig := r.URL.Query().Get("original_text")
		if orig == "" {
			writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Query parameter original_text is required")
			return
		}

		err := engines.DeleteLabel(tenantID, orig)
		if err != nil {
			writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "deleted"})

	default:
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed on this endpoint")
	}
}

// handleSequence mints numbering-sequence codes - HR/Admin-only (24.2):
// this is global config generation, not a per-record action, so the same
// gate as handleLabels/handlePrefix's write paths applies to the whole
// handler rather than just a subset of methods.
func handleSequence(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed on this endpoint")
		return
	}
	if !requireHRAdmin(w, r, r.Header.Get("Resolved-Role")) {
		return
	}

	var req struct {
		DocType       string `json:"doc_type"`
		StoreCode     string `json:"store_code"`
		FinancialYear string `json:"financial_year"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid payload")
		return
	}
	if req.DocType == "" || req.FinancialYear == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "doc_type and financial_year are required")
		return
	}

	code, err := engines.GenerateSequence(tenantID, req.DocType, req.StoreCode, req.FinancialYear)
	if err != nil {
		// ADMINC-0030 (Stage 25.5): an inactive numbering config is a
		// client-correctable config problem, not a server crash - this was
		// a blanket 500 for every GenerateSequence error before the engine
		// started returning a precise *ValidationError for that case.
		writeEngineError(w, r, err, http.StatusInternalServerError)
		return
	}

	engines.LogAuditEvent(tenantID, "system", "GENERATE_SEQUENCE", "SUCCESS", fmt.Sprintf("Generated %s sequence code: %s", req.DocType, code))

	_ = json.NewEncoder(w).Encode(map[string]string{"code": code})
}

// handlePrefix lists and saves number series (Admin -> Prefix
// Configurations). Stage 60.1 moved the shape rules into
// engines.SaveNumberSeries so the screen, imports and any future caller get
// the same validation (suffix, per-store overrides, prefix collisions).
func handlePrefix(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")

	switch r.Method {
	case http.MethodGet:
		configs, err := engines.ListNumberSeries(tenantID)
		if err != nil {
			writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
			return
		}
		_ = json.NewEncoder(w).Encode(configs)

	case http.MethodPost:
		if !requireHRAdmin(w, r, r.Header.Get("Resolved-Role")) {
			return
		}
		// IncludeStore and StoreOverrides are pointers/nil-able so an omitted
		// field keeps the stored value - this endpoint is a full upsert, and a
		// caller that predates a field must not wipe it on every save.
		var req struct {
			DocType        string                                 `json:"doc_type"`
			Prefix         string                                 `json:"prefix"`
			Suffix         string                                 `json:"suffix"`
			Separator      string                                 `json:"separator"`
			PaddingWidth   int                                    `json:"padding_width"`
			ResetFrequency string                                 `json:"reset_frequency"`
			ActiveStatus   bool                                   `json:"active_status"`
			IncludeStore   *bool                                  `json:"include_store"`
			StoreOverrides map[string]engines.StoreSeriesOverride `json:"store_overrides"`
			YearFormat     *string                                `json:"year_format"`
			YearPosition   *string                                `json:"year_position"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid payload")
			return
		}
		if !validResetFrequencies[strings.ToUpper(strings.TrimSpace(req.ResetFrequency))] {
			writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "reset_frequency must be one of ANNUAL, MONTHLY, NEVER")
			return
		}
		series := engines.NumberSeries{
			DocType: req.DocType, Prefix: req.Prefix, Suffix: req.Suffix, Separator: req.Separator,
			PaddingWidth: req.PaddingWidth, ResetFrequency: req.ResetFrequency, ActiveStatus: req.ActiveStatus,
		}
		if req.YearFormat != nil {
			series.YearFormat = *req.YearFormat
		}
		if req.YearPosition != nil {
			series.YearPosition = *req.YearPosition
		}
		if req.YearFormat == nil || req.YearPosition == nil {
			// Omitted (a caller older than Stage 86.2 / 115.1): keep what is stored.
			if all, err := engines.ListNumberSeries(tenantID); err == nil {
				for _, s := range all {
					if s.DocType != strings.TrimSpace(req.DocType) {
						continue
					}
					if req.YearFormat == nil {
						series.YearFormat = s.YearFormat
					}
					if req.YearPosition == nil {
						series.YearPosition = s.YearPosition
					}
				}
			}
		}
		if err := engines.SaveNumberSeries(tenantID, series, req.IncludeStore, req.StoreOverrides); err != nil {
			writeEngineError(w, r, err, http.StatusInternalServerError)
			return
		}

		engines.LogAuditEvent(tenantID, r.Header.Get("Resolved-User-ID"), "UPDATE_PREFIX_CONFIG", "SUCCESS", fmt.Sprintf("Updated number series for %s", req.DocType))
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "saved"})

	default:
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed on this endpoint")
	}
}

func handleAuditLogs(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed on this endpoint")
		return
	}

	// 24.20: same limit/offset query-param pattern the generic doc-list
	// endpoint already supports, preserving the old hardcoded-100 default
	// for a caller that passes neither, capped at the same max.
	limit := 100
	if v := r.URL.Query().Get("limit"); v != "" {
		if parsed, err := strconv.Atoi(v); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	if maxLimit := maxListLimitFor(tenantID); limit > maxLimit {
		limit = maxLimit
	}
	offset := 0
	if v := r.URL.Query().Get("offset"); v != "" {
		if parsed, err := strconv.Atoi(v); err == nil && parsed >= 0 {
			offset = parsed
		}
	}

	rows, err := db.DB.Query(fmt.Sprintf("SELECT id, user_id, action, status, details, created_at FROM %s.audit_logs ORDER BY created_at DESC LIMIT $1 OFFSET $2", schema), limit, offset)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()

	type AuditLog struct {
		ID        string `json:"id"`
		UserID    string `json:"user_id"`
		Action    string `json:"action"`
		Status    string `json:"status"`
		Details   string `json:"details"`
		CreatedAt string `json:"created_at"`
	}

	logs := []AuditLog{}
	for rows.Next() {
		var l AuditLog
		if err := rows.Scan(&l.ID, &l.UserID, &l.Action, &l.Status, &l.Details, &l.CreatedAt); err != nil {
			writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
			return
		}
		logs = append(logs, l)
	}

	_ = json.NewEncoder(w).Encode(logs)
}

func handleSystemLogs(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed on this endpoint")
		return
	}

	// 206.2: open faults only, one row per fault with its count - refusals
	// (sign-in, validation, permission) stay in the log for the correlation
	// trail but are not errors to fix.
	faults, err := engines.ListSystemFaults(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(faults)
}

// handleResolveSystemFault (206.3) closes every open occurrence of one fault
// on the System Errors screen. Super Admin only (admin.patch): it is the
// owner's fix list. A new occurrence opens the fault again by itself.
func handleResolveSystemFault(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed on this endpoint")
		return
	}
	var body struct {
		LogID string `json:"log_id"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body); err != nil || body.LogID == "" {
		writeAPIErrorGeneric(w, r, http.StatusBadRequest, "Choose an error to resolve.")
		return
	}
	tenantID, userID, _ := resolvedContext(r)
	by := r.Header.Get("Resolved-Username")
	if by == "" {
		by = userID
	}
	n, err := engines.ResolveSystemFault(tenantID, body.LogID, by)
	if errors.Is(err, engines.ErrSystemFaultNotFound) {
		writeAPIErrorGeneric(w, r, http.StatusNotFound, "That error is no longer in the log.")
		return
	}
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	engines.LogAuditEventCtx(r.Context(), tenantID, userID, "SYSTEM_ERROR_RESOLVED", "Success",
		fmt.Sprintf("Resolved %d occurrence(s) of system error %s", n, body.LogID))
	_ = json.NewEncoder(w).Encode(map[string]any{"resolved": n})
}

func handleDebugPanic(w http.ResponseWriter, r *http.Request) {
	panic("Deliberate testing panic: Dynamic recovery log engine operational!")
}

// handleReactivateMasterDocument is the only way to clear a soft-delete
// tombstone. Transactions remain immutable once deleted; masters can be
// restored by someone with their normal update permission.
func handleReactivateMasterDocument(w http.ResponseWriter, r *http.Request) {
	tenantID, role := r.Header.Get("Resolved-Tenant-ID"), r.Header.Get("Resolved-Role")
	doctype, id := r.PathValue("doctype"), r.PathValue("id")
	allowed, err := checkPermission(tenantID, role, doctype, "update")
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	if !allowed {
		writeAPIError(w, r, "GLOBAL-0011", "")
		return
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	var documentType string
	if err := db.DB.QueryRow(fmt.Sprintf("SELECT document_type FROM %s.doctype_meta WHERE name = $1", schema), doctype).Scan(&documentType); err != nil {
		// META-0196 (Stage 25.5): "DocType not registered" - unlike the
		// document-lookup-by-id sites elsewhere in this file (a real
		// GLOBAL-0004 "record not found"), this query is keyed purely on
		// the doctype name itself, so ErrNoRows here specifically means
		// the doctype has no doctype_meta row at all.
		writeAPIError(w, r, "META-0196", "")
		return
	}
	if documentType != "Master" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Only master documents can be reactivated")
		return
	}
	// 132.10 (i): a deleted record no longer counts toward "only one Active
	// per scope", so another may have taken its place - re-run the save's
	// master rules before bringing it back.
	var raw []byte
	var status string
	if err := db.DB.QueryRow(fmt.Sprintf("SELECT data, COALESCE(status, '') FROM %s.documents WHERE id = $1 AND doctype = $2 AND deleted_at IS NOT NULL", schema), id, doctype).Scan(&raw, &status); err == nil {
		payload := map[string]interface{}{}
		if json.Unmarshal(raw, &payload) == nil {
			if _, ok := payload["status"]; !ok && status != "" {
				payload["status"] = status
			}
			if err := engines.ValidateMasterDataRules(tenantID, id, doctype, payload); err != nil {
				if verr, ok := err.(*engines.ValidationError); ok && verr.Code != "" {
					writeAPIErrorDetail(w, r, verr.Code, verr.SubFor, verr.Message)
				} else {
					writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
				}
				return
			}
		}
	}
	// updated_by names who brought it back in the record's audit row (406.3).
	result, err := db.DB.Exec(fmt.Sprintf("UPDATE %s.documents SET deleted_at = NULL, updated_at = CURRENT_TIMESTAMP, updated_by = $3 WHERE id = $1 AND doctype = $2 AND deleted_at IS NOT NULL", schema), id, doctype, r.Header.Get("Resolved-User-ID"))
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	count, _ := result.RowsAffected()
	if count == 0 {
		writeAPIError(w, r, "GLOBAL-0004", "")
		return
	}
	// The record's RESTORE_ audit row is written by the update itself (406.2).
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "reactivated"})
}

func handleGetDocTypeMeta(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	role := r.Header.Get("Resolved-Role")
	doctype := r.PathValue("doctype")

	fields, err := engines.GetDocTypeMeta(tenantID, doctype)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	fields, err = engines.FilterFieldMetaForRole(tenantID, role, doctype, fields)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	// A save may not claim Approved/Rejected on an approval-gated doctype, nor
	// a status only the document's own action sets (the GLOBAL-0019 guards in
	// handleGenericDoc), so the form must not offer them.
	gated, errGate := engines.IsApprovalGated(tenantID, doctype)
	gated = errGate == nil && gated
	if gated || len(actionOnlyStatuses[doctype]) > 0 {
		for i := range fields {
			if fields[i].Fieldname == "status" {
				var hidden []string
				if gated {
					hidden = append(hidden, approvalOnlyStatuses...)
				}
				fields[i].ApprovalOnly = append(hidden, actionOnlyStatuses[doctype]...)
			}
		}
	}
	engines.OfferRoleChoices(tenantID, doctype, fields)      // Stage 148.47
	engines.OfferFieldSuggestions(tenantID, doctype, fields) // 350.1, 350.2: boxes that name a record suggest its list
	_ = json.NewEncoder(w).Encode(fields)
}

// approvalOnlyStatuses are reached only through SubmitForApproval/
// DecideApproval on an approval-gated doctype, never by a plain save - the
// same list the bulk edit and the import are held to (Stage 49.3.5).
var approvalOnlyStatuses = engines.ApprovalDecidedStatuses

// createSetsByKey (57.26 j) are the record types whose id is what the record
// is about - a product's attribute value (item::attribute), its content in
// one language (item::language) - so the PIM screens set one by creating it
// again. Every other create refuses a live record's id with 409.
var createSetsByKey = map[string]bool{"ProductAttributeValue": true, "ProductContent": true}

// recordIsOfType reports whether id is a record of doctype, live or deleted.
func recordIsOfType(schema, id, doctype string) bool {
	var existing string
	err := db.DB.QueryRow(fmt.Sprintf(`SELECT doctype FROM %s.documents WHERE id = $1`, schema), id).Scan(&existing)
	return err == nil && existing == doctype
}

// actionOnlyStatuses (Stage 132.17) are set only by the document's own action
// endpoint - the one that moves the stock or money the status stands for -
// never by a plain save.
var actionOnlyStatuses = map[string][]string{
	"TransferOrder":    {"Packed", "Dispatched", "Partially Received", "Received", "Returned"}, // /transfer/pack, dispatch, receive, return
	"ExpenseClaim":     {"Verified", "Paid"},                                                   // /expenses/verify, pay
	"StaffAdvance":     {"Paid", "Settled"},                                                    // /expenses/advance/pay (170.30)
	"ProjectMilestone": {"Completed", "Invoiced"},                                              // /projects/milestone/complete (170.32)
	"VendorInvoice":    {"Matched", "MismatchHold", "Paid"},                                    // /procurement/vendor-invoice/match, pay
	"ProductionOrder":  {"Material Issued", "In Process", "Completed"},                         // /manufacturing/issue-material, confirm-operation, complete
	"PriceListVersion": {"Superseded"},                                                         // set when a newer version is approved (135.12)
	// Stage 47.16.4: a till bill is Paid only by checkout, which takes the
	// stock, posts the sale and issues the bill number; a save as Paid made
	// a bill in the sales and GST figures with none of them.
	"POSCart": {"Paid"}, // /checkout
	// Stage 148.23: only the voucher's Reverse action reverses it.
	"SetOffVoucher": {"Reversed"}, // /finance/set-off/{id}/reverse
	// Stage 168: only Activate / Close and Accept set these.
	"PurchaseContract":  {"Active", "Closed"}, // /procurement/contract/{id}/activate, close
	"ServiceEntrySheet": {"Accepted"},         // /procurement/service-entry/{id}/accept
	// Ask 170.5: a lease is Active only once its opening entry is booked.
	"Lease": {"Active", "Closed"}, // /assets/leases/{id}/activate; Closed by the lease worker
	// 57.26(a): a ticket saved as Closed skipped its contract's visit count,
	// a maintenance order saved as Completed skipped its parts and cost, a
	// challan saved as Dispatched or Returned skipped its stock, and a rebate
	// saved as Settled had no debit note.
	"ServiceTicket":     {"Assigned", "InProgress", "Resolved", "Closed", "Cancelled"}, // /service/ticket/{id}/assign, start, resolve, close, cancel
	"MaintenanceOrder":  {"InProgress", "Completed"},                                   // /quality/maintenance-order/{id}/start, complete
	"DeliveryChallan":   {"Dispatched", "Partly Returned", "Returned", "Closed"},       // /inventory/challans/{id}/dispatch, return
	"VendorRebateClaim": {"Settled"},                                                   // /procurement/vendor-rebates/{id}/settle
}

func isActionOnlyStatus(doctype, s string) bool {
	for _, a := range actionOnlyStatuses[doctype] {
		if s == a {
			return true
		}
	}
	return false
}

// postedDocumentStatuses (Stage 74.1.5) are the statuses after which a
// transactional document has moved stock or money: the generic API refuses to
// delete it (a reversal is a linked reversing document).
var postedDocumentStatuses = map[string]bool{
	"Approved": true, "Posted": true, "Paid": true, "Partially Paid": true, "Received": true, "Partially Received": true,
	"Dispatched": true, "In Transit": true, "Completed": true, "Closed": true, "Reversed": true, "Delivered": true, "Shipped": true,
	// Stage 130.16 (74.5.3): the new documents' issued states - never deleted.
	"Issued": true, "Partly Returned": true, "Returned": true, "Partly Received": true, "Sent": true, "Challan Pending": true, "Used": true, "Accepted": true, "Active": true,
}

func isApprovalOnlyStatus(s string) bool {
	for _, a := range approvalOnlyStatuses {
		if s == a {
			return true
		}
	}
	return false
}

func handleGetDocTypes(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")

	list, err := engines.GetDocTypes(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	entitlements, err := engines.ListModuleEntitlements(tenantID)
	if err != nil {
		writeEngineError(w, r, err, http.StatusServiceUnavailable)
		return
	}
	enabled := map[string]bool{}
	for _, module := range entitlements {
		enabled[module.ModuleKey] = module.Enabled
	}
	visible := []map[string]interface{}{}
	for _, meta := range list {
		key, _ := meta["module_key"].(string)
		if enabled[key] {
			visible = append(visible, meta)
		}
	}
	_ = json.NewEncoder(w).Encode(visible)
}

func handleSaveDocType(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")

	var req struct {
		Name         string `json:"name"`
		Module       string `json:"module"`
		DocumentType string `json:"document_type"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid payload")
		return
	}

	err := engines.SaveDocType(tenantID, req.Name, req.Module, req.DocumentType)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "saved"})
}

func handleSaveFieldDefinition(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	doctype := r.PathValue("doctype")

	var req engines.FieldMeta
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid payload")
		return
	}

	err := engines.SaveFieldDefinition(tenantID, doctype, req)
	if err != nil {
		// META-0197/META-0201 (Stage 25.5): SaveFieldDefinition now rejects
		// an unsupported fieldtype or a fieldname collision as a precise
		// *ValidationError instead of ever reaching the DB - any other
		// failure (a genuine DB error) still falls back to 500 unchanged.
		writeEngineError(w, r, err, http.StatusInternalServerError)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "saved"})
}

// handleUpdateFieldDefinition is the edit half of the field-definition pair.
// Same error posture as handleSaveFieldDefinition: a *ValidationError
// (unsupported fieldtype, fieldname collision, unknown id) surfaces with its
// catalog code, anything else is a genuine 500.
func handleUpdateFieldDefinition(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	doctype := r.PathValue("doctype")
	id := r.PathValue("id")

	var req engines.FieldMeta
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid payload")
		return
	}

	if err := engines.UpdateFieldDefinition(tenantID, doctype, id, req); err != nil {
		writeEngineError(w, r, err, http.StatusInternalServerError)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "updated"})
}

func handleDeleteFieldDefinition(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	doctype := r.PathValue("doctype")
	id := r.PathValue("id")

	err := engines.DeleteFieldDefinition(tenantID, doctype, id)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "deleted"})
}

func handleGetIndustries(w http.ResponseWriter, r *http.Request) {
	list := []map[string]string{
		{"code": "JEWELRY", "name": "Jewelry Industry"},
		{"code": "FOOD_BEV", "name": "Food and Beverage Industry"},
		{"code": "AUTO", "name": "Automobile Industry"},
		{"code": "CLOTHING", "name": "Clothing & Apparel Industry"},
		{"code": "PHARMA", "name": "Pharmaceuticals & Biotechnology"},
		{"code": "METAL", "name": "Metal & Steel Fabrication"},
		{"code": "CONSTRUCTION", "name": "Construction & Contracting"},
		{"code": "MEDICAL", "name": "Medical Devices"},
		{"code": "SEMICONDUCTOR", "name": "Semiconductors"},
		{"code": "AGRICULTURE", "name": "Agriculture & Perishable Goods"},
	}
	// Stage 82: what each industry covers, from the attribute library, so the
	// Configuration screen can say it next to the name.
	for _, ind := range engines.LibraryIndustries() {
		for _, entry := range list {
			if engines.LibraryIndustryForProfile(entry["code"]) == ind.Code {
				entry["focus"] = ind.Focus
			}
		}
	}
	_ = json.NewEncoder(w).Encode(list)
}

func handleSwitchIndustry(w http.ResponseWriter, r *http.Request) {
	if !requireAdminCapability(w, r, "admin.industry") { // 132.15: Setup Operator too
		return
	}
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	userID := r.Header.Get("Resolved-User-ID")

	var req struct {
		IndustryCode   string `json:"industry_code"`
		Override       bool   `json:"override"`
		OverrideReason string `json:"override_reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid request body")
		return
	}
	if !validIndustryCodes[strings.ToUpper(req.IndustryCode)] {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Unknown industry_code")
		return
	}

	// Stage 51.3: once an industry profile has been set for this tenant it is
	// locked, even for a Super Admin who already had to pass requireHRAdmin
	// above just to reach this handler at all - changing it again needs the
	// explicit override flag plus a logged reason, not just having the role.
	lock, err := engines.GetIndustryLock(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	if lock.Locked {
		if !req.Override {
			writeAPIErrorGeneric(w, r, http.StatusConflict, fmt.Sprintf(
				"Industry profile is already set to %s (by %s on %s) and is locked. Use the override action with a reason to change it.",
				lock.IndustryCode, lock.SetBy, lock.SetAt.Format("2006-01-02")))
			return
		}
		if strings.TrimSpace(req.OverrideReason) == "" {
			writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "A reason is required to override the industry profile lock")
			return
		}
	}

	profilePath := fmt.Sprintf("./public/profiles/%s.json", strings.ToLower(req.IndustryCode))
	if err := engines.SwitchIndustryProfile(tenantID, profilePath, userID, lock.Locked && req.Override, req.OverrideReason); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, fmt.Sprintf("Failed to switch industry: %v", err))
		return
	}

	_ = json.NewEncoder(w).Encode(map[string]string{"status": "success", "message": "Industry configuration profile reloaded successfully"})
}

// handleGetIndustryLock (Stage 51.3) lets the UI show the current lock state
// - who set it, when, and whether an override would be needed - before the
// user attempts a switch that handleSwitchIndustry would just reject.
func handleGetIndustryLock(w http.ResponseWriter, r *http.Request) {
	if !requireAdminCapability(w, r, "admin.industry") { // 132.15: Setup Operator too
		return
	}
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	lock, err := engines.GetIndustryLock(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(lock)
}
