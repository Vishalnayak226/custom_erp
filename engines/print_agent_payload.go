package engines

import (
	"encoding/json"
	"fmt"
	"html"
	"strconv"
	"strings"
	"time"
	"wholeops_erp/db"
)

// Print payload construction (Stage 31.1).
//
// PrintBridge (speaking the QZ Tray protocol) takes an array of "data items", each declaring how its payload
// should be interpreted. Two shapes matter here:
//
//	raw    - a byte stream handed straight to the printer, for thermal units
//	         that speak their own command language (ZPL/TSPL/ESC-POS).
//	pixel  - a PDF/HTML/image the agent rasterises through the OS driver.
//
// Which one a given printer needs is recorded on its Printer Master row
// (printer_language, added in db/migrations/migrations_stage31_1_qz_print.sql), so the
// operator configures it once and every print path picks the right encoding
// without a per-screen decision.
//
// Marketplace labels (Myntra, and any other channel that hands back a ready
// shipping label) do not come through here at all - they arrive as a finished
// PDF and are passed through untouched by the pass-through branch in
// handleAgentPrintPayload. Re-rendering a courier's label would risk changing a
// barcode the carrier has to scan.

// AgentDataItem is one entry in a QZ print request's `data` array. Field names
// and values match what qz-tray.js sends, so the tray parses it identically.
type AgentDataItem struct {
	Type   string            `json:"type"`   // "raw" | "pixel"
	Format string            `json:"format"` // "command" | "pdf" | "html" | "image"
	Flavor string            `json:"flavor"` // "plain" | "base64" | "file"
	Data   string            `json:"data"`   // the payload itself
	Opts   map[string]string `json:"options,omitempty"`
}

// AgentPrintPayload is what the browser receives and forwards to the tray.
type AgentPrintPayload struct {
	Format string          `json:"format"` // echoed back for the print log
	Items  []AgentDataItem `json:"items"`
}

// isRawLanguage reports whether a configured printer language is a command
// stream we generate ourselves rather than something the OS driver renders.
func isRawLanguage(language string) bool {
	switch strings.ToUpper(strings.TrimSpace(language)) {
	case "ZPL", "TSPL", "ESC-POS":
		return true
	}
	return false
}

// isESCPOS is deliberately narrower than isRawLanguage: ZPL and TSPL are
// label languages with no concept of a continuously fed receipt, so a
// receipt or invoice sent to a ZPL printer must be rasterised rather than
// emitted as commands. Asking isRawLanguage here would produce a stream the
// printer answers with a blank label.
func isESCPOS(language string) bool {
	return strings.EqualFold(strings.TrimSpace(language), "ESC-POS")
}

// zplEscape neutralises the three characters that would otherwise be read as
// ZPL control characters mid-field, which is how a stray "^" in a customer
// address silently truncates a label.
var zplEscaper = strings.NewReplacer("^", " ", "~", " ", "\\", " ")

func zplEscape(s string) string { return zplEscaper.Replace(s) }

// BuildShippingLabelPayload renders a LogisticsBooking as a 4x6 shipping
// label in whatever language the target printer speaks.
//
// This upgrades what engines/marketplace.go's GenerateShippingLabel could do
// (it returns a plain text block, and says so in its own comment): on a
// thermal printer the AWB now goes out as a real scannable Code 128 symbol
// rather than as digits a courier would have to key in by hand.
func BuildShippingLabelPayload(tenantID, bookingID, printerLanguage string) (*AgentPrintPayload, error) {
	_, data, _, err := fetchLogisticsBooking(tenantID, bookingID)
	if err != nil {
		return nil, err
	}

	carrier, _ := data["carrier"].(string)
	awb, _ := data["awb_number"].(string)
	tracking, _ := data["tracking_number"].(string)
	orderID, _ := data["order_id"].(string)
	pincode, _ := data["destination_pincode"].(string)

	if isRawLanguage(printerLanguage) {
		return &AgentPrintPayload{
			Format: strings.ToUpper(printerLanguage),
			Items: []AgentDataItem{{
				Type:   "raw",
				Format: "command",
				Flavor: "plain",
				Data:   shippingLabelZPL(pincode, carrier, awb, tracking, orderID, bookingID),
			}},
		}, nil
	}

	return &AgentPrintPayload{
		Format: "HTML",
		Items: []AgentDataItem{{
			Type:   "pixel",
			Format: "html",
			Flavor: "plain",
			Data:   shippingLabelHTML(pincode, carrier, awb, tracking, orderID, bookingID),
		}},
	}, nil
}

// shippingLabelZPL lays out a 4x6 label at 203dpi (812 x 1218 dots).
//
// ^PW sets print width and ^LL label length explicitly rather than trusting
// the roll calibration, since an uncalibrated printer otherwise centres the
// content on whatever length it last measured.
func shippingLabelZPL(pincode, carrier, awb, tracking, orderID, bookingID string) string {
	var b strings.Builder
	b.WriteString("^XA\n")
	b.WriteString("^PW812\n")
	b.WriteString("^LL1218\n")
	b.WriteString("^LH0,0\n")
	b.WriteString("^CI28\n") // UTF-8 input, so non-ASCII addresses survive

	// Destination PIN, largest element on the label - it is what a sorter
	// reads first.
	b.WriteString("^FO30,40^A0N,90,90^FD" + zplEscape(pincode) + "^FS\n")
	b.WriteString("^FO30,150^GB752,3,3^FS\n")

	b.WriteString("^FO30,180^A0N,45,45^FD" + zplEscape(carrier) + "^FS\n")

	// Code 128 of the AWB. ^BY3 gives a module width that stays scannable
	// after thermal bleed; ^BCN,160,Y prints the human-readable line too, so
	// the number is still usable if the symbol smudges.
	if awb != "" {
		b.WriteString("^FO30,250^BY3\n")
		b.WriteString("^BCN,160,Y,N,N\n")
		b.WriteString("^FD" + zplEscape(awb) + "^FS\n")
	}

	y := 480
	for _, line := range []struct{ label, value string }{
		{"TRACKING", tracking},
		{"ORDER", orderID},
		{"BOOKING", bookingID},
	} {
		if line.value == "" {
			continue
		}
		b.WriteString(fmt.Sprintf("^FO30,%d^A0N,34,34^FD%s: %s^FS\n", y, line.label, zplEscape(line.value)))
		y += 50
	}

	b.WriteString("^XZ\n")
	return b.String()
}

