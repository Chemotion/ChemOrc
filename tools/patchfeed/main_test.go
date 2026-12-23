package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// now is the time the tests run the tool at; ids of 2026 are new then.
var now = time.Date(2026, 12, 8, 13, 0, 0, 0, time.UTC)

// isolateGit keeps the developer's git configuration (signing, hooks) out
// of the fixture repositories and the tool's own git calls.
func isolateGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "Maintainer")
	t.Setenv("GIT_AUTHOR_EMAIL", "maintainer@example.org")
	t.Setenv("GIT_COMMITTER_NAME", "Maintainer")
	t.Setenv("GIT_COMMITTER_EMAIL", "maintainer@example.org")
	t.Setenv("GIT_AUTHOR_DATE", "2026-12-08T10:00:00Z")
	t.Setenv("GIT_COMMITTER_DATE", "2026-12-08T10:00:00Z")
}

func gitT(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// trailers are the lines of a block, in order; a test edits them.
type trailers [][2]string

func block(id string, v int) trailers {
	return trailers{
		{"Patch-Schema", "1"}, {"Patch-Id", id}, {"Patch-Version", fmt.Sprint(v)}, {"Applies-To", ">=4.0.0, <4.0.5"},
		{"Severity", "bugfix"}, {"Migrations", "no"}, {"Requires-Restart", "yes"}, {"Scope", "global"},
	}
}

// with sets key (inserting it before the key `before` when new); an empty
// value removes it.
func (tr trailers) with(key, value, before string) trailers {
	out := trailers{}
	done := false
	for _, kv := range tr {
		if kv[0] == key {
			if value != "" {
				out = append(out, [2]string{key, value})
			}
			done = true
			continue
		}
		if kv[0] == before && !done && value != "" {
			out = append(out, [2]string{key, value})
			done = true
		}
		out = append(out, kv)
	}
	return out
}

func (tr trailers) message(subject string) string {
	var b strings.Builder
	b.WriteString(subject + "\n\nWhat was wrong and what the fix changes.\n\n")
	for _, kv := range tr {
		b.WriteString(kv[0] + ": " + kv[1] + "\n")
	}
	return b.String()
}

// formatPatch is a `git format-patch` file of one commit with message,
// changing path.
func formatPatch(message, path string) string {
	subject, body, _ := strings.Cut(message, "\n\n")
	return "From 0123456789abcdef0123456789abcdef01234567 Mon Sep 17 00:00:00 2001\n" +
		"From: Maintainer <maintainer@example.org>\nDate: Tue, 8 Dec 2026 10:00:00 +0000\n" +
		"Subject: [PATCH] " + subject + "\n\n" + strings.TrimRight(body, "\n") + "\n---\n" +
		" " + path + " | 1 +\n 1 file changed, 1 insertion(+)\n\n" +
		"diff --git a/" + path + " b/" + path + "\nindex 1111111..2222222 100644\n--- a/" + path + "\n+++ b/" + path + "\n" +
		"@@ -1 +1,2 @@\n line\n+fixed\n-- \n2.43.0\n\n"
}

// feedDir is a feed checkout with the given files (name → content),
// committed one commit per file with the file's message when commit is
// true, and an index written by the tool.
func feedDir(t *testing.T, commit bool, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, feedFolder), 0755); err != nil {
		t.Fatal(err)
	}
	if commit {
		gitT(t, dir, "init", "-q", "-b", "patches")
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sortFileNames(names)
	for _, name := range names {
		path := filepath.Join(dir, feedFolder, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(files[name]), 0644); err != nil {
			t.Fatal(err)
		}
		if commit {
			var stderr bytes.Buffer
			if rc := run([]string{"-dir", dir, "-releases", "4.0.0,4.0.1,4.0.2"}, &bytes.Buffer{}, &stderr, now); rc != 0 {
				t.Fatalf("writing the index after %s: rc %d\n%s", name, rc, stderr.String())
			}
			gitT(t, dir, "add", "-A")
			gitT(t, dir, "commit", "-q", "-m", messageOf(files[name]))
		}
	}
	return dir
}

func sortFileNames(names []string) {
	for i := range names {
		for j := i + 1; j < len(names); j++ {
			if names[j] < names[i] {
				names[i], names[j] = names[j], names[i]
			}
		}
	}
}

