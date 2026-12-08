package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"testing"

	"wholeops_erp/db"
	"wholeops_erp/engines"
	"wholeops_erp/internal/pdftext"
)

// 341.3: every call the docs list works as the docs say. A key holding every
// module the plan allows calls each documented operation with the docs' own
// example. No call may answer 5xx; a refusal must be one the operation lists
// (an x-errors code, or a status in its responses); a success must carry the
// fields its schema requires. The PDFs (341.1) are made for all modules and
// each module, and never carry the key.

type contractKey struct {
	f      *apiAccessFixture
	key    string
	credID string
	seq    int
	suffix string
}

func newContractKey(t *testing.T) (*contractKey, []engines.APIAccessModule) {
	t.Helper()
	f := newAPIAccessFixture(t)
	rec := f.do(http.MethodGet, "/api/v1/api-access/modules", f.adminToken, nil, nil)
	var mods []engines.APIAccessModule
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &mods) != nil {
		t.Fatalf("modules: %d %s", rec.Code, rec.Body.String())
	}
	levels := map[string]string{}
	var held []engines.APIAccessModule
	for _, m := range mods {
		if !m.InPlan || !m.CanView {
			continue
		}
		levels[m.Key] = "read"
		if m.CanChange {
			levels[m.Key] = "write"
		}
		held = append(held, m)
	}
	if len(held) == 0 {
		t.Skip("no module in plan to document")
	}
	suffix := stage47UniqueID()
	rec = f.do(http.MethodPost, "/api/v1/api-access/keys", f.adminToken, map[string]interface{}{
		"name": "t341 contract " + suffix, "modules": levels, "expires": "30d", "deliver": "show", "can_approve": true,
	}, nil)
	var created struct {
		Credential struct {
			ID string `json:"id"`
		} `json:"credential"`
		APIKey string `json:"api_key"`
	}
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &created) != nil || created.APIKey == "" {
		t.Fatalf("create key: %d %s", rec.Code, rec.Body.String())
	}
	t.Cleanup(func() { db.DB.Exec(`DELETE FROM tenant_default.api_credentials WHERE id = $1`, created.Credential.ID) })
	// Hundreds of calls in a few seconds: lift the key's own limits so the
	// rate limiter is not what the test measures.
	lots := 1000000
	if err := engines.SetPublicAPICredentialLimits("default", created.Credential.ID, &lots, &lots); err != nil {
		t.Fatal(err)
	}
	return &contractKey{f: f, key: created.APIKey, credID: created.Credential.ID, suffix: suffix}, held
}

func (c *contractKey) call(method, path string, body []byte) *httptest.ResponseRecorder {
	c.seq++
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("X-Tenant-ID", "default")
	if method != http.MethodGet {
		// The docs list Idempotency-Key on every write, DELETE too.
		req.Header.Set("Idempotency-Key", fmt.Sprintf("t341-%s-%d", c.suffix, c.seq))
	}
	if method != http.MethodGet && method != http.MethodDelete {
		req.Header.Set("Content-Type", "application/json")
	}
	req.RemoteAddr = fmt.Sprintf("198.41.%d.%d:12345", c.seq/250, c.seq%250+1)
	rec := httptest.NewRecorder()
	c.f.mux.ServeHTTP(rec, req)
	return rec
}

