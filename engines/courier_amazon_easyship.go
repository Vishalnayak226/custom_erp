package engines

// 402.5: Amazon Easy Ship. The order is picked and packed here, and Amazon's
// own courier collects it: Amazon books the pickup slot, gives the tracking
// number and the label, and marks the order shipped itself at pickup. It is a
// courier on the Ship screen like Delhivery, with no key of its own: it signs
// in with the order's Amazon channel. The Easy Ship API (2022-03-23) lists
// pickup slots by the box's size and weight and schedules the package in the
// earliest one; the label comes through the Feeds API as an Easy Ship
// document. It has no cancel call: an order cancelled in Seller Central
// reaches the OMS on the next order pull.

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
	"wholeops_erp/db"
)

// EasyShipCarrier is the courier's name on bookings, and the order's
// channel_shipping when Amazon's courier collects it.
const EasyShipCarrier = "Amazon Easy Ship"

const (
	// channelCourierOrderKey carries the marketplace's order id in the
	// credential map handed to a channel courier.
	channelCourierOrderKey = "_channel_order_id"
	easyShipLabelJobType   = "amazon.easyship.label"
	easyShipMinGrams       = 11 // Amazon's smallest package weight
	easyShipLabelMaxBytes  = 20 << 20
)

var errEasyShipLabelPending = errors.New("Amazon is still making the label - checked again shortly")

func init() {
	registerCourierAdapter(amazonEasyShipCourier{})
	RegisterJobHandler(easyShipLabelJobType, fetchEasyShipLabelJob)
}

// channelCourier is a courier run by a marketplace: it books only that
// marketplace's orders and signs in with the order's channel credential.
type channelCourier interface{ channelPlatform() string }

