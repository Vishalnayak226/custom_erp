package engines

import (
	"testing"

	"wholeops_erp/db"
)

// Item 193.3: a store-limited user moves stock only at their own stores.
func TestTransferStoreDecision(t *testing.T) {
	limited := LiveUserState{Role: "Store Manager", LocationCode: "HO", Access: combineStoreAccess("Store Manager", "HO", StoreAccessSelected, []string{"JAY"}, StoreAccessHome, nil)}
	allStores := LiveUserState{Role: "Store Manager", LocationCode: "HO", Access: combineStoreAccess("Store Manager", "HO", StoreAccessAll, nil, StoreAccessHome, nil)}
	admin := LiveUserState{Role: "Super Admin", LocationCode: "HO", Access: combineStoreAccess("Super Admin", "HO", StoreAccessHome, nil, StoreAccessHome, nil)}
	for _, tc := range []struct {
		name     string
		live     LiveUserState
		step     transferStep
		from, to string
		refused  bool
	}{
		{"create between two other stores", limited, transferStepCreate, "GUIDE-TS", "GUIDE-TS2", true},
		{"create from own store", limited, transferStepCreate, "JAY", "KOR", false},
		{"create to home store", limited, transferStepCreate, "KOR", "HO", false},
		{"create with nothing named", limited, transferStepCreate, "", "", false},
		{"dispatch from a store not theirs", limited, transferStepDispatch, "KOR", "JAY", true},
		{"dispatch from own store", limited, transferStepDispatch, "JAY", "KOR", false},
		{"receive at a store not theirs", limited, transferStepReceive, "JAY", "KOR", true},
		{"receive at own store", limited, transferStepReceive, "KOR", "JAY", false},
		{"all stores user", allStores, transferStepDispatch, "X", "Y", false},
		{"admin", admin, transferStepReceive, "X", "Y", false},
	} {
		err := transferStoreDecision(tc.live, tc.step, tc.from, tc.to)
		if (err != nil) != tc.refused {
			t.Errorf("%s: err = %v, refused want %v", tc.name, err, tc.refused)
		}
		if ve, ok := err.(*ValidationError); err != nil && (!ok || ve.Code != "STORE-0855") {
			t.Errorf("%s: want STORE-0855, got %v", tc.name, err)
		}
	}
}

// Ask 336.1: packing a transfer is the source store's work, as dispatch is.
// A Store Manager at HO packing a transfer out of another store is refused
// and the transfer stays Approved.
func TestTransferPackNeedsTheSourceStore(t *testing.T) {
	db.InitDB(testConnStr())
	sfx := NewDocID("S336")
	userID, toID := "u-"+sfx, "TO-"+sfx
	if _, err := db.DB.Exec(`INSERT INTO tenant_default.users (id, username, password_hash, email, role, status, location_code) VALUES ($1, $1, 'x', $2, 'Store Manager', 'Active', 'HO')`, userID, userID+"@erp.invalid"); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if _, err := db.DB.Exec(`INSERT INTO tenant_default.documents (id, doctype, data, status, created_by) VALUES ($1, 'TransferOrder', $2, 'Approved', 'system')`,
		toID, `{"from_warehouse":"S336-ELSEWHERE","to_warehouse":"HO","status":"Approved"}`); err != nil {
		t.Fatalf("seed transfer: %v", err)
	}
	t.Cleanup(func() {
		db.DB.Exec(`DELETE FROM tenant_default.documents WHERE id = $1`, toID)
		db.DB.Exec(`DELETE FROM tenant_default.users WHERE id = $1`, userID)
	})
	boxes := []map[string]interface{}{{"box_id": "B1", "items": []interface{}{map[string]interface{}{"sku": "X", "qty": 1}}}}
	err := PackTransferOrder("default", toID, userID, boxes)
	if ve, ok := err.(*ValidationError); !ok || ve.Code != "STORE-0855" {
		t.Fatalf("packing another store's transfer: %v, want STORE-0855", err)
	}
	var status string
	db.DB.QueryRow(`SELECT status FROM tenant_default.documents WHERE id = $1`, toID).Scan(&status)
	if status != "Approved" {
		t.Fatalf("the refused transfer is now %q, want Approved", status)
	}
}

func TestTransferStoreInternalRunPasses(t *testing.T) {
	for _, step := range []string{"create", "dispatch", "receive"} {
		if err := CheckTransferStoreAccess("default", "", step, "A", "B"); err != nil {
			t.Errorf("%s with no user must pass: %v", step, err)
		}
	}
}