// messageOf is the commit message a synthetic format-patch file holds.
func messageOf(content string) string {
	header, rest, _ := strings.Cut(content, "\n\n")
	subject := ""
	for line := range strings.SplitSeq(header, "\n") {
		if s, ok := strings.CutPrefix(line, "Subject: [PATCH] "); ok {
			subject = s
		}
	}
	body, _, _ := strings.Cut(rest, "\n---\n")
	return subject + "\n\n" + body
}

// check runs -check on dir and returns the exit code and stderr.
func check(t *testing.T, dir string, extra ...string) (int, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	rc := run(append([]string{"-dir", dir, "-check", "-releases", "4.0.0,4.0.1,4.0.2"}, extra...), &stdout, &stderr, now)
	return rc, stderr.String()
}

func patchOf(id string, v int, tr trailers) string {
	return formatPatch(tr.message(fmt.Sprintf("%s v%d: Fix the sample search", id, v)), "app/models/sample.rb")
}

const (
	p1 = "CP-2026-0001"
	p2 = "CP-2026-0002"
	p3 = "CP-2026-0003"
)

// A valid feed passes, and writing the index again changes nothing.
func TestCheckPassesValidFeed(t *testing.T) {
	isolateGit(t)
	dir := feedDir(t, true, map[string]string{
		p1 + "/v1.patch": patchOf(p1, 1, block(p1, 1)),
		p1 + "/v2.patch": patchOf(p1, 2, block(p1, 2).with("Fixed-In", "4.0.5", "Severity")),
		p2 + "/v1.patch": patchOf(p2, 1, block(p2, 1).with("Severity", "high", "").with("Advisory", "GHSA-abcd-efgh-ijkl", "Migrations").with("Requires", p1+" v2", "Migrations")),
	})
	if rc, out := check(t, dir); rc != 0 {
		t.Fatalf("rc %d:\n%s", rc, out)
	}
	index, _ := os.ReadFile(filepath.Join(dir, feedFolder, indexName))
	for _, want := range []string{"id: CP-2026-0001\n    version: 2", "older_versions: [1]", "requires: [{id: CP-2026-0001, version: 2}]", "fixed_in: 4.0.5"} {
		if !strings.Contains(string(index), want) {
			t.Errorf("index lacks %q:\n%s", want, index)
		}
	}
	before := string(index)
	if rc := run([]string{"-dir", dir, "-releases", "4.0.2"}, &bytes.Buffer{}, &bytes.Buffer{}, now.Add(time.Hour)); rc != 0 {
		t.Fatal("rewrite failed")
	}
	if after, _ := os.ReadFile(filepath.Join(dir, feedFolder, indexName)); string(after) != before {
		t.Errorf("writing an unchanged feed again changed the index:\n%s", after)
	}
}

