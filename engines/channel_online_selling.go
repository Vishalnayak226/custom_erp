package engines

// 405.4: the Online selling page - a row per SKU and a column per channel,
// with each SKU's stock switch, store, price, last stock sent and result.
// One switch per channel and SKU: it lives on the SKU mapping (marketplace and
// file channels), on the Shopify link and on any pulled listing (146.4.5), and
// any one of them off keeps the stock back (listingStockOff). Off leaves the
// platform showing the last number it was sent.

import (
	"bytes"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"wholeops_erp/db"

	"github.com/lib/pq"
)

const (
	onlinePageSizeMax = 200
	// onlineCSVRowsMax bounds one stock switch sheet (1 lakh SKUs on 5 channels).
	onlineCSVRowsMax = 500000
	// onlineAuditSKUs is how many SKUs one switch's audit row names.
	onlineAuditSKUs = 200
)

// OnlineChannel is one column of the Online selling page.
type OnlineChannel struct {
	Channel  string `json:"channel"`
	Platform string `json:"platform"`
	Store    string `json:"store"`
	Buffer   int    `json:"buffer"`
	Paused   bool   `json:"paused"`
}

// OnlineCell is one SKU on one channel. A channel the SKU is not on has none.
type OnlineCell struct {
	On         bool    `json:"on"`
	ChannelSKU string  `json:"channel_sku,omitempty"`
	Store      string  `json:"store,omitempty"`
	Price      float64 `json:"price,omitempty"`
	SentQty    *int    `json:"sent_qty,omitempty"`
	SentAt     string  `json:"sent_at,omitempty"`
	Result     string  `json:"result"`
	Error      string  `json:"error,omitempty"`
}

// OnlineRow is one SKU of the Online selling page.
type OnlineRow struct {
	SKU   string                 `json:"sku"`
	Name  string                 `json:"name"`
	Cells map[string]*OnlineCell `json:"cells"`
}

// OnlineFilter picks the page's SKUs. Show is "", "on", "off", "error" or
// "never" (switched on and never sent).
type OnlineFilter struct {
	Q       string `json:"q"`
	Channel string `json:"channel"`
	Show    string `json:"show"`
}

// OnlineSellingPage is one page of the Online selling list.
type OnlineSellingPage struct {
	Channels []OnlineChannel `json:"channels"`
	Rows     []OnlineRow     `json:"rows"`
	Total    int             `json:"total"`
	Page     int             `json:"page"`
	Size     int             `json:"size"`
}

// OnlineSwitchResult says what a stock switch changed.
type OnlineSwitchResult struct {
	SKUs    int `json:"skus"`
	Changed int `json:"changed"`
}

// OnlineCSVResult is a stock switch sheet checked or applied.
type OnlineCSVResult struct {
	Rows    int              `json:"rows"`
	TurnOn  int              `json:"turn_on"`
	TurnOff int              `json:"turn_off"`
	Same    int              `json:"same"`
	Errors  []OnlineCSVError `json:"errors"`
	Applied bool             `json:"applied"`
	Changed int              `json:"changed"`
}

// OnlineCSVError is one sheet line that cannot be applied.
type OnlineCSVError struct {
	Line    int    `json:"line"`
	Message string `json:"message"`
}

func onlineErr(code, msg string) error { return &ValidationError{Code: code, Message: msg} }

