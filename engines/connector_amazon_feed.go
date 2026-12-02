package engines

// 402.2: Amazon's stock and price. Each listing's stock goes with its price
// from the channel's price list. A large catalogue goes as one
// JSON_LISTINGS_FEED through the Feeds API (2021-06-30) instead of a call per
// listing at five a second: create a feed document, upload the feed to the
// signed address Amazon gives, create the feed, and once Amazon is done read
// its processing report for the listings it refused.

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// amazonStockFeedMin is the push size from which Amazon gets a feed: 200
// listings one by one take 40 seconds of its rate limit.
const amazonStockFeedMin = 200

const amazonFeedContentType = "application/json; charset=UTF-8"

var _ ConnectorStockFeed = amazonSPConnector{}

func (amazonSPConnector) StockFeedMin() int { return amazonStockFeedMin }

// amazonOfferPatches is what one listing is sent: its stock, and its price
// when the channel has a price list. The price replaces the listing's offer
// price, as Amazon's own price update does.
func amazonOfferPatches(c map[string]string, u ConnectorInventoryUpdate) []map[string]interface{} {
	patches := []map[string]interface{}{{"op": "merge", "path": "/attributes/fulfillment_availability", "value": []map[string]interface{}{{"fulfillment_channel_code": "DEFAULT", "quantity": u.Quantity}}}}
	if u.Price > 0 {
		currency := c["currency"]
		if currency == "" {
			currency = "INR"
		}
		offer := map[string]interface{}{"marketplace_id": c["marketplace_id"], "currency": currency, "our_price": []map[string]interface{}{{"schedule": []map[string]interface{}{{"value_with_tax": u.Price}}}}}
		patches = append(patches, map[string]interface{}{"op": "replace", "path": "/attributes/purchasable_offer", "value": []map[string]interface{}{offer}})
	}
	return patches
}

// SubmitStockFeed sends every listing in one feed; message n is updates[n-1].
func (amazonSPConnector) SubmitStockFeed(ctx context.Context, c map[string]string, updates []ConnectorInventoryUpdate) (string, error) {
	token, err := amazonToken(ctx, c)
	if err != nil {
		return "", err
	}
	messages := make([]map[string]interface{}, 0, len(updates))
	for i, u := range updates {
		messages = append(messages, map[string]interface{}{"messageId": i + 1, "sku": u.ChannelSKU, "operationType": "PATCH", "productType": "PRODUCT", "patches": amazonOfferPatches(c, u)})
	}
	body, err := json.Marshal(map[string]interface{}{"header": map[string]interface{}{"sellerId": c["seller_id"], "version": "2.0", "issueLocale": "en_US"}, "messages": messages})
	if err != nil {
		return "", err
	}
	return amazonSubmitFeed(ctx, c, token, "JSON_LISTINGS_FEED", amazonFeedContentType, body)
}

// amazonSubmitFeed sends one feed through the Feeds API (2021-06-30): it
// creates a feed document, uploads body to the signed address Amazon gives,
// and creates the feed. The stock feed (402.2) and the Easy Ship label
// request (402.5) both go this way.
func amazonSubmitFeed(ctx context.Context, c map[string]string, token, feedType, contentType string, body []byte) (string, error) {
	var doc struct {
		ID  string `json:"feedDocumentId"`
		URL string `json:"url"`
	}
	if err := connectorJSONRequest(ctx, "Amazon", http.MethodPost, amazonBase(c)+"/feeds/2021-06-30/documents", amazonHeaders(token), map[string]string{"contentType": contentType}, &doc); err != nil {
		return "", err
	}
	if doc.ID == "" || doc.URL == "" {
		return "", fmt.Errorf("Amazon gave no address to upload the %s feed to", feedType)
	}
	// The upload address is signed already; it takes no Amazon token.
	status, response, err := doConnectorRequest(ctx, 2*time.Minute, http.MethodPut, doc.URL, map[string]string{"Content-Type": contentType}, body, "channel:amazon-feed")
	if err != nil {
		return "", err
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return "", &ConnectorHTTPError{Platform: "Amazon", Status: status, Body: strings.TrimSpace(string(response))}
	}
	var feed struct {
		ID string `json:"feedId"`
	}
	if err := connectorJSONRequest(ctx, "Amazon", http.MethodPost, amazonBase(c)+"/feeds/2021-06-30/feeds", amazonHeaders(token), map[string]interface{}{"feedType": feedType, "marketplaceIds": []string{c["marketplace_id"]}, "inputFeedDocumentId": doc.ID}, &feed); err != nil {
		return "", err
	}
	if feed.ID == "" {
		return "", fmt.Errorf("Amazon took the %s feed but gave no feed id", feedType)
	}
	return feed.ID, nil
}

