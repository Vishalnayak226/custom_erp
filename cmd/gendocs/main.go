// Command gendocs generates guide, KB Markdown and OpenAPI references.
// that must never be hand-written, because a hand-written copy of a list the
// code owns drifts the moment anyone touches the code - which is exactly the
// failure Stage 30.3 spent a whole pass correcting.
//
//	error-codes.md       - from internal/server's error catalog
//	report-catalog.md    - from engines' report registry
//	public-v1.json       - the public API's OpenAPI document
//	permission snapshot  - from the live role_permissions table, on demand only,
//	                       as a dated record under docs/archive/audits/permissions/
//
// Run it with:
//
//	go run ./cmd/gendocs -out <staging-root>  # all registry projections
//	go run ./cmd/gendocs -check               # compare without writing
//
// Database snapshots require explicit environment/schema/output scope and fail closed.
//
// Windows note: Controlled Folder Access refuses writes under Documents\ from
// an unrecognised binary and reports it as "the system cannot find the file
// specified". Same failure and workaround as cmd/brainmap - generate into
// %TEMP% with -out and copy in with PowerShell.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/lib/pq"
	"wholeops_erp/engines"
	"wholeops_erp/internal/docgen"
	"wholeops_erp/internal/server"
)

func main() {
	root := flag.String("source", ".", "repository source root")
	out := flag.String("out", ".", "output root; ALL output paths are relative to this root")
	check := flag.Bool("check", false, "compare only; never write")
	stamp := flag.String("stamp", "", "verification date YYYY-MM-DD (defaults to governance/generation.json)")
	connStr := flag.String("db", "", "optional database connection; requires explicit tenant, environment and output root")
	tenant := flag.String("tenant", "", "explicit tenant schema for a permission snapshot")
	environment := flag.String("environment", "", "environment label for a permission snapshot")
	capture := flag.Bool("capture-data-registry", false, "capture only read-only structural metadata; requires explicit database, tenant, environment and output")
	flag.Parse()
	fail := func(err error) { fmt.Fprintln(os.Stderr, "gendocs:", err); os.Exit(1) }
	explicitOut := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "out" {
			explicitOut = true
		}
	})
	// 47.15.1: writing needs an explicit staging root. -out used to default
	// to ".", so a bare `go run ./cmd/gendocs` wrote the live guide, KB and
	// OpenAPI paths directly, past the staged, manifest-checked publication
	// in docs/update-docs.ps1. -check may still compare against "." - it
	// only reads.
	if !*check && !explicitOut {
		fail(fmt.Errorf("writing requires an explicit -out staging root; publish with pwsh docs/update-docs.ps1 (or compare with -check)"))
	}
	if *connStr != "" && (!explicitOut || *tenant == "" || *environment == "" || *check) {
		fail(fmt.Errorf("permission evidence requires -out, -tenant, -environment and cannot run in -check"))
	}
	if *stamp == "" {
		body, err := os.ReadFile(filepath.Join(*root, "docs", "governance", "generation.json"))
		if err != nil {
			fail(err)
		}
		var config struct {
			VerifiedOn string `json:"verified_on"`
		}
		if err := json.Unmarshal(body, &config); err != nil {
			fail(err)
		}
		*stamp = config.VerifiedOn
	}
	if _, err := time.Parse("2006-01-02", *stamp); err != nil {
		fail(err)
	}
	if *capture {
		if *connStr == "" || !explicitOut || *tenant == "" || *environment == "" || *check {
			fail(fmt.Errorf("registry capture requires -db, -tenant, -environment, -out and cannot run in -check"))
		}
		body, err := captureRegistry(*connStr, *tenant, *environment, *stamp)
		if err != nil {
			fail(err)
		}
		if err := docgen.Write(*out, map[string][]byte{"docs/data/registry-snapshot.json": body}); err != nil {
			fail(err)
		}
		fmt.Println("gendocs: read-only structural registry snapshot captured")
		return
	}
	files, err := referenceFiles(*root, *stamp)
	if err != nil {
		fail(err)
	}
	if *connStr != "" {
		if !regexp.MustCompile(`^[a-z][a-z0-9_]*$`).MatchString(*tenant) || !regexp.MustCompile(`^[a-z][a-z0-9-]*$`).MatchString(*environment) {
			fail(fmt.Errorf("invalid tenant schema or environment label"))
		}
		body, err := permissionMatrixDoc(*stamp, *connStr, *tenant, *environment)
		if err != nil {
			fail(fmt.Errorf("permission snapshot failed; no outputs written"))
		}
		files["docs/archive/audits/permissions/"+*stamp+"-"+*environment+"-"+*tenant+".md"] = []byte(body)
	}
	if *check {
		diffs := docgen.Diff(*out, files)
		if len(diffs) != 0 {
			fail(fmt.Errorf("generated drift: %s", strings.Join(diffs, ", ")))
		}
	} else if err := docgen.Write(*out, files); err != nil {
		fail(err)
	}
	fmt.Printf("gendocs: %d outputs verified\n", len(files))
}

