package securityscan

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// Item 496.14: a `for rows.Next()` loop ends early when the read breaks off
// (a statement timeout, a dropped connection), and only rows.Err() says so.
// Without the check a report total, a list or a job's batch is silently
// short. Every loop over rows from a Query call must have its rows.Err()
// checked in the same function: return the error, or log it where the
// function has no error to return.
//
// rowsErrWaiting holds the files another session was editing when the sweep
// ran; the list may only shrink: add the check, then remove the line.
var rowsErrWaiting = map[string]int{
	"engines/api_access_extras.go": 3,
	"engines/assets.go":            1,
	"engines/tenant_reset.go":      1,
}

// rowsLoop is one `for X.Next()` loop over rows from X, err := ...Query...(...).
type rowsLoop struct {
	File, Func string
	Line       int
	Checked    bool
}

func scanRowsLoops(root string) ([]rowsLoop, error) {
	var out []rowsLoop
	for _, dir := range []string{"engines", "internal", "db", "cmd"} {
		err := filepath.Walk(filepath.Join(root, dir), func(p string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return nil
			}
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, p, nil, 0)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, p)
			out = append(out, rowsLoopsIn(fset, f, filepath.ToSlash(rel))...)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func rowsLoopsIn(fset *token.FileSet, f *ast.File, rel string) []rowsLoop {
	var out []rowsLoop
	var visit func(name string, body *ast.BlockStmt)
	visit = func(name string, body *ast.BlockStmt) {
		if body == nil {
			return
		}
		fromQuery := map[string]bool{}
		errCalled := map[string]bool{}
		var loops []*ast.ForStmt
		ast.Inspect(body, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.FuncLit:
				visit(name+".func", x.Body)
				return false
			case *ast.AssignStmt:
				for _, rhs := range x.Rhs {
					call, ok := rhs.(*ast.CallExpr)
					if !ok {
						continue
					}
					sel, ok := call.Fun.(*ast.SelectorExpr)
					if !ok || !strings.HasPrefix(sel.Sel.Name, "Query") || strings.HasPrefix(sel.Sel.Name, "QueryRow") {
						continue
					}
					if id, ok := x.Lhs[0].(*ast.Ident); ok {
						fromQuery[id.Name] = true
					}
				}
			case *ast.CallExpr:
				if sel, ok := x.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Err" {
					if id, ok := sel.X.(*ast.Ident); ok {
						errCalled[id.Name] = true
					}
				}
			case *ast.ForStmt:
				if call, ok := x.Cond.(*ast.CallExpr); ok {
					if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Next" {
						if _, ok := sel.X.(*ast.Ident); ok {
							loops = append(loops, x)
						}
					}
				}
			}
			return true
		})
		for _, l := range loops {
			v := l.Cond.(*ast.CallExpr).Fun.(*ast.SelectorExpr).X.(*ast.Ident).Name
			if fromQuery[v] {
				out = append(out, rowsLoop{File: rel, Func: name, Line: fset.Position(l.Pos()).Line, Checked: errCalled[v]})
			}
		}
	}
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok {
			visit(fd.Name.Name, fd.Body)
			continue
		}
		ast.Inspect(d, func(n ast.Node) bool {
			if fl, ok := n.(*ast.FuncLit); ok {
				visit("func", fl.Body)
				return false
			}
			return true
		})
	}
	return out
}

func TestEveryRowsLoopChecksErr(t *testing.T) {
	loops, err := scanRowsLoops(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(loops) < 500 {
		t.Fatalf("found only %d rows loops - the scanner has stopped seeing them", len(loops))
	}
	open := map[string][]rowsLoop{}
	for _, l := range loops {
		if !l.Checked {
			open[l.File] = append(open[l.File], l)
		}
	}
	var problems []string
	for file, ls := range open {
		waiting, ok := rowsErrWaiting[file]
		switch {
		case !ok || len(ls) > waiting:
			var where []string
			for _, l := range ls {
				where = append(where, fmt.Sprintf("%s:%d %s", l.File, l.Line, l.Func))
			}
			problems = append(problems, fmt.Sprintf("  NEW   rows loop with no rows.Err() check after it (return or log the error): %s", strings.Join(where, ", ")))
		case len(ls) < waiting:
			problems = append(problems, fmt.Sprintf("  STALE %s: %d waiting, %d listed - lower the count", file, len(ls), waiting))
		}
	}
	for file := range rowsErrWaiting {
		if len(open[file]) == 0 {
			problems = append(problems, fmt.Sprintf("  GONE  %s has no unchecked loop any more - remove its line", file))
		}
	}
	if len(problems) > 0 {
		sort.Strings(problems)
		t.Fatalf("rows.Err() check (496.14):\n%s", strings.Join(problems, "\n"))
	}
}

// The scanner must see the shapes it guards and leave the others alone.
func TestRowsLoopScannerShapes(t *testing.T) {
	src := `package x
func a() error {
	rows, err := db.Query("q")
	if err != nil { return err }
	for rows.Next() {}
	return rows.Err()
}
func b() {
	rows, _ := db.QueryContext(ctx, "q")
	for rows.Next() {}
}
func c() {
	r := db.QueryRow("q")
	for it.Next() {}
	_ = r
}
func d() {
	go func() {
		rs, _ := tx.Query("q")
		for rs.Next() {}
		if err := rs.Err(); err != nil { log.Print(err) }
	}()
}`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, l := range rowsLoopsIn(fset, f, "x.go") {
		got[l.Func] = l.Checked
	}
	want := map[string]bool{"a": true, "b": false, "d.func": true}
	if len(got) != len(want) {
		t.Fatalf("loops seen %v, want %v", got, want)
	}
	for k, v := range want {
		if c, ok := got[k]; !ok || c != v {
			t.Errorf("%s: seen %v checked %v, want checked %v", k, ok, c, v)
		}
	}
}
