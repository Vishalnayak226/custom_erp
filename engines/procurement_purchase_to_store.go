package engines

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"wholeops_erp/db"
)

// Ask 474 (474.8, owner "Approved", 2026-12-06): Procurement › Purchase to
// Store, the Work Assistant as one job page on the existing screens. A file of
// SKU / Qty / Price / Store qty is checked row by row (474.8.2), then becomes
// one Draft purchase order to a receiving warehouse (474.8.3). The job shows
// each next step from the documents themselves (474.8.4): the PO, its goods
// receipts, the transfer to the store and its receipt there, each with who
// does it. Nothing posts here: the buyer's approver approves the PO, the
// warehouse receives it on Goods Receipt, the transfer is a Draft (made by the
// store allocation run, transfer_allocation.go, under the job's id) that the
// warehouse dispatches on Stock Movement and the store receives.

// PurchaseJobInput is the New page's choices.
type PurchaseJobInput struct {
	Vendor    string `json:"vendor"`
	Warehouse string `json:"warehouse"`
	Store     string `json:"store"`
	FileName  string `json:"file_name"`
}

// PurchaseJobRow is one row of the file as read. StoreQty < 0 means the
// cell was blank: the whole quantity goes to the store.
type PurchaseJobRow struct {
	Row      int     `json:"row"`
	SKU      string  `json:"sku"`
	Name     string  `json:"name,omitempty"`
	Qty      int     `json:"qty"`
	Price    float64 `json:"price"`
	HasPrice bool    `json:"has_price"`
	StoreQty int     `json:"store_qty"`
}

// toStore is the row's share for the store.
func (r PurchaseJobRow) toStore() int {
	if r.StoreQty < 0 {
		return r.Qty
	}
	return r.StoreQty
}

// PurchaseJobProblem is one reason a file cannot start. Row 0 is the form or
// the file as a whole.
type PurchaseJobProblem struct {
	Row    int    `json:"row"`
	Column string `json:"column"`
	Reason string `json:"reason"`
}

// PurchaseJobPreview is what Check shows and Start did.
type PurchaseJobPreview struct {
	Rows       []PurchaseJobRow     `json:"rows"`
	Problems   []PurchaseJobProblem `json:"problems"`
	Units      int                  `json:"units"`
	StoreUnits int                  `json:"store_units"`
	Job        *PurchaseJob         `json:"job,omitempty"`
	Existing   bool                 `json:"existing,omitempty"`
}

// PurchaseJobDoc is a document a step shows.
type PurchaseJobDoc struct {
	ID     string `json:"id"`
	Number string `json:"number"`
	Status string `json:"status"`
}

// PurchaseJobStep is one step of the job. Action is what the page offers:
// "po" (Purchase Orders), "receive" (Goods Receipt from the PO),
// "make-transfer" (the Draft transfer) or "transfers" (Stock Movement).
type PurchaseJobStep struct {
	Key    string           `json:"key"`
	Title  string           `json:"title"`
	Status string           `json:"status"`
	Done   bool             `json:"done"`
	Qty    string           `json:"qty,omitempty"`
	Owner  string           `json:"owner"`
	Docs   []PurchaseJobDoc `json:"docs,omitempty"`
	Action string           `json:"action,omitempty"`
}

// PurchaseJob is one job: the list row, and on its own page its steps.
type PurchaseJob struct {
	ID             string            `json:"id"`
	Vendor         string            `json:"vendor"`
	VendorName     string            `json:"vendor_name,omitempty"`
	Warehouse      string            `json:"warehouse"`
	WarehouseName  string            `json:"warehouse_name,omitempty"`
	Store          string            `json:"store,omitempty"`
	StoreName      string            `json:"store_name,omitempty"`
	POID           string            `json:"po_id"`
	PONumber       string            `json:"po_number,omitempty"`
	POStatus       string            `json:"po_status,omitempty"`
	TransferStatus string            `json:"transfer_status,omitempty"`
	FileName       string            `json:"file_name,omitempty"`
	Units          int               `json:"units"`
	StoreUnits     int               `json:"store_units"`
	Lines          []PurchaseJobRow  `json:"lines,omitempty"`
	CreatedBy      string            `json:"created_by"`
	CreatedAt      time.Time         `json:"created_at"`
	Next           string            `json:"next,omitempty"`
	Steps          []PurchaseJobStep `json:"steps,omitempty"`
}

const (
	purchaseJobMaxRows     = 1000
	purchaseJobMaxProblems = 200
	purchaseJobListLimit   = 500
)

var (
	purchaseJobPriceNames    = []string{"price", "rate", "cost", "unit price", "unit cost", "purchase price"}
	purchaseJobStoreQtyNames = []string{"store qty", "store_qty", "store quantity", "qty to store", "to store"}
	// purchaseJobTransferMu keeps two clicks of Make transfer from making two.
	purchaseJobTransferMu sync.Mutex
)

