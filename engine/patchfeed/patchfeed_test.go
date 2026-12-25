package patchfeed

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

const exampleMessage = `CP-2026-0007 v2: Escape the sample name in the export file name

v1 escaped only slashes; v2 also escapes control characters.

Patch-Schema: 1
Patch-Id: CP-2026-0007
Patch-Version: 2
Applies-To: >=4.0.0, <4.0.5
Fixed-In: 4.0.5
Severity: high
Advisory: GHSA-abcd-efgh-ijkl
Upstream: ComPlat/chemotion_ELN@3f1c9a0e5b2d4c6f8a1b3c5d7e9f0a2b4c6d8e0f
Requires: CP-2026-0003 v1
Migrations: no
Requires-Restart: yes
Scope: global
Signed-off-by: A Maintainer <maintainer@example.org>`

func TestParseMessageExample(t *testing.T) {
	msg, problems := ParseMessage(exampleMessage)
	if len(problems) > 0 {
		t.Fatalf("problems: %v", problems)
	}
	tr := msg.Trailers
	if tr.ID != "CP-2026-0007" || tr.Version != 2 || tr.FixedIn != "4.0.5" || tr.Severity != SeverityHigh ||
		len(tr.Requires) != 1 || tr.Requires[0] != (Requirement{"CP-2026-0003", 1}) || tr.Migrations || !tr.RequiresRestart || tr.Scope != ScopeGlobal {
		t.Errorf("trailers: %+v", tr)
	}
	if msg.SubjectRest != "Escape the sample name in the export file name" || !strings.HasPrefix(msg.Body, "v1 escaped") {
		t.Errorf("subject %q body %q", msg.SubjectRest, msg.Body)
	}
}

// The block is strict: every deviation is a problem, none is skipped.
func TestParseMessageStrictBlock(t *testing.T) {
	replace := func(old, new string) string { return strings.Replace(exampleMessage, old, new, 1) }
	for _, tc := range []struct {
		name, message, want string
	}{
		{"no start", replace("Patch-Schema: 1\n", ""), "no trailer block"},
		{"no end", replace("Scope: global\n", ""), "does not end with a Scope: line"},
		{"blank line", replace("Severity: high\n", "Severity: high\n\n"), "blank line"},
		{"unknown key", replace("Severity: high\n", "Severity: high\nPriority: 1\n"), `unknown key "Priority"`},
		{"repeated key", replace("Severity: high\n", "Severity: high\nSeverity: low\n"), "repeated"},
		{"out of order", replace("Severity: high\nAdvisory: GHSA-abcd-efgh-ijkl\n", "Advisory: GHSA-abcd-efgh-ijkl\nSeverity: high\n"), "out of order"},
		{"missing required", replace("Migrations: no\n", ""), "Migrations is missing"},
		{"malformed line", replace("Severity: high\n", "Severity high\n"), "is not \"Key: value\""},
		{"bad severity", replace("Severity: high", "Severity: urgent"), "Severity"},
		{"bad scope", replace("Scope: global", "Scope: everyone"), "Scope"},
		{"bad restart", replace("Requires-Restart: yes", "Requires-Restart: no"), "Requires-Restart"},
		{"bad range", replace("Applies-To: >=4.0.0, <4.0.5", "Applies-To: 4.0.x"), "Applies-To"},
		{"bad requires", replace("Requires: CP-2026-0003 v1", "Requires: CP-2026-0003"), "Requires"},
		{"bad upstream", replace("@3f1c9a0e", "@3f1c"), "Upstream"},
		{"unknown schema", replace("Patch-Schema: 1", "Patch-Schema: 2"), "unknown schema"},
		{"subject disagrees", replace("CP-2026-0007 v2:", "CP-2026-0007 v3:"), "the subject says"},
		{"no subject prefix", replace("CP-2026-0007 v2: Escape", "Escape"), "does not start with"},
		{"long subject", replace("Escape the sample name", strings.Repeat("x", 80)), "at most 72"},
		{"not a paragraph", replace("characters.\n\nPatch-Schema", "characters.\nPatch-Schema"), "paragraph of its own"},
		{"id 0000", replace("Patch-Id: CP-2026-0007", "Patch-Id: CP-2026-0000"), "Patch-Id"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, problems := ParseMessage(tc.message)
			if !strings.Contains(strings.Join(problems, "\n"), tc.want) {
				t.Errorf("want a problem with %q, got %v", tc.want, problems)
			}
		})
	}
	// what follows Scope: is ignored
	if _, problems := ParseMessage(exampleMessage + "\nCo-authored-by: B <b@example.org>\nWhatever: x"); len(problems) > 0 {
		t.Errorf("lines after Scope: were read: %v", problems)
	}
	if msg, _ := ParseMessage(replace("Patch-Schema: 1", "Patch-Schema: 2")); !msg.UnknownSchema || msg.Trailers.Schema != 2 {
		t.Errorf("unknown schema not marked: %+v", msg)
	}
}