// courierCredentialsFor is what a courier call on bookingID signs in with:
// the courier's own key, or for a channel courier the order's channel
// credential with the marketplace's order id added.
func courierCredentialsFor(tenantID, provider, bookingID string) (map[string]string, error) {
	adapter, err := courierAdapter(provider)
	if err != nil {
		return nil, err
	}
	cc, ok := adapter.(channelCourier)
	if !ok {
		return courierCredentials(tenantID, provider)
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	var channel, ref string
	err = db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(o.data->>'channel', ''), COALESCE(o.data->>'channel_order_id', '')
		FROM %s.documents b LEFT JOIN %s.documents o ON o.doctype = 'SalesOrder' AND o.id = b.data->>'order_id'
		WHERE b.doctype = 'LogisticsBooking' AND b.id = $1`, schema, schema), bookingID).Scan(&channel, &ref)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("booking %s not found", bookingID)
	}
	if err != nil {
		return nil, err
	}
	if channel == "" || ref == "" {
		return nil, fmt.Errorf("booking %s is not for a %s order - %s carries only those", bookingID, cc.channelPlatform(), adapter.Code())
	}
	cfg, err := LoadChannelRuntimeConfig(tenantID, channel)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(cfg.Platform, cc.channelPlatform()) {
		return nil, fmt.Errorf("booking %s is for a %s order - %s carries only %s orders", bookingID, channel, adapter.Code(), cc.channelPlatform())
	}
	cred, err := LoadConnectorCredential(tenantID, channel, cfg.Platform)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(cred)+1)
	for k, v := range cred {
		out[k] = v
	}
	out[channelCourierOrderKey] = ref
	return out, nil
}

// fillChannelCourierRequest adds what a marketplace's courier books by: the
// marketplace's order and line ids, and the packed box's size and weight.
func fillChannelCourierRequest(schema, bookingID string, booking map[string]interface{}, cred map[string]string, req *CourierShipmentRequest) error {
	req.ChannelOrderID = cred[channelCourierOrderKey]
	orderID := courierDataString(booking, "order_id")
	// Amazon takes one Easy Ship package per order.
	var other string
	err := db.DB.QueryRow(fmt.Sprintf(`SELECT id FROM %s.documents WHERE doctype = 'LogisticsBooking' AND deleted_at IS NULL AND id <> $1
		AND data->>'order_id' = $2 AND data->>'carrier' = $3 AND COALESCE(data->>'provider_awb', '') <> ''
		AND status <> 'Cancelled' AND COALESCE(data->>'courier_cancelled_at', '') = '' LIMIT 1`, schema), bookingID, orderID, EasyShipCarrier).Scan(&other)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if other != "" {
		return fmt.Errorf("order %s is already booked with Amazon as %s - Amazon takes one Easy Ship box per order", orderID, other)
	}
	lines, err := channelLineIDs(schema, orderID)
	if err != nil {
		return err
	}
	taskID := courierDataString(booking, "fulfillment_task_id")
	var shipped []struct {
		SKU string  `json:"sku"`
		Qty float64 `json:"qty"`
	}
	if taskID != "" {
		var raw string
		_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(data->'items', '[]'::jsonb)::text FROM %s.documents WHERE doctype = 'FulfillmentTask' AND id = $1`, schema), taskID).Scan(&raw)
		_ = json.Unmarshal([]byte(raw), &shipped)
	}
	if len(shipped) > 0 {
		req.ChannelItems = channelShipmentItems(lines, shipped)
	} else {
		for _, l := range lines {
			req.ChannelItems = append(req.ChannelItems, ConnectorStatusLine{OrderItemID: firstNonEmpty(l.lineID, l.sku), Quantity: l.qty})
		}
	}
	pkgID := courierDataString(booking, "shipping_package_id")
	if pkgID == "" && taskID != "" {
		pkgID, _ = firstLivePackageForTask(schema, taskID)
	}
	if pkgID == "" {
		return fmt.Errorf("booking %s has no packed box - pack it first: Amazon offers a pickup slot by the box's size and weight", bookingID)
	}
	p, err := loadShippingPackage(schema, pkgID)
	if err != nil {
		return err
	}
	if p.LengthCm <= 0 || p.WidthCm <= 0 || p.HeightCm <= 0 || p.WeightKg <= 0 {
		return fmt.Errorf("box %s needs its length, width and height (cm) and weight - Amazon offers a pickup slot by them", pkgID)
	}
	req.LengthCM, req.WidthCM, req.HeightCM = p.LengthCm, p.WidthCm, p.HeightCm
	req.WeightGrams = int(math.Round(p.WeightKg * 1000))
	return nil
}

type amazonEasyShipCourier struct{}

var _ CourierBookingLookup = amazonEasyShipCourier{}

func (amazonEasyShipCourier) Code() string            { return EasyShipCarrier }
func (amazonEasyShipCourier) channelPlatform() string { return "Amazon" }

func easyShipBase(c map[string]string) string { return amazonBase(c) + "/easyShip/2022-03-23" }

type easyShipSlot struct {
	SlotID         string `json:"slotId"`
	StartTime      string `json:"startTime"`
	EndTime        string `json:"endTime"`
	HandoverMethod string `json:"handoverMethod"`
}

type easyShipPackage struct {
	ScheduledPackageID struct {
		AmazonOrderID string `json:"amazonOrderId"`
		PackageID     string `json:"packageId"`
	} `json:"scheduledPackageId"`
	PackageTimeSlot easyShipSlot `json:"packageTimeSlot"`
	Invoice         struct {
		InvoiceNumber string `json:"invoiceNumber"`
	} `json:"invoice"`
	PackageStatus   string `json:"packageStatus"`
	TrackingDetails struct {
		TrackingID string `json:"trackingId"`
	} `json:"trackingDetails"`
}