func shippingLabelHTML(pincode, carrier, awb, tracking, orderID, bookingID string) string {
	row := func(label, value string) string {
		if value == "" {
			return ""
		}
		return "<tr><td class=\"k\">" + html.EscapeString(label) + "</td><td>" + html.EscapeString(value) + "</td></tr>"
	}
	return `<html><head><meta charset="utf-8"><style>
body{font-family:Arial,Helvetica,sans-serif;margin:0;padding:12px;}
.pin{font-size:54px;font-weight:700;line-height:1;}
.carrier{font-size:22px;margin:8px 0 4px;}
hr{border:0;border-top:2px solid #000;margin:8px 0;}
.awb{font-size:30px;font-weight:700;letter-spacing:2px;margin:10px 0;}
table{font-size:15px;border-collapse:collapse;}
td{padding:2px 0;} td.k{font-weight:700;padding-right:10px;}
</style></head><body>
<div class="pin">` + html.EscapeString(pincode) + `</div><hr>
<div class="carrier">` + html.EscapeString(carrier) + `</div>
<div class="awb">` + html.EscapeString(awb) + `</div>
<table>` + row("Tracking", tracking) + row("Order", orderID) + row("Booking", bookingID) + `</table>
</body></html>`
}

// defaultStickerZPL is the pre-Stage-52 hardcoded 3-line label (name,
// barcode, SKU). Used whenever a label has no resolved StickerTemplate, or
// one whose elements turned out empty/malformed - the fallback that keeps
// every tenant who hasn't configured a category template unaffected.
func defaultStickerZPL(label StickerLabel) string {
	name := label.Name
	if name == "" {
		name = label.SKU
	}
	var b strings.Builder
	b.WriteString("^XA\n^CI28\n")
	b.WriteString("^FO20,20^A0N,32,32^FD" + zplEscape(truncateRunes(name, 30)) + "^FS\n")
	if label.Barcode != "" {
		b.WriteString("^FO20,60^BY2\n^BCN,90,Y,N,N\n^FD" + zplEscape(label.Barcode) + "^FS\n")
	}
	b.WriteString("^FO20,190^A0N,26,26^FDSKU: " + zplEscape(label.SKU) + "^FS\n")
	b.WriteString("^XZ\n")
	return b.String()
}

// mmToDots converts a millimetre measurement to printer dots at dpi.
func mmToDots(mm, dpi float64) int {
	return int(mm / 25.4 * dpi)
}

// zplStickerElement emits one StickerElement's ^FO/^FD (or barcode) commands
// at dpi. Alignment/width-clipping is delegated to ZPL's own ^FB (Field
// Block) command rather than an approximate character-count truncation -
// the printer firmware wraps/clips to the box width itself.
func zplStickerElement(el StickerElement, label StickerLabel, dpi float64) string {
	x, y := mmToDots(el.XMM, dpi), mmToDots(el.YMM, dpi)
	// Stage 58: the studio adds QR/line/box/image elements, which only the
	// browser-side engine (public/sticker-engine.js) renders. This server
	// path is kept for API clients; it prints the text and barcode elements
	// it understands and skips the rest rather than misprinting them.
	switch el.Kind {
	case "", "text":
	case "barcode":
		value := StickerFieldText(el, label)
		if value == "" {
			return ""
		}
		h := mmToDots(el.HMM, dpi)
		return fmt.Sprintf("^FO%d,%d^BY2\n^BCN,%d,Y,N,N\n^FD%s^FS\n", x, y, h, zplEscape(value))
	default:
		return ""
	}
	if el.Kind == "" && el.Field == "barcode" {
		if label.Barcode == "" {
			return ""
		}
		h := mmToDots(el.HMM, dpi)
		if h <= 0 {
			h = mmToDots(14, dpi)
		}
		return fmt.Sprintf("^FO%d,%d^BY2\n^BCN,%d,Y,N,N\n^FD%s^FS\n", x, y, h, zplEscape(label.Barcode))
	}

	text := StickerFieldText(el, label)
	if text == "" {
		return ""
	}
	fontMM := el.FontSizeMM
	if fontMM <= 0 {
		fontMM = 3.5
	}
	fontDots := mmToDots(fontMM, dpi)
	if fontDots <= 0 {
		fontDots = 1
	}

	var fb string
	if el.WMM > 0 {
		justify := "L"
		switch el.Align {
		case "center":
			justify = "C"
		case "right":
			justify = "R"
		}
		fb = fmt.Sprintf("^FB%d,1,0,%s,0", mmToDots(el.WMM, dpi), justify)
	}
	return fmt.Sprintf("^FO%d,%d^A0N,%d,%d%s^FD%s^FS\n", x, y, fontDots, fontDots, fb, zplEscape(text))
}

// BuildStickerPayload renders already-resolved sticker labels for a thermal
// printer. Callers pass the labels PrintStickers/PrintStickersForDocument
// returned, so the SKU validation, print log and reprint-reason handling in
// engines/stickers.go stay the single source of truth for what may be
// printed.
//
// A label carrying no TemplateElements (no StickerTemplate resolved for its
// category, or none configured at all) gets defaultStickerZPL untouched -
// this keeps the feature purely additive. A label that did resolve a
// template is rendered element-by-element, its mm positions converted to
// dots at the printer's own DPI (falling back to 203, the value every
// existing printer/label was already hardcoded to before this Stage).
//
// copies is the manual SKU-scan flow's flat per-SKU count; a label produced
// by PrintStickersForDocument instead carries its own resolved Qty (the
// document line's accepted/transfer quantity, or a caller override), which
// takes precedence per-label so a GRN with different accepted quantities per
// SKU prints the right count for each rather than one flat number for all.
func BuildStickerPayload(labels []StickerLabel, copies int, printer AgentPrinter) *AgentPrintPayload {
	if copies < 1 {
		copies = 1
	}
	if !isRawLanguage(printer.Language) {
		return nil // caller falls back to the existing @media print sheet
	}
	dpi := parseMM(printer.DPI)
	if dpi <= 0 {
		dpi = 203
	}

	var b strings.Builder
	for _, label := range labels {
		labelCopies := copies
		if label.Qty > 0 {
			labelCopies = label.Qty
		}
		elements := ParseStickerElements(label.TemplateElements)
		for i := 0; i < labelCopies; i++ {
			if len(elements) == 0 {
				b.WriteString(defaultStickerZPL(label))
				continue
			}
			b.WriteString("^XA\n^CI28\n")
			for _, el := range elements {
				b.WriteString(zplStickerElement(el, label, dpi))
			}
			b.WriteString("^XZ\n")
		}
	}
	return &AgentPrintPayload{
		Format: strings.ToUpper(printer.Language),
		Items: []AgentDataItem{{
			Type:   "raw",
			Format: "command",
			Flavor: "plain",
			Data:   b.String(),
		}},
	}
}

