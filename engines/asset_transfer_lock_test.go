package engines

// Ask 495.27 (roadmap 482.2): an asset transfer never undoes a disposal and
// never drops a depreciation figure. Before the fix TransferAsset read the
// asset without a lock and wrote the whole record back as Capitalised, so a
// transfer racing a disposal put the asset back to Capitalised, and one racing
// a depreciation run wrote the old figures over the new.

import (
	"fmt"
	"testing"
	"time"
	"wholeops_erp/db"
)

func TestAssetTransferNeverUndoesDisposal(t *testing.T) {
	e := fiNewEnv(t)
	seed := func(id string) {
		e.doc("Asset", id, "Capitalised", fmt.Sprintf(`{"code":%q,"name":"FI asset","status":"Capitalised","location":"OLD-%s","custodian":"amit","accumulated_depreciation":0}`, id, e.marker))
	}
	field := func(id, key string) string {
		var v string
		_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(data->>'%s', '') FROM %s.documents WHERE doctype = 'Asset' AND id = $1`, key, e.schema), id).Scan(&v)
		return v
	}
	// holdThen locks the asset as a disposal or a depreciation run does, starts
	// a transfer, makes that run's change and commits; it returns the
	// transfer's result.
	holdThen := func(id, change string) error {
		t.Helper()
		tx, err := db.DB.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		var one int
		if err := tx.QueryRow(fmt.Sprintf(`SELECT 1 FROM %s.documents WHERE doctype = 'Asset' AND id = $1 FOR UPDATE`, e.schema), id).Scan(&one); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- TransferAsset("default", id, "NEW-"+e.marker, "ravi", "tester") }()
		select {
		case err := <-done:
			t.Fatalf("the transfer did not wait for the asset's lock: %v", err)
		case <-time.After(300 * time.Millisecond):
		}
		if _, err := tx.Exec(fmt.Sprintf(`UPDATE %s.documents SET %s WHERE doctype = 'Asset' AND id = $1`, e.schema, change), id); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		return <-done
	}

	// A disposal that holds the asset first: the transfer is refused after it.
	a := "AST-A-" + e.marker
	seed(a)
	err := holdThen(a, `status = 'Disposed', data = data || '{"status":"Disposed","accumulated_depreciation":1234}'::jsonb`)
	if ve, ok := err.(*ValidationError); !ok || ve.Code != "ASSET-0270" {
		t.Fatalf("a transfer after a disposal: %v, want ASSET-0270", err)
	}
	if s := e.docStatus("Asset", a); s != "Disposed" || field(a, "status") != "Disposed" {
		t.Fatalf("asset status %q / %q after a racing transfer, want Disposed", s, field(a, "status"))
	}
	if v := field(a, "accumulated_depreciation"); v != "1234" {
		t.Fatalf("accumulated depreciation %q after a racing transfer, want 1234", v)
	}
	if v := field(a, "location"); v != "OLD-"+e.marker {
		t.Fatalf("a disposed asset moved to %q", v)
	}

	// A depreciation run that holds the asset first: the transfer goes through
	// after it and keeps its figure.
	b := "AST-B-" + e.marker
	seed(b)
	if err := holdThen(b, `data = data || '{"accumulated_depreciation":500}'::jsonb`); err != nil {
		t.Fatalf("a transfer after a depreciation run: %v", err)
	}
	if v := field(b, "accumulated_depreciation"); v != "500" {
		t.Fatalf("accumulated depreciation %q after the transfer, want 500", v)
	}
	if loc, who, s := field(b, "location"), field(b, "custodian"), e.docStatus("Asset", b); loc != "NEW-"+e.marker || who != "ravi" || s != "Capitalised" {
		t.Fatalf("after the transfer: location %q, custodian %q, status %q", loc, who, s)
	}
}
