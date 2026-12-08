package engines

// 412.1: CRM sends its customer groups and coupon codes to Shopify. Until
// then Shopify's customers and carts came into CRM and nothing went back.
//   - A segment an admin ticks on the Shopify page goes to Shopify as a
//     customer tag ("erp-" and the segment id) on each member the shop knows,
//     plus a Shopify segment on that tag, named as in the ERP: a Shopify
//     segment is a query, so a list cannot be sent as it is. A member who has
//     left loses the tag; a segment unticked loses its tags and its Shopify
//     segment. A member is found on Shopify by the id an order brought in,
//     else by email, then phone; one the shop does not know is counted, never
//     created there.
//   - With "Send coupon codes" ticked, every ERP coupon (Voucher) for any
//     channel or online becomes a Shopify discount code with the same value,
//     dates, minimum bill and use limit, so one code works in the store and
//     online. A changed coupon goes again; one used up, ended or paused is
//     switched off there. What Shopify cannot hold (a cap on a % off, a limit
//     to stores, cities, brands or categories, more than one use per
//     customer) is not sent, and the coupon says why. A use on Shopify comes
//     back with the order and counts against the ERP code
//     (RedeemCRMVoucherForChannelOrder, 101.11.2).

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"wholeops_erp/db"
)

const (
	shopifyDiscountCreateMutation = `mutation c($d: DiscountCodeBasicInput!) { discountCodeBasicCreate(basicCodeDiscount: $d) { codeDiscountNode { id } userErrors { field message } } }`
	shopifyDiscountUpdateMutation = `mutation u($id: ID!, $d: DiscountCodeBasicInput!) { discountCodeBasicUpdate(id: $id, basicCodeDiscount: $d) { codeDiscountNode { id } userErrors { field message } } }`
	shopifyDiscountOnMutation     = `mutation on($id: ID!) { discountCodeActivate(id: $id) { codeDiscountNode { id } userErrors { field message } } }`
	shopifyDiscountOffMutation    = `mutation off($id: ID!) { discountCodeDeactivate(id: $id) { codeDiscountNode { id } userErrors { field message } } }`
	shopifyCustomerFindQuery      = `query find($q: String!) { customers(first: 1, query: $q) { edges { node { id } } } }`
	shopifyTaggedCustomersQuery   = `query tagged($q: String!, $after: String) { customers(first: 250, query: $q, after: $after) { edges { node { id } } pageInfo { hasNextPage endCursor } } }`
	shopifyTagsRemoveMutation     = `mutation untag($id: ID!, $tags: [String!]!) { tagsRemove(id: $id, tags: $tags) { userErrors { field message } } }`
	shopifySegmentCreateMutation  = `mutation sc($name: String!, $query: String!) { segmentCreate(name: $name, query: $query) { segment { id } userErrors { field message } } }`
	shopifySegmentUpdateMutation  = `mutation su($id: ID!, $name: String, $query: String) { segmentUpdate(id: $id, name: $name, query: $query) { segment { id } userErrors { field message } } }`
	shopifySegmentDeleteMutation  = `mutation sd($id: ID!) { segmentDelete(id: $id) { deletedSegmentId userErrors { field message } } }`
)

// shopifyLookupAgain is how long a customer the shop did not know is left
// before it is looked for again.
const shopifyLookupAgain = 7 * 24 * time.Hour

// shopifyCRMActor names this file's own record changes in the Audit trail
// (406.3): a customer's Shopify id and a coupon's state on Shopify.
const shopifyCRMActor = "system:job:shopify_crm"

// ShopifySegmentLink is one ERP segment as Shopify has it.
type ShopifySegmentLink struct {
	Tag          string `json:"tag"`
	SegmentID    string `json:"segment_id,omitempty"` // the Shopify segment's gid
	Name         string `json:"name"`
	Tagged       int    `json:"tagged"`
	NotOnShopify int    `json:"not_on_shopify"`
	SentAt       string `json:"sent_at,omitempty"`
	Error        string `json:"error,omitempty"`
}

