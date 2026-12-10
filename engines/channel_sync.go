package engines

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"time"
	"wholeops_erp/db"

	"github.com/lib/pq"
)

type ChannelRuntimeConfig struct {
	Code                string `json:"code"`
	Platform            string `json:"platform"`
	Kind                string `json:"kind"`
	LocationCode        string `json:"location_code"`
	NoSplit             bool   `json:"no_split"`
	InventoryBuffer     int    `json:"inventory_buffer"`
	SyncIntervalMinutes int    `json:"sync_interval_minutes"`
	Status              string `json:"status"`
	// 402.12: an admin pauses order pull or stock push on one channel.
	PauseOrderPull bool `json:"pause_order_pull"`
	PauseStockPush bool `json:"pause_stock_push"`
	// 402.11: a stock push that would empty the shop is held (StockHeld)
	// until an admin ticks Send Held Stock Once (ReleaseHeldStock).
	ReleaseHeldStock bool `json:"release_held_stock"`
	StockHeld        bool `json:"stock_held"`
	// 402.2: the price list whose prices go with the stock, blank for none.
	PriceList string `json:"price_list_code"`
	// 402.9: the location that stands for Amazon's warehouse, blank for none.
	FBALocation string `json:"fba_location"`
}
type ChannelSKUMapping struct {
	SKU               string    `json:"sku"`
	Channel           string    `json:"channel"`
	ChannelSKU        string    `json:"channel_sku"`
	ExternalProductID string    `json:"external_product_id"`
	LocationCode      string    `json:"location_code"`
	UpdatedAt         time.Time `json:"updated_at"`
}
type ChannelHealth struct {
	Channel         string  `json:"channel"`
	Platform        string  `json:"platform"`
	LastSyncAt      string  `json:"last_sync_at"`
	LastStatus      string  `json:"last_status"`
	LastError       string  `json:"last_error"`
	LagSeconds      int64   `json:"lag_seconds"`
	Runs24h         int     `json:"runs_24h"`
	Failures24h     int     `json:"failures_24h"`
	FailureRate     float64 `json:"failure_rate"`
	OpenExceptions  int     `json:"open_exceptions"`
	CanPullOrders   bool    `json:"can_pull_orders"`
	CanPushATS      bool    `json:"can_push_ats"`
	CanListProducts bool    `json:"can_list_products"` // 146.4.5: the connector can read its listings
	// CredentialsSet (Stage 55.21) says whether the channel can connect at
	// all, so "never synced" and "not connected" read differently.
	CredentialsSet bool `json:"credentials_set"`
	// 402.13: the channel's one state (ChannelState*), what is paused, a
	// held stock push, and the listings the marketplace refused.
	State        string   `json:"state"`
	Paused       []string `json:"paused,omitempty"`
	StockHeld    bool     `json:"stock_held"`
	StockNotSent int      `json:"stock_not_sent"`
	NotSentSKUs  []string `json:"not_sent_skus,omitempty"`
}

type ChannelSKUException struct {
	ID           string `json:"id"`
	Channel      string `json:"channel"`
	ChannelSKU   string `json:"channel_sku"`
	FirstOrderID string `json:"first_order_id"`
	LastOrderID  string `json:"last_order_id"`
	Occurrences  int    `json:"occurrences"`
	CreatedAt    string `json:"created_at"`
}

func channelBool(v interface{}) bool {
	switch value := v.(type) {
	case bool:
		return value
	case string:
		return strings.EqualFold(strings.TrimSpace(value), "true") || strings.TrimSpace(value) == "1"
	case float64:
		return value != 0
	}
	return false
}