// Build every artifact before writing any of them. No implicit output directory exists.
func referenceFiles(root, stamp string) (map[string][]byte, error) {
	ledger, err := os.ReadFile(filepath.Join(root, "docs", "project_ledger.md"))
	if err != nil {
		return nil, err
	}
	spec, err := server.PublicAPIOpenAPISpec()
	if err != nil {
		return nil, err
	}
	files, err := dictionaryFiles(root, stamp)
	if err != nil {
		return nil, err
	}
	pages, err := pageInventoryFiles(root, stamp)
	if err != nil {
		return nil, err
	}
	for name, body := range pages {
		files[name] = body
	}
	for name, body := range scorecardFiles(root, stamp) {
		files[name] = body
	}
	for name, body := range assuranceFiles(root, stamp) {
		files[name] = body
	}
	for name, body := range capabilityMaturityFiles(stamp) {
		files[name] = body
	}
	for name, body := range commandCatalogFiles(root, stamp) {
		files[name] = body
	}
	checklist, _ := os.ReadFile(filepath.Join(root, "docs", "micro_checklist.md"))
	buildChecklist, _ := os.ReadFile(filepath.Join(root, "docs", "product", "erp-build-checklist.md"))
	for name, body := range journeyMapFiles(string(checklist), string(buildChecklist), stamp) {
		files[name] = body
	}
	for name, body := range map[string][]byte{
		"docs/guides/error-codes.md":               []byte(errorCodesDoc(stamp)),
		"docs/guides/report-catalog.md":            []byte(reportCatalogDoc(stamp)),
		"docs/kb/reference/country-phone-rules.md": []byte(kbCountryPhoneRules(stamp)),
		"docs/api/generated/public-v1.json":        append(spec, '\n'),
	} {
		files[name] = body
	}
	for name, body := range kbReportCatalog(stamp) {
		files["docs/kb/reference/"+name] = []byte(body)
	}
	for name, body := range kbErrorCodeReference(stamp) {
		files["docs/kb/troubleshooting/"+name] = []byte(body)
	}
	for name, body := range kbReleaseNotes(stamp, string(ledger)) {
		files["docs/kb/reference/"+name] = []byte(body)
	}
	return files, nil
}

// generatedHeader is the same warning on all three files. Anyone editing one
// by hand loses the edit on the next run, so say so at the top.
func generatedHeader(title, stamp, source, regen string) string {
	return fmt.Sprintf("# %s\n\n"+
		"<!-- GENERATED FILE - DO NOT EDIT BY HAND.\n"+
		"     Source: %s\n"+
		"     Regenerate: %s -->\n\n"+
		"> **Generated %s.** This page is produced from %s, for this source revision.\n"+
		"> It is not release or tenant assurance. Hand edits are lost on the next run - change the source instead.\n\n",
		title, source, regen, stamp, source)
}