func TestAPIDocsEveryCallWorksAsDocumented(t *testing.T) {
	c, held := newContractKey(t)
	f := c.f
	keyPath := "/api/v1/api-access/keys/" + c.credID

	rec := f.do(http.MethodGet, keyPath+"/openapi.json", f.adminToken, nil, nil)
	var spec map[string]interface{}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &spec) != nil {
		t.Fatalf("spec: %d %s", rec.Code, rec.Body.String())
	}
	paths, _ := spec["paths"].(map[string]interface{})
	var groups []apiSpecGroup
	if raw, err := json.Marshal(spec["x-groups"]); err != nil || json.Unmarshal(raw, &groups) != nil || len(groups) == 0 {
		t.Fatalf("spec has no x-groups")
	}

	t.Run("every operation sits in exactly one group", func(t *testing.T) {
		count := map[string]int{}
		for _, g := range groups {
			for _, ref := range g.Operations {
				item, _ := paths[ref.Path].(map[string]interface{})
				if _, ok := item[ref.Method]; !ok {
					t.Errorf("group %q lists %s %s, which the spec does not have", g.Name, ref.Method, ref.Path)
				}
				count[ref.Method+" "+ref.Path]++
			}
		}
		for p, raw := range paths {
			for m := range raw.(map[string]interface{}) {
				if !contractIsMethod(m) {
					continue
				}
				if n := count[m+" "+p]; n != 1 {
					t.Errorf("%s %s is in %d groups, want 1", strings.ToUpper(m), p, n)
				}
			}
		}
	})

	// The doctype the generic /records/{doctype} paths are called with: one
	// the key can write, else one it can read.
	doctype := ""
	for _, g := range groups {
		for _, ref := range g.Operations {
			if dt := contractRecordDoctype(ref.Path); dt != "" && (doctype == "" || ref.Method == "post") {
				doctype = dt
			}
		}
	}
	missing := "no-such-341-" + c.suffix
	created := map[string]string{} // doctype -> id made by its documented POST
	t.Cleanup(func() {
		for _, id := range created {
			db.DB.Exec(`DELETE FROM tenant_default.documents WHERE id = $1`, id)
		}
	})

	var failures []string
	calls := 0
	for _, g := range groups {
		for _, ref := range g.Operations {
			item, _ := paths[ref.Path].(map[string]interface{})
			op, _ := item[ref.Method].(map[string]interface{})
			if op == nil {
				continue
			}
			method := strings.ToUpper(ref.Method)
			dt := contractRecordDoctype(ref.Path)
			id := missing
			if dt != "" && created[dt] != "" && method != http.MethodPost {
				id = created[dt]
			}
			target := strings.NewReplacer("{doctype}", doctype, "{id}", id, "{code}", strings.ToUpper(missing),
				"{module}", "nosuch", "{action}", "nosuch").Replace(ref.Path)
			if q := contractQuery(spec, item, op); q != "" {
				target += "?" + q
			}
			var body []byte
			if method != http.MethodGet && method != http.MethodDelete {
				body = []byte("{}")
				if rb, ok := op["requestBody"]; ok {
					if ex := apiSpecBodyExample(spec, apiSpecResolve(spec, rb)["content"], true); ex != nil {
						body, _ = json.Marshal(ex)
					}
				}
			}
			res := c.call(method, target, body)
			calls++
			if msg := contractJudge(spec, op, res); msg != "" {
				failures = append(failures, fmt.Sprintf("%s %s (%s): %s", method, target, g.Name, msg))
			} else if contractTimedOut(op, res) {
				t.Logf("slow: %s %s (%s) passed the request limit, as its docs allow", method, target, g.Name)
			}
			if method == http.MethodPost && dt != "" && res.Code/100 == 2 {
				var out map[string]interface{}
				_ = json.Unmarshal(res.Body.Bytes(), &out)
				if s, _ := out["id"].(string); s != "" {
					created[dt] = s
				}
			}
		}
	}
	// Drafts made above go out the documented way; the clean-up catches the rest.
	for dt, id := range created {
		res := c.call(http.MethodDelete, publicAPIPathPrefix+"records/"+dt+"/"+url.PathEscape(id), nil)
		if res.Code >= 500 {
			failures = append(failures, fmt.Sprintf("DELETE draft %s %s: %d %s", dt, id, res.Code, contractSnip(res)))
		}
	}
	sort.Strings(failures)
	for _, msg := range failures {
		t.Error(msg)
	}
	t.Logf("%d documented calls across %d groups and %d modules", calls, len(groups), len(held))

	t.Run("the docs' first call answers", func(t *testing.T) {
		if res := c.call(http.MethodGet, publicAPIPathPrefix+"me", nil); res.Code != http.StatusOK {
			t.Fatalf("/me: %d %s", res.Code, contractSnip(res))
		}
	})

	t.Run("PDF for all modules and each module, with no key in it", func(t *testing.T) {
		check := func(path, want, file string) {
			t.Helper()
			res := f.do(http.MethodGet, path, f.adminToken, nil, nil)
			if res.Code != http.StatusOK || res.Header().Get("Content-Type") != "application/pdf" {
				t.Fatalf("%s: %d %s", path, res.Code, contractSnip(res))
			}
			if cd := res.Header().Get("Content-Disposition"); !strings.Contains(cd, file) || !strings.Contains(cd, ".pdf") {
				t.Errorf("%s: file name %q, want %s...pdf", path, cd, file)
			}
			pdf := res.Body.Bytes()
			text, err := pdftext.Text(pdf)
			if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF-")) {
				t.Fatalf("%s: not a readable PDF (%v)", path, err)
			}
			if bytes.Contains(pdf, []byte(c.key)) || strings.Contains(text, c.key) {
				t.Fatalf("%s: the PDF carries the key", path)
			}
			for _, s := range []string{want, "YOUR_API_KEY", "Getting started"} {
				if !strings.Contains(text, s) {
					t.Errorf("%s: PDF text lacks %q", path, s)
				}
			}
		}
		// A key's PDF is named after the key, so two keys' files differ.
		keyFile := "api-docs-t341-contract-"
		check(keyPath+"/openapi.pdf", "This key's modules", keyFile)
		for _, g := range groups {
			if g.Module != "" {
				check(keyPath+"/openapi.pdf?module="+url.QueryEscape(g.Module), g.Name, keyFile)
			}
		}
		check("/api/v1/api-access/openapi.pdf", "All modules", "api-docs-all-")
		res := f.do(http.MethodGet, keyPath+"/openapi.pdf?module=nosuch", f.adminToken, nil, nil)
		if res.Code != http.StatusUnprocessableEntity || apiAccessErrCode(res) != engines.APIKeyInvalidRequest {
			t.Errorf("unknown module: %d %s", res.Code, contractSnip(res))
		}
	})

	t.Run("a shared link's PDF, and its 404 for a module it lacks", func(t *testing.T) {
		rec := f.do(http.MethodPost, keyPath+"/share-docs", f.adminToken, map[string]int{"days": 1}, nil)
		var out struct {
			URL string `json:"url"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		token := strings.TrimPrefix(out.URL, "/api-docs.html?t=")
		if rec.Code != http.StatusOK || token == "" || token == out.URL {
			t.Fatalf("share: %d %s", rec.Code, rec.Body.String())
		}
		res := f.do(http.MethodGet, publicAPIPathPrefix+"docs/"+token+"?format=pdf", "", nil, nil)
		if res.Code != http.StatusOK || !bytes.HasPrefix(res.Body.Bytes(), []byte("%PDF-")) || bytes.Contains(res.Body.Bytes(), []byte(c.key)) {
			t.Fatalf("shared PDF: %d %s", res.Code, contractSnip(res))
		}
		if cd := res.Header().Get("Content-Disposition"); !strings.Contains(cd, "api-docs-t341-contract-") {
			t.Errorf("shared PDF file name %q: want the key's name", cd)
		}
		bad := f.do(http.MethodGet, publicAPIPathPrefix+"docs/"+token+"?format=pdf&module=nosuch", "", nil, nil)
		gone := f.do(http.MethodGet, publicAPIPathPrefix+"docs/default.deadbeef?format=pdf", "", nil, nil)
		if bad.Code != http.StatusNotFound || gone.Code != http.StatusNotFound || bad.Body.String() != gone.Body.String() {
			t.Errorf("unknown module %d %q, bad token %d %q: want the same 404", bad.Code, bad.Body.String(), gone.Code, gone.Body.String())
		}
	})
}

// contractJudge returns why res breaks the docs for op, or "" when it keeps them.
func contractJudge(spec, op map[string]interface{}, res *httptest.ResponseRecorder) string {
	if res.Code >= 500 && !contractTimedOut(op, res) {
		return fmt.Sprintf("%d %s", res.Code, contractSnip(res))
	}
	responses, _ := op["responses"].(map[string]interface{})
	if res.Code/100 == 2 {
		return contractFieldsMissing(spec, responses, res)
	}
	// Every refusal carries a catalog code, so a client can look it up.
	code := apiAccessErrCode(res)
	if _, known := errorCatalog[code]; !known {
		return fmt.Sprintf("%d answer has no catalog error code: %s", res.Code, contractSnip(res))
	}
	if _, ok := responses[fmt.Sprint(res.Code)]; ok {
		return ""
	}
	if contractListed(op, code) {
		return ""
	}
	return fmt.Sprintf("%d %s is not an error the docs list", res.Code, firstNonEmpty(code, contractSnip(res)))
}

// contractListed says whether op's x-errors list code.
func contractListed(op map[string]interface{}, code string) bool {
	list, _ := op["x-errors"].([]interface{})
	for _, raw := range list {
		if e, _ := raw.(map[string]interface{}); e != nil && code != "" && e["code"] == code {
			return true
		}
	}
	return false
}

// contractTimedOut is the one 5xx the docs may list: a report that passed the
// request limit (504 GLOBAL-0308) on a busy machine. The run logs it.
func contractTimedOut(op map[string]interface{}, res *httptest.ResponseRecorder) bool {
	return res.Code == http.StatusGatewayTimeout && contractListed(op, "GLOBAL-0308") && apiAccessErrCode(res) == "GLOBAL-0308"
}

// contractFieldsMissing checks a 2xx body against its documented schema: the
// same JSON kind, and every field the schema requires.
func contractFieldsMissing(spec, responses map[string]interface{}, res *httptest.ResponseRecorder) string {
	doc, ok := responses[fmt.Sprint(res.Code)]
	if !ok {
		for k, v := range responses {
			if strings.HasPrefix(k, "2") {
				doc, ok = v, true
				break
			}
		}
	}
	if !ok {
		return fmt.Sprintf("%d is not a documented success", res.Code)
	}
	content, _ := apiSpecResolve(spec, doc)["content"].(map[string]interface{})
	media, _ := content["application/json"].(map[string]interface{})
	if media == nil {
		return ""
	}
	schema := apiSpecResolve(spec, media["schema"])
	var body interface{}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		return fmt.Sprintf("%d answer is not JSON: %s", res.Code, contractSnip(res))
	}
	switch schema["type"] {
	case "object":
		obj, isObj := body.(map[string]interface{})
		if !isObj {
			return fmt.Sprintf("%d answer is not an object", res.Code)
		}
		req, _ := schema["required"].([]interface{})
		var lack []string
		for _, k := range req {
			if _, has := obj[fmt.Sprint(k)]; !has {
				lack = append(lack, fmt.Sprint(k))
			}
		}
		if len(lack) > 0 {
			return fmt.Sprintf("%d answer lacks documented field(s) %s", res.Code, strings.Join(lack, ", "))
		}
	case "array":
		if _, isArr := body.([]interface{}); !isArr {
			return fmt.Sprintf("%d answer is not a list", res.Code)
		}
	}
	return ""
}

// contractQuery fills the required query parameters: dates with today,
// anything else with a value that matches nothing.
func contractQuery(spec, item, op map[string]interface{}) string {
	var params []interface{}
	for _, src := range []map[string]interface{}{item, op} {
		if p, ok := src["parameters"].([]interface{}); ok {
			params = append(params, p...)
		}
	}
	q := url.Values{}
	for _, raw := range params {
		p := apiSpecResolve(spec, raw)
		if p["in"] != "query" {
			continue
		}
		if req, _ := p["required"].(bool); !req {
			continue
		}
		name := fmt.Sprint(p["name"])
		// A value of the documented format; anything else is a made-up id,
		// which must come back as a documented refusal, never a 5xx.
		v := "nosuch"
		schema, _ := p["schema"].(map[string]interface{})
		switch {
		case schema["format"] == "date":
			v = engines.BusinessToday()
		case schema["type"] == "number" || schema["type"] == "integer":
			v = "1"
		}
		q.Set(name, v)
	}
	return q.Encode()
}

// contractRecordDoctype is the doctype a /records/<Doctype>... path names, or "".
func contractRecordDoctype(path string) string {
	rest := strings.TrimPrefix(path, publicAPIPathPrefix+"records/")
	if rest == path {
		return ""
	}
	dt := strings.SplitN(rest, "/", 2)[0]
	if strings.HasPrefix(dt, "{") {
		return ""
	}
	return dt
}

func contractIsMethod(m string) bool {
	switch m {
	case "get", "post", "put", "patch", "delete":
		return true
	}
	return false
}

func contractSnip(res *httptest.ResponseRecorder) string {
	s := res.Body.String()
	if len(s) > 240 {
		s = s[:240] + "..."
	}
	return strings.TrimSpace(s)
}

func TestAPIDocsCurlMatchesTheDocsPage(t *testing.T) {
	got := apiDocsCurl("https://erp.example/api/public/v1/records/Customer", "acme", "POST", map[string]interface{}{"name": "it's"})
	want := "curl -X POST \"https://erp.example/api/public/v1/records/Customer\" \\\n" +
		"  -H \"Authorization: Bearer YOUR_API_KEY\" \\\n" +
		"  -H \"X-Tenant-ID: acme\" \\\n" +
		"  -H \"Content-Type: application/json\" \\\n" +
		"  -H \"Idempotency-Key: a-unique-id-per-write\" \\\n" +
		"  -d '{\n  \"name\": \"it'\\''s\"\n}'"
	if got != want {
		t.Fatalf("curl =\n%s\nwant\n%s", got, want)
	}
	if get := apiDocsCurl("/api/public/v1/me", "", "GET", nil); strings.Contains(get, "Idempotency") || strings.Contains(get, "X-Tenant-ID") {
		t.Fatalf("a read with no client code = %q", get)
	}
}
