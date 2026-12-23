package guards

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// docsPages lists every page below docs/ except the generated command
// reference (docs/cli/chemOrc*.md).
func docsPages(t *testing.T, root string) []string {
	t.Helper()
	var pages []string
	err := filepath.WalkDir(filepath.Join(root, "docs"), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".md") {
			return err
		}
		if filepath.Base(filepath.Dir(path)) == "cli" && strings.HasPrefix(d.Name(), "chemOrc") {
			return nil
		}
		pages = append(pages, path)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) < 10 {
		t.Fatalf("only %d pages found below docs/: the search is broken", len(pages))
	}
	return pages
}

// proseLines blanks the lines inside code fences, so line numbers stay.
func proseLines(text string) []string {
	lines := strings.Split(text, "\n")
	fence := ""
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		switch {
		case fence == "" && (strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~")):
			fence = trimmed[:3]
			lines[i] = ""
		case fence != "":
			if strings.HasPrefix(trimmed, fence) {
				fence = ""
			}
			lines[i] = ""
		}
	}
	return lines
}

var (
	mdLink     = regexp.MustCompile(`\]\(<?([^)\s>]+)>?(?:\s+"[^"]*")?\)`)
	mdHeading  = regexp.MustCompile(`^#{1,6}\s+(.+?)\s*#*$`)
	mdAnchorID = regexp.MustCompile(`<a (?:id|name)="([^"]+)"`)
	notInSlug  = regexp.MustCompile(`[^\p{L}\p{N}_ -]`)
)

// anchorsOf returns the anchors GitHub gives a page's headings.
func anchorsOf(text string) map[string]bool {
	anchors, seen := map[string]bool{}, map[string]int{}
	for _, line := range proseLines(text) {
		for _, m := range mdAnchorID.FindAllStringSubmatch(line, -1) {
			anchors[m[1]] = true
		}
		m := mdHeading.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		title := regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`).ReplaceAllString(m[1], "$1")
		slug := strings.ReplaceAll(notInSlug.ReplaceAllString(strings.ToLower(title), ""), " ", "-")
		if n := seen[slug]; n > 0 {
			anchors[slug+"-"+strconv.Itoa(n)] = true
		} else {
			anchors[slug] = true
		}
		seen[slug]++
	}
	return anchors
}

// Every link of a docs page to another file of the repository names a file
// that exists, and an anchor that is a heading there.
func TestDocsLinksLeadSomewhere(t *testing.T) {
	root := filepath.Join("..", "..")
	checked := 0
	for _, page := range append(docsPages(t, root), filepath.Join(root, "CHANGELOG.md")) {
		data, err := os.ReadFile(page)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range proseLines(string(data)) {
			for _, m := range mdLink.FindAllStringSubmatch(line, -1) {
				if strings.Contains(m[1], "://") || strings.HasPrefix(m[1], "mailto:") {
					continue
				}
				checked++
				path, anchor, _ := strings.Cut(m[1], "#")
				target := page
				if path != "" {
					target = filepath.Join(filepath.Dir(page), filepath.FromSlash(path))
				}
				content, err := os.ReadFile(target)
				if err != nil {
					if info, statErr := os.Stat(target); statErr != nil || !info.IsDir() {
						t.Errorf("%s:%d links to %s, which is not there", page, i+1, m[1])
					}
					continue
				}
				if anchor != "" && strings.HasSuffix(target, ".md") && !anchorsOf(string(content))[anchor] {
					t.Errorf("%s:%d links to %s, but that page has no such heading", page, i+1, m[1])
				}
			}
		}
	}
	if checked < 50 {
		t.Errorf("only %d links found in the docs: the search is broken", checked)
	}
}

func TestAnchorsOf(t *testing.T) {
	got := anchorsOf("# A `code` title, (it's) [here](x.md)\n## Same\n## Same\n```sh\n# not a heading\n```\n")
	for _, want := range []string{"a-code-title-its-here", "same", "same-1"} {
		if !got[want] {
			t.Errorf("no anchor %q in %v", want, got)
		}
	}
	if len(got) != 3 {
		t.Errorf("unexpected anchors: %v", got)
	}
}
