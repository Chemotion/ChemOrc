// Command patchfeed writes and checks the ELN patch feed: the patches
// branch of chemOrc's repository, with one `git format-patch` file per
// patch version (patches/<id>/v<n>.patch) and the index chemOrc reads
// (patches/index.yml). Developer-only: the repository's administrators,
// the only ones who can push to the branch, run it before they push.
//
//	go run ./tools/patchfeed -dir <checkout of the patches branch>
//	go run ./tools/patchfeed -dir <checkout> -check [-eln <chemotion_ELN checkout>]
//
// Without -check it reads every patch file in the working tree, checks
// them and writes patches/index.yml; it refuses to write an index from a
// feed that fails the check. With -check it changes nothing and fails
// (exit 1) when any rule of the feed check is broken (engine/patchfeed's
// CheckRules), among them the history of the branch (a merged file never
// changes) and an index.yml that differs from what it would write. With
// -eln it also runs `git apply --check` of each patch, after its
// requirements, on every release tag of the ELN checkout in its
// Applies-To; the checkout is only read (a temporary index and object
// folder hold what the requirements change).
//
// The released ELN versions that Applies-To must match come from the
// service matrix (-matrix, default payload/matrix.yml when it exists), the
// -releases list and the tags of the -eln checkout.
// docs/development/eln-releases.md, "The ELN patch feed", has the maintainer steps.
package main

import (
	"bytes"
	"cmp"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/engine/patchfeed"
	"go.yaml.in/yaml/v3"
)

const (
	feedFolder = "patches"
	indexName  = "index.yml"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, time.Now()))
}

// options are the command line.
type options struct {
	dir, eln, matrix, releases string
	check                      bool
}

