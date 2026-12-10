package engines

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strconv"
	"strings"
	"time"
	"wholeops_erp/db"
)

// StickerLabel is one item's data as printed on a sticker/label - Templates
// per MB 15.3 name barcode, item name, HSN, and price as the layout
// fields; MRP isn't tracked anywhere in this codebase's Item master today
// (no price-list module exists - the same gap flagged when the GST engine,
// Stage 13.10, needed a per-item rate field), so it's omitted rather than
// invented.
type StickerLabel struct {
	SKU     string `json:"sku"`
	Name    string `json:"name"`
	Barcode string `json:"barcode"`
	HSNCode string `json:"hsn_code"`
	// Stage 42.1.11: a real, scannable Code 128 rendering of Barcode, for the
	// browser @media print fallback sheet (the PrintBridge silent-print path
	// already gets a real barcode from the label printer's own native ZPL
	// ^BC command, engines/print_agent_payload.go, and needs nothing here). Blank
	// whenever Barcode contains a character Code Set B can't encode (rare -
	// SKU/barcode values are ordinarily plain ASCII) rather than failing the
	// whole print run over one unrenderable label; the plain-text fallback
	// in that case is exactly what every label looked like before this Stage.
	BarcodeSVG string `json:"barcode_svg,omitempty"`

	// Stage 52: additive fields for category-based templates and GRN/Transfer
	// Order-driven bulk printing. All omitempty, so a caller/test that only
	// ever inspected the five fields above sees identical JSON to before.
	Category      string `json:"category,omitempty"`
	BatchNo       string `json:"batch_no,omitempty"`
	ExpiryDate    string `json:"expiry_date,omitempty"`
	MfgDate       string `json:"mfg_date,omitempty"`
	Qty           int    `json:"qty,omitempty"`
	SourceDoctype string `json:"source_doctype,omitempty"`
	SourceDocID   string `json:"source_doc_id,omitempty"`
	// TemplateID/TemplateElements/LabelWidthMM/LabelHeightMM come from
	// ResolveStickerTemplate. Empty/zero means "no category template
	// resolved" - BuildStickerPayload and the browser print sheet both fall
	// back to today's hardcoded 3-line layout in that case, which is what
	// keeps this feature purely additive for a tenant that never configures
	// a StickerTemplate.
	TemplateID       string          `json:"template_id,omitempty"`
	TemplateName     string          `json:"template_name,omitempty"`
	TemplateElements json.RawMessage `json:"template_elements,omitempty"`
	LabelWidthMM     float64         `json:"label_width_mm,omitempty"`
	LabelHeightMM    float64         `json:"label_height_mm,omitempty"`
	// 441.1: the template's design (roll settings and logos), on the first
	// label of each template only - see AttachStickerTemplateDesigns.
	TemplateDesign string `json:"template_design,omitempty"`

	// Stage 58: every scalar field on the resolved Item (gross/net weight,
	// purity, size, MRP, sale price, any industry-profile or custom field),
	// stringified. The sticker studio lets a template element print *any*
	// Item field, including ones added after this code was written, so the
	// label carries the whole record rather than a hand-picked list. Read
	// through StickerFieldText's default branch.
	Fields map[string]string `json:"fields,omitempty"`
}

// StickerTemplate is a tenant-configured label layout, mapped to one or more
// free-text Item.category values. See db/migrations/migrations_stage52_sticker_templates.sql
// for the field definitions and the reasoning behind categories being plain
// comma-separated text rather than a Link (Item.category has no master
// behind it - db/migrations/migration.sql:345 - so there is nothing to link to).
type StickerTemplate struct {
	ID            string
	Code          string
	Name          string
	Categories    []string
	IsDefault     bool
	LabelWidthMM  float64
	LabelHeightMM float64
	Elements      json.RawMessage
}

