package server

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"wholeops_erp/engines"
)

// RFQ/vendor quote comparison, sticker/barcode printing, payroll export, and
// the PIM V2 surface: dashboard, bulk edit, reports, Workbench, completeness
// scoring, media library, and the channel-publish queue.

func handleGetVendorQuotesForRFQ(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	rfqID := r.URL.Query().Get("rfq_id")
	if rfqID == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Query parameter 'rfq_id' is required")
		return
	}
	results, err := engines.GetVendorQuotesForRFQ(tenantID, rfqID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	if results == nil {
		results = []map[string]interface{}{}
	}
	_ = json.NewEncoder(w).Encode(results)
}

func handleSelectWinningQuote(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	var req struct {
		RfqID   string `json:"rfq_id"`
		QuoteID string `json:"quote_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.RfqID == "" || req.QuoteID == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields 'rfq_id' and 'quote_id' are required")
		return
	}
	if err := engines.SelectWinningQuote(tenantID, req.RfqID, req.QuoteID); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "selected"})
}

// stickerSelections resolves a bulk-print request's line selection, shared by
// both print paths (browser-fallback and PrintBridge silent) so they can never disagree
// about what a request selected.
//
// Stage 52.8 added the per-line `lines` shape (SKU + batch + copies) because a
// SKU received on two lots is two lines, which the original `skus` /
// `copies_override` pair cannot tell apart - selecting either row printed both.
// When `lines` is absent the older shape is used unchanged, so existing callers
// (the manual scan flow, any script) behave exactly as before.
func stickerSelections(lines []engines.StickerLineSelection, skus []string, copyOverrides map[string]int) []engines.StickerLineSelection {
	if len(lines) > 0 {
		return lines
	}
	return engines.SKUSelections(skus, copyOverrides)
}

// Sticker / Barcode Printing (Stage 13.15). Printer master creation/listing
// go through the existing generic doc endpoint like Vendor/Customer/RFQ did;
// these two handlers cover the print action and history, which need logic
// the generic endpoint doesn't have.
func handlePrintStickers(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	userID := r.Header.Get("Resolved-User-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	var req struct {
		Skus           []string                       `json:"skus"`
		PrinterCode    string                         `json:"printer_code"`
		ReprintReason  string                         `json:"reprint_reason"`
		Copies         int                            `json:"copies"`
		SourceDoctype  string                         `json:"source_doctype"`
		SourceDocID    string                         `json:"source_doc_id"`
		CopiesOverride map[string]int                 `json:"copies_override"`
		Lines          []engines.StickerLineSelection `json:"lines"`
		// Stage 55.19: the same key on a retry writes the history once.
		RequestKey string `json:"request_key"`
		// Stage 133.3: the labels for an on-screen preview, nothing logged.
		Preview bool `json:"preview"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid request payload")
		return
	}
	if req.PrinterCode == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Field 'printer_code' is required")
		return
	}
	var labels []engines.StickerLabel
	var err error
	if req.SourceDoctype != "" && !stickerSourceReadable(w, r, req.SourceDoctype) {
		return
	}
	if req.SourceDoctype != "" && req.SourceDocID != "" {
		// Stage 52: the browser-print-fallback path for bulk printing from a
		// GRN/Transfer Order - mirrors the silent-print branch in
		// handleAgentPrintPayload so both paths accept the same request shape.
		labels, err = engines.PrintStickersForDocument(tenantID, req.SourceDoctype, req.SourceDocID, req.PrinterCode, userID, req.ReprintReason, stickerSelections(req.Lines, req.Skus, req.CopiesOverride), engines.StickerPrintOptions{RequestKey: req.RequestKey, Preview: req.Preview})
	} else {
		labels, err = engines.PrintStickers(tenantID, req.Skus, req.PrinterCode, userID, req.ReprintReason, req.Copies, engines.StickerPrintOptions{RequestKey: req.RequestKey, Preview: req.Preview})
	}
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	if !req.Preview {
		engines.LogAuditEvent(tenantID, userID, "PRINT_STICKERS", "SUCCESS", fmt.Sprintf("Printed %d sticker(s) on %s", len(labels), req.PrinterCode))
	}
	// 441.1: the answer carries its templates, so the print needs no second read.
	engines.AttachStickerTemplateDesigns(tenantID, labels)
	_ = json.NewEncoder(w).Encode(labels)
}

