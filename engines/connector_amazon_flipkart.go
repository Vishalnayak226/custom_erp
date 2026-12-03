package engines

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var (
	amazonLWAURL    = "https://api.amazon.com/auth/o2/token"
	flipkartBaseURL = "https://api.flipkart.net"
)

func init() {
	registerOmnichannelConnector(amazonSPConnector{})
	registerOmnichannelConnector(flipkartConnector{})
}

type amazonSPConnector struct{}

func (amazonSPConnector) Descriptor() ConnectorDescriptor {
	return ConnectorDescriptor{Code: "Amazon", Kind: "marketplace", PullOrders: true, PushInventory: true, PublishCatalogue: true, PushStatus: true, PushPrice: true}
}
func (amazonSPConnector) RateLimit() (int, time.Duration) { return 5, time.Second }
func (amazonSPConnector) MapError(err error) string       { return DefaultConnectorErrorCode(err) }
func (amazonSPConnector) ValidateCredentials(c map[string]string) error {
	for _, k := range []string{"seller_id", "marketplace_id"} {
		if c[k] == "" {
			return fmt.Errorf("Amazon credential missing %s", k)
		}
	}
	if c["access_token"] == "" && (c["refresh_token"] == "" || c["lwa_client_id"] == "" || c["lwa_client_secret"] == "") {
		return fmt.Errorf("Amazon credential needs access_token or refresh_token plus LWA client credentials")
	}
	return nil
}
func amazonBase(c map[string]string) string {
	if c["base_url"] != "" {
		return strings.TrimRight(c["base_url"], "/")
	}
	return "https://sellingpartnerapi-eu.amazon.com"
}
func amazonToken(ctx context.Context, c map[string]string) (string, error) {
	if c["access_token"] != "" {
		return c["access_token"], nil
	}
	form := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {c["refresh_token"]}, "client_id": {c["lwa_client_id"]}, "client_secret": {c["lwa_client_secret"]}}.Encode()
	status, body, err := doConnectorRequest(ctx, 20*time.Second, http.MethodPost, amazonLWAURL, map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, []byte(form), "channel:amazon-auth")
	if err != nil {
		return "", err
	}
	if status < 200 || status >= 300 {
		return "", fmt.Errorf("Amazon LWA returned HTTP %d: %s", status, body)
	}
	var response struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return "", err
	}
	if response.AccessToken == "" {
		return "", fmt.Errorf("Amazon LWA returned no access token")
	}
	return response.AccessToken, nil
}
func amazonHeaders(token string) map[string]string {
	return map[string]string{"x-amz-access-token": token, "Accept": "application/json"}
}

