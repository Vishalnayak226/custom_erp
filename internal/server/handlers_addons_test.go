package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
	"wholeops_erp/db"
	"wholeops_erp/engines"
)

// 370.20: an add-on writes its note on a GRN through the public API with a key
// that may only read receipts, and the GRN screen reads it back. Every refusal
// answers with its own code.
func TestAddonNoteThroughPublicAPI(t *testing.T) {
	f := newAPIAccessFixture(t)
	module, err := engines.ModuleForDoctype("default", "GRN")
	if err != nil || module == "" {
		t.Skip("no module for GRN")
	}
	stamp := time.Now().UnixNano()
	addonID := fmt.Sprintf("test.http-notes-%d", stamp)
	grn := fmt.Sprintf("GRN-H%d", stamp)

	// A View-only key on the receipts module: reading is all a note needs.
	rec := f.do(http.MethodPost, "/api/v1/api-access/keys", f.adminToken, map[string]interface{}{
		"name": "t37020 key", "modules": map[string]string{module: "read"}, "expires": "30d", "deliver": "show",
	}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create key: %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Credential struct {
			ID string `json:"id"`
		} `json:"credential"`
		APIKey string `json:"api_key"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	if created.APIKey == "" {
		t.Fatalf("create answer = %s", rec.Body.String())
	}
	key := created.APIKey
	t.Cleanup(func() {
		db.DB.Exec(`DELETE FROM tenant_default.addon_notes WHERE addon_id = $1`, addonID)
		db.DB.Exec(`DELETE FROM tenant_default.addons WHERE id = $1`, addonID)
		db.DB.Exec(`DELETE FROM tenant_default.documents WHERE id = $1`, grn)
		db.DB.Exec(`DELETE FROM tenant_default.api_credentials WHERE id = $1`, created.Credential.ID)
	})
	if _, err := db.DB.Exec(`INSERT INTO tenant_default.documents (id, doctype, data, status, created_by)
		VALUES ($1, 'GRN', '{"location_code":"HO"}', 'Posted', 'system')`, grn); err != nil {
		t.Fatal(err)
	}
	put := func(doctype, id string, body interface{}, idem string) int {
		t.Helper()
		hdr := map[string]string{}
		if idem != "" {
			hdr["Idempotency-Key"] = idem
		}
		rec = f.do(http.MethodPut, "/api/public/v1/addon-notes/"+doctype+"/"+id, key, body, hdr)
		return rec.Code
	}
	note := map[string]string{"status": "Passed", "summary": "Cartons sealed", "url": "https://partner.example/i/1", "event_id": "EVT-H1"}

	// Not an add-on's key yet: refused, and nothing is written.
	if code := put("GRN", grn, note, fmt.Sprintf("t37020-a-%d", stamp)); code != http.StatusForbidden || apiAccessErrCode(rec) != engines.APIKeyAddonNotPlaced {
		t.Fatalf("a plain key wrote a note: %d %s", code, rec.Body.String())
	}

	manifest, _ := json.Marshal(map[string]interface{}{"manifest_version": 1, "id": addonID, "name": "Packaging check", "version": "1.0.0",
		"publisher": "Test partner", "permissions": map[string]string{module: "read"},
		"placements": []map[string]string{{"doctype": "GRN", "title": "Packaging"}}})
	if _, err := db.DB.Exec(`INSERT INTO tenant_default.addons (id, name, publisher, version, status, manifest, credential_id)
		VALUES ($1, 'Packaging check', 'Test partner', '1.0.0', $2, $3, $4)`, addonID, engines.AddonActive, manifest, created.Credential.ID); err != nil {
		t.Fatal(err)
	}

	idem := fmt.Sprintf("t37020-b-%d", stamp)
	if code := put("GRN", grn, note, idem); code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"Passed"`) {
		t.Fatalf("write the note: %d %s", code, rec.Body.String())
	}
	if code := put("GRN", grn, note, idem); code != http.StatusOK {
		t.Fatalf("the same delivery again: %d %s", code, rec.Body.String())
	}
	var rows int
	db.DB.QueryRow(`SELECT COUNT(*) FROM tenant_default.addon_notes WHERE addon_id = $1`, addonID).Scan(&rows)
	if rows != 1 {
		t.Fatalf("a replay left %d notes, want 1", rows)
	}

	for name, c := range map[string]struct {
		doctype, id string
		body        interface{}
		idem        string
		status      int
		code        string
	}{
		"no idempotency key":   {"GRN", grn, note, "", http.StatusBadRequest, ""},
		"a status not allowed": {"GRN", grn, map[string]string{"status": "OK"}, "c", http.StatusUnprocessableEntity, engines.APIKeyAddonNoteInvalid},
		"not a note":           {"GRN", grn, "text", "d", http.StatusUnprocessableEntity, engines.APIKeyAddonNoteInvalid},
		"an unknown receipt":   {"GRN", grn + "-X", note, "e", http.StatusNotFound, ""},
		"a module not on key":  {f.other, "C-1", note, "f", http.StatusForbidden, engines.APIKeyModuleNotOnKey},
	} {
		idem := c.idem
		if idem != "" {
			idem = fmt.Sprintf("t37020-%s-%d", idem, stamp)
		}
		if code := put(c.doctype, c.id, c.body, idem); code != c.status || (c.code != "" && apiAccessErrCode(rec) != c.code) {
			t.Errorf("%s: %d %s", name, code, rec.Body.String())
		}
	}
	if rec := f.do(http.MethodPut, "/api/public/v1/addon-notes/GRN/"+grn, key, note,
		map[string]string{"Idempotency-Key": fmt.Sprintf("t37020-g-%d", stamp), "X-Tenant-ID": "someone-else"}); rec.Code != http.StatusUnauthorized {
		t.Errorf("wrong tenant: %d %s", rec.Code, rec.Body.String())
	}

	// The GRN screen reads the panel back; the note never changed the GRN.
	rec = f.do(http.MethodGet, "/api/v1/addon-notes/GRN/"+grn, f.adminToken, nil, nil)
	var panel struct {
		Notes []engines.AddonNote `json:"notes"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &panel)
	found := false
	for _, n := range panel.Notes {
		found = found || (n.AddonID == addonID && n.Title == "Packaging" && n.Status == "Passed" && n.Summary == "Cartons sealed")
	}
	if rec.Code != http.StatusOK || !found {
		t.Fatalf("the GRN's panel: %d %s", rec.Code, rec.Body.String())
	}
	var status string
	db.DB.QueryRow(`SELECT status FROM tenant_default.documents WHERE id = $1`, grn).Scan(&status)
	if status != "Posted" {
		t.Fatalf("the note changed the GRN's status to %q", status)
	}
	if rec := f.do(http.MethodGet, "/api/v1/addon-notes/GRN/"+grn+"-X", f.adminToken, nil, nil); rec.Code != http.StatusNotFound {
		t.Errorf("the panel of an unknown receipt: %d %s", rec.Code, rec.Body.String())
	}
}