// handlePreviewStickers (Stage 52) is the read-only precursor to a
// document-driven sticker print: it resolves source_doctype/source_doc_id's
// lines and shows which category/template each will use, writing nothing to
// sticker_print_log, so the review table in the "Print from Transaction"
// panel can be recomputed freely as the user edits copy counts or selection.
func handlePreviewStickers(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	sourceDoctype := r.URL.Query().Get("source_doctype")
	sourceDocID := r.URL.Query().Get("source_doc_id")
	if sourceDoctype == "" || sourceDocID == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Query parameters 'source_doctype' and 'source_doc_id' are required")
		return
	}
	if !stickerSourceReadable(w, r, sourceDoctype) {
		return
	}
	lines, err := engines.PreviewDocumentStickerLines(tenantID, sourceDoctype, sourceDocID)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	if lines == nil {
		lines = []engines.StickerPreviewLine{}
	}
	_ = json.NewEncoder(w).Encode(lines)
}

func handlePrintHistory(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	results, err := engines.GetPrintHistory(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	if results == nil {
		results = []engines.PrintHistoryEntry{}
	}
	_ = json.NewEncoder(w).Encode(results)
}

// handlePayrollExport implements MB 16.3's "Payroll Interface": exports
// approved attendance/leave data for an external payroll system to consume.
func handlePayrollExport(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	from := r.URL.Query().Get("from")
	to := r.URL.Query().Get("to")
	if from == "" || to == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Query parameters 'from' and 'to' are required (YYYY-MM-DD)")
		return
	}
	// 49.3.4: a store-limited role holding hr.payroll gets its stores' staff only.
	stores, cut := engines.ReportStoreCut(tenantID, r.Header.Get("Resolved-Role"), r.Header.Get("Resolved-User-ID"))
	results, err := engines.GetPayrollExportForStores(tenantID, from, to, stores, cut)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	if results == nil {
		results = []engines.PayrollExportEntry{}
	}
	_ = json.NewEncoder(w).Encode(results)
}

