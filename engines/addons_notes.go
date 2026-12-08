package engines

// 370.20: an add-on's note on a record. The first add-on built on it is a
// packaging inspection on a goods receipt: posting the GRN raises
// procurement.GRN.updated, the add-on inspects the receipt, and it writes its
// answer back with its own key (PUT /api/public/v1/addon-notes/{doctype}/{id}).
// The GRN screen shows the note under the add-on's placement title.
//
// The note is the add-on's own record, never a change to the GRN. Writing it
// needs an active add-on with a placement on the document type, and a read of
// the record by the key (the server's handler checks that as the key's owner),
// not a right to change the record. One note per add-on per record: a replayed
// event writes the same note again, never a second one. Receiving never waits
// on the add-on: the event goes out through the outbox and the webhook queue
// after the posting has committed.

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
	"wholeops_erp/db"
)

// AddonNoteStatuses is what a note may say.
var AddonNoteStatuses = []string{"Pending", "Passed", "Failed"}

const (
	addonNoteSummaryMax = 200
	addonNoteURLMax     = 500
	addonNoteIDMax      = 64
)

// AddonNoteInput is the body an add-on sends.
type AddonNoteInput struct {
	Status  string `json:"status"`
	Summary string `json:"summary"`
	URL     string `json:"url"`
	EventID string `json:"event_id"`
}

// AddonNote is one add-on's panel on a record: the placement and, once the
// add-on has written it, the note.
type AddonNote struct {
	AddonID     string     `json:"addon_id"`
	AddonName   string     `json:"addon_name"`
	AddonStatus string     `json:"addon_status"`
	Title       string     `json:"title"`
	Status      string     `json:"status,omitempty"`
	Summary     string     `json:"summary,omitempty"`
	URL         string     `json:"url,omitempty"`
	EventID     string     `json:"event_id,omitempty"`
	UpdatedAt   *time.Time `json:"updated_at,omitempty"`
}

