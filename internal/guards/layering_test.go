package guards

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const modulePath = "github.com/Chemotion/chemOrc"

// layers ranks chemOrc's packages from the bottom up. A package (with everything
// under its folder, unless a deeper entry claims it) may import packages of a
// lower layer and of its own layer entry, never one above. To add a package
// between engine and engine, give it a rank between theirs.
var layers = []struct {
	dir  string // relative to the module root
	rank int
}{
	{"core", 0},
	{"engine/patchfeed", 10},
	{"engine/config", 50},
	{"engine/webtool", 55},
	{"engine/dozzle", 60},
	{"engine/goaccess", 60},
	{"engine/glances", 60},
	{"engine/compose", 70},
	{"engine/backup", 80},
	{"engine/patch", 90},
	{"engine/proxy", 85},
	{"engine/parcel", 95},
	{"engine/signin", 96},
	{"engine/takeover", 96},
	{"engine/history", 50},
	{"engine/alerts", 55},
	{"engine", 100},
	{"api", 200},
	{"cli", 300},
}

// layerOf is the layer entry whose folder is the longest prefix of dir.
func layerOf(dir string) (entry string, rank int, ok bool) {
	for _, l := range layers {
		if (dir == l.dir || strings.HasPrefix(dir, l.dir+"/")) && len(l.dir) > len(entry) {
			entry, rank, ok = l.dir, l.rank, true
		}
	}
	return entry, rank, ok
}

// layerViolation says why a file in dir (relative to the module root) may not
// import importPath, or "" if it may. Imports from outside the module are free;
// files in folders without a layer are not checked.
func layerViolation(dir, importPath string) string {
	entry, rank, ok := layerOf(dir)
	if !ok || (importPath != modulePath && !strings.HasPrefix(importPath, modulePath+"/")) {
		return ""
	}
	target := strings.TrimPrefix(strings.TrimPrefix(importPath, modulePath), "/")
	tEntry, tRank, ok := layerOf(target)
	if !ok {
		return importPath + " has no layer: add it to layers"
	}
	if tEntry != entry && tRank >= rank {
		return "layer " + entry + " imports " + importPath + " of layer " + tEntry + ": a package may only import layers below its own"
	}
	return ""
}

func TestPackageLayering(t *testing.T) {
	root := "../.."
	checked := 0
	// Walk only the layers' top folders: the module root also holds local, untracked folders
	// (backups/, instances/, …) that may be unreadable and never contain chemOrc's packages.
	tops := map[string]bool{}
	for _, l := range layers {
		tops[strings.SplitN(l.dir, "/", 2)[0]] = true
	}
	for top := range tops {
		walkLayer(t, root, filepath.Join(root, top), &checked)
	}
	if checked == 0 {
		t.Fatal("checked no Go files; the walk root is wrong")
	}
}

// walkLayer checks the imports of every Go file under dir against the layers.
func walkLayer(t *testing.T, root, dir string, checked *int) {
	t.Helper()
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name := d.Name(); path != dir && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "frontend" || name == "testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		rel, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if _, _, ok := layerOf(rel); !ok {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		*checked++
		for _, imp := range f.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			if why := layerViolation(rel, p); why != "" {
				t.Errorf("%s: %s", path, why)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPackageLayeringRules(t *testing.T) {
	cases := []struct {
		dir, imp string
		allowed  bool
	}{
		{"core", modulePath + "/engine", false},
		{"core", modulePath + "/cli", false},
		{"core", modulePath + "/api", false},
		{"core/coretest", modulePath + "/engine", false},
		{"core/coretest", modulePath + "/core", true},
		{"engine", modulePath + "/core", true},
		{"engine", modulePath + "/core/coretest", true},
		{"engine", modulePath + "/cli", false},
		{"cli", modulePath + "/engine", true},
		{"cli", modulePath + "/api", true},
		{"api", modulePath + "/cli", false},
		{"core", "github.com/rs/zerolog", true},
	}
	for _, c := range cases {
		if got := layerViolation(c.dir, c.imp) == ""; got != c.allowed {
			t.Errorf("%s importing %s: allowed=%t, want %t", c.dir, c.imp, got, c.allowed)
		}
	}
}

// TestCoretestOnlyInTests checks that the shared test helpers are imported
// only by _test.go files: production code must never depend on them.
func TestCoretestOnlyInTests(t *testing.T) {
	helpers := modulePath + "/core/coretest"
	root := "../.."
	checked := 0
	for _, top := range []string{"engine", "api", "cli"} {
		start := filepath.Join(root, top)
		err := filepath.WalkDir(start, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if name := d.Name(); path != start && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "frontend" || name == "testdata") {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			checked++
			for _, imp := range f.Imports {
				if p, _ := strconv.Unquote(imp.Path.Value); p == helpers {
					t.Errorf("%s: production code imports %s, which is for _test.go files only", path, helpers)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if checked == 0 {
		t.Fatal("checked no Go files; the walk root is wrong")
	}
}