// awb is the package as the booking keeps it. The slot Amazon booked is the
// pickup, so the booking needs no Pickup step.
func (p easyShipPackage) awb() CourierAWB {
	extra := map[string]interface{}{"amazon_package_status": p.PackageStatus}
	if p.PackageTimeSlot.SlotID != "" {
		extra["pickup_reference"] = p.PackageTimeSlot.SlotID
		extra["pickup_scheduled_at"] = p.PackageTimeSlot.StartTime
		extra["pickup_window_end"] = p.PackageTimeSlot.EndTime
	}
	if p.Invoice.InvoiceNumber != "" {
		extra["amazon_invoice_number"] = p.Invoice.InvoiceNumber
	}
	return CourierAWB{AWB: firstNonEmpty(p.TrackingDetails.TrackingID, p.ScheduledPackageID.PackageID), TrackingNumber: p.TrackingDetails.TrackingID,
		RemoteShipmentID: p.ScheduledPackageID.PackageID, Extra: extra}
}

func easyShipCancelled(status string) bool {
	return strings.EqualFold(status, "LabelCanceled") || strings.EqualFold(status, "Rejected")
}

// easyShipErrorCode is the code of Amazon's first error, or "".
func easyShipErrorCode(err error) string {
	var httpErr *ConnectorHTTPError
	if !errors.As(err, &httpErr) {
		return ""
	}
	var body struct {
		Errors []struct {
			Code string `json:"code"`
		} `json:"errors"`
	}
	if json.Unmarshal([]byte(httpErr.Body), &body) != nil || len(body.Errors) == 0 {
		return ""
	}
	return body.Errors[0].Code
}

// AllocateAWB schedules the package in Amazon's earliest pickup slot. A slot
// taken meanwhile is listed again once; a package Amazon already holds for the
// order is adopted.
func (a amazonEasyShipCourier) AllocateAWB(ctx context.Context, c map[string]string, req CourierShipmentRequest) (CourierAWB, error) {
	order := firstNonEmpty(req.ChannelOrderID, c[channelCourierOrderKey])
	if order == "" {
		return CourierAWB{}, errors.New("Amazon Easy Ship needs the Amazon order id")
	}
	var items []map[string]interface{}
	seen := map[string]bool{}
	for _, it := range req.ChannelItems {
		if it.OrderItemID == "" || seen[it.OrderItemID] {
			continue
		}
		seen[it.OrderItemID] = true
		items = append(items, map[string]interface{}{"orderItemId": it.OrderItemID})
	}
	if len(items) == 0 {
		return CourierAWB{}, fmt.Errorf("Amazon order %s has no lines to ship", order)
	}
	token, err := amazonToken(ctx, c)
	if err != nil {
		return CourierAWB{}, err
	}
	grams := req.WeightGrams
	if grams < easyShipMinGrams {
		grams = easyShipMinGrams
	}
	var last error
	for try := 0; try < 2; try++ {
		slot, err := easyShipEarliestSlot(ctx, c, token, order, req, grams)
		if err != nil {
			return CourierAWB{}, err
		}
		body := map[string]interface{}{"amazonOrderId": order, "marketplaceId": c["marketplace_id"], "packageDetails": map[string]interface{}{
			"packageItems": items, "packageTimeSlot": map[string]string{"slotId": slot.SlotID}, "packageIdentifier": req.Reference}}
		var pkg easyShipPackage
		err = connectorJSONRequest(ctx, "Amazon", http.MethodPost, easyShipBase(c)+"/package", amazonHeaders(token), body, &pkg)
		switch easyShipErrorCode(err) {
		case "":
			if err != nil {
				return CourierAWB{}, err
			}
			return pkg.awb(), nil
		case "ScheduledPackageAlreadyExists":
			found, ok, ferr := a.FindBooking(ctx, c, req)
			if ferr != nil {
				return CourierAWB{}, ferr
			}
			if !ok {
				return CourierAWB{}, err
			}
			return found, nil
		case "TimeSlotNotAvailable", "RetryableAfterGettingNewSlots", "InvalidTimeSlotId":
			last = err
		default:
			return CourierAWB{}, err
		}
	}
	return CourierAWB{}, last
}