// Stage 70: which template a label uses is a rule, checked in this order -
// the Item's own template, its Item Type's, its Product Type's (Stage 113),
// the template naming its category, the client's default template, and
// otherwise the built-in standard label.
// A print from a transaction may also choose a template for a line, which
// beats every rule for that print only.
const (
	StickerRuleItem        = "Item"
	StickerRuleItemType    = "Item type"
	StickerRuleProductType = "Product type"
	StickerRuleCategory    = "Category"
	StickerRuleDefault     = "Default"
	StickerRuleStandard    = "Standard"
	StickerRuleChosen      = "Chosen for this print"
)

// StickerTemplateStandard, chosen for a line, prints the built-in standard
// label whatever the rules say.
const StickerTemplateStandard = "standard"

// ResolveStickerTemplate is the category-and-default part of the rules, for a
// label with no Item behind it. (nil, nil) means "no template" - the caller
// prints the built-in label rather than treating "unconfigured" as an error.
func ResolveStickerTemplate(tenantID, category string) (*StickerTemplate, error) {
	templates, err := activeStickerTemplates(tenantID)
	if err != nil {
		return nil, err
	}
	t, _ := pickStickerTemplate(templates, "", "", "", category)
	return t, nil
}

// ResolveStickerTemplateForItem applies every rule to one Item and reports
// which rule decided ("Standard" with a nil template = the built-in label).
// item may be nil (a SKU with no Item record): only category and default apply.
func ResolveStickerTemplateForItem(tenantID string, item map[string]interface{}, category string) (*StickerTemplate, string, error) {
	templates, err := activeStickerTemplates(tenantID)
	if err != nil {
		return nil, StickerRuleStandard, err
	}
	var itemTpl, typeTpl, productTypeTpl string
	if item != nil {
		itemTpl = pimString(item["sticker_template"])
		typeTpl = ItemTypeRulesFor(tenantID, ItemTypeName(item)).StickerTemplate
		productTypeTpl = productTypeStickerTemplate(tenantID, pimString(item["product_type"]))
	}
	t, rule := pickStickerTemplate(templates, itemTpl, typeTpl, productTypeTpl, category)
	return t, rule, nil
}

