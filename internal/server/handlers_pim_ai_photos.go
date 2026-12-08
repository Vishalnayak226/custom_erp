package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"wholeops_erp/engines"
)

// Ask 413: AI product photos on the client's own OpenRouter account. The
// setup (keys, model, instructions) is admin only, as the image drive is;
// making, approving and rejecting photos is for whoever may change the design
// or item, as adding a photo is. The engine is engines/pim_ai_photos.go.

// --- setup (PIM › AI photos, admin) --------------------------------------------

func handleGetAIPhotos(w http.ResponseWriter, r *http.Request) {
	if !requireHRAdmin(w, r, r.Header.Get("Resolved-Role")) {
		return
	}
	v, err := engines.GetAIPhotos(r.Header.Get("Resolved-Tenant-ID"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusInternalServerError)
		return
	}
	_ = json.NewEncoder(w).Encode(v)
}

func decodeAIPhotos(w http.ResponseWriter, r *http.Request) (engines.AIPhotoSettings, bool) {
	var in engines.AIPhotoSettings
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid AI photo settings")
		return in, false
	}
	return in, true
}

func handleSaveAIPhotos(w http.ResponseWriter, r *http.Request) {
	if !requireHRAdmin(w, r, r.Header.Get("Resolved-Role")) {
		return
	}
	in, ok := decodeAIPhotos(w, r)
	if !ok {
		return
	}
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	v, err := engines.SaveAIPhotos(r.Context(), tenantID, in)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	state := "off"
	if v.Enabled {
		state = "on"
	}
	keys := "kept"
	if in.APIKey != "" || in.ManagementKey != "" || in.ClearManagementKey {
		keys = "changed"
	}
	if in.ClearKeys {
		keys = "removed"
	}
	engines.LogAuditEvent(tenantID, r.Header.Get("Resolved-Username"), "AI_PHOTO", "SETTINGS_SAVED",
		fmt.Sprintf("AI photos %s, model %s, size %s, auto on upload %v, keys %s", state, v.Model, v.Resolution, v.AutoOnUpload, keys))
	_ = json.NewEncoder(w).Encode(v)
}

func handleTestAIPhotos(w http.ResponseWriter, r *http.Request) {
	if !requireHRAdmin(w, r, r.Header.Get("Resolved-Role")) {
		return
	}
	in, ok := decodeAIPhotos(w, r)
	if !ok {
		return
	}
	b, err := engines.TestAIPhotos(r.Context(), r.Header.Get("Resolved-Tenant-ID"), in)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(b)
}

func handleAIPhotoModels(w http.ResponseWriter, r *http.Request) {
	if !requireHRAdmin(w, r, r.Header.Get("Resolved-Role")) {
		return
	}
	list, err := engines.AIPhotoModels(r.Context(), r.Header.Get("Resolved-Tenant-ID"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusBadGateway)
		return
	}
	_ = json.NewEncoder(w).Encode(list)
}

// --- PIM: status, runs, drafts ---------------------------------------------------

// handleAIPhotoStatus is what PIM shows: off, only {"enabled": false}, so every
// AI button stays hidden. ?balance=1 adds the portal balance (cached a minute),
// ?refresh=1 reads it again.
func handleAIPhotoStatus(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	q := r.URL.Query()
	if q.Get("refresh") == "1" {
		if _, err := engines.AIPhotoBalanceFor(r.Context(), tenantID, true); err != nil {
			writeEngineError(w, r, err, http.StatusInternalServerError)
			return
		}
	}
	st, err := engines.GetAIPhotoStatus(r.Context(), tenantID, q.Get("balance") == "1" || q.Get("refresh") == "1")
	if err != nil {
		writeEngineError(w, r, err, http.StatusInternalServerError)
		return
	}
	_ = json.NewEncoder(w).Encode(st)
}

func handleAIPhotoUsage(w http.ResponseWriter, r *http.Request) {
	month := strings.TrimSpace(r.URL.Query().Get("month"))
	if month != "" && (len(month) != 7 || month[4] != '-') {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "month is YYYY-MM")
		return
	}
	u, err := engines.AIPhotoUsageFor(r.Header.Get("Resolved-Tenant-ID"), month)
	if err != nil {
		writeEngineError(w, r, err, http.StatusInternalServerError)
		return
	}
	_ = json.NewEncoder(w).Encode(u)
}

