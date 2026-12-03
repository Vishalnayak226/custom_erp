package engines

// 419.9: the systems a client may be moving from. A preset knows a system's
// export by its headers, maps the columns the generic matcher cannot place,
// leaves out what is not migrated (opening stock, balances, the source's own
// ids) and tidies rows the system writes in its own way. None is marked
// Verified: each was written from the system's published export layout, not
// from a client's real file. A file whose headers no preset knows is matched
// column by column as a plain Excel or CSV file.

import (
	"regexp"
	"strings"
)

type migrationPreset struct {
	Key   string
	Label string
	// Verified: checked against a real export from that system.
	Verified bool
	// Signatures: any one set of compact headers (importHeaderCompact) all
	// present in a table marks the table as this system's.
	Signatures [][]string
	// Columns: doctype -> compact header -> field. "" leaves the column out.
	// The "*" doctype applies to every record type.
	Columns map[string]map[string]string
	// Prepare tidies a table before its columns are matched.
	Prepare func(t *migrationTable)
}

// migrationLeftOut is what every preset leaves out: history (opening stock
// and balances; history mode is 419.8) and the source's own row ids.
var migrationLeftOut = map[string]string{
	"openingbalance": "", "openingquantity": "", "openingvalue": "", "openingstock": "",
	"openingstockquantity": "", "closingbalance": "", "closingquantity": "", "closingvalue": "",
	"balance": "", "currentbalance": "",
}

