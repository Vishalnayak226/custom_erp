package engines

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 402.3: an Amazon listing is built from its product type's own schema
// (Product Type Definitions API), not as flat text values. The schema says
// which attributes the type has, which parts each attribute has (value,
// unit, language_tag, marketplace_id), whether a part is a number, a
// yes/no or text, and which values Amazon accepts. CheckListing asks Amazon
// to check the listing without listing it (mode=VALIDATION_PREVIEW).
//
// A Channel Field Map target names where a value goes:
//   - "brand"                         -> brand[0].value
//   - "item_weight.unit"              -> item_weight[0].unit
//   - "bullet_point#2"                -> bullet_point[1].value
//   - "item_package_dimensions.length.value" -> a nested part
// language_tag and marketplace_id are filled in wherever the schema has
// them. The title goes to item_name and the description to
// product_description unless a map row sets them; condition_type is
// new_new unless mapped.

const (
	amazonSchemaTTL      = 24 * time.Hour
	amazonSchemaCacheMax = 64
	amazonIndiaMarket    = "A21TJRUUN4KGV"
)

type amazonProductTypeSchema struct {
	productType string
	root        map[string]interface{}
	props       map[string]interface{}
	language    string
}

type amazonSchemaEntry struct {
	schema  *amazonProductTypeSchema
	fetched time.Time
}

var amazonSchemaCache = struct {
	sync.Mutex
	m map[string]amazonSchemaEntry
}{m: map[string]amazonSchemaEntry{}}

// amazonProductType is the payload's product type (the category mapping's
// Amazon Product Type), else the credential's, else Amazon's generic one.
func amazonProductType(c map[string]string, p ChannelProductPayload) string {
	if p.ProductType != "" {
		return strings.ToUpper(strings.TrimSpace(p.ProductType))
	}
	if c["product_type"] != "" {
		return strings.ToUpper(strings.TrimSpace(c["product_type"]))
	}
	return "PRODUCT"
}

// amazonSchemaFor fetches the product type's LISTING schema once a day per
// seller and marketplace; the cache holds at most amazonSchemaCacheMax.
func amazonSchemaFor(ctx context.Context, c map[string]string, token, productType string) (*amazonProductTypeSchema, error) {
	key := strings.Join([]string{amazonBase(c), c["marketplace_id"], c["seller_id"], productType}, "|")
	amazonSchemaCache.Lock()
	if e, ok := amazonSchemaCache.m[key]; ok && time.Since(e.fetched) < amazonSchemaTTL {
		amazonSchemaCache.Unlock()
		return e.schema, nil
	}
	amazonSchemaCache.Unlock()

	endpoint := fmt.Sprintf("%s/definitions/2020-09-01/productTypes/%s?marketplaceIds=%s&sellerId=%s&requirements=LISTING&locale=DEFAULT",
		amazonBase(c), url.PathEscape(productType), url.QueryEscape(c["marketplace_id"]), url.QueryEscape(c["seller_id"]))
	var def struct {
		Schema struct {
			Link struct {
				Resource string `json:"resource"`
			} `json:"link"`
		} `json:"schema"`
	}
	if err := connectorJSONRequest(ctx, "Amazon", http.MethodGet, endpoint, amazonHeaders(token), nil, &def); err != nil {
		return nil, fmt.Errorf("Amazon product type %s: %w", productType, err)
	}
	if def.Schema.Link.Resource == "" {
		return nil, fmt.Errorf("Amazon sent no schema for product type %s", productType)
	}
	// The schema link is a signed download address: it takes no token.
	status, raw, err := doConnectorRequest(ctx, 30*time.Second, http.MethodGet, def.Schema.Link.Resource, nil, nil, "channel:"+normalizeConnectorCode("Amazon"))
	if err != nil {
		return nil, fmt.Errorf("Amazon product type %s schema: %w", productType, err)
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("Amazon product type %s schema: HTTP %d", productType, status)
	}
	var root map[string]interface{}
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, fmt.Errorf("Amazon product type %s schema is not JSON: %w", productType, err)
	}
	props, _ := root["properties"].(map[string]interface{})
	if len(props) == 0 {
		return nil, fmt.Errorf("Amazon product type %s schema lists no attributes", productType)
	}
	s := &amazonProductTypeSchema{productType: productType, root: root, props: props}
	s.language = s.pickLanguage(c["marketplace_id"])

	amazonSchemaCache.Lock()
	if len(amazonSchemaCache.m) >= amazonSchemaCacheMax {
		oldest, oldestAt := "", time.Now()
		for k, e := range amazonSchemaCache.m {
			if e.fetched.Before(oldestAt) {
				oldest, oldestAt = k, e.fetched
			}
		}
		delete(amazonSchemaCache.m, oldest)
	}
	amazonSchemaCache.m[key] = amazonSchemaEntry{schema: s, fetched: time.Now()}
	amazonSchemaCache.Unlock()
	return s, nil
}