func errorCodesDoc(stamp string) string {
	var b strings.Builder
	b.WriteString(generatedHeader(
		"Error Code Reference",
		stamp,
		"`internal/server`'s error catalog (`error_catalog_generated.go`)",
		"`pwsh docs/update-docs.ps1 -Group Content`"))

	entries := server.CatalogEntries()
	b.WriteString(fmt.Sprintf("Every error dialog in the app shows a code like `GLOBAL-0001`. Look it up here.\n\n"+
		"There are **%d** codes. Each row says what the user is shown, what to do about\n"+
		"it, and how serious it is.\n\n"+
		"**How to read an error dialog** - it has up to three lines: the *headline* (the\n"+
		"catalog's User Message, below), the *detail* (the specific field or value that\n"+
		"failed, written by the engine that rejected it), and the *action* (the User\n"+
		"Action column, below). The detail line is usually the one that tells you what to\n"+
		"fix. See the [user guide, §12](user-guide-store-app-and-help.md#12-if-you-get-logged-out-or-see-an-error).\n\n", len(entries)))

	byModule := map[string][]server.CatalogEntry{}
	for _, e := range entries {
		mod := e.Module
		if mod == "" {
			mod = "Uncategorised"
		}
		byModule[mod] = append(byModule[mod], e)
	}
	modules := sortedKeys(byModule)

	b.WriteString("## Contents\n\n")
	for _, m := range modules {
		b.WriteString(fmt.Sprintf("- [%s](#%s) - %d codes\n", m, anchor(m), len(byModule[m])))
	}
	b.WriteString("\n---\n")

	for _, m := range modules {
		rows := byModule[m]
		sort.Slice(rows, func(i, j int) bool { return rows[i].Code < rows[j].Code })
		b.WriteString(fmt.Sprintf("\n## %s\n\n", m))
		b.WriteString("| Code | When it happens | What you see | What to do | Severity | HTTP |\n")
		b.WriteString("|---|---|---|---|---|---|\n")
		for _, e := range rows {
			b.WriteString(fmt.Sprintf("| `%s` | %s | %s | %s | %s | %d |\n",
				e.Code, cell(e.Scenario), cell(e.UserMessage), cell(e.UserAction), cell(e.Severity), e.HTTPStatus))
		}
	}
	b.WriteString("\n---\n\n*A code with an HTTP 5xx status is an internal failure. The detail line is " +
		"deliberately withheld from the response in that case - give your administrator the " +
		"correlation ID shown in the dialog instead.*\n")
	return b.String()
}

func reportCatalogDoc(stamp string) string {
	var b strings.Builder
	b.WriteString(generatedHeader(
		"Report Catalog",
		stamp,
		"`engines`' report registry (`report_definitions.go`)",
		"`pwsh docs/update-docs.ps1 -Group Content`"))

	defs := engines.ListReportDefinitions()
	byCat := map[string][]engines.ReportDefinition{}
	for _, d := range defs {
		cat := d.Category
		if cat == "" {
			cat = "Uncategorised"
		}
		byCat[cat] = append(byCat[cat], d)
	}
	cats := sortedKeys(byCat)

	b.WriteString(fmt.Sprintf("Every report reachable from **Sales & Marketplace -> Reports**. There are **%d**\n"+
		"across **%d** categories.\n\n"+
		"Pick one from the catalog list on that screen, fill in any parameter marked\n"+
		"**required**, and run it. Where a report supports **drill-down**, clicking a\n"+
		"figure opens the individual transactions behind it. **Export in Background**\n"+
		"queues a CSV for any report large enough to time out a normal request.\n\n"+
		"Some columns are masked for roles other than Super Admin and Store Manager - those\n"+
		"are marked *sensitive* below, and render as `•••` rather than being dropped, so the\n"+
		"table has the same shape whoever runs it.\n\n", len(defs), len(cats)))

	b.WriteString("## Contents\n\n")
	for _, c := range cats {
		b.WriteString(fmt.Sprintf("- [%s](#%s) - %d reports\n", c, anchor(c), len(byCat[c])))
	}
	b.WriteString("\n---\n")

	for _, c := range cats {
		rows := byCat[c]
		sort.Slice(rows, func(i, j int) bool { return rows[i].Label < rows[j].Label })
		b.WriteString(fmt.Sprintf("\n## %s\n\n", c))
		for _, d := range rows {
			b.WriteString(fmt.Sprintf("### %s\n\n", d.Label))
			b.WriteString(fmt.Sprintf("**Report id:** `%s`\n\n", d.ID))

			if len(d.Params) == 0 {
				b.WriteString("**Parameters:** none - it runs as soon as you pick it.\n\n")
			} else {
				b.WriteString("**Parameters:**\n\n")
				for _, p := range d.Params {
					req := "optional"
					if p.Required {
						req = "**required**"
					}
					opts := ""
					if p.Options != "" {
						opts = fmt.Sprintf(", one of: %s", p.Options)
					}
					b.WriteString(fmt.Sprintf("- **%s** (`%s`) - %s, %s%s\n", p.Label, p.Key, p.Type, req, opts))
				}
				b.WriteString("\n")
			}

			cols := make([]string, 0, len(d.Columns))
			for _, col := range d.Columns {
				if col.Sensitive {
					cols = append(cols, fmt.Sprintf("%s *(sensitive)*", col.Label))
				} else {
					cols = append(cols, col.Label)
				}
			}
			b.WriteString(fmt.Sprintf("**Columns:** %s\n\n", strings.Join(cols, " · ")))

			if d.HasDrillDown {
				b.WriteString("**Drill-down:** yes - a row's **View Details** opens the transactions behind it.\n\n")
			} else {
				b.WriteString("**Drill-down:** no.\n\n")
			}
		}
	}
	return b.String()
}

