package engines

import (
	"strings"
	"testing"
	"wholeops_erp/db"
)

// Ask 337: manifests and shipping packages number from their own store's
// series (337.2, 337.3), the number being the id; an order that names no
// store numbers from the store picked at the top, not HQ (337.1); a document's
// own store still wins over the top store. Seeded series (the 337.2
// migration) fit 16 characters at a 3-letter store.
func TestOMSShippingDocumentNumbersFromStoreSeries(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID := "default"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	const store, top = "Z37", "Z38"
	cleanup := func() {
		db.DB.Exec("DELETE FROM "+schema+".sequence_counters WHERE store_code IN ($1, $2)", store, top)
		db.DB.Exec("DELETE FROM "+schema+".documents WHERE doctype = 'Location' AND id IN ($1, $2)", store, top)
	}
	cleanup()
	defer cleanup()
	for _, code := range []string{store, top} {
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, 'Location', $2, 'Active', 'admin')",
			code, `{"code":"`+code+`","name":"Ask 337 test store"}`); err != nil {
			t.Fatalf("scratch store %s: %v", code, err)
		}
	}

	for doctype, key := range map[string]string{"Manifest": "MAN", "ShippingPackage": "PK"} {
		s, ok := documentNumberSeriesByDoctype[doctype]
		if !ok || s.SeriesKey != key || s.KeepID || len(s.StoreFields) != 1 || s.StoreFields[0] != "location_code" {
			t.Fatalf("%s: want series %s, number as id, store from location_code; got %+v (registered %v)", doctype, key, s, ok)
		}
	}

	// The document's own store wins over the store picked at the top.
	for doctype, key := range map[string]string{"Manifest": "MAN", "ShippingPackage": "PK"} {
		n := IssueDocumentNumber(tenantID, doctype, "FALLBACK-1", top, store)
		if !strings.HasPrefix(n, key+"/"+store+"/") {
			t.Fatalf("%s at %s with %s at the top: want a %s/%s/ number, got %q", doctype, store, top, key, store, n)
		}
		if len(n) > gstNumberMaxLength && seededSeries(t, schema, key) {
			t.Fatalf("%s: seeded series printed %q, %d characters at a 3-letter store", doctype, n, len(n))
		}
	}

	// An order that names no store takes the store picked at the top.
	so := map[string]interface{}{}
	issueNumberInto(so, tenantID, "SalesOrder", "SO-INTERNAL-337", top, "")
	if code, _ := so["code"].(string); !strings.HasPrefix(code, "SO/"+top+"/") {
		t.Fatalf("order with no store, %s at the top: want SO/%s/, got %q", top, top, code)
	}
}

// seededSeries reports whether the client has the 337.2 migration's series
// (a START_YY row), so a test DB the migration has not reached is not held to
// the seeded length.
func seededSeries(t *testing.T, schema, key string) bool {
	t.Helper()
	var n int
	_ = db.DB.QueryRow("SELECT COUNT(*) FROM "+schema+".prefix_configs WHERE doc_type = $1 AND year_format = 'START_YY'", key).Scan(&n)
	return n > 0
}
