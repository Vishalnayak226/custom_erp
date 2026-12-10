package engines

import (
	"bytes"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"wholeops_erp/db"

	"github.com/lib/pq"
)

// Ask 402.4 (user, 2026-12-01: Myntra "File now, API later"; "I want code
// ready only connector should be plugged to sync"). A channel with no API, or
// whose API keys are not in yet, runs on the files every seller panel already
// gives and takes:
//
//   order report in    the channel's order export (CSV, tab-separated .txt
//                      or .xlsx) is shown first, then imported through the
//                      same step as an API pull: imported once, unknown SKUs
//                      to the SKU exceptions, cancellations cancel, orders the
//                      channel ships itself (Amazon FBA) left out.
//   stock sheet out    the stock a push would send, as a sheet to upload.
//   dispatch sheet out the packages dispatched, with carrier, tracking and the
//                      channel's line ids, to upload as shipment confirmations.
//
// The layout is the channel's file profile, kept on the Channel record. It is
// guessed from a sample file and saved by an administrator; a channel with
// none saved guesses from each file it is given.

// ChannelFileField is one order field a column of the order report fills.
type ChannelFileField struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Required bool   `json:"required,omitempty"`
	Many     bool   `json:"many,omitempty"` // several columns, joined (the address)
}

var channelFileFields = []ChannelFileField{
	{Key: "order_id", Label: "Order ID", Required: true},
	{Key: "order_item_id", Label: "Order item ID"},
	{Key: "sku", Label: "SKU", Required: true},
	{Key: "quantity", Label: "Quantity"},
	{Key: "unit_price", Label: "Unit price"},
	{Key: "line_total", Label: "Line total"},
	{Key: "discount", Label: "Line discount"},
	{Key: "customer_name", Label: "Customer"},
	{Key: "customer_phone", Label: "Phone"},
	{Key: "shipping_address", Label: "Address", Many: true},
	{Key: "shipping_state", Label: "State"},
	{Key: "status", Label: "Status"},
	{Key: "fulfilled_by", Label: "Fulfilled by"},
	{Key: "marketplace_invoice_no", Label: "Marketplace invoice"},
	{Key: "location_code", Label: "Ship-from"},
}

// ChannelFileFields lists the order fields, in screen order.
func ChannelFileFields() []ChannelFileField { return channelFileFields }

// channelFileSynonyms are the column names each field is guessed from,
// compared without case, spaces or punctuation; the first one found wins.
// They cover the Amazon, Flipkart, Myntra, Ajio, Meesho and Nykaa exports a
// seller downloads; anything else is set by hand once.
var channelFileSynonyms = map[string][]string{
	"order_id":               {"orderid", "amazonorderid", "ordernumber", "orderno", "storeorderid", "orderreleaseid", "subordernumber", "suborderno"},
	"order_item_id":          {"orderitemid", "orderlineid", "lineitemid", "orderitemcode", "suborderlineid"},
	"sku":                    {"sku", "sellersku", "sellerskucode", "skucode", "merchantsku", "skuid", "sellerskuid", "vendorsku"},
	"quantity":               {"quantity", "quantitypurchased", "qty", "quantityordered", "orderedquantity", "units"},
	"unit_price":             {"unitprice", "sellingpriceperitem", "sellingprice", "priceperunit", "price"},
	"line_total":             {"itemprice", "linetotal", "itemtotal", "totalprice", "finalamount", "invoiceamount", "totalamount"},
	"discount":               {"itempromotiondiscount", "linediscount", "discountamount", "promotiondiscount", "discount"},
	"customer_name":          {"recipientname", "buyername", "customername", "shiptoname", "name"},
	"customer_phone":         {"shipphonenumber", "buyerphonenumber", "customerphone", "phonenumber", "phone", "mobile", "mobilenumber", "contactnumber"},
	"shipping_address":       {"shipaddress1", "shipaddress2", "shipaddress3", "addressline1", "addressline2", "shippingaddress", "address", "shipcity", "city", "shippostalcode", "pincode", "postalcode", "zipcode"},
	"shipping_state":         {"shipstate", "shippingstate", "customerstate", "state"},
	"status":                 {"itemstatus", "orderitemstatus", "orderstatus", "shipmentstatus", "status"},
	"fulfilled_by":           {"fulfillmentchannel", "fulfilmentchannel", "fulfilledby", "fulfillmenttype", "fulfilmenttype"},
	"marketplace_invoice_no": {"invoicenumber", "invoiceno", "sellerinvoicenumber", "invoiceid"},
	"location_code":          {"warehouseid", "warehousecode", "locationid", "facilityid", "warehouse"},
}

// ChannelFileProfile is how a channel's files read and write.
type ChannelFileProfile struct {
	// Columns names, per order field, the report column(s) that fill it.
	Columns map[string][]string `json:"columns"`
	// Status values (any case): cancelled leaves the line out and cancels an
	// order already in; skip leaves it out (pending, already shipped).
	CancelledValues []string `json:"cancelled_values"`
	SkipValues      []string `json:"skip_values"`
	// Fulfilled-by values meaning the channel ships the order (Amazon FBA).
	ChannelShipValues []string `json:"channel_ship_values"`
	// The sheets' column names, by field; an empty name drops the column.
	StockColumns    map[string]string `json:"stock_columns"`
	DispatchColumns map[string]string `json:"dispatch_columns"`
	// SheetFormat is csv, tsv (Amazon's .txt flat files) or xlsx.
	SheetFormat string `json:"sheet_format"`
	SavedBy     string `json:"saved_by,omitempty"`
	SavedAt     string `json:"saved_at,omitempty"`
}

