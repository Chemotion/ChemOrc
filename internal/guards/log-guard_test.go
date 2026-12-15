package guards

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The logging rules a guard test can check (developer guide, "Logging
// conventions"):
//   - typed fields only: no .Interface(, .Any( or .Fields( with a map on a
//     zerolog event or context — reflection can dump whole structs, secrets
//     included;
//   - never zerolog's .Fatal() (calls os.Exit) or .Panic() (panics outside
//     chemOrc's recover model) — use core.Fatal / logFatal;
//   - an error passed to toError / fmt.Errorf is wrapped with %w, not
//     flattened with %v or %s, so errors.Is/As keep working.

// zerologRoots are the names a zerolog chain starts from in chemOrc.
var zerologRoots = map[string]bool{"ZLog": true, "ZBoth": true, "zerolog": true, "logger": true, "log": true}

// zerologChainMethods are methods that only a zerolog logger/event/context
// chain has (in this code base); a call after one of them is on zerolog.
var zerologChainMethods = map[string]bool{
	"Trace": true, "Debug": true, "Info": true, "Warn": true, "Err": true,
	"WithLevel": true, "With": true, "Str": true, "Int": true, "Bool": true,
	"Dur": true, "Ctx": true, "Hook": true, "Level": true, "Timestamp": true,
}

// onZerolog reports whether expr (the receiver of a call) is a zerolog
// chain: rooted in a zerolog name, or passing through a zerolog-only method.
func onZerolog(expr ast.Expr) bool {
	for {
		switch e := expr.(type) {
		case *ast.CallExpr:
			if sel, ok := e.Fun.(*ast.SelectorExpr); ok {
				if zerologChainMethods[sel.Sel.Name] || (sel.Sel.Name == "Error" && len(e.Args) == 0 && onZerolog(sel.X)) {
					return true
				}
				expr = sel.X
				continue
			}
			return false
		case *ast.SelectorExpr:
			if zerologRoots[e.Sel.Name] {
				return true
			}
			expr = e.X
		case *ast.Ident:
			return zerologRoots[e.Name]
		case *ast.ParenExpr:
			expr = e.X
		default:
			return false
		}
	}
}

// errorLooking reports whether expr looks like an error value: a name like
// err, errFoo or fooErr, or such a value's .Error().
var errName = regexp.MustCompile(`^(err|Err)[A-Z0-9_]?|Err$|^e$`)

func errorLooking(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.Ident:
		return errName.MatchString(e.Name)
	case *ast.SelectorExpr:
		return errName.MatchString(e.Sel.Name) && !strings.HasPrefix(e.Sel.Name, "Err") || e.Sel.Name == "err"
	case *ast.CallExpr:
		if sel, ok := e.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Error" && len(e.Args) == 0 {
			return errorLooking(sel.X)
		}
	}
	return false
}

// formatVerbs returns the verb letter of each argument-consuming directive
// in a printf format.
func formatVerbs(format string) []rune {
	var verbs []rune
	runes := []rune(format)
	for i := 0; i < len(runes); i++ {
		if runes[i] != '%' {
			continue
		}
		i++
		for i < len(runes) && strings.ContainsRune("+-# 0123456789.[]*", runes[i]) {
			if runes[i] == '*' {
				verbs = append(verbs, '*')
			}
			i++
		}
		if i < len(runes) && runes[i] != '%' {
			verbs = append(verbs, runes[i])
		}
	}
	return verbs
}

// logGuardViolations lists the breaches of the logging rules in one source
// file.
func logGuardViolations(path string, src []byte) ([]string, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var found []string
	report := func(n ast.Node, what string) {
		found = append(found, fset.Position(n.Pos()).String()+": "+what)
	}
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		switch fun := call.Fun.(type) {
		case *ast.SelectorExpr:
			name := fun.Sel.Name
			switch {
			case (name == "Interface" || name == "Any") && onZerolog(fun.X):
				report(call, "."+name+"( on a zerolog event: use a typed field")
			case name == "Fields" && onZerolog(fun.X) && !sliceLiteral(call):
				report(call, ".Fields( with a map: use typed fields")
			case (name == "Fatal" || name == "Panic") && len(call.Args) == 0 && onZerolog(fun.X):
				report(call, "zerolog ."+name+"(): use core.Fatal / logFatal")
			case name == "Errorf" && isIdent(fun.X, "fmt"), name == "ToError" && isIdent(fun.X, "core"):
				checkWrap(call, report)
			}
		case *ast.Ident:
			if fun.Name == "toError" || fun.Name == "ToError" {
				checkWrap(call, report)
			}
		}
		return true
	})
	return found, nil
}

