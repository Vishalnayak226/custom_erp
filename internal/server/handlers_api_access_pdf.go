package server

import (
	"fmt"
	"net/http"
	"sort"
	"strings"

	"wholeops_erp/engines"
	"wholeops_erp/internal/pdftext"
)

// 341.1: the API docs as a PDF to share, all modules or one (?module=<key>).
// It is made from the same spec as the Docs page (BuildAPISpec31), so the two
// never differ. It is meant to be passed around, so it never holds a key:
// every call shows YOUR_API_KEY. A shared link gets its PDF from its own
// reviewed route (GET /api/public/v1/docs/{token}?format=pdf), not a new one.

// GET /api/v1/api-access/openapi.pdf - everything the asker may give a key.
func handleAPIAccessOpenAPIPDF(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, _ := apiAccessActor(r)
	opt, err := apiAccessSpecOptions(r, tenantID, actor.Role, nil, false)
	if err != nil {
		writeEngineError(w, r, err, http.StatusInternalServerError)
		return
	}
	apiDocsPDFWrite(w, r, opt, nil)
}

// GET /api/v1/api-access/keys/{id}/openapi.pdf - one key's modules.
func handleAPIAccessKeyOpenAPIPDF(w http.ResponseWriter, r *http.Request) {
	row, ok := apiAccessOwnKey(w, r)
	if !ok {
		return
	}
	tenantID, actor, _ := apiAccessActor(r)
	opt, err := apiAccessSpecOptions(r, tenantID, actor.Role, row, false)
	if err != nil {
		writeEngineError(w, r, err, http.StatusInternalServerError)
		return
	}
	apiDocsPDFWrite(w, r, opt, nil)
}

// apiDocsPDFWrite sends the PDF for ?module= (blank is every module). An
// unknown module calls notFound when given (a shared link answers it with its
// usual 404), else it is a 400.
func apiDocsPDFWrite(w http.ResponseWriter, r *http.Request, opt apiSpecOptions, notFound func()) {
	module := strings.TrimSpace(r.URL.Query().Get("module"))
	pdf, name, ok := apiDocsPDF(BuildAPISpec31(opt), opt, module)
	if !ok {
		if notFound != nil {
			notFound()
		} else {
			writeAPIErrorDetail(w, r, engines.APIKeyInvalidRequest, "", "These docs have no module "+module+".")
		}
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/pdf")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Disposition", attachmentDisposition(name))
	_, _ = w.Write(pdf)
}

// apiDocsPDF renders doc (from BuildAPISpec31) as a PDF. module "" is every
// group; a module key is Getting started plus that module. ok is false when
// the docs have no group for module.
func apiDocsPDF(doc map[string]interface{}, opt apiSpecOptions, module string) (pdf []byte, name string, ok bool) {
	groups := apiSpecDocGroups(doc)
	// A key's PDF (its Share block, its shared link) is named after the key,
	// so a developer sent two keys' files can tell them apart.
	covers, part := "All modules", "all"
	if opt.Row != nil {
		covers, part = "This key's modules", apiDocsSlug(opt.Row.Name)
	}
	if module != "" {
		var only []apiSpecGroup
		for _, g := range groups {
			if g.Module == module {
				only = append(only, g)
			}
		}
		if len(only) == 0 {
			return nil, "", false
		}
		groups, covers = only, only[0].Name
		if opt.Row != nil {
			part += "-" + apiDocsSlug(module)
		} else {
			part = apiDocsSlug(module)
		}
	}
	guide, isGuide := doc["x-docs-guide"].(apiSpecGuide)
	if !isGuide {
		guide = apiSpecGuideFor(opt.TenantCode)
	}
	spec := apiSpecGeneric(doc)
	paths, _ := spec["paths"].(map[string]interface{})
	info, _ := spec["info"].(map[string]interface{})
	title := apiDocsStr(info["title"])
	if title == "" {
		title = "ERP API"
	}
	base := strings.TrimRight(opt.BaseURL, "/")
	today := engines.BusinessToday()

	d := pdftext.New(title + " - " + covers)
	d.Title(title)
	facts := [][2]string{{"Covers", covers}}
	if opt.Row != nil {
		facts = append(facts, [2]string{"Key", opt.Row.Name})
	}
	if opt.TenantCode != "" {
		facts = append(facts, [2]string{"Client code", opt.TenantCode})
	}
	facts = append(facts, [2]string{"Address", base + publicAPIPathPrefix}, [2]string{"Made", today})
	if v := apiDocsStr(info["version"]); v != "" {
		facts = append(facts, [2]string{"API version", v})
	}
	for _, f := range facts {
		d.Para(pdftext.Span{Style: pdftext.Bold, Text: f[0] + ": "}, pdftext.Span{Style: pdftext.Regular, Text: f[1]})
	}
	d.Small(pdftext.Inline("Calls show `YOUR_API_KEY`: put your own key there. This file holds no key.", pdftext.Regular)...)
	d.Contents()

	d.Heading(1, "Getting started")
	for i, step := range guide.Steps {
		d.Para(append([]pdftext.Span{{Style: pdftext.Bold, Text: fmt.Sprintf("%d. ", i+1)}}, pdftext.Inline(step, pdftext.Regular)...)...)
	}
	d.Heading(3, "First call")
	d.Code(apiDocsCurl(base+guide.FirstCall.Path, opt.TenantCode, strings.ToUpper(guide.FirstCall.Method), nil))
	if len(guide.Glossary) > 0 {
		d.Heading(3, "Words used here")
		rows := make([][]string, 0, len(guide.Glossary))
		for _, t := range guide.Glossary {
			rows = append(rows, []string{t.Term, t.Text})
		}
		d.Table(pdftext.Table{Head: []string{"Word", "Meaning"}, Rows: rows, Widths: []float64{1, 3}})
	}

	for _, g := range groups {
		d.PageBreak()
		d.Heading(1, g.Name)
		if g.Description != "" {
			d.Para(pdftext.Span{Style: pdftext.Regular, Text: g.Description})
		}
		for _, ref := range g.Operations {
			item, _ := paths[ref.Path].(map[string]interface{})
			op, _ := item[ref.Method].(map[string]interface{})
			if op != nil {
				apiDocsPDFOperation(d, spec, item, op, strings.ToUpper(ref.Method), ref.Path, base, opt.TenantCode)
			}
		}
	}

	return d.Bytes(), "api-docs-" + part + "-" + today + ".pdf", true
}

