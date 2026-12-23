package patchfeed

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Problem is one finding of the feed check. Rule is the number of the
// check (see CheckRules); Warning marks one that does not fail the check.
type Problem struct {
	Rule    int
	File    string
	Message string
	Warning bool
}

func (p Problem) String() string {
	kind := "error"
	if p.Warning {
		kind = "warning"
	}
	where := ""
	if p.File != "" {
		where = p.File + ": "
	}
	return fmt.Sprintf("%s [rule %d] %s%s", kind, p.Rule, where, p.Message)
}

// CheckRules describes each rule of the feed check, by number.
var CheckRules = map[int]string{
	1:  "the trailer block: starts with Patch-Schema:, ends with Scope:, known keys once each in order, valid values, known schema",
	2:  "the subject agrees with the trailers; the branch commit's message equals the patch's",
	3:  "the file name is v<Patch-Version>.patch in the folder of its Patch-Id",
	4:  "the id has the form CP-YYYY-NNNN and is not reused; versions count up from 1 without gaps or repeats",
	5:  "a merged .patch file is never changed or deleted; a commit adds one version",
	6:  "the .patch is exactly one format-patch commit and touches no Gemfile*, package.json or yarn.lock",
	7:  "Applies-To is readable and matches a released version (none only after the first version); Fixed-In lies outside it",
	8:  "requirements exist at the required version, form no loop, and cover the whole Applies-To",
	9:  "a global patch does not require a private one",
	10: "superseded patches exist, a patch does not supersede itself, supersedes form no loop",
	11: "a patch does not both require and supersede the same patch",
	12: "a security fix names its Advisory once the advisory is public",
	13: "index.yml is what the tool writes",
	14: "with an ELN checkout: each patch applies (`git apply --check`), after its requirements, on every release tag in its Applies-To",
}

// Version is one parsed version of a patch: its file and its message.
type Version struct {
	File    PatchFile
	Message Message
	Valid   bool // the message has no problems
}

// Feed is the parsed feed: each patch's versions, by id, oldest first.
type Feed struct {
	Patches map[string][]Version
}

// Latest is the newest version of id, nil when there is none.
func (f *Feed) Latest(id string) *Version {
	vs := f.Patches[id]
	if len(vs) == 0 {
		return nil
	}
	return &vs[len(vs)-1]
}

// ReadFeed parses the patch files (named <id>/v<n>.patch) and checks each
// on its own: rules 1, 2 (subject against trailers), 3, 4 and 6.
func ReadFeed(files []PatchFile) (*Feed, []Problem) {
	feed := &Feed{Patches: map[string][]Version{}}
	var problems []Problem
	add := func(rule int, file, format string, args ...any) {
		problems = append(problems, Problem{Rule: rule, File: file, Message: fmt.Sprintf(format, args...)})
	}
	slices.SortFunc(files, func(a, b PatchFile) int { return compareFileName(a.Name, b.Name) })
	for _, raw := range files {
		f := ParsePatchFile(raw.Name, raw.Content)
		m := filePattern.FindStringSubmatch(f.Name)
		if m == nil {
			add(3, f.Name, "the file is not named <id>/v<n>.patch")
			continue
		}
		folderID := m[1]
		fileVersion, _ := strconv.Atoi(m[2])
		if !ValidID(folderID) {
			add(4, f.Name, "the folder %s is not a patch id CP-YYYY-NNNN (NNNN from 0001)", folderID)
		}
		for _, p := range f.Problems {
			add(6, f.Name, "%s", p)
		}
		if deps := f.DependencyFiles(); len(deps) > 0 {
			add(6, f.Name, "it changes %s, which needs a new image", strings.Join(deps, ", "))
		}
		msg, msgProblems := ParseMessage(f.Message)
		for _, p := range msgProblems {
			rule := 1
			if strings.HasPrefix(p, "the subject") {
				rule = 2
			}
			add(rule, f.Name, "%s", p)
		}
		t := msg.Trailers
		if t.ID != "" && t.ID != folderID {
			add(4, f.Name, "%s %s lies in the folder of %s: an id is reused or misplaced", KeyID, t.ID, folderID)
		}
		if t.Version != 0 && t.Version != fileVersion {
			add(3, f.Name, "the file is v%d.patch but %s is %d", fileVersion, KeyVersion, t.Version)
		}
		feed.Patches[folderID] = append(feed.Patches[folderID], Version{File: f, Message: msg, Valid: len(msgProblems) == 0})
	}
	ids := make([]string, 0, len(feed.Patches))
	for id := range feed.Patches {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		for i, v := range feed.Patches[id] {
			n := fileVersionOf(v.File.Name)
			switch {
			case n == i:
				add(4, v.File.Name, "version %d repeats", n)
			case n != i+1:
				add(4, v.File.Name, "the versions of %s skip a number: v%d follows v%d", id, n, i)
			}
		}
	}
	return feed, problems
}