func run(args []string, stdout, stderr io.Writer, now time.Time) int {
	fs := flag.NewFlagSet("patchfeed", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var o options
	fs.StringVar(&o.dir, "dir", ".", "checkout of the patches branch (the folder that holds patches/)")
	fs.BoolVar(&o.check, "check", false, "check the feed and change nothing; exit 1 on any error")
	fs.StringVar(&o.eln, "eln", "", "chemotion_ELN checkout: also `git apply --check` each patch on its release tags")
	fs.StringVar(&o.matrix, "matrix", "", "chemOrc's payload/matrix.yml, for the released ELN versions (default: payload/matrix.yml if it exists)")
	fs.StringVar(&o.releases, "releases", "", "more released ELN versions, comma-separated (e.g. 4.0.3)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	files, err := readPatchFiles(o.dir)
	if err != nil {
		fmt.Fprintln(stderr, "patchfeed:", err)
		return 2
	}
	releases, err := knownReleases(o)
	if err != nil {
		fmt.Fprintln(stderr, "patchfeed:", err)
		return 2
	}
	feed, problems := patchfeed.ReadFeed(files)
	problems = append(problems, feed.CheckGraph(releases)...)
	history, err := checkHistory(o.dir, feed, now)
	if err != nil {
		fmt.Fprintln(stderr, "patchfeed:", err)
		return 2
	}
	problems = append(problems, history...)
	indexPath := filepath.Join(o.dir, feedFolder, indexName)
	if o.check {
		problems = append(problems, checkIndexFile(indexPath, feed)...)
		if o.eln != "" {
			applied, err := checkApply(o.eln, feed)
			if err != nil {
				fmt.Fprintln(stderr, "patchfeed:", err)
				return 2
			}
			problems = append(problems, applied...)
		}
	}
	failed := report(problems, stderr)
	if o.check {
		if failed {
			return 1
		}
		fmt.Fprintf(stdout, "patchfeed: the feed passes the check (%d patches)\n", len(feed.Patches))
		return 0
	}
	if failed {
		fmt.Fprintln(stderr, "patchfeed: not writing", indexPath, "from a feed that fails the check")
		return 1
	}
	if err := writeIndex(indexPath, feed, now); err != nil {
		fmt.Fprintln(stderr, "patchfeed:", err)
		return 2
	}
	fmt.Fprintf(stdout, "patchfeed: wrote %s (%d patches)\n", indexPath, len(feed.Patches))
	return 0
}

// report prints the problems, errors first, and says whether any is an
// error.
func report(problems []patchfeed.Problem, w io.Writer) (failed bool) {
	slices.SortStableFunc(problems, func(a, b patchfeed.Problem) int {
		if a.Warning != b.Warning {
			if !a.Warning {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(a.Rule, b.Rule), strings.Compare(a.File, b.File))
	})
	for _, p := range problems {
		fmt.Fprintln(w, p.String())
		failed = failed || !p.Warning
	}
	return failed
}

// readPatchFiles reads patches/<id>/<name>.patch of the working tree.
func readPatchFiles(dir string) ([]patchfeed.PatchFile, error) {
	root := filepath.Join(dir, feedFolder)
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("%s has no %s folder: give the checkout of the patches branch with -dir", dir, feedFolder)
	}
	var files []patchfeed.PatchFile
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(p, ".patch") {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		content, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		files = append(files, patchfeed.PatchFile{Name: filepath.ToSlash(rel), Content: content})
		return nil
	})
	return files, err
}

// knownReleases are the released ELN versions, oldest first: the service
// matrix's, -releases and the ELN checkout's tags.
func knownReleases(o options) ([]string, error) {
	set := map[string]bool{}
	matrix := o.matrix
	if matrix == "" {
		if _, err := os.Stat(filepath.Join("payload", "matrix.yml")); err == nil {
			matrix = filepath.Join("payload", "matrix.yml")
		}
	}
	if matrix != "" {
		content, err := os.ReadFile(matrix)
		if err != nil {
			return nil, err
		}
		var m struct {
			Releases map[string]any `yaml:"releases"`
		}
		if err := yaml.Unmarshal(content, &m); err != nil {
			return nil, fmt.Errorf("%s: %w", matrix, err)
		}
		for v := range m.Releases {
			set[strings.TrimPrefix(v, "v")] = true
		}
	}
	for v := range strings.SplitSeq(o.releases, ",") {
		if v = strings.TrimPrefix(strings.TrimSpace(v), "v"); v != "" {
			if !patchfeed.ValidRelease(v) {
				return nil, fmt.Errorf("-releases: %q is not an ELN version", v)
			}
			set[v] = true
		}
	}
	if o.eln != "" {
		tags, err := elnReleaseTags(o.eln)
		if err != nil {
			return nil, err
		}
		for _, t := range tags {
			set[strings.TrimPrefix(t, "v")] = true
		}
	}
	var out []string
	for v := range set {
		if patchfeed.ValidRelease(v) {
			out = append(out, v)
		}
	}
	sortVersions(out)
	return out, nil
}

func sortVersions(vs []string) {
	slices.SortFunc(vs, func(a, b string) int {
		aAfter, bAfter := patchfeed.AtOrAfter(a, b), patchfeed.AtOrAfter(b, a)
		switch {
		case aAfter == bAfter: // equal as versions, or not comparable: by text
			return strings.Compare(a, b)
		case bAfter:
			return -1
		}
		return 1
	})
}

// git runs git in dir and returns its output.
func git(dir string, env []string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), env...)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(errOut.String()))
	}
	return out.String(), nil
}

var patchPath = regexp.MustCompile(`^` + feedFolder + `/(CP-\d{4}-\d{4})/v[1-9][0-9]*\.patch$`)

