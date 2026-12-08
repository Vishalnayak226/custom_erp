package engines

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
	"wholeops_erp/db"
)

// guardFixtureConnector is a local marketplace for 402.10-402.13: it returns
// the orders the test sets, keeps the window each pull asked for, and takes
// stock listing by listing, refusing the listings the test names.
type guardFixtureConnector struct {
	mu      sync.Mutex
	orders  []ConnectorOrder
	windows []time.Time
	pushed  []ConnectorInventoryUpdate
	refuse  map[string]bool
}

func (c *guardFixtureConnector) Descriptor() ConnectorDescriptor {
	return ConnectorDescriptor{Code: "guard-fixture", Kind: "marketplace", PullOrders: true, PushInventory: true}
}
func (c *guardFixtureConnector) ValidateCredentials(m map[string]string) error {
	if m["token"] == "" {
		return errors.New("token missing")
	}
	return nil
}
func (c *guardFixtureConnector) PullOrders(_ context.Context, _ map[string]string, req ConnectorPullRequest) (ConnectorOrderPage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.windows = append(c.windows, req.UpdatedAfter)
	return ConnectorOrderPage{Orders: append([]ConnectorOrder(nil), c.orders...)}, nil
}
func (c *guardFixtureConnector) PushInventory(ctx context.Context, m map[string]string, updates []ConnectorInventoryUpdate) error {
	results, err := c.PushInventoryEach(ctx, m, updates)
	if err != nil {
		return err
	}
	return errors.Join(results...)
}
func (c *guardFixtureConnector) PushInventoryEach(_ context.Context, _ map[string]string, updates []ConnectorInventoryUpdate) ([]error, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	results := make([]error, 0, len(updates))
	for _, u := range updates {
		if c.refuse[u.ChannelSKU] {
			results = append(results, &ConnectorHTTPError{Platform: "guard-fixture", Status: 400, Body: "listing not found"})
			continue
		}
		c.pushed = append(c.pushed, u)
		results = append(results, nil)
	}
	return results, nil
}
func (c *guardFixtureConnector) PushOrderStatus(context.Context, map[string]string, ConnectorStatusUpdate) error {
	return nil
}
func (c *guardFixtureConnector) MapError(err error) string { return "" }
func (c *guardFixtureConnector) PublishProduct(context.Context, map[string]string, ChannelProductPayload) (string, error) {
	return "", nil
}
func (c *guardFixtureConnector) RateLimit() (int, time.Duration) { return 100, time.Minute }

func (c *guardFixtureConnector) takePushed() []ConnectorInventoryUpdate {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.pushed
	c.pushed = nil
	return out
}

func (c *guardFixtureConnector) lastWindow() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.windows[len(c.windows)-1]
}

// TestChannelPullWindow is 402.10's place: a day back on the first pull, the
// last place less 15 minutes after it, never more than 30 days back, and a
// pull cut off part-way resumes with the window it had.
func TestChannelPullWindow(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	if from, opened := channelPullWindow(now, "", "", "", ""); !from.Equal(now.Add(-24*time.Hour)) || !opened.Equal(now) {
		t.Fatalf("first pull: from=%s opened=%s", from, opened)
	}
	mark := now.Add(-2 * time.Hour)
	if from, _ := channelPullWindow(now, "", "", "", mark.Format(time.RFC3339)); !from.Equal(mark.Add(-15 * time.Minute)) {
		t.Fatalf("after a pull: from=%s, want the mark less 15 minutes", from)
	}
	if from, _ := channelPullWindow(now, "", "", "", now.Add(-40*24*time.Hour).Format(time.RFC3339)); !from.Equal(now.Add(-30 * 24 * time.Hour)) {
		t.Fatalf("after a long stop: from=%s, want 30 days back", from)
	}
	cursorFrom, cursorOpened := now.Add(-3*time.Hour), now.Add(-90*time.Minute)
	from, opened := channelPullWindow(now, "PAGE-2", cursorFrom.Format(time.RFC3339), cursorOpened.Format(time.RFC3339), mark.Format(time.RFC3339))
	if !from.Equal(cursorFrom) || !opened.Equal(cursorOpened) {
		t.Fatalf("resume: from=%s opened=%s, want the window the cut-off pull had", from, opened)
	}
}

