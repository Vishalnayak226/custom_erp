package engines

// Item 405.3: a big price change reaches Shopify in one job. Above about 500
// changed variants the prices go as one Shopify bulk operation (one file,
// one line per product) instead of one call per product. The job's id is
// kept on the channel, so a job still running when the send ends is picked
// up by the next send. A price counts as sent only once Shopify's answer
// file shows the variant at that price; a refused product goes again.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"wholeops_erp/db"
)

var (
	// shopifyBulkPriceMin: more changed variants than this go as one job.
	shopifyBulkPriceMin = 500
	// shopifyBulkPriceLines caps the products in one job, so its answer
	// file stays well inside what the ERP reads; the rest go in the next.
	shopifyBulkPriceLines = 20000
	// shopifyBulkWait is how long a send waits on a job it started.
	shopifyBulkWait      = 60 * time.Second
	shopifyBulkPollEvery = 3 * time.Second
	// shopifyBulkAuditSKUs is how many prices one audit row lists.
	shopifyBulkAuditSKUs = 200
	// shopifyPriceJobActor names the job's own record changes (406.3).
	shopifyPriceJobActor = "system:job:shopify_prices"
)

// ShopifyPriceJob is a bulk price job Shopify is running for a channel.
type ShopifyPriceJob struct {
	ID       string `json:"id"`
	Started  string `json:"started_at"`
	Products int    `json:"products"`
	Variants int    `json:"variants"`
}

// shopifyPriceLocks keeps one price send per channel at a time: two at once
// could start two jobs, which Shopify refuses.
var shopifyPriceLocks sync.Map