// PIM Foundation MVP (Stage 15). Family/Attribute/Content CRUD all use the
// same generic doc endpoint as Vendor/Customer/Employee; these two handlers
// cover the Product Workbench (blueprint section 7/18) and its per-item
// drill-down, which need the completeness-scoring logic the generic
// endpoint doesn't have.
func handlePIMDashboard(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	dashboard, err := engines.GetPIMDashboard(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(dashboard)
}

func handlePIMBulkEdit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	var req struct {
		Doctype string      `json:"doctype"`
		IDs     []string    `json:"ids"`
		GroupID string      `json:"group_id"` // Stage 36.1.3: edit a PIMProductGroup's live membership
		Field   string      `json:"field"`
		Value   interface{} `json:"value"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid payload JSON")
		return
	}
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	role := r.Header.Get("Resolved-Role")
	userID := r.Header.Get("Resolved-User-ID")
	allowed, err := checkPermission(tenantID, role, req.Doctype, "update")
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	if !allowed {
		writeAPIErrorGeneric(w, r, http.StatusForbidden, fmt.Sprintf("You do not have permission to update %s documents.", req.Doctype))
		return
	}
	if strings.TrimSpace(req.GroupID) != "" {
		groupAllowed, err := checkPermission(tenantID, role, "PIMProductGroup", "read")
		if err != nil {
			writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
			return
		}
		if !groupAllowed {
			writeAPIErrorGeneric(w, r, http.StatusForbidden, "You do not have permission to read product groups.")
			return
		}
	}
	targetIDs, err := engines.ResolvePIMBulkTargetIDs(tenantID, req.Doctype, req.GroupID, req.IDs)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	updatedIDs, err := engines.BulkUpdateDocuments(tenantID, req.Doctype, targetIDs, req.Field, req.Value, userID, role)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status": "updated", "updated_count": len(updatedIDs), "ids": updatedIDs,
	})
}

func handlePIMReport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	rows, err := engines.ListPIMReport(r.Header.Get("Resolved-Tenant-ID"), r.PathValue("name"))
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(rows)
}

func handlePIMWorkbench(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	family := r.URL.Query().Get("family")
	results, err := engines.ListWorkbenchSKUs(tenantID, family, engines.ParseSKUPaste(r.URL.Query().Get("skus")))
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	if results == nil {
		results = []engines.WorkbenchEntry{}
	}
	_ = json.NewEncoder(w).Encode(results)
}

// handlePIMContentAssist (Stage 26.4.11) returns a suggested content draft for
// one item. GET, not POST, and deliberately so: the call is idempotent and
// creates no ProductContent - the only write it causes is the ContentAssistLog
// audit row. Whoever accepts the draft saves it themselves as an ordinary
// Draft, which still passes the existing approval gate before publishing.
func handlePIMContentAssist(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	itemCode := r.PathValue("itemCode")
	language := r.URL.Query().Get("language")
	shape := r.URL.Query().Get("shape")
	userID := r.Header.Get("Resolved-User-ID")
	sug, err := engines.GenerateContentSuggestion(tenantID, itemCode, language, shape, userID)
	if err != nil {
		writeEngineError(w, r, err, http.StatusInternalServerError)
		return
	}
	_ = json.NewEncoder(w).Encode(sug)
}

func handlePIMCompleteness(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	itemCode := r.PathValue("itemCode")
	locale := r.URL.Query().Get("locale")
	channelID := r.URL.Query().Get("channel")
	result, err := engines.CalculateCompleteness(tenantID, itemCode, locale, channelID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	if channelID != "" {
		readiness, err := engines.CheckPublishReadiness(tenantID, itemCode, channelID)
		if err != nil {
			writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
			return
		}
		_ = json.NewEncoder(w).Encode(struct {
			*engines.CompletenessResult
			PublishReadiness *engines.PublishReadiness `json:"publish_readiness"`
		}{result, readiness})
		return
	}
	_ = json.NewEncoder(w).Encode(result)
}

// handlePIMMediaUpload (Stage 15.2). Media files are larger than the global
// 2MB body cap. The route's 10MB allowance lives in the shared request
// envelope's route table (request_envelope.go, Stage 49.4.4): a nested
// MaxBytesReader here can only lower the envelope's cap, never raise it, so
// before 49.4.4 this route was silently held to 2MB.
func handlePIMMediaUpload(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	userID := r.Header.Get("Resolved-User-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 10<<20)
	if err := r.ParseMultipartForm(10 << 20); err != nil {
		writeAPIError(w, r, "GLOBAL-0007", "")
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "File is mandatory under multipart FormFile 'file'")
		return
	}
	defer file.Close()

	fileBytes, err := io.ReadAll(file)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Failed to read uploaded file")
		return
	}

	itemCode := r.FormValue("item")
	mediaRole := r.FormValue("media_role")
	altText := r.FormValue("alt_text")
	expiryDate := r.FormValue("expiry_date")

	asset, err := engines.SaveMediaFile(tenantID, fileBytes, header.Filename, itemCode, mediaRole, userID, altText, expiryDate)
	if err != nil {
		if verr, ok := err.(*engines.ValidationError); ok && verr.Code != "" {
			writeAPIErrorDetail(w, r, verr.Code, verr.SubFor, verr.Message)
		} else {
			writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		}
		return
	}
	_ = json.NewEncoder(w).Encode(asset)
}

// handlePIMMediaUpdateMetadata (Stage 26.4.4) corrects alt text/expiry date
// after upload without re-uploading the file.
func handlePIMMediaUpdateMetadata(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	var req struct {
		AltText    string  `json:"alt_text"`
		ExpiryDate string  `json:"expiry_date"`
		Tags       *string `json:"tags"` // omitted entirely -> existing tags left untouched; see engines.UpdateMediaMetadata
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "invalid request body")
		return
	}
	mediaID := r.PathValue("id")
	if err := engines.UpdateMediaMetadata(tenantID, mediaID, req.AltText, req.ExpiryDate, req.Tags); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "updated"})
}

// handlePIMMediaThumbnail (Stage 26.4.4) streams a generated thumbnail
// rendition back - same authenticated-route shape as handlePIMMediaFile,
// 404s if this asset has none (webp/gif/pdf, or a decode failure at
// upload time - see engines.generateThumbnail's scope note).
func handlePIMMediaThumbnail(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	fileBytes, err := engines.ReadMediaThumbnail(tenantID, r.PathValue("id"))
	if err != nil {
		writeMediaReadError(w, r, err)
		return
	}
	writeMediaBytes(w, "image/jpeg", fileBytes)
}

// writeMediaBytes sends an image. A media id carries its file's checksum,
// so what it names never changes and the browser may keep it.
func writeMediaBytes(w http.ResponseWriter, contentType string, b []byte) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	_, _ = w.Write(b)
}

// writeMediaReadError: the client's image drive refusing or unreachable
// (Stage 95, PIM-0951/0952) says so; anything else is a plain 404.
func writeMediaReadError(w http.ResponseWriter, r *http.Request, err error) {
	if verr, ok := err.(*engines.ValidationError); ok && verr.Code != "" {
		writeEngineError(w, r, err, http.StatusBadGateway)
		return
	}
	writeAPIErrorGeneric(w, r, http.StatusNotFound, err.Error())
}

// handlePIMMediaFile streams a stored media file back - authenticated (this
// route sits behind apiMiddleware+moduleGate like every other PIM route),
// not the unauthenticated static file server public/ uses (routes.go's
// http.FileServer(http.Dir("./public"))) - the pragmatic in-house
// equivalent of "private storage + signed URL" (see engines/pim_media.go).
func handlePIMMediaFile(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	fileBytes, fileType, _, err := engines.ReadMediaFile(tenantID, r.PathValue("id"))
	if err != nil {
		writeMediaReadError(w, r, err)
		return
	}
	writeMediaBytes(w, fileType, fileBytes)
}

func handlePIMMediaList(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	itemCode := r.URL.Query().Get("item")
	if itemCode == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "item query parameter is required")
		return
	}
	results, err := engines.ListMediaForItem(tenantID, itemCode)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	if results == nil {
		results = []engines.ProductMediaAsset{}
	}
	_ = json.NewEncoder(w).Encode(results)
}

func handlePIMMediaDeactivate(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	mediaID := r.PathValue("id")
	if err := engines.DeactivateMedia(tenantID, mediaID); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "deactivated"})
}

// handlePIMPublishPreview (Stage 26.4.7) shows what would be sent to a
// channel right now, diffed against the last publish attempt's payload
// snapshot - see engines.PreviewChannelDiff for the scope note on why this
// isn't a live read-back from the platform itself.
func handlePIMPublishPreview(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	itemCode := r.URL.Query().Get("item")
	channelCode := r.URL.Query().Get("channel")
	if itemCode == "" || channelCode == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Query parameters 'item' and 'channel' are required")
		return
	}
	preview, err := engines.PreviewChannelDiff(tenantID, itemCode, channelCode)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	// 402.3: a marketplace that can check a listing (Amazon) is asked to,
	// without listing it; its verdict rides along with the diff.
	check, checkErr := engines.CheckChannelListing(tenantID, itemCode, channelCode)
	_ = json.NewEncoder(w).Encode(struct {
		*engines.ChannelDiffPreview
		ListingCheck      *engines.ListingCheck `json:"listing_check,omitempty"`
		ListingCheckError string                `json:"listing_check_error,omitempty"`
	}{preview, check, checkErr})
}

// handlePIMPublish (Stage 15.2) queues a publish job after a readiness
// check - see engines.QueuePublish/CheckPublishReadiness for the rules and
// the stub-connector caveat (no real channel credentials exist in this
// environment).
func handlePIMPublish(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	userID := r.Header.Get("Resolved-User-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	var req struct {
		ItemCode string `json:"item_code"`
		Channel  string `json:"channel"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "invalid request body")
		return
	}
	jobID, alreadyQueued, err := engines.QueuePublish(tenantID, req.ItemCode, req.Channel, userID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	// Bug fix (found during Stage 16.1 live verification): this used to
	// hardcode "status": "Queued" unconditionally, even when alreadyQueued
	// returns an existing job that's already Published (or Failed) -
	// misleading the caller into thinking a fresh, unprocessed job was
	// created. Look up the job's real current status instead.
	status := "Queued"
	if jobStatus, errStatus := engines.GetPublishJobStatus(tenantID, jobID); errStatus == nil {
		status = jobStatus.Status
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"job_id": jobID, "already_queued": alreadyQueued, "status": status,
	})
}