func (amazonSPConnector) PullOrders(ctx context.Context, c map[string]string, req ConnectorPullRequest) (ConnectorOrderPage, error) {
	token, err := amazonToken(ctx, c)
	if err != nil {
		return ConnectorOrderPage{}, err
	}
	endpoint, _ := url.Parse(amazonBase(c) + "/orders/2026-01-01/orders")
	q := endpoint.Query()
	q.Set("marketplaceIds", c["marketplace_id"])
	// FULFILLMENT carries the order's status and who ships it; without it a
	// v2026 order has no status at all (402.1).
	// CANCELLATION carries a buyer's request to cancel an item (402.14).
	q.Set("includedData", "BUYER,RECIPIENT,FULFILLMENT,CANCELLATION")
	if req.Limit > 0 {
		q.Set("maxResultsPerPage", strconv.Itoa(req.Limit))
	}
	if !req.UpdatedAfter.IsZero() {
		q.Set("lastUpdatedAfter", req.UpdatedAfter.UTC().Format(time.RFC3339))
	}
	if req.Cursor != "" {
		q.Set("paginationToken", req.Cursor)
	}
	endpoint.RawQuery = q.Encode()
	var response struct {
		Orders []struct {
			OrderID     string   `json:"orderId"`
			OrderStatus string   `json:"orderStatus"` // older shape, read only when fulfillment is absent
			Programs    []string `json:"programs"`    // 402.5: AMAZON_EASY_SHIP
			Fulfillment struct {
				Status      string `json:"fulfillmentStatus"`
				FulfilledBy string `json:"fulfilledBy"`
			} `json:"fulfillment"`
			Buyer struct {
				Name string `json:"buyerName"`
			} `json:"buyer"`
			Recipient struct {
				DeliveryAddress struct {
					Name         string `json:"name"`
					AddressLine1 string `json:"addressLine1"`
					AddressLine2 string `json:"addressLine2"`
					AddressLine3 string `json:"addressLine3"`
					City         string `json:"city"`
					State        string `json:"stateOrRegion"`
					PostalCode   string `json:"postalCode"`
					Country      string `json:"countryCode"`
					Phone        string `json:"phone"`
				} `json:"deliveryAddress"`
			} `json:"recipient"`
			Items []struct {
				OrderItemID string `json:"orderItemId"`
				Quantity    int    `json:"quantityOrdered"`
				Product     struct {
					SellerSKU string `json:"sellerSku"`
					Price     struct {
						UnitPrice struct {
							Amount string `json:"amount"`
						} `json:"unitPrice"`
					} `json:"price"`
				} `json:"product"`
				Cancellation struct {
					Request struct {
						Requester string `json:"requester"`
						Reason    string `json:"cancelReason"`
					} `json:"cancellationRequest"`
					Execution struct {
						CancelledBy string `json:"cancelledBy"`
					} `json:"cancellationExecution"`
				} `json:"cancellation"`
			} `json:"orderItems"`
		} `json:"orders"`
		Pagination struct {
			NextToken string `json:"nextToken"`
		} `json:"pagination"`
	}
	if err := connectorJSONRequest(ctx, "Amazon", http.MethodGet, endpoint.String(), amazonHeaders(token), nil, &response); err != nil {
		return ConnectorOrderPage{}, err
	}
	page := ConnectorOrderPage{NextCursor: response.Pagination.NextToken}
	for _, row := range response.Orders {
		// lastUpdatedAfter surfaces every status transition, including a
		// buyer cancellation - Amazon does not filter those out of this
		// feed. An order not yet paid or not fulfillable is skipped, so it
		// cannot be picked for a sale that will never be paid; one already
		// shipped is not picked again. A cancellation comes back marked, so
		// the sync can cancel the OMS order it already made (402.1).
		status := row.Fulfillment.Status
		if status == "" {
			status = row.OrderStatus
		}
		// An FBA order often goes from pending to shipped between two pulls,
		// so a shipped one is still taken in: it is booked as shipped from
		// the channel's FBA location (402.9), once.
		fba := strings.EqualFold(row.Fulfillment.FulfilledBy, "AMAZON")
		cancelled := false
		switch strings.ToLower(strings.ReplaceAll(status, "_", "")) {
		case "canceled", "cancelled":
			cancelled = true
		case "pending", "pendingavailability", "unfulfillable":
			continue
		case "shipped":
			if !fba {
				continue
			}
		}
		address := row.Recipient.DeliveryAddress
		o := ConnectorOrder{ChannelOrderID: row.OrderID, CustomerName: row.Buyer.Name, CustomerPhone: address.Phone, ShippingState: address.State, ShippingAddress: strings.Join(strings.Fields(strings.Join([]string{address.Name, address.AddressLine1, address.AddressLine2, address.AddressLine3, address.City, address.State, address.PostalCode, address.Country}, " ")), " "), PaymentStatus: "Confirmed"}
		if cancelled {
			o.Status = ChannelOrderCancelled
		}
		// Amazon ships an FBA order from its own warehouse (402.9).
		o.FulfilledByChannel = fba
		// Amazon's courier collects an Easy Ship order from us (402.5).
		for _, program := range row.Programs {
			if strings.EqualFold(program, "AMAZON_EASY_SHIP") {
				o.ChannelShipping = EasyShipCarrier
			}
		}
		for _, line := range row.Items {
			amount, _ := strconv.ParseFloat(line.Product.Price.UnitPrice.Amount, 64)
			o.Lines = append(o.Lines, ConnectorOrderLine{ChannelSKU: line.Product.SellerSKU, Quantity: line.Quantity, UnitPrice: amount, ChannelLineID: line.OrderItemID})
			// A buyer's request not yet carried out holds the order (402.14);
			// once Amazon cancels it, the status above cancels it here.
			if req := line.Cancellation.Request; strings.EqualFold(req.Requester, "BUYER") && line.Cancellation.Execution.CancelledBy == "" && !cancelled {
				o.CancelRequested = true
				if o.CancelReason == "" {
					o.CancelReason = strings.TrimSpace(req.Reason)
				}
			}
		}
		page.Orders = append(page.Orders, o)
	}
	return page, nil
}
func (a amazonSPConnector) PushInventory(ctx context.Context, c map[string]string, updates []ConnectorInventoryUpdate) error {
	results, err := a.PushInventoryEach(ctx, c, updates)
	if err != nil {
		return err
	}
	return errors.Join(results...)
}