var (
	channelStockKeys    = []string{"sku", "quantity", "product_id", "price"} // price: the channel's price list (405.2), blank keeps the marketplace price
	channelDispatchKeys = []string{"order_id", "order_item_id", "sku", "quantity", "ship_date", "carrier", "tracking"}
)

// defaultChannelFileProfile is where a channel starts: Amazon's flat-file
// names for an Amazon channel, plain names for the rest.
func defaultChannelFileProfile(platform string) ChannelFileProfile {
	p := ChannelFileProfile{
		Columns:           map[string][]string{},
		CancelledValues:   []string{"cancelled", "canceled"},
		SkipValues:        []string{"pending", "shipped", "delivered", "returned", "rto"},
		ChannelShipValues: []string{"amazon", "afn"},
		StockColumns:      map[string]string{"sku": "SKU", "quantity": "Quantity", "product_id": "", "price": ""},
		DispatchColumns: map[string]string{"order_id": "Order ID", "order_item_id": "Order Item ID", "sku": "SKU", "quantity": "Quantity",
			"ship_date": "Ship Date", "carrier": "Carrier", "tracking": "Tracking Number"},
		SheetFormat: "csv",
	}
	if strings.Contains(strings.ToLower(platform), "amazon") {
		p.StockColumns = map[string]string{"sku": "sku", "quantity": "quantity", "product_id": "", "price": ""}
		p.DispatchColumns = map[string]string{"order_id": "order-id", "order_item_id": "order-item-id", "sku": "", "quantity": "quantity",
			"ship_date": "ship-date", "carrier": "carrier-name", "tracking": "tracking-number"}
		p.SheetFormat = "tsv"
	}
	return p
}