func purchaseJobErr(code, format string, args ...interface{}) error {
	return &ValidationError{Code: code, Message: fmt.Sprintf(format, args...)}
}

// purchaseJobNumber reads a quantity or price cell: commas, spaces and a
// rupee sign are allowed.
func purchaseJobNumber(s string) (float64, bool) {
	s = strings.NewReplacer(",", "", " ", "", "₹", "", "Rs.", "", "Rs", "").Replace(strings.TrimSpace(s))
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

// purchaseJobItem is an item a file's SKU names.
type purchaseJobItem struct{ code, name, merged string }

// purchaseJobItems resolves every SKU of the file in one read, the way
// ResolveItemBySKU does one: the item code, then a barcode, then the id.
func purchaseJobItems(schema string, skus []string) (map[string]purchaseJobItem, error) {
	out := map[string]purchaseJobItem{}
	if len(skus) == 0 {
		return out, nil
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT id, COALESCE(data->>'code',''), COALESCE(data->>'barcode',''), COALESCE(data->>'name',''), COALESCE(data->>'merged_into','')
		FROM %s.documents WHERE doctype = 'Item' AND deleted_at IS NULL
		AND (data->>'code' = ANY($1) OR data->>'barcode' = ANY($1) OR id = ANY($1))`, schema), pqStringArray(skus))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byCode, byBarcode, byID := map[string]purchaseJobItem{}, map[string]purchaseJobItem{}, map[string]purchaseJobItem{}
	for rows.Next() {
		var id, code, barcode, name, merged string
		if err := rows.Scan(&id, &code, &barcode, &name, &merged); err != nil {
			return nil, err
		}
		it := purchaseJobItem{code: firstNonEmpty(code, id), name: name, merged: merged}
		if code != "" {
			byCode[code] = it
		}
		if barcode != "" {
			byBarcode[barcode] = it
		}
		byID[id] = it
	}
	for _, s := range skus {
		if it, ok := byCode[s]; ok {
			out[s] = it
		} else if it, ok := byBarcode[s]; ok {
			out[s] = it
		} else if it, ok := byID[s]; ok {
			out[s] = it
		}
	}
	return out, rows.Err()
}

// purchaseJobNames is the name of each vendor and location id given.
func purchaseJobNames(schema string, vendors, locations []string) map[string]string {
	out := map[string]string{}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT doctype, id, COALESCE(NULLIF(data->>'name',''), NULLIF(data->>'vendor_name',''), id)
		FROM %s.documents WHERE deleted_at IS NULL
		AND ((doctype = 'Vendor' AND id = ANY($1)) OR (doctype = 'Location' AND id = ANY($2)))`, schema), pqStringArray(vendors), pqStringArray(locations))
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var doctype, id, name string
		if rows.Scan(&doctype, &id, &name) == nil {
			out[doctype+":"+id] = name
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("purchaseJobNames: rows: %v", err)
	}
	return out
}

