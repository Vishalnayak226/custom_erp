package server

import (
	"encoding/json"
	"io"
	"net/http"
	"wholeops_erp/engines"
)

// Ask 402.4: a channel that runs on files - its order report in, its stock
// and dispatch sheets out. Reading the layout, importing a report and taking
// the sheets are daily work for anyone who can open the channel; changing
// the layout is for an administrator.

func handleChannelFileProfile(w http.ResponseWriter, r *http.Request) {
	p, saved, err := engines.LoadChannelFileProfile(r.Header.Get("Resolved-Tenant-ID"), r.PathValue("channel"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusNotFound)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"profile": p, "saved": saved, "fields": engines.ChannelFileFields()})
}

func handleChannelFileProfileSave(w http.ResponseWriter, r *http.Request) {
	if !requireHRAdmin(w, r, r.Header.Get("Resolved-Role")) {
		return
	}
	var p engines.ChannelFileProfile
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&p); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid payload JSON")
		return
	}
	saved, err := engines.SaveChannelFileProfile(r.Header.Get("Resolved-Tenant-ID"), r.PathValue("channel"), p, r.Header.Get("Resolved-Username"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": "saved", "profile": saved})
}

// channelUploadedFile is the multipart field "file", up to 20 MB.
func channelUploadedFile(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	if err := r.ParseMultipartForm(20 << 20); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Send the file as multipart field 'file'.")
		return nil, false
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Send the file as multipart field 'file'.")
		return nil, false
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, 20<<20))
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "The file could not be read.")
		return nil, false
	}
	return body, true
}

func handleChannelFileSample(w http.ResponseWriter, r *http.Request) {
	if !requireHRAdmin(w, r, r.Header.Get("Resolved-Role")) {
		return
	}
	body, ok := channelUploadedFile(w, r)
	if !ok {
		return
	}
	g, err := engines.GuessChannelFileProfile(r.Header.Get("Resolved-Tenant-ID"), r.PathValue("channel"), body)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(g)
}

func handleChannelOrderFile(w http.ResponseWriter, r *http.Request) {
	body, ok := channelUploadedFile(w, r)
	if !ok {
		return
	}
	apply := r.URL.Query().Get("apply") == "1"
	res, err := engines.ImportChannelOrderFile(r.Header.Get("Resolved-Tenant-ID"), r.PathValue("channel"), body, apply)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(res)
}

func writeChannelSheet(w http.ResponseWriter, sheet engines.ChannelSheet) {
	w.Header().Set("Content-Type", sheet.ContentType)
	w.Header().Set("Content-Disposition", attachmentDisposition(sheet.FileName))
	_, _ = w.Write(sheet.Body)
}

func handleChannelStockSheet(w http.ResponseWriter, r *http.Request) {
	sheet, err := engines.ChannelStockSheet(r.Header.Get("Resolved-Tenant-ID"), r.PathValue("channel"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	writeChannelSheet(w, sheet)
}

func handleChannelDispatchSheet(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	sheet, err := engines.ChannelDispatchSheet(r.Header.Get("Resolved-Tenant-ID"), r.PathValue("channel"), q.Get("from"), q.Get("to"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	writeChannelSheet(w, sheet)
}