// productTypeStickerTemplate is the template set on a Product Type. Item
// holds the type's name (as it holds the category's), so the type is found
// by name, code or record id. Blank when the type has none or is not found.
func productTypeStickerTemplate(tenantID, ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return ""
	}
	var tpl string
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(data->>'sticker_template', '') FROM %s.documents
		WHERE doctype = 'ProductType' AND deleted_at IS NULL AND (id = $1 OR data->>'code' = $1 OR lower(data->>'name') = lower($1))
		ORDER BY (id = $1) DESC LIMIT 1`, schema), ref).Scan(&tpl)
	return tpl
}

// ChosenStickerTemplate is the template a print picked for a line by hand:
// StickerTemplateStandard is the built-in label (nil), anything else must be
// an Active template.
func ChosenStickerTemplate(tenantID, id string) (*StickerTemplate, error) {
	if strings.EqualFold(id, StickerTemplateStandard) {
		return nil, nil
	}
	templates, err := activeStickerTemplates(tenantID)
	if err != nil {
		return nil, err
	}
	if t := findStickerTemplate(templates, id); t != nil {
		return t, nil
	}
	return nil, fmt.Errorf("sticker template %q is not an active template - pick another one or set it Active", id)
}

// pickStickerTemplate is the rule order itself, kept free of the database so
// the order is tested directly. A rule naming a template that is Inactive or
// gone is skipped, so setting a template Inactive retires it everywhere.
func pickStickerTemplate(templates []StickerTemplate, itemTpl, typeTpl, productTypeTpl, category string) (*StickerTemplate, string) {
	if t := findStickerTemplate(templates, itemTpl); t != nil {
		return t, StickerRuleItem
	}
	if t := findStickerTemplate(templates, typeTpl); t != nil {
		return t, StickerRuleItemType
	}
	if t := findStickerTemplate(templates, productTypeTpl); t != nil {
		return t, StickerRuleProductType
	}
	if needle := strings.ToLower(strings.TrimSpace(category)); needle != "" {
		for i := range templates {
			for _, c := range templates[i].Categories {
				if strings.ToLower(c) == needle {
					return &templates[i], StickerRuleCategory
				}
			}
		}
	}
	for i := range templates {
		if templates[i].IsDefault {
			return &templates[i], StickerRuleDefault
		}
	}
	return nil, StickerRuleStandard
}

// findStickerTemplate matches a stored Link value against a template's record
// id, or its code for a value typed by hand.
func findStickerTemplate(templates []StickerTemplate, ref string) *StickerTemplate {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil
	}
	for i := range templates {
		if strings.EqualFold(templates[i].ID, ref) || strings.EqualFold(templates[i].Code, ref) {
			return &templates[i]
		}
	}
	return nil
}

// activeStickerTemplates reads the client's Active templates, in record-id
// order so "first match wins" is the same on every call (two templates naming
// one category, or two ticked as default, used to depend on scan order).
func activeStickerTemplates(tenantID string) ([]StickerTemplate, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT id, COALESCE(data->>'code', ''), COALESCE(data->>'name', ''),
		       COALESCE(data->>'categories', ''), COALESCE(data->>'is_default', 'false'),
		       COALESCE(data->>'label_width_mm', '0'), COALESCE(data->>'label_height_mm', '0'),
		       COALESCE(data->>'elements', '[]')
		FROM %s.documents
		WHERE doctype = 'StickerTemplate' AND status != 'Cancelled'
		  AND deleted_at IS NULL
		  AND COALESCE(data->>'status', 'Active') = 'Active'
		ORDER BY id`, schema))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var templates []StickerTemplate
	for rows.Next() {
		var t StickerTemplate
		var categoriesRaw, isDefaultRaw, widthRaw, heightRaw, elementsRaw string
		if err := rows.Scan(&t.ID, &t.Code, &t.Name, &categoriesRaw, &isDefaultRaw, &widthRaw, &heightRaw, &elementsRaw); err != nil {
			return nil, err
		}
		t.Elements = json.RawMessage(elementsRaw)
		t.IsDefault = isDefaultRaw == "true" || isDefaultRaw == "1"
		t.LabelWidthMM, _ = strconv.ParseFloat(widthRaw, 64)
		t.LabelHeightMM, _ = strconv.ParseFloat(heightRaw, 64)
		for _, c := range strings.Split(categoriesRaw, ",") {
			if c = strings.TrimSpace(c); c != "" {
				t.Categories = append(t.Categories, c)
			}
		}
		templates = append(templates, t)
	}
	return templates, rows.Err()
}

