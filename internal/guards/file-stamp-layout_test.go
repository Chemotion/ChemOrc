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

// layoutCharacters is what a time layout with a two-digit year looks like:
// only layout characters, starting with the year "06" or holding "0601"
// (year then month).
var layoutCharacters = regexp.MustCompile(`^[0-9T:./ _-]+$`)

func twoDigitYearLayout(value string) bool {
	if !layoutCharacters.MatchString(value) {
		return false
	}
	value = strings.ReplaceAll(value, "2006", "") // a four-digit year, whose "06" is no two-digit one
	return strings.HasPrefix(value, "06") || strings.Contains(value, "0601")
}

// TestNoTwoDigitYearLayouts guards the rule that every date or time in a
// file or folder name has a four-digit year (core.FileStampLayout): no Go
// code outside core/constants.go writes or reads a time with a two-digit-year
// layout. The layouts of files that chemCLI 0.2 wrote are constants of their
// own in core/constants.go.
func TestNoTwoDigitYearLayouts(t *testing.T) {
	dirs := append(guardedDirs(t), "../../core", "../../tools")
	err := filepath.WalkDir("../../tools", func(path string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() && path != "../../tools" {
			dirs = append(dirs, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, dir := range dirs {
		if seen[dir] {
			continue
		}
		seen[dir] = true
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range files {
			if filepath.ToSlash(filepath.Clean(path)) == "../../core/constants.go" {
				continue
			}
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(f, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				if value, err := strconv.Unquote(lit.Value); err == nil && twoDigitYearLayout(value) {
					t.Errorf("%s: %q looks like a time layout with a two-digit year - use core.FileStampLayout (or a chemCLI layout constant of core/constants.go)", fset.Position(lit.Pos()), value)
				}
				return true
			})
		}
	}
}

func TestTwoDigitYearLayoutDetection(t *testing.T) {
	for value, want := range map[string]bool{
		"060102-150405": true, "060102150405": true, "060102-1504": true, "010601": true,
		"20060102-150405": false, "2006-01-02": false, "2006-01-02 15:04": false, "": false, "06abc": false, "backup": false,
	} {
		if got := twoDigitYearLayout(value); got != want {
			t.Errorf("twoDigitYearLayout(%q) = %v, want %v", value, got, want)
		}
	}
}