var migrationPresets = []*migrationPreset{
	{
		Key: "tally", Label: "Tally",
		Signatures: [][]string{{"under", "gstinuin"}, {"under", "baseunits"}, {"under", "mailingname"},
			{"nameofitem", "under"}, {"name", "parent", "baseunits"}, {"name", "parent", "partygstin"}, {"name", "parent", "ledstatename"}},
		Columns: map[string]map[string]string{
			"*": {"under": "", "parent": "", "mailingname": "", "alias": "", "guid": "", "alterid": "", "masterid": "",
				"gstapplicable": "", "taxability": "", "typeofsupply": "", "isbillwiseon": "", "affectsstock": "",
				"rate": "", "per": "", "ledgermobile": "", "ledgerphone": "", "email": "", "address": "",
				"pincode": "", "statename": "", "ledstatename": "", "state": "", "gstinuin": "", "partygstin": "",
				"incometaxnumber": "", "pan": "", "panitno": "", "hsnsac": "", "hsncode": "", "gstrate": "",
				"igstrate": "", "integratedtax": "", "baseunits": "", "units": "", "originalname": "", "formalname": "",
				"symbol": "", "category": "", "country": "", "countryname": ""},
			"Customer": {"ledgermobile": "phone", "ledgerphone": "phone", "email": "email", "address": "address",
				"pincode": "pincode", "statename": "state", "ledstatename": "state", "state": "state",
				"gstinuin": "gstin", "partygstin": "gstin", "incometaxnumber": "pan", "pan": "pan", "panitno": "pan"},
			"Vendor": {"ledgermobile": "contact_phone", "ledgerphone": "contact_phone", "email": "contact_email",
				"address": "address", "pincode": "pincode", "statename": "state", "ledstatename": "state", "state": "state",
				"gstinuin": "gstin", "partygstin": "gstin", "incometaxnumber": "pan", "pan": "pan", "panitno": "pan"},
			"Item": {"nameofitem": "name", "under": "category", "parent": "category", "baseunits": "uom", "units": "uom",
				"hsnsac": "hsn_code", "hsncode": "hsn_code", "gstrate": "gst_rate", "igstrate": "gst_rate", "integratedtax": "gst_rate"},
			"Category": {"under": "parent", "parent": "parent"},
			"Location": {"under": "parent", "parent": "parent"},
			"UOM":      {"name": "code", "symbol": "code", "formalname": "description", "originalname": "description"},
		},
		Prepare: func(t *migrationTable) {
			// Tally's root group is "Primary": the record has no parent.
			for c, h := range t.header {
				if k := importHeaderCompact(h); k == "under" || k == "parent" {
					for _, r := range t.rows {
						if c < len(r) && strings.EqualFold(strings.TrimSpace(r[c]), "primary") {
							r[c] = ""
						}
					}
				}
			}
		},
	},
	{
		Key: "busy", Label: "Busy",
		Signatures: [][]string{{"alias", "printname"}, {"mainunit", "alias"}},
		Columns: map[string]map[string]string{
			"*":        {"alias": "", "printname": "", "taxcategory": "", "group": "", "mainunit": "", "altunit": "", "conversionfactor": ""},
			"Item":     {"alias": "item_alias", "group": "category", "mainunit": "uom", "salesprice": "sale_price", "saleprice": "sale_price", "purcprice": "standard_cost", "purchaseprice": "standard_cost"},
			"Customer": {"mobile": "phone", "mobileno": "phone"},
			"Vendor":   {"mobile": "contact_phone", "mobileno": "contact_phone", "email": "contact_email"},
		},
	},
	{
		Key: "marg", Label: "Marg",
		Signatures: [][]string{{"company", "pack"}, {"partyname", "station"}},
		Columns: map[string]map[string]string{
			// Marg's Company is the maker; an Item has no brand field.
			"*":        {"company": "", "pack": "", "station": "", "stock": "", "scheme": ""},
			"Item":     {"rate": "sale_price", "gst": "gst_rate", "hsn": "hsn_code", "unit": "uom"},
			"Customer": {"partyname": "name", "station": "city"},
			"Vendor":   {"partyname": "name", "station": "city"},
		},
	},
	{
		Key: "zoho", Label: "Zoho Books / Inventory",
		Signatures: [][]string{{"itemid", "itemname", "usageunit"}, {"contactid", "displayname"}},
		Columns: map[string]map[string]string{
			"*": {"itemid": "", "contactid": "", "producttype": "", "itemtype": "", "contactname": "", "companyname": "",
				"intrastatetaxname": "", "interstatetaxname": "", "interstatetaxrate": "", "intrastatetaxrate": "",
				"taxable": "", "exemptionreason": "", "account": "", "purchaseaccount": "", "inventoryaccount": "",
				"currencycode": "", "contacttype": "", "placeofcontact": "", "gsttreatment": "", "createdtime": "",
				"lastmodifiedtime": "", "status": "", "salutation": "", "firstname": "", "lastname": "", "website": ""},
			"Item": {"itemname": "name", "usageunit": "uom", "unit": "uom", "hsnsac": "hsn_code", "rate": "sale_price",
				"sellingprice": "sale_price", "purchaserate": "standard_cost", "intrastatetaxrate": "gst_rate", "categoryname": "category"},
			"Customer": {"displayname": "name", "emailid": "email", "mobilephone": "phone", "phone": "phone",
				"gstidentificationnumber": "gstin", "gstin": "gstin", "billingaddress": "address", "billingcity": "city",
				"billingstate": "state", "billingcode": "pincode", "panumber": "pan", "pan": "pan"},
			"Vendor": {"displayname": "name", "emailid": "contact_email", "mobilephone": "contact_phone", "phone": "contact_phone",
				"gstidentificationnumber": "gstin", "gstin": "gstin", "billingaddress": "address", "billingcity": "city",
				"billingstate": "state", "billingcode": "pincode", "panumber": "pan", "pan": "pan"},
		},
	},
	{
		Key: "vyapar", Label: "Vyapar",
		Signatures: [][]string{{"itemname", "inclusiveoftax"}, {"itemname", "minimumstockquantity"}, {"minimumstockquantity", "itemlocation"}},
		Columns: map[string]map[string]string{
			"*": {"inclusiveoftax": "", "minimumstockquantity": "", "itemlocation": "", "discounttype": "", "salediscount": "",
				"secondaryunit": "", "conversionrate": ""},
			"Item": {"itemname": "name", "itemcode": "code", "hsn": "hsn_code", "saleprice": "sale_price",
				"purchaseprice": "standard_cost", "taxrate": "gst_rate", "baseunit": "uom"},
		},
		Prepare: func(t *migrationTable) {
			// Vyapar writes a rate as "GST@18%" or "IGST@12%"; "Exempted" has none.
			for c, h := range t.header {
				if importHeaderCompact(h) != "taxrate" {
					continue
				}
				for _, r := range t.rows {
					if c < len(r) {
						r[c] = migrationPercent(r[c])
					}
				}
			}
		},
	},
	{
		Key: "shopify", Label: "Shopify",
		Signatures: [][]string{{"handle", "title", "variantsku"}, {"firstname", "lastname", "acceptsemailmarketing"}},
		Columns: map[string]map[string]string{
			"*": {"handle": "", "bodyhtml": "", "vendor": "", "productcategory": "", "tags": "", "published": "",
				"option1name": "", "option1value": "", "option2name": "", "option2value": "", "option3name": "", "option3value": "",
				"variantgrams": "", "variantinventorytracker": "", "variantinventoryqty": "", "variantinventorypolicy": "",
				"variantfulfillmentservice": "", "variantrequiresshipping": "", "varianttaxable": "", "imagesrc": "",
				"imageposition": "", "imagealttext": "", "giftcard": "", "seotitle": "", "seodescription": "",
				"variantimage": "", "variantweightunit": "", "varianttaxcode": "", "status": "", "firstname": "", "lastname": "",
				"company": "", "provincecode": "", "countrycode": "", "country": "", "note": "", "totalspent": "",
				"totalorders": "", "taxexempt": "", "customerid": "", "defaultaddressphone": "", "id": ""},
			"Item": {"title": "name", "type": "category", "variantsku": "code", "variantprice": "sale_price",
				"variantcompareatprice": "mrp", "variantbarcode": "barcode", "costperitem": "standard_cost"},
			"Customer": {"email": "email", "phone": "phone", "acceptsemailmarketing": "consent_email",
				"acceptssmsmarketing": "consent_sms", "address1": "address", "defaultaddressaddress1": "address",
				"address2": "address_line2", "defaultaddressaddress2": "address_line2", "city": "city",
				"defaultaddresscity": "city", "province": "state", "zip": "pincode", "defaultaddresszip": "pincode", "tags": "tags"},
		},
		Prepare: shopifyPrepare,
	},
}