// AttachStickerTemplateDesigns (441.1) puts each template's design on the
// first label that uses it, so the browser builds the template from the
// print's own answer. It used to read every template again with
// GET /api/v1/doc/StickerTemplate/<id>, which spends the 100-a-minute record
// read budget the session's other screens share, and a refused read stopped
// the print (minn, 2026-12-03). A design that cannot be read is left off
// that label; the browser then reads the template as before.
func AttachStickerTemplateDesigns(tenantID string, labels []StickerLabel) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return
	}
	done := map[string]bool{}
	for i := range labels {
		labels[i].TemplateDesign = ""
		id := labels[i].TemplateID
		if id == "" || done[id] {
			continue
		}
		done[id] = true
		var design string
		if err := db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(data->>'design', '') FROM %s.documents
			WHERE doctype = 'StickerTemplate' AND id = $1 AND deleted_at IS NULL`, schema), id).Scan(&design); err != nil {
			log.Printf("[STICKERS] design of template %s not attached: %v", id, err)
			continue
		}
		// A template saved before designs existed has none: "{}" still says
		// "this is the whole template", which the browser reads as defaults.
		if strings.TrimSpace(design) == "" {
			design = "{}"
		}
		labels[i].TemplateDesign = design
	}
}

// StickerElement is one positioned field on a StickerTemplate's label,
// authored by the drag-and-drop designer (public/app.js) and consumed by
// both BuildStickerPayload's ZPL renderer (engines/print_agent_payload.go) and the
// browser @media print fallback - one JSON shape, two renderers, so moving
// a box in the designer changes what both actually print.
//
// Field is one of: sku, name, barcode, hsn_code, category, batch_no,
// expiry_date, mfg_date, qty, source_doc, static (Text holds the literal
// string for a static element; every other field name is read off the
// StickerLabel being printed). Positions/sizes are in mm, matching the
// template's own LabelWidthMM/LabelHeightMM, so the designer canvas, the
// printed ZPL (converted to dots at the printer's DPI) and the browser
// print sheet (native CSS mm units) all agree on where things land.
type StickerElement struct {
	ID         string  `json:"id"`
	Field      string  `json:"field"`
	Text       string  `json:"text,omitempty"`
	XMM        float64 `json:"x_mm"`
	YMM        float64 `json:"y_mm"`
	WMM        float64 `json:"w_mm"`
	HMM        float64 `json:"h_mm"`
	FontSizeMM float64 `json:"font_size_mm,omitempty"`
	Bold       bool    `json:"bold,omitempty"`
	Align      string  `json:"align,omitempty"` // "left" (default) | "center" | "right"

	// Stage 58 (sticker studio). Kind is "" for a Stage-52 element (Field
	// "barcode" meant a barcode), else text|barcode|qr|line|box|image.
	// Field "custom" prints Text with {field} placeholders filled in;
	// Prefix/Suffix wrap a bound field's value when it is not blank.
	Kind   string `json:"kind,omitempty"`
	Prefix string `json:"prefix,omitempty"`
	Suffix string `json:"suffix,omitempty"`
}

// ParseStickerElements unmarshals a StickerTemplate/StickerLabel's raw
// elements JSON. A malformed or empty value returns an empty slice (not an
// error the caller must special-case) - BuildStickerPayload's contract is to
// fall back to the hardcoded default layout whenever there is nothing usable
// to render, same as "no template resolved at all".
func ParseStickerElements(raw json.RawMessage) []StickerElement {
	if len(raw) == 0 {
		return nil
	}
	var elements []StickerElement
	if err := json.Unmarshal(raw, &elements); err != nil {
		log.Printf("[STICKERS] malformed template elements JSON, falling back to default layout: %v", err)
		return nil
	}
	return elements
}

// StickerFieldText reads the value StickerElement.Field names off a
// resolved label - the single mapping both the ZPL renderer and (via the
// same-shaped JSON the browser fallback receives) the print-preview sheet's
// logic mirror.
func StickerFieldText(el StickerElement, label StickerLabel) string {
	if el.Field != "static" && el.Field != "custom" && (el.Prefix != "" || el.Suffix != "") {
		bare := el
		bare.Prefix, bare.Suffix = "", ""
		if v := StickerFieldText(bare, label); v != "" {
			return el.Prefix + v + el.Suffix
		}
		return ""
	}
	switch el.Field {
	case "static":
		return el.Text
	case "custom":
		// Same rule as the browser engine's elementText: when every {field}
		// in the text is blank the element prints nothing, so an item with no
		// weight never shows a stray "W: gm".
		fields, filled := 0, 0
		out := stickerPlaceholderRe.ReplaceAllStringFunc(el.Text, func(m string) string {
			fields++
			v := StickerFieldText(StickerElement{Field: m[1 : len(m)-1]}, label)
			if v != "" {
				filled++
			}
			return v
		})
		if fields > 0 && filled == 0 {
			return ""
		}
		return out
	case "sku":
		return label.SKU
	case "name":
		return label.Name
	case "hsn_code":
		return label.HSNCode
	case "category":
		return label.Category
	case "batch_no":
		return label.BatchNo
	case "expiry_date":
		return label.ExpiryDate
	case "mfg_date":
		return label.MfgDate
	case "qty":
		if label.Qty > 0 {
			return strconv.Itoa(label.Qty)
		}
		return ""
	case "source_doc":
		return label.SourceDocID
	case "barcode":
		return label.Barcode
	default:
		// Stage 58: any other Item field the sticker studio offers.
		return label.Fields[el.Field]
	}
}

// stickerDesignNo is an item's Design No as Stock on Hand shows it: its
// design's number, else the design's code, else the reference the item holds
// (ask 363.2). An item with no design has none.
func stickerDesignNo(schema string, item map[string]interface{}) string {
	ref := firstNonEmpty(strField(item, "family"), strField(item, "parent_product_code"))
	if ref == "" {
		return ""
	}
	var no, code string
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(data->>'design_number', ''), COALESCE(data->>'code', '')
		FROM %s.documents WHERE doctype = 'ProductFamily' AND deleted_at IS NULL AND (id = $1 OR data->>'code' = $1)
		ORDER BY (id = $1) DESC LIMIT 1`, schema), ref).Scan(&no, &code)
	return firstNonEmpty(no, code, ref)
}

