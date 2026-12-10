package server

import (
	"encoding/json"
	"io"
	"net/http"

	"wholeops_erp/engines"
)

// 370.18: Settings › Add-ons. Every route is LevelAdmin, capability
// admin.api-credentials (route_capabilities.go): an add-on is a key and a
// webhook, so it sits behind the same gate as the admin key routes. The engine
// (engines/addons.go) holds the rules; these handlers read the request, name
// the actor and write the answer.

// readAddonManifest reads the request body as the manifest itself, so a pasted
// manifest that is not valid JSON still reaches the check and is named there.
func readAddonManifest(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10+1))
	if err != nil {
		writeAPIErrorDetail(w, r, engines.APIKeyAddonManifest, "", "The manifest is larger than 64 KB.")
		return nil, false
	}
	return raw, true
}

// GET /api/v1/addons
func handleListAddons(w http.ResponseWriter, r *http.Request) {
	tenantID, _, _ := apiAccessActor(r)
	rows, err := engines.ListAddons(tenantID)
	if err != nil {
		writeEngineError(w, r, err, http.StatusInternalServerError)
		return
	}
	apiAccessJSON(w, http.StatusOK, rows)
}

// POST /api/v1/addons/check - Test install. Makes nothing.
func handleCheckAddon(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, _ := apiAccessActor(r)
	raw, ok := readAddonManifest(w, r)
	if !ok {
		return
	}
	check, err := engines.CheckAddon(tenantID, actor, raw)
	if err != nil {
		writeEngineError(w, r, err, http.StatusInternalServerError)
		return
	}
	apiAccessJSON(w, http.StatusOK, check)
}

// POST /api/v1/addons - send an install, upgrade or rollback for approval.
func handleRequestAddon(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, _ := apiAccessActor(r)
	raw, ok := readAddonManifest(w, r)
	if !ok {
		return
	}
	reqID, check, err := engines.RequestAddon(tenantID, actor, raw)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	apiAccessJSON(w, http.StatusAccepted, map[string]interface{}{"request_id": reqID, "action": check.Action, "check": check})
}

// GET /api/v1/addons/{id}
func handleGetAddon(w http.ResponseWriter, r *http.Request) {
	tenantID, _, _ := apiAccessActor(r)
	row, err := engines.GetAddon(tenantID, r.PathValue("id"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusNotFound)
		return
	}
	apiAccessJSON(w, http.StatusOK, row)
}

// POST /api/v1/addons/{id}/pause | resume | revoke
func handleAddonState(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenantID, actor, _ := apiAccessActor(r)
		id := r.PathValue("id")
		var err error
		switch action {
		case "pause":
			err = engines.PauseAddon(tenantID, actor.UserID, id)
		case "resume":
			err = engines.ResumeAddon(tenantID, actor.UserID, id)
		default:
			err = engines.RevokeAddon(tenantID, actor.UserID, id)
		}
		if err != nil {
			writeEngineError(w, r, err, http.StatusUnprocessableEntity)
			return
		}
		row, err := engines.GetAddon(tenantID, id)
		if err != nil {
			writeEngineError(w, r, err, http.StatusInternalServerError)
			return
		}
		apiAccessJSON(w, http.StatusOK, row)
	}
}

