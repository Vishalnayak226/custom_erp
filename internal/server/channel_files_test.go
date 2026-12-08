package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"wholeops_erp/db"
	"wholeops_erp/engines"
)

// 402.4: the file routes are classified, changing a channel's file layout is
// for an administrator only, and an unknown channel is refused.
func TestChannelFileRoutes(t *testing.T) {
	db.InitDB(testConnStr())
	for _, k := range []string{"GET /api/v1/marketplace/channels/{channel}/file-profile", "POST /api/v1/marketplace/channels/{channel}/file-profile",
		"POST /api/v1/marketplace/channels/{channel}/file-profile/sample", "POST /api/v1/marketplace/channels/{channel}/order-file",
		"GET /api/v1/marketplace/channels/{channel}/stock-sheet", "GET /api/v1/marketplace/channels/{channel}/dispatch-sheet"} {
		if _, ok := routeCapabilities[k]; !ok {
			t.Fatalf("%s has no route_capabilities entry", k)
		}
	}
	call := func(h http.HandlerFunc, method, body, role string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/x", strings.NewReader(body))
		req.SetPathValue("channel", "T4024-NONE")
		req.Header.Set("Resolved-Tenant-ID", "default")
		req.Header.Set("Resolved-Role", role)
		req.Header.Set("Resolved-Username", "t4024")
		rec := httptest.NewRecorder()
		h(rec, req)
		return rec
	}
	for name, h := range map[string]http.HandlerFunc{"save": handleChannelFileProfileSave, "sample": handleChannelFileSample} {
		if rec := call(h, http.MethodPost, `{}`, engines.RoleCashier); rec.Code != http.StatusForbidden {
			t.Fatalf("a cashier reached %s: %d", name, rec.Code)
		}
	}
	for name, h := range map[string]http.HandlerFunc{"profile": handleChannelFileProfile, "stock": handleChannelStockSheet, "dispatch": handleChannelDispatchSheet} {
		if rec := call(h, http.MethodGet, "", engines.RoleSuperAdmin); rec.Code == http.StatusOK {
			t.Fatalf("%s of an unknown channel succeeded: %s", name, rec.Body.String())
		}
	}
	if rec := call(handleChannelOrderFile, http.MethodPost, "not multipart", engines.RoleSuperAdmin); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("an order file sent without its file: %d %s", rec.Code, rec.Body.String())
	}
}