// easyShipEarliestSlot lists Amazon's pickup slots for the box and takes the
// earliest.
func easyShipEarliestSlot(ctx context.Context, c map[string]string, token, order string, req CourierShipmentRequest, grams int) (easyShipSlot, error) {
	body := map[string]interface{}{"marketplaceId": c["marketplace_id"], "amazonOrderId": order,
		"packageDimensions": map[string]interface{}{"length": req.LengthCM, "width": req.WidthCM, "height": req.HeightCM, "unit": "cm", "identifier": req.Reference},
		"packageWeight":     map[string]interface{}{"value": grams, "unit": "grams"}}
	var out struct {
		TimeSlots []easyShipSlot `json:"timeSlots"`
	}
	if err := connectorJSONRequest(ctx, "Amazon", http.MethodPost, easyShipBase(c)+"/timeSlot", amazonHeaders(token), body, &out); err != nil {
		return easyShipSlot{}, err
	}
	best := -1
	var bestAt time.Time
	for i, s := range out.TimeSlots {
		if s.SlotID == "" {
			continue
		}
		at, _ := time.Parse(time.RFC3339, s.StartTime)
		if best < 0 || (!at.IsZero() && (bestAt.IsZero() || at.Before(bestAt))) {
			best, bestAt = i, at
		}
	}
	if best < 0 {
		return easyShipSlot{}, fmt.Errorf("Amazon has no Easy Ship pickup slot for order %s now - try again later", order)
	}
	return out.TimeSlots[best], nil
}

// easyShipGetPackage is the package Amazon holds for an order; found is false
// when it holds none.
func easyShipGetPackage(ctx context.Context, c map[string]string, order string) (easyShipPackage, bool, error) {
	if order == "" {
		return easyShipPackage{}, false, errors.New("Amazon Easy Ship needs the Amazon order id")
	}
	token, err := amazonToken(ctx, c)
	if err != nil {
		return easyShipPackage{}, false, err
	}
	q := url.Values{"amazonOrderId": {order}, "marketplaceId": {c["marketplace_id"]}}
	var pkg easyShipPackage
	if err := connectorJSONRequest(ctx, "Amazon", http.MethodGet, easyShipBase(c)+"/package?"+q.Encode(), amazonHeaders(token), nil, &pkg); err != nil {
		var httpErr *ConnectorHTTPError
		if errors.As(err, &httpErr) && httpErr.Status == http.StatusNotFound {
			return easyShipPackage{}, false, nil
		}
		return easyShipPackage{}, false, err
	}
	if pkg.ScheduledPackageID.PackageID == "" && pkg.TrackingDetails.TrackingID == "" {
		return easyShipPackage{}, false, nil
	}
	return pkg, true, nil
}

// FindBooking (47.11.8a) asks Amazon for the order's package before booking
// again after an unanswered call.
func (amazonEasyShipCourier) FindBooking(ctx context.Context, c map[string]string, req CourierShipmentRequest) (CourierAWB, bool, error) {
	pkg, ok, err := easyShipGetPackage(ctx, c, firstNonEmpty(req.ChannelOrderID, c[channelCourierOrderKey]))
	if err != nil || !ok || easyShipCancelled(pkg.PackageStatus) {
		return CourierAWB{}, false, err
	}
	return pkg.awb(), true, nil
}

// SchedulePickup: the slot was booked with the package; this reads it back.
func (amazonEasyShipCourier) SchedulePickup(ctx context.Context, c map[string]string, _ CourierPickupRequest) (string, error) {
	pkg, ok, err := easyShipGetPackage(ctx, c, c[channelCourierOrderKey])
	if err != nil {
		return "", err
	}
	if !ok || pkg.PackageTimeSlot.SlotID == "" {
		return "", errors.New("Amazon holds no Easy Ship pickup for this order - book it with Amazon first")
	}
	return pkg.PackageTimeSlot.SlotID, nil
}

