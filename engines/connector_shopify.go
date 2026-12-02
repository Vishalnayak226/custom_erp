package engines

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Shopify connector (Stage 16.2). Uses the Admin GraphQL API (REST product
// endpoints are legacy per current Shopify guidance) - productSet for
// create/update, a real 3-step staged-upload flow for media (Shopify does
// not accept inline binary in GraphQL). Auth is a private/custom-app Admin
// API access token (per the user decision: no OAuth authorize-redirect
// flow, since this ERP runs its own store rather than being distributed to
// other merchants) - expected credential fields: "access_token",
// "shop_domain" (e.g. "mystore.myshopify.com").
//
// Scope simplification, stated explicitly: each ERP Item (parent or
// variant) publishes as its own standalone Shopify product for this pass -
// grouping ERP parent+variant Items into one Shopify product with real
// Shopify-side variants would need a richer payload shape than
// ChannelProductPayload currently carries, and is deferred rather than
// guessed at.
//
// Rate limiting: RateLimit() returns a conservative static floor (well
// under the roughly 1000 cost-points/60s budget Shopify documents,
// assuming a generous per-mutation cost estimate). The actual GraphQL
// response extensions.cost.throttleStatus is parsed and logged on every
// call for visibility - a genuinely adaptive bucket driven by that live
// data is a documented future enhancement, not implemented here, since it
// cannot be meaningfully tuned without traffic against a real store.

const shopifyAPIVersion = "2025-01"

// shopifyGraphQLURL is a var (not inline) so tests can point the
// connector at an httptest.Server instead of the real platform.
var shopifyGraphQLURL = func(shopDomain string) string {
	return fmt.Sprintf("https://%s/admin/api/%s/graphql.json", shopDomain, shopifyAPIVersion)
}

type shopifyConnector struct{}

func init() {
	registerConnector("Shopify", shopifyConnector{})
}

func (shopifyConnector) RateLimit() (int, time.Duration) {
	return 20, time.Minute // conservative floor; see file header note
}

type shopifyGraphQLRequest struct {
	Query     string                 `json:"query"`
	Variables map[string]interface{} `json:"variables,omitempty"`
}

type shopifyThrottleStatus struct {
	MaximumAvailable   float64 `json:"maximumAvailable"`
	CurrentlyAvailable float64 `json:"currentlyAvailable"`
	RestoreRate        float64 `json:"restoreRate"`
}

type shopifyGraphQLResponse struct {
	Data   json.RawMessage `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
	Extensions struct {
		Cost struct {
			RequestedQueryCost int                   `json:"requestedQueryCost"`
			ActualQueryCost    int                   `json:"actualQueryCost"`
			ThrottleStatus     shopifyThrottleStatus `json:"throttleStatus"`
		} `json:"cost"`
	} `json:"extensions"`
}

// callShopifyGraphQL POSTs one GraphQL request via the shared safe-HTTP
// helper (doConnectorRequest, engines/connector_http.go) and returns the
// parsed envelope. Logs the throttle status every call - see the rate
// limiting note above.
func callShopifyGraphQL(ctx context.Context, shopDomain, accessToken, query string, variables map[string]interface{}) (*shopifyGraphQLResponse, error) {
	reqBody, err := json.Marshal(shopifyGraphQLRequest{Query: query, Variables: variables})
	if err != nil {
		return nil, err
	}
	url := shopifyGraphQLURL(shopDomain)
	headers := map[string]string{
		"Content-Type":           "application/json",
		"X-Shopify-Access-Token": accessToken,
	}
	status, respBody, err := doConnectorRequest(ctx, 20*time.Second, http.MethodPost, url, headers, reqBody, "shopify")
	if err != nil {
		// CONN-0226 ("Channel publish failed") below, except a circuit-
		// breaker-open error (CONN-0225) - preserved as-is rather than
		// flattened into a new plain error, same "don't discard a precise
		// *ValidationError" reasoning engines/procurement.go's
		// ConvertRequisitionToOrder already applies to GenerateSequence's.
		if verr, ok := err.(*ValidationError); ok {
			return nil, verr
		}
		return nil, &ValidationError{Code: "CONN-0226", Message: fmt.Sprintf("shopify request failed: %v", err)}
	}
	if status < 200 || status >= 300 {
		msg := fmt.Sprintf("shopify returned HTTP %d: %s", status, string(respBody))
		return nil, &ValidationError{Code: classifyConnectorError(msg), Message: msg}
	}

	var parsed shopifyGraphQLResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, fmt.Errorf("failed to parse shopify response: %v", err)
	}
	if len(parsed.Errors) > 0 {
		// 26.4.8: classified against parsed.Errors[0].Message alone (not the
		// "shopify GraphQL error: " prefix below) so the dictionary matches
		// on the platform's own wording, not this connector's added prefix.
		code := classifyConnectorError(parsed.Errors[0].Message)
		return nil, &ValidationError{Code: code, Message: fmt.Sprintf("shopify GraphQL error: %s", parsed.Errors[0].Message)}
	}
	ts := parsed.Extensions.Cost.ThrottleStatus
	log.Printf("[SHOPIFY] query cost %d, throttle available %.0f/%.0f", parsed.Extensions.Cost.ActualQueryCost, ts.CurrentlyAvailable, ts.MaximumAvailable)
	return &parsed, nil
}

// --- 381.2 the login: a Dev Dashboard app's client ID and secret ----------------
//
// Since 2026-01-01 a shop can no longer make a "Develop apps" custom app, so
// its fixed Admin API token is gone for new shops. A Dev Dashboard app gives
// a client ID and secret instead, which Shopify swaps for a token that lasts
// 24 hours (the client credentials grant, for a shop in the app's own
// organisation). The connector asks for that token itself, keeps it in
// memory and asks again 10 minutes before it runs out. A fixed token saved
// before still works as it is.

// shopifyTokenURL is where the swap happens. A var so tests use a fake.
var shopifyTokenURL = func(shopDomain string) string {
	return fmt.Sprintf("https://%s/admin/oauth/access_token", shopDomain)
}

type shopifyCachedToken struct {
	token   string
	expires time.Time
}

var (
	shopifyTokenMu    sync.Mutex
	shopifyTokenCache = map[string]shopifyCachedToken{}
)

// shopifyUsesClientCredentials: the login is a client ID and secret.
func shopifyUsesClientCredentials(cred map[string]string) bool {
	return strings.TrimSpace(cred["client_id"]) != "" && strings.TrimSpace(cred["client_secret"]) != ""
}

// shopifyTokenKey keeps one token per shop and app; a new secret gets a new
// token (only a hash of the secret is held).
func shopifyTokenKey(cred map[string]string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(cred["client_secret"])))
	return strings.ToLower(strings.TrimSpace(cred["shop_domain"])) + "|" + strings.TrimSpace(cred["client_id"]) + "|" + hex.EncodeToString(sum[:8])
}

func forgetShopifyToken(cred map[string]string) {
	shopifyTokenMu.Lock()
	delete(shopifyTokenCache, shopifyTokenKey(cred))
	shopifyTokenMu.Unlock()
}

// shopifyAccessToken is the Admin API token for a saved login: the kept
// 24-hour token, a new one when it is near its end, or the fixed token.
func shopifyAccessToken(ctx context.Context, cred map[string]string) (string, error) {
	shop := strings.TrimSpace(cred["shop_domain"])
	if !shopifyUsesClientCredentials(cred) {
		if t := strings.TrimSpace(cred["access_token"]); t != "" && shop != "" {
			return t, nil
		}
		// CONN-0224 (Stage 25.6): "Live connector credentials missing."
		return "", &ValidationError{Code: "CONN-0224", Message: "shopify credential missing shop_domain and a login (client_id and client_secret, or access_token) - save them on the channel's Shopify page"}
	}
	if shop == "" {
		return "", &ValidationError{Code: "CONN-0224", Message: "shopify credential missing shop_domain - save it on the channel's Shopify page"}
	}
	key := shopifyTokenKey(cred)
	shopifyTokenMu.Lock()
	kept, ok := shopifyTokenCache[key]
	shopifyTokenMu.Unlock()
	if ok && time.Until(kept.expires) > 10*time.Minute {
		return kept.token, nil
	}
	form := url.Values{"grant_type": {"client_credentials"}, "client_id": {strings.TrimSpace(cred["client_id"])}, "client_secret": {strings.TrimSpace(cred["client_secret"])}}.Encode()
	headers := map[string]string{"Content-Type": "application/x-www-form-urlencoded", "Accept": "application/json"}
	status, body, err := doConnectorRequest(ctx, 20*time.Second, http.MethodPost, shopifyTokenURL(shop), headers, []byte(form), "shopify")
	if err != nil {
		if verr, ok := err.(*ValidationError); ok {
			return "", verr
		}
		return "", &ValidationError{Code: "CONN-0226", Message: fmt.Sprintf("shopify token request failed: %v", err)}
	}
	var got struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if status < 200 || status >= 300 || json.Unmarshal(body, &got) != nil || got.AccessToken == "" {
		return "", &ValidationError{Code: "CONN-0226", Message: shopifyTokenRefusal(status, body)}
	}
	life := time.Duration(got.ExpiresIn) * time.Second
	if got.ExpiresIn <= 0 {
		life = time.Hour // no life given: ask again soon rather than guess a long one
	}
	shopifyTokenMu.Lock()
	shopifyTokenCache[key] = shopifyCachedToken{token: got.AccessToken, expires: time.Now().Add(life)}
	shopifyTokenMu.Unlock()
	return got.AccessToken, nil
}

// shopifyTokenRefusal turns Shopify's refusal (JSON or an HTML page) into
// what the administrator does next.
func shopifyTokenRefusal(status int, body []byte) string {
	text := strings.ToLower(string(body))
	switch {
	case strings.Contains(text, "app_not_installed"):
		return "the Shopify app is not installed on this shop - in the Dev Dashboard open the app, choose Install app and approve it on Shopify's own page"
	case strings.Contains(text, "shop_not_permitted"):
		return "this Shopify app belongs to another organisation - make the app in the Dev Dashboard of the organisation that owns this shop"
	case strings.Contains(text, "invalid_client") || status == http.StatusUnauthorized:
		return "Shopify refused the client ID or secret - copy both again from the Dev Dashboard, the app's Settings"
	}
	snippet := strings.TrimSpace(string(body))
	if len(snippet) > 200 {
		snippet = snippet[:200]
	}
	return fmt.Sprintf("Shopify gave no token (HTTP %d): %s", status, snippet)
}

// MergeShopifyLogin merges one typed login into the saved fields. A blank
// box keeps what was saved. A client ID or secret typed replaces a fixed
// token, and a fixed token typed alone replaces the client ID and secret, so
// the login just typed is the one used. A Dev Dashboard app signs its
// webhooks with its client secret, so that is the webhook secret unless
// another is typed. prefix is "" for the main login. It returns what is
// still missing, or "".
func MergeShopifyLogin(fields map[string]string, prefix, clientID, clientSecret, accessToken, webhookSecret string) string {
	clientID, clientSecret = strings.TrimSpace(clientID), strings.TrimSpace(clientSecret)
	accessToken, webhookSecret = strings.TrimSpace(accessToken), strings.TrimSpace(webhookSecret)
	switch {
	case clientID != "" || clientSecret != "":
		if clientID != "" {
			fields[prefix+"client_id"] = clientID
		}
		if clientSecret != "" {
			fields[prefix+"client_secret"] = clientSecret
			if webhookSecret == "" {
				webhookSecret = clientSecret
			}
		}
		delete(fields, prefix+"access_token")
	case accessToken != "":
		fields[prefix+"access_token"] = accessToken
		delete(fields, prefix+"client_id")
		delete(fields, prefix+"client_secret")
	}
	if webhookSecret != "" {
		fields[prefix+"webhook_secret"] = webhookSecret
	}
	hasID, hasSecret := fields[prefix+"client_id"] != "", fields[prefix+"client_secret"] != ""
	switch {
	case hasID != hasSecret:
		return "both the client ID and the client secret are needed"
	case !hasID && fields[prefix+"access_token"] == "":
		return "the app's client ID and client secret are needed"
	}
	return ""
}

// shopifyCall runs one GraphQL request with a saved login. When Shopify
// refuses a kept token (401: the app was reinstalled or its secret rotated)
// the token is forgotten and a new one asked for, once.
func shopifyCall(ctx context.Context, cred map[string]string, query string, vars map[string]interface{}) (*shopifyGraphQLResponse, error) {
	token, err := shopifyAccessToken(ctx, cred)
	if err != nil {
		return nil, err
	}
	resp, err := callShopifyGraphQL(ctx, cred["shop_domain"], token, query, vars)
	if err != nil && shopifyUsesClientCredentials(cred) && strings.Contains(err.Error(), "HTTP 401") {
		forgetShopifyToken(cred)
		if token, err = shopifyAccessToken(ctx, cred); err != nil {
			return nil, err
		}
		return callShopifyGraphQL(ctx, cred["shop_domain"], token, query, vars)
	}
	return resp, err
}

var shopifyProductSetMutation = strings.Join([]string{
	"mutation productSet($input: ProductSetInput!) {",
	"  productSet(input: $input, synchronous: true) {",
	"    product { id }",
	"    userErrors { field message }",
	"  }",
	"}",
}, "\n")

func (shopifyConnector) PublishProduct(ctx context.Context, cred map[string]string, payload ChannelProductPayload) (string, error) {
	shopDomain := cred["shop_domain"]
	accessToken, err := shopifyAccessToken(ctx, cred) // 381.2: fixed or 24-hour token
	if err != nil {
		return "", err
	}

	metafields := []map[string]interface{}{}
	vendor, productType, tags := "", "", ""
	for target, value := range payload.Attributes {
		switch strings.ToLower(target) {
		case "vendor":
			vendor = value
		case "product_type", "producttype":
			productType = value
		case "tags":
			tags = value
		default:
			metafields = append(metafields, map[string]interface{}{
				"namespace": "custom",
				"key":       target,
				"value":     value,
				"type":      "single_line_text_field",
			})
		}
	}

	input := map[string]interface{}{
		"title":           payload.Title,
		"descriptionHtml": payload.Description,
	}
	if vendor != "" {
		input["vendor"] = vendor
	}
	if productType != "" {
		input["productType"] = productType
	}
	if tags != "" {
		input["tags"] = strings.Split(tags, ",")
	}
	if len(metafields) > 0 {
		input["metafields"] = metafields
	}

	resp, err := callShopifyGraphQL(ctx, shopDomain, accessToken, shopifyProductSetMutation, map[string]interface{}{"input": input})
	if err != nil {
		return "", err
	}

	var result struct {
		ProductSet struct {
			Product struct {
				ID string `json:"id"`
			} `json:"product"`
			UserErrors []struct {
				Field   []string `json:"field"`
				Message string   `json:"message"`
			} `json:"userErrors"`
		} `json:"productSet"`
	}
	if err := json.Unmarshal(resp.Data, &result); err != nil {
		return "", fmt.Errorf("failed to parse productSet response: %v", err)
	}
	if len(result.ProductSet.UserErrors) > 0 {
		userErr := result.ProductSet.UserErrors[0].Message
		return "", &ValidationError{Code: classifyConnectorError(userErr), Message: fmt.Sprintf("shopify rejected the product: %s", userErr)}
	}
	externalID := result.ProductSet.Product.ID
	if externalID == "" {
		return "", fmt.Errorf("shopify did not return a product id")
	}

	if len(payload.Images) > 0 {
		if err := uploadShopifyMedia(ctx, shopDomain, accessToken, externalID, payload.Images); err != nil {
			// Media failure does not fail the whole publish - the product
			// itself was created successfully, which is the primary
			// outcome; log so it is visible rather than silently dropped.
			log.Printf("[SHOPIFY] product %s created but media upload failed: %v", externalID, err)
		}
	}

	return externalID, nil
}

var shopifyStagedUploadsCreateMutation = strings.Join([]string{
	"mutation stagedUploadsCreate($input: [StagedUploadInput!]!) {",
	"  stagedUploadsCreate(input: $input) {",
	"    stagedTargets { url resourceUrl parameters { name value } }",
	"    userErrors { field message }",
	"  }",
	"}",
}, "\n")

var shopifyProductCreateMediaMutation = strings.Join([]string{
	"mutation productCreateMedia($productId: ID!, $media: [CreateMediaInput!]!) {",
	"  productCreateMedia(productId: $productId, media: $media) {",
	"    media { alt }",
	"    mediaUserErrors { field message }",
	"  }",
	"}",
}, "\n")

type shopifyStagedTargetParam struct {
	Name  string
	Value string
}

// uploadShopifyMedia implements the real Shopify 3-step upload flow (it
// does not accept inline binary data in a GraphQL request): (1) ask
// Shopify for a pre-signed upload target per file, (2) PUT the raw bytes
// to that target, (3) attach the now-staged resource to the product.
func uploadShopifyMedia(ctx context.Context, shopDomain, accessToken, productID string, images []ChannelImage) error {
	stagedInputs := make([]map[string]interface{}, len(images))
	for i, img := range images {
		stagedInputs[i] = map[string]interface{}{
			"filename":   img.Filename,
			"mimeType":   img.MIMEType,
			"httpMethod": "POST",
			"resource":   "IMAGE",
			"fileSize":   fmt.Sprintf("%d", len(img.Bytes)),
		}
	}
	resp, err := callShopifyGraphQL(ctx, shopDomain, accessToken, shopifyStagedUploadsCreateMutation, map[string]interface{}{"input": stagedInputs})
	if err != nil {
		return fmt.Errorf("stagedUploadsCreate failed: %v", err)
	}
	var staged struct {
		StagedUploadsCreate struct {
			StagedTargets []struct {
				URL         string                     `json:"url"`
				ResourceURL string                     `json:"resourceUrl"`
				Parameters  []shopifyStagedTargetParam `json:"parameters"`
			} `json:"stagedTargets"`
			UserErrors []struct{ Message string } `json:"userErrors"`
		} `json:"stagedUploadsCreate"`
	}
	if err := json.Unmarshal(resp.Data, &staged); err != nil {
		return fmt.Errorf("failed to parse stagedUploadsCreate response: %v", err)
	}
	if len(staged.StagedUploadsCreate.UserErrors) > 0 {
		return fmt.Errorf("stagedUploadsCreate rejected: %s", staged.StagedUploadsCreate.UserErrors[0].Message)
	}
	targets := staged.StagedUploadsCreate.StagedTargets
	if len(targets) != len(images) {
		return fmt.Errorf("expected %d staged targets, got %d", len(images), len(targets))
	}

	mediaInputs := make([]map[string]interface{}, 0, len(images))
	for i, img := range images {
		target := targets[i]
		if err := putStagedUpload(ctx, target.URL, target.Parameters, img); err != nil {
			log.Printf("[SHOPIFY] staged upload failed for %s: %v", img.Filename, err)
			continue
		}
		mediaInputs = append(mediaInputs, map[string]interface{}{
			"originalSource":   target.ResourceURL,
			"mediaContentType": "IMAGE",
		})
	}
	if len(mediaInputs) == 0 {
		return fmt.Errorf("no images successfully staged")
	}

	_, err = callShopifyGraphQL(ctx, shopDomain, accessToken, shopifyProductCreateMediaMutation, map[string]interface{}{
		"productId": productID,
		"media":     mediaInputs,
	})
	return err
}

var shopifyProductQuery = strings.Join([]string{
	"query readProduct($id: ID!) {",
	"  product(id: $id) {",
	"    title",
	"    descriptionHtml",
	"    vendor",
	"    productType",
	"    tags",
	"    metafields(first: 50, namespace: \"custom\") { edges { node { key value } } }",
	"    images(first: 250) { edges { node { id } } }",
	"  }",
	"}",
}, "\n")

// FetchProductState implements ChannelReader (Stage 36.4.5): reads a
// product's current state back from Shopify by the GID PublishProduct
// returned, and reshapes it into exactly the same ChannelProductPayload
// shape PublishProduct builds from ERP data - so buildChannelDiff can
// compare "what the channel holds" against "what we would send" field by
// field without a second payload shape to keep in sync.
func (shopifyConnector) FetchProductState(ctx context.Context, cred map[string]string, externalID string) (ChannelProductPayload, error) {
	resp, err := shopifyCall(ctx, cred, shopifyProductQuery, map[string]interface{}{"id": externalID})
	if err != nil {
		return ChannelProductPayload{}, err
	}
	var result struct {
		Product *struct {
			Title           string   `json:"title"`
			DescriptionHTML string   `json:"descriptionHtml"`
			Vendor          string   `json:"vendor"`
			ProductType     string   `json:"productType"`
			Tags            []string `json:"tags"`
			Metafields      struct {
				Edges []struct {
					Node struct {
						Key   string `json:"key"`
						Value string `json:"value"`
					} `json:"node"`
				} `json:"edges"`
			} `json:"metafields"`
			Images struct {
				Edges []struct {
					Node struct {
						ID string `json:"id"`
					} `json:"node"`
				} `json:"edges"`
			} `json:"images"`
		} `json:"product"`
	}
	if err := json.Unmarshal(resp.Data, &result); err != nil {
		return ChannelProductPayload{}, fmt.Errorf("failed to parse product read response: %v", err)
	}
	if result.Product == nil {
		return ChannelProductPayload{}, fmt.Errorf("shopify product %q no longer exists", externalID)
	}
	p := result.Product
	payload := ChannelProductPayload{
		Title:       p.Title,
		Description: p.DescriptionHTML,
		Attributes:  map[string]string{},
	}
	if p.Vendor != "" {
		payload.Attributes["vendor"] = p.Vendor
	}
	if p.ProductType != "" {
		payload.Attributes["product_type"] = p.ProductType
	}
	if len(p.Tags) > 0 {
		payload.Attributes["tags"] = strings.Join(p.Tags, ",")
	}
	for _, edge := range p.Metafields.Edges {
		payload.Attributes[edge.Node.Key] = edge.Node.Value
	}
	// image_count is compared via len(Images), not fetched bytes - a live
	// read has no reason to download every image just to count them.
	payload.Images = make([]ChannelImage, len(p.Images.Edges))
	return payload, nil
}

// putStagedUpload performs the multipart POST the Shopify staged-upload
// target expects: the exact parameters Shopify returned, in order, plus
// the file bytes as the final field.
func putStagedUpload(ctx context.Context, uploadURL string, parameters []shopifyStagedTargetParam, img ChannelImage) error {
	var body strings.Builder
	writer := multipart.NewWriter(&body)
	for _, p := range parameters {
		if err := writer.WriteField(p.Name, p.Value); err != nil {
			return err
		}
	}
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", fmt.Sprintf("form-data; name=\"file\"; filename=\"%s\"", img.Filename))
	header.Set("Content-Type", img.MIMEType)
	part, err := writer.CreatePart(header)
	if err != nil {
		return err
	}
	if _, err := part.Write(img.Bytes); err != nil {
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}

	status, respBody, err := doConnectorRequest(ctx, 30*time.Second, http.MethodPost, uploadURL, map[string]string{"Content-Type": writer.FormDataContentType()}, []byte(body.String()), "shopify")
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("staged upload returned HTTP %d: %s", status, string(respBody))
	}
	return nil
}
