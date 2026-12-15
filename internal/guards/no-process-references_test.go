package guards

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// processReference matches the ways a comment, test or document points at the
// working process instead of the code: a numbered plan item or stage, a
// dated "(user, 2026-...)" decision, a pointer to the private notes folder.
var processReference = regexp.MustCompile(`(?i)\b(plan|parity) items?\b|\bitems? [0-9]+[a-z]?\b|\bStage [0-9]|\(user[,:] ?(20|")|\buser decision\b|\bAI/[A-Za-z_]+\.md`)

// TestNoProcessReferences guards that code, tests and documents say what
// the code does, not how it came to be: no plan item or stage numbers, no
// "(user, date)" decisions and no pointers to the private notes. The
// changelog is exempt (released history), and so is this file.
func TestNoProcessReferences(t *testing.T) {
	root := filepath.Join("..", "..")
	skipDir := map[string]bool{".git": true, ".claude": true, "AI": true, "node_modules": true, "dist": true}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if os.IsNotExist(err) {
			return nil // another package's test put it there for a moment
		}
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		if d.IsDir() {
			if skipDir[d.Name()] || rel == filepath.Join("docs", "cli") {
				return filepath.SkipDir
			}
			return nil
		}
		switch filepath.Ext(path) {
		case ".go", ".svelte", ".js", ".md", ".yml", ".sh":
		default:
			return nil
		}
		if rel == "CHANGELOG.md" || rel == filepath.Join("internal", "guards", "no-process-references_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(src), "\n") {
			if processReference.MatchString(line) {
				t.Errorf("%s:%d points at the working process, not the code: %s", rel, i+1, strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