func handlePIMPublishJobStatus(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	jobID, err := strconv.Atoi(r.PathValue("jobID"))
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "invalid job id")
		return
	}
	status, err := engines.GetPublishJobStatus(tenantID, jobID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusNotFound, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(status)
}

func handlePIMPublishLog(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	itemCode := r.URL.Query().Get("item")
	if itemCode == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "item query parameter is required")
		return
	}
	results, err := engines.ListPublishLogForItem(tenantID, itemCode)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	if results == nil {
		results = []engines.PublishLogEntry{}
	}
	_ = json.NewEncoder(w).Encode(results)
}

// handlePIMTaxonomyHistory (Stage 26.4.3) surfaces the existing audit_logs
// trail (db/migrations/migration.sql section 16) for one taxonomy document - see
// engines.GetTaxonomyHistory for the allowlist/query.
func handlePIMTaxonomyHistory(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	doctype := r.PathValue("doctype")
	id := r.PathValue("id")
	results, err := engines.GetTaxonomyHistory(tenantID, doctype, id)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(results)
}

// handlePIMSearchFeedExport (Stage 26.4.9) genuinely streams the whole-
// catalog search/discovery feed CSV row by row - see
// engines.StreamSearchFeedExportCSV (BLD-046). Headers are written before
// any row, per the normal streaming-response tradeoff: once the first byte
// is flushed the status is committed, so a mid-stream query error can only
// truncate the response and get logged server-side, not turn into a
// different HTTP status - the alternative (buffering the whole catalog
// first so a failure could still become a clean 500) is exactly the
// unbounded-memory behavior this fix removes.
func handlePIMSearchFeedExport(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", attachmentDisposition("pim_search_feed.csv"))
	// BLD-046: a streaming handler cannot use writeEngineError once the first
	// byte is flushed, so the abandoned-request check it would have applied is
	// made here instead. Without it every client that closed the tab mid-
	// download was recorded as PIM_SEARCH_FEED_EXPORT_FAILED - verified live
	// against a 40k-row catalog, where six aborted downloads produced six
	// system-error rows ("context canceled", and the platform's own socket
	// write error) for what is ordinary user behaviour, not a fault.
	if err := engines.StreamSearchFeedExportCSVContext(r.Context(), tenantID, w); err != nil && !isAbandonedRequest(r, err) {
		engines.LogSystemError(tenantID, r.Header.Get("Resolved-Correlation-ID"), "PIM_SEARCH_FEED_EXPORT_FAILED", r.URL.Path, err.Error(), "")
	}
}