func LoadChannelRuntimeConfig(tenantID, channelCode string) (ChannelRuntimeConfig, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return ChannelRuntimeConfig{}, err
	}
	var raw []byte
	var status string
	err = db.DB.QueryRow(fmt.Sprintf(`SELECT data,status FROM %s.documents WHERE doctype='Channel' AND id=$1 AND deleted_at IS NULL`, schema), channelCode).Scan(&raw, &status)
	if err != nil {
		return ChannelRuntimeConfig{}, fmt.Errorf("channel %s not found", channelCode)
	}
	var data map[string]interface{}
	if err := json.Unmarshal(raw, &data); err != nil {
		return ChannelRuntimeConfig{}, err
	}
	cfg := ChannelRuntimeConfig{Code: channelCode, Platform: strings.TrimSpace(fmt.Sprint(data["platform"])), Kind: strings.TrimSpace(fmt.Sprint(data["connector_kind"])), LocationCode: strings.TrimSpace(fmt.Sprint(data["location_code"])), Status: status}
	if cfg.Platform == "" || cfg.Platform == "<nil>" {
		cfg.Platform = channelCode
	}
	if cfg.Kind == "<nil>" {
		cfg.Kind = ""
	}
	if cfg.LocationCode == "<nil>" {
		cfg.LocationCode = ""
	}
	cfg.NoSplit = channelBool(data["no_split"])
	cfg.InventoryBuffer = int(numericFromAny(data["inventory_buffer"]))
	cfg.SyncIntervalMinutes = int(numericFromAny(data["sync_interval_minutes"]))
	if cfg.SyncIntervalMinutes <= 0 {
		cfg.SyncIntervalMinutes = 15
	}
	cfg.PauseOrderPull = channelBool(data["pause_order_pull"])
	cfg.PauseStockPush = channelBool(data["pause_stock_push"])
	cfg.ReleaseHeldStock = channelBool(data["release_held_stock"])
	cfg.StockHeld = data["stock_push_held"] != nil
	cfg.PriceList = strings.TrimSpace(pimString(data["price_list_code"]))
	cfg.FBALocation = strings.TrimSpace(pimString(data["fba_location"]))
	return cfg, nil
}