// LoadChannelFileProfile is the channel's saved layout, or its starting one
// (saved false).
func LoadChannelFileProfile(tenantID, channel string) (ChannelFileProfile, bool, error) {
	cfg, err := LoadChannelRuntimeConfig(tenantID, channel)
	if err != nil {
		return ChannelFileProfile{}, false, err
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return ChannelFileProfile{}, false, err
	}
	p := defaultChannelFileProfile(cfg.Platform)
	var raw sql.NullString
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT (data->'file_profile')::text FROM %s.documents WHERE doctype = 'Channel' AND id = $1 AND deleted_at IS NULL`, schema), channel).Scan(&raw); err != nil {
		return ChannelFileProfile{}, false, err
	}
	if !raw.Valid || raw.String == "" || raw.String == "null" {
		return p, false, nil
	}
	var saved ChannelFileProfile
	if err := json.Unmarshal([]byte(raw.String), &saved); err != nil {
		return p, false, nil
	}
	if saved.StockColumns == nil {
		saved.StockColumns = p.StockColumns
	}
	if saved.DispatchColumns == nil {
		saved.DispatchColumns = p.DispatchColumns
	}
	if saved.SheetFormat == "" {
		saved.SheetFormat = p.SheetFormat
	}
	return saved, true, nil
}

// SaveChannelFileProfile checks and keeps a channel's layout. An order report
// needs at least its order id and SKU columns; a stock sheet its SKU and
// quantity names.
func SaveChannelFileProfile(tenantID, channel string, p ChannelFileProfile, actor string) (ChannelFileProfile, error) {
	if _, err := LoadChannelRuntimeConfig(tenantID, channel); err != nil {
		return p, err
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return p, err
	}
	known := map[string]ChannelFileField{}
	for _, f := range channelFileFields {
		known[f.Key] = f
	}
	cols := map[string][]string{}
	for key, headers := range p.Columns {
		f, ok := known[key]
		if !ok {
			return p, &ValidationError{Code: "GLOBAL-0001", Message: "unknown order field " + key}
		}
		var keep []string
		for _, h := range headers {
			if h = strings.TrimSpace(h); h != "" {
				keep = append(keep, h)
			}
		}
		if len(keep) > 1 && !f.Many {
			return p, &ValidationError{Code: "GLOBAL-0001", Message: f.Label + " takes one column"}
		}
		if len(keep) > 0 {
			cols[key] = keep
		}
	}
	for _, f := range channelFileFields {
		if f.Required && len(cols[f.Key]) == 0 {
			return p, &ValidationError{Code: "GLOBAL-0001", Message: "choose the " + f.Label + " column"}
		}
	}
	p.Columns = cols
	p.CancelledValues = cleanChannelValues(p.CancelledValues)
	p.SkipValues = cleanChannelValues(p.SkipValues)
	p.ChannelShipValues = cleanChannelValues(p.ChannelShipValues)
	p.StockColumns = cleanChannelSheetColumns(p.StockColumns, channelStockKeys)
	p.DispatchColumns = cleanChannelSheetColumns(p.DispatchColumns, channelDispatchKeys)
	if p.StockColumns["sku"] == "" || p.StockColumns["quantity"] == "" {
		return p, &ValidationError{Code: "GLOBAL-0001", Message: "the stock sheet needs its SKU and quantity column names"}
	}
	if p.DispatchColumns["order_id"] == "" {
		return p, &ValidationError{Code: "GLOBAL-0001", Message: "the dispatch sheet needs its order id column name"}
	}
	switch p.SheetFormat {
	case "csv", "tsv", "xlsx":
	default:
		return p, &ValidationError{Code: "GLOBAL-0001", Message: "sheet format is csv, tsv or xlsx"}
	}
	p.SavedBy, p.SavedAt = actor, time.Now().UTC().Format(time.RFC3339)
	return p, mergeDocData(schema, "Channel", channel, map[string]interface{}{"file_profile": p})
}

func cleanChannelValues(values []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, v := range values {
		v = strings.ToLower(strings.TrimSpace(v))
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

func cleanChannelSheetColumns(in map[string]string, keys []string) map[string]string {
	out := map[string]string{}
	for _, k := range keys {
		out[k] = strings.TrimSpace(in[k])
	}
	return out
}

// channelFileKey is a column name or status as compared: no case, no spaces
// or punctuation ("Order-Id", "order id" and "ORDER_ID" are one).
func channelFileKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// channelFileTable is a file's rows as read; line[i] is the line (or Excel
// row) the user sees for rows[i].
type channelFileTable struct {
	rows [][]string
	line []int
}

const channelFileMaxRows = 50000

// readChannelFileTable reads an .xlsx (its first sheet with rows) or a text
// file: UTF-8 with or without a BOM, UTF-16, or Windows-1252, separated by
// tabs (Amazon's .txt reports), commas, semicolons or pipes.
func readChannelFileTable(data []byte) (channelFileTable, error) {
	var t channelFileTable
	if len(bytes.TrimSpace(data)) == 0 {
		return t, &ValidationError{Code: "GLOBAL-0001", Message: "the file is empty"}
	}
	if bytes.HasPrefix(data, []byte("PK\x03\x04")) {
		sheets, err := ReadXLSX(data)
		if err != nil {
			return t, err
		}
		for _, s := range sheets {
			if len(s.Rows) > 0 {
				t.rows, t.line = s.Rows, s.RowNumbers
				break
			}
		}
	} else {
		text := data
		switch {
		case len(data) >= 2 && ((data[0] == 0xFF && data[1] == 0xFE) || (data[0] == 0xFE && data[1] == 0xFF)):
			text, _ = decodeUTF16Block(data[2:], data[0] == 0xFF, true)
		case len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF:
			text = data[3:]
		case !utf8.Valid(data):
			text = decode1252(data)
		}
		if err := CheckUpload(UploadCSV, text); err != nil {
			return t, err
		}
		cr := csv.NewReader(bytes.NewReader(text))
		cr.Comma = channelFileDelimiter(text)
		cr.LazyQuotes = true
		cr.FieldsPerRecord = -1
		for {
			rec, err := cr.Read()
			if err == io.EOF {
				break
			}
			if err != nil {
				return t, &ValidationError{Code: "GLOBAL-0001", Message: "the file could not be read: " + err.Error()}
			}
			line, _ := cr.FieldPos(0)
			t.rows = append(t.rows, rec)
			t.line = append(t.line, line)
			if len(t.rows) > channelFileMaxRows+20 {
				break
			}
		}
	}
	if len(t.rows) > channelFileMaxRows+20 {
		return t, &ValidationError{Code: "GLOBAL-0001", Message: fmt.Sprintf("the file has more than %d rows - split it", channelFileMaxRows)}
	}
	for i := range t.rows {
		for j := range t.rows[i] {
			t.rows[i][j] = strings.TrimSpace(t.rows[i][j])
		}
	}
	return t, nil
}

// channelFileDelimiter is the separator the first line uses most.
func channelFileDelimiter(text []byte) rune {
	first := text
	if i := bytes.IndexByte(text, '\n'); i >= 0 {
		first = text[:i]
	}
	best, count := ',', bytes.Count(first, []byte{','})
	for _, d := range []rune{'\t', ';', '|'} {
		if n := bytes.Count(first, []byte(string(d))); n > count || (n == count && n > 0 && d == '\t') {
			best, count = d, n
		}
	}
	return best
}

// guessChannelFileColumns maps the order fields to a header row by name.
func guessChannelFileColumns(headers []string) map[string][]string {
	at := map[string]string{} // compared name -> header as written
	for _, h := range headers {
		if k := channelFileKey(h); k != "" {
			if _, seen := at[k]; !seen {
				at[k] = h
			}
		}
	}
	used := map[string]bool{}
	cols := map[string][]string{}
	for _, f := range channelFileFields {
		for _, syn := range channelFileSynonyms[f.Key] {
			h, ok := at[syn]
			if !ok || used[h] {
				continue
			}
			used[h] = true
			cols[f.Key] = append(cols[f.Key], h)
			if !f.Many {
				break
			}
		}
	}
	return cols
}

// channelFileHeader finds the header row among the first rows: a report may
// open with a title line. With columns given it is the row naming both the
// order id and SKU columns; otherwise the first row the names guess them from.
func channelFileHeader(t channelFileTable, cols map[string][]string) (int, map[string][]string) {
	for i := 0; i < len(t.rows) && i < 10; i++ {
		if cols != nil {
			idx := channelFileIndex(t.rows[i])
			if channelFileHas(idx, cols["order_id"]) && channelFileHas(idx, cols["sku"]) {
				return i, cols
			}
			continue
		}
		g := guessChannelFileColumns(t.rows[i])
		if len(g["order_id"]) > 0 && len(g["sku"]) > 0 {
			return i, g
		}
	}
	return -1, nil
}

func channelFileIndex(headers []string) map[string]int {
	idx := map[string]int{}
	for i, h := range headers {
		k := strings.ToLower(strings.TrimSpace(h))
		if _, seen := idx[k]; !seen && k != "" {
			idx[k] = i
		}
	}
	return idx
}

func channelFileHas(idx map[string]int, headers []string) bool {
	if len(headers) == 0 {
		return false
	}
	_, ok := idx[strings.ToLower(strings.TrimSpace(headers[0]))]
	return ok
}

// ChannelFileGuess is a sample file read: its columns, the layout guessed
// from them, its first rows, and the required fields no column matched.
type ChannelFileGuess struct {
	Headers []string           `json:"headers"`
	Profile ChannelFileProfile `json:"profile"`
	Sample  [][]string         `json:"sample"`
	Missing []string           `json:"missing"`
}

// GuessChannelFileProfile reads a sample order report into a layout to check
// and save; the channel's other settings are kept.
func GuessChannelFileProfile(tenantID, channel string, data []byte) (ChannelFileGuess, error) {
	p, _, err := LoadChannelFileProfile(tenantID, channel)
	if err != nil {
		return ChannelFileGuess{}, err
	}
	t, err := readChannelFileTable(data)
	if err != nil {
		return ChannelFileGuess{}, err
	}
	head, cols := channelFileHeader(t, nil)
	if head < 0 { // no row names both: take the first row and say what is missing
		head = 0
		if len(t.rows) > 0 {
			cols = guessChannelFileColumns(t.rows[0])
		}
	}
	g := ChannelFileGuess{Missing: []string{}}
	if len(t.rows) > head {
		g.Headers = t.rows[head]
		for i := head + 1; i < len(t.rows) && len(g.Sample) < 5; i++ {
			g.Sample = append(g.Sample, t.rows[i])
		}
	}
	p.Columns = cols
	if p.Columns == nil {
		p.Columns = map[string][]string{}
	}
	for _, f := range channelFileFields {
		if f.Required && len(p.Columns[f.Key]) == 0 {
			g.Missing = append(g.Missing, f.Label)
		}
	}
	g.Profile = p
	return g, nil
}

// ChannelFileOrder is one order of an order report: what the import will do
// (or did) with it.
type ChannelFileOrder struct {
	ChannelOrderID string   `json:"channel_order_id"`
	Action         string   `json:"action"`
	Lines          int      `json:"lines"`
	Units          int      `json:"units"`
	Value          float64  `json:"value"`
	Customer       string   `json:"customer,omitempty"`
	UnknownSKUs    []string `json:"unknown_skus,omitempty"`
	Result         string   `json:"result,omitempty"`
	Row            int      `json:"row"`
}

// ChannelFileIssue is a row the import leaves out, and why.
type ChannelFileIssue struct {
	Row     int    `json:"row"`
	Message string `json:"message"`
}

// ChannelOrderFileResult is an order report shown, or imported.
type ChannelOrderFileResult struct {
	Rows        int                 `json:"rows"`
	Columns     map[string][]string `json:"columns"`
	Guessed     bool                `json:"guessed"`
	Orders      []ChannelFileOrder  `json:"orders"`
	OrdersTotal int                 `json:"orders_total"`
	Issues      []ChannelFileIssue  `json:"issues"`
	Counts      map[string]int      `json:"counts"`
	Applied     bool                `json:"applied"`
	Imported    int                 `json:"imported"`
	Cancelled   int                 `json:"cancelled"`
	Waiting     int                 `json:"waiting"`
	Failed      int                 `json:"failed"`
}

// The actions an order of a report can take.
const (
	channelFileNew          = "New"
	channelFileAlreadyIn    = "Already in"
	channelFileCancel       = "Cancel"
	channelFileNothingToCxl = "Cancelled, never imported"
	channelFileChannelShips = "Shipped by the channel"
	channelFileSkipped      = "Left out"
)

const channelFileShownOrders = 1000

type channelFileOrderBuild struct {
	order      ConnectorOrder
	row        int
	live       int
	cancelled  int
	skipStatus string
	itemIDs    map[string]bool
}

// ImportChannelOrderFile reads a channel's order report. Without apply it
// only shows what would happen; with apply each order goes through the same
// import as an API pull, and the run is kept with the channel's sync runs.
func ImportChannelOrderFile(tenantID, channel string, data []byte, apply bool) (res ChannelOrderFileResult, err error) {
	cfg, err := LoadChannelRuntimeConfig(tenantID, channel)
	if err != nil {
		return res, err
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return res, err
	}
	p, saved, err := LoadChannelFileProfile(tenantID, channel)
	if err != nil {
		return res, err
	}
	t, err := readChannelFileTable(data)
	if err != nil {
		return res, err
	}
	var given map[string][]string
	if saved {
		given = p.Columns
	}
	head, cols := channelFileHeader(t, given)
	if head < 0 {
		if saved {
			return res, &ValidationError{Code: "GLOBAL-0001", Message: fmt.Sprintf("no row names the %q and %q columns - check the channel's file layout", firstOf(p.Columns["order_id"]), firstOf(p.Columns["sku"]))}
		}
		return res, &ValidationError{Code: "GLOBAL-0001", Message: "no order id and SKU columns found - save the channel's file layout from a sample first"}
	}
	res = ChannelOrderFileResult{Columns: cols, Guessed: !saved, Issues: []ChannelFileIssue{}, Counts: map[string]int{}}
	builds := buildChannelFileOrders(t, head, cols, p, channel, &res)

	// What each order would do: already in, and SKUs nothing maps.
	ids := make([]string, 0, len(builds))
	for _, b := range builds {
		ids = append(ids, b.order.ChannelOrderID)
	}
	in := map[string]bool{}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT m.channel_order_id FROM %s.channel_order_mapping m
		WHERE m.channel = $1 AND m.channel_order_id = ANY($2)
		  AND EXISTS (SELECT 1 FROM %s.documents d WHERE d.id = m.order_id AND d.deleted_at IS NULL)`, schema, schema), channel, pq.Array(ids))
	if err != nil {
		return res, err
	}
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			in[id] = true
		}
	}
	if err := rows.Err(); err != nil {
		return res, err
	}
	rows.Close()
	known, err := channelFileKnownSKUs(tenantID, channel, builds)
	if err != nil {
		return res, err
	}
	for _, b := range builds {
		o := ChannelFileOrder{ChannelOrderID: b.order.ChannelOrderID, Customer: b.order.CustomerName, Row: b.row, Lines: len(b.order.Lines)}
		for _, l := range b.order.Lines {
			o.Units += l.Quantity
			o.Value += l.UnitPrice * float64(l.Quantity)
			if !known[l.ChannelSKU] && !slices.Contains(o.UnknownSKUs, l.ChannelSKU) {
				o.UnknownSKUs = append(o.UnknownSKUs, l.ChannelSKU)
			}
		}
		o.Value = math.Round(o.Value*100) / 100
		switch {
		case b.order.FulfilledByChannel:
			o.Action = channelFileChannelShips
		case b.order.Status == ChannelOrderCancelled && in[o.ChannelOrderID]:
			o.Action = channelFileCancel
		case b.order.Status == ChannelOrderCancelled:
			o.Action = channelFileNothingToCxl
		case b.live == 0:
			o.Action = channelFileSkipped + " (" + b.skipStatus + ")"
		case in[o.ChannelOrderID]:
			o.Action = channelFileAlreadyIn
		default:
			o.Action = channelFileNew
		}
		key := o.Action
		if strings.HasPrefix(key, channelFileSkipped) {
			key = channelFileSkipped
		}
		res.Counts[key]++
		res.Orders = append(res.Orders, o)
	}
	res.OrdersTotal = len(res.Orders)
	if !apply {
		if len(res.Orders) > channelFileShownOrders {
			res.Orders = res.Orders[:channelFileShownOrders]
		}
		return res, nil
	}

	started := time.Now()
	defer func() {
		status := "Success"
		if err != nil {
			status = "Failed"
		}
		recordChannelSyncRun(tenantID, channel, "Order File", status, res.Imported+res.Cancelled, res.Failed, started, err)
	}()
	res.Applied = true
	for i, b := range builds {
		o := &res.Orders[i]
		if o.Action == channelFileNothingToCxl || strings.HasPrefix(o.Action, channelFileSkipped) {
			continue
		}
		did, importErr := importConnectorOrder(tenantID, schema, channel, cfg, cfg.NoSplit, b.order)
		switch {
		case importErr != nil:
			res.Failed++
			o.Result = "Failed: " + importErr.Error()
		case did == "imported" && o.Action == channelFileNew:
			res.Imported++
			o.Result = "Imported"
		case did == "imported":
			o.Result = channelFileAlreadyIn
		case did == "cancelled":
			res.Cancelled++
			o.Result = "Cancelled"
		case did == "to the Channel changes queue" || did == "already waiting":
			res.Waiting++
			o.Result = "Waiting in Channel changes"
		case did != "":
			o.Result = strings.ToUpper(did[:1]) + did[1:]
		}
	}
	if len(res.Orders) > channelFileShownOrders {
		res.Orders = res.Orders[:channelFileShownOrders]
	}
	return res, nil
}