// AddonNoteRecord is one note as the add-on's export carries it.
type AddonNoteRecord struct {
	Doctype   string    `json:"doctype"`
	RecordID  string    `json:"record_id"`
	Status    string    `json:"status"`
	Summary   string    `json:"summary"`
	URL       string    `json:"url,omitempty"`
	EventID   string    `json:"event_id,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

func addonPlacementTitle(m *AddonManifest, doctype string) string {
	if m == nil {
		return ""
	}
	for _, p := range m.Placements {
		if p.Doctype == doctype {
			return p.Title
		}
	}
	return ""
}

func cleanAddonNote(doctype, recordID string, in AddonNoteInput) (AddonNoteInput, error) {
	in.Status = strings.TrimSpace(in.Status)
	in.Summary = strings.TrimSpace(in.Summary)
	in.URL = strings.TrimSpace(in.URL)
	in.EventID = strings.TrimSpace(in.EventID)
	bad := func(msg string) (AddonNoteInput, error) { return in, addonErr(APIKeyAddonNoteInvalid, msg) }
	known := false
	for _, s := range AddonNoteStatuses {
		known = known || in.Status == s
	}
	switch {
	case !known:
		return bad("status must be Pending, Passed or Failed")
	case utf8.RuneCountInString(in.Summary) > addonNoteSummaryMax:
		return bad(fmt.Sprintf("summary is longer than %d characters", addonNoteSummaryMax))
	case len(in.EventID) > addonNoteIDMax, len(recordID) > addonNoteIDMax, len(doctype) > addonNoteIDMax, recordID == "", doctype == "":
		return bad("the document type, the record id and event_id are at most 64 characters")
	}
	if in.URL != "" {
		u, err := url.Parse(in.URL)
		if err != nil || u.Scheme != "https" || u.Host == "" || len(in.URL) > addonNoteURLMax {
			return bad(fmt.Sprintf("url must be an https address of at most %d characters", addonNoteURLMax))
		}
	}
	return in, nil
}

// WriteAddonNote saves the note that the add-on behind credentialID writes on
// a record, replacing its earlier note there. The caller has already checked
// that the key may read the record. A paused add-on's key is refused before
// this (CheckAPIKeyCall), a revoked one's cannot sign in.
func WriteAddonNote(tenantID, credentialID, doctype, recordID string, in AddonNoteInput) (*AddonNote, error) {
	in, err := cleanAddonNote(doctype, recordID, in)
	if err != nil {
		return nil, err
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	var id, name string
	var raw []byte
	err = db.DB.QueryRow(fmt.Sprintf(`SELECT id, name, manifest FROM %s.addons WHERE credential_id = $1 AND status = $2`, schema),
		credentialID, AddonActive).Scan(&id, &name, &raw)
	if err == sql.ErrNoRows || isUndefinedTable(err) {
		return nil, addonErr(APIKeyAddonNotPlaced, "this key is not an active add-on's")
	}
	if err != nil {
		return nil, err
	}
	var m AddonManifest
	_ = json.Unmarshal(raw, &m)
	title := addonPlacementTitle(&m, doctype)
	if title == "" {
		return nil, addonErr(APIKeyAddonNotPlaced, "the add-on has no placement on "+doctype)
	}
	var updated time.Time
	err = db.DB.QueryRow(fmt.Sprintf(`INSERT INTO %s.addon_notes (addon_id, doctype, record_id, status, summary, url, event_id, credential_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (addon_id, doctype, record_id) DO UPDATE SET status = EXCLUDED.status, summary = EXCLUDED.summary,
			url = EXCLUDED.url, event_id = EXCLUDED.event_id, credential_id = EXCLUDED.credential_id, updated_at = CURRENT_TIMESTAMP
		RETURNING updated_at`, schema), id, doctype, recordID, in.Status, in.Summary, in.URL, in.EventID, credentialID).Scan(&updated)
	if err != nil {
		return nil, err
	}
	return &AddonNote{AddonID: id, AddonName: name, AddonStatus: AddonActive, Title: title, Status: in.Status,
		Summary: in.Summary, URL: in.URL, EventID: in.EventID, UpdatedAt: &updated}, nil
}

// ListAddonNotes is every add-on panel on one record: each active or paused
// add-on whose installed version places itself on the document type, with
// its note if it has written one. A revoked add-on and its note are not shown.
func ListAddonNotes(tenantID, doctype, recordID string) ([]AddonNote, error) {
	out := []AddonNote{}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT a.id, a.name, a.status, a.manifest, n.status, n.summary, n.url, n.event_id, n.updated_at
		FROM %s.addons a LEFT JOIN %s.addon_notes n ON n.addon_id = a.id AND n.doctype = $1 AND n.record_id = $2
		WHERE a.status IN ($3, $4) ORDER BY a.name, a.id`, schema, schema), doctype, recordID, AddonActive, AddonPaused)
	if isUndefinedTable(err) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var n AddonNote
		var raw []byte
		var status, summary, link, event sql.NullString
		var at sql.NullTime
		if err := rows.Scan(&n.AddonID, &n.AddonName, &n.AddonStatus, &raw, &status, &summary, &link, &event, &at); err != nil {
			return nil, err
		}
		var m AddonManifest
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		if n.Title = addonPlacementTitle(&m, doctype); n.Title == "" {
			continue
		}
		n.Status, n.Summary, n.URL, n.EventID = status.String, summary.String, link.String, event.String
		if at.Valid {
			t := at.Time
			n.UpdatedAt = &t
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// listAddonNoteRecords is every note one add-on has written, newest first.
func listAddonNoteRecords(tenantID, addonID string) ([]AddonNoteRecord, error) {
	out := []AddonNoteRecord{}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT doctype, record_id, status, summary, url, event_id, updated_at
		FROM %s.addon_notes WHERE addon_id = $1 ORDER BY updated_at DESC, doctype, record_id`, schema), addonID)
	if isUndefinedTable(err) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r AddonNoteRecord
		if err := rows.Scan(&r.Doctype, &r.RecordID, &r.Status, &r.Summary, &r.URL, &r.EventID, &r.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