// CancelShipment: Easy Ship has no cancel call. A package Amazon has already
// cancelled (or holds none) is cancelled here too.
func (amazonEasyShipCourier) CancelShipment(ctx context.Context, c map[string]string, _ string) error {
	pkg, ok, err := easyShipGetPackage(ctx, c, c[channelCourierOrderKey])
	if err != nil {
		return err
	}
	if !ok || easyShipCancelled(pkg.PackageStatus) {
		return nil
	}
	return errors.New("Amazon Easy Ship has no cancel by API - cancel the order in Seller Central; Amazon's cancellation reaches this order on the next sync")
}

func (amazonEasyShipCourier) Rates(context.Context, map[string]string, CourierRateRequest) ([]CourierRate, error) {
	return nil, errors.New("Amazon Easy Ship gives no rates - its fee comes on Amazon's settlement")
}

func (amazonEasyShipCourier) ParseTrackingWebhook([]byte) (CourierTrackingEvent, error) {
	return CourierTrackingEvent{}, errors.New("Amazon Easy Ship sends no tracking webhook - Amazon updates the order itself")
}

// IsEasyShipOrder reports whether Amazon's courier collects the order.
func IsEasyShipOrder(tenantID, orderID string) bool {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return false
	}
	return orderIsEasyShip(schema, orderID)
}

func orderIsEasyShip(schema, orderID string) bool {
	var shipping string
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(data->>'channel_shipping', '') FROM %s.documents WHERE doctype = 'SalesOrder' AND id = $1`, schema), orderID).Scan(&shipping)
	return strings.EqualFold(shipping, EasyShipCarrier)
}

// BookEasyShip books a booking with Amazon and asks Amazon for its label.
func BookEasyShip(ctx context.Context, tenantID, bookingID string) (CourierAWB, error) {
	awb, err := AllocateCourierAWB(ctx, tenantID, EasyShipCarrier, bookingID, CourierShipmentRequest{})
	if err != nil {
		return awb, err
	}
	queueEasyShipLabel(tenantID, bookingID)
	return awb, nil
}

// queueEasyShipLabel asks for Amazon's label in the background, at most once
// a minute per booking.
func queueEasyShipLabel(tenantID, bookingID string) {
	key := "easyship-label:" + bookingID + ":" + time.Now().UTC().Format("200601021504")
	if _, err := EnqueueJob(tenantID, easyShipLabelJobType, map[string]interface{}{"tenant_id": tenantID, "booking_id": bookingID}, key); err != nil {
		LogSystemError(tenantID, "", "WARN", "courier.easyship", fmt.Sprintf("booking %s: label not queued: %v", bookingID, err), "")
	}
}

// easyShipLabelFeed asks Amazon for an order's Easy Ship shipping label.
func easyShipLabelFeed(sellerID, orderID string) []byte {
	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<AmazonEnvelope xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:noNamespaceSchemaLocation="amzn-envelope.xsd">`)
	b.WriteString(`<Header><DocumentVersion>1.01</DocumentVersion><MerchantIdentifier>`)
	_ = xml.EscapeText(&b, []byte(sellerID))
	b.WriteString(`</MerchantIdentifier></Header><MessageType>EasyShipDocument</MessageType><Message><MessageID>1</MessageID><EasyShipDocument><AmazonOrderID>`)
	_ = xml.EscapeText(&b, []byte(orderID))
	b.WriteString(`</AmazonOrderID><DocumentType>ShippingLabel</DocumentType></EasyShipDocument></Message></AmazonEnvelope>`)
	return b.Bytes()
}

// easyShipReportReference reads the label feed's processing report: the id of
// the report that holds the label, or why Amazon refused it.
func easyShipReportReference(raw []byte) (ref, refused string, err error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var current string
	var withError string
	var reasons []string
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", "", fmt.Errorf("Amazon's label report is not XML: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			current = t.Name.Local
		case xml.EndElement:
			current = ""
		case xml.CharData:
			text := strings.TrimSpace(string(t))
			if text == "" {
				continue
			}
			switch current {
			case "DocumentReportReferenceID":
				ref = text
			case "MessagesWithError":
				withError = text
			case "ResultDescription":
				reasons = append(reasons, text)
			}
		}
	}
	if ref == "" || (withError != "" && withError != "0") {
		why := strings.Join(reasons, "; ")
		if why == "" {
			why = "Amazon gave no label for the order"
		}
		return "", why, nil
	}
	return ref, "", nil
}