func TestRange(t *testing.T) {
	r, err := ParseRange(">=4.0.2, <4.0.4")
	if err != nil {
		t.Fatal(err)
	}
	for v, want := range map[string]bool{"4.0.1": false, "4.0.2": true, "v4.0.3": true, "4.0.4": false, "4.0.3-rc1": false, "unknown": false} {
		if got := r.Contains(v); got != want {
			t.Errorf("%s in %s = %v, want %v", v, r, got, want)
		}
	}
	pre, _ := ParseRange(">=4.0.3-rc1, <4.0.4")
	if !pre.Contains("4.0.3-rc2") || !pre.Contains("4.0.3") {
		t.Errorf("a range naming a pre-release should match its pre-releases")
	}
	none, err := ParseRange("none")
	if err != nil || !none.Withdrawn() || none.Contains("4.0.2") {
		t.Errorf("none: %v %v", none, err)
	}
	for _, bad := range []string{"", "4.0.2", ">=x", ">=4.0.2,"} {
		if _, err := ParseRange(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
	if !AtOrAfter("4.0.5", "4.0.5") || AtOrAfter("4.0.4", "4.0.5") || AtOrAfter("4.0.5", "") {
		t.Error("AtOrAfter")
	}
}

func TestParseSubject(t *testing.T) {
	id, v, rest, ok := ParseSubject("CP-2026-0001 v3: Fix the search")
	if !ok || id != "CP-2026-0001" || v != 3 || rest != "Fix the search" {
		t.Errorf("%s %d %q %v", id, v, rest, ok)
	}
	for _, s := range []string{"Fix the search", "CP-2026-0001: Fix", "CP-26-0001 v1: Fix", "CP-2026-0001 v0: Fix", `Revert "CP-2026-0001 v1: Fix"`} {
		if _, _, _, ok := ParseSubject(s); ok {
			t.Errorf("%q recognised", s)
		}
	}
}

// entry builds an index entry for the graph tests.
func entry(id string, version int, applies, severity, scope string, requires ...Requirement) Entry {
	return Entry{ID: id, Version: version, PatchSchema: 1, AppliesTo: applies, Severity: severity, Scope: scope, Requires: requires,
		File: FileName(id, version), SHA256: strings.Repeat("a", 64)}
}

func TestClosureOrderAndCycles(t *testing.T) {
	idx := &Index{Schema: 1, Patches: []Entry{
		entry("CP-2026-0005", 1, ">=4.0.0", "high", "global", Requirement{"CP-2026-0003", 1}, Requirement{"CP-2026-0002", 1}),
		entry("CP-2026-0003", 1, ">=4.0.0", "low", "global", Requirement{"CP-2026-0001", 1}),
		entry("CP-2026-0002", 1, ">=4.0.0", "low", "global"),
		entry("CP-2026-0001", 1, ">=4.0.0", "bugfix", "global"),
	}}
	got, err := idx.Closure("CP-2026-0005", "")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, e := range got {
		ids = append(ids, e.ID)
	}
	if want := "CP-2026-0001 CP-2026-0002 CP-2026-0003 CP-2026-0005"; strings.Join(ids, " ") != want {
		t.Errorf("order %v, want %s", ids, want)
	}
	idx.Patches[3].Requires = []Requirement{{"CP-2026-0005", 1}}
	_, err = idx.Closure("CP-2026-0005", "")
	if _, ok := errors.AsType[*CycleError](err); !ok {
		t.Fatalf("a loop was not found: %v", err)
	}
	if _, err := idx.Closure("CP-2026-0099", ""); err == nil {
		t.Error("an unknown id has a closure")
	}
}

func TestAssessScopeSupersedeWithdrawAndChain(t *testing.T) {
	idx := &Index{Schema: 1, Patches: []Entry{
		entry("CP-2026-0001", 1, ">=4.0.0", "bugfix", "global"),
		entry("CP-2026-0002", 2, ">=4.0.0", "critical", "global", Requirement{"CP-2026-0001", 1}),
		entry("CP-2026-0003", 1, ">=4.0.0", "high", "private"),
		entry("CP-2026-0004", 1, ">=4.0.0", "medium", "global"),
		entry("CP-2026-0005", 1, ">=4.0.0", "medium", "global"),
		entry("CP-2026-0006", 2, "none", "high", "global"),
		entry("CP-2026-0007", 1, ">=4.0.0, <4.0.2", "high", "global"),
		entry("CP-2026-0008", 1, ">=4.0.0", "high", "global"),
		entry("CP-2026-0009", 1, ">=4.0.0", "low", "global"),
	}}
	idx.Patches[1].OlderVersions = []int{1}
	idx.Patches[4].Supersedes = []string{"CP-2026-0004"}
	idx.Patches[7].FixedIn = "4.0.2"
	idx.Patches[8].PatchSchema = 2
	as := idx.Assess("4.0.2", map[string]int{"CP-2026-0002": 1, "CP-2026-0004": 1})
	by := map[string]Assessment{}
	for _, a := range as {
		by[a.Entry.ID] = a
	}
	want := map[string]struct {
		offered bool
		reason  string
	}{
		"CP-2026-0001": {true, ""},
		"CP-2026-0002": {true, ""},
		"CP-2026-0003": {false, ReasonPrivate},
		"CP-2026-0004": {false, ReasonSuperseded},
		"CP-2026-0005": {true, ""},
		"CP-2026-0006": {false, ReasonWithdrawn},
		"CP-2026-0007": {false, ReasonNotApplicable},
		"CP-2026-0008": {false, ReasonFixedIn},
		"CP-2026-0009": {false, ReasonUnknownSchema},
	}
	for id, w := range want {
		if a := by[id]; a.Offered != w.offered || a.Reason != w.reason {
			t.Errorf("%s: offered %v reason %q, want %v %q", id, a.Offered, a.Reason, w.offered, w.reason)
		}
	}
	if a := by["CP-2026-0002"]; !a.Upgrade() || a.Status() != "available" {
		t.Errorf("v1 applied, v2 available: %+v", a)
	}
	if by["CP-2026-0001"].ChainSeverity != SeverityCritical {
		t.Errorf("a bugfix a critical patch requires is critical in its chain: %q", by["CP-2026-0001"].ChainSeverity)
	}
	if r := by["CP-2026-0005"].Replaces; len(r) != 1 || r[0] != "CP-2026-0004" {
		t.Errorf("the supersede of an applied patch: %v", r)
	}
	if s := by["CP-2026-0004"].Status(); s != "superseded by CP-2026-0005" {
		t.Errorf("status %q", s)
	}
	// a requirement met by the patch that supersedes it
	if !idx.RequirementMet(Requirement{"CP-2026-0004", 1}, "4.0.2", map[string]int{"CP-2026-0005": 1}) {
		t.Error("a supersede should meet the requirement")
	}
	// a global patch superseding a private one is offered to its site
	idx.Patches[2].Scope = ScopePrivate
	idx.Patches[4].Supersedes = []string{"CP-2026-0003"}
	if a := idx.Assess("4.0.2", map[string]int{"CP-2026-0003": 1})[4]; !a.Offered || len(a.Replaces) != 1 {
		t.Errorf("global over private: %+v", a)
	}
}

// A patch takes the place of those its predecessors superseded too.
func TestSupersededReachesThroughAMissedPatch(t *testing.T) {
	idx := &Index{Schema: 1, Patches: []Entry{
		entry("CP-2026-0001", 1, ">=4.0.0", "low", "global"),
		entry("CP-2026-0002", 1, ">=4.0.0", "low", "global"),
		entry("CP-2026-0003", 1, ">=4.0.0", "low", "global"),
	}}
	idx.Patches[1].Supersedes = []string{"CP-2026-0001"}
	idx.Patches[2].Supersedes = []string{"CP-2026-0002"}
	if a := idx.Assess("4.0.2", map[string]int{"CP-2026-0001": 1})[2]; strings.Join(a.Replaces, " ") != "CP-2026-0001" {
		t.Errorf("replaces %v", a.Replaces)
	}
	idx.Patches[0].Supersedes = []string{"CP-2026-0003"} // a loop ends
	if got := strings.Join(idx.Superseded(&idx.Patches[2]), " "); got != "CP-2026-0002 CP-2026-0001" {
		t.Errorf("superseded: %s", got)
	}
}

func TestTreeIndentsDependants(t *testing.T) {
	idx := &Index{Schema: 1, Patches: []Entry{
		entry("CP-2026-0003", 1, ">=4.0.0", "medium", "global"),
		entry("CP-2026-0007", 2, ">=4.0.0", "high", "global", Requirement{"CP-2026-0003", 1}),
		entry("CP-2026-0009", 1, ">=4.0.0", "bugfix", "global"),
	}}
	lines := idx.Tree(idx.Assess("4.0.2", nil), "4.0.2", func(Assessment) bool { return true })
	var got []string
	for _, l := range lines {
		got = append(got, fmt.Sprintf("%d %s", l.Depth, l.Entry.ID))
	}
	if want := "0 CP-2026-0003,1 CP-2026-0007,0 CP-2026-0009"; strings.Join(got, ",") != want {
		t.Errorf("tree %v, want %s", got, want)
	}
}

func TestIndexRoundTrip(t *testing.T) {
	idx := &Index{Schema: 1, Generated: time.Date(2026, 12, 8, 13, 0, 0, 0, time.UTC), Patches: []Entry{
		entry("CP-2026-0007", 2, ">=4.0.0, <4.0.5", "high", "global", Requirement{"CP-2026-0003", 1}),
	}}
	idx.Patches[0].OlderVersions = []int{1}
	out, err := idx.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"requires: [{id: CP-2026-0003, version: 1}]", "supersedes: []", "older_versions: [1]", "generated: 2026-12-08T13:00:00Z"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("index lacks %q:\n%s", want, out)
		}
	}
	back, err := ParseIndex(out)
	if err != nil || back.Lookup("CP-2026-0007") == nil {
		t.Fatalf("read back: %v %+v", err, back)
	}
	for _, bad := range []string{
		"schema: 2\npatches: []\n",
		strings.Replace(string(out), "file: CP-2026-0007/v2.patch", "file: ../../etc/passwd", 1),
		strings.Replace(string(out), "sha256: "+strings.Repeat("a", 64), "sha256: x", 1),
	} {
		if _, err := ParseIndex([]byte(bad)); err == nil {
			t.Errorf("accepted:\n%s", bad)
		}
	}
}