// BuildPassThroughPayload wraps an already-rendered document - a marketplace
// shipping label or invoice PDF - for printing untouched.
//
// This is the path that carries Myntra/other-channel labels: the courier's
// own PDF is printed exactly as issued, because re-rendering it could alter
// a barcode the carrier scans. base64Data must be raw base64 with no data:
// URI prefix, which is the flavor the print agent expects.
func BuildPassThroughPayload(base64Data, docFormat string, printer AgentPrinter) *AgentPrintPayload {
	format := strings.ToLower(strings.TrimSpace(docFormat))
	if format == "" {
		format = "pdf"
	}

	// A raw command stream for a thermal printer is passed through as-is;
	// the tray decodes the base64 and streams the bytes.
	if format == "command" || isRawLanguage(docFormat) {
		return &AgentPrintPayload{
			Format: strings.ToUpper(docFormat),
			Items: []AgentDataItem{{
				Type:   "raw",
				Format: "command",
				Flavor: "base64",
				Data:   base64Data,
			}},
		}
	}

	item := AgentDataItem{
		Type:   "pixel",
		Format: format,
		Flavor: "base64",
		Data:   base64Data,
	}

	// A 4x6 label sent to a thermal printer driven by its Windows driver
	// must be told its physical size, or the driver scales it to the default
	// paper and clips the barcode.
	if w, h := parseMM(printer.WidthMM), parseMM(printer.HeightMM); w > 0 && h > 0 {
		item.Opts = map[string]string{
			"pageWidth":  strconv.FormatFloat(w/25.4, 'f', 3, 64),
			"pageHeight": strconv.FormatFloat(h/25.4, 'f', 3, 64),
			"units":      "in",
		}
	}

	return &AgentPrintPayload{Format: strings.ToUpper(format), Items: []AgentDataItem{item}}
}

func parseMM(v string) float64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	if err != nil {
		return 0
	}
	return f
}

// truncateRunes clips by rune, not byte, so a multi-byte product name is not
// cut mid-character into an invalid sequence the printer renders as garbage.
func truncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

// ---------------------------------------------------------------------------
// Receipts and invoices (Stage 31.1.9)
//
// Both are re-read from their stored document rather than taken from the
// browser. That is what makes a reprint honest: a receipt printed an hour
// later shows exactly what was rung up, and a tampered client cannot print a
// receipt for a bill that never existed. It is also why these take the whole
// AgentPrinter - a receipt needs the roll width to lay its columns out, which a
// language string alone does not carry.
// ---------------------------------------------------------------------------

// fetchPrintableDocument reads one document's stored data for printing.
//
// Deliberately its own small reader rather than a call into each module's
// engine: printing must never post, transition or lock anything, and the
// module fetchers all sit inside write paths (SELECT ... FOR UPDATE, status
// guards that reject anything not Draft) which a print has no business
// running.
func fetchPrintableDocument(tenantID, doctype, id string) (map[string]interface{}, string, time.Time, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, "", time.Time{}, err
	}
	var dataBytes []byte
	var status string
	var createdAt time.Time
	err = db.DB.QueryRow(fmt.Sprintf(
		`SELECT data, status, created_at FROM %s.documents
		 WHERE doctype = $1 AND id = $2 AND deleted_at IS NULL`, schema),
		doctype, id).Scan(&dataBytes, &status, &createdAt)
	if err != nil {
		return nil, "", time.Time{}, &ValidationError{
			Code:    "GLOBAL-0004",
			Message: fmt.Sprintf("%s %q was not found", doctype, id),
		}
	}
	data := map[string]interface{}{}
	if err := json.Unmarshal(dataBytes, &data); err != nil {
		return nil, "", time.Time{}, err
	}
	return data, status, createdAt, nil
}

// ESC/POS control sequences. Only the handful a receipt actually needs -
// the full command set is large and every extra sequence is one more thing a
// given printer model may not implement, which shows up as literal escape
// characters on the paper rather than as an error.
const (
	escInit        = "\x1b@"         // ESC @   - reset to a known state
	escAlignLeft   = "\x1ba\x00"     // ESC a 0
	escAlignCenter = "\x1ba\x01"     // ESC a 1
	escBoldOn      = "\x1bE\x01"     // ESC E 1
	escBoldOff     = "\x1bE\x00"     // ESC E 0
	escDoubleOn    = "\x1d!\x11"     // GS ! 0x11 - double width + double height
	escDoubleOff   = "\x1d!\x00"     // GS ! 0
	escCut         = "\x1dV\x42\x00" // GS V B 0 - feed to the blade and cut
)

// escposColumns is how many Font-A characters fit across the roll.
//
// Defaults to the 80mm retail roll when label_width_mm is not set, because
// that is what a POS receipt printer almost always is. A narrow 58mm unit
// needs label_width_mm = 58 on its Printer record; without it lines would
// wrap. Every line this file emits is clipped to the column count, so a
// wrong setting costs a truncated product name, never a mangled total.
func escposColumns(widthMM string) int {
	w := parseMM(widthMM)
	if w > 0 && w < 76 {
		return 32
	}
	return 42
}

// receiptDiscountLabel is a discount type's line on the till receipt (346.4).
// Each fits 22 characters, so it is not clipped beside an amount on a 58 mm
// roll. A lowered line price is already in the prices, hence "(in price)".
func receiptDiscountLabel(key string) string {
	switch key {
	case DiscountManualItem:
		return "Manual item (in price)"
	case DiscountReturnRedemption:
		return "Return redemption"
	default:
		return DiscountTypeLabel(key) + " discount"
	}
}

// escposRow lays out a label on the left and an amount flush right, which is
// the only layout primitive a receipt needs. The amount always survives
// intact - the description is what gets clipped - because a customer
// checking a receipt is checking the numbers.
func escposRow(left, right string, cols int) string {
	if cols < 8 {
		cols = 32
	}
	if right == "" {
		// A full-width row of trailing spaces is wasted ribbon travel on a
		// thermal head and shows up as a ragged right edge on the paper.
		return truncateRunes(left, cols) + "\n"
	}
	r := truncateRunes(right, cols-1)
	l := truncateRunes(left, cols-len([]rune(r))-1)
	pad := cols - len([]rune(l)) - len([]rune(r))
	if pad < 1 {
		pad = 1
	}
	return l + strings.Repeat(" ", pad) + r + "\n"
}