// handleStartAIPhotoRun queues photos for one or many designs and items. The
// caller must be able to change every kind of owner in the run.
func handleStartAIPhotoRun(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Owners        []engines.AIPhotoRunOwner `json:"owners"`
		Instructions  []string                  `json:"instructions"`
		SourceMediaID string                    `json:"source_media_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid AI photo run")
		return
	}
	checked := map[string]bool{}
	for i, o := range req.Owners {
		doctype, err := engines.ImageOwnerDoctype(o.Doctype)
		if err != nil {
			writeImageError(w, r, err)
			return
		}
		req.Owners[i].Doctype = doctype
		if !checked[doctype] {
			if !ownerDoctypeAllowed(w, r, doctype, "update") {
				return
			}
			checked[doctype] = true
		}
	}
	jobID, err := engines.StartAIPhotoRun(r.Header.Get("Resolved-Tenant-ID"), r.Header.Get("Resolved-User-ID"), req.Owners, req.Instructions, req.SourceMediaID)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]string{"job_id": jobID})
}

func handleAIPhotoRun(w http.ResponseWriter, r *http.Request) {
	v, err := engines.AIPhotoRun(r.Header.Get("Resolved-Tenant-ID"), r.PathValue("id"))
	if err != nil {
		writeImageError(w, r, err)
		return
	}
	_ = json.NewEncoder(w).Encode(v)
}

// handleListAIPhotoDrafts is the photos waiting for approval - for whoever
// may change designs or items (they approve them).
func handleListAIPhotoDrafts(w http.ResponseWriter, r *http.Request) {
	if !requireAnyImageOwner(w, r) {
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := engines.ListAIPhotoDrafts(r.Header.Get("Resolved-Tenant-ID"), r.URL.Query().Get("code"), limit)
	if err != nil {
		writeEngineError(w, r, err, http.StatusInternalServerError)
		return
	}
	_ = json.NewEncoder(w).Encode(list)
}

// aiDraftAllowed checks the caller's permission on the waiting photo's owner.
func aiDraftAllowed(w http.ResponseWriter, r *http.Request, action string) (string, bool) {
	mediaID := strings.TrimSpace(r.PathValue("id"))
	doctype, _, err := engines.AIPhotoDraftOwner(r.Header.Get("Resolved-Tenant-ID"), mediaID)
	if err != nil {
		writeImageError(w, r, err)
		return "", false
	}
	return mediaID, ownerDoctypeAllowed(w, r, doctype, action)
}

func handleAIPhotoDraftFile(thumb bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		mediaID, ok := aiDraftAllowed(w, r, "read")
		if !ok {
			return
		}
		b, fileType, err := engines.ReadAIPhotoDraft(r.Header.Get("Resolved-Tenant-ID"), mediaID, thumb)
		if err != nil {
			writeMediaReadError(w, r, err)
			return
		}
		w.Header().Set("Content-Type", fileType)
		w.Header().Set("Cache-Control", "private, max-age=300") // a draft can be rejected any minute
		_, _ = w.Write(b)
	}
}

func handleApproveAIPhoto(w http.ResponseWriter, r *http.Request) {
	mediaID, ok := aiDraftAllowed(w, r, "update")
	if !ok {
		return
	}
	img, err := engines.ApproveAIPhoto(r.Header.Get("Resolved-Tenant-ID"), r.Header.Get("Resolved-User-ID"), mediaID)
	if err != nil {
		writeImageError(w, r, err)
		return
	}
	_ = json.NewEncoder(w).Encode(img)
}

func handleRejectAIPhoto(w http.ResponseWriter, r *http.Request) {
	mediaID, ok := aiDraftAllowed(w, r, "update")
	if !ok {
		return
	}
	if err := engines.RejectAIPhoto(r.Header.Get("Resolved-Tenant-ID"), r.Header.Get("Resolved-User-ID"), mediaID); err != nil {
		writeImageError(w, r, err)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}