// purchaseJobDocID is the id of the document a choice names (by id or code),
// or "" when there is none.
func purchaseJobDocID(schema, doctype, key string) string {
	if key == "" {
		return ""
	}
	var id string
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT id FROM %s.documents WHERE doctype = $1 AND deleted_at IS NULL AND (id = $2 OR data->>'code' = $2)
		ORDER BY CASE WHEN id = $2 THEN 0 ELSE 1 END LIMIT 1`, schema), doctype, key).Scan(&id)
	return id
}

// readPurchaseJob checks the choices and every row of the file. The input's
// vendor, warehouse and store come back as document ids.
func readPurchaseJob(tenantID, schema string, in *PurchaseJobInput, r io.Reader) (*PurchaseJobPreview, error) {
	p := &PurchaseJobPreview{Rows: []PurchaseJobRow{}, Problems: []PurchaseJobProblem{}}
	bad := func(row int, col, format string, args ...interface{}) {
		if len(p.Problems) < purchaseJobMaxProblems {
			p.Problems = append(p.Problems, PurchaseJobProblem{Row: row, Column: col, Reason: fmt.Sprintf(format, args...)})
		}
	}
	in.Vendor, in.Warehouse, in.Store = strings.TrimSpace(in.Vendor), strings.TrimSpace(in.Warehouse), strings.TrimSpace(in.Store)
	if in.Vendor == "" {
		bad(0, "Vendor", "choose the vendor")
	} else if id := purchaseJobDocID(schema, "Vendor", in.Vendor); id == "" {
		bad(0, "Vendor", "%s is not a vendor", in.Vendor)
	} else {
		in.Vendor = id
	}
	if in.Warehouse == "" {
		bad(0, "Receiving warehouse", "choose where the goods are received")
	} else if id := purchaseJobDocID(schema, "Location", in.Warehouse); id == "" {
		bad(0, "Receiving warehouse", "%s is not a location", in.Warehouse)
	} else {
		in.Warehouse = id
	}
	if in.Store != "" {
		if id := purchaseJobDocID(schema, "Location", in.Store); id == "" {
			bad(0, "Store", "%s is not a location", in.Store)
		} else if id == in.Warehouse {
			bad(0, "Store", "the store is the receiving warehouse: leave Store empty")
		} else {
			in.Store = id
		}
	}

	rows, nums, err := allocRows(tenantID, r)
	if err != nil {
		return nil, err
	}
	if len(rows) < 2 {
		bad(0, "File", "the file has no rows")
		return p, nil
	}
	head := rows[0]
	cSKU, cQty := allocColumn(head, allocSKUNames...), allocColumn(head, allocQtyNames...)
	cPrice, cStore := allocColumn(head, purchaseJobPriceNames...), allocColumn(head, purchaseJobStoreQtyNames...)
	if cSKU < 0 {
		bad(0, "SKU", "the file has no SKU column")
	}
	if cQty < 0 {
		bad(0, "Qty", "the file has no Qty column")
	}
	if cSKU < 0 || cQty < 0 {
		return p, nil
	}
	if len(rows)-1 > purchaseJobMaxRows {
		bad(0, "File", "the file has more than %d rows: split it", purchaseJobMaxRows)
		return p, nil
	}

	type raw struct {
		n                    int
		sku, qty, price, sto string
	}
	var rs []raw
	var skus []string
	for i, rec := range rows[1:] {
		get := func(c int) string {
			if c >= 0 && c < len(rec) {
				return strings.TrimSpace(rec[c])
			}
			return ""
		}
		x := raw{n: nums[i+1], sku: get(cSKU), qty: get(cQty), price: get(cPrice), sto: get(cStore)}
		if x.sku == "" && x.qty == "" && x.price == "" && x.sto == "" {
			continue // a blank row
		}
		rs = append(rs, x)
		if x.sku != "" {
			skus = append(skus, x.sku)
		}
	}
	if len(rs) == 0 {
		bad(0, "File", "the file has no rows")
		return p, nil
	}
	items, err := purchaseJobItems(schema, skus)
	if err != nil {
		return nil, err
	}
	firstRow := map[string]int{}
	for _, x := range rs {
		row := PurchaseJobRow{Row: x.n, SKU: x.sku, StoreQty: -1}
		ok := true
		if x.sku == "" {
			bad(x.n, "SKU", "the SKU is empty")
			ok = false
		} else if it, found := items[x.sku]; !found {
			bad(x.n, "SKU", "no item has SKU %s", x.sku)
			ok = false
		} else if it.merged != "" {
			bad(x.n, "SKU", "%s was merged into %s: use %s", x.sku, it.merged, it.merged)
			ok = false
		} else {
			row.SKU, row.Name = it.code, it.name
			if first, dup := firstRow[it.code]; dup {
				bad(x.n, "SKU", "%s is already on row %d", x.sku, first)
				ok = false
			} else {
				firstRow[it.code] = x.n
			}
		}
		if q, isNum := purchaseJobNumber(x.qty); !isNum || q <= 0 || q != math.Trunc(q) {
			bad(x.n, "Qty", "the quantity must be a whole number above 0, not %q", x.qty)
			ok = false
		} else {
			row.Qty = int(q)
		}
		if x.price != "" {
			if v, isNum := purchaseJobNumber(x.price); !isNum || v < 0 {
				bad(x.n, "Price", "the price must be a number of 0 or more, not %q", x.price)
				ok = false
			} else {
				row.Price, row.HasPrice = round2(v), true
			}
		}
		if x.sto != "" {
			if v, isNum := purchaseJobNumber(x.sto); !isNum || v < 0 || v != math.Trunc(v) {
				bad(x.n, "Store qty", "the store quantity must be a whole number, not %q", x.sto)
				ok = false
			} else if row.Qty > 0 && int(v) > row.Qty {
				bad(x.n, "Store qty", "the store quantity %d is above the quantity %d", int(v), row.Qty)
				ok = false
			} else {
				row.StoreQty = int(v)
			}
		}
		if ok {
			p.Rows = append(p.Rows, row)
			p.Units += row.Qty
			if in.Store != "" {
				p.StoreUnits += row.toStore()
			}
		}
	}
	if in.Store == "" && cStore >= 0 {
		for _, row := range p.Rows {
			if row.StoreQty > 0 {
				bad(0, "Store", "the file has store quantities: choose the store")
				break
			}
		}
	}
	return p, nil
}

// purchaseJobKey is the file's rows and the choices, on the business day:
// the same file started twice that day opens the first job.
func purchaseJobKey(in PurchaseJobInput, rows []PurchaseJobRow) string {
	var b strings.Builder
	fmt.Fprintf(&b, "v1|%s|%s|%s|%s\n", BusinessToday(), in.Vendor, in.Warehouse, in.Store)
	for _, r := range rows {
		price := "-"
		if r.HasPrice {
			price = strconv.FormatFloat(r.Price, 'f', -1, 64)
		}
		fmt.Fprintf(&b, "%s\t%d\t%s\t%d\n", r.SKU, r.Qty, price, r.StoreQty)
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// PurchaseJobFromFile checks the file (dryRun) or starts the job: one Draft
// purchase order through the PO's own save rules. A file with any bad row
// starts nothing. Started twice, it opens the first job.
func PurchaseJobFromFile(tenantID, userID string, in PurchaseJobInput, r io.Reader, dryRun bool) (*PurchaseJobPreview, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	p, err := readPurchaseJob(tenantID, schema, &in, r)
	if err != nil {
		return nil, err
	}
	if dryRun {
		// Check runs the PO's own save rules too (tax setup, the location's
		// state, the form's fields), so Start is never refused after a
		// clean Check. No number is drawn.
		if len(p.Problems) == 0 {
			if _, err := buildPurchaseJobPO(tenantID, in, p.Rows, "PREVIEW"); err != nil {
				var ve *ValidationError
				if !errors.As(err, &ve) {
					return nil, err
				}
				p.Problems = append(p.Problems, purchaseJobPOProblem(p.Rows, ve.Message))
			}
		}
		return p, nil
	}
	if len(p.Problems) > 0 {
		return p, purchaseJobErr("GLOBAL-0002", "Fix the %d problem(s) in the file first.", len(p.Problems))
	}
	key := purchaseJobKey(in, p.Rows)
	if id := purchaseJobIDByKey(schema, key); id != "" {
		p.Job, p.Existing = &PurchaseJob{ID: id}, true
		return p, nil
	}
	jobID := "PJ-" + strings.ToUpper(key[:10])

	poID, err := GenerateSequence(tenantID, "PO", in.Warehouse, documentFinancialYear(time.Now()))
	if err != nil {
		return nil, err
	}
	po, err := buildPurchaseJobPO(tenantID, in, p.Rows, poID)
	if err != nil {
		return nil, err
	}
	po["purchase_job_id"] = jobID // set by the system, after the form rules
	poJSON, _ := json.Marshal(po)
	linesJSON, _ := json.Marshal(p.Rows)

	tx, err := db.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(fmt.Sprintf(`INSERT INTO %s.purchase_jobs (id, request_key, vendor, warehouse, store, po_id, file_name, lines, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) ON CONFLICT DO NOTHING`, schema),
		jobID, key, in.Vendor, in.Warehouse, in.Store, poID, truncateRunes(strings.TrimSpace(in.FileName), 200), string(linesJSON), userID)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 { // started at the same moment elsewhere
		_ = tx.Rollback()
		if id := purchaseJobIDByKey(schema, key); id != "" {
			p.Job, p.Existing = &PurchaseJob{ID: id}, true
			return p, nil
		}
		return nil, purchaseJobErr("GLOBAL-0003", "This job was just started: open it from the list.")
	}
	if _, err := tx.Exec(fmt.Sprintf(`INSERT INTO %s.documents (id, doctype, data, status, created_by) VALUES ($1, 'PurchaseOrder', $2, 'Draft', $3)`, schema),
		poID, poJSON, userID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	LogAuditEvent(tenantID, userID, "PURCHASE_JOB_STARTED", "SUCCESS", fmt.Sprintf("Job %s: draft PO %s to %s, %d line(s), %d unit(s)", jobID, poID, in.Warehouse, len(p.Rows), p.Units))
	p.Job = &PurchaseJob{ID: jobID, POID: poID}
	return p, nil
}

// buildPurchaseJobPO is the Draft PO the job saves, through the PO's own
// rules: vendor agreement prices, the location's state, place of supply, the
// form's fields and the totals with their tax.
func buildPurchaseJobPO(tenantID string, in PurchaseJobInput, rows []PurchaseJobRow, poID string) (map[string]interface{}, error) {
	pl := make([]proposalPOLine, len(rows))
	for i, row := range rows {
		cost := row.Price
		if !row.HasPrice {
			cost = quoteCostRupees(tenantID, row.SKU)
		}
		pl[i] = proposalPOLine{SKU: row.SKU, Qty: row.Qty, Cost: cost}
	}
	itemsJSON, total, err := PriceProposalPOLines(tenantID, in.Vendor, pl)
	if err != nil {
		return nil, err
	}
	po := map[string]interface{}{
		"code": poID, "po_number": poID, "vendor": in.Vendor, "vendor_id": in.Vendor, "location": in.Warehouse,
		"target_warehouse": in.Warehouse, "items": itemsJSON, "total_amount": round2(total), "gst_mode": GSTModeExclusive, "status": "Draft",
	}
	if err := RequirePOStoreState(tenantID, po); err != nil {
		return nil, err
	}
	ApplyPlaceOfSupply(tenantID, po)
	if err := ValidateDocument(tenantID, "PurchaseOrder", po); err != nil {
		return nil, err
	}
	if err := ApplyPurchaseOrderTotals(tenantID, po); err != nil {
		return nil, err
	}
	return po, nil
}

// purchaseJobPOProblem names the row a PO rule refused, when its message
// quotes a row's SKU; otherwise it is the file's as a whole.
func purchaseJobPOProblem(rows []PurchaseJobRow, msg string) PurchaseJobProblem {
	for _, r := range rows {
		if strings.Contains(msg, "'"+r.SKU+"'") || strings.Contains(msg, `"`+r.SKU+`"`) {
			return PurchaseJobProblem{Row: r.Row, Column: "SKU", Reason: msg}
		}
	}
	return PurchaseJobProblem{Row: 0, Column: "Purchase order", Reason: msg}
}

func purchaseJobIDByKey(schema, key string) string {
	var id string
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT id FROM %s.purchase_jobs WHERE request_key = $1`, schema), key).Scan(&id)
	return id
}

