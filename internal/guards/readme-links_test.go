package guards

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// README.md is also copied, as it is, to the Chemotion documentation site,
// where a link relative to this repository leads nowhere. So every link in
// it is absolute, and every link into this repository names a file that
// exists here.
func TestReadmeLinksAreAbsoluteAndExist(t *testing.T) {
	data, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	link := regexp.MustCompile(`\]\(([^)\s]+)\)|(?:src|href)="([^"]+)"`)
	intoRepo := regexp.MustCompile(`^https://(?:github\.com/Chemotion/chemOrc/(?:blob|tree)/main|raw\.githubusercontent\.com/Chemotion/chemOrc/main)/([^#?]+)`)
	for _, m := range link.FindAllStringSubmatch(string(data), -1) {
		target := m[1] + m[2]
		switch {
		case strings.HasPrefix(target, "#"):
			continue // a heading of the README itself
		case !strings.HasPrefix(target, "https://") && !strings.HasPrefix(target, "http://") && !strings.HasPrefix(target, "mailto:"):
			t.Errorf("README.md links to %q: use the absolute GitHub address, the README is also published elsewhere", target)
			continue
		}
		if r := intoRepo.FindStringSubmatch(target); r != nil {
			if _, err := os.Stat(filepath.Join("../..", filepath.FromSlash(r[1]))); err != nil {
				t.Errorf("README.md links to %s, but %s is not in the repository", target, r[1])
			}
		}
	}
}