// Fixed Asset Management (Stage 13.13b). Asset creation/listing use the
// same generic doc endpoint as Vendor/Customer/RFQ/Printer/Employee; these
// handlers cover the lifecycle actions (capitalise/transfer/dispose) and
// the depreciation-calculated register view, which need logic the generic
// endpoint doesn't have.

// stickerSourceReadable (Stage 127.5): any transaction with item lines is a
// sticker source now, and its preview shows those lines - so a source other
// than a GRN or Transfer Order (which sticker printing has always read) needs
// read permission on its own doctype.
func stickerSourceReadable(w http.ResponseWriter, r *http.Request, doctype string) bool {
	if doctype == "GRN" || doctype == "TransferOrder" {
		return true
	}
	return requireDocPermission(w, r, doctype, "read", "You do not have permission to view this document")
}

// handleStickerSourceDocs (134.1b) is the sticker screen's Document list: a
// role that may print stickers but not read goods receipts (Store Manager,
// Cashier) still finds the GRN to label - number, date, store and status
// only, within the session's store scope, the same as the preview it opens.
func handleStickerSourceDocs(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	doctype := r.URL.Query().Get("source_doctype")
	if doctype != "GRN" && doctype != "TransferOrder" && !engines.DoctypeIsTransaction(tenantID, doctype) {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Pick a module whose documents print stickers")
		return
	}
	if !stickerSourceReadable(w, r, doctype) {
		return
	}
	session := engines.SessionScope{Role: r.Header.Get("Resolved-Role"), UserID: r.Header.Get("Resolved-User-ID"), LocationCode: r.Header.Get("Resolved-Location")}
	session, err := engines.ResolveSessionScope(tenantID, doctype, session)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Failed to resolve the access scope for this session")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	docs, err := engines.SearchStickerSourceDocs(tenantID, doctype, r.URL.Query().Get("q"), limit, session)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Could not list the documents")
		return
	}
	_ = json.NewEncoder(w).Encode(docs)
}