// buildChannelFileOrders groups the report's rows into orders, in the order
// they first appear. A row with no order id or SKU, a bad quantity, or an
// order item seen before is left out with its reason.
func buildChannelFileOrders(t channelFileTable, head int, cols map[string][]string, p ChannelFileProfile, channel string, res *ChannelOrderFileResult) []*channelFileOrderBuild {
	idx := channelFileIndex(t.rows[head])
	get := func(row []string, key string) string {
		var parts []string
		for _, h := range cols[key] {
			if i, ok := idx[strings.ToLower(strings.TrimSpace(h))]; ok && i < len(row) && row[i] != "" {
				parts = append(parts, row[i])
			}
		}
		return strings.Join(parts, ", ")
	}
	match := func(value string, list []string) bool {
		k := channelFileKey(value)
		for _, v := range list {
			if k != "" && channelFileKey(v) == k {
				return true
			}
		}
		return false
	}
	byID := map[string]*channelFileOrderBuild{}
	var out []*channelFileOrderBuild
	for i := head + 1; i < len(t.rows); i++ {
		row, line := t.rows[i], i+1
		if i < len(t.line) && t.line[i] > 0 {
			line = t.line[i]
		}
		if strings.Join(row, "") == "" {
			continue
		}
		res.Rows++
		issue := func(msg string) { res.Issues = append(res.Issues, ChannelFileIssue{Row: line, Message: msg}) }
		id, sku := get(row, "order_id"), get(row, "sku")
		if id == "" {
			issue("no order id")
			continue
		}
		if sku == "" {
			issue("order " + id + ": no SKU")
			continue
		}
		status := get(row, "status")
		cancelled, skipped := match(status, p.CancelledValues), match(status, p.SkipValues)
		qty := 1
		if q := get(row, "quantity"); q != "" {
			f, err := strconv.ParseFloat(strings.ReplaceAll(q, ",", ""), 64)
			switch {
			case err == nil && f > 0 && f == math.Trunc(f):
				qty = int(f)
			case cancelled || skipped:
				qty = 0 // a cancelled line often shows 0; it is left out anyway
			default:
				issue(fmt.Sprintf("order %s: quantity %q is not a whole number above 0", id, q))
				continue
			}
		}
		b := byID[id]
		if b == nil {
			b = &channelFileOrderBuild{row: line, itemIDs: map[string]bool{}, order: ConnectorOrder{ChannelOrderID: id, PaymentStatus: "Confirmed"}}
			byID[id] = b
			out = append(out, b)
		}
		itemID := get(row, "order_item_id")
		if itemID != "" {
			if b.itemIDs[itemID] {
				issue("order " + id + ": order item " + itemID + " repeats an earlier row")
				continue
			}
			b.itemIDs[itemID] = true
		}
		o := &b.order
		setIf := func(dst *string, key string) {
			if *dst == "" {
				*dst = get(row, key)
			}
		}
		setIf(&o.CustomerName, "customer_name")
		setIf(&o.CustomerPhone, "customer_phone")
		setIf(&o.ShippingAddress, "shipping_address")
		setIf(&o.ShippingState, "shipping_state")
		setIf(&o.MarketplaceInvoiceNo, "marketplace_invoice_no")
		setIf(&o.LocationCode, "location_code")
		if match(get(row, "fulfilled_by"), p.ChannelShipValues) {
			o.FulfilledByChannel = true
		}
		switch {
		case cancelled:
			b.cancelled++
			continue
		case skipped:
			if b.skipStatus == "" {
				b.skipStatus = status
			}
			continue
		}
		// Prices are before the line's discount; the buyer pays the rest.
		discount := math.Abs(channelFileMoney(get(row, "discount")))
		unit := channelFileMoney(get(row, "unit_price"))
		if unit == 0 {
			unit = channelFileMoney(get(row, "line_total")) / float64(qty)
		}
		if discount > 0 {
			unit -= discount / float64(qty)
		}
		if unit < 0 {
			unit = 0
		}
		b.live++
		o.Lines = append(o.Lines, ConnectorOrderLine{ChannelSKU: sku, Quantity: qty, UnitPrice: math.Round(unit*100) / 100, Discount: discount, ChannelLineID: itemID})
	}
	for _, b := range out {
		if b.live == 0 && b.cancelled > 0 {
			b.order.Status = ChannelOrderCancelled
		}
		if b.order.CustomerName == "" {
			b.order.CustomerName = channel + " order " + b.order.ChannelOrderID
		}
		if b.order.ShippingAddress == "" {
			b.order.ShippingAddress = channel + " protected address"
		}
	}
	return out
}

