package engines

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"wholeops_erp/db"
)

// Item 370.10 (ask 449): "Try it" on the guided setup. A blank client checks,
// before the first real one, that a purchase order, a goods receipt and a sale
// can be made: each is built from the client's own first store, vendor, item
// and customer, the way the screens fill it, and run through ValidateDocument -
// the check every save, import and bulk edit passes. Nothing is saved, no
// number is used and no stock or ledger line is written.
//
// A mandatory field the sample leaves blank is filled as a person would: a
// Link with the client's first record of that kind, a Select with its first
// choice, a number with 1, a date with today. So a result is about setup, not
// about a field the form would ask for: a store with no state, a vendor with
// no GSTIN, a master that is not there yet.

// Setup try states.
const (
	SetupTryOK      = "ok"
	SetupTryRefused = "refused"
	SetupTryWaiting = "waiting"
)

// SetupTry is one sample document's result.
type SetupTry struct {
	ID      string `json:"id"` // po, grn, sale
	Label   string `json:"label"`
	State   string `json:"state"`
	Detail  string `json:"detail,omitempty"`
	Code    string `json:"code,omitempty"`    // the refusal's error code
	Doctype string `json:"doctype,omitempty"` // the master to add, when waiting on one
	View    string `json:"view,omitempty"`    // the screen to open, when waiting on a document
}

// setupTryWait is a sample that cannot be built yet: a master or document
// it needs is not there.
type setupTryWait struct {
	doctype, view, detail string
}

func (w *setupTryWait) Error() string { return w.detail }

// TrySampleTransactions runs a sample purchase order, goods receipt and sale
// through ValidateDocument without saving anything.
func TrySampleTransactions(tenantID string) ([]SetupTry, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	t := &setupTrier{tenantID: tenantID, schema: schema, today: BusinessToday()}
	return []SetupTry{
		t.run("po", "Purchase order", "PurchaseOrder", t.samplePO),
		t.run("grn", "Goods receipt", "GRN", t.sampleGRN),
		t.run("sale", "Sale invoice", "SalesInvoice", t.sampleSale),
	}, nil
}

type setupTrier struct {
	tenantID, schema, today string
}

func (t *setupTrier) run(id, label, doctype string, build func() (map[string]interface{}, error)) SetupTry {
	res := SetupTry{ID: id, Label: label}
	doc, err := build()
	if err == nil {
		err = t.fillMandatory(doctype, doc)
	}
	var wait *setupTryWait
	if errors.As(err, &wait) {
		res.State, res.Detail, res.Doctype, res.View = SetupTryWaiting, wait.detail, wait.doctype, wait.view
		return res
	}
	if err == nil {
		err = ValidateDocument(t.tenantID, doctype, doc)
	}
	if err != nil {
		res.State, res.Detail = SetupTryRefused, err.Error()
		if po, _ := doc["po_id"].(string); po != "" { // the receipt names the PO it was tried against
			res.Detail = "Against " + po + ": " + res.Detail
		}
		var ve *ValidationError
		if errors.As(err, &ve) {
			res.Code = ve.Code
		}
		return res
	}
	res.State = SetupTryOK
	return res
}