// TestChannelStockPlan is 402.11's choice of what to send and when to hold.
func TestChannelStockPlan(t *testing.T) {
	now := time.Now()
	sent := map[string]channelStockSent{
		"SAME":    {Qty: 5, Known: true, At: now.Add(-time.Hour)},
		"CHANGED": {Qty: 5, Known: true, At: now.Add(-time.Hour)},
		"REFUSED": {Qty: 5, Known: true, At: now.Add(-time.Hour), Refused: "HTTP 400"},
		"STALE":   {Qty: 5, Known: true, At: now.Add(-25 * time.Hour)},
	}
	updates := []ConnectorInventoryUpdate{{ChannelSKU: "SAME", Quantity: 5}, {ChannelSKU: "CHANGED", Quantity: 0}, {ChannelSKU: "REFUSED", Quantity: 5}, {ChannelSKU: "STALE", Quantity: 5}, {ChannelSKU: "NEW", Quantity: 2}}
	var got []string
	for _, u := range channelStockToSend(now, updates, sent) {
		got = append(got, u.ChannelSKU)
	}
	if strings.Join(got, ",") != "CHANGED,REFUSED,STALE,NEW" {
		t.Fatalf("to send = %v, want everything but the unchanged listing", got)
	}
	if zeroing, inStock := channelStockZeroing(updates, sent); zeroing != 1 || inStock != 4 {
		t.Fatalf("zeroing=%d inStock=%d", zeroing, inStock)
	}
	for _, c := range []struct {
		zeroing, inStock int
		held             bool
	}{{19, 20, false}, {20, 40, false}, {20, 39, true}, {500, 600, true}, {0, 0, false}} {
		if channelStockHeld(c.zeroing, c.inStock) != c.held {
			t.Fatalf("held(%d,%d) != %v", c.zeroing, c.inStock, c.held)
		}
	}
}

// TestChannelStateOrder is 402.13: one state per channel, most urgent first.
func TestChannelStateOrder(t *testing.T) {
	cases := []struct {
		h      ChannelHealth
		byFile bool
		want   string
	}{
		{ChannelHealth{}, false, ChannelStateNotConnected},
		{ChannelHealth{}, true, ChannelStateByFile},
		{ChannelHealth{CredentialsSet: true, LastStatus: "Failed", LastError: "Amazon returned HTTP 403: Unauthorized", StockHeld: true}, false, ChannelStateSignIn},
		{ChannelHealth{CredentialsSet: true, LastStatus: "Held", StockHeld: true, Paused: []string{"Order pull"}}, false, ChannelStateStockHeld},
		{ChannelHealth{CredentialsSet: true, LastStatus: "Success", Paused: []string{"Stock push"}, OpenExceptions: 2}, false, ChannelStatePaused},
		{ChannelHealth{CredentialsSet: true, LastStatus: "Success", OpenExceptions: 2}, false, ChannelStateMapSKUs},
		{ChannelHealth{CredentialsSet: true}, false, ChannelStateWaiting},
		{ChannelHealth{CredentialsSet: true, LastStatus: "Failed", LastError: "timeout"}, false, ChannelStateFailing},
		{ChannelHealth{CredentialsSet: true, LastStatus: "Success", FailureRate: 0.5}, false, ChannelStateFailing},
		{ChannelHealth{CredentialsSet: true, LastStatus: "Success", FailureRate: 0.2}, false, ChannelStateLive},
	}
	for i, c := range cases {
		if got := channelState(c.h, c.byFile); got != c.want {
			t.Fatalf("case %d: state=%q, want %q", i, got, c.want)
		}
	}
}