func fileVersionOf(name string) int {
	m := filePattern.FindStringSubmatch(name)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[2])
	return n
}

func compareFileName(a, b string) int {
	ma, mb := filePattern.FindStringSubmatch(a), filePattern.FindStringSubmatch(b)
	if ma == nil || mb == nil || ma[1] != mb[1] {
		return strings.Compare(a, b)
	}
	return cmp.Compare(fileVersionOf(a), fileVersionOf(b))
}

// BuildIndex is the index of the feed: the latest version of each patch,
// with the file's checksum and the older versions.
func (f *Feed) BuildIndex(generated time.Time) *Index {
	idx := &Index{Schema: IndexSchema, Generated: generated.UTC().Truncate(time.Second)}
	ids := make([]string, 0, len(f.Patches))
	for id := range f.Patches {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		v := f.Latest(id)
		t := v.Message.Trailers
		e := Entry{
			ID:              id,
			Version:         fileVersionOf(v.File.Name),
			PatchSchema:     t.Schema,
			Subject:         v.Message.SubjectRest,
			File:            v.File.Name,
			SHA256:          SHA256(v.File.Content),
			AppliesTo:       t.AppliesTo,
			FixedIn:         t.FixedIn,
			Severity:        t.Severity,
			Scope:           t.Scope,
			Advisory:        t.Advisory,
			Upstream:        t.Upstream,
			Requires:        t.Requires,
			Supersedes:      t.Supersedes,
			Migrations:      t.Migrations,
			RequiresRestart: t.RequiresRestart,
		}
		for _, older := range f.Patches[id][:len(f.Patches[id])-1] {
			e.OlderVersions = append(e.OlderVersions, fileVersionOf(older.File.Name))
		}
		idx.Patches = append(idx.Patches, e)
	}
	return idx
}

