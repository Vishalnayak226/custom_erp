package main

import (
	"fmt"
	"go/ast"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"wholeops_erp/internal/server"
)

// 370.16: the page inventory doubles as the screen-to-test index. For each
// route it adds the business command - the engines functions its handler
// calls, through one server helper, leaving out the shared helpers most
// handlers call - and the test files that reach it: a server test that names
// its path or its handler, or an engines test that calls its command. A
// developer adding a regression looks up the screen and finds the file to
// add it to; a route no test reaches says so.

type regressionIndex struct {
	commands map[string][]string // route pattern -> engines commands, in source order
	tests    map[string][]string // route pattern -> test files, server tests first
}

var (
	handlerName  = regexp.MustCompile(`\bhandle[A-Z][A-Za-z0-9_]*\b`)
	exportedCall = regexp.MustCompile(`\b([A-Z][A-Za-z0-9_]*)\(`)
)

// sharedHelperHandlers: an engines function called by more handlers than
// this is plumbing (settings, audit, ids, scopes), not a command.
const sharedHelperHandlers = 25

func buildRegressionIndex(root string, routes []server.RouteAccess) regressionIndex {
	ix := regressionIndex{commands: map[string][]string{}, tests: map[string][]string{}}
	serverFuncs := parseFuncs(filepath.Join(root, "internal", "server"))
	calls := map[string][]string{}
	callers := map[string]int{}
	for _, r := range routes {
		if _, done := calls[r.Handler]; done || r.Handler == "" {
			continue
		}
		var list []string
		seen, visited := map[string]bool{}, map[string]bool{}
		var walk func(name string, depth int)
		walk = func(name string, depth int) {
			fd := serverFuncs[name]
			if fd == nil || visited[name] {
				return
			}
			visited[name] = true
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				switch fn := call.Fun.(type) {
				case *ast.SelectorExpr:
					if pkg, ok := fn.X.(*ast.Ident); ok && pkg.Name == "engines" && !seen[fn.Sel.Name] {
						seen[fn.Sel.Name] = true
						list = append(list, fn.Sel.Name)
					}
				case *ast.Ident:
					if depth == 0 {
						walk(fn.Name, 1)
					}
				}
				return true
			})
		}
		walk(r.Handler, 0)
		calls[r.Handler] = list
		for _, c := range list {
			callers[c]++
		}
	}
	byHandler, byCommand := map[string][]string{}, map[string][]string{}
	for _, r := range routes {
		byHandler[r.Handler] = append(byHandler[r.Handler], r.Pattern)
		for _, c := range calls[r.Handler] {
			if callers[c] <= sharedHelperHandlers {
				ix.commands[r.Pattern] = append(ix.commands[r.Pattern], c)
				byCommand[c] = append(byCommand[c], r.Pattern)
			}
		}
	}

	seen := map[string]bool{}
	add := func(pattern, file string) {
		if !seen[pattern+"\x00"+file] {
			seen[pattern+"\x00"+file] = true
			ix.tests[pattern] = append(ix.tests[pattern], file)
		}
	}
	read := func(dir string, each func(rel, src string)) {
		files, _ := filepath.Glob(filepath.Join(root, dir, "*_test.go"))
		for _, f := range files {
			raw, err := os.ReadFile(f)
			if err == nil {
				each(filepath.ToSlash(filepath.Join(dir, filepath.Base(f))), string(raw))
			}
		}
	}
	read(filepath.Join("internal", "server"), func(rel, src string) {
		for _, call := range apiCalls(src) {
			for _, r := range matchRoutes(call, routes) {
				add(r.Pattern, rel)
			}
		}
		for _, h := range handlerName.FindAllString(src, -1) {
			for _, p := range byHandler[h] {
				add(p, rel)
			}
		}
	})
	read("engines", func(rel, src string) {
		for _, m := range exportedCall.FindAllStringSubmatch(src, -1) {
			for _, p := range byCommand[m[1]] {
				add(p, rel)
			}
		}
	})
	return ix
}

func (ix regressionIndex) commandCell(pattern string) string {
	list := ix.commands[pattern]
	switch {
	case len(list) == 0:
		return "-"
	case len(list) > 2:
		return fmt.Sprintf("`%s`, `%s` +%d", list[0], list[1], len(list)-2)
	}
	return "`" + strings.Join(list, "`, `") + "`"
}

func (ix regressionIndex) testsCell(pattern string) string {
	list := ix.tests[pattern]
	if len(list) == 0 {
		return "**none**"
	}
	s := "`" + list[0] + "`"
	if len(list) > 1 {
		s += fmt.Sprintf(" +%d", len(list)-1)
	}
	return s
}

// untested counts the routes no test file reaches.
func (ix regressionIndex) untested(routes []server.RouteAccess) int {
	n := 0
	for _, r := range routes {
		if len(ix.tests[r.Pattern]) == 0 {
			n++
		}
	}
	return n
}
