package server

// 405.4 Online selling (a row per SKU, a column per channel, the stock
// switch) and 405.5 the OMS Channels dashboard. Reading is for OMS users;
// switching stock on or off is for admins, and every switch is audited.

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"wholeops_erp/engines"
)

// onlineCSVBytesMax bounds a stock switch sheet upload.
const onlineCSVBytesMax = 32 << 20

func onlineFilterFrom(r *http.Request) engines.OnlineFilter {
	q := r.URL.Query()
	return engines.OnlineFilter{Q: q.Get("q"), Channel: q.Get("channel"), Show: q.Get("show")}
}

// handleOnlineSelling is one page of the Online selling list (GET).
func handleOnlineSelling(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	size, _ := strconv.Atoi(r.URL.Query().Get("size"))
	out, err := engines.OnlineSelling(r.Header.Get("Resolved-Tenant-ID"), onlineFilterFrom(r), page, size)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(out)
}

// handleOnlineStockSync turns the stock push on or off for the ticked SKUs,
// or for every SKU the filter picks (POST, admin).
func handleOnlineStockSync(w http.ResponseWriter, r *http.Request) {
	if !requireHRAdmin(w, r, r.Header.Get("Resolved-Role")) {
		return
	}
	var req struct {
		Channel     string               `json:"channel"`
		SKUs        []string             `json:"skus"`
		On          bool                 `json:"on"`
		AllMatching bool                 `json:"all_matching"`
		Filter      engines.OnlineFilter `json:"filter"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, onlineCSVBytesMax)).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Choose the SKUs and on or off")
		return
	}
	tenantID, actor := r.Header.Get("Resolved-Tenant-ID"), r.Header.Get("Resolved-Username")
	var (
		res engines.OnlineSwitchResult
		err error
	)
	if req.AllMatching {
		res, err = engines.SetOnlineStockSyncByFilter(tenantID, req.Filter, req.On, actor)
	} else {
		res, err = engines.SetOnlineStockSync(tenantID, req.Channel, req.SKUs, req.On, actor)
	}
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(res)
}

// handleOnlineStockCSV checks or applies a stock switch sheet: sku, channel,
// stock (POST, admin). The body is the sheet itself; ?dry_run=1 only checks.
func handleOnlineStockCSV(w http.ResponseWriter, r *http.Request) {
	if !requireHRAdmin(w, r, r.Header.Get("Resolved-Role")) {
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, onlineCSVBytesMax))
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusRequestEntityTooLarge, "The sheet is larger than 32 MB. Split it.")
		return
	}
	dry := r.URL.Query().Get("dry_run") == "1"
	res, err := engines.ApplyOnlineStockCSV(r.Header.Get("Resolved-Tenant-ID"), data, dry, r.Header.Get("Resolved-Username"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(res)
}

// handleChannelsDashboard is every active channel's row (GET).
func handleChannelsDashboard(w http.ResponseWriter, r *http.Request) {
	rows, err := engines.ChannelsDashboard(r.Header.Get("Resolved-Tenant-ID"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"channels": rows})
}

// handleChannelStockDrift checks one channel's ERP-vs-platform stock (GET).
func handleChannelStockDrift(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := shopifyCtx(r)
	defer cancel()
	res, err := engines.ChannelStockDrift(ctx, r.Header.Get("Resolved-Tenant-ID"), r.PathValue("channel"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(res)
}