func shopifyPriceLock(tenantID, channel string) func() {
	m, _ := shopifyPriceLocks.LoadOrStore(tenantID+"|"+channel, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func loadShopifyPriceJob(tenantID, channel string) (*ShopifyPriceJob, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	var raw string
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(data->'shopify_price_job', 'null')::text FROM %s.documents WHERE doctype = 'Channel' AND id = $1`, schema), channel).Scan(&raw); err != nil {
		return nil, err
	}
	if raw == "null" {
		return nil, nil
	}
	var j ShopifyPriceJob
	if err := json.Unmarshal([]byte(raw), &j); err != nil || j.ID == "" {
		return nil, nil
	}
	return &j, nil
}

// saveShopifyPriceJob keeps the job on the channel; nil clears it. It is its
// own key, so a settings save never drops it.
func saveShopifyPriceJob(tenantID, channel string, j *ShopifyPriceJob) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	// The job is the price send's own bookkeeping, so its audit row names
	// the job, whoever started the send (406.3).
	if j == nil {
		_, err = execAsActor(shopifyPriceJobActor, fmt.Sprintf(`UPDATE %s.documents SET data = data - 'shopify_price_job' WHERE doctype = 'Channel' AND id = $1`, schema), channel)
		return err
	}
	raw, _ := json.Marshal(j)
	_, err = execAsActor(shopifyPriceJobActor, fmt.Sprintf(`UPDATE %s.documents SET data = jsonb_set(data, '{shopify_price_job}', $2::jsonb) WHERE doctype = 'Channel' AND id = $1`, schema), channel, string(raw))
	return err
}

// ShopifyRunningPriceJob is the channel's price job still in Shopify, if any.
func ShopifyRunningPriceJob(tenantID, channel string) *ShopifyPriceJob {
	j, _ := loadShopifyPriceJob(tenantID, channel)
	return j
}

func shopifyVariantPriceInputs(variants []ShopifyVariantLink) []map[string]interface{} {
	vs := make([]map[string]interface{}, 0, len(variants))
	for _, v := range variants {
		vi := map[string]interface{}{"id": v.VariantGID, "price": shopifyMoneyString(v.Price)}
		if v.CompareAt > v.Price {
			vi["compareAtPrice"] = shopifyMoneyString(v.CompareAt)
		} else {
			vi["compareAtPrice"] = nil
		}
		vs = append(vs, vi)
	}
	return vs
}

// The mutation each line of the job runs; it answers with the variants'
// prices as Shopify now holds them.
const shopifyBulkPriceMutation = `mutation call($productId: ID!, $variants: [ProductVariantsBulkInput!]!) { productVariantsBulkUpdate(productId: $productId, variants: $variants) { productVariants { id price compareAtPrice } userErrors { field message } } }`

const shopifyBulkRunMutation = `mutation bulk($mutation: String!, $path: String!) { bulkOperationRunMutation(mutation: $mutation, stagedUploadPath: $path) { bulkOperation { id status } userErrors { field message } } }`

const shopifyBulkStatusQuery = `query job($id: ID!) { node(id: $id) { ... on BulkOperation { id status errorCode url partialDataUrl } } }`

// StartBulkPrices uploads one line per product (in the order given) and
// starts the job, returning its id.
func (shopifySDKConnector) StartBulkPrices(ctx context.Context, cred map[string]string, products []string, byProduct map[string][]ShopifyVariantLink) (string, error) {
	var file bytes.Buffer
	for _, p := range products {
		line, err := json.Marshal(map[string]interface{}{"productId": p, "variants": shopifyVariantPriceInputs(byProduct[p])})
		if err != nil {
			return "", err
		}
		file.Write(line)
		file.WriteByte('\n')
	}
	var st struct {
		Create struct {
			Targets []struct {
				URL        string                     `json:"url"`
				Parameters []shopifyStagedTargetParam `json:"parameters"`
			} `json:"stagedTargets"`
			UserErrors []shopifyUserError `json:"userErrors"`
		} `json:"stagedUploadsCreate"`
	}
	input := []map[string]interface{}{{"resource": "BULK_MUTATION_VARIABLES", "filename": "prices.jsonl", "mimeType": "text/jsonl", "httpMethod": "POST"}}
	if err := shopifyGQLWait(ctx, cred, shopifyStagedUploadsCreateMutation, map[string]interface{}{"input": input}, &st); err != nil {
		return "", err
	}
	if err := shopifyUserErrors(st.Create.UserErrors, "the price file"); err != nil {
		return "", err
	}
	if len(st.Create.Targets) != 1 {
		return "", fmt.Errorf("shopify gave no place for the price file")
	}
	t := st.Create.Targets[0]
	path := ""
	for _, p := range t.Parameters {
		if p.Name == "key" {
			path = p.Value
		}
	}
	if path == "" {
		return "", fmt.Errorf("shopify gave no path for the price file")
	}
	if err := putStagedUpload(ctx, t.URL, t.Parameters, ChannelImage{Filename: "prices.jsonl", MIMEType: "text/jsonl", Bytes: file.Bytes()}); err != nil {
		return "", fmt.Errorf("uploading the price file: %v", err)
	}
	var out struct {
		Run struct {
			Op *struct {
				ID string `json:"id"`
			} `json:"bulkOperation"`
			UserErrors []shopifyUserError `json:"userErrors"`
		} `json:"bulkOperationRunMutation"`
	}
	if err := shopifyGQLWait(ctx, cred, shopifyBulkRunMutation, map[string]interface{}{"mutation": shopifyBulkPriceMutation, "path": path}, &out); err != nil {
		return "", err
	}
	if err := shopifyUserErrors(out.Run.UserErrors, "the price job"); err != nil {
		return "", err
	}
	if out.Run.Op == nil || out.Run.Op.ID == "" {
		return "", fmt.Errorf("shopify did not start the price job")
	}
	return out.Run.Op.ID, nil
}

type shopifyBulkJob struct {
	ID         string `json:"id"`
	Status     string `json:"status"`
	ErrorCode  string `json:"errorCode"`
	URL        string `json:"url"`
	PartialURL string `json:"partialDataUrl"`
}

// BulkJob reads a job's state; a job Shopify no longer has comes back empty.
func (shopifySDKConnector) BulkJob(ctx context.Context, cred map[string]string, id string) (shopifyBulkJob, error) {
	var out struct {
		Node *shopifyBulkJob `json:"node"`
	}
	if err := shopifyGQLWait(ctx, cred, shopifyBulkStatusQuery, map[string]interface{}{"id": id}, &out); err != nil {
		return shopifyBulkJob{}, err
	}
	if out.Node == nil {
		return shopifyBulkJob{}, nil
	}
	return *out.Node, nil
}

// shopifyBulkPriceAnswer reads a job's answer file: each variant at the
// price Shopify now holds, and the products it refused with the first
// reason.
func shopifyBulkPriceAnswer(ctx context.Context, url string) (done []ShopifyVariantLink, refused int, reason string, err error) {
	if url == "" {
		return nil, 0, "", nil
	}
	status, body, err := doConnectorRequest(ctx, 2*time.Minute, http.MethodGet, url, nil, nil, "shopify")
	if err != nil {
		return nil, 0, "", fmt.Errorf("reading the price job's answer: %v", err)
	}
	if status < 200 || status >= 300 {
		return nil, 0, "", fmt.Errorf("reading the price job's answer: HTTP %d", status)
	}
	money := func(s *string) float64 {
		if s == nil {
			return 0
		}
		v, _ := strconv.ParseFloat(*s, 64)
		return round2(v)
	}
	for _, raw := range bytes.Split(body, []byte("\n")) {
		if len(bytes.TrimSpace(raw)) == 0 {
			continue
		}
		var line struct {
			Data struct {
				Upd *struct {
					Variants []struct {
						ID      string  `json:"id"`
						Price   *string `json:"price"`
						Compare *string `json:"compareAtPrice"`
					} `json:"productVariants"`
					UserErrors []shopifyUserError `json:"userErrors"`
				} `json:"productVariantsBulkUpdate"`
			} `json:"data"`
			Errors []struct {
				Message string `json:"message"`
			} `json:"errors"`
		}
		if json.Unmarshal(raw, &line) != nil {
			refused++
			continue
		}
		msg := ""
		switch {
		case len(line.Errors) > 0:
			msg = line.Errors[0].Message
		case line.Data.Upd == nil:
			msg = "no answer for the product"
		case len(line.Data.Upd.UserErrors) > 0:
			msg = line.Data.Upd.UserErrors[0].Message
		}
		if msg != "" {
			refused++
			if reason == "" {
				reason = msg
			}
			continue
		}
		for _, v := range line.Data.Upd.Variants {
			if v.ID != "" && v.Price != nil {
				done = append(done, ShopifyVariantLink{VariantGID: v.ID, Price: money(v.Price), CompareAt: money(v.Compare)})
			}
		}
	}
	return done, refused, reason, nil
}

// recordShopifyBulkPrices marks the variants Shopify confirmed as sent at
// those prices, and logs them in audit rows of shopifyBulkAuditSKUs each.
func recordShopifyBulkPrices(tenantID, channel, jobID string, done []ShopifyVariantLink) (int, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return 0, err
	}
	sent := 0
	for start := 0; start < len(done); start += shopifyBulkAuditSKUs {
		end := start + shopifyBulkAuditSKUs
		if end > len(done) {
			end = len(done)
		}
		rows := make([]map[string]interface{}, 0, end-start)
		for _, v := range done[start:end] {
			rows = append(rows, map[string]interface{}{"gid": v.VariantGID, "price": v.Price, "cmp": v.CompareAt})
		}
		raw, _ := json.Marshal(rows)
		res, err := db.DB.Query(fmt.Sprintf(`UPDATE %s.shopify_links l SET last_price = v.price, last_compare_at = v.cmp, updated_at = CURRENT_TIMESTAMP
			FROM jsonb_to_recordset($2::jsonb) AS v(gid text, price numeric, cmp numeric)
			WHERE l.channel = $1 AND l.variant_gid = v.gid RETURNING l.sku, v.price, v.cmp`, schema), channel, string(raw))
		if err != nil {
			return sent, err
		}
		parts := []string{}
		for res.Next() {
			var sku string
			var price, cmp float64
			if err := res.Scan(&sku, &price, &cmp); err != nil {
				res.Close()
				return sent, err
			}
			parts = append(parts, fmt.Sprintf("%s %.2f (MRP %.2f)", sku, price, cmp))
		}
		if err := res.Err(); err != nil {
			return sent, err
		}
		res.Close()
		if len(parts) == 0 {
			continue
		}
		sort.Strings(parts)
		sent += len(parts)
		LogAuditEvent(tenantID, shopifyActor, "INTEGRATION", "SHOPIFY_PRICES_SENT", fmt.Sprintf("channel %s, price job %s: %s", channel, jobID, strings.Join(parts, ", ")))
	}
	return sent, nil
}

// finishShopifyPriceJob looks at the channel's job: still running, it is
// left; finished, the prices Shopify confirmed are marked sent and the job
// is cleared. A job that failed keeps what it finished and returns why.
func finishShopifyPriceJob(ctx context.Context, tenantID, channel string, cred map[string]string, job *ShopifyPriceJob) (sent int, running bool, err error) {
	j, err := shopifyConn().BulkJob(ctx, cred, job.ID)
	if err != nil {
		return 0, true, err
	}
	switch j.Status {
	case "CREATED", "RUNNING", "CANCELING":
		return 0, true, nil
	}
	url := j.URL
	if j.Status != "COMPLETED" {
		url = j.PartialURL
	}
	done, refused, reason, err := shopifyBulkPriceAnswer(ctx, url)
	if err != nil {
		return 0, false, err // the job is kept: the next send reads its answer again
	}
	if sent, err = recordShopifyBulkPrices(tenantID, channel, job.ID, done); err != nil {
		return sent, false, err
	}
	if err := saveShopifyPriceJob(tenantID, channel, nil); err != nil {
		return sent, false, err
	}
	switch {
	case j.ID == "":
		LogAuditEvent(tenantID, shopifyActor, "INTEGRATION", "SHOPIFY_PRICE_JOB_LOST", fmt.Sprintf("channel %s: Shopify no longer has price job %s; its %d prices go again", channel, job.ID, job.Variants))
	case j.Status != "COMPLETED":
		why := strings.ToLower(j.Status)
		if j.ErrorCode != "" {
			why += " (" + j.ErrorCode + ")"
		}
		err = shopifyError(fmt.Sprintf("Shopify's price job ended %s after %d of %d prices; the rest go again on the next send", why, sent, job.Variants))
	case refused > 0:
		err = shopifyError(fmt.Sprintf("Shopify took %d prices and refused %d product(s): %s; they go again on the next send", sent, refused, reason))
	}
	return sent, false, err
}

// startShopifyPriceJob sends the changed prices as one job (at most
// shopifyBulkPriceLines products) and waits up to shopifyBulkWait for it.
func startShopifyPriceJob(ctx context.Context, tenantID, channel string, cred map[string]string, byProduct map[string][]ShopifyVariantLink) (sent int, job *ShopifyPriceJob, err error) {
	products := make([]string, 0, len(byProduct))
	for p := range byProduct {
		products = append(products, p)
	}
	sort.Strings(products)
	if len(products) > shopifyBulkPriceLines {
		products = products[:shopifyBulkPriceLines]
	}
	variants := 0
	for _, p := range products {
		variants += len(byProduct[p])
	}
	id, err := shopifyConn().StartBulkPrices(ctx, cred, products, byProduct)
	if err != nil {
		return 0, nil, err
	}
	job = &ShopifyPriceJob{ID: id, Started: time.Now().UTC().Format(time.RFC3339), Products: len(products), Variants: variants}
	if err := saveShopifyPriceJob(tenantID, channel, job); err != nil {
		return 0, nil, err
	}
	LogAuditEvent(tenantID, shopifyActor, "INTEGRATION", "SHOPIFY_PRICE_JOB_STARTED", fmt.Sprintf("channel %s: price job %s, %d prices in %d product(s)", channel, id, variants, len(products)))
	deadline := time.Now().Add(shopifyBulkWait)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return 0, job, nil
		case <-time.After(shopifyBulkPollEvery):
		}
		n, running, err := finishShopifyPriceJob(ctx, tenantID, channel, cred, job)
		if running {
			continue // still going, or its state could not be read this time
		}
		return n, nil, err
	}
	return 0, job, nil
}