func UpsertChannelSKUMapping(tenantID string, m ChannelSKUMapping) error {
	if m.SKU == "" || m.Channel == "" || m.ChannelSKU == "" {
		return fmt.Errorf("sku, channel and channel_sku are required")
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	_, err = db.DB.Exec(fmt.Sprintf(`INSERT INTO %s.channel_product_mapping (sku,channel,channel_sku,external_product_id,location_code,updated_at) VALUES ($1,$2,$3,$4,$5,CURRENT_TIMESTAMP) ON CONFLICT (sku,channel) DO UPDATE SET last_sent_qty=CASE WHEN channel_product_mapping.channel_sku=EXCLUDED.channel_sku THEN channel_product_mapping.last_sent_qty END,last_sent_price=CASE WHEN channel_product_mapping.channel_sku=EXCLUDED.channel_sku THEN channel_product_mapping.last_sent_price END,channel_sku=EXCLUDED.channel_sku,external_product_id=EXCLUDED.external_product_id,location_code=EXCLUDED.location_code,updated_at=CURRENT_TIMESTAMP`, schema), m.SKU, m.Channel, m.ChannelSKU, m.ExternalProductID, m.LocationCode)
	if err == nil {
		_, err = db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET status='Resolved',data=data || jsonb_build_object('status','Resolved','resolved_sku',$1::text,'resolved_at',$2::text),updated_at=CURRENT_TIMESTAMP WHERE doctype='ChannelSKUException' AND data->>'channel'=$3 AND data->>'channel_sku'=$4 AND status='Open'`, schema), m.SKU, time.Now().UTC().Format(time.RFC3339), m.Channel, m.ChannelSKU)
	}
	return err
}
func ListChannelSKUMappings(tenantID, channel string) ([]ChannelSKUMapping, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT sku,channel,channel_sku,COALESCE(external_product_id,''),COALESCE(location_code,''),updated_at FROM %s.channel_product_mapping WHERE ($1='' OR channel=$1) ORDER BY channel,sku`, schema), channel)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ChannelSKUMapping
	for rows.Next() {
		var m ChannelSKUMapping
		if err := rows.Scan(&m.SKU, &m.Channel, &m.ChannelSKU, &m.ExternalProductID, &m.LocationCode, &m.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func RecordChannelSKUException(tenantID, channel, channelSKU, channelOrderID string) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	var id string
	err = db.DB.QueryRow(fmt.Sprintf(`SELECT id FROM %s.documents WHERE doctype='ChannelSKUException' AND data->>'channel'=$1 AND data->>'channel_sku'=$2 AND status='Open' AND deleted_at IS NULL LIMIT 1`, schema), channel, channelSKU).Scan(&id)
	if err == nil {
		_, err = db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET data=jsonb_set(jsonb_set(data,'{occurrences}',to_jsonb(COALESCE((data->>'occurrences')::int,1)+1)),'{last_order_id}',to_jsonb($1::text)),updated_at=CURRENT_TIMESTAMP WHERE id=$2`, schema), channelOrderID, id)
		return err
	}
	if err != sql.ErrNoRows {
		return err
	}
	id = NewDocID("CSX")
	body, _ := json.Marshal(map[string]interface{}{"code": id, "channel": channel, "channel_sku": channelSKU, "first_order_id": channelOrderID, "last_order_id": channelOrderID, "occurrences": 1, "status": "Open"})
	_, err = db.DB.Exec(fmt.Sprintf(`INSERT INTO %s.documents(id,doctype,data,status,created_by) VALUES($1,'ChannelSKUException',$2,'Open','system')`, schema), id, body)
	return err
}

// 134.6 (47.10.1): most open unmapped-SKU exceptions the exceptions queue returns, most recently seen first.
const channelSKUExceptionCap = 1000

func ListOpenChannelSKUExceptions(tenantID, channel string) ([]ChannelSKUException, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT id,COALESCE(data->>'channel',''),COALESCE(data->>'channel_sku',''),COALESCE(data->>'first_order_id',''),COALESCE(data->>'last_order_id',''),CASE WHEN COALESCE(data->>'occurrences','') ~ '^\d+$' THEN (data->>'occurrences')::int ELSE 1 END,created_at::text FROM %s.documents WHERE doctype='ChannelSKUException' AND status='Open' AND deleted_at IS NULL AND ($1='' OR data->>'channel'=$1) ORDER BY updated_at DESC LIMIT %d`, schema, channelSKUExceptionCap), channel)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ChannelSKUException{}
	for rows.Next() {
		var item ChannelSKUException
		if err := rows.Scan(&item.ID, &item.Channel, &item.ChannelSKU, &item.FirstOrderID, &item.LastOrderID, &item.Occurrences, &item.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func recordChannelSyncRun(tenantID, channel, operation, status string, processed, failed int, started time.Time, runErr error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return
	}
	id := NewDocID("CSR")
	message := channelSyncRunError(runErr) // 404.2: masked and capped
	body, _ := json.Marshal(map[string]interface{}{"code": id, "channel": channel, "operation": operation, "status": status, "processed": processed, "failed": failed, "error": message, "started_at": started.UTC().Format(time.RFC3339), "finished_at": time.Now().UTC().Format(time.RFC3339)})
	_, _ = db.DB.Exec(fmt.Sprintf(`INSERT INTO %s.documents(id,doctype,data,status,created_by) VALUES($1,'ChannelSyncRun',$2,$3,'system')`, schema), id, body, status)
}

func PullChannelOrders(ctx context.Context, tenantID, channelCode string) (processed, failed int, err error) {
	cfg, cfgErr := LoadChannelRuntimeConfig(tenantID, channelCode)
	if cfgErr == nil && cfg.PauseOrderPull {
		return 0, 0, fmt.Errorf("order pull is paused on channel %s", channelCode) // 402.12
	}
	started := time.Now()
	status := "Success"
	defer func() {
		if err != nil {
			status = "Failed"
		}
		recordChannelSyncRun(tenantID, channelCode, "Order Pull", status, processed, failed, started, err)
	}()
	if cfgErr != nil {
		return 0, 0, cfgErr
	}
	connector, err := ResolveOmnichannelConnector(cfg.Platform)
	if err != nil {
		return 0, 0, err
	}
	cred, err := LoadConnectorCredential(tenantID, channelCode, cfg.Platform)
	if err != nil {
		return 0, 0, err
	}
	schema, _ := db.GetTenantSchema(tenantID)
	// 402.10: the pull reads from where the last full pull began (less an
	// overlap) and reads a window again while an order in it failed.
	state := loadChannelPullState(schema, channelCode)
	cursor := state.Cursor
	updatedAfter, opened := channelPullWindow(time.Now(), cursor, state.CursorFrom, state.CursorOpened, state.PulledUntil)
	if cursor == "" {
		state.Failed = nil
	}
	var firstErr error
	for pageNumber := 0; pageNumber < 100; pageNumber++ {
		page, pullErr := connector.PullOrders(ctx, cred, ConnectorPullRequest{UpdatedAfter: updatedAfter, Cursor: cursor, Limit: 100})
		if pullErr != nil {
			return processed, failed, pullErr
		}
		for _, o := range page.Orders {
			did, importErr := importConnectorOrder(tenantID, schema, channelCode, cfg, cfg.NoSplit || connector.Descriptor().NoSplit, o)
			if importErr != nil {
				failed++
				state.Failed = append(state.Failed, o.ChannelOrderID)
				if firstErr == nil {
					firstErr = importErr
				}
			} else if did == "imported" || did == "cancelled" {
				processed++
			}
		}
		cursor = page.NextCursor
		if cursorErr := saveChannelPullPage(schema, channelCode, cursor, updatedAfter, opened, state.Failed); cursorErr != nil {
			return processed, failed, cursorErr
		}
		if cursor == "" {
			return processed, failed, finishChannelPullWindow(schema, channelCode, opened, state.Retries, state.Failed, firstErr)
		}
	}
	return processed, failed, fmt.Errorf("channel %s exceeded 100 order pages in one sync", channelCode)
}

// importConnectorOrder takes one order a channel sent - by its API or in an
// order file (402.4) - through the one import. An order the channel ships
// itself (Amazon FBA) never reaches picking: with an FBA location it is booked
// shipped from there (402.9), without one it is not taken in; a cancellation
// cancels the order already in (402.1); the rest import once ("imported" also
// when it was already in).
func importConnectorOrder(tenantID, schema, channelCode string, cfg ChannelRuntimeConfig, noSplit bool, o ConnectorOrder) (string, error) {
	if o.FulfilledByChannel && cfg.FBALocation == "" {
		return "shipped by the channel", nil
	}
	if o.Status == ChannelOrderCancelled {
		return applyChannelCancellation(tenantID, schema, channelCode, o.ChannelOrderID)
	}
	if o.FulfilledByChannel {
		return importFBAOrder(tenantID, schema, channelCode, cfg, o)
	}
	lines := connectorOrderLines(o) // 346.7: with their discounts
	location := o.LocationCode
	if location == "" {
		location = cfg.LocationCode
	}
	orderID, err := ImportChannelSalesOrder(tenantID, ChannelOrderInput{Channel: channelCode, ChannelOrderID: o.ChannelOrderID, CustomerName: o.CustomerName, CustomerPhone: o.CustomerPhone, ShippingAddress: o.ShippingAddress, ShippingState: o.ShippingState, PaymentStatus: o.PaymentStatus, PreferredLocation: location, NoSplit: noSplit, Lines: lines})
	if err != nil {
		return "", err
	}
	// 146.4.1: the marketplace's own invoice number rides on the sale.
	if o.MarketplaceInvoiceNo != "" && orderID != "" && schema != "" {
		_ = mergeDocData(schema, "SalesOrder", orderID, map[string]interface{}{"marketplace_invoice_no": o.MarketplaceInvoiceNo})
	}
	// 402.5: the marketplace's courier collects it (Amazon Easy Ship).
	if o.ChannelShipping != "" && orderID != "" && schema != "" {
		_ = mergeDocData(schema, "SalesOrder", orderID, map[string]interface{}{"channel_shipping": o.ChannelShipping})
	}
	// 402.14: the buyer asked to cancel; hold it so it is not packed.
	if o.CancelRequested && orderID != "" && schema != "" {
		if err := holdForBuyerCancel(tenantID, schema, orderID, o.CancelReason); err != nil {
			return "", err
		}
	}
	return "imported", nil
}

// RefreshChannelBufferGuard keeps the shared channel_buffer term at 0 (405.1).
// A channel's buffer comes off only what that channel is sent
// (channelStockUpdates, shopifyStockFor). Until 405.1 this wrote the largest
// buffer of all active channels here, so every store's sellable stock lost it
// too, and Shopify then took its own buffer off a second time. A push clears
// what an earlier build wrote; nothing writes it again.
func RefreshChannelBufferGuard(tenantID string) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	_, err = db.DB.Exec(fmt.Sprintf(`UPDATE %s.inventory_availability SET channel_buffer=0,updated_at=CURRENT_TIMESTAMP WHERE channel_buffer<>0`, schema))
	return err
}

// SyncChannelInventory sends every listing's stock (the Push ATS button). The
// schedule sends only what changed (402.11, pushChannelStock).
func SyncChannelInventory(ctx context.Context, tenantID, channelCode string) (processed, failed int, err error) {
	return pushChannelStock(ctx, tenantID, channelCode, false)
}

// channelStockUpdates is the stock a channel is sent: each mapped SKU's
// sellable stock at its location, less the channel buffer, never below zero.
// The push sends it; a stock sheet writes it (402.4).
func channelStockUpdates(tenantID, channelCode string, cfg ChannelRuntimeConfig) ([]ConnectorInventoryUpdate, error) {
	if err := RefreshChannelBufferGuard(tenantID); err != nil {
		return nil, err
	}
	mappings, err := ListChannelSKUMappings(tenantID, channelCode)
	if err != nil {
		return nil, err
	}
	updates := make([]ConnectorInventoryUpdate, 0, len(mappings))
	off := listingStockOff(tenantID, channelCode) // 146.4.5: a listing switched off is not pushed
	prices := map[string]float64{}                // 402.2: a SKU not on the channel's price list keeps its marketplace price
	mrps := map[string]float64{}                  // 405.2: the MRP goes with a price (Flipkart takes both)
	if cfg.PriceList != "" {
		if prices, err = PriceListPrices(tenantID, cfg.PriceList, BusinessToday()); err != nil {
			return nil, err
		}
		priced := make([]string, 0, len(mappings))
		for _, m := range mappings {
			if prices[m.SKU] > 0 {
				priced = append(priced, m.SKU)
			}
		}
		if mrps, err = itemMRPs(tenantID, priced); err != nil {
			return nil, err
		}
	}
	for _, m := range mappings {
		if off[m.SKU] {
			continue
		}
		location := m.LocationCode
		if location == "" {
			location = cfg.LocationCode
		}
		quantity, quantityErr := ComputeSellableSKUATS(tenantID, m.SKU, location)
		if quantityErr != nil {
			return nil, quantityErr
		}
		quantity -= cfg.InventoryBuffer // 405.1: this channel's buffer, once
		if quantity < 0 {
			quantity = 0
		}
		u := ConnectorInventoryUpdate{ChannelSKU: m.ChannelSKU, Quantity: quantity, LocationCode: location, ProductID: m.ExternalProductID, Price: round2(prices[m.SKU])}
		if u.Price > 0 {
			u.MRP = round2(mrps[m.SKU])
		}
		updates = append(updates, u)
	}
	return updates, nil
}

// itemMRPs is each SKU's MRP, the item matched by its code or its id (one
// query for the whole channel); a SKU with no MRP is left out (405.2).
func itemMRPs(tenantID string, skus []string) (map[string]float64, error) {
	out := map[string]float64{}
	if len(skus) == 0 {
		return out, nil
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	want := make(map[string]bool, len(skus))
	for _, s := range skus {
		want[s] = true
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT id, COALESCE(data->>'code',''), COALESCE(data->>'mrp','') FROM %s.documents
		WHERE doctype = 'Item' AND deleted_at IS NULL AND (data->>'code' = ANY($1) OR id = ANY($1))`, schema), pq.Array(skus))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, code, raw string
		if err := rows.Scan(&id, &code, &raw); err != nil {
			return nil, err
		}
		mrp, perr := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		if perr != nil || mrp <= 0 {
			continue
		}
		if want[code] { // the code wins over another item's id
			out[code] = mrp
		} else if _, seen := out[id]; want[id] && !seen {
			out[id] = mrp
		}
	}
	return out, rows.Err()
}

func PushChannelOrderStatus(ctx context.Context, tenantID, channelCode string, u ConnectorStatusUpdate) error {
	cfg, err := LoadChannelRuntimeConfig(tenantID, channelCode)
	if err != nil {
		return err
	}
	connector, err := ResolveOmnichannelConnector(cfg.Platform)
	if err != nil {
		return err
	}
	cred, err := LoadConnectorCredential(tenantID, channelCode, cfg.Platform)
	if err != nil {
		return err
	}
	started := time.Now()
	err = connector.PushOrderStatus(ctx, cred, u)
	status := "Success"
	if err != nil {
		status = "Failed"
	}
	recordChannelSyncRun(tenantID, channelCode, "Status Push", status, 1, func() int {
		if err != nil {
			return 1
		}
		return 0
	}(), started, err)
	return err
}

func GetConnectorHealth(tenantID string) ([]ChannelHealth, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT id,COALESCE(data->>'platform',id),COALESCE(jsonb_typeof(data->'file_profile'),'')='object',COALESCE(jsonb_typeof(data->'stock_push_held'),'')='object',COALESCE(data->>'pause_order_pull',''),COALESCE(data->>'pause_stock_push','') FROM %s.documents WHERE doctype='Channel' AND status='Active' AND deleted_at IS NULL ORDER BY id`, schema))
	if err != nil {
		return nil, err
	}
	var out []ChannelHealth
	byFile := map[string]bool{}
	for rows.Next() {
		var h ChannelHealth
		var file bool
		var pausePull, pausePush string
		if err := rows.Scan(&h.Channel, &h.Platform, &file, &h.StockHeld, &pausePull, &pausePush); err != nil {
			rows.Close()
			return nil, err
		}
		byFile[h.Channel] = file
		if channelBool(pausePull) {
			h.Paused = append(h.Paused, "Order pull")
		}
		if channelBool(pausePush) {
			h.Paused = append(h.Paused, "Stock push")
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	for i := range out {
		h := &out[i]
		if connector, resolveErr := ResolveOmnichannelConnector(h.Platform); resolveErr == nil {
			descriptor := connector.Descriptor()
			h.CanPullOrders = descriptor.PullOrders
			h.CanPushATS = descriptor.PushInventory
			_, h.CanListProducts = connector.(ChannelProductLister)
		}
		var finished sql.NullString
		_ = db.DB.QueryRow(fmt.Sprintf(`SELECT data->>'finished_at',status,COALESCE(data->>'error','') FROM %s.documents WHERE doctype='ChannelSyncRun' AND data->>'channel'=$1 AND deleted_at IS NULL ORDER BY created_at DESC LIMIT 1`, schema), h.Channel).Scan(&finished, &h.LastStatus, &h.LastError)
		if finished.Valid {
			h.LastSyncAt = finished.String
			if t, e := time.Parse(time.RFC3339, finished.String); e == nil {
				h.LagSeconds = int64(time.Since(t).Seconds())
			}
		}
		_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*),COUNT(*) FILTER(WHERE status='Failed') FROM %s.documents WHERE doctype='ChannelSyncRun' AND data->>'channel'=$1 AND deleted_at IS NULL AND created_at>=CURRENT_TIMESTAMP-INTERVAL '24 hours'`, schema), h.Channel).Scan(&h.Runs24h, &h.Failures24h)
		if h.Runs24h > 0 {
			h.FailureRate = float64(h.Failures24h) / float64(h.Runs24h)
		}
		_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s.documents WHERE doctype='ChannelSKUException' AND data->>'channel'=$1 AND status='Open' AND deleted_at IS NULL`, schema), h.Channel).Scan(&h.OpenExceptions)
		_ = db.DB.QueryRow(fmt.Sprintf(`SELECT EXISTS(SELECT 1 FROM %s.channel_credentials WHERE channel_code = $1)`, schema), h.Channel).Scan(&h.CredentialsSet)
		// A provider error can echo a token or URL; the health table is shown
		// to admins, so it gets the same redaction the logs do.
		h.LastError = redactAndBoundLogField(h.LastError, 300)
		h.StockNotSent, h.NotSentSKUs = channelStockNotSent(schema, h.Channel)
		h.State = channelState(*h, byFile[h.Channel])
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Channel < out[j].Channel })
	return out, nil
}

