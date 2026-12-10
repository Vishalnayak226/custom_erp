package engines

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"wholeops_erp/db"
)

// 496.12: Ask falls back to the client's own AI key - off by default, only
// for a question the rules cannot read, and only a report on the asker's own
// list, run with the asker's rights.
func TestAskFallsBackToTheClientsAIKey(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID, schema := uniqueLifecycleTenant(t)
	defer dropLifecycleTenant(tenantID, schema)
	if _, err := ProvisionTenantSchema(tenantID, schema, "0.1.0-test"); err != nil {
		t.Fatalf("ProvisionTenantSchema: %v", err)
	}
	// The client's OpenRouter key, as PIM › AI Photos keeps it.
	aiPhotoCache.Store(tenantID, aiPhotoCacheEntry{settings: &AIPhotoSettings{APIKey: "sk-or-test"}, at: time.Now()})
	defer aiPhotoCache.Delete(tenantID)

	var mu sync.Mutex
	var calls int
	var sent struct {
		Model    string              `json:"model"`
		Messages []map[string]string `json:"messages"`
	}
	var auth string
	reply := `{"report":"current-stock","params":{"bogus":"1"}}`
	status := http.StatusOK
	portal := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		auth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &sent)
		if r.URL.Path != "/chat/completions" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"choices": []map[string]interface{}{{"message": map[string]string{"content": "```json\n" + reply + "\n```"}}},
		})
	})
	srv := httptest.NewServer(portal)
	defer srv.Close()
	wasBase, wasHTTP := openRouterBase, aiPhotoHTTP
	defer func() { openRouterBase, aiPhotoHTTP = wasBase, wasHTTP }()
	openRouterBase, aiPhotoHTTP = srv.URL, srv.Client()

	ctx := context.Background()
	const unread = "florp wibble zzqx"
	ask := func(q string) *AskAnswer {
		t.Helper()
		a, err := AskQuestion(ctx, tenantID, RoleAdmin, "ask-ai-user", q)
		if err != nil {
			t.Fatalf("%q: %v", q, err)
		}
		return a
	}
	callCount := func() int {
		mu.Lock()
		defer mu.Unlock()
		return calls
	}

	// Off by default: nothing is sent.
	if a := ask(unread); a.Topic != "search" || callCount() != 0 {
		t.Fatalf("switch off: topic %q, %d portal calls, want search and none", a.Topic, callCount())
	}
	if err := SetSetting(tenantID, SettingAskAI, "true", "test"); err != nil {
		t.Fatal(err)
	}

	// A question the rules read never reaches the portal.
	if a := ask("How much stock do we have?"); a.Topic != "stock" || callCount() != 0 {
		t.Errorf("readable question: topic %q, %d portal calls", a.Topic, callCount())
	}

	// Unread: the AI picks a report; a filter the report does not have is dropped.
	a := ask(unread)
	if a.Topic != "ai_report" || a.Source == nil || a.Source.ReportID != "current-stock" {
		t.Fatalf("AI pick: topic %q source %+v answer %q", a.Topic, a.Source, a.Answer)
	}
	if _, ok := a.Source.Params["bogus"]; ok {
		t.Errorf("a filter the report does not have was kept: %+v", a.Source.Params)
	}
	if a.Answer != "Nothing in Current Stock for that." {
		t.Errorf("empty client answer: %q", a.Answer)
	}
	picked := false
	for _, c := range a.Understood {
		if c.Label == "Picked by AI" && c.Value == "Current Stock" {
			picked = true
		}
	}
	if !picked {
		t.Errorf("no Picked by AI chip: %+v", a.Understood)
	}
	mu.Lock()
	if auth != "Bearer sk-or-test" || sent.Model != askAIDefaultModel || len(sent.Messages) != 2 ||
		sent.Messages[1]["content"] != unread || !strings.Contains(sent.Messages[0]["content"], "\ncurrent-stock | Current Stock |") {
		t.Errorf("portal request: auth %q model %q messages %d", auth, sent.Model, len(sent.Messages))
	}
	mu.Unlock()

	// A report that is not on the asker's list, a refusal, or the emergency
	// switch: Ask answers as it does without AI.
	reply = `{"report":"no-such-report"}`
	if a := ask(unread); a.Topic != "search" {
		t.Errorf("unknown report: topic %q", a.Topic)
	}
	reply, status = `{"report":"current-stock"}`, http.StatusPaymentRequired
	if a := ask(unread); a.Topic != "search" {
		t.Errorf("portal refusal: topic %q", a.Topic)
	}
	status = http.StatusOK
	t.Setenv("ERP_DISABLE_EXTERNAL_SIDE_EFFECTS", "1")
	before := callCount()
	if a := ask(unread); a.Topic != "search" || callCount() != before {
		t.Errorf("emergency switch: topic %q, portal called %d more", a.Topic, callCount()-before)
	}
}

func TestAskAICheckPickKeepsOnlyValidFilters(t *testing.T) {
	def := ReportDefinition{ID: "r1", Label: "R one", Params: []ReportParam{
		{Key: "from", Type: "date"}, {Key: "to", Type: "date"},
		{Key: "status", Type: "select", Options: ",Open,Closed"},
		{Key: "store", Type: "text"}, {Key: "note", Type: "text"},
	}}
	byID := map[string]ReportDefinition{"r1": def}
	pick := askAICheckPick(`<think>hmm</think> Sure: {"report":"r1","params":{"from":"2026-12-01","to":"1 Dec","status":"open","store":"JAY","note":"a\u0007b","x":"y"}}`, byID)
	if pick == nil {
		t.Fatal("no pick")
	}
	want := map[string]string{"from": "2026-12-01", "status": "Open", "store": "JAY"}
	if len(pick.params) != len(want) {
		t.Errorf("params %+v, want %+v", pick.params, want)
	}
	for k, v := range want {
		if pick.params[k] != v {
			t.Errorf("%s = %q, want %q", k, pick.params[k], v)
		}
	}
	for _, bad := range []string{`{"report":""}`, `not json`, `{"report":"r2"}`} {
		if askAICheckPick(bad, byID) != nil {
			t.Errorf("%s: picked", bad)
		}
	}
}