var migrationPercentRe = regexp.MustCompile(`\d+(?:\.\d+)?`)

// migrationPercent reads "GST@18%", "18 %" or "18" as "18"; anything with no
// number is blank.
func migrationPercent(s string) string {
	return migrationPercentRe.FindString(s)
}

// shopifyPrepare reads Shopify's two exports. Products: one row per variant,
// with the title only on a product's first row and rows that carry nothing
// but an extra image; each variant becomes an item named "Title / Red / M".
// Customers: first and last name become one name.
func shopifyPrepare(t *migrationTable) {
	col := map[string]int{}
	for i, h := range t.header {
		if _, ok := col[importHeaderCompact(h)]; !ok {
			col[importHeaderCompact(h)] = i
		}
	}
	cell := func(r []string, k string) string {
		if i, ok := col[k]; ok && i < len(r) {
			return strings.TrimSpace(r[i])
		}
		return ""
	}
	set := func(r []string, k, v string) {
		if i, ok := col[k]; ok && i < len(r) {
			r[i] = v
		}
	}
	if _, ok := col["handle"]; ok {
		if _, ok := col["title"]; !ok {
			return
		}
		down := []string{"title", "type", "vendor", "productcategory"}
		last := map[string]string{}
		handle := ""
		var out [][]string
		for _, r := range t.rows {
			if h := cell(r, "handle"); h != handle {
				handle, last = h, map[string]string{}
			}
			for _, k := range down {
				if v := cell(r, k); v != "" {
					last[k] = v
				} else if last[k] != "" {
					set(r, k, last[k])
				}
			}
			if cell(r, "variantsku") == "" && cell(r, "variantprice") == "" && cell(r, "option1value") == "" {
				continue // an extra image of the product above
			}
			name := cell(r, "title")
			for _, k := range []string{"option1value", "option2value", "option3value"} {
				if v := cell(r, k); v != "" && !strings.EqualFold(v, "Default Title") {
					name += " / " + v
				}
			}
			set(r, "title", name)
			out = append(out, r)
		}
		t.rows = out
		return
	}
	if _, ok := col["firstname"]; ok {
		t.header = append(t.header, "Name")
		for i, r := range t.rows {
			name := strings.TrimSpace(cell(r, "firstname") + " " + cell(r, "lastname"))
			if name == "" {
				name = firstNonEmpty(cell(r, "company"), cell(r, "email"))
			}
			for len(r) < len(t.header)-1 {
				r = append(r, "")
			}
			t.rows[i] = append(r, name)
		}
	}
}

// migrationPresetFor is the preset whose signature a table's headers carry.
func migrationPresetFor(header []string) (*migrationPreset, []string) {
	have := map[string]bool{}
	for _, h := range header {
		have[importHeaderCompact(h)] = true
	}
	for _, p := range migrationPresets {
		for _, sig := range p.Signatures {
			all := true
			for _, k := range sig {
				if !have[k] {
					all = false
					break
				}
			}
			if all {
				return p, sig
			}
		}
	}
	return nil, nil
}

func migrationPresetByKey(key string) *migrationPreset {
	for _, p := range migrationPresets {
		if p.Key == key {
			return p
		}
	}
	return nil
}

// presetField is the field a preset gives a column for a doctype: the
// doctype's own map first, then the shared leave-outs. ok is false when the
// preset says nothing about the column.
func (p *migrationPreset) presetField(doctype, compact string) (string, bool) {
	if p == nil {
		if f, ok := migrationLeftOut[compact]; ok {
			return f, true
		}
		return "", false
	}
	if f, ok := p.Columns[doctype][compact]; ok {
		return f, true
	}
	if f, ok := p.Columns["*"][compact]; ok {
		return f, true
	}
	if f, ok := migrationLeftOut[compact]; ok {
		return f, true
	}
	return "", false
}