// channelFileMoney reads "₹1,299.00", "1299" or "INR 1299.5"; empty is 0.
func channelFileMoney(s string) float64 {
	var b strings.Builder
	for _, r := range s {
		if (r >= '0' && r <= '9') || r == '.' || r == '-' {
			b.WriteRune(r)
		}
	}
	f, _ := strconv.ParseFloat(b.String(), 64)
	return f
}

// channelFileKnownSKUs is the report's SKUs the import will find: mapped for
// the channel, or an active item's own SKU. The rest become SKU exceptions.
func channelFileKnownSKUs(tenantID, channel string, builds []*channelFileOrderBuild) (map[string]bool, error) {
	mappings, err := ListChannelSKUMappings(tenantID, channel)
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, m := range mappings {
		known[m.ChannelSKU] = true
	}
	checked := map[string]bool{}
	for _, b := range builds {
		for _, l := range b.order.Lines {
			if known[l.ChannelSKU] || checked[l.ChannelSKU] {
				continue
			}
			checked[l.ChannelSKU] = true
			if item, err := ResolveItemBySKU(tenantID, l.ChannelSKU); err == nil && item.Status == "Active" {
				known[l.ChannelSKU] = true
			}
		}
	}
	return known, nil
}

func firstOf(list []string) string {
	if len(list) == 0 {
		return ""
	}
	return list[0]
}