// Each rule of the check, broken on its own.
func TestCheckRules(t *testing.T) {
	isolateGit(t)
	for _, tc := range []struct {
		name  string
		files map[string]string
		rule  string
		warn  bool
	}{
		{"1 no Scope line", map[string]string{p1 + "/v1.patch": patchOf(p1, 1, block(p1, 1).with("Scope", "", ""))}, "[rule 1]", false},
		{"1 unknown key", map[string]string{p1 + "/v1.patch": patchOf(p1, 1, block(p1, 1).with("Priority", "1", "Scope"))}, "[rule 1]", false},
		{"1 unknown schema", map[string]string{p1 + "/v1.patch": patchOf(p1, 1, block(p1, 1).with("Patch-Schema", "2", ""))}, "[rule 1]", false},
		{"2 subject disagrees", map[string]string{p1 + "/v1.patch": formatPatch(block(p1, 1).message(p1+" v2: Fix"), "a.rb")}, "[rule 2]", false},
		{"3 file name", map[string]string{p1 + "/v1.patch": patchOf(p1, 2, block(p1, 2))}, "[rule 3]", false},
		{"4 version skips", map[string]string{p1 + "/v1.patch": patchOf(p1, 1, block(p1, 1)), p1 + "/v3.patch": patchOf(p1, 3, block(p1, 3))}, "[rule 4]", false},
		{"4 id reused", map[string]string{p2 + "/v1.patch": patchOf(p1, 1, block(p1, 1))}, "[rule 4]", false},
		{"4 id year", map[string]string{"CP-2025-0001/v1.patch": patchOf("CP-2025-0001", 1, block("CP-2025-0001", 1))}, "[rule 4]", false},
		{"6 two commits", map[string]string{p1 + "/v1.patch": patchOf(p1, 1, block(p1, 1)) + patchOf(p1, 1, block(p1, 1))}, "[rule 6]", false},
		{"6 dependency file", map[string]string{p1 + "/v1.patch": formatPatch(block(p1, 1).message(p1+" v1: Bump"), "Gemfile.lock")}, "[rule 6]", false},
		{"6 package.json", map[string]string{p1 + "/v1.patch": formatPatch(block(p1, 1).message(p1+" v1: Bump"), "package.json")}, "[rule 6]", false},
		{"7 no released version", map[string]string{p1 + "/v1.patch": patchOf(p1, 1, block(p1, 1).with("Applies-To", ">=5.0.0", ""))}, "[rule 7]", false},
		{"7 none on v1", map[string]string{p1 + "/v1.patch": patchOf(p1, 1, block(p1, 1).with("Applies-To", "none", ""))}, "[rule 7]", false},
		{"7 fixed-in inside", map[string]string{p1 + "/v1.patch": patchOf(p1, 1, block(p1, 1).with("Fixed-In", "4.0.2", "Severity"))}, "[rule 7]", false},
		{"8 unknown requirement", map[string]string{p1 + "/v1.patch": patchOf(p1, 1, block(p1, 1).with("Requires", p3+" v1", "Migrations"))}, "[rule 8]", false},
		{"8 missing version", map[string]string{
			p1 + "/v1.patch": patchOf(p1, 1, block(p1, 1)),
			p2 + "/v1.patch": patchOf(p2, 1, block(p2, 1).with("Requires", p1+" v2", "Migrations"))}, "[rule 8]", false},
		{"8 loop", map[string]string{
			p1 + "/v1.patch": patchOf(p1, 1, block(p1, 1).with("Requires", p2+" v1", "Migrations")),
			p2 + "/v1.patch": patchOf(p2, 1, block(p2, 1).with("Requires", p1+" v1", "Migrations"))}, "loop", false},
		{"8 coverage", map[string]string{
			p1 + "/v1.patch": patchOf(p1, 1, block(p1, 1).with("Applies-To", ">=4.0.2, <4.0.5", "")),
			p2 + "/v1.patch": patchOf(p2, 1, block(p2, 1).with("Requires", p1+" v1", "Migrations"))}, "does not cover", false},
		{"9 global requires private", map[string]string{
			p1 + "/v1.patch": patchOf(p1, 1, block(p1, 1).with("Scope", "private", "")),
			p2 + "/v1.patch": patchOf(p2, 1, block(p2, 1).with("Requires", p1+" v1", "Migrations"))}, "[rule 9]", false},
		{"10 unknown superseded", map[string]string{p1 + "/v1.patch": patchOf(p1, 1, block(p1, 1).with("Supersedes", p3, "Migrations"))}, "[rule 10]", false},
		{"10 supersedes itself", map[string]string{p1 + "/v1.patch": patchOf(p1, 1, block(p1, 1).with("Supersedes", p1, "Migrations"))}, "[rule 10]", false},
		{"10 loop", map[string]string{
			p1 + "/v1.patch": patchOf(p1, 1, block(p1, 1).with("Supersedes", p2, "Migrations")),
			p2 + "/v1.patch": patchOf(p2, 1, block(p2, 1).with("Supersedes", p1, "Migrations"))}, "[rule 10]", false},
		{"11 requires and supersedes", map[string]string{
			p1 + "/v1.patch": patchOf(p1, 1, block(p1, 1)),
			p2 + "/v1.patch": patchOf(p2, 1, block(p2, 1).with("Requires", p1+" v1", "Migrations").with("Supersedes", p1, "Migrations"))}, "[rule 11]", false},
		{"12 no advisory", map[string]string{p1 + "/v1.patch": patchOf(p1, 1, block(p1, 1).with("Severity", "critical", ""))}, "[rule 12]", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, content := range tc.files {
				path := filepath.Join(dir, feedFolder, filepath.FromSlash(name))
				_ = os.MkdirAll(filepath.Dir(path), 0755)
				if err := os.WriteFile(path, []byte(content), 0644); err != nil {
					t.Fatal(err)
				}
			}
			var stderr bytes.Buffer
			rc := run([]string{"-dir", dir, "-releases", "4.0.0,4.0.1,4.0.2"}, &bytes.Buffer{}, &stderr, now)
			out := stderr.String()
			if !strings.Contains(out, tc.rule) {
				t.Errorf("want %s, got rc %d:\n%s", tc.rule, rc, out)
			}
			if tc.warn {
				if rc != 0 || strings.Contains(out, "error [") {
					t.Errorf("a warning failed the run: rc %d\n%s", rc, out)
				}
			} else if rc != 1 {
				t.Errorf("rc %d, want 1 (and no index written):\n%s", rc, out)
			} else if _, err := os.Stat(filepath.Join(dir, feedFolder, indexName)); err == nil {
				t.Errorf("an index was written from a failing feed")
			}
		})
	}
}