// stickerPlaceholderRe matches a {field} token in a custom-text element.
var stickerPlaceholderRe = regexp.MustCompile(`\{[a-zA-Z0-9_]+\}`)

// stickerItemFields flattens an Item's data map into the string form a label
// prints. Only scalars are kept (nested JSON - variant tables, media lists -
// has no sensible single-line rendering), and over-long values are dropped so
// one big description field cannot bloat every label in a large print run.
func stickerItemFields(item map[string]interface{}) map[string]string {
	out := make(map[string]string, len(item))
	for k, v := range item {
		var s string
		switch t := v.(type) {
		case string:
			s = t
		case float64:
			s = strconv.FormatFloat(t, 'f', -1, 64)
		case bool:
			s = strconv.FormatBool(t)
		case json.Number:
			s = t.String()
		default:
			continue
		}
		if k == "variant_option_values" {
			s = StickerVariantText(s)
		}
		if s == "" || len(s) > 500 {
			continue
		}
		out[k] = s
	}
	// 81.6: an attribute value (COLOR:Red) also answers its field's name
	// (color) when the item has no value there - the field a library
	// attribute replaced still prints.
	if raw, _ := item["variant_option_values"].(string); raw != "" {
		for _, p := range strings.Split(raw, ";") {
			kv := strings.SplitN(p, ":", 2)
			if len(kv) != 2 {
				continue
			}
			key, val := strings.ToLower(strings.TrimSpace(kv[0])), strings.TrimSpace(kv[1])
			if key != "" && val != "" && out[key] == "" && len(val) <= 500 {
				out[key] = val
			}
		}
	}
	return out
}

// StickerVariantText turns an Item's stored variant shorthand
// ("metal_type:Silver;size:7") into what a tag should say ("Silver / 7"):
// the attribute codes are a data-entry format, not label text. The browser
// engine's variantText mirrors it for the studio preview.
func StickerVariantText(raw string) string {
	var vals []string
	for _, p := range strings.Split(raw, ";") {
		kv := strings.SplitN(p, ":", 2)
		if v := strings.TrimSpace(kv[len(kv)-1]); v != "" {
			vals = append(vals, v)
		}
	}
	return strings.Join(vals, " / ")
}

// checkPrinterActive is the DEVICE-0298 (Stage 25.5) printer-existence gate,
// factored out so both PrintStickers and PrintStickersForDocument run the
// same check rather than one drifting from the other.
func checkPrinterActive(schema, printerCode string) error {
	var printerActive bool
	err := db.DB.QueryRow(fmt.Sprintf(`
		SELECT EXISTS(
			SELECT 1 FROM %s.documents
			WHERE doctype = 'Printer' AND (id = $1 OR data->>'code' = $1)
			AND status != 'Cancelled' AND COALESCE(data->>'status', 'Active') = 'Active'
		)`, schema), printerCode).Scan(&printerActive)
	if err != nil {
		return err
	}
	if !printerActive {
		return &ValidationError{Code: "DEVICE-0298", Message: fmt.Sprintf("printer %q is not configured or is inactive", printerCode)}
	}
	return nil
}