// checkHistory runs the rules that need the branch's history: a merged
// patch file is never changed or deleted and a commit adds one version
// (5); the commit that adds a file has the file's message (2); an id
// carries the year its first version was published (4). A folder that is
// not a git repository has no history to check.
func checkHistory(dir string, feed *patchfeed.Feed, now time.Time) ([]patchfeed.Problem, error) {
	var problems []patchfeed.Problem
	add := func(rule int, file, format string, args ...any) {
		problems = append(problems, patchfeed.Problem{Rule: rule, File: file, Message: fmt.Sprintf(format, args...)})
	}
	added := map[string]string{} // file → commit that added it
	_, errRepo := git(dir, nil, "rev-parse", "--git-dir")
	if errRepo != nil {
		problems = append(problems, patchfeed.Problem{Rule: 5, Message: "not a git checkout: the history is not checked", Warning: true})
	} else if _, err := git(dir, nil, "rev-parse", "--verify", "-q", "HEAD"); err == nil {
		out, err := git(dir, nil, "log", "--reverse", "--no-renames", "--format=@%H %cI", "--name-status", "HEAD", "--", feedFolder)
		if err != nil {
			return nil, err
		}
		commit, date := "", ""
		addedIn := map[string]int{}
		for line := range strings.SplitSeq(out, "\n") {
			if strings.HasPrefix(line, "@") {
				fields := strings.Fields(line[1:])
				commit, date = fields[0], fields[1]
				continue
			}
			status, file, ok := strings.Cut(line, "\t")
			if !ok || !strings.HasSuffix(file, ".patch") {
				continue
			}
			name := strings.TrimPrefix(file, feedFolder+"/")
			switch {
			case status == "A":
				if _, seen := added[name]; seen {
					add(5, name, "commit %s adds it again after it was deleted", short(commit))
				}
				added[name] = commit
				addedIn[commit]++
				if addedIn[commit] == 2 {
					add(5, name, "commit %s adds more than one patch version", short(commit))
				}
				if m := patchPath.FindStringSubmatch(file); m != nil && strings.HasSuffix(file, "/v1.patch") && len(date) >= 4 && m[1][3:7] != date[:4] {
					add(4, name, "the id says %s, but v1 was published in %s", m[1][3:7], date[:4])
				}
			case status == "M" || status == "T":
				add(5, name, "commit %s changes a merged patch file; a fix to a fix is a new version", short(commit))
			case status == "D":
				add(5, name, "commit %s deletes a merged patch file", short(commit))
			}
		}
		status, err := git(dir, nil, "status", "--porcelain", "--no-renames", "--", feedFolder)
		if err != nil {
			return nil, err
		}
		for line := range strings.SplitSeq(status, "\n") {
			if len(line) < 4 || !strings.HasSuffix(line, ".patch") {
				continue
			}
			name := strings.TrimPrefix(strings.TrimSpace(line[3:]), feedFolder+"/")
			if _, merged := added[name]; merged && strings.ContainsAny(line[:2], "MDT") {
				add(5, name, "the working tree changes or deletes a merged patch file")
			}
		}
	}
	for id, versions := range feed.Patches {
		for _, v := range versions {
			commit, ok := added[v.File.Name]
			if !ok {
				if strings.HasSuffix(v.File.Name, "/v1.patch") && len(id) >= 7 && id[3:7] != now.Format("2006") {
					add(4, v.File.Name, "the id says %s, but v1 is being published in %s", id[3:7], now.Format("2006"))
				}
				continue
			}
			message, err := git(dir, nil, "log", "-1", "--format=%B", commit)
			if err != nil {
				return nil, err
			}
			if patchfeed.NormalizeMessage(message) != patchfeed.NormalizeMessage(v.File.Message) {
				add(2, v.File.Name, "commit %s that adds it has another message than the patch; use the patch's message", short(commit))
			}
		}
	}
	return problems, nil
}