// apiDocsPDFOperation is one call, laid out as endpointHTML in
// api-docs-viewer.js shows it.
func apiDocsPDFOperation(d *pdftext.Doc, spec, item, op map[string]interface{}, method, path, base, tenant string) {
	d.Heading(2, method+" "+path)
	if s := apiDocsStr(op["summary"]); s != "" {
		d.Para(pdftext.Span{Style: pdftext.Bold, Text: s})
	}
	if s := apiDocsStr(op["description"]); s != "" {
		d.Para(pdftext.Span{Style: pdftext.Regular, Text: s})
	}

	var params []interface{}
	if p, ok := item["parameters"].([]interface{}); ok {
		params = append(params, p...)
	}
	if p, ok := op["parameters"].([]interface{}); ok {
		params = append(params, p...)
	}
	if len(params) > 0 {
		rows := make([][]string, 0, len(params))
		for _, raw := range params {
			p := apiSpecResolve(spec, raw)
			name := apiDocsStr(p["name"])
			if req, _ := p["required"].(bool); req {
				name += " *"
			}
			schema, _ := p["schema"].(map[string]interface{})
			rows = append(rows, []string{name, apiDocsStr(p["in"]), apiDocsStr(schema["type"]), apiDocsStr(p["description"])})
		}
		d.Heading(3, "Parameters")
		d.Table(pdftext.Table{Head: []string{"Name", "In", "Type", "Note"}, Rows: rows, Widths: []float64{2, 1, 1, 4}, Mono: []bool{true}})
	}

	var body interface{}
	if rb, ok := op["requestBody"]; ok {
		body = apiSpecBodyExample(spec, apiSpecResolve(spec, rb)["content"], true)
		if body != nil {
			d.Heading(3, "Example request body")
			d.Code(apiSpecPretty(body))
		}
	}

	responses, _ := op["responses"].(map[string]interface{})
	codes := make([]string, 0, len(responses))
	for c := range responses {
		codes = append(codes, c)
	}
	sort.Strings(codes)
	for _, c := range codes {
		if strings.HasPrefix(c, "2") {
			if ex := apiSpecBodyExample(spec, apiSpecResolve(spec, responses[c])["content"], false); ex != nil {
				d.Heading(3, "Example response "+c)
				d.Code(apiSpecPretty(ex))
			}
			break
		}
	}

	url := path
	if strings.HasPrefix(path, "/api/") {
		url = base + path
	}
	d.Heading(3, "Copy a call")
	d.Code(apiDocsCurl(url, tenant, method, body))

	var rows [][]string
	seen := map[string]bool{}
	if list, ok := op["x-errors"].([]interface{}); ok {
		for _, raw := range list {
			e, _ := raw.(map[string]interface{})
			seen[apiDocsStr(e["status"])] = true
			rows = append(rows, []string{apiDocsStr(e["code"]), apiDocsStr(e["cause"]), apiDocsStr(e["fix"])})
		}
	}
	for _, c := range codes {
		if strings.HasPrefix(c, "2") || seen[c] {
			continue
		}
		r := apiSpecResolve(spec, responses[c])
		rows = append(rows, []string{c, apiDocsStr(r["description"]), apiDocsStr(r["x-fix"])})
	}
	if len(rows) > 0 {
		d.Heading(3, "Errors and fixes")
		d.Table(pdftext.Table{Head: []string{"Code", "Cause", "Fix"}, Rows: rows, Widths: []float64{1.3, 3, 3}, Mono: []bool{true}})
	}
}

// apiDocsCurl is the curl snippet of snippets() in api-docs-viewer.js.
func apiDocsCurl(url, tenant, method string, body interface{}) string {
	write := method != "GET" && method != "DELETE"
	lines := []string{fmt.Sprintf("curl -X %s %q", method, url), `  -H "Authorization: Bearer YOUR_API_KEY"`}
	if tenant != "" {
		lines = append(lines, `  -H "X-Tenant-ID: `+tenant+`"`)
	}
	if write {
		lines = append(lines, `  -H "Content-Type: application/json"`, `  -H "Idempotency-Key: a-unique-id-per-write"`)
		if body != nil {
			lines = append(lines, "  -d '"+strings.ReplaceAll(apiSpecPretty(body), "'", `'\''`)+"'")
		}
	}
	return strings.Join(lines, " \\\n")
}

func apiDocsStr(v interface{}) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case float64:
		return strings.TrimSuffix(fmt.Sprintf("%.6f", t), ".000000")
	default:
		return fmt.Sprint(t)
	}
}

// apiDocsSlug keeps a module key safe for a file name.
func apiDocsSlug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		} else if b.Len() > 0 {
			b.WriteByte('-')
		}
	}
	if out := strings.Trim(b.String(), "-"); out != "" {
		return out
	}
	return "module"
}