func escposCentered(s string, cols int) string {
	s = truncateRunes(s, cols)
	pad := (cols - len([]rune(s))) / 2
	if pad < 0 {
		pad = 0
	}
	return strings.Repeat(" ", pad) + s + "\n"
}

// escposWrap breaks free text (a bill's remarks, ask 260.3) into lines of at
// most cols characters, at spaces where it can, so nothing runs off the roll.
func escposWrap(s string, cols int) string {
	if cols < 8 {
		cols = 32
	}
	var b strings.Builder
	line := []rune{}
	flush := func() {
		if len(line) > 0 {
			b.WriteString(string(line) + "\n")
			line = line[:0]
		}
	}
	for _, word := range strings.Fields(s) {
		w := []rune(word)
		for len(w) > cols { // a word longer than the roll
			flush()
			b.WriteString(string(w[:cols]) + "\n")
			w = w[cols:]
		}
		if len(line) > 0 && len(line)+1+len(w) > cols {
			flush()
		}
		if len(line) > 0 {
			line = append(line, ' ')
		}
		line = append(line, w...)
	}
	flush()
	return b.String()
}

func money(v float64) string { return strconv.FormatFloat(v, 'f', 2, 64) }

// receiptTotals is what a completed POSCart adds up to, recomputed from the
// stored cart exactly the way engines/pos_checkout.go does it.
//
// The int() truncation on each line is not a rounding choice made here - it
// is what FinalizePOSCheckout books to the GL and what handleCheckout tells
// the cashier to collect. Computing it any more precisely would print a
// total that disagrees with the money actually taken.
type receiptTotals struct {
	saleTotal       float64
	loyaltyDiscount float64
	offerDiscount   float64
	roundOff        float64
	amountDue       float64
}