// resolveAndLogSticker resolves one SKU's Item data (and, if its category
// maps to one, a StickerTemplate), logs one sticker_print_log row, and
// returns the assembled label. Shared by PrintStickers (manual SKU-scan
// flow, sourceDoctype/sourceDocID blank) and PrintStickersForDocument (Stage
// 52, printing from a GRN/TransferOrder) so the SKU-resolution, barcode
// rendering, and audit-log write stay a single implementation.
// StickerPrintOptions carries a print request's idempotency key (Stage 55.19):
// a retried request with the same key returns the labels again but writes its
// history rows only once.
// Preview (Stage 133.3) returns the labels without writing any history: the
// sticker screen's Preview draws them, and Print sends the request again.
type StickerPrintOptions struct {
	RequestKey string
	Preview    bool
}

func stickerRequestKey(opts []StickerPrintOptions) string {
	if len(opts) == 0 {
		return ""
	}
	return strings.TrimSpace(opts[0].RequestKey)
}

func stickerPreview(opts []StickerPrintOptions) bool {
	return len(opts) > 0 && opts[0].Preview
}

// stickerLabel is one line's label for a print, logged unless it is a preview.
func stickerLabel(opts []StickerPrintOptions, tenantID, schema, sku string, copies int, printerCode, printedBy, reprintReason, sourceDoctype, sourceDocID, batchNo, expiryDate, chosenTemplate string, requestLine int, pieceCode ...string) (StickerLabel, error) {
	piece := ""
	if len(pieceCode) > 0 {
		piece = pieceCode[0]
	}
	if stickerPreview(opts) {
		return resolveStickerLabel(tenantID, schema, sku, printerCode, sourceDoctype, sourceDocID, batchNo, expiryDate, chosenTemplate, piece)
	}
	return resolveAndLogSticker(tenantID, schema, sku, copies, printerCode, printedBy, reprintReason, sourceDoctype, sourceDocID, batchNo, expiryDate, chosenTemplate, stickerRequestKey(opts), requestLine, piece)
}

func resolveAndLogSticker(tenantID, schema, sku string, copies int, printerCode, printedBy, reprintReason, sourceDoctype, sourceDocID, batchNo, expiryDate, chosenTemplate, requestKey string, requestLine int, pieceCodes ...string) (StickerLabel, error) {
	pieceCode := ""
	if len(pieceCodes) > 0 {
		pieceCode = pieceCodes[0]
	}
	label, err := resolveStickerLabel(tenantID, schema, sku, printerCode, sourceDoctype, sourceDocID, batchNo, expiryDate, chosenTemplate, pieceCode)
	if err != nil {
		return label, err
	}
	if _, err := db.DB.Exec(fmt.Sprintf(`
		INSERT INTO %s.sticker_print_log (sku, barcode, printer_code, printed_by, copies, reprint_reason, source_doctype, source_doc_id, template_id, batch_no, request_key, request_line)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		ON CONFLICT DO NOTHING`, schema),
		sku, label.Barcode, printerCode, printedBy, copies, reprintReason,
		nullableString(sourceDoctype), nullableString(sourceDocID), nullableString(label.TemplateID),
		// Stage 52.9: the lot, so two runs of one SKU on one GRN can be told apart.
		nullableString(batchNo), nullableString(requestKey), requestLine); err != nil {
		return label, fmt.Errorf("failed to log print for %s: %v", sku, err)
	}
	return label, nil
}

