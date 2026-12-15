package guards

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// docs/ is also published as a GitHub Pages site, whose generator (Jekyll)
// reads {{ … }} and {% … %} as its own template tags, even in code, and
// drops what it can't evaluate without a word. A Docker or Go template in
// the docs has to be written without them.
func TestDocsHaveNoTemplateBraces(t *testing.T) {
	err := filepath.WalkDir("../../docs", func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".md") {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(data), "\n") {
			if strings.Contains(line, "{{") || strings.Contains(line, "{%") {
				t.Errorf("%s:%d has a template tag the docs site would swallow: %s", path, i+1, strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