// BuildReceiptPayload renders a completed POS sale as a receipt.
//
// Only a Paid cart prints. A Draft or Pending Approval cart is money not yet
// collected and a Failed one is a sale that did not happen, so a receipt for
// either would be a receipt for nothing - it is refused with GLOBAL-0019
// rather than printed with a caveat, because a printed receipt is what a
// customer walks out with.
func BuildReceiptPayload(tenantID, cartNumber string, printer AgentPrinter) (*AgentPrintPayload, error) {
	data, status, createdAt, err := fetchPrintableDocument(tenantID, "POSCart", cartNumber)
	if err != nil {
		return nil, err
	}
	if status != "Paid" {
		return nil, &ValidationError{
			Code: "GLOBAL-0019",
			Message: fmt.Sprintf("sale %s is %s, not Paid - a receipt can only be printed for a completed sale",
				cartNumber, strings.ToLower(status)),
		}
	}

	location, _ := data["location"].(string)
	paymentMode, _ := data["payment_mode"].(string)
	// Stage 85.D1: the bill says its bill number; a sale finalised before the
	// server issued them keeps its cart number.
	billNo := cartNumber
	if b, _ := data["bill_number"].(string); strings.TrimSpace(b) != "" {
		billNo = b
	}
	// Stage 85.C3 (77.3): the customer's name and real number, never the code.
	customerID, _ := data["customer_id"].(string)
	customer := ReceiptCustomerLine(tenantID, customerID)
	// Stage 53.12: which shop, and which company. Before this the header was
	// the bare location code and nothing else - a customer could not tell
	// which branch of a chain had sold to them, and it would not stand up as a
	// tax document. ReceiptStoreHeader degrades rather than failing, so an
	// incompletely configured store still prints a receipt.
	store := ReceiptStoreHeader(tenantID, location)
	cashier, _ := data["cashier"].(string)
	// Ask 260.3: the cashier's remarks. Checkout cleans them; cleaned again
	// here so no stored cart can put a control byte on the printer.
	remarks := strings.TrimSpace(strings.Map(func(c rune) rune {
		if c < ' ' || c == 0x7f {
			return ' '
		}
		return c
	}, pimString(data["remarks"])))
	nextCoupon := issuedCouponFromCart(data).Line() // 397.4: the coupon this bill earned

	var totals receiptTotals
	type receiptLine struct {
		sku    string
		qty    int
		amount float64
	}
	lines := []receiptLine{}
	if items, ok := data["items"].([]interface{}); ok {
		for _, raw := range items {
			item, ok := raw.(map[string]interface{})
			if !ok {
				continue
			}
			sku, _ := item["sku"].(string)
			qty := int(numFromInterface(item["qty"]))
			amount := float64(int(numFromInterface(item["sale_price"])) * qty)
			// Stage 72: an item kept off the customer's bill (Customer bill =
			// Hidden) is not printed - unless it carries money, which must show.
			if mode, _ := item["bill_mode"].(string); mode == BillHidden && amount == 0 {
				continue
			}
			lines = append(lines, receiptLine{sku: sku, qty: qty, amount: amount})
			totals.saleTotal += amount
		}
	}

	// Stage 30.7 stores applied_offers/offer_discount on the cart precisely so
	// the receipt can reconstruct how the bill's price was reached, and Stage
	// 30.2.5 stores redeem_points for the same reason. The redemption value is
	// recomputed through LoyaltyRedemptionValue rather than re-read from the
	// ledger, so this stays a pure read - printing must not touch a balance.
	totals.offerDiscount = numFromInterface(data["offer_discount"])
	// Stage 73.1.6: the money tenders of a split bill, printed under the total.
	moneyPaid := map[string]int64{}
	if alloc, ok := data["allocation"].([]interface{}); ok && len(alloc) > 0 {
		// Stage 73.1.1: a posted sale records what points actually paid - after
		// the cap - so the receipt prints that, not the cashier's intent.
		for _, raw := range alloc {
			if a, ok := raw.(map[string]interface{}); ok {
				for key, v := range paiseMapFrom(a["tenders"]) {
					switch key {
					case TenderLoyaltyPoints:
						totals.loyaltyDiscount += PaiseToRupees(v)
					case TenderGiftCard:
					default:
						moneyPaid[key] += v
					}
				}
			}
		}
	} else if pts := int(numFromInterface(data["redeem_points"])); pts > 0 {
		totals.loyaltyDiscount = PaiseToRupees(LoyaltyRedemptionValuePaise(tenantID, pts))
		if net := totals.saleTotal - totals.offerDiscount; totals.loyaltyDiscount > net {
			// FinalizePOSCheckout caps an over-redemption at the net bill and
			// returns the remainder; the receipt has to show the same cap or it
			// prints a negative amount due.
			totals.loyaltyDiscount = net
		}
	}
	// Stage 94.15: a sale posted since then is paid to the whole rupee.
	totals.roundOff = numFromInterface(data["round_off"])
	totals.amountDue = totals.saleTotal - totals.loyaltyDiscount - totals.offerDiscount + totals.roundOff
	var splitLines []receiptLine
	if len(moneyPaid) > 1 {
		paymentMode = "Split"
		for _, mode := range sortedPaiseKeys(moneyPaid) {
			splitLines = append(splitLines, receiptLine{sku: mode, amount: PaiseToRupees(moneyPaid[mode])})
		}
	} else if p := moneyPaid[TenderExchangeCredit]; p > 0 {
		// 346.4: a return's credit is named even when it paid the whole bill.
		splitLines = append(splitLines, receiptLine{sku: TenderExchangeCredit, amount: PaiseToRupees(p)})
	}
	// Stage 72.8: gift cards that paid part of the bill print as tenders (masked).
	var giftTenders []receiptLine
	if raw, ok := data["gift_card_tenders"].([]interface{}); ok {
		for _, v := range raw {
			if m, ok := v.(map[string]interface{}); ok {
				amt := PaiseToRupees(int64(numFromInterface(m["amount_paise"])))
				giftTenders = append(giftTenders, receiptLine{sku: pimString(m["card"]), amount: amt})
				totals.amountDue -= amt
			}
		}
	}

	// 346.4: the offer discount printed by type, each named. A bill whose
	// offers do not add up to its offer discount (saved before the offers
	// were kept) prints the one line it always did.
	types := BillDiscountTypes(data)
	var offerLines []receiptLine
	var offerSum int64
	for _, k := range offerDiscountTypes {
		if v := types[k]; v > 0 {
			offerLines = append(offerLines, receiptLine{sku: receiptDiscountLabel(k), amount: v})
			offerSum += RupeesToPaise(v)
		}
	}
	if offerSum != RupeesToPaise(totals.offerDiscount) {
		offerLines = nil
		if totals.offerDiscount > 0 {
			offerLines = []receiptLine{{sku: "Offer discount", amount: totals.offerDiscount}}
		}
	}
	// A line price the cashier lowered is already in the prices above, so it
	// is named but not taken off again.
	manualItem := types[DiscountManualItem]
	giftLabel := func(card string) string {
		if card == "Store credit" {
			return receiptDiscountLabel(DiscountReturnRedemption)
		}
		return "Gift card " + card
	}
	splitLabel := func(mode string) string {
		if mode == TenderExchangeCredit {
			return receiptDiscountLabel(DiscountReturnRedemption)
		}
		return "Paid by " + mode
	}

	appliedOffers := []string{}
	if offers, ok := data["applied_offers"].([]interface{}); ok {
		for _, raw := range offers {
			offer, ok := raw.(map[string]interface{})
			if !ok {
				continue
			}
			name, _ := offer["name"].(string)
			if name == "" {
				name, _ = offer["code"].(string)
			}
			if name != "" {
				appliedOffers = append(appliedOffers, name)
			}
		}
	}

	if isESCPOS(printer.Language) {
		cols := escposColumns(printer.WidthMM)
		var b strings.Builder
		b.WriteString(escInit)
		b.WriteString(escAlignCenter)
		b.WriteString(escBoldOn + escDoubleOn)
		// The legal entity is the name the bill is FROM, so it takes the
		// double-height line when there is one; "Sales Receipt" drops to a
		// normal line beneath it rather than being lost.
		if store.EntityName != "" {
			b.WriteString(store.EntityName + "\n")
			b.WriteString(escDoubleOff + escBoldOff)
			b.WriteString("Sales Receipt\n")
		} else {
			b.WriteString("Sales Receipt\n")
			b.WriteString(escDoubleOff + escBoldOff)
		}
		b.WriteString(store.Line() + "\n")
		if store.Address != "" {
			b.WriteString(store.Address + "\n")
		}
		if store.GSTIN != "" {
			b.WriteString("GSTIN " + store.GSTIN + "\n")
		}
		if store.State != "" {
			b.WriteString(store.State + "\n")
		}
		b.WriteString("Bill No: " + billNo + "\n")
		b.WriteString(createdAt.Format("02 Jan 2006 15:04") + "\n")
		if cashier != "" {
			b.WriteString("Cashier: " + cashier + "\n")
		}
		if customer != "" {
			b.WriteString("Customer: " + customer + "\n")
		}
		b.WriteString(escAlignLeft)
		b.WriteString(strings.Repeat("-", cols) + "\n")

		for _, line := range lines {
			b.WriteString(escposRow(fmt.Sprintf("%s x%d", line.sku, line.qty), money(line.amount), cols))
		}
		b.WriteString(strings.Repeat("-", cols) + "\n")

		if manualItem > 0 {
			b.WriteString(escposRow(receiptDiscountLabel(DiscountManualItem), money(manualItem), cols))
		}
		if totals.loyaltyDiscount > 0 || totals.offerDiscount > 0 {
			b.WriteString(escposRow("Subtotal", money(totals.saleTotal), cols))
		}
		for _, name := range appliedOffers {
			b.WriteString(escposRow("Offer: "+name, "", cols))
		}
		for _, o := range offerLines {
			b.WriteString(escposRow(o.sku, "-"+money(o.amount), cols))
		}
		if totals.loyaltyDiscount > 0 {
			b.WriteString(escposRow(receiptDiscountLabel(DiscountLoyalty), "-"+money(totals.loyaltyDiscount), cols))
		}
		if totals.roundOff != 0 {
			b.WriteString(escposRow("Round off", fmt.Sprintf("%+.2f", totals.roundOff), cols))
		}
		for _, g := range giftTenders {
			b.WriteString(escposRow(giftLabel(g.sku), "-"+money(g.amount), cols))
		}
		b.WriteString(escBoldOn)
		b.WriteString(escposRow("TOTAL ("+paymentMode+")", money(totals.amountDue), cols))
		b.WriteString(escBoldOff)
		for _, s := range splitLines {
			b.WriteString(escposRow("  "+splitLabel(s.sku), money(s.amount), cols))
		}
		if remarks != "" {
			b.WriteString(escposWrap("Remarks: "+remarks, cols))
		}
		if nextCoupon != "" {
			b.WriteString(escposWrap(nextCoupon, cols))
		}
		b.WriteString(strings.Repeat("-", cols) + "\n")
		b.WriteString(escAlignCenter)
		b.WriteString(escposCentered("Thank you", cols))
		b.WriteString("\n\n\n")
		b.WriteString(escCut)

		return &AgentPrintPayload{
			Format: "ESC-POS",
			Items: []AgentDataItem{{
				Type:   "raw",
				Format: "command",
				Flavor: "plain",
				Data:   b.String(),
			}},
		}, nil
	}

	// Anything else - an A4 laser, a PDF driver, a ZPL label unit someone set
	// as the receipt printer - goes through the OS driver as HTML.
	var rows strings.Builder
	for _, line := range lines {
		rows.WriteString("<tr><td>" + html.EscapeString(fmt.Sprintf("%s x%d", line.sku, line.qty)) +
			"</td><td class=\"r\">" + money(line.amount) + "</td></tr>")
	}
	if manualItem > 0 {
		rows.WriteString("<tr><td>" + receiptDiscountLabel(DiscountManualItem) + "</td><td class=\"r\">" + money(manualItem) + "</td></tr>")
	}
	if totals.loyaltyDiscount > 0 || totals.offerDiscount > 0 {
		rows.WriteString("<tr><td>Subtotal</td><td class=\"r\">" + money(totals.saleTotal) + "</td></tr>")
	}
	for _, name := range appliedOffers {
		rows.WriteString("<tr><td colspan=\"2\">Offer: " + html.EscapeString(name) + "</td></tr>")
	}
	for _, o := range offerLines {
		rows.WriteString("<tr><td>" + html.EscapeString(o.sku) + "</td><td class=\"r\">-" + money(o.amount) + "</td></tr>")
	}
	if totals.loyaltyDiscount > 0 {
		rows.WriteString("<tr><td>" + receiptDiscountLabel(DiscountLoyalty) + "</td><td class=\"r\">-" + money(totals.loyaltyDiscount) + "</td></tr>")
	}
	if totals.roundOff != 0 {
		rows.WriteString("<tr><td>Round off</td><td class=\"r\">" + fmt.Sprintf("%+.2f", totals.roundOff) + "</td></tr>")
	}
	// 346.4: the gift cards and store credit the ESC-POS branch prints too.
	for _, g := range giftTenders {
		rows.WriteString("<tr><td>" + html.EscapeString(giftLabel(g.sku)) + "</td><td class=\"r\">-" + money(g.amount) + "</td></tr>")
	}

	customerLine := ""
	if customer != "" {
		customerLine = "<div>Customer: " + html.EscapeString(customer) + "</div>"
	}
	// Stage 53.12: the same header the ESC-POS branch above builds. Kept
	// deliberately in step - a receipt that reads differently depending on
	// which printer it reached is the defect 31.1.9 already found once.
	var storeHeader strings.Builder
	if store.EntityName != "" {
		storeHeader.WriteString(`<div class="t">` + html.EscapeString(store.EntityName) + `</div><div>Sales Receipt</div>`)
	} else {
		storeHeader.WriteString(`<div class="t">Sales Receipt</div>`)
	}
	storeHeader.WriteString(`<div>` + html.EscapeString(store.Line()) + `</div>`)
	if store.Address != "" {
		storeHeader.WriteString(`<div>` + html.EscapeString(store.Address) + `</div>`)
	}
	if store.GSTIN != "" {
		storeHeader.WriteString(`<div>GSTIN ` + html.EscapeString(store.GSTIN) + `</div>`)
	}
	if store.State != "" {
		storeHeader.WriteString(`<div>` + html.EscapeString(store.State) + `</div>`)
	}
	cashierLine := ""
	if cashier != "" {
		cashierLine = "<div>Cashier: " + html.EscapeString(cashier) + "</div>"
	}
	return &AgentPrintPayload{
		Format: "HTML",
		Items: []AgentDataItem{{
			Type:   "pixel",
			Format: "html",
			Flavor: "plain",
			Data: `<html><head><meta charset="utf-8"><style>
body{font-family:"Courier New",monospace;margin:0;padding:10px;font-size:13px;}
.c{text-align:center;} .t{font-size:20px;font-weight:700;}
hr{border:0;border-top:1px dashed #000;margin:6px 0;}
table{width:100%;border-collapse:collapse;} td{padding:1px 0;} td.r{text-align:right;}
.total td{font-weight:700;font-size:15px;padding-top:4px;}
</style></head><body>
<div class="c">` + storeHeader.String() + `
<div>Bill No: ` + html.EscapeString(billNo) + `</div>
<div>` + createdAt.Format("02 Jan 2006 15:04") + `</div>` + cashierLine + customerLine + `</div><hr>
<table>` + rows.String() + `<tr class="total"><td>TOTAL (` + html.EscapeString(paymentMode) + `)</td>
<td class="r">` + money(totals.amountDue) + `</td></tr>` + func() string {
				out := ""
				for _, s := range splitLines {
					out += `<tr><td>&nbsp; ` + html.EscapeString(splitLabel(s.sku)) + `</td><td class="r">` + money(s.amount) + `</td></tr>`
				}
				return out
			}() + `</table>` + func() string {
				if remarks == "" {
					return ""
				}
				return `<div>Remarks: ` + html.EscapeString(remarks) + `</div>`
			}() + func() string {
				if nextCoupon == "" {
					return ""
				}
				return `<div><b>` + html.EscapeString(nextCoupon) + `</b></div>`
			}() + `<hr>
<div class="c">Thank you</div>
</body></html>`,
		}},
	}, nil
}