// A patch gives way only to one that serves the same instances: where its
// replacement doesn't apply, or is private, it is still offered.
func TestSupersededOnlyWhereTheReplacementServes(t *testing.T) {
	const old, narrow, wide = "CP-2026-0001", "CP-2026-0002", "CP-2026-0003"
	build := func(scope string) *Index {
		idx := &Index{Schema: 1, Patches: []Entry{
			entry(old, 1, ">=4.0.0, <4.0.5", "critical", "global"),
			entry(narrow, 1, ">=4.0.3", "critical", scope),
		}}
		idx.Patches[1].Supersedes = []string{old}
		return idx
	}
	first := func(idx *Index, eln string, applied map[string]int) Assessment { return idx.Assess(eln, applied)[0] }
	if a := first(build("global"), "4.0.2", nil); !a.Offered {
		t.Errorf("not offered where the replacement doesn't apply: %+v", a)
	}
	if a := first(build("global"), "4.0.4", nil); a.Offered || a.Detail != narrow {
		t.Errorf("offered beside its replacement: %+v", a)
	}
	if a := first(build("private"), "4.0.4", nil); !a.Offered {
		t.Errorf("a private patch hides a global one: %+v", a)
	}
	if a := first(build("private"), "4.0.4", map[string]int{narrow: 1}); a.Offered || a.Detail != narrow {
		t.Errorf("offered although its replacement is applied: %+v", a)
	}
	// through the narrow one to a third that applies
	idx := build("global")
	idx.Patches = append(idx.Patches, entry(wide, 1, ">=4.0.0", "critical", "global"))
	idx.Patches[2].Supersedes = []string{narrow}
	if a := first(idx, "4.0.2", nil); a.Offered || a.Detail != wide {
		t.Errorf("the replacement of the replacement: %+v", a)
	}
	if got := idx.Replacement(old, "4.0.2"); got != wide {
		t.Errorf("Replacement = %s", got)
	}
}