// easyShipPDF is the label PDF in what Amazon sent: the PDF, or a zip that
// holds it.
func easyShipPDF(file []byte) ([]byte, error) {
	if bytes.HasPrefix(file, []byte("%PDF")) {
		return file, nil
	}
	if !bytes.HasPrefix(file, []byte("PK")) {
		return nil, errors.New("Amazon's label is not a PDF")
	}
	zr, err := zip.NewReader(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		return nil, fmt.Errorf("Amazon's label file: %w", err)
	}
	for _, f := range zr.File {
		if !strings.EqualFold(path.Ext(f.Name), ".pdf") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("Amazon's label file: %w", err)
		}
		pdf, err := io.ReadAll(io.LimitReader(rc, easyShipLabelMaxBytes))
		rc.Close()
		if err != nil {
			return nil, fmt.Errorf("Amazon's label file: %w", err)
		}
		return pdf, nil
	}
	return nil, errors.New("Amazon's label file holds no PDF")
}

// fetchEasyShipLabelJob gets a booking's label from Amazon and keeps it on the
// booking as an attachment. Amazon makes it in the background: the first run
// sends the request, and the retries (30 s, 1, 2, 4 min) read it once made.
// A failed request is sent again on the next try; the last reason is kept on
// the booking for the Print button to show.
func fetchEasyShipLabelJob(ctx context.Context, schema string, job Job) (map[string]interface{}, error) {
	tenantID, _ := job.Payload["tenant_id"].(string)
	bookingID, _ := job.Payload["booking_id"].(string)
	if tenantID == "" || bookingID == "" {
		return nil, errors.New("tenant_id and booking_id are required")
	}
	_, data, status, err := fetchLogisticsBooking(tenantID, bookingID)
	if err != nil {
		return nil, err
	}
	switch {
	case courierDataString(data, "amazon_label_attachment_id") != "":
		return map[string]interface{}{"label": "already kept"}, nil
	case !strings.EqualFold(courierDataString(data, "carrier"), EasyShipCarrier), courierDataString(data, "provider_awb") == "", status == "Cancelled":
		return map[string]interface{}{"label": "not a live Amazon Easy Ship booking"}, nil
	}
	cred, err := courierCredentialsFor(tenantID, EasyShipCarrier, bookingID)
	if err != nil {
		return nil, err
	}
	token, err := amazonToken(ctx, cred)
	if err != nil {
		return nil, err
	}
	failed := func(why error) error {
		_ = mergeDocData(schema, "LogisticsBooking", bookingID, map[string]interface{}{"amazon_label_feed_id": "", "amazon_label_error": why.Error()})
		return why
	}
	feedID := courierDataString(data, "amazon_label_feed_id")
	if feedID == "" {
		feedID, err = amazonSubmitFeed(ctx, cred, token, "POST_EASYSHIP_DOCUMENTS", "text/xml; charset=UTF-8", easyShipLabelFeed(cred["seller_id"], cred[channelCourierOrderKey]))
		if err != nil {
			return nil, failed(err)
		}
		_ = mergeDocData(schema, "LogisticsBooking", bookingID, map[string]interface{}{"amazon_label_feed_id": feedID, "amazon_label_error": ""})
		return nil, errEasyShipLabelPending
	}
	feedStatus, result, err := amazonFeedStatus(ctx, cred, token, feedID)
	if err != nil {
		return nil, err
	}
	switch feedStatus {
	case "IN_QUEUE", "IN_PROGRESS":
		return nil, errEasyShipLabelPending
	case "DONE":
	default:
		return nil, failed(fmt.Errorf("Amazon's label request %s ended %s", feedID, feedStatus))
	}
	if result == "" {
		return nil, failed(fmt.Errorf("Amazon's label request %s has no report", feedID))
	}
	raw, err := amazonDocument(ctx, cred, token, "feeds", result)
	if err != nil {
		return nil, err
	}
	ref, refused, err := easyShipReportReference(raw)
	if err != nil {
		return nil, failed(err)
	}
	if ref == "" {
		return nil, failed(fmt.Errorf("Amazon refused the label: %s", refused))
	}
	var report struct {
		DocumentID string `json:"reportDocumentId"`
		Status     string `json:"processingStatus"`
	}
	if err := connectorJSONRequest(ctx, "Amazon", http.MethodGet, amazonBase(cred)+"/reports/2021-06-30/reports/"+url.PathEscape(ref), amazonHeaders(token), nil, &report); err != nil {
		return nil, err
	}
	if report.DocumentID == "" {
		if report.Status == "IN_QUEUE" || report.Status == "IN_PROGRESS" {
			return nil, errEasyShipLabelPending
		}
		return nil, failed(fmt.Errorf("Amazon's label report %s ended %s", ref, report.Status))
	}
	file, err := amazonDocument(ctx, cred, token, "reports", report.DocumentID)
	if err != nil {
		return nil, err
	}
	pdf, err := easyShipPDF(file)
	if err != nil {
		return nil, failed(err)
	}
	att, err := AddAttachment(tenantID, "LogisticsBooking", bookingID, "amazon-label-"+bookingID+".pdf", pdf, "system")
	if err != nil {
		return nil, err
	}
	if err := mergeDocData(schema, "LogisticsBooking", bookingID, map[string]interface{}{"amazon_label_attachment_id": att.ID, "amazon_label_error": ""}); err != nil {
		return nil, err
	}
	return map[string]interface{}{"attachment_id": att.ID}, nil
}