func isIdent(expr ast.Expr, name string) bool {
	id, ok := expr.(*ast.Ident)
	return ok && id.Name == name
}

func sliceLiteral(call *ast.CallExpr) bool {
	if len(call.Args) != 1 {
		return false
	}
	lit, ok := call.Args[0].(*ast.CompositeLit)
	if !ok {
		return false
	}
	_, isArray := lit.Type.(*ast.ArrayType)
	return isArray
}

// checkWrap reports an error formatted with %v or %s by toError/fmt.Errorf.
func checkWrap(call *ast.CallExpr, report func(ast.Node, string)) {
	if len(call.Args) < 2 {
		return
	}
	lit, ok := call.Args[0].(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return
	}
	format, err := strconv.Unquote(lit.Value)
	if err != nil {
		return
	}
	for i, verb := range formatVerbs(format) {
		if i+1 >= len(call.Args) {
			break
		}
		if (verb == 'v' || verb == 's') && errorLooking(call.Args[i+1]) {
			report(call.Args[i+1], "error formatted with %"+string(verb)+": wrap it with %w")
		}
	}
}

func TestLoggingConventions(t *testing.T) {
	for _, dir := range append(guardedDirs(t), "../../core") {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range files {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			found, err := logGuardViolations(path, src)
			if err != nil {
				t.Fatal(err)
			}
			for _, v := range found {
				t.Error(v)
			}
		}
	}
}

// The guard must catch each banned form; a guard that matches nothing would
// pass forever.
func TestLoggingConventionsCatchPlantedCalls(t *testing.T) {
	planted := map[string]string{
		"Interface":           `ZLog.Info().Interface("conf", conf).Msg("x")`,
		"Any":                 `core.ZBoth.Warn().Any("conf", conf).Msg("x")`,
		"Fields map":          `ZLog.Info().Fields(map[string]any{"a": 1}).Msg("x")`,
		"Fields var":          `ZLog.Debug().Fields(m).Msg("x")`,
		"context Interface":   `logger := ZLog.With().Interface("conf", conf).Logger()`,
		"Fatal":               `ZLog.Fatal().Msg("x")`,
		"Panic":               `core.ZBoth.Panic().Msg("x")`,
		"Fatal on WithLevel":  `ZLog.WithLevel(lvl).Str("a", "b").Fatal()`,
		"toError %v":          `return toError("compose up failed: %v", err)`,
		"toError %s Error()":  `return toError("removal failed because: %s", errRm.Error())`,
		"fmt.Errorf %v later": `return fmt.Errorf("copy %s to %s: %v", a, b, errCopy)`,
		"core.ToError %v":     `return core.ToError("copy failed: %v", err)`,
		"ToError %s":          `return ToError("copy failed: %s", err)`,
	}
	for name, stmt := range planted {
		src := "package p\nfunc f() error {\n" + stmt + "\nreturn nil\n}\n"
		found, err := logGuardViolations(name+".go", []byte(src))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(found) != 1 {
			t.Errorf("%s: %d findings, want 1: %v", name, len(found), found)
		}
	}
	allowed := []string{
		`ZLog.Info().Str("a", "b").Err(err).Msg("x")`,
		`ZLog.Info().Fields([]any{"a", 1}).Msg("x")`,
		`return toError("compose up failed: %w", err)`,
		`return toError("%w (waited %s)", ErrOpsLocked, wait)`,
		`t.Fatal()`,
		`return toError("output: %s", out)`,
	}
	for _, stmt := range allowed {
		src := "package p\nfunc f() error {\n" + stmt + "\nreturn nil\n}\n"
		if found, _ := logGuardViolations("ok.go", []byte(src)); len(found) != 0 {
			t.Errorf("%q flagged: %v", stmt, found)
		}
	}
}