// PushInventoryEach sends each listing's stock and goes on past a listing
// Amazon refuses (402.11). A refused sign-in, a rate limit or Amazon down
// stops the push: the rest would fail the same way.
func (amazonSPConnector) PushInventoryEach(ctx context.Context, c map[string]string, updates []ConnectorInventoryUpdate) ([]error, error) {
	token, err := amazonToken(ctx, c)
	if err != nil {
		return nil, err
	}
	results := make([]error, 0, len(updates))
	for _, u := range updates {
		endpoint := fmt.Sprintf("%s/listings/2021-08-01/items/%s/%s?marketplaceIds=%s", amazonBase(c), url.PathEscape(c["seller_id"]), url.PathEscape(u.ChannelSKU), url.QueryEscape(c["marketplace_id"]))
		payload := map[string]interface{}{"productType": "PRODUCT", "patches": amazonOfferPatches(c, u)} // stock, and price (402.2)
		sendErr := connectorJSONRequest(ctx, "Amazon", http.MethodPatch, endpoint, amazonHeaders(token), payload, nil)
		var httpErr *ConnectorHTTPError
		if sendErr != nil && (!errors.As(sendErr, &httpErr) || httpErr.Status == 401 || httpErr.Status == 403 || httpErr.Status == 429 || httpErr.Status >= 500) {
			return results, sendErr
		}
		results = append(results, sendErr)
	}
	return results, nil
}
func (amazonSPConnector) PushOrderStatus(ctx context.Context, c map[string]string, u ConnectorStatusUpdate) error {
	if isOrderDecision(u.Status) {
		return ErrOrderDecisionPushUnsupported // Stage 88.3.1: this call is the shipment confirmation
	}
	token, err := amazonToken(ctx, c)
	if err != nil {
		return err
	}
	endpoint := amazonBase(c) + "/orders/v0/orders/" + url.PathEscape(u.ChannelOrderID) + "/shipmentConfirmation"
	if len(u.Items) == 0 {
		return fmt.Errorf("Amazon shipment confirmation requires order item ids and quantities")
	}
	items := make([]map[string]interface{}, 0, len(u.Items))
	for _, item := range u.Items {
		if item.OrderItemID == "" || item.Quantity <= 0 {
			return fmt.Errorf("Amazon shipment confirmation item requires order_item_id and positive quantity")
		}
		items = append(items, map[string]interface{}{"orderItemId": item.OrderItemID, "quantity": item.Quantity})
	}
	// packageReferenceId must be a positive number unique within the order,
	// so a second package of a split order gets 2, not 1 again (402.1).
	pkg := u.PackageNumber
	if pkg <= 0 {
		pkg = 1
	}
	payload := map[string]interface{}{"marketplaceId": c["marketplace_id"], "packageDetail": map[string]interface{}{"packageReferenceId": strconv.Itoa(pkg), "carrierCode": u.Carrier, "carrierName": u.Carrier, "trackingNumber": u.TrackingNumber, "shipDate": time.Now().UTC().Format(time.RFC3339), "orderItems": items}}
	return connectorJSONRequest(ctx, "Amazon", http.MethodPost, endpoint, amazonHeaders(token), payload, nil)
}