// BuildInvoicePayload renders a SalesInvoice for the invoice printer.
//
// Any status prints, unlike a receipt: a Draft invoice is a legitimate thing
// to hand a customer as a proforma. What it must not do is look like a
// posted one, so the status is stamped on the document itself rather than
// being checked away - a Draft prints saying "DRAFT".
func BuildInvoicePayload(tenantID, invoiceID string, printer AgentPrinter) (*AgentPrintPayload, error) {
	data, status, createdAt, err := fetchPrintableDocument(tenantID, "SalesInvoice", invoiceID)
	if err != nil {
		return nil, err
	}
	// Stage 75.2.8: an e-invoiced sale prints its IRN and the IRP's signed QR,
	// which the browser sheet draws - silent printing gives way to it. One on
	// its way to the IRP prints "IRN PENDING".
	irnPending := false
	if badges, _ := EInvoiceBadges(tenantID, "SalesInvoice", invoiceID); badges != nil {
		switch badges[invoiceID].State {
		case IRPStateAcknowledged:
			return nil, &ValidationError{Code: "EINV-0986", Message: "invoice " + invoiceID + " carries its IRN and the IRP's signed QR - it prints from the browser"}
		case "", IRPStateNotRequired, IRPStateCancelled:
		default:
			irnPending = true
		}
	}

	number, _ := data["invoice_number"].(string)
	if number == "" {
		number = invoiceID
	}
	customer, _ := data["customer"].(string)
	location, _ := data["location"].(string)
	// Stage 60.5: an invoice names the customer and the store, never their
	// internal codes. Either lookup failing falls back to the stored value.
	if customer != "" {
		if cust, _, errC := fetchDocData(tenantID, "Customer", customer); errC == nil && cust != nil {
			if n := strings.TrimSpace(pimString(cust["name"])); n != "" {
				customer = n
			}
		}
	}
	if location != "" {
		location = ReceiptStoreHeader(tenantID, location).Line()
	}
	amount := numFromInterface(data["total_amount"])
	customerRef := strings.TrimSpace(pimString(data["customer_reference"])) // Stage 73.2.9

	if isESCPOS(printer.Language) {
		cols := escposColumns(printer.WidthMM)
		var b strings.Builder
		b.WriteString(escInit)
		b.WriteString(escAlignCenter)
		b.WriteString(escBoldOn + escDoubleOn)
		b.WriteString("Tax Invoice\n")
		b.WriteString(escDoubleOff + escBoldOff)
		if status != "Approved" && status != "Paid" {
			b.WriteString(strings.ToUpper(status) + "\n")
		}
		if irnPending {
			b.WriteString("IRN PENDING\n")
		}
		b.WriteString(escAlignLeft)
		b.WriteString(strings.Repeat("-", cols) + "\n")
		b.WriteString(escposRow("Invoice", number, cols))
		b.WriteString(escposRow("Date", createdAt.Format("02 Jan 2006"), cols))
		if customer != "" {
			b.WriteString(escposRow("Customer", customer, cols))
		}
		if customerRef != "" {
			b.WriteString(escposRow("Cust PO/Ref", customerRef, cols))
		}
		if location != "" {
			b.WriteString(escposRow("Store", location, cols))
		}
		b.WriteString(escposRow("Status", status, cols))
		b.WriteString(strings.Repeat("-", cols) + "\n")
		b.WriteString(escBoldOn)
		b.WriteString(escposRow("TOTAL", money(amount), cols))
		b.WriteString(escBoldOff)
		b.WriteString("\n\n\n")
		b.WriteString(escCut)

		return &AgentPrintPayload{
			Format: "ESC-POS",
			Items: []AgentDataItem{{
				Type:   "raw",
				Format: "command",
				Flavor: "plain",
				Data:   b.String(),
			}},
		}, nil
	}

	watermark := ""
	if status != "Approved" && status != "Paid" {
		watermark = `<div class="draft">` + html.EscapeString(strings.ToUpper(status)) + `</div>`
	}
	if irnPending {
		watermark += `<div class="draft">IRN PENDING</div>`
	}
	row := func(label, value string) string {
		if value == "" {
			return ""
		}
		return "<tr><td class=\"k\">" + html.EscapeString(label) + "</td><td>" + html.EscapeString(value) + "</td></tr>"
	}
	return &AgentPrintPayload{
		Format: "HTML",
		Items: []AgentDataItem{{
			Type:   "pixel",
			Format: "html",
			Flavor: "plain",
			Data: `<html><head><meta charset="utf-8"><style>
body{font-family:Arial,Helvetica,sans-serif;margin:0;padding:28px;font-size:14px;}
h1{font-size:26px;margin:0 0 2px;}
.draft{color:#b91c1c;font-size:16px;font-weight:700;letter-spacing:3px;margin-bottom:10px;}
hr{border:0;border-top:2px solid #000;margin:14px 0;}
table{border-collapse:collapse;} td{padding:4px 0;} td.k{font-weight:700;padding-right:20px;}
.total{margin-top:24px;font-size:22px;font-weight:700;}
</style></head><body>
<h1>Tax Invoice</h1>` + watermark + `<hr>
<table>` + row("Invoice", number) + row("Date", createdAt.Format("02 Jan 2006")) +
				row("Customer", customer) + row("Customer PO / Ref", customerRef) + row("Store", location) + row("Status", status) + `</table>
<div class="total">Total: ` + money(amount) + `</div>
</body></html>`,
		}},
	}, nil
}

