package engines

import (
	"context"
	"strings"
	"time"
)

// ListingIssue is one problem with a listing: found by the marketplace's
// own check, or by the ERP before sending (Code "ERP"), 402.3.
type ListingIssue struct {
	Severity   string   `json:"severity"` // ERROR, WARNING or INFO
	Code       string   `json:"code"`
	Message    string   `json:"message"`
	Attributes []string `json:"attributes,omitempty"`
}

// ListingCheck is what the marketplace said about a listing it was asked to
// check without listing it: VALID, or INVALID with the issues to fix.
type ListingCheck struct {
	ProductType string         `json:"product_type,omitempty"`
	Status      string         `json:"status"`
	Issues      []ListingIssue `json:"issues"`
}

// ConnectorListingCheck is a connector whose marketplace can check a listing
// without listing it (402.3). The publish preview asks it.
type ConnectorListingCheck interface {
	CheckListing(ctx context.Context, cred map[string]string, payload ChannelProductPayload) (ListingCheck, error)
}

func listingHasErrors(issues []ListingIssue) bool {
	for _, i := range issues {
		if strings.EqualFold(i.Severity, "ERROR") {
			return true
		}
	}
	return false
}

// listingErrorText lists the first few errors, for a failed publish.
func listingErrorText(issues []ListingIssue) string {
	var parts []string
	for _, i := range issues {
		if !strings.EqualFold(i.Severity, "ERROR") {
			continue
		}
		if len(parts) == 5 {
			parts = append(parts, "...")
			break
		}
		parts = append(parts, strings.TrimSpace(strings.TrimPrefix(i.Code+" ", "ERP ")+i.Message))
	}
	return strings.Join(parts, "; ")
}

// CheckChannelListing has the channel's marketplace check the item's
// listing as it would be published now, without listing it (402.3). It
// returns nil and "" for a channel whose connector cannot check listings,
// and nil with the reason when the check could not run.
func CheckChannelListing(tenantID, itemCode, channelCode string) (*ListingCheck, string) {
	platform, err := fetchChannelPlatform(tenantID, channelCode)
	if err != nil {
		return nil, ""
	}
	connector := resolveConnector(platform)
	checker, ok := connector.(ConnectorListingCheck)
	if !ok {
		return nil, ""
	}
	payload, err := buildChannelPayload(tenantID, itemCode, channelCode, false)
	if err != nil {
		return nil, err.Error()
	}
	cred, err := getChannelCredential(tenantID, channelCode)
	if err != nil {
		return nil, err.Error()
	}
	capacity, window := connector.RateLimit()
	if !allowConnectorCall(channelCode, capacity, window) {
		return nil, "the channel's call budget is used up right now - preview again shortly"
	}
	ctx, cancel := context.WithTimeout(WithOutsideCallsTenant(context.Background(), tenantID), 40*time.Second)
	defer cancel()
	check, err := checker.CheckListing(ctx, cred, *payload)
	if err != nil {
		return nil, err.Error()
	}
	return &check, ""
}