// ChannelSheet is a sheet to upload to a channel's panel.
type ChannelSheet struct {
	Body        []byte
	FileName    string
	ContentType string
	Rows        int
}

// ChannelStockSheet is the stock a push would send, as the channel's sheet:
// every mapped SKU's sellable stock less the channel buffer, listings
// switched off left out.
func ChannelStockSheet(tenantID, channel string) (ChannelSheet, error) {
	started := time.Now()
	cfg, err := LoadChannelRuntimeConfig(tenantID, channel)
	if err != nil {
		return ChannelSheet{}, err
	}
	p, _, err := LoadChannelFileProfile(tenantID, channel)
	if err != nil {
		return ChannelSheet{}, err
	}
	updates, err := channelStockUpdates(tenantID, channel, cfg)
	if err != nil {
		recordChannelSyncRun(tenantID, channel, "Stock Sheet", "Failed", 0, 0, started, err)
		return ChannelSheet{}, err
	}
	var keys, headers []string
	for _, k := range channelStockKeys {
		if h := p.StockColumns[k]; h != "" {
			keys, headers = append(keys, k), append(headers, h)
		}
	}
	rows := make([][]string, 0, len(updates))
	for _, u := range updates {
		row := make([]string, len(keys))
		for i, k := range keys {
			switch k {
			case "sku":
				row[i] = u.ChannelSKU
			case "quantity":
				row[i] = strconv.Itoa(u.Quantity)
			case "product_id":
				row[i] = u.ProductID
			case "price":
				if u.Price > 0 {
					row[i] = strconv.FormatFloat(u.Price, 'f', -1, 64)
				}
			}
		}
		rows = append(rows, row)
	}
	sheet, err := writeChannelSheet(p.SheetFormat, channel+"-stock-"+BusinessToday(), headers, rows, map[int]bool{indexOf(keys, "quantity"): true, indexOf(keys, "price"): true})
	if err != nil {
		return sheet, err
	}
	recordChannelSyncRun(tenantID, channel, "Stock Sheet", "Success", len(rows), 0, started, nil)
	return sheet, nil
}