// amazonFeedStatus is a feed's processing status and, once Amazon is done,
// the id of its processing report.
func amazonFeedStatus(ctx context.Context, c map[string]string, token, feedID string) (status, resultDocumentID string, err error) {
	var feed struct {
		Status string `json:"processingStatus"`
		Result string `json:"resultFeedDocumentId"`
	}
	if err := connectorJSONRequest(ctx, "Amazon", http.MethodGet, amazonBase(c)+"/feeds/2021-06-30/feeds/"+url.PathEscape(feedID), amazonHeaders(token), nil, &feed); err != nil {
		return "", "", err
	}
	return feed.Status, feed.Result, nil
}

// amazonDocument reads a feed or report document (kind "feeds" or
// "reports"): Amazon gives a signed address and says if the file is gzipped.
func amazonDocument(ctx context.Context, c map[string]string, token, kind, documentID string) ([]byte, error) {
	var doc struct {
		URL         string `json:"url"`
		Compression string `json:"compressionAlgorithm"`
	}
	if err := connectorJSONRequest(ctx, "Amazon", http.MethodGet, amazonBase(c)+"/"+kind+"/2021-06-30/documents/"+url.PathEscape(documentID), amazonHeaders(token), nil, &doc); err != nil {
		return nil, err
	}
	if doc.URL == "" {
		return nil, fmt.Errorf("Amazon gave no address for document %s", documentID)
	}
	status, raw, err := doConnectorRequest(ctx, 2*time.Minute, http.MethodGet, doc.URL, nil, nil, "channel:amazon-feed")
	if err != nil {
		return nil, err
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return nil, &ConnectorHTTPError{Platform: "Amazon", Status: status, Body: strings.TrimSpace(string(raw))}
	}
	if strings.EqualFold(doc.Compression, "GZIP") {
		zr, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("Amazon document %s: %w", documentID, err)
		}
		if raw, err = io.ReadAll(io.LimitReader(zr, 64<<20)); err != nil {
			return nil, fmt.Errorf("Amazon document %s: %w", documentID, err)
		}
	}
	return raw, nil
}

// StockFeedResult reads a feed's status and, once Amazon is done, its
// processing report: an ERROR issue refuses its message's listing.
func (amazonSPConnector) StockFeedResult(ctx context.Context, c map[string]string, feedID string) (StockFeedOutcome, error) {
	token, err := amazonToken(ctx, c)
	if err != nil {
		return StockFeedOutcome{}, err
	}
	feedStatus, result, err := amazonFeedStatus(ctx, c, token, feedID)
	if err != nil {
		return StockFeedOutcome{}, err
	}
	switch feedStatus {
	case "IN_QUEUE", "IN_PROGRESS":
		return StockFeedOutcome{}, nil
	case "CANCELLED":
		return StockFeedOutcome{Done: true, Failed: "Amazon cancelled stock feed " + feedID}, nil
	case "DONE", "FATAL":
	default:
		return StockFeedOutcome{}, fmt.Errorf("Amazon gave stock feed %s the status %q", feedID, feedStatus)
	}
	out := StockFeedOutcome{Done: true, Refused: map[int]string{}}
	if feedStatus == "FATAL" {
		out.Failed = "Amazon could not process stock feed " + feedID
	}
	if result == "" {
		return out, nil
	}
	raw, err := amazonDocument(ctx, c, token, "feeds", result)
	if err != nil {
		return StockFeedOutcome{}, err
	}
	var report struct {
		Issues []struct {
			MessageID int    `json:"messageId"`
			Code      string `json:"code"`
			Severity  string `json:"severity"`
			Message   string `json:"message"`
		} `json:"issues"`
	}
	if err := json.Unmarshal(raw, &report); err != nil {
		return StockFeedOutcome{}, fmt.Errorf("Amazon's stock feed report is not JSON: %w", err)
	}
	whole := ""
	for _, issue := range report.Issues {
		if !strings.EqualFold(issue.Severity, "ERROR") {
			continue
		}
		reason := strings.TrimSpace(issue.Code + " " + issue.Message)
		if issue.MessageID <= 0 { // about the whole feed
			if whole == "" {
				whole = reason
			}
			continue
		}
		if out.Refused[issue.MessageID] == "" {
			out.Refused[issue.MessageID] = reason
		} else {
			out.Refused[issue.MessageID] += "; " + reason
		}
	}
	if whole != "" {
		if out.Failed == "" {
			out.Failed = "Amazon refused stock feed " + feedID
		}
		out.Failed += ": " + whole
	}
	return out, nil
}