// easyShipLabelPDF is Amazon's label for an Easy Ship booking. ok is false for
// any other booking, which prints the app's own label. A label not fetched yet
// is asked for again.
func easyShipLabelPDF(tenantID, bookingID string) (pdf []byte, ok bool, err error) {
	_, data, _, err := fetchLogisticsBooking(tenantID, bookingID)
	if err != nil || !strings.EqualFold(courierDataString(data, "carrier"), EasyShipCarrier) {
		return nil, false, nil
	}
	if courierDataString(data, "provider_awb") == "" {
		return nil, true, fmt.Errorf("booking %s is not booked with Amazon yet - use Book with Amazon on Make manifest", bookingID)
	}
	attID := courierDataString(data, "amazon_label_attachment_id")
	if attID == "" {
		queueEasyShipLabel(tenantID, bookingID)
		msg := "Amazon's label is not ready yet - try again in a minute"
		if last := courierDataString(data, "amazon_label_error"); last != "" {
			msg += " (last try: " + last + ")"
		}
		return nil, true, errors.New(msg)
	}
	_, rc, err := OpenAttachment(tenantID, attID)
	if err != nil {
		return nil, true, err
	}
	defer rc.Close()
	pdf, err = io.ReadAll(io.LimitReader(rc, easyShipLabelMaxBytes))
	return pdf, true, err
}

// EasyShipLabelPayload is Amazon's label for the print agent, printed as
// Amazon issued it; nil for a booking that prints the app's own label.
func EasyShipLabelPayload(tenantID, bookingID string, printer AgentPrinter) (*AgentPrintPayload, error) {
	pdf, ok, err := easyShipLabelPDF(tenantID, bookingID)
	if !ok || err != nil {
		return nil, err
	}
	return BuildPassThroughPayload(base64.StdEncoding.EncodeToString(pdf), "pdf", printer), nil
}

// IsEasyShipBooking reports whether the booking prints Amazon's label.
func IsEasyShipBooking(tenantID, bookingID string) bool {
	_, data, _, err := fetchLogisticsBooking(tenantID, bookingID)
	return err == nil && strings.EqualFold(courierDataString(data, "carrier"), EasyShipCarrier)
}