// Rules that read the branch's history (5, and 2 for the commit message)
// and the index file (13).
func TestCheckHistoryAndIndex(t *testing.T) {
	isolateGit(t)
	files := map[string]string{p1 + "/v1.patch": patchOf(p1, 1, block(p1, 1))}

	t.Run("5 changed after merge", func(t *testing.T) {
		dir := feedDir(t, true, files)
		path := filepath.Join(dir, feedFolder, p1, "v1.patch")
		if err := os.WriteFile(path, []byte(patchOf(p1, 1, block(p1, 1).with("Severity", "low", ""))), 0644); err != nil {
			t.Fatal(err)
		}
		if rc, out := check(t, dir); rc != 1 || !strings.Contains(out, "[rule 5]") {
			t.Errorf("uncommitted change: rc %d\n%s", rc, out)
		}
		gitT(t, dir, "commit", "-q", "-am", "edit")
		if rc, out := check(t, dir); rc != 1 || !strings.Contains(out, "changes a merged patch file") {
			t.Errorf("committed change: rc %d\n%s", rc, out)
		}
	})
	t.Run("5 deleted", func(t *testing.T) {
		dir := feedDir(t, true, files)
		gitT(t, dir, "rm", "-q", filepath.Join(feedFolder, p1, "v1.patch"))
		gitT(t, dir, "commit", "-q", "-m", "remove")
		if rc, out := check(t, dir); rc != 1 || !strings.Contains(out, "deletes a merged patch file") {
			t.Errorf("rc %d\n%s", rc, out)
		}
	})
	t.Run("5 two versions in one commit", func(t *testing.T) {
		dir := feedDir(t, false, map[string]string{
			p1 + "/v1.patch": patchOf(p1, 1, block(p1, 1)),
			p2 + "/v1.patch": patchOf(p2, 1, block(p2, 1)),
		})
		gitT(t, dir, "init", "-q", "-b", "patches")
		if rc := run([]string{"-dir", dir, "-releases", "4.0.2"}, &bytes.Buffer{}, &bytes.Buffer{}, now); rc != 0 {
			t.Fatal("index")
		}
		gitT(t, dir, "add", "-A")
		gitT(t, dir, "commit", "-q", "-m", messageOf(files[p1+"/v1.patch"]))
		if rc, out := check(t, dir); rc != 1 || !strings.Contains(out, "adds more than one patch version") {
			t.Errorf("rc %d\n%s", rc, out)
		}
	})
	t.Run("2 commit message differs", func(t *testing.T) {
		dir := feedDir(t, false, files)
		gitT(t, dir, "init", "-q", "-b", "patches")
		if rc := run([]string{"-dir", dir, "-releases", "4.0.2"}, &bytes.Buffer{}, &bytes.Buffer{}, now); rc != 0 {
			t.Fatal("index")
		}
		gitT(t, dir, "add", "-A")
		gitT(t, dir, "commit", "-q", "-m", "Add a patch")
		if rc, out := check(t, dir); rc != 1 || !strings.Contains(out, "[rule 2]") {
			t.Errorf("rc %d\n%s", rc, out)
		}
	})
	t.Run("13 index differs", func(t *testing.T) {
		dir := feedDir(t, true, files)
		path := filepath.Join(dir, feedFolder, indexName)
		content, _ := os.ReadFile(path)
		if err := os.WriteFile(path, bytes.Replace(content, []byte("severity: bugfix"), []byte("severity: low"), 1), 0644); err != nil {
			t.Fatal(err)
		}
		if rc, out := check(t, dir); rc != 1 || !strings.Contains(out, "[rule 13]") {
			t.Errorf("rc %d\n%s", rc, out)
		}
		_ = os.Remove(path)
		if rc, out := check(t, dir); rc != 1 || !strings.Contains(out, "[rule 13]") {
			t.Errorf("missing index: rc %d\n%s", rc, out)
		}
	})
}