const purchaseJobColumns = `id, vendor, warehouse, store, po_id, file_name, lines, created_by, created_at`

func scanPurchaseJob(sc interface{ Scan(...interface{}) error }) (*PurchaseJob, error) {
	j := &PurchaseJob{}
	var lines []byte
	if err := sc.Scan(&j.ID, &j.Vendor, &j.Warehouse, &j.Store, &j.POID, &j.FileName, &lines, &j.CreatedBy, &j.CreatedAt); err != nil {
		return nil, err
	}
	_ = json.Unmarshal(lines, &j.Lines)
	for _, l := range j.Lines {
		j.Units += l.Qty
		if j.Store != "" {
			j.StoreUnits += l.toStore()
		}
	}
	return j, nil
}

// nameJobs fills the vendor, warehouse and store names in one read.
func nameJobs(schema string, jobs []*PurchaseJob) {
	var vendors, locs []string
	for _, j := range jobs {
		vendors = append(vendors, j.Vendor)
		locs = append(locs, j.Warehouse)
		if j.Store != "" {
			locs = append(locs, j.Store)
		}
	}
	names := purchaseJobNames(schema, vendors, locs)
	for _, j := range jobs {
		j.VendorName = firstNonEmpty(names["Vendor:"+j.Vendor], j.Vendor)
		j.WarehouseName = firstNonEmpty(names["Location:"+j.Warehouse], j.Warehouse)
		if j.Store != "" {
			j.StoreName = firstNonEmpty(names["Location:"+j.Store], j.Store)
		}
	}
}

