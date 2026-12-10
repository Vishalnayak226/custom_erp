package engines

// Ask 495.1 (roadmap 482.2): a posted stock adjustment is reversed once, however
// many Reverse calls arrive at once. Before the fix each call checked
// reversed_by without a lock and created its own reversal.

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"wholeops_erp/db"
)

func TestAdjustmentReversedOnceWhenReversesRace(t *testing.T) {
	s, id := fiAdjustment(t)
	e := s.env
	// The reversal's own id carries no marker: take its GL rows out before the
	// env purge (cleanups run last-registered first).
	t.Cleanup(func() {
		_, _ = db.DB.Exec(fmt.Sprintf(`DELETE FROM %s.gl_postings WHERE document_id IN (SELECT id FROM %s.documents WHERE doctype = $1 AND data->>'reversal_of' = $2)`, e.schema, e.schema), InventoryAdjustmentDoctype, id)
	})
	if _, err := s.run(); err != nil {
		t.Fatalf("post the adjustment: %v", err)
	}
	if on, _, _ := e.avail(e.sku, e.loc); on != 7 {
		t.Fatalf("after posting: on hand %d, want 7", on)
	}

	const n = 4
	start := make(chan struct{})
	var wg sync.WaitGroup
	ids := make([]string, n)
	statuses := make([]string, n)
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			ids[i], statuses[i], errs[i] = ReverseInventoryAdjustment("default", id, "counted wrong", "fi", "admin")
		}(i)
	}
	close(start)
	wg.Wait()

	made, rev, revStatus := 0, "", ""
	for i, err := range errs {
		var ve *ValidationError
		switch {
		case err == nil:
			made++
			rev, revStatus = ids[i], statuses[i]
		case errors.As(err, &ve) && ve.Code == "INVENT-1313":
		default:
			t.Fatalf("reverse %d: %v", i+1, err)
		}
	}
	if made != 1 {
		t.Fatalf("%d of %d Reverse calls at once made a reversal, want exactly 1 (errors: %v)", made, n, errs)
	}
	if c := e.count("documents", `doctype = $1 AND data->>'reversal_of' = $2`, InventoryAdjustmentDoctype, id); c != 1 {
		t.Fatalf("%d reversal documents for %s, want 1", c, id)
	}
	var by string
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(data->>'reversed_by', '') FROM %s.documents WHERE doctype = $1 AND id = $2`, e.schema), InventoryAdjustmentDoctype, id).Scan(&by)
	if by != rev {
		t.Fatalf("original marked reversed_by %q, want %q", by, rev)
	}
	// A reversal that posted put the 3 back once; one waiting for approval
	// has moved nothing yet.
	want := 7
	if revStatus == "Posted" {
		want = 10
	}
	if on, _, _ := e.avail(e.sku, e.loc); on != want {
		t.Fatalf("on hand after the reversal (%s): %d, want %d", revStatus, on, want)
	}

	// A later retry is refused and moves nothing.
	if _, _, err := ReverseInventoryAdjustment("default", id, "again", "fi", "admin"); err == nil {
		t.Fatal("a second reversal was accepted")
	}
	if c := e.count("documents", `doctype = $1 AND data->>'reversal_of' = $2`, InventoryAdjustmentDoctype, id); c != 1 {
		t.Fatalf("%d reversal documents after a retry, want 1", c)
	}
	if on, _, _ := e.avail(e.sku, e.loc); on != want {
		t.Fatalf("on hand after a refused retry: %d, want %d", on, want)
	}
}
