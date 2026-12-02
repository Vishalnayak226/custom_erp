package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// 370.14: till and stock writes keep a reserve above both caps, so reports,
// imports and screen reads that fill a client's share never stop a sale.

func TestTillAndStockWritesAreTheOnesThatGetTheReserve(t *testing.T) {
	for _, c := range []struct {
		method, path string
		want         bool
	}{
		{http.MethodPost, "/api/v1/checkout", true},
		{http.MethodPost, "/api/v1/pos/offline-sales", true},
		{http.MethodPost, "/api/v1/inventory/adjustments/ADJ-1/post", true},
		{http.MethodPost, "/api/v1/stock-locations/move", true},
		{http.MethodPost, "/api/v1/transfer/dispatch", true},
		{http.MethodPost, "/api/v1/grn-steps/G-1/post-all", true},
		{http.MethodPost, "/api/v1/returns/R-1/receive", true},
		{http.MethodGet, "/api/v1/pos/sales-history", false},
		{http.MethodPost, "/api/v1/pos/offers/item-lists", false},
		{http.MethodPost, "/api/v1/transfer/allocation", false},
		{http.MethodPost, "/api/v1/import/Item", false},
		{http.MethodGet, "/api/v1/reports/sales", false},
	} {
		if got := isTillOrStockWrite(httptest.NewRequest(c.method, c.path, nil)); got != c.want {
			t.Errorf("%s %s: till write = %v, want %v", c.method, c.path, got, c.want)
		}
	}
}

func TestTillWritesGetInWhenTheClientAndTheServerAreFull(t *testing.T) {
	l := &tenantConcurrencyLimiter{inFlight: map[string]int{}, heavy: map[string]int{}}
	const perTenant, globalCap = 4, 8
	ordinary := func(c string) bool { return l.acquireLaneGlobal(c, false, false, false, perTenant, globalCap) }
	till := func(c string) bool { return l.acquireLaneGlobal(c, false, false, true, perTenant, globalCap) }

	// Screen reads and imports fill the shop's share.
	for i := 0; i < perTenant; i++ {
		if !ordinary("shop") {
			t.Fatalf("ordinary request %d refused under the cap", i+1)
		}
	}
	if ordinary("shop") {
		t.Fatal("an ordinary request went over the client's cap")
	}
	for i := 0; i < tillWriteReserve; i++ {
		if !till("shop") {
			t.Fatalf("till write %d refused while the reserve had room", i+1)
		}
	}
	if till("shop") {
		t.Fatal("a till write went past the reserve")
	}

	// Another client takes the server to its cap: ordinary work stops there,
	// a third client's sale still gets in up to the reserve.
	for l.total < globalCap {
		if !ordinary("other") {
			t.Fatalf("other client refused at %d of %d", l.total, globalCap)
		}
	}
	if ordinary("third") {
		t.Fatal("an ordinary request went over the server-wide cap")
	}
	if !till("third") {
		t.Fatal("a till write was refused at the server-wide cap")
	}
	for l.total < globalCap+tillWriteReserve {
		if !till("third") {
			t.Fatalf("till write refused at %d, below cap plus reserve", l.total)
		}
	}
	if till("fourth") {
		t.Fatal("a till write went past the server-wide reserve")
	}

	// Releasing a slot lets the next sale in.
	l.release("shop", false)
	if !till("fourth") {
		t.Fatal("a till write was refused after a slot came free")
	}
}