func permissionMatrixDoc(stamp, connStr, tenant, environment string) (string, error) {
	conn, err := sql.Open("postgres", connStr)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	rows, err := conn.QueryContext(ctx, `SELECT role, doctype_name, allow_read, allow_create, allow_update, allow_delete
	                            FROM `+pq.QuoteIdentifier(tenant)+`.role_permissions ORDER BY doctype_name, role`)
	if err != nil {
		return "", err
	}
	defer rows.Close()

	type grant struct{ read, create, update, del bool }
	matrix := map[string]map[string]grant{} // doctype -> role -> grant
	roleSet := map[string]bool{}
	for rows.Next() {
		var role, doctype string
		var g grant
		if err := rows.Scan(&role, &doctype, &g.read, &g.create, &g.update, &g.del); err != nil {
			return "", err
		}
		if matrix[doctype] == nil {
			matrix[doctype] = map[string]grant{}
		}
		matrix[doctype][role] = g
		roleSet[role] = true
	}

	if err := rows.Err(); err != nil {
		return "", err
	}
	roles := make([]string, 0, len(roleSet))
	for r := range roleSet {
		roles = append(roles, r)
	}
	sort.Strings(roles)

	doctypes := make([]string, 0, len(matrix))
	for d := range matrix {
		doctypes = append(doctypes, d)
	}
	sort.Strings(doctypes)

	var b strings.Builder
	b.WriteString(generatedHeader(
		"Permission Matrix",
		stamp,
		"the tenant's own `role_permissions` table",
		"`go run ./cmd/gendocs -db <connection> -tenant <schema> -environment <label> -out <evidence-root>`"))

	b.WriteString(fmt.Sprintf("Historical grant snapshot only; not an effective authorization policy.\n"+
		"Environment: "+environment+"; schema: "+tenant+". Route, scope, field and workflow controls also apply.\n\n"+
		"What each role was granted at capture time:\n"+
		"grants: **%d record types across %d roles.**\n\n"+
		"Only roles represented in this table are listed. Absence is not evidence of\n"+
		"the effective result of route, scope, field, tenant or workflow authorization.\n\n"+
		"Legend: **R** read - **C** create - **U** update - **D** delete - `-` none\n\n"+
		"An administrator changes any of this on **Settings -> Roles** (ADMIN_SOP §A.2).\n"+
		"Verify the effective permission through the relevant API and role workflow\n"+
		"before using this snapshot as migration evidence.\n\n",
		len(doctypes), len(roles)))

	b.WriteString("| Record type |")
	for _, r := range roles {
		b.WriteString(" " + r + " |")
	}
	b.WriteString("\n|---|")
	for range roles {
		b.WriteString("---|")
	}
	b.WriteString("\n")

	for _, d := range doctypes {
		b.WriteString("| **" + d + "** |")
		for _, r := range roles {
			g, ok := matrix[d][r]
			if !ok {
				b.WriteString(" - |")
				continue
			}
			var flags []string
			if g.read {
				flags = append(flags, "R")
			}
			if g.create {
				flags = append(flags, "C")
			}
			if g.update {
				flags = append(flags, "U")
			}
			if g.del {
				flags = append(flags, "D")
			}
			if len(flags) == 0 {
				b.WriteString(" - |")
				continue
			}
			b.WriteString(" " + strings.Join(flags, " ") + " |")
		}
		b.WriteString("\n")
	}
	return b.String(), nil
}

func sortedKeys[T any](m map[string][]T) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// cell makes a value safe to drop into a Markdown table cell.
func cell(s string) string {
	s = strings.ReplaceAll(s, "|", "\\|")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.TrimSpace(s)
	if s == "" {
		return "-"
	}
	return s
}

// anchor mirrors GitHub's heading-anchor rules closely enough for the
// contents links in these files.
func anchor(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ', r == '-':
			b.WriteRune('-')
		}
	}
	return b.String()
}
