package engines

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"wholeops_erp/db"
)

// Item 348.3: Ask's optional self-hosted model. fakeAskModel answers
// /v1/chat/completions the way Ollama and llama.cpp's server do; reply sees the
// system prompt and the user message of each call.
func fakeAskModel(t *testing.T, calls *int32, reply func(system, user string) (int, string)) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(calls, 1)
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
			t.Errorf("model called with %s %s", r.Method, r.URL.Path)
		}
		var req struct {
			Model    string `json:"model"`
			Stream   bool   `json:"stream"`
			Messages []struct {
				Role, Content string
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) != 2 {
			t.Errorf("model request: %v, %d messages", err, len(req.Messages))
			return
		}
		if req.Model != "test-model" || req.Stream {
			t.Errorf("model %q stream %v, want test-model and no stream", req.Model, req.Stream)
		}
		code, content := reply(req.Messages[0].Content, req.Messages[1].Content)
		if code != http.StatusOK {
			w.WriteHeader(code)
			return
		}
		json.NewEncoder(w).Encode(map[string]interface{}{
			"choices": []map[string]interface{}{{"message": map[string]string{"role": "assistant", "content": content}}},
		})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func setAskModel(t *testing.T, url string) {
	t.Setenv("ERP_ASK_MODEL_URL", url)
	t.Setenv("ERP_ASK_MODEL", "test-model")
}

func TestAskBrainOffByDefault(t *testing.T) {
	var calls int32
	srv := fakeAskModel(t, &calls, func(string, string) (int, string) { return 200, "Sales this month" })
	ctx := context.Background()
	for _, c := range []struct{ url, model, kill string }{
		{"", "", ""},                      // not set: off
		{srv.URL, "", ""},                 // no model named: off
		{"ftp://" + srv.URL[7:], "m", ""}, // not http(s): off
		{srv.URL, "test-model", "1"},      // the emergency switch: off
	} {
		t.Setenv("ERP_ASK_MODEL_URL", c.url)
		t.Setenv("ERP_ASK_MODEL", c.model)
		t.Setenv("ERP_DISABLE_EXTERNAL_SIDE_EFFECTS", c.kill)
		if got := askBrainQuestion(ctx, "how r we doing"); got != "" {
			t.Errorf("%+v: question reworded to %q while off", c, got)
		}
		if got := askBrainAnswer(ctx, "q", "No sales."); got != "No sales." {
			t.Errorf("%+v: answer changed to %q while off", c, got)
		}
	}
	if calls != 0 {
		t.Errorf("model called %d times while off", calls)
	}
}

func TestAskBrainQuestion(t *testing.T) {
	var calls int32
	var answer string
	code := 200
	srv := fakeAskModel(t, &calls, func(system, user string) (int, string) {
		if !strings.Contains(system, "Top selling items last 30 days") || user != "kya bik raha hai" {
			t.Errorf("prompt: system %q user %q", system, user)
		}
		return code, answer
	})
	setAskModel(t, srv.URL+"/")
	ctx := context.Background()
	today := askDay(2026, time.November, 29)

	// A reasoning model's <think> block and quotes are dropped; the rules
	// then read the rewording.
	answer = "<think>they ask what sells</think>\n\n\"Top selling items last 30 days\"\nextra line"
	read := askBrainQuestion(ctx, "kya bik raha hai")
	if read != "Top selling items last 30 days" {
		t.Fatalf("read as %q", read)
	}
	if p := askParse(read, today, nil); p.topic != "top" {
		t.Errorf("reworded question read as topic %q, want top", p.topic)
	}
	for _, c := range []struct {
		name, reply string
		code        int
	}{
		{"NONE", "NONE.", 200},
		{"empty", "  \n ", 200},
		{"same question", "Kya bik raha hai?", 200},
		{"too long", strings.Repeat("sales ", 80), 200},
		{"server error", "", 500},
	} {
		answer, code = c.reply, c.code
		if got := askBrainQuestion(ctx, "kya bik raha hai"); got != "" {
			t.Errorf("%s: read as %q, want nothing", c.name, got)
		}
	}

	// A model slower than the request gives up with it.
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
		}
	}))
	defer slow.Close()
	setAskModel(t, slow.URL)
	short, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if got := askBrainQuestion(short, "kya bik raha hai"); got != "" || time.Since(start) > 2*time.Second {
		t.Errorf("slow model: %q after %v", got, time.Since(start))
	}
}

func TestAskBrainAnswerKeepsTheNumbers(t *testing.T) {
	const engine = "Sales this month: ₹12,34,567.50 from 42 bills."
	var calls int32
	var answer string
	srv := fakeAskModel(t, &calls, func(system, user string) (int, string) {
		if !strings.Contains(user, engine) {
			t.Errorf("answer prompt lacks the engine's line: %q", user)
		}
		return 200, answer
	})
	setAskModel(t, srv.URL)
	ctx := context.Background()
	for _, c := range []struct {
		reply, want string
	}{
		// Same numbers, other grouping: kept.
		{"You sold ₹1,234,567.50 this month, over 42 bills.", "You sold ₹1,234,567.50 this month, over 42 bills."},
		// A number rounded, dropped or added: the engine's line stays.
		{"You sold about ₹12 lakh this month over 42 bills.", engine},
		{"You sold ₹12,34,567.50 this month.", engine},
		{"You sold ₹12,34,567.50 from 42 bills at 3 stores.", engine},
		{"", engine},
	} {
		answer = c.reply
		if got := askBrainAnswer(ctx, "kitna becha", engine); got != c.want {
			t.Errorf("reply %q: got %q, want %q", c.reply, got, c.want)
		}
	}
}

// End to end on an empty client: a question the rules read never reaches the
// model; one they cannot read is reworded, read and answered from the reports.
func TestAskQuestionWithModel(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID, schema := uniqueLifecycleTenant(t)
	defer dropLifecycleTenant(tenantID, schema)
	if _, err := ProvisionTenantSchema(tenantID, schema, "0.1.0-test"); err != nil {
		t.Fatalf("ProvisionTenantSchema: %v", err)
	}
	var calls int32
	srv := fakeAskModel(t, &calls, func(system, user string) (int, string) {
		if strings.HasPrefix(system, "Reword the ERP's answer") {
			return 200, "So far: " + user[strings.Index(user, "Answer: ")+len("Answer: "):]
		}
		return 200, "Sales this month"
	})
	setAskModel(t, srv.URL)
	ctx := context.Background()

	a, err := AskQuestion(ctx, tenantID, RoleAdmin, "ask-test-user", "Sales this month")
	if err != nil {
		t.Fatal(err)
	}
	if calls != 0 || !strings.HasPrefix(a.Answer, "No sales this month") {
		t.Errorf("rules-read question: %d model calls, answer %q", calls, a.Answer)
	}

	// "kya bik raha hai" was this question until the rules learnt Hindi
	// typed in English letters (462.1); this one they still cannot read.
	a, err = AskQuestion(ctx, tenantID, RoleAdmin, "ask-test-user", "kuch naya batao")
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || a.Topic != "sales" || !strings.HasPrefix(a.Answer, "So far: No sales this month") {
		t.Errorf("reworded question: %d model calls, topic %q, answer %q", calls, a.Topic, a.Answer)
	}
	if len(a.Understood) == 0 || a.Understood[0] != (AskChip{"Read as", "Sales this month"}) {
		t.Errorf("understood %+v, want the Read as tag first", a.Understood)
	}
}