// POST /api/v1/addons/{id}/rollback - send the version before this one for approval.
func handleRollbackAddon(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, _ := apiAccessActor(r)
	reqID, check, err := engines.RequestAddonRollback(tenantID, actor, r.PathValue("id"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	apiAccessJSON(w, http.StatusAccepted, map[string]interface{}{"request_id": reqID, "action": check.Action, "check": check})
}

// POST /api/v1/addons/{id}/handover - a fresh developer link and the webhook secret.
func handleHandOverAddon(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, _ := apiAccessActor(r)
	out, err := engines.HandOverAddon(tenantID, actor.UserID, r.PathValue("id"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	out.DeveloperLink = publicOrigin(r) + out.DeveloperLink
	apiAccessJSON(w, http.StatusOK, out)
}

// POST /api/v1/addons/{id}/secret - a new webhook signing secret, shown once (370.18).
func handleRenewAddonSecret(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, _ := apiAccessActor(r)
	secret, err := engines.RenewAddonWebhookSecret(tenantID, actor.UserID, r.PathValue("id"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	apiAccessJSON(w, http.StatusOK, map[string]string{"webhook_secret": secret})
}

// GET /api/v1/addons/{id}/export - the add-on's whole record, no secrets.
func handleExportAddon(w http.ResponseWriter, r *http.Request) {
	tenantID, _, _ := apiAccessActor(r)
	out, err := engines.ExportAddon(tenantID, r.PathValue("id"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Disposition", attachmentDisposition("addon-"+safeAddonFileName(r.PathValue("id"))+".json"))
	apiAccessJSON(w, http.StatusOK, out)
}

func safeAddonFileName(id string) string {
	out := make([]rune, 0, len(id))
	for _, c := range id {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '.' || c == '-' {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return "export"
	}
	return string(out)
}

// ---- 370.20: an add-on's note on a record (engines/addons_notes.go) --------

// addonNoteRecordVisible applies the read rule GET /api/v1/doc/{doctype}/{id}
// applies, so a note is exactly as private as its record: a record this
// session cannot read answers "not found". On refusal the answer is written.
func addonNoteRecordVisible(w http.ResponseWriter, r *http.Request, tenantID, doctype, id string) bool {
	rule, ok := newDocumentReadRule(w, r, tenantID, doctype)
	if !ok {
		return false
	}
	parents, err := engines.LoadAttachmentParents(tenantID, doctype, []string{id})
	if err != nil {
		writeEngineError(w, r, err, http.StatusInternalServerError)
		return false
	}
	parent, found := parents[id]
	if !found {
		writeAPIError(w, r, "GLOBAL-0004", "")
		return false
	}
	if !rule.visible(parent.Data) {
		refuseAsNotFound(w, r, tenantID, r.Header.Get("Resolved-User-ID"), "addon-notes", doctype, id)
		return false
	}
	return true
}

// GET /api/v1/addon-notes/{doctype}/{id}: the add-on panels on one record,
// for anyone who may read the record.
func handleListAddonNotes(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	doctype, id := r.PathValue("doctype"), r.PathValue("id")
	if !addonNoteRecordVisible(w, r, tenantID, doctype, id) {
		return
	}
	notes, err := engines.ListAddonNotes(tenantID, doctype, id)
	if err != nil {
		writeEngineError(w, r, err, http.StatusInternalServerError)
		return
	}
	apiAccessJSON(w, http.StatusOK, map[string]interface{}{"notes": notes})
}

// PUT /api/public/v1/addon-notes/{type}/{id}: an add-on writes its note with
// its own key. The path names the type {type}, not {doctype}, so the public
// middleware checks only the key itself (IP, claim, pause, owner); this
// handler then asks for a read of the record, never a change: the note is the
// add-on's own record, not an edit of the GRN. The middleware has already
// required the Idempotency-Key and refused read-only mode.
func handlePublicAddonNote(w http.ResponseWriter, r *http.Request) {
	doctype, id := r.PathValue("type"), r.PathValue("id")
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	w.Header().Set("Content-Type", "application/json")
	call := publicAPICallFrom(r)
	if call == nil || call.Credential == nil {
		writeAPIError(w, r, engines.APIKeyOwnerInactive, "")
		return
	}
	refusal, err := engines.CheckAPIKeyCall(tenantID, call.Credential, call.Access, doctype, "read", clientIP(r))
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusServiceUnavailable, "Unable to verify the API credential - please retry shortly.")
		return
	}
	if refusal != nil {
		writeAPIErrorDetail(w, r, refusal.Code, "", refusal.Detail)
		return
	}
	owner, ok := asKeyOwner(w, r, recordsDocIDPattern)
	if !ok {
		return
	}
	if !addonNoteRecordVisible(w, owner, tenantID, doctype, id) {
		return
	}
	var in engines.AddonNoteInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&in); err != nil {
		writeAPIErrorDetail(w, r, engines.APIKeyAddonNoteInvalid, "", "The body is not a note: send status, summary, url and event_id as JSON.")
		return
	}
	note, err := engines.WriteAddonNote(tenantID, call.Credential.ID, doctype, id, in)
	if err != nil {
		writeEngineError(w, r, err, http.StatusInternalServerError)
		return
	}
	apiAccessJSON(w, http.StatusOK, note)
}