// elnRepo is a small ELN repository with release tags v4.0.0 to v4.0.2;
// each release changes the marker at the end of the file, and v4.0.2
// already holds the line the first fix adds.
func elnRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitT(t, dir, "init", "-q", "-b", "main")
	filler := strings.Repeat("# filler\n", 8)
	for _, r := range []struct{ tag, names string }{{"v4.0.0", "names"}, {"v4.0.1", "names"}, {"v4.0.2", "names.compact"}} {
		if err := os.MkdirAll(filepath.Join(dir, "app"), 0755); err != nil {
			t.Fatal(err)
		}
		content := "def search\n  " + r.names + "\nend\n" + filler + "# release " + r.tag + "\n"
		if err := os.WriteFile(filepath.Join(dir, "app", "search.rb"), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
		gitT(t, dir, "add", "-A")
		gitT(t, dir, "commit", "-q", "-m", "release "+r.tag)
		gitT(t, dir, "tag", r.tag)
	}
	return dir
}

// fix makes a commit on top of base in the ELN repository, replacing from
// with to, and returns its `git format-patch` file.
func fix(t *testing.T, eln, base, from, to, message string) string {
	t.Helper()
	gitT(t, eln, "checkout", "-q", "--detach", base)
	path := filepath.Join(eln, "app", "search.rb")
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, bytes.Replace(content, []byte(from), []byte(to), 1), 0644); err != nil {
		t.Fatal(err)
	}
	gitT(t, eln, "commit", "-q", "-am", message)
	return gitT(t, eln, "format-patch", "-1", "--stdout")
}

// With an ELN checkout: real format-patch files parse, a patch applies on
// its tags after its requirement, and one that does not apply fails.
func TestCheckApplyOnReleaseTags(t *testing.T) {
	isolateGit(t)
	eln := elnRepo(t)
	first := block(p1, 1).with("Applies-To", ">=4.0.0, <4.0.2", "").with("Fixed-In", "4.0.2", "Severity")
	v1 := fix(t, eln, "v4.0.0", "  names\n", "  names.compact\n", first.message(p1+" v1: Skip empty names in the sample search"))
	// the second fix is made on top of the first (its context holds the
	// first's line), and applies to every release
	second := block(p2, 1).with("Applies-To", ">=4.0.0, <4.0.5", "").with("Requires", p1+" v1", "Migrations")
	v2 := fix(t, eln, "HEAD", "  names.compact\nend\n", "  names.compact.sort\nend\n", second.message(p2+" v1: Sort the search results"))
	gitT(t, eln, "checkout", "-q", "main")

	dir := feedDir(t, true, map[string]string{p1 + "/v1.patch": v1, p2 + "/v1.patch": v2})
	if rc, out := check(t, dir, "-eln", eln); rc != 0 {
		t.Fatalf("rc %d\n%s", rc, out)
	}
	if status := gitT(t, eln, "status", "--porcelain"); status != "" {
		t.Errorf("the ELN checkout was changed:\n%s", status)
	}

	// a patch made against 4.0.1 only does not apply to 4.0.0
	third := block(p3, 1).with("Applies-To", ">=4.0.0, <4.0.2", "")
	v3 := fix(t, eln, "v4.0.1", "# release v4.0.1\n", "# release v4.0.1 fixed\n", third.message(p3+" v1: Fix the marker"))
	gitT(t, eln, "checkout", "-q", "main")
	dir = feedDir(t, true, map[string]string{p3 + "/v1.patch": v3})
	if rc, out := check(t, dir, "-eln", eln); rc != 1 || !strings.Contains(out, "[rule 14]") || !strings.Contains(out, "on v4.0.0 it does not apply") {
		t.Errorf("rc %d\n%s", rc, out)
	}
}

// The order is the version order, and the same for any input order: versions
// that compare equal, or can't be compared, are ordered by their text.
func TestSortVersions(t *testing.T) {
	want := "4.0.2 4.0.10 4.1.0 4.1.0+a 4.1.0+b"
	for _, in := range [][]string{
		{"4.1.0+b", "4.1.0", "4.0.10", "4.1.0+a", "4.0.2"},
		{"4.0.2", "4.1.0+a", "4.1.0+b", "4.0.10", "4.1.0"},
	} {
		sortVersions(in)
		if got := strings.Join(in, " "); got != want {
			t.Errorf("sorted to %s, want %s", got, want)
		}
	}
}
