package engines

// Ask 495.21 (roadmap 482.2): a shipping package is billed once when Invoice is
// pressed twice at once. Before the fix each call checked oms_bill_id without
// a lock, so each made its own OMS bill and took its own bill number.

import (
	"sync"
	"testing"
	"wholeops_erp/db"
)

func TestOMSBillMadeOnceWhenInvoiceClicksRace(t *testing.T) {
	schema := spFixture(t)
	pkgID, err := CreateShippingPackageFromTask("default", spTask, "tester")
	if err != nil {
		t.Fatal(err)
	}
	const n = 4
	start := make(chan struct{})
	var wg sync.WaitGroup
	ids := make([]string, n)
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			ids[i], _, errs[i] = GenerateOMSBillForPackage("default", pkgID, "tester", PackInvoiceOptions{})
		}(i)
	}
	close(start)
	wg.Wait()
	for i := range errs {
		if errs[i] != nil {
			t.Fatalf("invoice %d: %v", i+1, errs[i])
		}
		if ids[i] != ids[0] {
			t.Fatalf("concurrent invoices returned bills %s and %s, want one", ids[0], ids[i])
		}
	}
	var bills int
	_ = db.DB.QueryRow(`SELECT COUNT(*) FROM `+schema+`.documents WHERE doctype = 'OMSBill' AND data->>'shipping_package_id' = $1`, pkgID).Scan(&bills)
	if bills != 1 {
		t.Fatalf("%d OMS bills for one package after %d concurrent invoices, want 1", bills, n)
	}
	var onPackage string
	_ = db.DB.QueryRow(`SELECT COALESCE(data->>'oms_bill_id', '') FROM `+schema+`.documents WHERE doctype = 'ShippingPackage' AND id = $1`, pkgID).Scan(&onPackage)
	if onPackage != ids[0] {
		t.Fatalf("package points at bill %q, want %q", onPackage, ids[0])
	}
	// A later click returns the same bill.
	again, _, err := GenerateOMSBillForPackage("default", pkgID, "tester", PackInvoiceOptions{})
	if err != nil || again != ids[0] {
		t.Fatalf("a later invoice: %q, %v; want %q", again, err, ids[0])
	}
}