// resolve follows a "#/$defs/..." reference (a few levels at most).
func (s *amazonProductTypeSchema) resolve(node interface{}) map[string]interface{} {
	m, _ := node.(map[string]interface{})
	for i := 0; i < 8 && m != nil; i++ {
		ref, _ := m["$ref"].(string)
		if ref == "" {
			return m
		}
		var target interface{} = s.root
		for _, part := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
			tm, _ := target.(map[string]interface{})
			if tm == nil {
				return nil
			}
			target = tm[part]
		}
		m, _ = target.(map[string]interface{})
	}
	return m
}

// enums gathers every enum value (with its display name) on a node and in
// its anyOf/oneOf/allOf branches. strict is false when a branch takes free
// text.
func (s *amazonProductTypeSchema) enums(node map[string]interface{}, depth int) (values []interface{}, names []string, strict bool) {
	if node == nil || depth > 6 {
		return nil, nil, false
	}
	if list, ok := node["enum"].([]interface{}); ok {
		labels, _ := node["enumNames"].([]interface{})
		for i, v := range list {
			values = append(values, v)
			name := ""
			if i < len(labels) {
				name, _ = labels[i].(string)
			}
			names = append(names, name)
		}
		return values, names, true
	}
	strict = true
	found := false
	for _, key := range []string{"anyOf", "oneOf", "allOf"} {
		branches, _ := node[key].([]interface{})
		for _, b := range branches {
			v, n, st := s.enums(s.resolve(b), depth+1)
			if len(v) == 0 {
				if key != "allOf" {
					strict = false
				}
				continue
			}
			found = true
			values = append(values, v...)
			names = append(names, n...)
			if !st {
				strict = false
			}
		}
	}
	if !found {
		return nil, nil, false
	}
	return values, names, strict
}

// pickLanguage is en_IN when the schema allows it, else en_US, else its
// first language; with no list, en_IN on the India marketplace.
func (s *amazonProductTypeSchema) pickLanguage(marketplace string) string {
	defs, _ := s.root["$defs"].(map[string]interface{})
	values, _, _ := s.enums(s.resolve(defs["language_tag"]), 0)
	has := map[string]bool{}
	first := ""
	for _, v := range values {
		if str, ok := v.(string); ok {
			has[str] = true
			if first == "" {
				first = str
			}
		}
	}
	switch {
	case has["en_IN"]:
		return "en_IN"
	case has["en_US"]:
		return "en_US"
	case first != "":
		return first
	case marketplace == amazonIndiaMarket:
		return "en_IN"
	}
	return "en_US"
}

func amazonSchemaType(node map[string]interface{}) string {
	switch t := node["type"].(type) {
	case string:
		return t
	case []interface{}:
		for _, x := range t {
			if str, ok := x.(string); ok && str != "null" {
				return str
			}
		}
	}
	return "string"
}

