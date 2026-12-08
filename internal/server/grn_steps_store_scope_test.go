package server

import (
	"encoding/json"
	"net/http"
	"testing"

	"wholeops_erp/db"
	"wholeops_erp/engines"
)

// TestGRNStepsRefuseAnotherStoresReceipt (439.3): Guide `storescope` opened and
// verified another store's goods receipt through its steps by sending the id.
// A Store Manager at HO is now answered 404 GLOBAL-0004 on every step route of
// another store's receipt (the gate every route runs through), as the generic
// record API answers it. Their own store's receipt is not refused for scope,
// and an Admin is not refused at all.
func TestGRNStepsRefuseAnotherStoresReceipt(t *testing.T) {
	db.InitDB(testConnStr())
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/grn-steps/{id}", apiMiddleware(handleGRNStepsGet))
	mux.HandleFunc("GET /api/v1/grn-steps/{id}/charges", apiMiddleware(handleGRNChargeLines))
	mux.HandleFunc("POST /api/v1/grn-steps/{id}/verify", apiMiddleware(handleGRNStepsVerify))
	mux.HandleFunc("POST /api/v1/grn-steps/{id}/price", apiMiddleware(handleGRNStepsPrice))
	mux.HandleFunc("POST /api/v1/grn-steps/{id}/post-all", apiMiddleware(handleGRNStepsPostAll))
	users := seedGeneratedCaseUsers(t)
	manager, admin := users[engines.RoleStoreManager], users[engines.RoleAdmin]
	// The steps' write routes need the GRN update right first; give the role
	// it for this test (as a client's Store Manager doing receipts has it), so
	// the refusal below is the store's, not the right's.
	var hadRow bool
	var hadRead, hadUpdate bool
	if err := db.DB.QueryRow(`SELECT allow_read, allow_update FROM tenant_default.role_permissions WHERE role = $1 AND doctype_name = 'GRN'`,
		engines.RoleStoreManager).Scan(&hadRead, &hadUpdate); err == nil {
		hadRow = true
	}
	if !hadRow {
		if _, err := db.DB.Exec(`INSERT INTO tenant_default.role_permissions (role, doctype_name, allow_read, allow_create, allow_update, allow_delete) VALUES ($1, 'GRN', TRUE, FALSE, TRUE, FALSE)`, engines.RoleStoreManager); err != nil {
			t.Fatalf("grant: %v", err)
		}
		t.Cleanup(func() {
			db.DB.Exec(`DELETE FROM tenant_default.role_permissions WHERE role = $1 AND doctype_name = 'GRN'`, engines.RoleStoreManager)
		})
	} else if !hadRead || !hadUpdate {
		if _, err := db.DB.Exec(`UPDATE tenant_default.role_permissions SET allow_read = TRUE, allow_update = TRUE WHERE role = $1 AND doctype_name = 'GRN'`, engines.RoleStoreManager); err != nil {
			t.Fatalf("grant: %v", err)
		}
		t.Cleanup(func() {
			db.DB.Exec(`UPDATE tenant_default.role_permissions SET allow_read = $2, allow_update = $3 WHERE role = $1 AND doctype_name = 'GRN'`, engines.RoleStoreManager, hadRead, hadUpdate)
		})
	}
	sfx := contractUniqueID()
	ip := mfaTestIP()
	const other = "S4393-ELSEWHERE"
	mine, theirs := "S4393-GRN-HO-"+sfx, "S4393-GRN-X-"+sfx
	stage4934SeedDoc(t, mine, "GRN", "HO", map[string]interface{}{"code": mine})
	stage4934SeedDoc(t, theirs, "GRN", other, map[string]interface{}{"code": theirs})

	call := func(token, method, path string) (int, string, string) {
		var body interface{}
		if method == http.MethodPost {
			body = map[string]interface{}{}
		}
		rec := doRequestFromIP(t, mux.ServeHTTP, method, path, token, body, ip)
		out := map[string]interface{}{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		code, _ := out["code"].(string)
		return rec.Code, code, rec.Body.String()
	}
	routes := []struct{ method, suffix string }{
		{http.MethodGet, ""}, {http.MethodGet, "/charges"},
		{http.MethodPost, "/verify"}, {http.MethodPost, "/price"}, {http.MethodPost, "/post-all"},
	}
	for _, rt := range routes {
		if status, code, body := call(manager, rt.method, "/api/v1/grn-steps/"+theirs+rt.suffix); status != http.StatusNotFound || code != "GLOBAL-0004" {
			t.Errorf("%s /grn-steps/{id}%s on another store's receipt by a Store Manager at HO: %d %s, want 404 GLOBAL-0004", rt.method, rt.suffix, status, body)
		}
	}
	// Their own store's receipt, and an Admin on the other store's, are
	// answered on their merits - never as out of scope.
	if status, code, body := call(manager, http.MethodPost, "/api/v1/grn-steps/"+mine+"/verify"); status == http.StatusNotFound && code == "GLOBAL-0004" {
		t.Errorf("verify on their own store's receipt was refused for scope: %s", body)
	}
	if status, code, body := call(admin, http.MethodPost, "/api/v1/grn-steps/"+theirs+"/verify"); status == http.StatusNotFound && code == "GLOBAL-0004" {
		t.Errorf("verify on another store's receipt by an Admin was refused for scope: %s", body)
	}
}
