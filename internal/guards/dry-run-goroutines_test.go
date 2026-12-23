package guards

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// plainGoStatementsInCore are the `go` statements in engine that may stay
// plain: none of them runs code that asks DryRun.
var plainGoStatementsInCore = map[string]int{
	"engine/telemetry.go":            2, // the monthly report at the start of a command (Windows), and waiting for it
	"engine/backup/psql-restrict.go": 1, // copies a dump stream line by line
	"engine/backup/rdkit-mols.go":    1, // copies a dump stream line by line
	"core/dry-run-scope.go":          2, // core.Go itself
	"core/terminal-output_unix.go":   2, // the size of a terminal, and copying what a command draws on it
}

// A dashboard request with ?dry-run=true runs dry on its own goroutine
// (core.RunDry). A goroutine that core code starts with a plain `go`
// runs for real even then; core starts them with core.Go, which keeps
// the dry run. A plain one is fine only when it can't change anything: add
// it to plainGoStatementsInCore with the reason.
func TestCoreStartsGoroutinesThatKeepTheDryRun(t *testing.T) {
	found := map[string]int{}
	for _, dir := range append(guardedDirs(t), "../../core") {
		if p := filepath.ToSlash(dir); !strings.HasPrefix(p, "../../engine") && p != "../../core" {
			continue
		}
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range files {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			rel := strings.TrimPrefix(filepath.ToSlash(path), "../../")
			ast.Inspect(f, func(n ast.Node) bool {
				if _, ok := n.(*ast.GoStmt); ok {
					found[rel]++
				}
				return true
			})
		}
	}
	for file, n := range found {
		if n > plainGoStatementsInCore[file] {
			t.Errorf("%s has %d `go` statement(s), %d allowed: start the goroutine with core.Go so a dry run of the dashboard stays dry there, or add it to plainGoStatementsInCore with why it changes nothing", file, n, plainGoStatementsInCore[file])
		}
	}
}