// typedValue turns the ERP's text into the part's type and, where Amazon
// lists its values, into one of them (matched by value or display name).
func (s *amazonProductTypeSchema) typedValue(node map[string]interface{}, raw string) (interface{}, string) {
	text := strings.TrimSpace(raw)
	values, names, strict := s.enums(node, 0)
	if len(values) > 0 {
		for _, v := range values {
			if fmt.Sprint(v) == text {
				return v, ""
			}
		}
		for i, v := range values {
			if strings.EqualFold(fmt.Sprint(v), text) || (i < len(names) && names[i] != "" && strings.EqualFold(names[i], text)) {
				return v, ""
			}
		}
		if strict {
			shown := make([]string, 0, 5)
			for i, v := range values {
				if i == 5 {
					shown = append(shown, "...")
					break
				}
				shown = append(shown, fmt.Sprint(v))
			}
			return nil, fmt.Sprintf("%q is not one of Amazon's values (%s)", text, strings.Join(shown, ", "))
		}
	}
	switch amazonSchemaType(node) {
	case "number":
		f, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return nil, fmt.Sprintf("%q is not a number", text)
		}
		return f, ""
	case "integer":
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			f, ferr := strconv.ParseFloat(text, 64)
			if ferr != nil || f != float64(int64(f)) {
				return nil, fmt.Sprintf("%q is not a whole number", text)
			}
			n = int64(f)
		}
		return n, ""
	case "boolean":
		switch strings.ToLower(text) {
		case "true", "yes", "y", "1":
			return true, ""
		case "false", "no", "n", "0":
			return false, ""
		}
		return nil, fmt.Sprintf("%q is not yes or no", text)
	}
	return raw, ""
}

// shape builds the listing's attributes from the payload. A target the
// product type does not have is left out with a warning; a value of the
// wrong kind is left out with an error.
func (s *amazonProductTypeSchema) shape(c map[string]string, p ChannelProductPayload) (map[string]interface{}, []ListingIssue) {
	values := map[string]string{}
	for k, v := range p.Attributes {
		values[strings.TrimSpace(k)] = v
	}
	mapped := func(attr string) bool {
		for k := range values {
			if k == attr || strings.HasPrefix(k, attr+".") || strings.HasPrefix(k, attr+"#") {
				return true
			}
		}
		return false
	}
	defaults := [][2]string{{"item_name", p.Title}, {"product_description", p.Description}, {"condition_type", "new_new"}}
	for _, d := range defaults {
		if d[1] != "" && s.props[d[0]] != nil && !mapped(d[0]) {
			values[d[0]] = d[1]
		}
	}

	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var issues []ListingIssue
	entries := map[string]map[int]map[string]interface{}{}
	for _, key := range keys {
		path := strings.Split(key, ".")
		attr, index := path[0], 0
		if at := strings.Index(attr, "#"); at >= 0 {
			n, err := strconv.Atoi(attr[at+1:])
			if err != nil || n < 1 {
				issues = append(issues, ListingIssue{Severity: "ERROR", Code: "ERP", Message: fmt.Sprintf("%s: the number after # must be 1 or more", key), Attributes: []string{key}})
				continue
			}
			attr, index = attr[:at], n-1
		}
		parts := path[1:]
		if len(parts) == 0 {
			parts = []string{"value"}
		}
		prop := s.resolve(s.props[attr])
		if prop == nil {
			issues = append(issues, ListingIssue{Severity: "WARNING", Code: "ERP", Message: fmt.Sprintf("%s is not an attribute of product type %s; left out", attr, s.productType), Attributes: []string{key}})
			continue
		}
		node := s.resolve(prop["items"])
		for _, part := range parts {
			props, _ := node["properties"].(map[string]interface{})
			node = s.resolve(props[part])
			if node == nil {
				break
			}
		}
		if node == nil {
			issues = append(issues, ListingIssue{Severity: "WARNING", Code: "ERP", Message: fmt.Sprintf("%s has no part %s in product type %s; left out", attr, strings.Join(parts, "."), s.productType), Attributes: []string{key}})
			continue
		}
		v, problem := s.typedValue(node, values[key])
		if problem != "" {
			issues = append(issues, ListingIssue{Severity: "ERROR", Code: "ERP", Message: key + ": " + problem, Attributes: []string{key}})
			continue
		}
		if entries[attr] == nil {
			entries[attr] = map[int]map[string]interface{}{}
		}
		if entries[attr][index] == nil {
			entries[attr][index] = map[string]interface{}{}
		}
		at := entries[attr][index]
		for _, part := range parts[:len(parts)-1] {
			next, _ := at[part].(map[string]interface{})
			if next == nil {
				next = map[string]interface{}{}
				at[part] = next
			}
			at = next
		}
		at[parts[len(parts)-1]] = v
	}

	attributes := map[string]interface{}{}
	for attr, byIndex := range entries {
		indexes := make([]int, 0, len(byIndex))
		for i := range byIndex {
			indexes = append(indexes, i)
		}
		sort.Ints(indexes)
		itemProps, _ := s.resolve(s.resolve(s.props[attr])["items"])["properties"].(map[string]interface{})
		list := make([]map[string]interface{}, 0, len(indexes))
		for _, i := range indexes {
			entry := byIndex[i]
			if _, ok := itemProps["language_tag"]; ok && entry["language_tag"] == nil {
				entry["language_tag"] = s.language
			}
			if _, ok := itemProps["marketplace_id"]; ok && entry["marketplace_id"] == nil {
				entry["marketplace_id"] = c["marketplace_id"]
			}
			list = append(list, entry)
		}
		attributes[attr] = list
	}
	return attributes, issues
}

