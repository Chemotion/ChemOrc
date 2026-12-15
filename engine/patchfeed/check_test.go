package patchfeed

import (
	"fmt"
	"strings"
	"testing"
)

// tr is the trailer block of a patch: the keys in the order the format
// wants them, those left out when their value is "".
type tr struct {
	id, applies, fixedIn, severity, advisory, requires, supersedes, scope string
	version                                                               int
}

func (t tr) message() string {
	if t.version == 0 {
		t.version = 1
	}
	if t.applies == "" {
		t.applies = ">=4.0.0, <4.0.5"
	}
	if t.severity == "" {
		t.severity = "bugfix"
	}
	if t.scope == "" {
		t.scope = "global"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s v%d: Fix something\n\nWhat was wrong.\n\n", t.id, t.version)
	lines := [][2]string{{"Patch-Schema", "1"}, {"Patch-Id", t.id}, {"Patch-Version", fmt.Sprint(t.version)}, {"Applies-To", t.applies},
		{"Fixed-In", t.fixedIn}, {"Severity", t.severity}, {"Advisory", t.advisory}, {"Requires", t.requires}, {"Supersedes", t.supersedes},
		{"Migrations", "no"}, {"Requires-Restart", "yes"}, {"Scope", t.scope}}
	for _, kv := range lines {
		if kv[1] != "" {
			b.WriteString(kv[0] + ": " + kv[1] + "\n")
		}
	}
	return b.String()
}

// formatPatch is a `git format-patch` file of one commit with message,
// changing path.
func formatPatch(message, path string) []byte {
	subject, body, _ := strings.Cut(message, "\n\n")
	return []byte("From 0123456789abcdef0123456789abcdef01234567 Mon Sep 17 00:00:00 2001\n" +
		"From: Maintainer <maintainer@example.org>\nDate: Tue, 8 Dec 2026 10:00:00 +0000\n" +
		"Subject: [PATCH] " + subject + "\n\n" + strings.TrimRight(body, "\n") + "\n---\n" +
		" " + path + " | 1 +\n 1 file changed, 1 insertion(+)\n\n" +
		"diff --git a/" + path + " b/" + path + "\nindex 1111111..2222222 100644\n--- a/" + path + "\n+++ b/" + path + "\n" +
		"@@ -1 +1,2 @@\n line\n+fixed\n-- \n2.43.0\n\n")
}

func patchFile(t tr, path string) PatchFile {
	name := fmt.Sprintf("%s/v%d.patch", t.id, max(t.version, 1))
	return PatchFile{Name: name, Content: formatPatch(t.message(), path)}
}

func problemsText(ps []Problem) string {
	var lines []string
	for _, p := range ps {
		lines = append(lines, p.String())
	}
	return strings.Join(lines, "\n")
}

// A format-patch file gives its message and the paths it touches; what is
// not exactly one commit with a message is a problem, and so is a file that
// needs a new image.
func TestParsePatchFile(t *testing.T) {
	one := tr{id: "CP-2026-0001"}
	f := ParsePatchFile("CP-2026-0001/v1.patch", formatPatch(one.message(), "app/models/x.rb"))
	if len(f.Problems) != 0 || f.Commits != 1 || len(f.Paths) != 1 || f.Paths[0] != "app/models/x.rb" {
		t.Errorf("a valid file: %+v", f)
	}
	if got, want := NormalizeMessage(f.Message), NormalizeMessage(strings.TrimSpace(one.message())); got != want {
		t.Errorf("message %q, want %q", got, want)
	}
	if len(f.DependencyFiles()) != 0 {
		t.Errorf("dependency files of a plain patch: %v", f.DependencyFiles())
	}
	deps := ParsePatchFile("x", formatPatch(one.message(), "Gemfile.lock"))
	if got := deps.DependencyFiles(); len(got) != 1 || got[0] != "Gemfile.lock" {
		t.Errorf("a Gemfile change: %v", got)
	}

	twice := append(formatPatch(one.message(), "a.rb"), formatPatch(one.message(), "b.rb")...)
	for name, content := range map[string][]byte{
		"two commits":    twice,
		"empty":          nil,
		"no mail header": []byte("From 0123456789abcdef0123456789abcdef01234567 Mon Sep 17 00:00:00 2001\nSubject: x"),
		"no separator":   []byte(strings.Replace(string(formatPatch(one.message(), "a.rb")), "\n---\n", "\n", 1)),
		"no file":        []byte("From 0123456789abcdef0123456789abcdef01234567 Mon Sep 17 00:00:00 2001\nSubject: [PATCH] s\n\nbody\n---\n"),
	} {
		if p := ParsePatchFile("x", content); len(p.Problems) == 0 {
			t.Errorf("%s: no problem found: %+v", name, p)
		}
	}
	if twice := ParsePatchFile("x", twice); twice.Commits != 2 {
		t.Errorf("commits of a file of two: %d", twice.Commits)
	}
}

// ReadFeed checks each file on its own: the name, the folder against the
// id, the file's version against the trailer, the counting of versions, and
// a patch that touches the dependencies.
func TestReadFeedChecksEachFile(t *testing.T) {
	v1, v2 := tr{id: "CP-2026-0001"}, tr{id: "CP-2026-0001", version: 2}
	feed, problems := ReadFeed([]PatchFile{patchFile(v2, "a.rb"), patchFile(v1, "a.rb")}) // given out of order
	if len(problems) != 0 {
		t.Fatalf("a valid feed: %s", problemsText(problems))
	}
	if vs := feed.Patches["CP-2026-0001"]; len(vs) != 2 || fileVersionOf(vs[0].File.Name) != 1 || !vs[0].Valid {
		t.Errorf("versions %+v", vs)
	}
	if latest := feed.Latest("CP-2026-0001"); latest == nil || latest.Message.Trailers.Version != 2 || feed.Latest("CP-2026-0009") != nil {
		t.Errorf("latest %+v", latest)
	}

	gap := patchFile(tr{id: "CP-2026-0001", version: 3}, "a.rb")
	misplaced := patchFile(tr{id: "CP-2026-0002"}, "a.rb")
	misplaced.Name = "CP-2026-0003/v1.patch"
	wrongVersion := patchFile(v2, "a.rb")
	wrongVersion.Name = "CP-2026-0001/v1.patch"
	badName := PatchFile{Name: "CP-2026-0001.patch", Content: formatPatch(v1.message(), "a.rb")}
	deps := patchFile(tr{id: "CP-2026-0004"}, "package.json")
	for name, tc := range map[string]struct {
		files []PatchFile
		want  string
	}{
		"a gap":          {[]PatchFile{patchFile(v1, "a.rb"), gap}, "[rule 4]"},
		"a misplaced id": {[]PatchFile{misplaced}, "is reused or misplaced"},
		"wrong version":  {[]PatchFile{wrongVersion}, "[rule 3]"},
		"a bad name":     {[]PatchFile{badName}, "not named <id>/v<n>.patch"},
		"dependencies":   {[]PatchFile{deps}, "needs a new image"},
		"not a patch":    {[]PatchFile{{Name: "CP-2026-0005/v1.patch", Content: []byte("hello")}}, "[rule 6]"},
	} {
		if _, ps := ReadFeed(tc.files); !strings.Contains(problemsText(ps), tc.want) {
			t.Errorf("%s: want %q in:\n%s", name, tc.want, problemsText(ps))
		}
	}
}

// CheckGraph finds, across the latest versions, what no single file shows.
func TestCheckGraphRules(t *testing.T) {
	releases := []string{"4.0.0", "4.0.1", "4.0.2", "4.0.3", "4.0.4", "4.0.5"}
	graph := func(patches ...tr) string {
		var files []PatchFile
		for _, p := range patches {
			files = append(files, patchFile(p, "a.rb"))
		}
		feed, problems := ReadFeed(files)
		if len(problems) != 0 {
			t.Fatalf("the feed does not read: %s", problemsText(problems))
		}
		return problemsText(feed.CheckGraph(releases))
	}
	base := tr{id: "CP-2026-0001"}
	if got := graph(base, tr{id: "CP-2026-0002", requires: "CP-2026-0001 v1"}); got != "" {
		t.Errorf("a clean feed: %s", got)
	}
	for name, tc := range map[string]struct {
		patches []tr
		want    string
	}{
		"matches no release":        {[]tr{{id: "CP-2026-0001", applies: ">=9.0.0"}}, "[rule 7]"},
		"fixed inside":              {[]tr{{id: "CP-2026-0001", fixedIn: "4.0.2"}}, "lies inside"},
		"withdrawn at once":         {[]tr{{id: "CP-2026-0001", applies: "none"}}, "withdraws the patch in its first version"},
		"unknown requirement":       {[]tr{{id: "CP-2026-0002", requires: "CP-2026-0001 v1"}}, "which is not in the feed"},
		"newer than there is":       {[]tr{base, {id: "CP-2026-0002", requires: "CP-2026-0001 v2"}}, "latest version is v1"},
		"uncovered release":         {[]tr{{id: "CP-2026-0001", applies: ">=4.0.2, <4.0.5"}, {id: "CP-2026-0002", requires: "CP-2026-0001 v1"}}, "does not cover"},
		"a loop of requirements":    {[]tr{{id: "CP-2026-0001", requires: "CP-2026-0002 v1"}, {id: "CP-2026-0002", requires: "CP-2026-0001 v1"}}, "form a loop"},
		"global needs private":      {[]tr{{id: "CP-2026-0001", scope: "private"}, {id: "CP-2026-0002", requires: "CP-2026-0001 v1"}}, "[rule 9]"},
		"supersedes itself":         {[]tr{{id: "CP-2026-0001", supersedes: "CP-2026-0001"}}, "supersedes itself"},
		"supersedes unknown":        {[]tr{{id: "CP-2026-0001", supersedes: "CP-2026-0009"}}, "which is not in the feed"},
		"requires and supersedes":   {[]tr{base, {id: "CP-2026-0002", requires: "CP-2026-0001 v1", supersedes: "CP-2026-0001"}}, "both requires and supersedes"},
		"security without advisory": {[]tr{{id: "CP-2026-0001", severity: "critical"}}, "warning [rule 12]"},
	} {
		if got := graph(tc.patches...); !strings.Contains(got, tc.want) {
			t.Errorf("%s: want %q in:\n%s", name, tc.want, got)
		}
	}
	if got := graph(tr{id: "CP-2026-0001", severity: "critical", advisory: "GHSA-abcd-efgh-ijkl"}); got != "" {
		t.Errorf("a security fix with its advisory: %s", got)
	}
	feed, _ := ReadFeed([]PatchFile{patchFile(base, "a.rb")})
	if got := problemsText(feed.CheckGraph(nil)); !strings.Contains(got, "no released ELN versions") {
		t.Errorf("without releases: %s", got)
	}
}