// PublishProduct lists the item by its product type's schema (402.3,
// connector_amazon_listing.go). A listing Amazon calls INVALID, or one with
// a value of the wrong kind, fails with the reasons.
func (amazonSPConnector) PublishProduct(ctx context.Context, c map[string]string, p ChannelProductPayload) (string, error) {
	check, sku, err := amazonListing(ctx, c, p, false)
	if err != nil {
		return "", err
	}
	if check.Status == "INVALID" {
		return "", fmt.Errorf("Amazon refused listing %s (%s): %s", p.ItemCode, check.ProductType, listingErrorText(check.Issues))
	}
	return sku, nil
}

type flipkartConnector struct{}

func (flipkartConnector) Descriptor() ConnectorDescriptor {
	return ConnectorDescriptor{Code: "Flipkart", Kind: "marketplace", PullOrders: true, PushInventory: true, PublishCatalogue: true, PushStatus: true, RequiresLocation: true, PushPrice: true}
}
func (flipkartConnector) RateLimit() (int, time.Duration) { return 20, time.Minute }
func (flipkartConnector) MapError(err error) string       { return DefaultConnectorErrorCode(err) }
func (flipkartConnector) ValidateCredentials(c map[string]string) error {
	if c["access_token"] == "" && (c["app_id"] == "" || c["app_secret"] == "") {
		return fmt.Errorf("Flipkart credential needs access_token or app_id/app_secret")
	}
	return nil
}
func flipkartBase(c map[string]string) string {
	if c["base_url"] != "" {
		return strings.TrimRight(c["base_url"], "/")
	}
	return flipkartBaseURL
}
func flipkartToken(ctx context.Context, c map[string]string) (string, error) {
	if c["access_token"] != "" {
		return c["access_token"], nil
	}
	endpoint := flipkartBase(c) + "/oauth-service/oauth/token?grant_type=client_credentials&scope=Seller_Api"
	auth := base64.StdEncoding.EncodeToString([]byte(c["app_id"] + ":" + c["app_secret"]))
	status, body, err := doConnectorRequest(ctx, 20*time.Second, http.MethodGet, endpoint, map[string]string{"Authorization": "Basic " + auth}, nil, "channel:flipkart-auth")
	if err != nil {
		return "", err
	}
	if status < 200 || status >= 300 {
		return "", fmt.Errorf("Flipkart OAuth returned HTTP %d: %s", status, body)
	}
	var response struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return "", err
	}
	if response.AccessToken == "" {
		return "", fmt.Errorf("Flipkart OAuth returned no access token")
	}
	return response.AccessToken, nil
}
func flipkartHeaders(token string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + token, "Accept": "application/json"}
}
func (flipkartConnector) PullOrders(ctx context.Context, c map[string]string, req ConnectorPullRequest) (ConnectorOrderPage, error) {
	token, err := flipkartToken(ctx, c)
	if err != nil {
		return ConnectorOrderPage{}, err
	}
	payload := map[string]interface{}{"filter": map[string]interface{}{"type": "preDispatch", "states": []string{"APPROVED", "PACKING_IN_PROGRESS", "PACKED", "READY_TO_DISPATCH"}}, "pagination": map[string]interface{}{"pageSize": 20}, "sort": map[string]string{"field": "orderDate", "order": "asc"}}
	if c["location_id"] != "" {
		payload["filter"].(map[string]interface{})["locationId"] = c["location_id"]
	}
	endpoint := flipkartBase(c) + "/sellers/v3/shipments/filter/"
	if req.Cursor != "" {
		endpoint = req.Cursor
	}
	var response struct {
		NextPageURL string `json:"nextPageUrl"`
		Shipments   []struct {
			ShipmentID string `json:"shipmentId"`
			LocationID string `json:"locationId"`
			OrderItems []struct {
				OrderItemID     string `json:"orderItemId"`
				SellerSKU       string `json:"sku"`
				Quantity        int    `json:"quantity"`
				PriceComponents struct {
					SellingPrice float64 `json:"sellingPrice"`
				} `json:"priceComponents"`
			} `json:"orderItems"`
		} `json:"shipments"`
	}
	if err := connectorJSONRequest(ctx, "Flipkart", http.MethodPost, endpoint, flipkartHeaders(token), payload, &response); err != nil {
		return ConnectorOrderPage{}, err
	}
	page := ConnectorOrderPage{NextCursor: response.NextPageURL}
	for _, s := range response.Shipments {
		o := ConnectorOrder{ChannelOrderID: s.ShipmentID, CustomerName: "Flipkart order " + s.ShipmentID, ShippingAddress: "Flipkart protected address", PaymentStatus: "Confirmed", LocationCode: s.LocationID}
		for _, line := range s.OrderItems {
			o.Lines = append(o.Lines, ConnectorOrderLine{ChannelSKU: line.SellerSKU, Quantity: line.Quantity, UnitPrice: line.PriceComponents.SellingPrice, ChannelLineID: line.OrderItemID})
		}
		page.Orders = append(page.Orders, o)
	}
	return page, nil
}
func (flipkartConnector) PushInventory(ctx context.Context, c map[string]string, updates []ConnectorInventoryUpdate) error {
	token, err := flipkartToken(ctx, c)
	if err != nil {
		return err
	}
	for start := 0; start < len(updates); start += 10 {
		end := start + 10
		if end > len(updates) {
			end = len(updates)
		}
		payload := map[string]interface{}{}
		for _, u := range updates[start:end] {
			location := u.LocationCode
			if location == "" {
				location = c["location_id"]
			}
			if u.ProductID == "" {
				return fmt.Errorf("Flipkart mapping for %s has no product_id", u.ChannelSKU)
			}
			payload[u.ChannelSKU] = map[string]interface{}{"product_id": u.ProductID, "locations": []map[string]interface{}{{"id": location, "inventory": u.Quantity}}}
		}
		if err := connectorJSONRequest(ctx, "Flipkart", http.MethodPost, flipkartBase(c)+"/sellers/listings/v3/update/inventory", flipkartHeaders(token), payload, nil); err != nil {
			return err
		}
		// 405.2: the channel's price list goes with the stock. Flipkart takes the
		// selling price with the MRP; a listing with no MRP, or priced above it,
		// keeps its Flipkart price.
		currency := c["currency"]
		if currency == "" {
			currency = "INR"
		}
		prices := map[string]interface{}{}
		for _, u := range updates[start:end] {
			if u.Price > 0 && u.MRP >= u.Price {
				prices[u.ChannelSKU] = map[string]interface{}{"product_id": u.ProductID, "price": map[string]interface{}{"mrp": u.MRP, "selling_price": u.Price, "currency": currency}}
			}
		}
		if len(prices) > 0 {
			if err := connectorJSONRequest(ctx, "Flipkart", http.MethodPost, flipkartBase(c)+"/sellers/listings/v3/update/price", flipkartHeaders(token), prices, nil); err != nil {
				return err
			}
		}
	}
	return nil
}
func (flipkartConnector) PushOrderStatus(ctx context.Context, c map[string]string, u ConnectorStatusUpdate) error {
	if isOrderDecision(u.Status) {
		return ErrOrderDecisionPushUnsupported // Stage 88.3.1: this call is the dispatch
	}
	token, err := flipkartToken(ctx, c)
	if err != nil {
		return err
	}
	return connectorJSONRequest(ctx, "Flipkart", http.MethodPost, flipkartBase(c)+"/sellers/v3/shipments/dispatch", flipkartHeaders(token), map[string]interface{}{"shipmentIds": []string{u.ChannelOrderID}}, nil)
}
func (flipkartConnector) PublishProduct(ctx context.Context, c map[string]string, p ChannelProductPayload) (string, error) {
	token, err := flipkartToken(ctx, c)
	if err != nil {
		return "", err
	}
	payload := map[string]interface{}{p.ItemCode: map[string]interface{}{"product_id": c["product_id"], "price": map[string]interface{}{}, "attributes": p.Attributes}}
	if err := connectorJSONRequest(ctx, "Flipkart", http.MethodPost, flipkartBase(c)+"/sellers/listings/v3", flipkartHeaders(token), payload, nil); err != nil {
		return "", err
	}
	return p.ItemCode, nil
}
