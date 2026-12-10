package server

import (
	"encoding/json"
	"net/http"

	"wholeops_erp/engines"
)

// handleTaskInbox is Stage 73.3.3: GET /api/v1/inbox - the viewer's approvals,
// order-desk queues and catalog tasks in one list. OMS and PIM rows appear only
// when the client has the module and the role may read the source documents,
// the same two checks their own screens apply.
func handleTaskInbox(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	role := r.Header.Get("Resolved-Role")
	scope := engines.TaskInboxScope{
		UserID: r.Header.Get("Resolved-User-ID"), Username: r.Header.Get("Resolved-Username"),
		Role: role, Location: r.Header.Get("Resolved-Location"),
	}
	if engines.RequireModules(tenantID, "oms") == nil {
		scope.OMS, _ = checkPermission(tenantID, role, "SalesOrder", "read")
	}
	if engines.RequireModules(tenantID, "pim") == nil {
		scope.PIM, _ = checkPermission(tenantID, role, "PIMTask", "read")
	}
	// Stage 101.12: the CRM worklist, for anyone who may read customers.
	if engines.RequireModules(tenantID, "crm_loyalty") == nil {
		scope.CRM, _ = checkPermission(tenantID, role, "Customer", "read")
	}
	// Stage 130.16 (R-TX-16): the exception worklist, for whoever may read the
	// documents it points at (sales invoices or delivery challans).
	scope.Exceptions, _ = checkPermission(tenantID, role, "SalesInvoice", "read")
	if !scope.Exceptions {
		scope.Exceptions, _ = checkPermission(tenantID, role, "DeliveryChallan", "read")
	}
	// 370.9: interrupted transactions, for whoever sees the exception list or
	// may read till bills; the rows are then limited to the viewer's stores.
	scope.Recovery = scope.Exceptions
	if !scope.Recovery {
		scope.Recovery, _ = checkPermission(tenantID, role, "POSCart", "read")
	}
	// 170.41: the data-quality queue, for whoever may update the issue rows.
	scope.DataQuality, _ = checkPermission(tenantID, role, "DataQualityIssue", "update")
	// 404.1: a failed channel sync, for the administrators who fix it (the
	// Shopify page's settings and buttons need full access too).
	scope.Channels = engines.HasFullAccess(role)
	// 496.7: the "needs me today" queues, each for whoever may read the
	// documents its row opens.
	scope.Today.GRN, _ = checkPermission(tenantID, role, "GRN", "read")
	if engines.RequireModules(tenantID, "wms") == nil {
		scope.Today.Putaway, _ = checkPermission(tenantID, role, "ASN", "read")
	}
	scope.Today.Planning, _ = checkPermission(tenantID, role, "SupplyProposal", "read")
	scope.Today.PO, _ = checkPermission(tenantID, role, "PurchaseOrder", "read")
	scope.Today.Bank, _ = checkPermission(tenantID, role, "BankStatementLine", "read")
	scope.Today.Till, _ = checkPermission(tenantID, role, "POSSession", "read")
	inbox, err := engines.ListTaskInbox(tenantID, scope)
	if err != nil {
		writeEngineError(w, r, err, http.StatusInternalServerError)
		return
	}
	_ = json.NewEncoder(w).Encode(inbox)
}
