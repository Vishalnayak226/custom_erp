package engines

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
	"wholeops_erp/db"
)

// 370.20: the packaging-inspection add-on on a GRN. The GRN shows the
// add-on's panel once it is installed; a replayed event leaves one note; a
// partner that is down never holds up the posting (its event is queued, not
// sent); an upgrade that drops the placement hides the note and refuses a
// write, and the rollback brings it back; a paused add-on's note stays shown;
// a revoked add-on's note is hidden and kept for its export.
func TestAddonNoteReplayOutageUpgradeRollbackRevoke(t *testing.T) {
	db.InitDB(testConnStr())
	stamp := time.Now().UnixNano()
	addonID := fmt.Sprintf("test.notes-%d", stamp)
	cred := fmt.Sprintf("cred-notes-%d", stamp)
	grn := fmt.Sprintf("GRN-T%d", stamp)
	subID := fmt.Sprintf("TEST37020-%d", stamp)
	t.Cleanup(func() {
		db.DB.Exec(`DELETE FROM tenant_default.addon_notes WHERE addon_id = $1`, addonID)
		db.DB.Exec(`DELETE FROM tenant_default.addons WHERE id = $1`, addonID)
		db.DB.Exec(`DELETE FROM tenant_default.documents WHERE id = $1`, subID)
		db.DB.Exec(`DELETE FROM tenant_default.integration_event_outbox WHERE payload->>'id' = $1`, grn)
		forgetSubscriptionProbe("tenant_default")
	})
	setAddon := func(status, version string, placed bool) {
		t.Helper()
		m := map[string]interface{}{"manifest_version": 1, "id": addonID, "name": "Packaging check", "version": version,
			"publisher": "Test partner", "permissions": map[string]string{"procurement": "read"}}
		if placed {
			m["placements"] = []map[string]string{{"doctype": "GRN", "title": "Packaging"}}
		}
		raw, _ := json.Marshal(m)
		if _, err := db.DB.Exec(`INSERT INTO tenant_default.addons (id, name, publisher, version, status, manifest, credential_id)
			VALUES ($1, 'Packaging check', 'Test partner', $2, $3, $4, $5)
			ON CONFLICT (id) DO UPDATE SET version = EXCLUDED.version, status = EXCLUDED.status, manifest = EXCLUDED.manifest`,
			addonID, version, status, raw, cred); err != nil {
			t.Fatal(err)
		}
	}
	panel := func() *AddonNote {
		t.Helper()
		notes, err := ListAddonNotes("default", "GRN", grn)
		if err != nil {
			t.Fatal(err)
		}
		for i := range notes {
			if notes[i].AddonID == addonID {
				return &notes[i]
			}
		}
		return nil
	}
	code := func(err error) string {
		if ve, ok := err.(*ValidationError); ok {
			return ve.Code
		}
		return fmt.Sprint(err)
	}
	write := func(in AddonNoteInput) error {
		_, err := WriteAddonNote("default", cred, "GRN", grn, in)
		return err
	}

	setAddon(AddonActive, "1.0.0", true)
	if p := panel(); p == nil || p.Title != "Packaging" || p.Status != "" || p.UpdatedAt != nil {
		t.Fatalf("installed, no note yet: %+v", p)
	}

	// Partner outage: the posting's event goes to the outbox at once and
	// nothing is sent while the receipt posts, so receiving never waits.
	sub, _ := json.Marshal(map[string]interface{}{"code": subID, "name": subID, "url": "https://127.0.0.1:1/down",
		"secret": "s", "event_pattern": "procurement.GRN.*", "api_credential_id": cred})
	if _, err := db.DB.Exec(`INSERT INTO tenant_default.documents (id, doctype, data, status, created_by)
		VALUES ($1, 'WebhookSubscription', $2, 'Active', 'system')`, subID, sub); err != nil {
		t.Fatal(err)
	}
	forgetSubscriptionProbe("tenant_default")
	started := time.Now()
	if err := PublishDocumentEventNow("default", "GRN", grn, "updated", "Posted"); err != nil {
		t.Fatalf("a GRN posting's event with the partner down: %v", err)
	}
	if took := time.Since(started); took > 3*time.Second {
		t.Fatalf("queuing the event took %v: the posting must not wait on the partner", took)
	}
	var queued int
	db.DB.QueryRow(`SELECT COUNT(*) FROM tenant_default.integration_event_outbox WHERE event_name = 'procurement.GRN.updated'
		AND payload->>'id' = $1 AND payload->>'status' = 'Posted' AND status = 'Pending'`, grn).Scan(&queued)
	if queued != 1 {
		t.Fatalf("the posted receipt's event is queued %d times, want once", queued)
	}

	// The add-on answers; the same delivery again leaves one note.
	first := AddonNoteInput{Status: "Passed", Summary: " Cartons sealed, no damage ", URL: "https://partner.example/inspections/1", EventID: "EVT-1"}
	for i := 0; i < 2; i++ {
		if err := write(first); err != nil {
			t.Fatalf("write %d: %v", i+1, err)
		}
	}
	var rows int
	db.DB.QueryRow(`SELECT COUNT(*) FROM tenant_default.addon_notes WHERE addon_id = $1`, addonID).Scan(&rows)
	if p := panel(); rows != 1 || p == nil || p.Status != "Passed" || p.Summary != "Cartons sealed, no damage" || p.EventID != "EVT-1" || p.UpdatedAt == nil {
		t.Fatalf("after a replay: %d rows, panel %+v", rows, p)
	}
	if err := write(AddonNoteInput{Status: "Failed", Summary: "Two cartons wet", EventID: "EVT-2"}); err != nil {
		t.Fatal(err)
	}
	if p := panel(); p.Status != "Failed" || p.URL != "" || p.EventID != "EVT-2" {
		t.Fatalf("a later note replaces the earlier one: %+v", p)
	}

	// A note that is not valid, or on a type the add-on is not placed on.
	for _, in := range []AddonNoteInput{
		{Status: "OK"},
		{Status: "Passed", Summary: strings.Repeat("x", 201)},
		{Status: "Passed", URL: "http://partner.example/1"},
		{Status: "Passed", URL: "javascript:alert(1)"},
		{Status: "Passed", EventID: strings.Repeat("e", 65)},
	} {
		if err := write(in); code(err) != APIKeyAddonNoteInvalid {
			t.Fatalf("%+v: want %s, got %v", in, APIKeyAddonNoteInvalid, err)
		}
	}
	if _, err := WriteAddonNote("default", cred, "PurchaseOrder", grn, first); code(err) != APIKeyAddonNotPlaced {
		t.Fatalf("a type the add-on is not placed on: %v", err)
	}
	if _, err := WriteAddonNote("default", "not-an-addon-key", "GRN", grn, first); code(err) != APIKeyAddonNotPlaced {
		t.Fatalf("a key that is not an add-on's: %v", err)
	}

	// Upgrade without the placement: the panel goes and a write is refused.
	// Rollback: the panel and its note come back unchanged.
	setAddon(AddonActive, "1.1.0", false)
	if p := panel(); p != nil {
		t.Fatalf("the upgrade dropped the placement but the panel shows: %+v", p)
	}
	if err := write(first); code(err) != APIKeyAddonNotPlaced {
		t.Fatalf("write after the placement was dropped: %v", err)
	}
	setAddon(AddonActive, "1.0.0", true)
	if p := panel(); p == nil || p.Status != "Failed" || p.Summary != "Two cartons wet" {
		t.Fatalf("after the rollback: %+v", p)
	}

	// Paused: the note stays on the GRN and the add-on cannot write.
	setAddon(AddonPaused, "1.0.0", true)
	if p := panel(); p == nil || p.AddonStatus != AddonPaused || p.Status != "Failed" {
		t.Fatalf("paused: %+v", p)
	}
	if err := write(first); code(err) != APIKeyAddonNotPlaced {
		t.Fatalf("a paused add-on wrote: %v", err)
	}

	// Revoked: the note leaves the GRN, stays in the export, and no write goes in.
	setAddon(AddonRevoked, "1.0.0", true)
	if p := panel(); p != nil {
		t.Fatalf("a revoked add-on's panel shows: %+v", p)
	}
	if err := write(first); code(err) != APIKeyAddonNotPlaced {
		t.Fatalf("a revoked add-on wrote: %v", err)
	}
	notes, err := listAddonNoteRecords("default", addonID)
	if err != nil || len(notes) != 1 || notes[0].RecordID != grn || notes[0].Status != "Failed" {
		t.Fatalf("the export's notes: %+v %v", notes, err)
	}
}
