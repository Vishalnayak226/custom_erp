package engines

import (
	"fmt"
	"strconv"
	"strings"

	"wholeops_erp/db"
)

// Item 368.1: barcode length per client and per category. A long EAN-13
// runs past the fold of a small tail tag, so a client can generate shorter
// codes, and a category can set its own length (Earrings 6, everything else
// 8). The length comes from the Item's category, then that category's
// parents (nearest wins), then the Item's Product Type (368.2: on minn
// "Earring" is a product type, not a category), then the client's Barcode
// length setting, then 13.
//
// Every length draws from the one PIMBarcodeSeq counter, so a short code and
// an EAN-13 never share a number:
//   - 13: "020" + 9-digit counter + GS1 check digit (GenerateEANBarcode).
//   - 8:  "2" + 6-digit counter + GS1 check digit - EAN-8 in GS1's
//     internal-use range, so ValidateBarcodeCheckDigit accepts it.
//   - 6:  the 6-digit counter, no check digit.
// Short codes stop at counter 999999; past that the client must go back to
// 13. Receipt-date barcodes (GenerateDatedEANBarcode) stay 13 digits.

const (
	barcodeLengthSetting = "inventory.barcode_length"

	BarcodeLengthEAN13 = 13
	BarcodeLengthEAN8  = 8
	BarcodeLengthShort = 6

	shortBarcodeMaxSeq      = 999999
	barcodeCategoryMaxDepth = 32 // the same guard the category attribute rules use
	barcodeGenerateTries    = 20
)

// barcodeLengthFrom reads a setting or Category value; 0 when it names no
// length ("Default", blank or anything else), so the caller looks further up.
func barcodeLengthFrom(v string) int {
	switch strings.TrimSpace(v) {
	case "13":
		return BarcodeLengthEAN13
	case "8":
		return BarcodeLengthEAN8
	case "6":
		return BarcodeLengthShort
	}
	return 0
}

// clientBarcodeLength is the client's Barcode length setting, 13 when unset.
func clientBarcodeLength(schema string) int {
	if n := barcodeLengthFrom(GetSettingStringForSchema(schema, barcodeLengthSetting)); n > 0 {
		return n
	}
	return BarcodeLengthEAN13
}

// barcodeCategories is every live Category's (or ProductType's) own length
// and parent, found by id, code or name - an Item's field may hold any of the
// three. A ProductType has no parent, so its own length is all it gives.
type barcodeCategories struct {
	length map[string]int    // id -> its own length, 0 to inherit
	parent map[string]string // id -> parent reference
	byID   map[string]bool
	byCode map[string]string // code -> id
	byName map[string]string // lower-cased name -> id
}

func loadBarcodeCategories(q healQuerier, schema string) (*barcodeCategories, error) {
	return loadBarcodeMaster(q, schema, "Category")
}

func loadBarcodeMaster(q healQuerier, schema, doctype string) (*barcodeCategories, error) {
	rows, err := q.Query(fmt.Sprintf(`SELECT id, COALESCE(data->>'code', ''), COALESCE(data->>'name', ''),
		COALESCE(data->>'parent', ''), COALESCE(data->>'barcode_length', '')
		FROM %s.documents WHERE doctype = $1 AND deleted_at IS NULL ORDER BY id`, schema), doctype)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	c := &barcodeCategories{length: map[string]int{}, parent: map[string]string{}, byID: map[string]bool{},
		byCode: map[string]string{}, byName: map[string]string{}}
	for rows.Next() {
		var id, code, name, parent, length string
		if err := rows.Scan(&id, &code, &name, &parent, &length); err != nil {
			return nil, err
		}
		c.byID[id] = true
		c.length[id] = barcodeLengthFrom(length)
		c.parent[id] = strings.TrimSpace(parent)
		if code = strings.TrimSpace(code); code != "" {
			if _, dup := c.byCode[code]; !dup {
				c.byCode[code] = id
			}
		}
		if name = strings.ToLower(strings.TrimSpace(name)); name != "" {
			if _, dup := c.byName[name]; !dup {
				c.byName[name] = id
			}
		}
	}
	return c, rows.Err()
}

// resolve is the Category id a reference names: an id first, then a code,
// then a name.
func (c *barcodeCategories) resolve(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	if c.byID[ref] {
		return ref
	}
	if id, ok := c.byCode[ref]; ok {
		return id
	}
	return c.byName[strings.ToLower(ref)]
}

// lengthOf is the nearest length set on the category or its parents, 0 when
// none sets one.
func (c *barcodeCategories) lengthOf(category string) int {
	seen := map[string]bool{}
	id := c.resolve(category)
	for i := 0; id != "" && i < barcodeCategoryMaxDepth && !seen[id]; i++ {
		seen[id] = true
		if n := c.length[id]; n > 0 {
			return n
		}
		id = c.resolve(c.parent[id])
	}
	return 0
}

