package engines

// Ask 495.19 (roadmap 482.3): a public API caller gets its committed result
// back after a lost answer, a server restart or a key rotation. The replay
// store is a table, so a completed request replays after a restart; before
// the fix a rotated key (a new credential) missed the old key's record and
// ran the write again, and a request the server stopped under left its key
// "still being processed" for the whole retention window.

import (
	"fmt"
	"testing"
	"wholeops_erp/db"
)

func TestPublicAPIReplaySurvivesRotationAndRestart(t *testing.T) {
	db.InitDB(testConnStr())
	schema, err := db.GetTenantSchema("default")
	if err != nil {
		t.Fatal(err)
	}
	mark := fiUnique()
	newCred := func(name string, rotatedFrom interface{}) string {
		var id string
		if err := db.DB.QueryRow(fmt.Sprintf(`INSERT INTO %s.api_credentials (name, key_prefix, secret_hash, rotated_from, created_by)
			VALUES ($1, $2, $3, $4, 'system') RETURNING id::text`, schema),
			name, "t495"+name+mark, fmt.Sprintf("%064d", 495), rotatedFrom).Scan(&id); err != nil {
			t.Fatalf("credential %s: %v", name, err)
		}
		return id
	}
	oldKey := newCred("old", nil)
	newKey := newCred("new", oldKey)
	t.Cleanup(func() {
		_, _ = db.DB.Exec(fmt.Sprintf(`DELETE FROM %s.api_idempotency_keys WHERE credential_id::text IN ($1, $2)`, schema), oldKey, newKey)
		_, _ = db.DB.Exec(fmt.Sprintf(`DELETE FROM %s.api_credentials WHERE id::text IN ($2, $1)`, schema), oldKey, newKey)
	})
	body := []byte(`{"order":"T495-1"}`)
	path := "/api/public/v1/orders"

	// A write completes under the old key; its answer is lost; the caller
	// rotates and sends it again with the new key: the first answer comes back.
	if r, err := BeginIdempotentRequest("default", oldKey, "T495-K1-"+mark, "POST", path, body); err != nil || r != nil {
		t.Fatalf("first claim: %v %v", r, err)
	}
	if err := CompleteIdempotentRequest("default", oldKey, "T495-K1-"+mark, 201, `{"id":"SO-T495"}`); err != nil {
		t.Fatal(err)
	}
	r, err := BeginIdempotentRequest("default", newKey, "T495-K1-"+mark, "POST", path, body)
	if err != nil || r == nil || r.StatusCode != 201 || r.Body != `{"id":"SO-T495"}` {
		t.Fatalf("retry with the rotated key: %+v %v; want the first 201 answer replayed", r, err)
	}

	// A claim made under the new key is the old key's too.
	if r, err := BeginIdempotentRequest("default", newKey, "T495-K2-"+mark, "POST", path, body); err != nil || r != nil {
		t.Fatalf("claim under the new key: %v %v", r, err)
	}
	if _, err := BeginIdempotentRequest("default", oldKey, "T495-K2-"+mark, "POST", path, body); err != ErrIdempotencyInProgress {
		t.Fatalf("the same request under the old key while it runs: %v, want ErrIdempotencyInProgress", err)
	}

	// The server stops under that request: no answer is ever stored. Once no
	// request could still be running, a retry is told the outcome is unknown,
	// and the write is never run again by itself.
	if _, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.api_idempotency_keys SET created_at = NOW() - INTERVAL '10 minutes' WHERE idempotency_key = $1`, schema), "T495-K2-"+mark); err != nil {
		t.Fatal(err)
	}
	if _, err := BeginIdempotentRequest("default", newKey, "T495-K2-"+mark, "POST", path, body); err != ErrIdempotencyOutcomeUnknown {
		t.Fatalf("retry after the server stopped under the request: %v, want ErrIdempotencyOutcomeUnknown", err)
	}
	var rows int
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s.api_idempotency_keys WHERE idempotency_key = $1`, schema), "T495-K2-"+mark).Scan(&rows)
	if rows != 1 {
		t.Fatalf("%d claims for one key across a rotation, want 1", rows)
	}
}
