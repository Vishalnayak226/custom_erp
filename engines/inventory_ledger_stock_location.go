package engines

import (
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Ask 459.3 (user, 2026-12-05: "location & store bifurcation", on the Stock
// Ledger whose Location column showed the store). A ledger line's
// warehouse_id is its store; stock_location is where in that store the
// movement went into (qty > 0) or came out of (qty < 0): Main, Inward,
// In-Transit, QC Hold, Damage, Purchase Return. insertStockLedgerEntry fills
// it on every new line by ledgerStockLocation, and the 459.4 Heal fills
// older lines by the same rule, so both read alike.

// builtinLocationByBucket is the seeded location of each built-in bucket
// (migrations_stage85_2_stock_locations.sql); their codes never change.
var builtinLocationByBucket = map[string]string{
	"available": "MAIN", "inward": "INWARD", "in_transit": "INTRANSIT", "qc_hold": "QCHOLD",
	"damaged": "DAMAGE", "hold_qty": "ONHOLD", "rtv": "PURCHRET",
}

// ledgerStatusBucket is the bucket a ledger line's condition names, "" for
// Good (the transaction's own rule decides) and for a state that is not a
// place in the store (Lost, With party).
func ledgerStatusBucket(status string) (bucket string, known bool) {
	s := strings.NewReplacer("-", "", " ", "", "_", "").Replace(strings.ToLower(strings.TrimSpace(status)))
	switch s {
	case "":
		return "", true
	case "good", "available", "sellable", "main":
		return "", true
	case "qchold", "qc", "quarantine":
		return "qc_hold", true
	case "damaged", "damage":
		return "damaged", true
	case "rtv", "purchasereturn":
		return "rtv", true
	case "intransit":
		return "in_transit", true
	case "inward":
		return "inward", true
	}
	return "", false
}

// ledgerTxnRule is the Stock Locations › Transactions row a voucher follows,
// its side (true = To) and the document field that can override it (106.5).
func ledgerTxnRule(voucherType string, qty float64) (txn string, to bool, field string) {
	switch voucherType {
	case "GRN":
		return "Goods Receipt", true, "stock_to"
	case "POSInvoice", "POSCart", "POSSale":
		return "POS Sale", false, "stock_from"
	case "SalesReturn":
		return "Sales Return", true, "stock_to"
	case "PurchaseReturn":
		return "Purchase Return", false, "stock_from"
	case "TransferOrder":
		if qty < 0 {
			return "Transfer Out", false, ""
		}
		return "Transfer In", true, ""
	}
	return "", false, ""
}

// ledgerStockLocation is the stock location code of one ledger line, "" when
// the line moves nothing inside a store (a bin move, an owner tag) or names a
// state that is not a place (Lost, With party).
func ledgerStockLocation(q rowQueryer, schema string, e StockLedgerEntry) string {
	status := e.ToStatus
	if e.Qty < 0 {
		status = e.FromStatus
	}
	bucket, known := ledgerStatusBucket(status)
	if !known {
		return ""
	}
	if bucket != "" {
		return builtinLocationByBucket[bucket]
	}
	if e.Qty == 0 {
		return ""
	}
	txn, to, field := ledgerTxnRule(e.VoucherType, e.Qty)
	if txn == "" {
		return "MAIN"
	}
	// The lines of one voucher share the answer: read it once.
	key := fmt.Sprintf("%s|%s|%s|%s|%t", schema, e.VoucherType, e.VoucherID, e.WarehouseID, to)
	ledgerLocMemo.Lock()
	if ledgerLocMemo.key == key && time.Since(ledgerLocMemo.at) < 10*time.Second {
		code := ledgerLocMemo.code
		ledgerLocMemo.Unlock()
		return code
	}
	ledgerLocMemo.Unlock()
	code := ledgerTxnLocation(q, schema, e, txn, to, field)
	ledgerLocMemo.Lock()
	ledgerLocMemo.key, ledgerLocMemo.code, ledgerLocMemo.at = key, code, time.Now()
	ledgerLocMemo.Unlock()
	return code
}

var ledgerLocMemo struct {
	sync.Mutex
	key, code string
	at        time.Time
}

// ledgerTxnLocation is where a transaction's rule put the line: the
// document's own choice (106.5), else the client's setting, else Main.
func ledgerTxnLocation(q rowQueryer, schema string, e StockLedgerEntry, txn string, to bool, field string) string {
	code := ""
	if field != "" && e.VoucherID != "" {
		var v sql.NullString
		_ = q.QueryRow(fmt.Sprintf(`SELECT data->>$2 FROM %s.documents WHERE id = $1 LIMIT 1`, schema), e.VoucherID, field).Scan(&v)
		code = stockOverride(txn, !to, []string{v.String})
	}
	if code == "" {
		var from, toCode sql.NullString
		_ = q.QueryRow(fmt.Sprintf(`SELECT from_location, to_location FROM %s.stock_location_defaults WHERE txn_type = $1`, schema), txn).Scan(&from, &toCode)
		code = from.String
		if to {
			code = toCode.String
		}
	}
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" || code == "MAIN" {
		return "MAIN"
	}
	// The engines move stock to (or take it from) a location only where the
	// store uses it; anywhere else the line stayed in Main.
	if storeLocationFor(schema, e.WarehouseID, code) == nil {
		return "MAIN"
	}
	return code
}