// barcodeLengthRules is where a new barcode's length comes from: the Item's
// category or its parents (368.1), else its product type (368.2), else the
// client. The generator and the barcode-length heal both read it.
type barcodeLengthRules struct {
	cats, types *barcodeCategories
	client      int
}

func loadBarcodeLengthRules(q healQuerier, schema string) (*barcodeLengthRules, error) {
	cats, err := loadBarcodeMaster(q, schema, "Category")
	if err != nil {
		return nil, err
	}
	types, err := loadBarcodeMaster(q, schema, "ProductType")
	if err != nil {
		return nil, err
	}
	return &barcodeLengthRules{cats: cats, types: types, client: clientBarcodeLength(schema)}, nil
}

// lengthFor is the length of a new barcode for an Item of this category and
// product type.
func (r *barcodeLengthRules) lengthFor(category, productType string) int {
	if n := r.cats.lengthOf(category); n > 0 {
		return n
	}
	if n := r.types.lengthOf(productType); n > 0 {
		return n
	}
	return r.client
}

// anyShort reports whether the client, a category or a product type asks
// for fewer than 13 digits.
func (r *barcodeLengthRules) anyShort() bool {
	if r.client != BarcodeLengthEAN13 {
		return true
	}
	for _, m := range []*barcodeCategories{r.cats, r.types} {
		for _, n := range m.length {
			if n > 0 && n != BarcodeLengthEAN13 {
				return true
			}
		}
	}
	return false
}

// barcodeLengthFor is the length of a new barcode for an Item of this
// category and product type.
func barcodeLengthFor(q healQuerier, schema, category, productType string) (int, error) {
	if strings.TrimSpace(category) == "" && strings.TrimSpace(productType) == "" {
		return clientBarcodeLength(schema), nil
	}
	r, err := loadBarcodeLengthRules(q, schema)
	if err != nil {
		return 0, err
	}
	return r.lengthFor(category, productType), nil
}

// shortBarcode turns a PIMBarcodeSeq counter value into a 6- or 8-digit code.
func shortBarcode(counter string, length int) (string, error) {
	v, err := strconv.Atoi(strings.TrimSpace(counter))
	if err != nil || v < 1 {
		return "", fmt.Errorf("barcode counter %q is not a positive number", counter)
	}
	if v > shortBarcodeMaxSeq {
		return "", fmt.Errorf("the barcode counter is past %d, so %d-digit barcodes have run out - set Barcode length to 13", shortBarcodeMaxSeq, length)
	}
	six := fmt.Sprintf("%06d", v)
	switch length {
	case BarcodeLengthShort:
		return six, nil
	case BarcodeLengthEAN8:
		base := "2" + six
		check, err := gs1CheckDigit(base)
		if err != nil {
			return "", err
		}
		return base + strconv.Itoa(check), nil
	}
	return "", fmt.Errorf("barcode length %d is not 6 or 8", length)
}

// barcodeInUse reports whether code already names an Item (its id, code or
// barcode) or a registered barcode, other than the Item exceptItem.
func barcodeInUse(q healQuerier, schema, code, exceptItem string) (bool, error) {
	var used bool
	err := q.QueryRow(fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM %s.documents
		WHERE deleted_at IS NULL AND id <> $2 AND (
		  (doctype = 'Item' AND (id = $1 OR data->>'code' = $1 OR data->>'barcode' = $1))
		  OR (doctype = 'ItemBarcode' AND data->>'item' IS DISTINCT FROM $2 AND (id = $1 OR data->>'code' = $1))))`, schema),
		code, exceptItem).Scan(&used)
	return used, err
}

// GenerateItemBarcode mints a new barcode for an Item of this category and
// product type, at the length its category, its product type or the client
// sets. A short code that is already used (typed by hand on another Item) is
// skipped for the next number.
func GenerateItemBarcode(tenantID, category, productType string) (string, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return "", err
	}
	length, err := barcodeLengthFor(db.DB, schema, category, productType)
	if err != nil {
		return "", err
	}
	if length == BarcodeLengthEAN13 {
		return GenerateEANBarcode(tenantID)
	}
	for i := 0; i < barcodeGenerateTries; i++ {
		seq, err := GenerateSequence(tenantID, "PIMBarcodeSeq", "", "")
		if err != nil {
			return "", err
		}
		code, err := shortBarcode(seq, length)
		if err != nil {
			return "", err
		}
		used, err := barcodeInUse(db.DB, schema, code, "")
		if err != nil {
			return "", err
		}
		if !used {
			return code, nil
		}
	}
	return "", fmt.Errorf("no free %d-digit barcode in %d tries - check Item barcodes typed by hand", length, barcodeGenerateTries)
}