type amazonListingResult struct {
	SKU          string `json:"sku"`
	Status       string `json:"status"`
	SubmissionID string `json:"submissionId"`
	Issues       []struct {
		Code           string   `json:"code"`
		Message        string   `json:"message"`
		Severity       string   `json:"severity"`
		AttributeNames []string `json:"attributeNames"`
	} `json:"issues"`
}

// amazonListing shapes p by its product type and has Amazon take it, or
// with preview only check it. A value of the wrong kind stops a real send
// before anything leaves; a preview still asks Amazon.
func amazonListing(ctx context.Context, c map[string]string, p ChannelProductPayload, preview bool) (ListingCheck, string, error) {
	productType := amazonProductType(c, p)
	check := ListingCheck{ProductType: productType}
	token, err := amazonToken(ctx, c)
	if err != nil {
		return check, "", err
	}
	schema, err := amazonSchemaFor(ctx, c, token, productType)
	if err != nil {
		return check, "", err
	}
	attributes, issues := schema.shape(c, p)
	check.Issues = issues
	if !preview && listingHasErrors(issues) {
		check.Status = "INVALID"
		return check, "", nil
	}
	endpoint := fmt.Sprintf("%s/listings/2021-08-01/items/%s/%s?marketplaceIds=%s", amazonBase(c), url.PathEscape(c["seller_id"]), url.PathEscape(p.ItemCode), url.QueryEscape(c["marketplace_id"]))
	if preview {
		endpoint += "&mode=VALIDATION_PREVIEW&includedData=issues"
	}
	var res amazonListingResult
	body := map[string]interface{}{"productType": productType, "requirements": "LISTING", "attributes": attributes}
	if err := connectorJSONRequest(ctx, "Amazon", http.MethodPut, endpoint, amazonHeaders(token), body, &res); err != nil {
		return check, "", err
	}
	for _, i := range res.Issues {
		check.Issues = append(check.Issues, ListingIssue{Severity: strings.ToUpper(i.Severity), Code: i.Code, Message: i.Message, Attributes: i.AttributeNames})
	}
	check.Status = strings.ToUpper(res.Status)
	if listingHasErrors(check.Issues) {
		check.Status = "INVALID"
	}
	if res.SKU == "" {
		res.SKU = p.ItemCode
	}
	return check, res.SKU, nil
}

// CheckListing asks Amazon to check the listing without listing it (402.3).
func (amazonSPConnector) CheckListing(ctx context.Context, c map[string]string, p ChannelProductPayload) (ListingCheck, error) {
	check, _, err := amazonListing(ctx, c, p, true)
	return check, err
}
