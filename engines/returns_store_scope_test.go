package engines

import (
	"testing"

	"wholeops_erp/db"
)

// Item 370.21: a return or refund is decided only at one of the user's stores.
func TestReturnStoreDecision(t *testing.T) {
	limited := LiveUserState{Role: "Store Manager", LocationCode: "HO", Access: combineStoreAccess("Store Manager", "HO", StoreAccessSelected, []string{"JAY"}, StoreAccessHome, nil)}
	allStores := LiveUserState{Role: "Store Manager", LocationCode: "HO", Access: combineStoreAccess("Store Manager", "HO", StoreAccessAll, nil, StoreAccessHome, nil)}
	admin := LiveUserState{Role: "Super Admin", LocationCode: "HO", Access: combineStoreAccess("Super Admin", "HO", StoreAccessHome, nil, StoreAccessHome, nil)}
	for _, tc := range []struct {
		name    string
		live    LiveUserState
		stores  []string
		refused bool
	}{
		{"another store's return", limited, []string{"KOR", ""}, true},
		{"a selected store", limited, []string{"JAY", ""}, false},
		{"the home store", limited, []string{"HO", ""}, false},
		{"no store named", limited, []string{"", ""}, false},
		{"booked elsewhere, taken here (77.8)", limited, []string{"KOR", "HO"}, false},
		{"booked here, taken elsewhere (77.8)", limited, []string{"JAY", "KOR"}, false},
		{"booked and taken elsewhere", limited, []string{"KOR", "DEL"}, true},
		{"all stores user", allStores, []string{"KOR", ""}, false},
		{"admin", admin, []string{"KOR", ""}, false},
	} {
		err := returnStoreDecision(tc.live, tc.stores, "approve a return at")
		if (err != nil) != tc.refused {
			t.Errorf("%s: err = %v, refused want %v", tc.name, err, tc.refused)
		}
		if ve, ok := err.(*ValidationError); err != nil && (!ok || ve.Code != "STORE-0850") {
			t.Errorf("%s: want STORE-0850, got %v", tc.name, err)
		}
	}
}

// The 370.3 walk's case end to end: a Store Manager at HO is refused another
// store's return and its refund, and passes at their own store. A return or
// refund that is not there, and an internal run with no user, pass to the
// step itself.
func TestReturnAndRefundStoreAccess(t *testing.T) {
	db.InitDB(testConnStr())
	sfx := NewDocID("S370")
	userID, otherRet, ownRet, refundID, takenRet := "u-"+sfx, "RR-O-"+sfx, "RR-H-"+sfx, "RF-"+sfx, "RR-T-"+sfx
	if _, err := db.DB.Exec(`INSERT INTO tenant_default.users (id, username, password_hash, email, role, status, location_code) VALUES ($1, $1, 'x', $2, 'Store Manager', 'Active', 'HO')`, userID, userID+"@erp.invalid"); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	for _, d := range []struct{ id, doctype, data string }{
		{otherRet, "ReturnRequest", `{"return_location":"S370-ELSEWHERE","status":"Requested"}`},
		{ownRet, "ReturnRequest", `{"return_location":"HO","status":"Requested"}`},
		{refundID, "RefundRequest", `{"return_request_id":"` + otherRet + `","status":"Pending"}`},
		{takenRet, "ReturnRequest", `{"return_location":"S370-ELSEWHERE","collected_at":"HO","status":"Requested"}`},
	} {
		if _, err := db.DB.Exec(`INSERT INTO tenant_default.documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, 'Requested', 'system')`, d.id, d.doctype, d.data); err != nil {
			t.Fatalf("seed %s: %v", d.id, err)
		}
	}
	t.Cleanup(func() {
		db.DB.Exec(`DELETE FROM tenant_default.documents WHERE id IN ($1, $2, $3, $4)`, otherRet, ownRet, refundID, takenRet)
		db.DB.Exec(`DELETE FROM tenant_default.users WHERE id = $1`, userID)
	})
	refused := func(name string, err error) {
		t.Helper()
		if ve, ok := err.(*ValidationError); !ok || ve.Code != "STORE-0850" {
			t.Errorf("%s: %v, want STORE-0850", name, err)
		}
	}
	refused("approve another store's return", CheckReturnStoreAccess("default", userID, otherRet, "approve"))
	refused("process another store's refund", CheckRefundStoreAccess("default", userID, refundID, "process"))
	for name, err := range map[string]error{
		"approve own store's return":  CheckReturnStoreAccess("default", userID, ownRet, "approve"),
		"receive a return taken here": CheckReturnStoreAccess("default", userID, takenRet, "receive"),
		"a return that is not there":  CheckReturnStoreAccess("default", userID, "RR-NONE-"+sfx, "approve"),
		"a refund that is not there":  CheckRefundStoreAccess("default", userID, "RF-NONE-"+sfx, "process"),
		"an internal run":             CheckReturnStoreAccess("default", "", otherRet, "approve"),
		"a system actor":              CheckRefundStoreAccess("default", "synthetic-"+sfx, refundID, "approve"),
	} {
		if err != nil {
			t.Errorf("%s must pass: %v", name, err)
		}
	}
}