// guardChannel provisions a client with the fixture marketplace as channel
// GRD and n items GRD-1..GRD-n mapped to listings L-1..L-n, 10 each in stock.
func guardChannel(t *testing.T, n int) (tenantID, schema string, fixture *guardFixtureConnector) {
	t.Helper()
	t.Setenv("ERP_ENABLE_EXTERNAL_SIDE_EFFECTS", "1")
	db.InitDB(testConnStr())
	tenantID, schema = uniqueLifecycleTenant(t)
	t.Cleanup(func() { dropLifecycleTenant(tenantID, schema) })
	if _, err := ProvisionTenantSchema(tenantID, schema, "0.1.0-test"); err != nil {
		t.Fatalf("ProvisionTenantSchema: %v", err)
	}
	fixture = &guardFixtureConnector{refuse: map[string]bool{}}
	registerOmnichannelConnector(fixture)
	t.Cleanup(func() {
		omnichannelConnectorMu.Lock()
		delete(omnichannelConnectors, "guard-fixture")
		omnichannelConnectorMu.Unlock()
		delete(connectorRegistry, "guard-fixture")
	})
	insert := func(id, doctype string, data map[string]interface{}) {
		raw, _ := json.Marshal(data)
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, 'Active', 'system')", id, doctype, raw); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}
	insert("GRD", "Channel", map[string]interface{}{"code": "GRD", "platform": "guard-fixture", "location_code": "HO"})
	for i := 1; i <= n; i++ {
		sku := fmt.Sprintf("GRD-%d", i)
		insert("ITEM-"+sku, "Item", map[string]interface{}{"code": sku, "name": "Guard item " + sku})
		if _, err := db.DB.Exec("INSERT INTO "+schema+".inventory_availability (sku, location_code, on_hand, available) VALUES ($1, 'HO', 10, 10)", sku); err != nil {
			t.Fatal(err)
		}
		if err := UpsertChannelSKUMapping(tenantID, ChannelSKUMapping{SKU: sku, Channel: "GRD", ChannelSKU: fmt.Sprintf("L-%d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := SetSetting(tenantID, SettingRequireRehearsal, "false", "system"); err != nil { // 162.19, not under test
		t.Fatal(err)
	}
	if err := SaveChannelCredential(tenantID, "GRD", map[string]string{"token": "local"}); err != nil {
		t.Fatalf("credential: %v", err)
	}
	return tenantID, schema, fixture
}

func guardChannelData(t *testing.T, schema, key string) string {
	t.Helper()
	var v string
	if err := db.DB.QueryRow("SELECT COALESCE(data->>$1, '') FROM "+schema+".documents WHERE doctype = 'Channel' AND id = 'GRD'", key).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func guardLastRun(t *testing.T, schema string) string {
	t.Helper()
	var s string
	_ = db.DB.QueryRow("SELECT status FROM " + schema + ".documents WHERE doctype = 'ChannelSyncRun' AND data->>'channel' = 'GRD' ORDER BY created_at DESC, id DESC LIMIT 1").Scan(&s)
	return s
}

func guardHealth(t *testing.T, tenantID string) ChannelHealth {
	t.Helper()
	all, err := GetConnectorHealth(tenantID)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range all {
		if h.Channel == "GRD" {
			return h
		}
	}
	t.Fatal("channel GRD missing from Connector health")
	return ChannelHealth{}
}

// TestChannelPullKeepsPlace is 402.10 end to end: a full pull moves the place
// to when it began; an order that cannot be taken in keeps the place for
// three reads, then the pull moves on and names it; sent right, it comes in once.
func TestChannelPullKeepsPlace(t *testing.T) {
	tenantID, schema, fixture := guardChannel(t, 1)
	order := func(id, sku string) ConnectorOrder {
		return ConnectorOrder{ChannelOrderID: id, CustomerName: "Guard buyer", ShippingAddress: "4 Guard Road, Pune 411001", ShippingState: "MH",
			PaymentStatus: "Confirmed", Lines: []ConnectorOrderLine{{ChannelSKU: sku, Quantity: 1, UnitPrice: 100}}}
	}
	fixture.orders = []ConnectorOrder{order("GRD-O1", "L-1")}
	before := time.Now().UTC().Add(-time.Second)
	if processed, failed, err := PullChannelOrders(context.Background(), tenantID, "GRD"); err != nil || processed != 1 || failed != 0 {
		t.Fatalf("first pull: processed=%d failed=%d err=%v", processed, failed, err)
	}
	mark, err := time.Parse(time.RFC3339, guardChannelData(t, schema, "last_pulled_until"))
	if err != nil || mark.Before(before.Truncate(time.Second)) {
		t.Fatalf("a full pull keeps its place: %q %v", guardChannelData(t, schema, "last_pulled_until"), err)
	}

	// An order the ERP refuses (no lines) fails; the place holds. The place is
	// set two hours back, as it is kept to the second.
	mark = time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Second)
	if err := mergeDocData(schema, "Channel", "GRD", map[string]interface{}{"last_pulled_until": mark.Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	broken := order("GRD-O2", "L-1")
	broken.Lines = nil
	fixture.orders = []ConnectorOrder{order("GRD-O1", "L-1"), broken}
	for try := 1; try <= 2; try++ {
		_, failed, err := PullChannelOrders(context.Background(), tenantID, "GRD")
		if err == nil || failed != 1 || !strings.Contains(err.Error(), "GRD-O2") || !strings.Contains(err.Error(), "reads them again") {
			t.Fatalf("try %d: failed=%d err=%v, want GRD-O2 named and read again", try, failed, err)
		}
		if !fixture.lastWindow().Equal(mark.Add(-15*time.Minute)) || guardChannelData(t, schema, "last_pulled_until") != mark.Format(time.RFC3339) {
			t.Fatalf("try %d: window %s, place %s; the place must hold", try, fixture.lastWindow(), guardChannelData(t, schema, "last_pulled_until"))
		}
	}
	_, _, err = PullChannelOrders(context.Background(), tenantID, "GRD")
	if err == nil || !strings.Contains(err.Error(), "after 3 tries") || !strings.Contains(err.Error(), "GRD-O2") {
		t.Fatalf("third try: err=%v, want the order named after 3 tries", err)
	}
	if moved, _ := time.Parse(time.RFC3339, guardChannelData(t, schema, "last_pulled_until")); guardLastRun(t, schema) != "Failed" || !moved.After(mark) {
		t.Fatalf("after 3 tries the place moves on and the run shows Failed: run=%s place=%s", guardLastRun(t, schema), guardChannelData(t, schema, "last_pulled_until"))
	}

	// A marketplace that sends the order right later: it comes in once.
	fixture.orders = []ConnectorOrder{order("GRD-O1", "L-1"), order("GRD-O2", "L-1")}
	if _, failed, err := PullChannelOrders(context.Background(), tenantID, "GRD"); err != nil || failed != 0 {
		t.Fatalf("fixed order: failed=%d err=%v, want GRD-O2 taken in", failed, err)
	}
	var n int
	_ = db.DB.QueryRow("SELECT COUNT(*) FROM " + schema + ".documents WHERE doctype = 'SalesOrder' AND data->>'channel' = 'GRD'").Scan(&n)
	if n != 2 {
		t.Fatalf("orders = %d, want each once", n)
	}
}

// TestChannelStockPushGuards is 402.11 and 402.13 end to end: a refused
// listing does not stop the others and shows as not sent; the schedule sends
// only what changed; a push that would empty the shop is held until an admin
// sends it once.
func TestChannelStockPushGuards(t *testing.T) {
	tenantID, schema, fixture := guardChannel(t, 25)
	ctx := context.Background()
	fixture.refuse["L-3"] = true
	processed, failed, err := SyncChannelInventory(ctx, tenantID, "GRD")
	if err != nil || processed != 24 || failed != 1 || len(fixture.takePushed()) != 24 {
		t.Fatalf("Push ATS: processed=%d failed=%d err=%v, want 24 sent past the refused one", processed, failed, err)
	}
	if h := guardHealth(t, tenantID); h.StockNotSent != 1 || len(h.NotSentSKUs) != 1 || h.NotSentSKUs[0] != "L-3" || h.State != ChannelStateLive {
		t.Fatalf("health: not sent=%d %v state=%s", h.StockNotSent, h.NotSentSKUs, h.State)
	}

	fixture.refuse = map[string]bool{}
	if processed, _, err := pushChannelStock(ctx, tenantID, "GRD", true); err != nil || processed != 1 {
		t.Fatalf("schedule after a refusal: processed=%d err=%v, want only L-3", processed, err)
	}
	if got := fixture.takePushed(); len(got) != 1 || got[0].ChannelSKU != "L-3" {
		t.Fatalf("sent %v, want L-3", got)
	}
	if processed, _, err := pushChannelStock(ctx, tenantID, "GRD", true); err != nil || processed != 0 {
		t.Fatalf("nothing changed: processed=%d err=%v", processed, err)
	}
	if _, err := db.DB.Exec("UPDATE " + schema + ".inventory_availability SET on_hand = 5, available = 5 WHERE sku = 'GRD-7'"); err != nil {
		t.Fatal(err)
	}
	if processed, _, err := pushChannelStock(ctx, tenantID, "GRD", true); err != nil || processed != 1 {
		t.Fatalf("one changed: processed=%d err=%v", processed, err)
	}
	if got := fixture.takePushed(); len(got) != 1 || got[0].ChannelSKU != "L-7" || got[0].Quantity != 5 {
		t.Fatalf("sent %v, want L-7 at 5", got)
	}
	if h := guardHealth(t, tenantID); h.StockNotSent != 0 {
		t.Fatalf("a listing sent is no longer not sent: %d", h.StockNotSent)
	}

	// Every listing's stock lost: the push is held, by the schedule and the button.
	if _, err := db.DB.Exec("UPDATE " + schema + ".inventory_availability SET on_hand = 0, available = 0 WHERE sku LIKE 'GRD-%'"); err != nil {
		t.Fatal(err)
	}
	for _, changesOnly := range []bool{true, false} {
		_, _, err := pushChannelStock(ctx, tenantID, "GRD", changesOnly)
		if err == nil || !strings.Contains(err.Error(), "held") || guardLastRun(t, schema) != "Held" || len(fixture.takePushed()) != 0 {
			t.Fatalf("changesOnly=%v: err=%v run=%s, want the push held and nothing sent", changesOnly, err, guardLastRun(t, schema))
		}
	}
	if h := guardHealth(t, tenantID); !h.StockHeld || h.State != ChannelStateStockHeld {
		t.Fatalf("health while held: held=%v state=%s", h.StockHeld, h.State)
	}
	if err := mergeDocData(schema, "Channel", "GRD", map[string]interface{}{"release_held_stock": true}); err != nil {
		t.Fatal(err)
	}
	if processed, _, err := pushChannelStock(ctx, tenantID, "GRD", true); err != nil || processed != 25 {
		t.Fatalf("sent once: processed=%d err=%v", processed, err)
	}
	if guardChannelData(t, schema, "release_held_stock") != "false" || guardChannelData(t, schema, "stock_push_held") != "" {
		t.Fatalf("the tick sends once: release=%q held=%q", guardChannelData(t, schema, "release_held_stock"), guardChannelData(t, schema, "stock_push_held"))
	}
	if h := guardHealth(t, tenantID); h.StockHeld || h.State != ChannelStateLive {
		t.Fatalf("after sending: held=%v state=%s", h.StockHeld, h.State)
	}
}

// TestChannelPauseParts is 402.12: a paused part is refused by its button,
// records no run, and Connector health says what is paused.
func TestChannelPauseParts(t *testing.T) {
	tenantID, schema, fixture := guardChannel(t, 1)
	ctx := context.Background()
	if err := mergeDocData(schema, "Channel", "GRD", map[string]interface{}{"pause_order_pull": true, "pause_stock_push": "1"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := PullChannelOrders(ctx, tenantID, "GRD"); err == nil || !strings.Contains(err.Error(), "paused") {
		t.Fatalf("pull while paused: %v", err)
	}
	if _, _, err := SyncChannelInventory(ctx, tenantID, "GRD"); err == nil || !strings.Contains(err.Error(), "paused") {
		t.Fatalf("push while paused: %v", err)
	}
	if run := guardLastRun(t, schema); run != "" || len(fixture.windows) != 0 || len(fixture.takePushed()) != 0 {
		t.Fatalf("a paused part must not run: run=%q", run)
	}
	h := guardHealth(t, tenantID)
	if h.State != ChannelStatePaused || strings.Join(h.Paused, ",") != "Order pull,Stock push" {
		t.Fatalf("health: state=%s paused=%v", h.State, h.Paused)
	}
	if err := mergeDocData(schema, "Channel", "GRD", map[string]interface{}{"pause_order_pull": false, "pause_stock_push": false}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := SyncChannelInventory(ctx, tenantID, "GRD"); err != nil {
		t.Fatalf("push after resuming: %v", err)
	}
}