// resolveStickerLabel assembles one SKU's label - Item data, the lot's own
// values, the template - and writes nothing.
func resolveStickerLabel(tenantID, schema, sku, printerCode, sourceDoctype, sourceDocID, batchNo, expiryDate, chosenTemplate string, pieceCodes ...string) (StickerLabel, error) {
	pieceCode := ""
	if len(pieceCodes) > 0 {
		pieceCode = pieceCodes[0]
	}
	// Stage 30.1.1: resolved through the shared ResolveItemBySKU (code ->
	// barcode -> id) rather than the internal id alone - a sticker run
	// keyed off item Codes used to print every label with a blank
	// name/HSN, which is exactly the label content that matters.
	resolved, err := ResolveItemBySKU(tenantID, sku)
	label := StickerLabel{SKU: sku, SourceDoctype: sourceDoctype, SourceDocID: sourceDocID, BatchNo: batchNo, ExpiryDate: expiryDate}
	if err != nil && !errors.Is(err, ErrItemNotFound) {
		// 24.18: read-only below (nil-map-safe), so this degrades the
		// same way an unregistered SKU already does by design (blank
		// name/HSN, barcode falls back to the SKU itself) - just logged
		// so a corrupt Item record doesn't go unnoticed.
		log.Printf("[STICKERS] could not resolve Item %s: %v", sku, err)
	}
	var item map[string]interface{}
	if err == nil {
		item = resolved.Data
		if v, ok := item["name"].(string); ok {
			label.Name = v
		}
		if v, ok := item["barcode"].(string); ok {
			label.Barcode = v
		}
		// Stage 57.7: a receipt's stickers carry that receipt's dated
		// barcode when the tenant issues one per receipt date.
		if sourceDoctype == "GRN" {
			if dated := ReceiptBarcodeFor(tenantID, resolved.ID, sourceDocID); dated != "" {
				label.Barcode = dated
			}
		}
		if v, ok := item["hsn_code"].(string); ok {
			label.HSNCode = v
		}
		if v, ok := item["category"].(string); ok {
			label.Category = v
		}
		label.Fields = stickerItemFields(item)
		// Item 201.3: the item name on a sticker is the item alias (14
		// characters at most); the full name stays printable as full_name.
		label.Fields["full_name"] = label.Name
		// Ask 363.2: a sticker can print the item's Design No.
		if no := stickerDesignNo(schema, item); no != "" {
			label.Fields["design_no"] = no
		}
		if alias := ItemAliasForItem(schema, item); alias != "" {
			label.Name = alias
			label.Fields["item_alias"] = alias
		}
		// Stage 89 (D3): a receipt's batch carries what was asked at its GRN -
		// this piece's weight and purity print, not the item master's blank.
		code, _ := item["code"].(string)
		for k, v := range batchItemValues(schema, firstNonEmpty(code, sku), batchNo) {
			label.Fields[k] = v
		}
		// Stage 94 (D2): a lot's sticker prints the MRP its receipt set, not
		// the item's latest.
		if b, _ := GetBatch(tenantID, firstNonEmpty(code, sku), batchNo); b != nil && b.MRP > 0 {
			label.Fields["mrp"] = strconv.FormatFloat(b.MRP, 'f', -1, 64)
		}
	}
	// A SKU not found as a real Item still gets printed (matches MB
	// 15.3's "Print by ... barcode range" case, where the barcode range
	// may not map 1:1 to registered Item records) - it just prints with
	// only the SKU/barcode known, name/HSN blank.
	if label.Barcode == "" {
		label.Barcode = sku
	}
	// Stage 146.3.2: one piece of a receipt - its own code is the barcode.
	if pieceCode != "" {
		label.Barcode = pieceCode
		if label.Fields == nil {
			label.Fields = map[string]string{}
		}
		label.Fields["piece_code"] = pieceCode
	}
	if svg, svgErr := RenderCode128SVG(label.Barcode); svgErr == nil {
		label.BarcodeSVG = svg
	}

	// Stage 70: a template chosen for this print beats the rules; a chosen
	// template that is no longer Active stops the run rather than printing
	// some other design.
	var tmpl *StickerTemplate
	var tErr error
	if chosenTemplate != "" {
		if tmpl, tErr = ChosenStickerTemplate(tenantID, chosenTemplate); tErr != nil {
			return label, tErr
		}
	} else if tmpl, _, tErr = ResolveStickerTemplateForItem(tenantID, item, label.Category); tErr != nil {
		log.Printf("[STICKERS] could not resolve template for %s: %v", sku, tErr)
	}
	tmpl = applyPrinterRoll(tenantID, schema, printerCode, tmpl)
	if tmpl != nil {
		label.TemplateID = tmpl.ID
		label.TemplateName = tmpl.Name
		label.TemplateElements = tmpl.Elements
		label.LabelWidthMM = tmpl.LabelWidthMM
		label.LabelHeightMM = tmpl.LabelHeightMM
	}
	return label, nil
}