// ChannelDispatchSheet lists the channel's packages dispatched from one
// business day to another, each line by the channel's own line id, with
// carrier and tracking: the shipment confirmation file to upload.
func ChannelDispatchSheet(tenantID, channel, from, to string) (ChannelSheet, error) {
	started := time.Now()
	if from == "" {
		from = BusinessToday()
	}
	if to == "" {
		to = from
	}
	fromDay, err1 := time.Parse("2006-01-02", from)
	toDay, err2 := time.Parse("2006-01-02", to)
	if err1 != nil || err2 != nil || toDay.Before(fromDay) || toDay.Sub(fromDay) > 92*24*time.Hour {
		return ChannelSheet{}, &ValidationError{Code: "GLOBAL-0001", Message: "choose a from and to date, at most 92 days apart"}
	}
	if _, err := LoadChannelRuntimeConfig(tenantID, channel); err != nil {
		return ChannelSheet{}, err
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return ChannelSheet{}, err
	}
	p, _, err := LoadChannelFileProfile(tenantID, channel)
	if err != nil {
		return ChannelSheet{}, err
	}
	q := fmt.Sprintf(`SELECT t.data->>'order_id', COALESCE(o.data->>'channel_order_id', ''), COALESCE(t.data->'items', '[]'::jsonb)::text,
		(COALESCE(NULLIF(t.data->>'dispatched_at', '')::timestamptz, t.updated_at) AT TIME ZONE public.erp_business_tz())::date::text AS ship_day,
		COALESCE(b.data->>'carrier', ''), COALESCE(NULLIF(b.data->>'tracking_number', ''), b.data->>'awb_number', '')
		FROM %s.documents t
		JOIN %s.documents o ON o.id = t.data->>'order_id' AND o.doctype = 'SalesOrder' AND o.deleted_at IS NULL
		%s
		WHERE t.doctype = 'FulfillmentTask' AND t.deleted_at IS NULL AND t.status = 'Dispatched' AND o.data->>'channel' = $1
		  AND (COALESCE(NULLIF(t.data->>'dispatched_at', '')::timestamptz, t.updated_at) AT TIME ZONE public.erp_business_tz())::date BETWEEN $2::date AND $3::date
		ORDER BY ship_day, 2, t.created_at, t.id`, schema, schema, channelBookingLateral(schema))
	rs, err := db.DB.Query(q, channel, from, to)
	if err != nil {
		return ChannelSheet{}, err
	}
	type pkg struct{ orderID, ref, items, day, carrier, tracking string }
	var pkgs []pkg
	for rs.Next() {
		var k pkg
		if err := rs.Scan(&k.orderID, &k.ref, &k.items, &k.day, &k.carrier, &k.tracking); err != nil {
			rs.Close()
			return ChannelSheet{}, err
		}
		pkgs = append(pkgs, k)
	}
	if err := rs.Err(); err != nil {
		return ChannelSheet{}, err
	}
	rs.Close()
	var keys, headers []string
	for _, k := range channelDispatchKeys {
		if h := p.DispatchColumns[k]; h != "" {
			keys, headers = append(keys, k), append(headers, h)
		}
	}
	lines := map[string][]channelOrderLine{}
	var rows [][]string
	for _, k := range pkgs {
		ol, ok := lines[k.orderID]
		if !ok {
			if ol, err = channelLineIDs(schema, k.orderID); err != nil {
				return ChannelSheet{}, err
			}
			lines[k.orderID] = ol
		}
		skuOf := map[string]string{}
		for _, l := range ol {
			if l.lineID != "" {
				skuOf[l.lineID] = l.sku
			}
		}
		var shipped []struct {
			SKU string  `json:"sku"`
			Qty float64 `json:"qty"`
		}
		_ = json.Unmarshal([]byte(k.items), &shipped)
		for _, it := range channelShipmentItems(ol, shipped) {
			itemID, sku := it.OrderItemID, skuOf[it.OrderItemID]
			if sku == "" { // the channel sent no line id: the item is named by its SKU
				itemID, sku = "", it.OrderItemID
			}
			row := make([]string, len(keys))
			for i, key := range keys {
				switch key {
				case "order_id":
					row[i] = k.ref
				case "order_item_id":
					row[i] = itemID
				case "sku":
					row[i] = sku
				case "quantity":
					row[i] = strconv.Itoa(it.Quantity)
				case "ship_date":
					row[i] = k.day
				case "carrier":
					row[i] = k.carrier
				case "tracking":
					row[i] = k.tracking
				}
			}
			rows = append(rows, row)
		}
	}
	sheet, err := writeChannelSheet(p.SheetFormat, channel+"-dispatch-"+from+"-to-"+to, headers, rows, map[int]bool{indexOf(keys, "quantity"): true})
	if err != nil {
		return sheet, err
	}
	recordChannelSyncRun(tenantID, channel, "Dispatch Sheet", "Success", len(rows), 0, started, nil)
	return sheet, nil
}

