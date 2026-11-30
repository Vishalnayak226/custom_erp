package engines

import (
	"strconv"
	"strings"
)

// Stage 42.1 - the traceability reports.
//
// All three are ReportDefinitions rather than bespoke endpoints, which is the
// point the plan makes about 42.1.9: "registered as a report, not a bespoke
// endpoint". Registering them here means they inherit the generic report
// screen, the CSV/PDF export, scheduled delivery, column-level masking and the
// role gate with no new frontend code at all - and the recall pair below is
// the plan's own proof that the 42.1.3 data model is right, since neither
// needed a store of its own.

func init() {
	// 42.1.6 - the near-expiry watchlist. The report a food or pharma
	// warehouse actually opens every morning.
	RegisterReport(ReportDefinition{
		ID: "batch-near-expiry", Label: "Batch Near-Expiry Watchlist", Category: "WMS",
		Columns: []ReportColumn{
			{Key: "sku", Label: "Item"},
			{Key: "batch_no", Label: "Batch / Lot"},
			{Key: "expiry_date", Label: "Expires"},
			{Key: "days_to_expiry", Label: "Days Left"},
			{Key: "status", Label: "Batch Status"},
			{Key: "qty_on_hand", Label: "Qty On Hand"},
			{Key: "locations", Label: "Locations"},
		},
		Params: []ReportParam{
			{Key: "within_days", Label: "Within (days, default 30)", Type: "text"},
		},
		Run: func(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
			within, _ := strconv.Atoi(params["within_days"])
			rows, err := GetNearExpiryBatches(tenantID, within)
			if err != nil {
				return nil, err
			}
			return structsToRows(rows)
		},
	})

	// 42.1.3 backward direction - "where is lot X right now". Answers the
	// first question of a recall: what is still on our shelves that we must
	// stop shipping.
	RegisterReport(ReportDefinition{
		ID: "batch-stock-inquiry", Label: "Batch Stock Inquiry", Category: "WMS",
		Columns: []ReportColumn{
			{Key: "sku", Label: "Item"},
			{Key: "batch_no", Label: "Batch / Lot"},
			{Key: "location_code", Label: "Location"},
			{Key: "bin_code", Label: "Bin"},
			{Key: "condition", Label: "Condition"},
			{Key: "qty", Label: "Qty"},
			{Key: "expiry_date", Label: "Expires"},
			{Key: "days_to_expiry", Label: "Days Left"},
			{Key: "batch_status", Label: "Batch Status"},
		},
		Params: []ReportParam{
			{Key: "sku", Label: "Item Code (optional)", Type: "text"},
			{Key: "location", Label: "Location (optional)", Type: "text"},
			{Key: "batch_no", Label: "Batch / Lot (optional)", Type: "text"},
		},
		Run: func(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
			rows, err := GetBatchStock(tenantID, params["sku"], params["location"], params["batch_no"])
			if err != nil {
				return nil, err
			}
			return structsToRows(rows)
		},
	})

	// 42.1.3 forward direction - "everywhere lot X has been". Filtered to the
	// outbound voucher types this is the customer-notification list; unfiltered
	// it is the full chain of custody from receipt to dispatch.
	RegisterReport(ReportDefinition{
		ID: "batch-movement-history", Label: "Batch Movement History (Recall)", Category: "WMS",
		Columns: []ReportColumn{
			{Key: "moved_at", Label: "When"},
			{Key: "sku", Label: "Item"},
			{Key: "batch_no", Label: "Batch / Lot"},
			{Key: "qty", Label: "Qty"},
			{Key: "voucher_type", Label: "Movement"},
			{Key: "voucher_id", Label: "Document"},
			{Key: "warehouse", Label: "Location"},
			{Key: "from_bin", Label: "From Bin"},
			{Key: "to_bin", Label: "To Bin"},
			{Key: "user_id", Label: "By"},
		},
		Params: []ReportParam{
			{Key: "batch_no", Label: "Batch / Lot", Type: "text", Required: true},
			{Key: "sku", Label: "Item Code (optional)", Type: "text"},
		},
		Run: func(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
			rows, err := GetBatchMovementHistory(tenantID, params["sku"], params["batch_no"])
			if err != nil {
				return nil, err
			}
			return structsToRows(rows)
		},
	})

	// GRN batch numbers (Stage 61) - scan a sticker's batch (or its SKU
	// barcode) and see which day each lot came in, how old it is and how much
	// of it is estimated to be left. Inventory, not WMS: GRN batches exist
	// whether or not the warehouse module is switched on.
	RegisterReport(ReportDefinition{
		ID: "batch-ageing", Label: "Batch Lookup & Ageing", Category: "Inventory",
		Columns: []ReportColumn{
			{Key: "batch_no", Label: "Batch"},
			{Key: "sku", Label: "Item"},
			{Key: "received_on", Label: "Received On"},
			{Key: "age_days", Label: "Age (days)"},
			{Key: "age_band", Label: "Age Band"},
			{Key: "grn", Label: "GRN"},
			{Key: "vendor", Label: "Supplier"},
			{Key: "received_qty", Label: "Received Qty"},
			{Key: "est_qty_left", Label: "Est. Left (FIFO)"},
			{Key: "expiry_date", Label: "Expires"},
			{Key: "status", Label: "Batch Status"},
		},
		Params: []ReportParam{
			{Key: "scan", Label: "Scan batch, barcode or SKU", Type: "text"},
			{Key: "min_age_days", Label: "Older than (days)", Type: "text"},
			{Key: "show", Label: "Show", Type: "select", Options: "All batches,Only with stock left"},
		},
		Run: func(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
			minAge, _ := strconv.Atoi(strings.TrimSpace(params["min_age_days"]))
			rows, err := GetBatchAgeing(tenantID, params["scan"], minAge, params["show"] == "Only with stock left")
			if err != nil {
				return nil, err
			}
			return structsToRows(rows)
		},
	})

	// Stage 61.9 - stock ageing by receipt: each SKU's stock on hand split
	// into age bands by the batches it is estimated (first in, first out) to
	// come from. 348.4: the Store filter ages one store's stock (or several, a
	// comma list); a store-limited user's run ages only their stores.
	stockAgeing := func(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
		stores, _ := reportSummedStores(params, ReportPage{})
		rows, err := GetStockAgeing(tenantID, params["scan"], stores...)
		if err != nil {
			return nil, err
		}
		return structsToRows(rows)
	}
	RegisterReport(ReportDefinition{
		ID: "stock-ageing", Label: "Stock Ageing (by GRN batch)", Category: "Inventory",
		Columns: []ReportColumn{
			{Key: "sku", Label: "Item"},
			{Key: "on_hand", Label: "On Hand"},
			{Key: "band_0_30", Label: "0-30 days"},
			{Key: "band_31_60", Label: "31-60 days"},
			{Key: "band_61_90", Label: "61-90 days"},
			{Key: "band_91_180", Label: "91-180 days"},
			{Key: "band_180_plus", Label: "Over 180 days"},
			{Key: "before_batches", Label: "Before batch numbers"},
			{Key: "oldest_batch", Label: "Oldest Batch Held"},
			{Key: "oldest_received_on", Label: "Oldest Received On"},
		},
		Params: []ReportParam{
			{Key: "scan", Label: "Scan barcode or SKU (optional)", Type: "text"},
			{Key: "location", Label: "Store (optional)", Type: "text"},
		},
		// Rows sum the stores, so there is no store column to cut: the cut
		// is made in the query (summedStoresPage).
		StoreKey: "location", Run: stockAgeing, RunPage: summedStoresPage(stockAgeing),
	})
}
