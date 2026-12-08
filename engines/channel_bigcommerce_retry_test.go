package engines

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"wholeops_erp/db"
)

// 483.3: a BigCommerce order whose import fails when its webhook arrives is
// kept as one durable retry job, and that job alone - read back from the
// database, as after a restart - imports it once BigCommerce answers again.
// The webhook used to answer 200 and keep only an audit line, and BigCommerce
// has no order pull to fall back on.
func TestBigCommerceFailedImportIsRecoveredByItsRetryJob(t *testing.T) {
	db.InitDB(testConnStr())
	const tenantID = "default"
	const sku = "T4833-BC-SKU"
	const channelCode = "T4833BigCommerce"
	const bcOrderID = int64(483303)
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatal(err)
	}
	seedChannelIntakeItem(t, schema, sku, channelCode, "483303")
	key := channelCode + ":483303"
	cleanJobs := func() {
		_, _ = db.DB.Exec(`DELETE FROM `+schema+`.async_jobs WHERE job_type = $1 AND idempotency_key = $2`, bigCommerceOrderImportJobType, key)
	}
	cleanJobs()
	t.Cleanup(cleanJobs)

	var down atomic.Bool
	down.Store(true)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`[{"status":503,"message":"maintenance"}]`))
			return
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/products"):
			_ = json.NewEncoder(w).Encode([]map[string]interface{}{{"sku": sku, "quantity": 1, "base_price": "499.0000"}})
		case strings.HasSuffix(r.URL.Path, "/shipping_addresses"):
			_ = json.NewEncoder(w).Encode([]map[string]interface{}{{"street_1": "3 Retry Road", "city": "Pune", "zip": "411001", "phone": "9876543210"}})
		default:
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"id": bcOrderID, "payment_status": "captured",
				"billing_address": map[string]interface{}{"first_name": "Re", "last_name": "Try"}})
		}
	}))
	defer server.Close()
	origURL := bigCommerceV2BaseURL
	bigCommerceV2BaseURL = func(storeHash string) string { return server.URL + "/stores/" + storeHash + "/v2" }
	defer func() { bigCommerceV2BaseURL = origURL }()
	if err := SaveChannelCredential(tenantID, channelCode, map[string]string{"store_hash": "bcstore4833", "access_token": "bc_tok"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.DB.Exec("DELETE FROM "+schema+".channel_credentials WHERE channel_code = $1", channelCode)
	})

	// The webhook's import fails; the order is queued, and a second hook for
	// the same order (BigCommerce sends several) keeps the one job.
	if _, err := ImportBigCommerceOrder(tenantID, channelCode, bcOrderID); err == nil {
		t.Fatal("the import should fail while BigCommerce answers 503")
	}
	first, err := QueueBigCommerceOrderRetry(tenantID, channelCode, bcOrderID)
	if err != nil {
		t.Fatalf("queue the retry: %v", err)
	}
	second, err := QueueBigCommerceOrderRetry(tenantID, channelCode, bcOrderID)
	if err != nil || second != first {
		t.Fatalf("a second hook for the order: job %q (%v), want the same job %q", second, err, first)
	}

	// After a restart only the database remains: the job row has what the
	// import needs.
	var raw []byte
	var status string
	if err := db.DB.QueryRow(`SELECT payload, status FROM `+schema+`.async_jobs WHERE id = $1`, first).Scan(&raw, &status); err != nil {
		t.Fatalf("the retry job is not in the database: %v", err)
	}
	if status != "Pending" {
		t.Fatalf("retry job status %q, want Pending", status)
	}
	job := Job{ID: first, JobType: bigCommerceOrderImportJobType}
	if err := json.Unmarshal(raw, &job.Payload); err != nil {
		t.Fatal(err)
	}
	if _, err := importBigCommerceOrderJob(context.Background(), schema, job); err == nil {
		t.Fatal("the job should still fail while BigCommerce is down")
	}
	down.Store(false)
	result, err := importBigCommerceOrderJob(context.Background(), schema, job)
	if err != nil {
		t.Fatalf("the retry job once BigCommerce is back: %v", err)
	}
	orderID, _ := result["order_id"].(string)
	assertSalesOrder(t, schema, orderID)
	again, err := importBigCommerceOrderJob(context.Background(), schema, job)
	if err != nil || again["order_id"] != orderID {
		t.Fatalf("running the job again: %v (%v), want the same order %s", again, err, orderID)
	}
	var orders int
	_ = db.DB.QueryRow("SELECT count(*) FROM "+schema+".documents WHERE doctype = 'SalesOrder' AND data->>'channel' = $1 AND data->>'channel_order_id' = '483303'", channelCode).Scan(&orders)
	if orders != 1 {
		t.Fatalf("%d orders for one BigCommerce order after the retries, want 1", orders)
	}
}