// ListPurchaseJobs is the list page: newest first, each with its PO's and
// its transfer's status.
func ListPurchaseJobs(tenantID string) ([]*PurchaseJob, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT %s FROM %s.purchase_jobs ORDER BY created_at DESC, id LIMIT %d`, purchaseJobColumns, schema, purchaseJobListLimit))
	if err != nil {
		return nil, err
	}
	jobs := []*PurchaseJob{}
	for rows.Next() {
		j, err := scanPurchaseJob(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		j.Lines = nil
		jobs = append(jobs, j)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(jobs) == 0 {
		return jobs, err
	}
	nameJobs(schema, jobs)
	var poIDs, jobIDs []string
	for _, j := range jobs {
		poIDs, jobIDs = append(poIDs, j.POID), append(jobIDs, j.ID)
	}
	type st struct{ number, status string }
	pos := map[string]st{}
	if prow, err := db.DB.Query(fmt.Sprintf(`SELECT id, COALESCE(data->>'po_number', id), COALESCE(status,'') FROM %s.documents
		WHERE doctype = 'PurchaseOrder' AND deleted_at IS NULL AND id = ANY($1)`, schema), pqStringArray(poIDs)); err == nil {
		for prow.Next() {
			var id string
			var s st
			if prow.Scan(&id, &s.number, &s.status) == nil {
				pos[id] = s
			}
		}
		if err := prow.Err(); err != nil {
			return nil, err
		}
		prow.Close()
	}
	tos := map[string]string{}
	if trow, err := db.DB.Query(fmt.Sprintf(`SELECT data->>'allocation_run_id', COALESCE(status,'') FROM %s.documents
		WHERE doctype = 'TransferOrder' AND deleted_at IS NULL AND split_part(data->>'allocation_run_id', '/', 1) = ANY($1) ORDER BY created_at`, schema), pqStringArray(jobIDs)); err == nil {
		for trow.Next() {
			var id, status string
			if trow.Scan(&id, &status) == nil {
				tos[strings.SplitN(id, "/", 2)[0]] = status // the latest wave
			}
		}
		if err := trow.Err(); err != nil {
			return nil, err
		}
		trow.Close()
	}
	for _, j := range jobs {
		if s, ok := pos[j.POID]; ok {
			j.PONumber, j.POStatus = s.number, s.status
		} else {
			j.PONumber, j.POStatus = j.POID, "Deleted"
		}
		j.TransferStatus = tos[j.ID]
	}
	return jobs, nil
}

func loadPurchaseJob(schema, id string) (*PurchaseJob, error) {
	j, err := scanPurchaseJob(db.DB.QueryRow(fmt.Sprintf(`SELECT %s FROM %s.purchase_jobs WHERE id = $1`, purchaseJobColumns, schema), strings.TrimSpace(id)))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, purchaseJobErr("GLOBAL-0004", "Job %s was not found.", id)
	}
	return j, err
}

// purchaseJobInStock is, per SKU, the units of this PO that its goods receipts
// have put into stock, and the receipts themselves.
func purchaseJobInStock(tenantID, schema, poID string) (map[string]int, []PurchaseJobDoc, error) {
	ids, err := PurchaseOrderReceipts(tenantID, poID)
	if err != nil || len(ids) == 0 {
		return map[string]int{}, nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT id, COALESCE(status,''), data FROM %s.documents WHERE doctype = 'GRN' AND id = ANY($1) ORDER BY created_at, id`, schema), pqStringArray(ids))
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	in := map[string]int{}
	var docs []PurchaseJobDoc
	for rows.Next() {
		var id, status string
		var raw []byte
		if err := rows.Scan(&id, &status, &raw); err != nil {
			return nil, nil, err
		}
		data := map[string]interface{}{}
		_ = json.Unmarshal(raw, &data)
		docs = append(docs, PurchaseJobDoc{ID: id, Number: firstNonEmpty(str(data, "code"), str(data, "grn_number"), id), Status: status})
		if !grnStockIn(data, status) {
			continue
		}
		var lines []grnReceivedLine
		_ = json.Unmarshal([]byte(str(data, "received_items")), &lines)
		head := str(data, "po_id")
		for _, l := range lines {
			if l.POID == poID || (l.POID == "" && head == poID) {
				in[l.Sku] += int(math.Round(l.derivedAcceptedQty()))
			}
		}
	}
	return in, docs, rows.Err()
}