// channelBookingLateral joins each task t to its courier booking: the one
// made for the task, else the order's booking made for no task in
// particular, the latest first.
func channelBookingLateral(schema string) string {
	return fmt.Sprintf(`LEFT JOIN LATERAL (SELECT x.data FROM %s.documents x WHERE x.doctype = 'LogisticsBooking' AND x.deleted_at IS NULL
		  AND (x.data->>'fulfillment_task_id' = t.id OR (COALESCE(x.data->>'fulfillment_task_id', '') = '' AND x.data->>'order_id' = t.data->>'order_id'))
		  ORDER BY COALESCE(x.data->>'fulfillment_task_id' = t.id, false) DESC, x.created_at DESC LIMIT 1) b ON TRUE`, schema)
}

func indexOf(list []string, v string) int {
	for i, s := range list {
		if s == v {
			return i
		}
	}
	return -1
}

// writeChannelSheet writes a header row and rows as csv, tsv (.txt) or xlsx.
// numeric names the columns written as numbers in an xlsx.
func writeChannelSheet(format, name string, headers []string, rows [][]string, numeric map[int]bool) (ChannelSheet, error) {
	safe := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, name)
	sheet := ChannelSheet{Rows: len(rows)}
	switch format {
	case "xlsx":
		s := XLSXSheet{Name: "Sheet1", FreezeRows: 1}
		head := make([]XLSXCell, len(headers))
		for i, h := range headers {
			head[i] = XLSXCell{Text: h, Header: true}
		}
		s.Rows = append(s.Rows, head)
		for _, r := range rows {
			cells := make([]XLSXCell, len(r))
			for i, v := range r {
				if n, err := strconv.ParseFloat(v, 64); err == nil && numeric[i] {
					cells[i] = XLSXCell{Num: n, IsNum: true}
				} else {
					cells[i] = XLSXCell{Text: v}
				}
			}
			s.Rows = append(s.Rows, cells)
		}
		body, err := WriteXLSX(s)
		if err != nil {
			return sheet, err
		}
		sheet.Body, sheet.FileName, sheet.ContentType = body, safe+".xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	default:
		var buf bytes.Buffer
		w := csv.NewWriter(&buf)
		sheet.FileName, sheet.ContentType = safe+".csv", "text/csv; charset=utf-8"
		if format == "tsv" {
			w.Comma = '\t'
			sheet.FileName, sheet.ContentType = safe+".txt", "text/tab-separated-values; charset=utf-8"
		}
		_ = w.Write(headers)
		_ = w.WriteAll(rows)
		if err := w.Error(); err != nil {
			return sheet, err
		}
		sheet.Body = buf.Bytes()
	}
	return sheet, nil
}