// CheckGraph runs the rules across patches on the latest versions: 7
// (against the released ELN versions, oldest first), 8, 9, 10, 11 and 12.
func (f *Feed) CheckGraph(releases []string) []Problem {
	var problems []Problem
	idx := f.BuildIndex(time.Time{})
	add := func(rule int, e *Entry, warning bool, format string, args ...any) {
		problems = append(problems, Problem{Rule: rule, File: e.File, Message: fmt.Sprintf(format, args...), Warning: warning})
	}
	if len(releases) == 0 {
		problems = append(problems, Problem{Rule: 7, Message: "no released ELN versions are known: give the service matrix or an ELN checkout", Warning: true})
	}
	reported := map[string]bool{}
	for i := range idx.Patches {
		e := &idx.Patches[i]
		if !e.KnownSchema() {
			continue // rule 1 has said so
		}
		// rule 7
		r, err := ParseRange(e.AppliesTo)
		switch {
		case err != nil:
			// rule 1 has said so
		case r.Withdrawn():
			if e.Version == 1 {
				add(7, e, false, "%s %s withdraws the patch in its first version", KeyAppliesTo, Withdrawn)
			}
		default:
			if len(releases) > 0 && len(releasesIn(r, releases)) == 0 {
				add(7, e, false, "%s %q matches no released ELN version (%s)", KeyAppliesTo, e.AppliesTo, strings.Join(releases, ", "))
			}
			if e.FixedIn != "" && r.Contains(e.FixedIn) {
				add(7, e, false, "%s %s lies inside %s %q", KeyFixedIn, e.FixedIn, KeyAppliesTo, e.AppliesTo)
			}
		}
		// rule 8
		for _, req := range e.Requires {
			target := idx.Lookup(req.ID)
			if target == nil {
				add(8, e, false, "it requires %s, which is not in the feed", req.ID)
				continue
			}
			if req.Version > target.Version {
				add(8, e, false, "it requires %s v%d, but the latest version is v%d", req.ID, req.Version, target.Version)
			}
			if e.Scope == ScopeGlobal && target.Scope == ScopePrivate {
				add(9, e, false, "this global patch requires the private patch %s", req.ID)
			}
			if err == nil && !r.Withdrawn() {
				for _, v := range releasesIn(r, releases) {
					if AtOrAfter(v, e.FixedIn) {
						continue
					}
					if !covers(target, v) {
						add(8, e, false, "it applies to ELN %s, which its requirement %s does not cover", v, req.ID)
					}
				}
			}
		}
		if c := idx.findCycle(e.ID, requiresOf); c != nil && !reported["r"+strings.Join(sortedCopy(c), ",")] {
			reported["r"+strings.Join(sortedCopy(c), ",")] = true
			add(8, e, false, "the requirements form a loop: %s", strings.Join(c, " -> "))
		}
		// rules 10 and 11
		for _, s := range e.Supersedes {
			if s == e.ID {
				add(10, e, false, "it supersedes itself")
				continue
			}
			if idx.Lookup(s) == nil {
				add(10, e, false, "it supersedes %s, which is not in the feed", s)
			}
			if e.RequiredVersion(s) > 0 {
				add(11, e, false, "it both requires and supersedes %s", s)
			}
		}
		if c := idx.findCycle(e.ID, supersedesOf); len(c) > 2 && !reported["s"+strings.Join(sortedCopy(c), ",")] {
			reported["s"+strings.Join(sortedCopy(c), ",")] = true
			add(10, e, false, "the supersedes form a loop: %s", strings.Join(c, " -> "))
		}
		// rule 12
		if IsSecurity(e.Severity) && e.Advisory == "" {
			add(12, e, true, "the security fix (%s %s) names no %s; add it once the advisory is public", KeySeverity, e.Severity, KeyAdvisory)
		}
	}
	return problems
}

// covers reports whether patch e can be applied on ELN v, or v already
// contains it.
func covers(e *Entry, v string) bool {
	if AtOrAfter(v, e.FixedIn) {
		return true
	}
	return MustParseRange(e.AppliesTo).Contains(v)
}

// releasesIn are the releases in r.
func releasesIn(r Range, releases []string) []string {
	var out []string
	for _, v := range releases {
		if r.Contains(v) {
			out = append(out, v)
		}
	}
	return out
}

func sortedCopy(s []string) []string {
	c := append([]string{}, s...)
	if len(c) > 1 && c[0] == c[len(c)-1] {
		c = c[:len(c)-1]
	}
	slices.Sort(c)
	return c
}

// ReleasesIn are the releases (oldest first) in the Applies-To of e and
// below its Fixed-In.
func ReleasesIn(e *Entry, releases []string) []string {
	var out []string
	for _, v := range releasesIn(MustParseRange(e.AppliesTo), releases) {
		if !AtOrAfter(v, e.FixedIn) {
			out = append(out, v)
		}
	}
	return out
}