// onlineChannels is every active channel, as the page's columns.
func onlineChannels(tenantID string) ([]OnlineChannel, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT id FROM %s.documents WHERE doctype='Channel' AND status='Active' AND deleted_at IS NULL ORDER BY id`, schema))
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	out := make([]OnlineChannel, 0, len(ids))
	for _, id := range ids {
		cfg, cfgErr := LoadChannelRuntimeConfig(tenantID, id)
		if cfgErr != nil {
			continue
		}
		c := OnlineChannel{Channel: id, Platform: cfg.Platform, Store: cfg.LocationCode, Buffer: cfg.InventoryBuffer, Paused: cfg.PauseStockPush}
		if strings.EqualFold(cfg.Platform, "Shopify") {
			if _, s, sErr := LoadShopifyChannel(tenantID, id); sErr == nil {
				c.Store = shopifyStoresLabel(s)
			}
		}
		out = append(out, c)
	}
	return out, nil
}

// shopifyStoresLabel names the stores a Shopify channel's stock comes from.
func shopifyStoresLabel(s ShopifySettings) string {
	var names []string
	for _, store := range s.stockLocations() {
		if store != "" {
			names = append(names, store)
		}
	}
	sort.Strings(names)
	if len(names) > 4 {
		return fmt.Sprintf("%s + %d more", strings.Join(names[:4], ", "), len(names)-4)
	}
	return strings.Join(names, ", ")
}

func tableExists(schema, table string) bool {
	var ok bool
	_ = db.DB.QueryRow(`SELECT to_regclass($1) IS NOT NULL`, schema+"."+table).Scan(&ok)
	return ok
}

// onlineCellsCTE is every (SKU, channel) a channel lists, its switch (off
// when any source is off, as listingStockOff reads it), its last error and
// whether stock was ever sent.
func onlineCellsCTE(schema string) string {
	parts := []string{fmt.Sprintf(`SELECT sku, channel, stock_sync AS on_, COALESCE(last_send_error,'') AS err, last_sent_at IS NOT NULL AS sent FROM %s.channel_product_mapping`, schema)}
	if tableExists(schema, "shopify_links") {
		parts = append(parts, fmt.Sprintf(`SELECT sku, channel, stock_sync, '', last_stock <> '{}'::jsonb FROM %s.shopify_links`, schema))
	}
	if tableExists(schema, "channel_listings") {
		parts = append(parts, fmt.Sprintf(`SELECT sku, channel, stock_sync, '', FALSE FROM %s.channel_listings WHERE sku <> ''`, schema))
	}
	return `WITH cells AS (` + strings.Join(parts, " UNION ALL ") + `),
	per AS (SELECT sku, channel, bool_and(on_) AS on_, max(err) AS err, bool_or(sent) AS sent FROM cells GROUP BY sku, channel)`
}

func onlineShowClause(show string) (string, error) {
	switch show {
	case "":
		return "TRUE", nil
	case "on":
		return "bool_or(p.on_)", nil
	case "off":
		return "bool_or(NOT p.on_)", nil
	case "error":
		return "bool_or(p.on_ AND p.err <> '')", nil
	case "never":
		return "bool_or(p.on_ AND NOT p.sent)", nil
	}
	return "", onlineErr("INTEGR-4810", "Show is all, on, off, with error or never sent.")
}

// onlineMatchingSKUs is the SKUs the filter picks, in SKU order; limit 0 is
// all of them. total is how many match.
func onlineMatchingSKUs(tenantID string, channels []OnlineChannel, f OnlineFilter, limit, offset int) (skus []string, total int, err error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, 0, err
	}
	show, err := onlineShowClause(f.Show)
	if err != nil {
		return nil, 0, err
	}
	names := make([]string, 0, len(channels))
	for _, c := range channels {
		names = append(names, c.Channel)
	}
	q := strings.TrimSpace(f.Q)
	if q != "" {
		q = "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(q) + "%"
	}
	query := onlineCellsCTE(schema) + fmt.Sprintf(`
	SELECT p.sku, COUNT(*) OVER() FROM per p
	 WHERE p.channel = ANY($1) AND ($2 = '' OR p.channel = $2)
	   AND ($3 = '' OR p.sku ILIKE $3 OR EXISTS (SELECT 1 FROM %s.documents i WHERE i.doctype = 'Item' AND i.id = p.sku AND i.deleted_at IS NULL AND i.data->>'name' ILIKE $3))
	 GROUP BY p.sku HAVING %s
	 ORDER BY p.sku`, schema, show)
	args := []interface{}{pq.Array(names), f.Channel, q}
	if limit > 0 {
		query += ` LIMIT $4 OFFSET $5`
		args = append(args, limit, offset)
	}
	rows, err := db.DB.Query(query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var s string
		if err := rows.Scan(&s, &total); err != nil {
			return nil, 0, err
		}
		skus = append(skus, s)
	}
	return skus, total, rows.Err()
}

// OnlineSelling is one page of the Online selling list.
func OnlineSelling(tenantID string, f OnlineFilter, page, size int) (OnlineSellingPage, error) {
	if size <= 0 || size > onlinePageSizeMax {
		size = 50
	}
	if page < 1 {
		page = 1
	}
	out := OnlineSellingPage{Page: page, Size: size, Rows: []OnlineRow{}}
	channels, err := onlineChannels(tenantID)
	if err != nil {
		return out, err
	}
	out.Channels = channels
	if f.Channel != "" && !onlineHasChannel(channels, f.Channel) {
		return out, onlineErr("INTEGR-4811", fmt.Sprintf("Channel %s is not an active channel.", f.Channel))
	}
	skus, total, err := onlineMatchingSKUs(tenantID, channels, f, size, (page-1)*size)
	if err != nil {
		return out, err
	}
	out.Total = total
	if len(skus) == 0 {
		return out, nil
	}
	rows, err := onlineCellsFor(tenantID, channels, skus)
	if err != nil {
		return out, err
	}
	out.Rows = rows
	return out, nil
}

func onlineHasChannel(channels []OnlineChannel, ch string) bool {
	for _, c := range channels {
		if c.Channel == ch {
			return true
		}
	}
	return false
}

// onlineCellsFor fills each SKU's cells from the mapping, the Shopify link
// and any pulled listing.
func onlineCellsFor(tenantID string, channels []OnlineChannel, skus []string) ([]OnlineRow, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	active := map[string]bool{}
	for _, c := range channels {
		active[c.Channel] = true
	}
	rows := make([]OnlineRow, len(skus))
	at := map[string]int{}
	for i, s := range skus {
		rows[i] = OnlineRow{SKU: s, Cells: map[string]*OnlineCell{}}
		at[s] = i
	}
	cell := func(sku, ch string) *OnlineCell {
		if !active[ch] {
			return nil
		}
		r := &rows[at[sku]]
		c := r.Cells[ch]
		if c == nil {
			c = &OnlineCell{On: true}
			r.Cells[ch] = c
		}
		return c
	}
	arr := pq.Array(skus)

	nameRows, err := db.DB.Query(fmt.Sprintf(`SELECT id, COALESCE(data->>'name','') FROM %s.documents WHERE doctype = 'Item' AND id = ANY($1) AND deleted_at IS NULL`, schema), arr)
	if err != nil {
		return nil, err
	}
	for nameRows.Next() {
		var id, name string
		if nameRows.Scan(&id, &name) == nil {
			rows[at[id]].Name = name
		}
	}
	if err := nameRows.Err(); err != nil {
		return nil, err
	}
	nameRows.Close()

	mRows, err := db.DB.Query(fmt.Sprintf(`SELECT sku, channel, channel_sku, COALESCE(location_code,''), stock_sync, last_sent_qty, last_sent_at, COALESCE(last_send_error,'') FROM %s.channel_product_mapping WHERE sku = ANY($1)`, schema), arr)
	if err != nil {
		return nil, err
	}
	for mRows.Next() {
		var sku, ch, chSKU, loc, sendErr string
		var on bool
		var qty sql.NullInt64
		var sent sql.NullTime
		if err := mRows.Scan(&sku, &ch, &chSKU, &loc, &on, &qty, &sent, &sendErr); err != nil {
			mRows.Close()
			return nil, err
		}
		c := cell(sku, ch)
		if c == nil {
			continue
		}
		c.ChannelSKU, c.Store = chSKU, loc
		c.On = c.On && on
		if qty.Valid {
			n := int(qty.Int64)
			c.SentQty = &n
		}
		if sent.Valid {
			c.SentAt = sent.Time.Format(time.RFC3339)
		}
		c.Error = redactAndBoundLogField(sendErr, 200)
	}
	if err := mRows.Err(); err != nil {
		return nil, err
	}
	mRows.Close()

	if tableExists(schema, "shopify_links") {
		lRows, err := db.DB.Query(fmt.Sprintf(`SELECT sku, channel, stock_sync, COALESCE(last_price,0), last_stock::text, updated_at FROM %s.shopify_links WHERE sku = ANY($1)`, schema), arr)
		if err != nil {
			return nil, err
		}
		for lRows.Next() {
			var sku, ch, stock string
			var on bool
			var price float64
			var updated sql.NullTime
			if err := lRows.Scan(&sku, &ch, &on, &price, &stock, &updated); err != nil {
				lRows.Close()
				return nil, err
			}
			c := cell(sku, ch)
			if c == nil {
				continue
			}
			c.On = c.On && on
			c.ChannelSKU = sku
			if price > 0 {
				c.Price = price
			}
			var byLoc map[string]int
			if json.Unmarshal([]byte(stock), &byLoc) == nil && len(byLoc) > 0 {
				n := 0
				for _, q := range byLoc {
					n += q
				}
				c.SentQty = &n
				if updated.Valid {
					c.SentAt = updated.Time.Format(time.RFC3339)
				}
			}
		}
		if err := lRows.Err(); err != nil {
			return nil, err
		}
		lRows.Close()
	}

	if tableExists(schema, "channel_listings") {
		gRows, err := db.DB.Query(fmt.Sprintf(`SELECT sku, channel, stock_sync, price, channel_sku FROM %s.channel_listings WHERE sku = ANY($1)`, schema), arr)
		if err != nil {
			return nil, err
		}
		for gRows.Next() {
			var sku, ch, chSKU string
			var on bool
			var price float64
			if err := gRows.Scan(&sku, &ch, &on, &price, &chSKU); err != nil {
				gRows.Close()
				return nil, err
			}
			c := cell(sku, ch)
			if c == nil {
				continue
			}
			c.On = c.On && on
			if c.ChannelSKU == "" {
				c.ChannelSKU = chSKU
			}
			if c.Price == 0 && price > 0 {
				c.Price = price
			}
		}
		if err := gRows.Err(); err != nil {
			return nil, err
		}
		gRows.Close()
	}

	for i := range rows {
		for _, c := range rows[i].Cells {
			switch {
			case !c.On:
				c.Result = "Off"
			case c.Error != "":
				c.Result = "Error"
			case c.SentQty != nil || c.SentAt != "":
				c.Result = "OK"
			default:
				c.Result = "Never sent"
			}
		}
	}
	return rows, nil
}

// SetOnlineStockSync turns the stock push on or off for these SKUs on one
// channel, or on every channel they are on when channel is empty. It sets
// the mapping, the Shopify link and every pulled listing alike, so one
// switch is what the push reads.
func SetOnlineStockSync(tenantID, channel string, skus []string, on bool, actor string) (OnlineSwitchResult, error) {
	var res OnlineSwitchResult
	skus = uniqueNonEmpty(skus)
	if len(skus) == 0 {
		return res, onlineErr("INTEGR-4812", "Choose at least one SKU.")
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return res, err
	}
	res.SKUs = len(skus)
	tables := []string{"channel_product_mapping"}
	for _, t := range []string{"shopify_links", "channel_listings"} {
		if tableExists(schema, t) {
			tables = append(tables, t)
		}
	}
	tx, err := db.DB.Begin()
	if err != nil {
		return res, err
	}
	defer tx.Rollback()
	changed := map[string]bool{}
	for _, t := range tables {
		rows, err := tx.Query(fmt.Sprintf(`UPDATE %s.%s SET stock_sync = $3, updated_at = CURRENT_TIMESTAMP WHERE sku = ANY($1) AND ($2 = '' OR channel = $2) AND stock_sync <> $3 RETURNING channel, sku`, schema, t), pq.Array(skus), channel, on)
		if err != nil {
			return res, err
		}
		for rows.Next() {
			var ch, sku string
			if rows.Scan(&ch, &sku) == nil {
				changed[ch+"\x00"+sku] = true
			}
		}
		if err := rows.Err(); err != nil {
			return res, err
		}
		rows.Close()
	}
	if err := tx.Commit(); err != nil {
		return res, err
	}
	res.Changed = len(changed)
	if res.Changed > 0 {
		word := "on"
		if !on {
			word = "off"
		}
		where := "every channel"
		if channel != "" {
			where = "channel " + channel
		}
		keys := make([]string, 0, len(changed))
		for k := range changed {
			keys = append(keys, strings.Replace(k, "\x00", ":", 1))
		}
		sort.Strings(keys)
		more := ""
		if len(keys) > onlineAuditSKUs {
			more = fmt.Sprintf(" and %d more", len(keys)-onlineAuditSKUs)
			keys = keys[:onlineAuditSKUs]
		}
		LogAuditEvent(tenantID, actor, "INTEGRATION", "ONLINE_STOCK_SYNC", fmt.Sprintf("stock sync %s on %s for %d SKU(s): %s%s", word, where, res.Changed, strings.Join(keys, ", "), more))
	}
	return res, nil
}

// SetOnlineStockSyncByFilter switches every SKU the filter picks (405.4
// bulk on/off). A filter on one channel switches that channel only.
func SetOnlineStockSyncByFilter(tenantID string, f OnlineFilter, on bool, actor string) (OnlineSwitchResult, error) {
	channels, err := onlineChannels(tenantID)
	if err != nil {
		return OnlineSwitchResult{}, err
	}
	if f.Channel != "" && !onlineHasChannel(channels, f.Channel) {
		return OnlineSwitchResult{}, onlineErr("INTEGR-4811", fmt.Sprintf("Channel %s is not an active channel.", f.Channel))
	}
	skus, _, err := onlineMatchingSKUs(tenantID, channels, f, 0, 0)
	if err != nil {
		return OnlineSwitchResult{}, err
	}
	if len(skus) == 0 {
		return OnlineSwitchResult{}, onlineErr("INTEGR-4813", "No SKU matches the filter.")
	}
	return SetOnlineStockSync(tenantID, f.Channel, skus, on, actor)
}

// ApplyOnlineStockCSV checks a stock switch sheet (sku, channel, stock) and,
// unless dryRun, applies it. A sheet with any bad line applies nothing.
func ApplyOnlineStockCSV(tenantID string, data []byte, dryRun bool, actor string) (OnlineCSVResult, error) {
	res := OnlineCSVResult{Errors: []OnlineCSVError{}}
	channels, err := onlineChannels(tenantID)
	if err != nil {
		return res, err
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return res, err
	}
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = true
	head, err := r.Read()
	if err != nil {
		return res, onlineErr("INTEGR-4814", "The sheet is empty. Its first line is sku,channel,stock.")
	}
	col := map[string]int{}
	for i, h := range head {
		col[strings.ToLower(strings.TrimSpace(h))] = i
	}
	iSKU, okS := col["sku"]
	iCh, okC := col["channel"]
	iSt, okT := col["stock"]
	if !okS || !okC || !okT {
		return res, onlineErr("INTEGR-4814", "The sheet's first line must name the columns sku, channel and stock.")
	}
	addErr := func(line int, msg string) {
		if len(res.Errors) < 100 {
			res.Errors = append(res.Errors, OnlineCSVError{Line: line, Message: msg})
		}
	}
	type want struct {
		channel, sku string
		on           bool
	}
	var wants []want
	seen := map[string]int{}
	bad := 0
	for {
		rec, rerr := r.Read()
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			line := 0
			if pe, ok := rerr.(*csv.ParseError); ok {
				line = pe.Line
			}
			addErr(line, "This line cannot be read: "+rerr.Error())
			if bad++; bad > 1000 {
				return res, onlineErr("INTEGR-4814", "The sheet cannot be read. Save it as CSV with the columns sku, channel and stock.")
			}
			continue
		}
		line, _ := r.FieldPos(0)
		get := func(i int) string {
			if i < len(rec) {
				return strings.TrimSpace(rec[i])
			}
			return ""
		}
		sku, ch, st := get(iSKU), get(iCh), strings.ToLower(get(iSt))
		if sku == "" && ch == "" && st == "" {
			continue
		}
		res.Rows++
		if res.Rows > onlineCSVRowsMax {
			return res, onlineErr("INTEGR-4815", fmt.Sprintf("The sheet has more than %d lines. Split it.", onlineCSVRowsMax))
		}
		var on bool
		switch st {
		case "on", "yes", "1", "true":
			on = true
		case "off", "no", "0", "false":
			on = false
		default:
			addErr(line, fmt.Sprintf("Stock is on or off, not %q.", st))
			bad++
			continue
		}
		if sku == "" || ch == "" {
			addErr(line, "Each line needs a sku and a channel.")
			bad++
			continue
		}
		if !onlineHasChannel(channels, ch) {
			addErr(line, fmt.Sprintf("Channel %s is not an active channel.", ch))
			bad++
			continue
		}
		key := ch + "\x00" + sku
		if prev, dup := seen[key]; dup {
			addErr(line, fmt.Sprintf("SKU %s on %s is already on line %d.", sku, ch, prev))
			bad++
			continue
		}
		seen[key] = line
		wants = append(wants, want{channel: ch, sku: sku, on: on})
	}
	// What each SKU's switch is now: the same reading the page and the push use.
	now := map[string]bool{}
	if len(wants) > 0 {
		skus := make([]string, 0, len(wants))
		for _, w := range wants {
			skus = append(skus, w.sku)
		}
		rows, qerr := db.DB.Query(onlineCellsCTE(schema)+` SELECT channel, sku, on_ FROM per WHERE sku = ANY($1)`, pq.Array(uniqueNonEmpty(skus)))
		if qerr != nil {
			return res, qerr
		}
		for rows.Next() {
			var ch, sku string
			var on bool
			if rows.Scan(&ch, &sku, &on) == nil {
				now[ch+"\x00"+sku] = on
			}
		}
		if err := rows.Err(); err != nil {
			return res, err
		}
		rows.Close()
	}
	groups := map[string][]string{}
	for _, w := range wants {
		cur, listed := now[w.channel+"\x00"+w.sku]
		if !listed {
			addErr(seen[w.channel+"\x00"+w.sku], fmt.Sprintf("SKU %s is not on channel %s.", w.sku, w.channel))
			bad++
			continue
		}
		switch {
		case cur == w.on:
			res.Same++
		case w.on:
			res.TurnOn++
		default:
			res.TurnOff++
		}
		if cur != w.on {
			k := w.channel + "\x00off"
			if w.on {
				k = w.channel + "\x00on"
			}
			groups[k] = append(groups[k], w.sku)
		}
	}
	if dryRun || bad > 0 || res.Rows == 0 {
		return res, nil
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		parts := strings.SplitN(k, "\x00", 2)
		got, serr := SetOnlineStockSync(tenantID, parts[0], groups[k], parts[1] == "on", actor)
		if serr != nil {
			return res, serr
		}
		res.Changed += got.Changed
	}
	res.Applied = true
	return res, nil
}

func uniqueNonEmpty(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
