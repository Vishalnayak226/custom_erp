package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"wholeops_erp/db"
	"wholeops_erp/engines"
)

// Ask 363: an item's Design No and Combination ID for any screen (363.1), and
// the item search by every word or by one field or attribute (363.3, 363.4),
// on a small master and on a big one (index-led, designs capped).
func TestItemSearchByAndDescribe(t *testing.T) {
	db.InitDB(testConnStr())
	docs := map[string][2]string{ // id -> doctype, data
		"T363-FAM":    {"ProductFamily", `{"code":"T363-FAM","name":"Ring","design_number":"T363DN-5521","design_attributes":"POLISH:Gold;METAL_TYPE:Brass"}`},
		"T363-C1":     {"Item", `{"code":"T363-C1","name":"Ring Red 7","family":"T363-FAM","parent_product_code":"T363-FAM","barcode":"T363BC-1","variant_option_values":"COLOR:Red;SIZE:7"}`},
		"T363-C2-ID":  {"Item", `{"code":"T363-C2","name":"Ring Blue 8","family":"T363-FAM","parent_product_code":"T363-FAM","barcode":"T363BC-2","variant_option_values":"COLOR:Blue;SIZE:8"}`},
		"T363-LONE":   {"Item", `{"code":"T363-LONE","name":"Chain Red","barcode":"T363BC-3","variant_option_values":"SHADE:Red"}`},
		"T363-OLDATT": {"Item", `{"code":"T363-OLDATT","name":"Bangle Red","color":"Red"}`},
	}
	cleanup := func() {
		for id := range docs {
			_, _ = db.DB.Exec(`DELETE FROM tenant_default.documents WHERE id = $1`, id)
		}
	}
	cleanup()
	defer cleanup()
	for id, d := range docs {
		if _, err := db.DB.Exec(`INSERT INTO tenant_default.documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, 'Active', 'system')`, id, d[0], d[1]); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}
	token := engines.SignToken("admin", "admin", "HR/Admin", "default", "HO", currentCredentialVersion("admin"))
	engines.ResetLiveUserStateCache()
	call := func(path string, h http.HandlerFunc, doctype string) (int, []byte) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		if doctype != "" {
			req.SetPathValue("doctype", doctype)
		}
		rec := httptest.NewRecorder()
		apiMiddleware(h)(rec, req)
		return rec.Code, rec.Body.Bytes()
	}
	list := func(by, q string) string {
		t.Helper()
		code, body := call("/api/v1/doc/Item?q_by="+by+"&q="+strings.ReplaceAll(q, " ", "+")+"&limit=100", handleGenericDoc, "Item")
		if code != http.StatusOK {
			t.Fatalf("q_by=%s q=%q: status %d %s", by, q, code, body)
		}
		var rows []map[string]interface{}
		_ = json.Unmarshal(body, &rows)
		var got []string
		for _, r := range rows {
			if c, _ := r["code"].(string); strings.HasPrefix(c, "T363-") {
				got = append(got, c)
			}
		}
		sort.Strings(got)
		return strings.Join(got, ",")
	}

	cases := []struct {
		by, q, want string
		smallOnly   bool
	}{
		{"all", "T363DN-5521 red 7", "T363-C1", false},              // design no + colour + size
		{"all", "7 RED t363dn-5521", "T363-C1", false},              // any case, any order
		{"all", "t363dn-5521 gold", "T363-C1,T363-C2", false},       // a design attribute reaches its combinations
		{"all", "red T363", "T363-C1,T363-LONE,T363-OLDATT", false}, // every word must match
		{"all", "T363 purple", "", false},                           // a word matching nothing matches no item
		{"design", "T363DN-5521", "T363-C1,T363-C2", false},         // the design's number
		{"design", "Ring", "", false},                               // not its name
		{"combination", "T363-C", "T363-C1,T363-C2", false},         // the code
		{"barcode", "T363BC", "T363-C1,T363-C2,T363-LONE", false},   // the barcode
		{"barcode", "T363DN-5521", "", false},                       // not the design
		{"name", "chain", "T363-LONE", false},                       // the name
		{"attr:COLOR", "red", "T363-C1,T363-OLDATT", false},         // the combination's colour, and an older item's own field
		{"attr:color", "RED", "T363-C1,T363-OLDATT", false},         // any case
		{"attr:SIZE", "8", "T363-C2", false},                        // a value of one character
		{"attr:COLOR", "gold", "", false},                           // gold is a polish, not a colour
		// A design attribute. On a big master it reaches the first ten
		// designs that hold it, so the shared test database decides.
		{"attr:POLISH", "gold", "T363-C1,T363-C2", true},
	}
	orig := masterSearchIsBig
	defer func() { masterSearchIsBig = orig }()
	for _, big := range []bool{false, true} {
		masterSearchIsBig = func(string, string) bool { return big }
		for _, c := range cases {
			if big && c.smallOnly {
				continue
			}
			if got := list(c.by, c.q); got != c.want {
				t.Errorf("big=%v q_by=%s q=%q: got %q, want %q", big, c.by, c.q, got, c.want)
			}
		}
	}
	masterSearchIsBig = orig
	for _, bad := range []string{"bogus", "attr:", "attr:bad%27code"} {
		if code, _ := call("/api/v1/doc/Item?q=T363&q_by="+bad, handleGenericDoc, "Item"); code != http.StatusUnprocessableEntity {
			t.Errorf("q_by=%s: status %d, want 422", bad, code)
		}
	}

	// The till's choices: the fixed fields first.
	code, body := call("/api/v1/items/search-by", handleItemSearchBy, "")
	var choices []struct{ Key, Label string }
	if code != http.StatusOK || json.Unmarshal(body, &choices) != nil || len(choices) < 5 {
		t.Fatalf("search-by: status %d %s", code, body)
	}
	var keys []string
	for _, c := range choices[:5] {
		keys = append(keys, c.Key)
	}
	if strings.Join(keys, ",") != "all,design,combination,barcode,name" {
		t.Errorf("search-by starts %v", keys)
	}

	// 363.1: describe by id or by code; an unknown SKU is left out.
	code, body = call("/api/v1/items/describe?skus=T363-C1,T363-C2-ID,T363-LONE,T363-NOPE", handleDescribeItems, "")
	if code != http.StatusOK {
		t.Fatalf("describe: status %d %s", code, body)
	}
	var got map[string]engines.ItemIdentity
	_ = json.Unmarshal(body, &got)
	want := map[string]engines.ItemIdentity{
		"T363-C1":    {Code: "T363-C1", DesignNo: "T363DN-5521", Barcode: "T363BC-1", Name: "Ring Red 7"},
		"T363-C2-ID": {Code: "T363-C2", DesignNo: "T363DN-5521", Barcode: "T363BC-2", Name: "Ring Blue 8"},
		"T363-LONE":  {Code: "T363-LONE", Barcode: "T363BC-3", Name: "Chain Red"},
	}
	if len(got) != len(want) {
		t.Errorf("describe: got %v, want %v", got, want)
	}
	for k, w := range want {
		g := got[k]
		if g.Code != w.Code || g.DesignNo != w.DesignNo || g.Barcode != w.Barcode || g.Name != w.Name {
			t.Errorf("describe %s: got %+v, want %+v", k, g, w)
		}
	}
	// 375.1: each attribute, labelled - the combination's own and the
	// design's - and nothing for an item with none.
	facts := func(k string) string {
		var out []string
		for _, a := range got[k].Attrs {
			if a.Label == "" {
				t.Errorf("describe %s: attribute %s has no label", k, a.Code)
			}
			out = append(out, strings.ToUpper(a.Code)+"="+a.Value)
		}
		sort.Strings(out)
		return strings.Join(out, ",")
	}
	for k, w := range map[string]string{
		"T363-C1":    "COLOR=Red,METAL_TYPE=Brass,POLISH=Gold,SIZE=7",
		"T363-C2-ID": "COLOR=Blue,METAL_TYPE=Brass,POLISH=Gold,SIZE=8",
		"T363-LONE":  "SHADE=Red",
	} {
		if g := facts(k); g != w {
			t.Errorf("describe %s attributes: got %s, want %s", k, g, w)
		}
	}
	if code, _ := call("/api/v1/items/describe?skus=", handleDescribeItems, ""); code != http.StatusUnprocessableEntity {
		t.Errorf("describe with no skus: status %d, want 422", code)
	}
	many := make([]string, engines.MaxDescribeItems+1)
	for i := range many {
		many[i] = fmt.Sprintf("X%d", i)
	}
	if code, _ := call("/api/v1/items/describe?skus="+strings.Join(many, ","), handleDescribeItems, ""); code != http.StatusUnprocessableEntity {
		t.Errorf("describe with too many skus: status %d, want 422", code)
	}
}
