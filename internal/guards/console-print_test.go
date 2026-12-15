package guards

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Quiet mode prints nothing. The CLI writes to the terminal
// directly only through consolef/consoleln/console (cli/interactive.go),
// which check quiet mode; a bare fmt.Print* elsewhere in cli/ would print lists
// and file contents in -q runs (as `-q instance settings config list` did).
func TestCLIPrintsOnlyThroughQuietAwareHelpers(t *testing.T) {
	direct := regexp.MustCompile(`\bfmt\.Print(f|ln)?\(`)
	files, err := filepath.Glob("../../cli/*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no cli sources found: %v", err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(data), "\n") {
			if !direct.MatchString(line) {
				continue
			}
			if filepath.Base(f) == "interactive.go" {
				continue // the helpers themselves
			}
			t.Errorf("%s:%d prints with fmt.Print*, which ignores -q; use consolef/consoleln/console: %s", filepath.Base(f), i+1, strings.TrimSpace(line))
		}
	}
}