// ShopifySegmentResult is what one send of the segments did.
type ShopifySegmentResult struct {
	Segments     int      `json:"segments"`
	Tagged       int      `json:"tagged"`
	Untagged     int      `json:"untagged"`
	NotOnShopify int      `json:"not_on_shopify"`
	Removed      int      `json:"removed"`
	Errors       []string `json:"errors"`
}

// ShopifyCodeResult is what one send of the coupon codes did.
type ShopifyCodeResult struct {
	Sent    int      `json:"sent"`
	Off     int      `json:"switched_off"`
	NotSent int      `json:"not_sent"`
	Failed  int      `json:"failed"`
	Errors  []string `json:"errors"`
	// Why is each coupon not sent: "CODE: reason", the first 50.
	Why []string `json:"not_sent_why"`
}

// shopifySegmentTag is the customer tag a segment travels as.
func shopifySegmentTag(segmentID string) string {
	return "erp-" + strings.ToLower(strings.TrimSpace(segmentID))
}

// SaveShopifyCRMSettings keeps what CRM sends: the coupon codes (on or off)
// and the segments ticked. A segment must exist and not be archived.
func SaveShopifyCRMSettings(tenantID, channel string, syncCodes bool, segments []string, actor string) error {
	_, s, err := LoadShopifyChannel(tenantID, channel)
	if err != nil {
		return err
	}
	schema, err := crmSchema(tenantID)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	var keep []string
	for _, id := range segments {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		seg, err := crmGetSegment(schema, id, 0)
		if err != nil {
			return err
		}
		if seg.Status == "Archived" {
			return shopifyError(fmt.Sprintf("segment %s is archived", seg.Name))
		}
		keep = append(keep, id)
	}
	sort.Strings(keep)
	s.SyncCodes, s.Segments = syncCodes, keep
	if err := saveShopifySettings(tenantID, channel, s); err != nil {
		return err
	}
	LogAuditEvent(tenantID, actor, "SHOPIFY_CRM_SETTINGS", "SUCCESS", fmt.Sprintf("channel=%s codes=%v segments=%s", channel, syncCodes, strings.Join(keep, ",")))
	return nil
}

// --- segments ------------------------------------------------------------------------

type shopifyCRMMember struct {
	id, email, phone, gid, lookedUp string
}