// nullableString turns an empty string into a real SQL NULL rather than an
// empty-string value, so source_doctype/source_doc_id/template_id (Stage 52)
// read back as NULL - not "" - for every pre-Stage-52 row and every
// manual-SKU-scan print that doesn't set them.
func nullableString(s string) interface{} {
	if s == "" {
		return nil
	}
	return s
}

// PrintStickers looks up each SKU's Item data, logs one sticker_print_log
// row per SKU (the audit trail MB 15.3's "Print History" asks for), and
// returns the label data for the caller to render into a printable sheet.
// Printing itself happens via the browser's print dialog against that
// rendered sheet - this function's job ends at "what should the label say
// and that it was printed," not device-level print-spooler integration.
func PrintStickers(tenantID string, skus []string, printerCode, printedBy, reprintReason string, copies int, opts ...StickerPrintOptions) ([]StickerLabel, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	if reprintReason, err = normalizeReprintReason(tenantID, reprintReason); err != nil { // Stage 74.1.1
		return nil, err
	}
	if len(skus) == 0 {
		return nil, fmt.Errorf("at least one SKU is required")
	}
	if copies <= 0 {
		copies = 1
	}

	// DEVICE-0298 (Stage 25.5): "Printer not configured." printerCode was
	// previously never checked against the real Printer master at all - any
	// string was accepted and just stored as-is on every sticker_print_log
	// row, silently accepting a printer that doesn't exist or was
	// deactivated. Matches on either the Printer's id or its own "code"
	// field, since the frontend's printer picker sends whichever one it has.
	if err := checkPrinterActive(schema, printerCode); err != nil {
		return nil, err
	}

	var labels []StickerLabel
	for i, sku := range skus {
		label, err := stickerLabel(opts, tenantID, schema, sku, copies, printerCode, printedBy, reprintReason, "", "", "", "", "", i)
		if err != nil {
			return nil, err
		}
		labels = append(labels, label)
	}
	return labels, nil
}

// PrintHistoryEntry is one row of the sticker print audit trail.
type PrintHistoryEntry struct {
	SKU           string    `json:"sku"`
	Barcode       string    `json:"barcode"`
	PrinterCode   string    `json:"printer_code"`
	PrintedBy     string    `json:"printed_by"`
	Copies        int       `json:"copies"`
	ReprintReason string    `json:"reprint_reason"`
	PrintedAt     time.Time `json:"printed_at"`
	SourceDoctype string    `json:"source_doctype,omitempty"`
	SourceDocID   string    `json:"source_doc_id,omitempty"`
	TemplateID    string    `json:"template_id,omitempty"`
	BatchNo       string    `json:"batch_no,omitempty"`
}

// GetPrintHistory lists sticker print log entries, most recent first.
func GetPrintHistory(tenantID string) ([]PrintHistoryEntry, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT sku, COALESCE(barcode, ''), printer_code, printed_by, copies, COALESCE(reprint_reason, ''), printed_at,
		       COALESCE(source_doctype, ''), COALESCE(source_doc_id, ''), COALESCE(template_id, ''), COALESCE(batch_no, '')
		FROM %s.sticker_print_log ORDER BY printed_at DESC LIMIT 200`, schema))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []PrintHistoryEntry
	for rows.Next() {
		var e PrintHistoryEntry
		if err := rows.Scan(&e.SKU, &e.Barcode, &e.PrinterCode, &e.PrintedBy, &e.Copies, &e.ReprintReason, &e.PrintedAt,
			&e.SourceDoctype, &e.SourceDocID, &e.TemplateID, &e.BatchNo); err != nil {
			return nil, err
		}
		results = append(results, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return results, nil
}