// BuildPurchaseOrderAgentPayload renders a Purchase Order for silent printing
// (Stage 40.10). It reuses BuildPurchaseOrderPrint (Stage 40.1.5) unchanged -
// the same party resolution and re-priced-from-lines totals the browser
// fallback sheet (public/app.js renderPOPrintSheet) already uses - so the
// silent copy and the browser copy can never disagree on what a vendor is
// held to. Only the rendering is new.
func BuildPurchaseOrderAgentPayload(tenantID, poID string, printer AgentPrinter) (*AgentPrintPayload, error) {
	po, err := BuildPurchaseOrderPrint(tenantID, poID)
	if err != nil {
		return nil, err
	}
	return renderPurchaseOrderPayload(po, printer), nil
}

func renderPurchaseOrderPayload(po POPrint, printer AgentPrinter) *AgentPrintPayload {
	// Same rule as BuildInvoicePayload: a Draft PO is a legitimate document to
	// print (e.g. for internal sign-off before sending), so it prints - but
	// stamped, never mistaken for an issued one. Matches the ==
	// "Approved" check the browser sheet uses (public/app.js renderPOPrintSheet).
	draft := po.Status != "Approved"

	if isESCPOS(printer.Language) {
		cols := escposColumns(printer.WidthMM)
		var b strings.Builder
		b.WriteString(escInit)
		b.WriteString(escAlignCenter)
		b.WriteString(escBoldOn + escDoubleOn)
		b.WriteString("Purchase Order\n")
		b.WriteString(escDoubleOff + escBoldOff)
		if draft {
			b.WriteString(strings.ToUpper(po.Status) + "\n")
		}
		b.WriteString(escAlignLeft)
		b.WriteString(strings.Repeat("-", cols) + "\n")
		b.WriteString(escposRow("PO No", po.PONumber, cols))
		if po.OrderDate != "" {
			b.WriteString(escposRow("Date", po.OrderDate, cols))
		}
		b.WriteString(escposRow("Vendor", po.Vendor.Name, cols))
		if po.ShipTo != "" {
			b.WriteString(escposRow("Ship to", po.ShipTo, cols))
		}
		b.WriteString(strings.Repeat("-", cols) + "\n")
		for _, l := range po.Lines {
			label := l.SKU
			if l.ItemName != "" {
				label = l.ItemName
			}
			b.WriteString(escposRow(fmt.Sprintf("%dx %s", l.Qty, label), money(l.LineTotal), cols))
		}
		b.WriteString(strings.Repeat("-", cols) + "\n")
		if po.Breakdown.Interstate {
			b.WriteString(escposRow("IGST", money(po.Breakdown.IGST), cols))
		} else {
			b.WriteString(escposRow("CGST", money(po.Breakdown.CGST), cols))
			b.WriteString(escposRow("SGST", money(po.Breakdown.SGST), cols))
		}
		if po.RoundOff != 0 {
			b.WriteString(escposRow("Round off", fmt.Sprintf("%+.2f", po.RoundOff), cols))
		}
		b.WriteString(escBoldOn)
		b.WriteString(escposRow("GRAND TOTAL", money(po.GrandTotal), cols))
		b.WriteString(escBoldOff)
		b.WriteString("\n\n\n")
		b.WriteString(escCut)

		return &AgentPrintPayload{
			Format: "ESC-POS",
			Items: []AgentDataItem{{
				Type:   "raw",
				Format: "command",
				Flavor: "plain",
				Data:   b.String(),
			}},
		}
	}

	watermark := ""
	if draft {
		watermark = `<div class="draft">` + html.EscapeString(strings.ToUpper(po.Status)) + `</div>`
	}
	metaRow := func(label, value string) string {
		if value == "" {
			return ""
		}
		return `<div><strong>` + html.EscapeString(label) + `:</strong> ` + html.EscapeString(value) + `</div>`
	}
	party := func(title string, p POParty) string {
		out := `<div class="party"><div class="ptitle">` + html.EscapeString(title) + `</div>` +
			`<div class="pname">` + html.EscapeString(firstNonEmpty(p.Name, "—")) + `</div>`
		if p.Address != "" {
			out += `<div>` + html.EscapeString(p.Address) + `</div>`
		}
		if p.GSTIN != "" {
			out += `<div>GSTIN: ` + html.EscapeString(p.GSTIN) + `</div>`
		}
		if p.State != "" && p.State != "Not set" {
			out += `<div>State: ` + html.EscapeString(p.State) + `</div>`
		}
		return out + `</div>`
	}

	var rows strings.Builder
	for i, l := range po.Lines {
		gst := "—"
		if l.GSTRate > 0 {
			gst = strconv.FormatFloat(l.GSTRate, 'f', -1, 64) + "%"
		} else if l.Treatment != "" && l.Treatment != "Taxable" {
			gst = html.EscapeString(l.Treatment)
		}
		item := html.EscapeString(l.SKU)
		if l.ItemName != "" {
			item += `<div class="iname">` + html.EscapeString(l.ItemName) + `</div>`
		}
		rows.WriteString(fmt.Sprintf(
			`<tr><td>%d</td><td>%s</td><td>%s</td><td class="num">%d</td><td class="num">%s</td><td class="num">%s</td><td class="num">%s</td><td class="num">%s</td></tr>`,
			i+1, item, html.EscapeString(l.HSNCode), l.Qty, money(l.Rate), gst, money(l.Taxable), money(l.LineTotal)))
	}

	// No MRP column, deliberately - same rule as the browser sheet: the
	// server-computed POPrint never carried it in the first place, and the
	// buying side's expected retail price is not the vendor's business.
	taxRows := `<tr><td>Taxable value</td><td class="num">` + money(po.Breakdown.TaxableAmount) + `</td></tr>`
	if po.Breakdown.Interstate {
		taxRows += `<tr><td>IGST</td><td class="num">` + money(po.Breakdown.IGST) + `</td></tr>`
	} else {
		taxRows += `<tr><td>CGST</td><td class="num">` + money(po.Breakdown.CGST) + `</td></tr>` +
			`<tr><td>SGST</td><td class="num">` + money(po.Breakdown.SGST) + `</td></tr>`
	}

	words := ""
	if po.AmountInWords != "" {
		words = `<div class="words">` + html.EscapeString(po.AmountInWords) + `</div>`
	}

	return &AgentPrintPayload{
		Format: "HTML",
		Items: []AgentDataItem{{
			Type:   "pixel",
			Format: "html",
			Flavor: "plain",
			Data: `<html><head><meta charset="utf-8"><style>` + poPrintCSS + `</style></head><body>
<h1>Purchase Order</h1>` + watermark + `<hr>
` + metaRow("PO No", po.PONumber) + metaRow("Date", po.OrderDate) + metaRow("Ship to", po.ShipTo) + `
<div class="parties">` + party("Buyer", po.Buyer) + party("Vendor", po.Vendor) + `</div>
<table><thead><tr><th>#</th><th>Item</th><th>HSN</th><th class="num">Qty</th><th class="num">Rate</th><th class="num">GST%</th><th class="num">Taxable</th><th class="num">Amount</th></tr></thead>
<tbody>` + rows.String() + `</tbody></table>
<table class="totals">` + taxRows + `<tr class="grand"><td>Grand Total</td><td class="num">` + money(po.GrandTotal) + `</td></tr></table>` +
				words + `
<div class="foot"><div>Prices are <strong>` + html.EscapeString(po.GSTMode) + `</strong> of GST.</div><div>Authorised Signatory</div></div>
</body></html>`,
		}},
	}
}

const poPrintCSS = `
body{font-family:Arial,Helvetica,sans-serif;margin:0;padding:24px;font-size:12px;}
h1{font-size:22px;margin:0 0 2px;}
.draft{color:#b91c1c;font-size:14px;font-weight:700;letter-spacing:3px;margin-bottom:8px;}
hr{border:0;border-top:2px solid #000;margin:10px 0;}
.parties{display:flex;justify-content:space-between;margin:10px 0;}
.party{max-width:48%;}
.ptitle{font-weight:700;text-transform:uppercase;font-size:10px;color:#555;}
.pname{font-weight:700;font-size:14px;}
table{border-collapse:collapse;width:100%;margin-bottom:10px;}
th,td{padding:4px 6px;border-bottom:1px solid #ddd;text-align:left;}
td.num,th.num{text-align:right;}
.iname{font-size:10px;color:#555;}
.totals{width:260px;margin-left:auto;}
.totals td{border:0;padding:2px 6px;}
.grand td{font-weight:700;font-size:15px;border-top:2px solid #000;}
.words{margin-top:6px;font-style:italic;font-size:11px;}
.foot{margin-top:20px;display:flex;justify-content:space-between;font-size:11px;}
`
