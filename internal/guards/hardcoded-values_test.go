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

// hardcodedValuePatterns flag string literals that should be a named
// constant in core/constants.go instead: container images, URLs with a real
// host name, and e-mail addresses. Only string literals are inspected
// (comments are free to mention anything), and URLs pointing at localhost
// or an IP, or built from a format verb like https://%s, don't match.
var hardcodedValuePatterns = []*regexp.Regexp{
	regexp.MustCompile(`https?://[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}`),
	regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}`),
	regexp.MustCompile(`\b(busybox|restic/restic|certbot/certbot|allinurl/goaccess|amir20/dozzle)\b`),
	regexp.MustCompile(`(^|[^/\w.-])(httpd|nginx|traefik|debian|alpine|postgres):[A-Za-z0-9]`),
	regexp.MustCompile(`:latest\b`),
	regexp.MustCompile(`image:\s*[A-Za-z0-9]`),
}

// hardcodedValueAllowlist holds the accepted exceptions: example addresses
// shown in prompts and help text, which are placeholders, not values
// chemOrc uses, and fake images of test fixtures.
var hardcodedValueAllowlist = []string{
	"eln.example.org",        // web-address prompt example (cli/instance-new-fresh.go, cli/system-maintain-parcel.go)
	"chemotion.example.org",  // remote web-address prompt example (cli/instance-new-duplicate-remote.go)
	"eln@example.org",        // example of a sender's address in the catalogue of the ELN's settings (engine/config/env-settings.go)
	"api.test.datacite.org",  // example of DataCite's test service in that catalogue
	"key@sentry.example.org", // example of a Sentry address in that catalogue
	"image: eln-test:4.0",    // fake ELN image in the compose fixture of coretest.DuplicateTestSetup
	"image: conv:1",          // fake converter image in coretest.SecretsTestCompose
	"image: complat/chemotion:eln-4.0.2\n    port: 4000", // chem_orc.yml of coretest.BaselineConfigYAML (a fixture, not a value chemOrc uses)
	"image: ptrxyz/chemotion:eln-2.1.0\n    port: 4100",  // the same fixture's second instance
}

// TestNoHardcodedValuesOutsideCoreGo guards the rule that image
// references, external URLs and default e-mails live as one named
// constant each in core/constants.go, not inline across engine/cli/api.
func TestNoHardcodedValuesOutsideCoreGo(t *testing.T) {
	for _, dir := range guardedDirs(t) {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range files {
			if strings.HasSuffix(path, "_test.go") || filepath.ToSlash(filepath.Clean(path)) == "../../core/constants.go" {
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
				value, err := strconv.Unquote(lit.Value)
				if err != nil {
					value = lit.Value
				}
				for _, allowed := range hardcodedValueAllowlist {
					value = strings.ReplaceAll(value, allowed, "")
				}
				for _, re := range hardcodedValuePatterns {
					if m := re.FindString(value); m != "" {
						t.Errorf("%s: literal contains %q - make it a named constant in core/constants.go (or extend the allowlist if it is a placeholder)", fset.Position(lit.Pos()), m)
					}
				}
				return true
			})
		}
	}
}

// guardedDirs lists the folders the source guards scan: engine and every
// package below it (found by walking, so a new package is covered without
// editing the guards), then cli and api.
func guardedDirs(t *testing.T) []string {
	t.Helper()
	var dirs []string
	err := filepath.WalkDir("../../engine", func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		if name := d.Name(); path != "../../engine" && (strings.HasPrefix(name, ".") || name == "testdata") {
			return filepath.SkipDir
		}
		dirs = append(dirs, path)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(dirs) < 10 {
		t.Fatalf("found only %d folders under ../engine: %v", len(dirs), dirs)
	}
	return append(dirs, "../../cli", "../../api")
}