func short(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

// checkIndexFile compares index.yml with what the tool would write; the
// generated time is not compared.
func checkIndexFile(path string, feed *patchfeed.Feed) []patchfeed.Problem {
	content, err := os.ReadFile(path)
	if err != nil {
		return []patchfeed.Problem{{Rule: 13, File: indexName, Message: "cannot read it: " + err.Error()}}
	}
	onDisk, err := patchfeed.ParseIndex(content)
	if err != nil {
		return []patchfeed.Problem{{Rule: 13, File: indexName, Message: err.Error()}}
	}
	want, err := feed.BuildIndex(onDisk.Generated).Marshal()
	if err != nil {
		return []patchfeed.Problem{{Rule: 13, File: indexName, Message: err.Error()}}
	}
	if !bytes.Equal(content, want) {
		return []patchfeed.Problem{{Rule: 13, File: indexName, Message: "it differs from what the tool writes; run `go run ./tools/patchfeed` and commit the result"}}
	}
	return nil
}

// writeIndex writes the index; an index whose patches did not change keeps
// its generated time, so running the tool again changes nothing.
func writeIndex(path string, feed *patchfeed.Feed, now time.Time) error {
	if content, err := os.ReadFile(path); err == nil {
		if old, err := patchfeed.ParseIndex(content); err == nil {
			if same, err := feed.BuildIndex(old.Generated).Marshal(); err == nil && bytes.Equal(same, content) {
				return nil
			}
		}
	}
	content, err := feed.BuildIndex(now).Marshal()
	if err != nil {
		return err
	}
	return os.WriteFile(path, content, 0644)
}

var releaseTag = regexp.MustCompile(`^v\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$`)

// elnReleaseTags are the release tags of the ELN checkout.
func elnReleaseTags(dir string) ([]string, error) {
	out, err := git(dir, nil, "tag", "--list")
	if err != nil {
		return nil, fmt.Errorf("-eln %s: %w", dir, err)
	}
	var tags []string
	for t := range strings.FieldsSeq(out) {
		if releaseTag.MatchString(t) {
			tags = append(tags, t)
		}
	}
	return tags, nil
}

// checkApply runs `git apply --check` of each patch's latest version on
// every release tag of the ELN checkout in its Applies-To, after applying
// its requirements (those the release does not contain) in apply order.
// The checkout is not changed: each try works on a temporary index, and
// the blobs the requirements produce go to a temporary object folder that
// borrows the checkout's objects.
func checkApply(elnDir string, feed *patchfeed.Feed) ([]patchfeed.Problem, error) {
	tags, err := elnReleaseTags(elnDir)
	if err != nil {
		return nil, err
	}
	var releases []string
	for _, t := range tags {
		releases = append(releases, strings.TrimPrefix(t, "v"))
	}
	sortVersions(releases)
	gitDir, err := git(elnDir, nil, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return nil, err
	}
	objects := filepath.Join(strings.TrimSpace(gitDir), "objects")
	tmp, err := os.MkdirTemp("", "patchfeed-apply-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	idx := feed.BuildIndex(time.Time{})
	var problems []patchfeed.Problem
	for i := range idx.Patches {
		e := &idx.Patches[i]
		if !e.KnownSchema() || e.Withdrawn() {
			continue
		}
		chain, err := idx.Closure(e.ID, "")
		if err != nil {
			continue // rule 8 has said so
		}
		for _, v := range patchfeed.ReleasesIn(e, releases) {
			try := filepath.Join(tmp, fmt.Sprintf("%s-%s", e.ID, v))
			if err := os.MkdirAll(filepath.Join(try, "objects"), 0755); err != nil {
				return nil, err
			}
			env := []string{
				"GIT_INDEX_FILE=" + filepath.Join(try, "index"),
				"GIT_OBJECT_DIRECTORY=" + filepath.Join(try, "objects"),
				"GIT_ALTERNATE_OBJECT_DIRECTORIES=" + objects,
			}
			if _, err := git(elnDir, env, "read-tree", "v"+v); err != nil {
				return nil, err
			}
			for _, step := range chain {
				if step.ID != e.ID && patchfeed.AtOrAfter(v, step.FixedIn) {
					continue // the release contains it
				}
				file := feed.Latest(step.ID).File
				patchPath := filepath.Join(try, strings.ReplaceAll(file.Name, "/", "-"))
				if err := os.WriteFile(patchPath, file.Content, 0644); err != nil {
					return nil, err
				}
				args := []string{"apply", "--cached", patchPath}
				if step.ID == e.ID {
					args = []string{"apply", "--cached", "--check", patchPath}
				}
				if _, err := git(elnDir, env, args...); err != nil {
					what := "it does not apply"
					if step.ID != e.ID {
						what = "its requirement " + step.ID + " does not apply"
					}
					problems = append(problems, patchfeed.Problem{Rule: 14, File: e.File, Message: fmt.Sprintf("on v%s %s: %v", v, what, err)})
					break
				}
			}
		}
	}
	return problems, nil
}
