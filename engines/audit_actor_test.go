package engines

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// Item 406.4 (ask 406): a record change that does not say who made it shows
// in the Audit trail as "System". testdata/unnamed-document-updates.txt lists
// every such statement today, by file and function. This test fails when the
// code has one the list does not (name the person: set updated_by, or run it
// with SetAuditActorTx / execAsActor), and when the list has one the code no
// longer does (delete or lower that line). The list may only shrink: never
// add a line to make a new statement pass.
//
// A statement counts when a string literal in the function holds
// "UPDATE ... documents ... SET" without updated_by, and the function does not
// name an actor. A statement split across several literals is not seen.

const unnamedUpdatesList = "testdata/unnamed-document-updates.txt"

var documentUpdateSQL = regexp.MustCompile(`(?is)\bUPDATE\s+(\S*\.)?"?documents"?(\s+(AS\s+)?[a-z_]+)?\s+SET\b`)

// auditActorFuncs name the actor for every statement in the function that
// calls them.
var auditActorFuncs = map[string]bool{"SetAuditActorTx": true, "execAsActor": true}

func TestAuditUnnamedUpdatesOnlyShrink(t *testing.T) {
	got := scanUnnamedDocumentUpdates(t)
	if out := os.Getenv("UNNAMED_UPDATES_OUT"); out != "" {
		// For whoever shrinks the list: the scan as the file's lines, written
		// outside the tree (compare it, then delete the lines that went).
		keys := make([]string, 0, len(got))
		for k := range got {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var b strings.Builder
		for _, k := range keys {
			fmt.Fprintf(&b, "%s %d\n", k, got[k])
		}
		if err := os.WriteFile(out, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want := readUnnamedUpdatesList(t)
	for k, n := range got {
		if n > want[k] {
			t.Errorf("%s: %d record update(s) with no named actor (the list has %d). Set updated_by, or run it with SetAuditActorTx or execAsActor - never add it to %s", k, n, want[k], unnamedUpdatesList)
		}
	}
	for k, n := range want {
		if got[k] < n {
			t.Errorf("%s: the list has %d, the code now has %d - lower or delete its line in %s", k, n, got[k], unnamedUpdatesList)
		}
	}
	if len(got) == 0 {
		t.Fatalf("the scan found no record updates at all - it is broken")
	}
}

func readUnnamedUpdatesList(t *testing.T) map[string]int {
	t.Helper()
	raw, err := os.ReadFile(unnamedUpdatesList)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int{}
	for i, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		n, err := strconv.Atoi(f[len(f)-1])
		if len(f) != 3 || err != nil || n < 1 {
			t.Fatalf("%s:%d: want \"<file> <function> <count>\", got %q", unnamedUpdatesList, i+1, line)
		}
		key := f[0] + " " + f[1]
		if _, dup := out[key]; dup {
			t.Fatalf("%s:%d: %s listed twice", unnamedUpdatesList, i+1, key)
		}
		out[key] = n
	}
	return out
}

// scanUnnamedDocumentUpdates counts, per "<file> <function>", the record
// updates that name no actor in the server's code (engines, internal, db,
// cmd; tests left out).
func scanUnnamedDocumentUpdates(t *testing.T) map[string]int {
	t.Helper()
	out := map[string]int{}
	fset := token.NewFileSet()
	for _, root := range []string{".", "../internal", "../db", "../cmd"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if path != root && (root == "." || d.Name() == "testdata" || strings.HasPrefix(d.Name(), ".")) {
					return filepath.SkipDir // engines is one package; no fixtures
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			f, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			rel := filepath.ToSlash(path)
			if root == "." {
				rel = "engines/" + rel
			} else {
				rel = strings.TrimPrefix(rel, "../")
			}
			for _, decl := range f.Decls {
				name, named := "(package)", false
				if fd, ok := decl.(*ast.FuncDecl); ok {
					name = fd.Name.Name
					if fd.Recv != nil && len(fd.Recv.List) > 0 {
						name = receiverTypeName(fd.Recv.List[0].Type) + "." + name
					}
					named = callsAuditActor(fd)
				}
				if named {
					continue
				}
				ast.Inspect(decl, func(n ast.Node) bool {
					lit, ok := n.(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						return true
					}
					s, err := strconv.Unquote(lit.Value)
					if err == nil && documentUpdateSQL.MatchString(s) && !strings.Contains(s, "updated_by") {
						out[rel+" "+name]++
					}
					return true
				})
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func receiverTypeName(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.StarExpr:
		return receiverTypeName(v.X)
	case *ast.IndexExpr:
		return receiverTypeName(v.X)
	case *ast.IndexListExpr:
		return receiverTypeName(v.X)
	case *ast.Ident:
		return v.Name
	}
	return "?"
}

func callsAuditActor(fd *ast.FuncDecl) bool {
	found := false
	ast.Inspect(fd, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return !found
		}
		switch fn := call.Fun.(type) {
		case *ast.Ident:
			found = found || auditActorFuncs[fn.Name]
		case *ast.SelectorExpr:
			found = found || auditActorFuncs[fn.Sel.Name]
		}
		return !found
	})
	return found
}

// The record types whose making and changing the documents trigger does not
// log (406.5) are the ones the Activity and Audit trail reports leave out as
// bookkeeping: the migration's two lists and activityNoise stay one list.
// ReportExportJob is the one difference: asking for an export is logged (the
// Audit trail's "Exported"), its progress is not. It reads the trigger's
// newest definition (502.1 hides secret fields); a later migration that
// replaces the function again moves this path to itself.
func TestAuditLogTypesMatchTheTrigger(t *testing.T) {
	raw, err := os.ReadFile("../db/migrations/migrations_stage502_1_audit_hides_secrets.sql")
	if err != nil {
		t.Fatal(err)
	}
	lists := regexp.MustCompile(`(?s)doctype = ANY \(ARRAY\[(.*?)\]\)`).FindAllStringSubmatch(string(raw), -1)
	if len(lists) != 2 {
		t.Fatalf("want the trigger's create and update skip lists, found %d", len(lists))
	}
	parse := func(s string) map[string]bool {
		out := map[string]bool{}
		for _, m := range regexp.MustCompile(`'([A-Za-z]+)'`).FindAllStringSubmatch(s, -1) {
			out[m[1]] = true
		}
		return out
	}
	create, update := parse(lists[0][1]), parse(lists[1][1])
	wantCreate := map[string]bool{}
	for d := range activityNoise {
		if d != "ReportExportJob" {
			wantCreate[d] = true
		}
	}
	same := func(label string, got, want map[string]bool) {
		for d := range want {
			if !got[d] {
				t.Errorf("%s: %s is bookkeeping in activityNoise but the trigger logs it", label, d)
			}
		}
		for d := range got {
			if !want[d] {
				t.Errorf("%s: the trigger skips %s, which activityNoise does not list", label, d)
			}
		}
	}
	same("create", create, wantCreate)
	same("update", update, activityNoise)
}