// first is the oldest live record of doctype, "" when there is none.
func (t *setupTrier) first(doctype string) (string, error) {
	var id string
	err := db.DB.QueryRow(fmt.Sprintf(`SELECT id FROM %s.documents
		WHERE doctype = $1 AND deleted_at IS NULL AND COALESCE(data->>'status', '') NOT IN ('Inactive', 'Cancelled', 'Closed')
		ORDER BY created_at, id LIMIT 1`, t.schema), doctype).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// need is the first live record of doctype, or a wait naming it.
func (t *setupTrier) need(doctype string) (string, error) {
	id, err := t.first(doctype)
	if err != nil || id != "" {
		return id, err
	}
	return "", &setupTryWait{doctype: doctype, detail: "No " + setupTryLabel(doctype) + " yet"}
}

func sampleLines(item string, withRate bool) string {
	line := map[string]interface{}{"sku": item, "qty": 1}
	if withRate {
		line["rate"] = 100
	}
	b, _ := json.Marshal([]interface{}{line})
	return string(b)
}

func (t *setupTrier) samplePO() (map[string]interface{}, error) {
	store, err := t.need("Location")
	if err != nil {
		return nil, err
	}
	vendor, err := t.need("Vendor")
	if err != nil {
		return nil, err
	}
	item, err := t.need("Item")
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{"code": "TRY-PO", "po_number": "TRY-PO", "vendor": vendor, "vendor_id": vendor,
		"target_warehouse": store, "location": store, "items": sampleLines(item, true), "total_amount": 100,
		"status": "Draft", "order_date": t.today}, nil
}

// sampleGRN receives against the client's newest open purchase order: a
// receipt names a saved one, and the sample PO above is never saved.
func (t *setupTrier) sampleGRN() (map[string]interface{}, error) {
	var po, vendor, store, items string
	err := db.DB.QueryRow(fmt.Sprintf(`SELECT id, COALESCE(data->>'vendor', ''), COALESCE(NULLIF(data->>'location', ''), data->>'target_warehouse', ''),
		COALESCE(data->>'items', '')
		FROM %s.documents WHERE doctype = 'PurchaseOrder' AND deleted_at IS NULL
		AND COALESCE(data->>'status', '') NOT IN ('Cancelled', 'Closed')
		ORDER BY created_at DESC, id DESC LIMIT 1`, t.schema)).Scan(&po, &vendor, &store, &items)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, &setupTryWait{view: "purchase-orders", detail: "No purchase order yet"}
	}
	if err != nil {
		return nil, err
	}
	item := firstLineSKU(items)
	if item == "" {
		if item, err = t.need("Item"); err != nil {
			return nil, err
		}
	}
	return map[string]interface{}{"code": "TRY-GRN", "po_id": po, "vendor": vendor, "location": store,
		"received_items": sampleLines(item, false), "status": "Pending", "received_date": t.today}, nil
}

func firstLineSKU(items string) string {
	var lines []map[string]interface{}
	if json.Unmarshal([]byte(items), &lines) != nil {
		return ""
	}
	for _, l := range lines {
		for _, k := range []string{"sku", "item", "item_code"} {
			if v := strings.TrimSpace(fmt.Sprint(orBlank(l[k]))); v != "" {
				return v
			}
		}
	}
	return ""
}

func (t *setupTrier) sampleSale() (map[string]interface{}, error) {
	store, err := t.need("Location")
	if err != nil {
		return nil, err
	}
	item, err := t.need("Item")
	if err != nil {
		return nil, err
	}
	customer, err := t.first("Customer") // a walk-in sale names none
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{"invoice_number": "TRY-SI", "customer": customer, "customer_id": customer, "location": store,
		"invoice_date": t.today, "status": "Draft", "items": sampleLines(item, true), "taxable_amount": 100, "total_amount": 100}, nil
}

// fillMandatory fills each mandatory field the sample left blank, as a
// person on the form would.
func (t *setupTrier) fillMandatory(doctype string, doc map[string]interface{}) error {
	fields, err := GetDocTypeMeta(t.tenantID, doctype)
	if err != nil {
		return err
	}
	for _, f := range fields {
		if !f.Mandatory || f.Fieldname == "id" || strings.TrimSpace(fmt.Sprint(orBlank(doc[f.Fieldname]))) != "" {
			continue
		}
		switch f.Fieldtype {
		case "Link":
			target := strings.TrimSpace(f.Options)
			if target == "" {
				continue
			}
			id, err := t.need(target)
			if err != nil {
				return err
			}
			doc[f.Fieldname] = id
		case "Select":
			for _, o := range strings.FieldsFunc(f.Options, func(r rune) bool { return r == ',' || r == '\n' }) {
				if o = strings.TrimSpace(o); o != "" {
					doc[f.Fieldname] = o
					break
				}
			}
		case "Int", "Float", "Number", "Currency", "Percent":
			doc[f.Fieldname] = 1
		case "Date":
			doc[f.Fieldname] = t.today
		case "Datetime":
			doc[f.Fieldname] = t.today + "T00:00:00Z"
		case "Check":
			doc[f.Fieldname] = "1"
		default:
			doc[f.Fieldname] = "TRY"
		}
	}
	return nil
}

// setupTryLabel is a master's plain name for "No ... yet": a Location is a store.
func setupTryLabel(doctype string) string {
	if doctype == "Location" {
		return "store"
	}
	return strings.ToLower(apiDoctypeLabel(doctype))
}