// purchaseJobTransfer is one of the job's transfers to the store. A job
// sends in waves (481.1b): units received after a transfer was made go on a
// later one, whose allocation run is the job's id + "/2", "/3"...
type purchaseJobTransfer struct {
	doc   PurchaseJobDoc
	units int
	skus  map[string]int
}

// live is a transfer that still carries its units: a cancelled or rejected
// one gives them back to the job.
func (t purchaseJobTransfer) live() bool {
	s := strings.ToLower(t.doc.Status)
	return s != "cancelled" && s != "rejected"
}

// purchaseJobRunMatch picks the job's own allocation runs: the first wave is
// the job's id, a later one the id + "/n" (job ids never hold a "/").
const purchaseJobRunMatch = `split_part(data->>'allocation_run_id', '/', 1) = $1`

func purchaseJobTransfers(schema, jobID string) ([]purchaseJobTransfer, error) {
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT id, COALESCE(data->>'transfer_number', id), COALESCE(status,''), COALESCE(data->>'items','') FROM %s.documents
		WHERE doctype = 'TransferOrder' AND deleted_at IS NULL AND `+purchaseJobRunMatch+` ORDER BY created_at, id`, schema), jobID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []purchaseJobTransfer
	for rows.Next() {
		t := purchaseJobTransfer{skus: map[string]int{}}
		var items string
		if err := rows.Scan(&t.doc.ID, &t.doc.Number, &t.doc.Status, &items); err != nil {
			return nil, err
		}
		if ls, perr := parseTransferItems(items); perr == nil {
			for _, l := range ls {
				if !l.Cancelled {
					t.units += l.Qty
					t.skus[l.Sku] += l.Qty
				}
			}
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// purchaseJobAllocated is, per SKU, the units already on the job's live
// transfers.
func purchaseJobAllocated(tos []purchaseJobTransfer) map[string]int {
	out := map[string]int{}
	for _, t := range tos {
		if t.live() {
			for sku, q := range t.skus {
				out[sku] += q
			}
		}
	}
	return out
}

// purchaseJobToSend is, per line, the store's units in stock now that no
// live transfer carries yet.
func purchaseJobToSend(lines []PurchaseJobRow, inStock, allocated map[string]int) map[string]int {
	out := map[string]int{}
	for _, l := range lines {
		if q := minInt(l.toStore(), inStock[l.SKU]) - allocated[l.SKU]; q > 0 {
			out[l.SKU] = q
		}
	}
	return out
}

// purchaseJobPOWaiting are the PO states before it is approved; stopped are
// the ones it never goes on from.
var (
	purchaseJobPOWaiting = map[string]bool{"draft": true, "pending approval": true, "submitted": true, "pending": true}
	purchaseJobPOStopped = map[string]bool{"cancelled": true, "rejected": true, "deleted": true}
	purchaseJobPOFull    = map[string]bool{"received": true, "closed": true, "short closed": true, "completed": true}
	purchaseJobTOSent    = map[string]bool{"dispatched": true, "in transit": true, "partially received": true, "received": true, "closed": true}
)

// GetPurchaseJob is the job's own page: its steps, read from the documents.
func GetPurchaseJob(tenantID, id string) (*PurchaseJob, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	j, err := loadPurchaseJob(schema, id)
	if err != nil {
		return nil, err
	}
	nameJobs(schema, []*PurchaseJob{j})

	po, poStatus, err := fetchDocData(tenantID, "PurchaseOrder", j.POID)
	if errors.Is(err, sql.ErrNoRows) {
		poStatus, err = "Deleted", nil
	}
	if err != nil {
		return nil, err
	}
	j.PONumber, j.POStatus = firstNonEmpty(str(po, "po_number"), j.POID), poStatus
	ordered := 0
	if lines, perr := parsePOLineMaps(str(po, "items")); perr == nil {
		for _, l := range lines {
			ordered += int(math.Round(numFromInterface(l["qty"])))
		}
	}
	if ordered == 0 {
		ordered = j.Units
	}
	ps := strings.ToLower(poStatus)
	stopped := purchaseJobPOStopped[ps]
	approved := !stopped && !purchaseJobPOWaiting[ps]

	step1 := PurchaseJobStep{Key: "po", Title: "Purchase order", Status: poStatus, Done: approved,
		Qty: fmt.Sprintf("%d units", ordered), Owner: "Buyer, then the approver",
		Docs: []PurchaseJobDoc{{ID: j.POID, Number: j.PONumber, Status: poStatus}}}
	if !stopped {
		step1.Action = "po"
	}

	inStock, grns, err := purchaseJobInStock(tenantID, schema, j.POID)
	if err != nil {
		return nil, err
	}
	received := 0
	for _, q := range inStock {
		received += q
	}
	step2 := PurchaseJobStep{Key: "receive", Title: "Receive at " + j.WarehouseName, Owner: "Warehouse · " + j.WarehouseName,
		Qty: fmt.Sprintf("%d of %d units", received, ordered), Docs: grns}
	switch {
	case stopped:
		step2.Status = "Stopped"
	case received >= ordered || purchaseJobPOFull[ps]:
		step2.Status, step2.Done = "Received", true
	case received > 0:
		step2.Status = "Part received"
	case len(grns) > 0:
		step2.Status = "Receipt not posted"
	default:
		step2.Status = "Waiting"
	}
	if approved && !step2.Done {
		step2.Action = "receive"
	}
	j.Steps = []PurchaseJobStep{step1, step2}

	if j.Store != "" {
		tos, err := purchaseJobTransfers(schema, j.ID)
		if err != nil {
			return nil, err
		}
		send := PurchaseJobStep{Key: "transfer", Title: "Send to " + j.StoreName, Owner: "Warehouse · " + j.WarehouseName}
		recv := PurchaseJobStep{Key: "store", Title: "Receive at " + j.StoreName, Owner: "Store · " + j.StoreName}
		ready := purchaseJobSendable(j.Lines, inStock)
		var live []purchaseJobTransfer
		for _, t := range tos {
			if t.live() {
				live = append(live, t)
			}
		}
		allocated, sentUnits, gotUnits, unsent, onTheWay, part := purchaseJobAllocated(tos), 0, 0, false, false, false
		for _, t := range live {
			ts := strings.ToLower(t.doc.Status)
			sentUnits += t.units
			switch {
			case ts == "received" || ts == "closed":
				gotUnits += t.units
			case ts == "partially received":
				part = true
			case purchaseJobTOSent[ts]:
				onTheWay = true
			default:
				unsent = true
			}
		}
		more := 0
		for _, q := range purchaseJobToSend(j.Lines, inStock, allocated) {
			more += q
		}
		switch {
		case len(tos) == 0 && stopped:
			send.Status, recv.Status = "Stopped", "Stopped"
			send.Qty = fmt.Sprintf("%d units planned", j.StoreUnits)
		case len(tos) == 0:
			send.Status, recv.Status = "Not made", "Waiting"
			send.Qty = fmt.Sprintf("%d of %d units ready", ready, j.StoreUnits)
			if ready > 0 {
				send.Action = "make-transfer"
			}
		default:
			// Every wave is listed; the step reads as its latest one.
			for _, t := range tos {
				send.Docs = append(send.Docs, t.doc)
			}
			for _, t := range live {
				recv.Docs = append(recv.Docs, t.doc)
			}
			send.Status = tos[len(tos)-1].doc.Status
			send.Qty = fmt.Sprintf("%d of %d units", sentUnits, j.StoreUnits)
			if more > 0 {
				send.Qty += fmt.Sprintf(" · %d ready", more)
			}
			if short := j.StoreUnits - sentUnits - more; short > 0 && (stopped || purchaseJobPOFull[ps]) {
				send.Qty += fmt.Sprintf(" · %d short", short)
			}
			// Done: every unit received so far is on a sent transfer. More
			// units received later reopen it.
			send.Done = len(live) > 0 && more == 0 && !unsent
			switch {
			case more > 0:
				send.Action = "make-transfer"
			case unsent:
				send.Action = "transfers"
			}
			recv.Qty = fmt.Sprintf("%d of %d units", gotUnits, sentUnits)
			switch {
			case len(live) == 0:
				recv.Status = "Stopped"
			case part:
				recv.Status, recv.Action = "Part received", "transfers"
			case onTheWay:
				recv.Status, recv.Action = "On the way", "transfers"
			case gotUnits > 0 && gotUnits == sentUnits:
				recv.Status, recv.Done = "Received", send.Done
			default:
				recv.Status = "Waiting"
			}
		}
		j.Steps = append(j.Steps, send, recv)
	}
	for _, s := range j.Steps {
		if !s.Done {
			j.Next = s.Title + " · " + s.Owner
			break
		}
	}
	return j, nil
}

// purchaseJobSendable is how many of the store's units are in stock now.
func purchaseJobSendable(lines []PurchaseJobRow, inStock map[string]int) int {
	n := 0
	for _, l := range lines {
		n += minInt(l.toStore(), inStock[l.SKU])
	}
	return n
}

// MakePurchaseJobTransfer makes the Draft transfer from the receiving
// warehouse to the store: each line's store share, as far as its receipts
// have put it into stock. It goes through the store allocation run under the
// job's id, so it is made once; the warehouse dispatches it on Stock
// Movement, through the ordinary transfer approval.
func MakePurchaseJobTransfer(tenantID, userID, id string) (*PurchaseJob, error) {
	purchaseJobTransferMu.Lock()
	defer purchaseJobTransferMu.Unlock()
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	j, err := loadPurchaseJob(schema, id)
	if err != nil {
		return nil, err
	}
	if j.Store == "" {
		return nil, purchaseJobErr("GLOBAL-0002", "Job %s has no store to send to.", j.ID)
	}
	tos, err := purchaseJobTransfers(schema, j.ID)
	if err != nil {
		return nil, err
	}
	inStock, _, err := purchaseJobInStock(tenantID, schema, j.POID)
	if err != nil {
		return nil, err
	}
	// 481.1b: only the units no live transfer carries yet, so a second
	// receipt, or a cancelled transfer's units, go on a new wave.
	toSend := purchaseJobToSend(j.Lines, inStock, purchaseJobAllocated(tos))
	var b strings.Builder
	b.WriteString("store,sku,qty\n")
	lines := append([]PurchaseJobRow(nil), j.Lines...)
	sort.SliceStable(lines, func(a, c int) bool { return lines[a].SKU < lines[c].SKU })
	units := 0
	for _, l := range lines {
		if q := toSend[l.SKU]; q > 0 {
			fmt.Fprintf(&b, "%s,%s,%d\n", purchaseJobCSVCell(j.Store), purchaseJobCSVCell(l.SKU), q)
			units += q
		}
	}
	if units == 0 && len(tos) > 0 {
		return GetPurchaseJob(tenantID, j.ID) // all already on a transfer: show it
	}
	if units == 0 {
		return nil, purchaseJobErr("GLOBAL-0002", "Nothing for %s is in stock yet: receive the goods first.", j.Store)
	}
	// A wave's run id is never reused, even after its transfer was deleted:
	// the allocation run refuses an id it has seen.
	var waves int
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(DISTINCT data->>'allocation_run_id') FROM %s.documents WHERE doctype = 'TransferOrder' AND `+purchaseJobRunMatch, schema), j.ID).Scan(&waves); err != nil {
		return nil, err
	}
	runID := j.ID
	if waves > 0 {
		runID = fmt.Sprintf("%s/%d", j.ID, waves+1)
	}
	res, err := RunStoreAllocation(tenantID, AllocationRequest{RunID: runID, FromWarehouse: j.Warehouse}, strings.NewReader(b.String()), userID, false)
	if err != nil {
		return nil, err
	}
	if len(res.Errors) > 0 {
		return nil, purchaseJobErr("GLOBAL-0002", "Row %d: %s", res.Errors[0].RowNumber, res.Errors[0].Message)
	}
	LogAuditEvent(tenantID, userID, "PURCHASE_JOB_TRANSFER", "SUCCESS", fmt.Sprintf("Job %s: draft transfer %s from %s to %s, %d unit(s)",
		j.ID, strings.Join(res.Created, ","), j.Warehouse, j.Store, units))
	return GetPurchaseJob(tenantID, j.ID)
}

// purchaseJobCSVCell quotes a value for the allocation file when it needs it.
func purchaseJobCSVCell(s string) string {
	if strings.ContainsAny(s, ",\"\n\r") {
		return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
	}
	return s
}
