package engines

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fakeEasyShip is Amazon's Easy Ship API (2022-03-23) for 402.5's contract
// tests: pickup slots, the package, and the package read back.
type fakeEasyShip struct {
	mu        sync.Mutex
	server    *httptest.Server
	slotCalls int
	created   []map[string]interface{}
	createErr []string // error code for each create, in turn; "" books it
	held      string   // the package GET returns, or "" for 404
}

func newFakeEasyShip(t *testing.T) *fakeEasyShip {
	t.Helper()
	f := &fakeEasyShip{}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Header.Get("x-amz-access-token") != "token" {
			t.Errorf("%s %s is missing the LWA access token", r.Method, r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/easyShip/2022-03-23/timeSlot":
			f.slotCalls++
			var req map[string]interface{}
			_ = json.Unmarshal(body, &req)
			if req["amazonOrderId"] != "408-1" || req["marketplaceId"] != "A21TJRUUN4KGV" {
				t.Errorf("timeSlot body = %s", body)
			}
			weight, _ := req["packageWeight"].(map[string]interface{})
			if weight["unit"] != "grams" || weight["value"].(float64) < easyShipMinGrams {
				t.Errorf("timeSlot weight = %v", weight)
			}
			// The later slot comes first: the earliest must be picked.
			_, _ = w.Write([]byte(`{"timeSlots":[{"slotId":"LATE","startTime":"2026-12-04T10:00:00Z","endTime":"2026-12-04T13:00:00Z"},` +
				`{"slotId":"EARLY","startTime":"2026-12-03T10:00:00Z","endTime":"2026-12-03T13:00:00Z"}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/easyShip/2022-03-23/package":
			var req map[string]interface{}
			_ = json.Unmarshal(body, &req)
			f.created = append(f.created, req)
			code := ""
			if len(f.createErr) > 0 {
				code, f.createErr = f.createErr[0], f.createErr[1:]
			}
			if code != "" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"errors":[{"code":"` + code + `","message":"no"}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"scheduledPackageId":{"amazonOrderId":"408-1","packageId":"PKG-1"},"packageTimeSlot":{"slotId":"EARLY","startTime":"2026-12-03T10:00:00Z","endTime":"2026-12-03T13:00:00Z"},` +
				`"invoice":{"invoiceNumber":"INV-9"},"packageStatus":"ReadyForPickup","trackingDetails":{"trackingId":"TRK-1"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/easyShip/2022-03-23/package":
			if r.URL.Query().Get("amazonOrderId") != "408-1" {
				t.Errorf("package GET query = %s", r.URL.RawQuery)
			}
			if f.held == "" {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"errors":[{"code":"NotFound"}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"scheduledPackageId":{"amazonOrderId":"408-1","packageId":"PKG-0"},"packageTimeSlot":{"slotId":"OLD"},"packageStatus":"` + f.held + `","trackingDetails":{"trackingId":"TRK-0"}}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeEasyShip) creds() map[string]string {
	return map[string]string{"base_url": f.server.URL, "access_token": "token", "marketplace_id": "A21TJRUUN4KGV", channelCourierOrderKey: "408-1"}
}

func easyShipRequest() CourierShipmentRequest {
	return CourierShipmentRequest{Reference: "REF-1", WeightGrams: 5, LengthCM: 20, WidthCM: 15, HeightCM: 10,
		ChannelItems: []ConnectorStatusLine{{OrderItemID: "OI-1", Quantity: 1}, {OrderItemID: "OI-1", Quantity: 1}, {OrderItemID: "OI-2", Quantity: 2}}}
}

// TestEasyShipBooksEarliestSlot is 402.5's booking: the earliest slot, each
// Amazon line once, a taken slot listed again, and the package kept on the
// booking (tracking id as AWB, the slot as its pickup).
func TestEasyShipBooksEarliestSlot(t *testing.T) {
	f := newFakeEasyShip(t)
	f.createErr = []string{"TimeSlotNotAvailable"}
	awb, err := amazonEasyShipCourier{}.AllocateAWB(context.Background(), f.creds(), easyShipRequest())
	if err != nil {
		t.Fatalf("AllocateAWB: %v", err)
	}
	if f.slotCalls != 2 || len(f.created) != 2 {
		t.Fatalf("slot calls %d, creates %d; want 2 and 2 (a taken slot is listed again)", f.slotCalls, len(f.created))
	}
	details := f.created[1]["packageDetails"].(map[string]interface{})
	if slot := details["packageTimeSlot"].(map[string]interface{}); slot["slotId"] != "EARLY" {
		t.Errorf("slot = %v, want EARLY", slot)
	}
	if items := details["packageItems"].([]interface{}); len(items) != 2 {
		t.Errorf("package items = %v, want OI-1 and OI-2 once each", items)
	}
	if details["packageIdentifier"] != "REF-1" {
		t.Errorf("packageIdentifier = %v", details["packageIdentifier"])
	}
	if awb.AWB != "TRK-1" || awb.RemoteShipmentID != "PKG-1" {
		t.Errorf("awb = %+v", awb)
	}
	if awb.Extra["pickup_reference"] != "EARLY" || awb.Extra["amazon_invoice_number"] != "INV-9" {
		t.Errorf("extra = %v", awb.Extra)
	}
}

// TestEasyShipAdoptsHeldPackage: a package Amazon already holds for the order
// is the booking, not an error; two taken slots in a row end with Amazon's
// error.
func TestEasyShipAdoptsHeldPackage(t *testing.T) {
	f := newFakeEasyShip(t)
	f.createErr = []string{"ScheduledPackageAlreadyExists"}
	f.held = "ReadyForPickup"
	awb, err := amazonEasyShipCourier{}.AllocateAWB(context.Background(), f.creds(), easyShipRequest())
	if err != nil {
		t.Fatalf("AllocateAWB: %v", err)
	}
	if awb.AWB != "TRK-0" || awb.Extra["pickup_reference"] != "OLD" {
		t.Errorf("adopted awb = %+v", awb)
	}

	f2 := newFakeEasyShip(t)
	f2.createErr = []string{"TimeSlotNotAvailable", "TimeSlotNotAvailable"}
	if _, err := (amazonEasyShipCourier{}).AllocateAWB(context.Background(), f2.creds(), easyShipRequest()); err == nil || easyShipErrorCode(err) != "TimeSlotNotAvailable" {
		t.Errorf("two taken slots: err = %v", err)
	}

	if _, err := (amazonEasyShipCourier{}).AllocateAWB(context.Background(), f2.creds(), CourierShipmentRequest{}); err == nil || !strings.Contains(err.Error(), "no lines") {
		t.Errorf("no lines: err = %v", err)
	}
}

// TestEasyShipCancel: Easy Ship has no cancel call. A package Amazon has
// cancelled, or never held, cancels here; a live one sends the user to Seller
// Central.
func TestEasyShipCancel(t *testing.T) {
	f := newFakeEasyShip(t)
	for _, tc := range []struct {
		held    string
		refused bool
	}{{"", false}, {"LabelCanceled", false}, {"Rejected", false}, {"ReadyForPickup", true}} {
		f.held = tc.held
		err := amazonEasyShipCourier{}.CancelShipment(context.Background(), f.creds(), "TRK-0")
		if (err != nil) != tc.refused {
			t.Errorf("held %q: err = %v, want refused %v", tc.held, err, tc.refused)
		}
		if tc.refused && !strings.Contains(err.Error(), "Seller Central") {
			t.Errorf("held %q: err = %v", tc.held, err)
		}
	}
	f.held = "ReadyForPickup"
	if ref, err := (amazonEasyShipCourier{}).SchedulePickup(context.Background(), f.creds(), CourierPickupRequest{}); err != nil || ref != "OLD" {
		t.Errorf("SchedulePickup = %q, %v; want the booked slot", ref, err)
	}
}

// TestEasyShipLabelDocuments: the label request feed, its processing report,
// and the file Amazon gives (a PDF, or a zip holding one).
func TestEasyShipLabelDocuments(t *testing.T) {
	feed := string(easyShipLabelFeed("S<1>&", "408-1"))
	for _, want := range []string{"<MerchantIdentifier>S&lt;1&gt;&amp;</MerchantIdentifier>", "<AmazonOrderID>408-1</AmazonOrderID>", "<DocumentType>ShippingLabel</DocumentType>", "<MessageType>EasyShipDocument</MessageType>"} {
		if !strings.Contains(feed, want) {
			t.Errorf("label feed lacks %s:\n%s", want, feed)
		}
	}

	ok := `<?xml version="1.0"?><AmazonEnvelope><Message><ProcessingReport><ProcessingSummary><MessagesProcessed>1</MessagesProcessed><MessagesSuccessful>1</MessagesSuccessful><MessagesWithError>0</MessagesWithError></ProcessingSummary>` +
		`<Result><DocumentReportReferenceID> 50001 </DocumentReportReferenceID></Result></ProcessingReport></Message></AmazonEnvelope>`
	if ref, refused, err := easyShipReportReference([]byte(ok)); err != nil || ref != "50001" || refused != "" {
		t.Errorf("good report = %q, %q, %v", ref, refused, err)
	}
	bad := `<AmazonEnvelope><Message><ProcessingReport><ProcessingSummary><MessagesWithError>1</MessagesWithError></ProcessingSummary>` +
		`<Result><ResultCode>Error</ResultCode><ResultDescription>Order is not Easy Ship</ResultDescription></Result></ProcessingReport></Message></AmazonEnvelope>`
	if ref, refused, err := easyShipReportReference([]byte(bad)); err != nil || ref != "" || refused != "Order is not Easy Ship" {
		t.Errorf("refused report = %q, %q, %v", ref, refused, err)
	}
	if _, _, err := easyShipReportReference([]byte("<a><b></a>")); err == nil {
		t.Error("broken XML was read as a report")
	}

	pdf := []byte("%PDF-1.4 label")
	if got, err := easyShipPDF(pdf); err != nil || !bytes.Equal(got, pdf) {
		t.Errorf("plain PDF = %q, %v", got, err)
	}
	zipped := func(name string) []byte {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		w, _ := zw.Create(name)
		_, _ = w.Write(pdf)
		_ = zw.Close()
		return buf.Bytes()
	}
	if got, err := easyShipPDF(zipped("label/408-1.PDF")); err != nil || !bytes.Equal(got, pdf) {
		t.Errorf("zipped PDF = %q, %v", got, err)
	}
	if _, err := easyShipPDF(zipped("readme.txt")); err == nil {
		t.Error("a zip without a PDF was taken as the label")
	}
	if _, err := easyShipPDF([]byte("<html>")); err == nil {
		t.Error("an HTML page was taken as the label")
	}
}

// TestEasyShipNotACourierToConfigure: Easy Ship uses the Amazon channel's
// connection, so it is not listed among couriers that take their own key.
func TestEasyShipNotACourierToConfigure(t *testing.T) {
	for _, name := range CourierProviderNames() {
		if name == EasyShipCarrier {
			t.Fatalf("%s is listed as a courier to configure", EasyShipCarrier)
		}
	}
}