func RunScheduledChannelSyncs(ctx context.Context, tenantID string) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return
	}
	ctx = withOutsideCallsSchema(ctx, schema) // 49.8.7a: the client's Outside calls switch
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT id FROM %s.documents WHERE doctype='Channel' AND status='Active' AND deleted_at IS NULL`, schema))
	if err != nil {
		return
	}
	var channels []string
	for rows.Next() {
		var c string
		if rows.Scan(&c) == nil {
			channels = append(channels, c)
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("RunScheduledChannelSyncs: rows: %v", err)
	}
	rows.Close()
	for _, channel := range channels {
		cfg, cfgErr := LoadChannelRuntimeConfig(tenantID, channel)
		if cfgErr != nil {
			continue
		}
		connector, resolveErr := ResolveOmnichannelConnector(cfg.Platform)
		if resolveErr != nil {
			continue
		}
		var lastRun sql.NullTime
		_ = db.DB.QueryRow(fmt.Sprintf(`SELECT MAX(created_at) AT TIME ZONE current_setting('TimeZone') FROM %s.documents WHERE doctype='ChannelSyncRun' AND data->>'channel'=$1`, schema), channel).Scan(&lastRun)
		if lastRun.Valid && time.Since(lastRun.Time) < time.Duration(cfg.SyncIntervalMinutes)*time.Minute {
			continue
		}
		// Stage 99: Shopify runs its own turn - the whole order, changed prices,
		// stock per location, payouts (shopify_sync.go).
		if strings.EqualFold(cfg.Platform, "Shopify") {
			RunShopifyScheduled(ctx, tenantID, channel)
			continue
		}
		// 402.12: a paused part waits; 402.11: the schedule sends only the
		// stock that changed.
		capabilities := connector.Descriptor()
		if capabilities.PullOrders && !cfg.PauseOrderPull {
			_, _, _ = PullChannelOrders(ctx, tenantID, channel)
		}
		if capabilities.PushInventory && !cfg.PauseStockPush {
			_, _, _ = pushChannelStock(ctx, tenantID, channel, true)
		}
	}
}
func StartChannelSyncWorker(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if !IsSchedulerLeader() { // 134.7: one server runs each sweep
					continue
				}
				schemas, err := sweepTenantSchemas("oms")
				if err != nil {
					log.Printf("[CHANNEL-SYNC] list tenants: %v", err)
					continue
				}
				for _, schema := range schemas {
					// Stage 49.3.2: an unresolved schema is skipped, not run
					// as the default client's syncs a second time.
					if tenantID := schemaToTenantID(schema); tenantID != "" {
						RunScheduledChannelSyncs(ctx, tenantID)
					}
				}
			}
		}
	}()
}