// shopifySegmentMembers are the segment's customers now, with what finds them
// on Shopify.
func shopifySegmentMembers(schema string, seg *CRMSegment) ([]shopifyCRMMember, error) {
	pred, args, err := crmCompileSegment(schema, &seg.Definition, 1)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(crmFactsCTE(schema, crmLifecycleThresholds(schema), false)+fmt.Sprintf(`
		SELECT id, COALESCE(email, ''), COALESCE(phone, ''), COALESCE(data->>'shopify_customer_id', ''), COALESCE(data->>'shopify_looked_up_at', '')
		FROM cf WHERE %s ORDER BY id`, pred), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []shopifyCRMMember
	for rows.Next() {
		var m shopifyCRMMember
		if err := rows.Scan(&m.id, &m.email, &m.phone, &m.gid, &m.lookedUp); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// shopifyE164 is a customer's phone as Shopify keeps it: the client's
// country code before the national digits.
func shopifyE164(tenantID, phone string) string {
	phone = strings.TrimSpace(phone)
	if phone == "" || strings.HasPrefix(phone, "+") {
		return phone
	}
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, phone)
	if r, ok := phoneRulesByISO2[TenantPhoneCountry(tenantID)]; ok && r.DialCode != "" && digits != "" {
		return "+" + r.DialCode + digits
	}
	return ""
}

// shopifyFindCustomer is the shop's customer with this email, else this
// phone; "" when the shop has neither.
func shopifyFindCustomer(ctx context.Context, cred map[string]string, email, phone string) (string, error) {
	var queries []string
	if e := strings.TrimSpace(email); strings.Contains(e, "@") {
		queries = append(queries, fmt.Sprintf("email:%q", e))
	}
	if phone != "" {
		queries = append(queries, "phone:"+phone)
	}
	for _, q := range queries {
		var out struct {
			Customers struct {
				Edges []struct {
					Node struct {
						ID string `json:"id"`
					} `json:"node"`
				} `json:"edges"`
			} `json:"customers"`
		}
		if err := shopifyGQLWait(ctx, cred, shopifyCustomerFindQuery, map[string]interface{}{"q": q}, &out); err != nil {
			return "", err
		}
		if len(out.Customers.Edges) > 0 {
			return out.Customers.Edges[0].Node.ID, nil
		}
	}
	return "", nil
}

// shopifyTaggedCustomers are the shop's customers carrying tag.
func shopifyTaggedCustomers(ctx context.Context, cred map[string]string, tag string) (map[string]bool, error) {
	out := map[string]bool{}
	var after interface{}
	for page := 0; page < 400; page++ {
		var resp struct {
			Customers struct {
				Edges []struct {
					Node struct {
						ID string `json:"id"`
					} `json:"node"`
				} `json:"edges"`
				PageInfo struct {
					HasNextPage bool   `json:"hasNextPage"`
					EndCursor   string `json:"endCursor"`
				} `json:"pageInfo"`
			} `json:"customers"`
		}
		if err := shopifyGQLWait(ctx, cred, shopifyTaggedCustomersQuery, map[string]interface{}{"q": fmt.Sprintf("tag:'%s'", tag), "after": after}, &resp); err != nil {
			return nil, err
		}
		for _, e := range resp.Customers.Edges {
			out[e.Node.ID] = true
		}
		if !resp.Customers.PageInfo.HasNextPage {
			return out, nil
		}
		after = resp.Customers.PageInfo.EndCursor
	}
	return out, nil
}

func shopifyRemoveTags(ctx context.Context, cred map[string]string, gid string, tags []string) error {
	var out struct {
		Remove struct {
			UserErrors []shopifyUserError `json:"userErrors"`
		} `json:"tagsRemove"`
	}
	if err := shopifyGQLWait(ctx, cred, shopifyTagsRemoveMutation, map[string]interface{}{"id": gid, "tags": tags}, &out); err != nil {
		return err
	}
	return shopifyUserErrors(out.Remove.UserErrors, "the tag")
}

// shopifyPutSegment creates the Shopify segment on tag, or renames it; a
// segment deleted in Shopify is made again.
func shopifyPutSegment(ctx context.Context, cred map[string]string, link *ShopifySegmentLink) error {
	query := fmt.Sprintf("customer_tags CONTAINS '%s'", link.Tag)
	if link.SegmentID != "" {
		var out struct {
			Update struct {
				Segment    *struct{ ID string } `json:"segment"`
				UserErrors []shopifyUserError   `json:"userErrors"`
			} `json:"segmentUpdate"`
		}
		err := shopifyGQLWait(ctx, cred, shopifySegmentUpdateMutation, map[string]interface{}{"id": link.SegmentID, "name": link.Name, "query": query}, &out)
		if err == nil && out.Update.Segment != nil {
			return shopifyUserErrors(out.Update.UserErrors, "the segment")
		}
		if err != nil && !strings.Contains(strings.ToLower(err.Error()), "not exist") && !strings.Contains(strings.ToLower(err.Error()), "not found") {
			return err
		}
	}
	var out struct {
		Create struct {
			Segment *struct {
				ID string `json:"id"`
			} `json:"segment"`
			UserErrors []shopifyUserError `json:"userErrors"`
		} `json:"segmentCreate"`
	}
	if err := shopifyGQLWait(ctx, cred, shopifySegmentCreateMutation, map[string]interface{}{"name": link.Name, "query": query}, &out); err != nil {
		return err
	}
	if err := shopifyUserErrors(out.Create.UserErrors, "the segment"); err != nil {
		return err
	}
	if out.Create.Segment != nil {
		link.SegmentID = out.Create.Segment.ID
	}
	return nil
}

// PushShopifySegments sends every ticked segment and takes away the ones
// unticked since the last send.
func PushShopifySegments(ctx context.Context, tenantID, channel string) (res ShopifySegmentResult, err error) {
	res.Errors = []string{}
	started := time.Now()
	defer func() {
		status := "Success"
		if err != nil || len(res.Errors) > 0 {
			status = "Failed"
		}
		runErr := err
		if runErr == nil && len(res.Errors) > 0 {
			runErr = fmt.Errorf("%s", strings.Join(res.Errors, "; "))
		}
		recordChannelSyncRun(tenantID, channel, "Segments", status, res.Tagged+res.Untagged, len(res.Errors), started, runErr)
	}()
	_, s, err := LoadShopifyChannel(tenantID, channel)
	if err != nil {
		return res, err
	}
	cred, err := shopifyCredFor(tenantID, channel, "segments")
	if err != nil {
		return res, err
	}
	schema, err := crmSchema(tenantID)
	if err != nil {
		return res, err
	}
	if s.SegmentLinks == nil {
		s.SegmentLinks = map[string]ShopifySegmentLink{}
	}
	ticked := map[string]bool{}
	for _, id := range s.Segments {
		ticked[id] = true
		link := s.SegmentLinks[id]
		link.Tag = shopifySegmentTag(id)
		if e := shopifySendSegment(ctx, tenantID, schema, cred, id, &link, &res); e != nil {
			link.Error = e.Error()
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", firstNonEmpty(link.Name, id), e))
		} else {
			link.Error = ""
			res.Segments++
		}
		s.SegmentLinks[id] = link
	}
	for id, link := range s.SegmentLinks {
		if ticked[id] {
			continue
		}
		tagged, e := shopifyTaggedCustomers(ctx, cred, link.Tag)
		for gid := range tagged {
			if e == nil {
				if e = shopifyRemoveTags(ctx, cred, gid, []string{link.Tag}); e == nil {
					res.Untagged++
				}
			}
		}
		if e == nil && link.SegmentID != "" {
			var out struct {
				Delete struct {
					UserErrors []shopifyUserError `json:"userErrors"`
				} `json:"segmentDelete"`
			}
			if e = shopifyGQLWait(ctx, cred, shopifySegmentDeleteMutation, map[string]interface{}{"id": link.SegmentID}, &out); e == nil {
				e = shopifyUserErrors(out.Delete.UserErrors, "the segment's removal")
			}
		}
		if e != nil {
			link.Error = e.Error()
			s.SegmentLinks[id] = link
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", firstNonEmpty(link.Name, id), e))
			continue
		}
		delete(s.SegmentLinks, id)
		res.Removed++
	}
	// The send may have taken minutes: keep any settings saved meanwhile.
	_, now, lerr := LoadShopifyChannel(tenantID, channel)
	if lerr != nil {
		return res, lerr
	}
	now.SegmentLinks = s.SegmentLinks
	now.LastSegments = time.Now().UTC().Format(time.RFC3339)
	return res, saveShopifySettings(tenantID, channel, now)
}

// shopifySendSegment tags the segment's members the shop knows, untags those
// who left, and puts the Shopify segment on the tag.
func shopifySendSegment(ctx context.Context, tenantID, schema string, cred map[string]string, id string, link *ShopifySegmentLink, res *ShopifySegmentResult) error {
	seg, err := crmGetSegment(schema, id, 0)
	if err != nil {
		return err
	}
	if seg.Status == "Archived" {
		return fmt.Errorf("the segment is archived; untick it")
	}
	link.Name = seg.Name
	members, err := shopifySegmentMembers(schema, seg)
	if err != nil {
		return err
	}
	want := map[string]bool{}
	notThere := 0
	for _, m := range members {
		if m.gid == "" {
			if at, perr := time.Parse(time.RFC3339, m.lookedUp); perr == nil && time.Since(at) < shopifyLookupAgain {
				notThere++
				continue
			}
			gid, ferr := shopifyFindCustomer(ctx, cred, m.email, shopifyE164(tenantID, m.phone))
			if ferr != nil {
				return ferr
			}
			if gid == "" {
				_ = mergeDocData(schema, "Customer", m.id, map[string]interface{}{"shopify_looked_up_at": time.Now().UTC().Format(time.RFC3339)})
				notThere++
				continue
			}
			m.gid = gid
			_ = mergeDocData(schema, "Customer", m.id, map[string]interface{}{"shopify_customer_id": gid})
		}
		want[m.gid] = true
	}
	have, err := shopifyTaggedCustomers(ctx, cred, link.Tag)
	if err != nil {
		return err
	}
	for gid := range want {
		if have[gid] {
			continue
		}
		if err := shopifyAddTags(ctx, cred, gid, []string{link.Tag}); err != nil {
			return err
		}
		res.Tagged++
	}
	for gid := range have {
		if want[gid] {
			continue
		}
		if err := shopifyRemoveTags(ctx, cred, gid, []string{link.Tag}); err != nil {
			return err
		}
		res.Untagged++
	}
	if err := shopifyPutSegment(ctx, cred, link); err != nil {
		return err
	}
	link.Tagged, link.NotOnShopify = len(want), notThere
	link.SentAt = time.Now().UTC().Format(time.RFC3339)
	res.NotOnShopify += notThere
	return nil
}

// rememberShopifyCustomer keeps the Shopify customer an order came from on
// the ERP customer, so a segment finds them without a search.
func rememberShopifyCustomer(schema, customerID, shopifyCustomer string) {
	if customerID == "" || strings.TrimSpace(shopifyCustomer) == "" {
		return
	}
	gid := shopifyCustomer
	if !strings.HasPrefix(gid, "gid://") {
		gid = "gid://shopify/Customer/" + gid
	}
	_, _ = execAsActor(shopifyCRMActor, fmt.Sprintf(`UPDATE %s.documents SET data = jsonb_set(data, '{shopify_customer_id}', to_jsonb($2::text))
		WHERE doctype = 'Customer' AND id = $1 AND COALESCE(data->>'shopify_customer_id', '') <> $2`, schema), customerID, gid)
}

// --- coupon codes ---------------------------------------------------------------------

// shopifyCodeState is what one channel has of a coupon, kept on the coupon.
type shopifyCodeState struct {
	ID     string `json:"id,omitempty"` // the discount's gid
	Active bool   `json:"active"`
	Seen   string `json:"seen"` // the coupon's updated_at that was sent
	Error  string `json:"error,omitempty"`
	At     string `json:"at"`
}

// shopifyCodeCannotHold says why Shopify cannot hold a coupon as the ERP has
// it, or "" when it can.
func shopifyCodeCannotHold(v Voucher) string {
	switch {
	case v.DiscountType != "Percentage" && v.DiscountType != "Flat":
		return "its discount type is not a % or an amount"
	case v.DiscountType == "Percentage" && v.MaxDiscount > 0:
		return "Shopify cannot cap a % off"
	case strings.TrimSpace(v.Stores) != "" || strings.TrimSpace(v.Cities) != "":
		return "it is limited to stores or cities"
	case strings.TrimSpace(v.Brands) != "" || strings.TrimSpace(v.Categories) != "":
		return "it is limited to brands or categories"
	case v.UsesPerCustomer > 1:
		return "Shopify allows one use per customer, or no limit"
	}
	return ""
}

// shopifyCodeUsable is a coupon that may still be used: active, not past its
// end date, uses left. One that starts later is sent with its start date.
func shopifyCodeUsable(v Voucher) bool {
	return v.Status == "Active" && (v.ExpiryDate == "" || v.ExpiryDate >= BusinessToday()) && (v.MaxUses <= 0 || v.UsedCount < v.MaxUses)
}

// shopifyDiscountInput is the coupon as a Shopify basic discount code.
func shopifyDiscountInput(v Voucher, customerGID string) map[string]interface{} {
	zone := BusinessLocation()
	starts := time.Now().In(zone)
	if d, err := time.ParseInLocation("2006-01-02", v.ValidFrom, zone); err == nil {
		starts = d
	}
	var ends interface{}
	if d, err := time.ParseInLocation("2006-01-02", v.ExpiryDate, zone); err == nil {
		ends = d.Add(24*time.Hour - time.Second).Format(time.RFC3339)
	}
	value := map[string]interface{}{"percentage": float64(v.DiscountValue) / 100}
	if v.DiscountType == "Flat" {
		value = map[string]interface{}{"discountAmount": map[string]interface{}{"amount": shopifyMoneyString(float64(v.DiscountValue)), "appliesOnEachItem": false}}
	}
	who := map[string]interface{}{"all": true}
	if customerGID != "" {
		who = map[string]interface{}{"customers": map[string]interface{}{"add": []string{customerGID}}}
	}
	var limit interface{}
	if v.MaxUses > 0 {
		limit = v.MaxUses
	}
	in := map[string]interface{}{
		"title": "ERP coupon " + v.Code, "code": v.Code, "startsAt": starts.Format(time.RFC3339), "endsAt": ends,
		"customerSelection": who, "customerGets": map[string]interface{}{"value": value, "items": map[string]interface{}{"all": true}},
		"usageLimit": limit, "appliesOncePerCustomer": v.UsesPerCustomer == 1,
		"combinesWith": map[string]interface{}{"orderDiscounts": false, "productDiscounts": !v.NotWithOffers, "shippingDiscounts": !v.NotWithOffers},
	}
	if v.MinBill > 0 {
		in["minimumRequirement"] = map[string]interface{}{"subtotal": map[string]interface{}{"greaterThanOrEqualToSubtotal": shopifyMoneyString(v.MinBill)}}
	} else {
		in["minimumRequirement"] = nil
	}
	return in
}

// shopifyDiscountCall runs one discount mutation and returns the discount's id.
func shopifyDiscountCall(ctx context.Context, cred map[string]string, mutation, field string, vars map[string]interface{}) (string, error) {
	var out map[string]struct {
		Node *struct {
			ID string `json:"id"`
		} `json:"codeDiscountNode"`
		UserErrors []shopifyUserError `json:"userErrors"`
	}
	if err := shopifyGQLWait(ctx, cred, mutation, vars, &out); err != nil {
		return "", err
	}
	r := out[field]
	if err := shopifyUserErrors(r.UserErrors, "the discount code"); err != nil {
		return "", err
	}
	if r.Node == nil {
		return "", nil
	}
	return r.Node.ID, nil
}

// PushShopifyCodes sends the coupons changed since their last send (all with
// all) and switches off the ones no longer usable.
func PushShopifyCodes(ctx context.Context, tenantID, channel string, all bool) (res ShopifyCodeResult, err error) {
	res.Errors, res.Why = []string{}, []string{}
	started := time.Now()
	defer func() {
		status := "Success"
		if err != nil || res.Failed > 0 {
			status = "Failed"
		}
		runErr := err
		if runErr == nil && len(res.Errors) > 0 {
			runErr = fmt.Errorf("%s", strings.Join(res.Errors, "; "))
		}
		recordChannelSyncRun(tenantID, channel, "Coupon Codes", status, res.Sent+res.Off, res.Failed, started, runErr)
	}()
	cred, err := shopifyCredFor(tenantID, channel, "codes")
	if err != nil {
		return res, err
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return res, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT v.id, v.data, to_char(v.updated_at, 'YYYY-MM-DD"T"HH24:MI:SS.US'), COALESCE(c.data->>'shopify_customer_id', '')
		FROM %[1]s.documents v
		LEFT JOIN %[1]s.documents c ON c.doctype = 'Customer' AND c.id = v.data->>'customer_id' AND c.deleted_at IS NULL
		WHERE v.doctype = 'Voucher' AND v.deleted_at IS NULL AND LOWER(COALESCE(v.data->>'channel', '')) IN ('', 'any', 'online')
		ORDER BY v.id`, schema))
	if err != nil {
		return res, err
	}
	type coupon struct {
		id, seen, customerGID string
		data                  map[string]interface{}
	}
	var coupons []coupon
	for rows.Next() {
		var c coupon
		var raw []byte
		if err := rows.Scan(&c.id, &raw, &c.seen, &c.customerGID); err != nil {
			rows.Close()
			return res, err
		}
		if json.Unmarshal(raw, &c.data) == nil {
			coupons = append(coupons, c)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return res, err
	}
	for _, c := range coupons {
		var st shopifyCodeState
		if states, ok := c.data["shopify_codes"].(map[string]interface{}); ok {
			if raw, err := json.Marshal(states[channel]); err == nil {
				_ = json.Unmarshal(raw, &st)
			}
		}
		if !all && st.Seen == c.seen {
			continue
		}
		v := voucherFromData(c.data)
		why := shopifyCodeCannotHold(v)
		if why == "" && v.CustomerID != "" && c.customerGID == "" {
			why = "its customer is not on Shopify yet"
		}
		usable := shopifyCodeUsable(v)
		var callErr error
		switch {
		case why != "" || !usable:
			if st.ID != "" && st.Active {
				if _, callErr = shopifyDiscountCall(ctx, cred, shopifyDiscountOffMutation, "discountCodeDeactivate", map[string]interface{}{"id": st.ID}); callErr == nil {
					st.Active = false
					res.Off++
				}
			}
			if why != "" {
				res.NotSent++
				if len(res.Why) < 50 {
					res.Why = append(res.Why, v.Code+": "+why)
				}
			}
		case st.ID == "":
			var id string
			if id, callErr = shopifyDiscountCall(ctx, cred, shopifyDiscountCreateMutation, "discountCodeBasicCreate", map[string]interface{}{"d": shopifyDiscountInput(v, c.customerGID)}); callErr == nil {
				st.ID, st.Active = id, true
				res.Sent++
			}
		default:
			if _, callErr = shopifyDiscountCall(ctx, cred, shopifyDiscountUpdateMutation, "discountCodeBasicUpdate", map[string]interface{}{"id": st.ID, "d": shopifyDiscountInput(v, c.customerGID)}); callErr == nil && !st.Active {
				_, callErr = shopifyDiscountCall(ctx, cred, shopifyDiscountOnMutation, "discountCodeActivate", map[string]interface{}{"id": st.ID})
			}
			if callErr == nil {
				st.Active = true
				res.Sent++
			}
		}
		st.Error = why
		if callErr != nil {
			res.Failed++
			st.Error = callErr.Error()
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", v.Code, callErr))
		} else {
			st.Seen = c.seen
		}
		st.At = time.Now().UTC().Format(time.RFC3339)
		if err := saveShopifyCodeState(schema, c.id, channel, st); err != nil {
			return res, err
		}
	}
	return res, nil
}

// saveShopifyCodeState keeps a channel's state on the coupon without moving
// its updated_at, so the send itself is not a change to send again.
func saveShopifyCodeState(schema, voucherID, channel string, st shopifyCodeState) error {
	raw, _ := json.Marshal(st)
	_, err := execAsActor(shopifyCRMActor, fmt.Sprintf(`UPDATE %s.documents
		SET data = jsonb_set(data, '{shopify_codes}', COALESCE(data->'shopify_codes', '{}'::jsonb) || jsonb_build_object($2::text, $3::jsonb))
		WHERE doctype = 'Voucher' AND id = $1`, schema), voucherID, channel, string(raw))
	return err
}
