package patch

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/patchfeed"
)

// feedFixture is an index and its patch files, served by a stubbed
// feedGet; gets records the URLs asked for.
type feedFixture struct {
	index *patchfeed.Index
	files map[string][]byte // by entry file name
	fail  bool              // every download fails (offline)
	gets  []string
}

func feedPatchFile(id string, v int) []byte {
	return []byte(fmt.Sprintf("From 0123456789abcdef0123456789abcdef01234567 Mon Sep 17 00:00:00 2001\nSubject: [PATCH] %s v%d: Fix\n\nBody\n---\ndiff --git a/app/x.rb b/app/x.rb\n", id, v))
}

// addEntry puts a patch into the fixture; older are its older versions.
func (f *feedFixture) addEntry(id string, v int, severity, scope, applies string, requires ...patchfeed.Requirement) *patchfeed.Entry {
	content := feedPatchFile(id, v)
	file := patchfeed.FileName(id, v)
	f.files[file] = content
	e := patchfeed.Entry{ID: id, Version: v, PatchSchema: 1, Subject: "Fix " + id, File: file, SHA256: patchfeed.SHA256(content),
		AppliesTo: applies, Severity: severity, Scope: scope, Requires: requires, RequiresRestart: true}
	for o := 1; o < v; o++ {
		e.OlderVersions = append(e.OlderVersions, o)
	}
	f.index.Patches = append(f.index.Patches, e)
	return &f.index.Patches[len(f.index.Patches)-1]
}

func (f *feedFixture) indexBytes(t *testing.T) []byte {
	t.Helper()
	out, err := f.index.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// stubFeed serves the fixture through feedGet, and makes snapshots
// countable.
func stubFeed(t *testing.T, fx *feedFixture) (snapshots *int) {
	t.Helper()
	origGet, origSnap := feedGet, FeedSnapshot
	offlineWarned = false
	t.Cleanup(func() { feedGet, FeedSnapshot, offlineWarned = origGet, origSnap, false })
	feedGet = func(url string, limit int64) ([]byte, error) {
		fx.gets = append(fx.gets, url)
		if fx.fail {
			return nil, errors.New("network is unreachable")
		}
		if url == core.PatchFeedIndexURL {
			return fx.indexBytes(t), nil
		}
		if content, ok := fx.files[strings.TrimPrefix(url, core.PatchFeedRawURL)]; ok {
			return content, nil
		}
		return nil, errors.New("404 Not Found")
	}
	n := 0
	FeedSnapshot = func(string) (string, error) { n++; return "2026-12-08-1500", nil }
	return &n
}

func newFixture() *feedFixture {
	return &feedFixture{index: &patchfeed.Index{Schema: 1, Generated: time.Date(2026, 12, 8, 13, 0, 0, 0, time.UTC)}, files: map[string][]byte{}}
}

// patchListWith is a `chemotion patch list` output with the given
// "<sha> <subject>" entries.
func patchListWith(entries ...string) string {
	if len(entries) == 0 {
		return patchListNone
	}
	out := "[patch] patches on top of v4.0.2 (git describe: v4.0.2-1-gabc):\n"
	for _, e := range entries {
		sha, subject, _ := strings.Cut(e, " ")
		out += "  " + sha + " 2026-12-08 " + subject + "\n        from: " + strings.ReplaceAll(subject, " ", "-") + ".patch\n"
	}
	return out
}

func TestFeedPatchesRecognisesSubjects(t *testing.T) {
	list, err := parsePatchList(patchListWith("aaaa111 CP-2026-0001 v2: Fix the search", "bbbb222 Fix the README", "cccc333 CP-2026-0002 v1: Fix the export",
		`dddd444 Revert "CP-2026-0002 v1: Fix the export"`, "eeee555 CP-2026 v1: not a feed subject"))
	if err != nil {
		t.Fatal(err)
	}
	got := FeedPatches(list)
	if len(got) != 1 || got["CP-2026-0001"] != 2 {
		t.Errorf("feed patches %v, want only CP-2026-0001 v2 (CP-2026-0002 is reverted)", got)
	}
}

// The index is downloaded and cached; offline the cache is used with one
// warning; air-gapped only the cache is read.
func TestLoadFeedIndexCachesAndFallsBack(t *testing.T) {
	patchTestSetup(t, &patchFake{})
	fx := newFixture()
	fx.addEntry("CP-2026-0001", 1, "high", "global", ">=4.0.0")
	stubFeed(t, fx)

	if _, err := LoadFeedIndex(RefreshNever); !errors.Is(err, ErrNoFeedIndex) {
		t.Errorf("no cache yet: err = %v", err)
	}
	fi, err := LoadFeedIndex(RefreshAlways)
	if err != nil || fi.Lookup("CP-2026-0001") == nil || !core.ExistingFile(feedCachePath()) {
		t.Fatalf("download: %v, cache written: %v", err, core.ExistingFile(feedCachePath()))
	}
	// a young cache is used as it is
	fx.gets = nil
	if _, err := LoadFeedIndex(RefreshIfOld); err != nil || len(fx.gets) != 0 {
		t.Errorf("young cache: %v, downloads %v", err, fx.gets)
	}
	// offline: the cache, and the run goes on
	fx.fail = true
	fi, err = LoadFeedIndex(RefreshAlways)
	if err != nil || fi.Source != "cache" {
		t.Errorf("offline: %+v, %v; want the cache", fi, err)
	}
	if !offlineWarned {
		t.Error("the failed download was not warned about")
	}
	// air-gapped: no download at all
	fx.gets = nil
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)
	if fi, err := LoadFeedIndex(RefreshAlways); err != nil || fi.Source != "cache" || len(fx.gets) != 0 {
		t.Errorf("air-gapped: %v, downloads %v", err, fx.gets)
	}
	_ = os.Remove(feedCachePath())
	if _, err := LoadFeedIndex(RefreshAlways); !errors.Is(err, ErrNoFeedIndex) || !strings.Contains(err.Error(), "--from") {
		t.Errorf("air-gapped without a copy: %v", err)
	}
}

// add --feed: the requirement first, one snapshot, files checked; a
// missing requirement needs agreement.
func TestApplyFeedPatchWithRequirements(t *testing.T) {
	f := &patchFake{running: "eln\n", outputs: map[string]string{"list": patchListNone, "add": "[patch] applied\n"}}
	instanceDir := patchTestSetup(t, f)
	fx := newFixture()
	fx.addEntry("CP-2026-0001", 1, "bugfix", "global", ">=4.0.0")
	fx.addEntry("CP-2026-0002", 1, "critical", "global", ">=4.0.0", patchfeed.Requirement{ID: "CP-2026-0001", Version: 1})
	fx.index.Patches[1].Advisory = "GHSA-abcd-efgh-ijkl"
	snapshots := stubFeed(t, fx)

	plan, err := PlanFeedPatch("inst1", "cp-2026-0002", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Steps) != 2 || plan.Steps[0].Entry.ID != "CP-2026-0001" || !plan.Steps[0].Required || plan.Steps[1].Entry.ID != "CP-2026-0002" {
		t.Fatalf("steps %+v", plan.Steps)
	}
	if len(plan.Missing) != 1 || plan.Private || len(plan.LocalPatches) != 0 {
		t.Errorf("plan %+v", plan)
	}
	var need *ConfirmationNeeded
	if _, err := ApplyFeedPlan(plan, FeedOptions{}); !errors.As(err, &need) || need.Kind != ConfirmRequires || need.Flag != "with-requires" ||
		!strings.Contains(err.Error(), "CP-2026-0001 v1") {
		t.Fatalf("without agreement: %v", err)
	}
	if *snapshots != 0 || f.lastCall("add") != nil {
		t.Fatal("something was applied without agreement")
	}
	if _, err := ApplyFeedPlan(plan, FeedOptions{WithRequires: true}); err != nil {
		t.Fatal(err)
	}
	if *snapshots != 1 {
		t.Errorf("snapshots = %d, want one for the whole change", *snapshots)
	}
	var adds []string
	for _, c := range f.calls {
		if j := strings.Join(c, " "); strings.Contains(j, "chemotion patch add") {
			adds = append(adds, c[len(c)-1])
		}
	}
	if len(adds) != 2 || !strings.HasSuffix(adds[0], "/CP-2026-0001-v1.patch") || !strings.HasSuffix(adds[1], "/CP-2026-0002-v1.patch") {
		t.Errorf("adds %v, want 0001 then 0002", adds)
	}
	if len(f.staged) != 2 {
		t.Errorf("staged %v", f.staged)
	}
	if _, err := os.Stat(filepath.Join(instanceDir, core.PatchStagingFolder)); !os.IsNotExist(err) {
		t.Error("the staging folder was left behind")
	}
}

// A file whose sha256 differs from the index is refused before anything
// changes.
func TestApplyFeedPatchRefusesChecksumMismatch(t *testing.T) {
	f := &patchFake{running: "eln\n", outputs: map[string]string{"list": patchListNone}}
	patchTestSetup(t, f)
	fx := newFixture()
	fx.addEntry("CP-2026-0001", 1, "high", "global", ">=4.0.0")
	snapshots := stubFeed(t, fx)
	fx.files["CP-2026-0001/v1.patch"] = append(fx.files["CP-2026-0001/v1.patch"], []byte("+evil\n")...)
	plan, err := PlanFeedPatch("inst1", "CP-2026-0001", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyFeedPlan(plan, FeedOptions{}); err == nil || !strings.Contains(err.Error(), "does not match the index") {
		t.Fatalf("err = %v", err)
	}
	if *snapshots != 0 || f.lastCall("add") != nil || len(f.staged) != 0 {
		t.Error("a mismatching file got further than the check")
	}
}

// --dry-run: the plan and the checks, nothing else.
func TestApplyFeedPatchDryRunChangesNothing(t *testing.T) {
	f := &patchFake{running: "eln\n", outputs: map[string]string{"list": patchListNone}}
	instanceDir := patchTestSetup(t, f)
	fx := newFixture()
	fx.addEntry("CP-2026-0001", 1, "high", "global", ">=4.0.0")
	snapshots := stubFeed(t, fx)
	if _, err := LoadFeedIndex(RefreshAlways); err != nil { // a cached copy, as after a check
		t.Fatal(err)
	}
	cache, _ := os.ReadFile(feedCachePath())
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	fx.gets = nil
	plan, err := PlanFeedPatch("inst1", "CP-2026-0001", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyFeedPlan(plan, FeedOptions{}); err != nil {
		t.Fatal(err)
	}
	if *snapshots != 0 || f.lastCall("add") != nil || f.lastCall("revert") != nil {
		t.Errorf("dry-run changed something: %d snapshots, calls %v", *snapshots, f.calls)
	}
	for _, g := range fx.gets {
		if g != core.PatchFeedIndexURL {
			t.Errorf("dry-run downloaded %s", g)
		}
	}
	if after, _ := os.ReadFile(feedCachePath()); string(after) != string(cache) {
		t.Error("dry-run rewrote the cached index")
	}
	if core.ExistingFile(feedStatePath()) || core.ExistingDir(filepath.Join(instanceDir, core.PatchStagingFolder)) {
		t.Error("dry-run wrote the state or staged files")
	}
}

// A newer version reverts the older one first; a patch that supersedes an
// applied one reverts that.
func TestApplyFeedPatchUpgradesAndSupersedes(t *testing.T) {
	f := &patchFake{running: "eln\n", outputs: map[string]string{
		"list": patchListWith("aaaa111 CP-2026-0001 v1: Fix", "bbbb222 CP-2026-0002 v1: Fix"), "add": "ok\n", "revert": "ok\n"}}
	patchTestSetup(t, f)
	fx := newFixture()
	fx.addEntry("CP-2026-0001", 2, "high", "global", ">=4.0.0")
	fx.addEntry("CP-2026-0002", 1, "low", "global", ">=4.0.0")
	fx.addEntry("CP-2026-0003", 1, "medium", "global", ">=4.0.0").Supersedes = []string{"CP-2026-0002"}
	stubFeed(t, fx)

	plan, err := PlanFeedPatch("inst1", "CP-2026-0001", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Steps) != 1 || len(plan.Steps[0].Reverts) != 1 || plan.Steps[0].Reverts[0].SHA != "aaaa111" {
		t.Fatalf("upgrade steps %+v", plan.Steps)
	}
	if _, err := ApplyFeedPlan(plan, FeedOptions{}); err != nil {
		t.Fatal(err)
	}
	revert, add := -1, -1
	for i, c := range f.calls {
		j := strings.Join(c, " ")
		if strings.HasSuffix(j, "chemotion patch revert aaaa111") {
			revert = i
		}
		if strings.Contains(j, "chemotion patch add") && strings.HasSuffix(j, "CP-2026-0001-v2.patch") {
			add = i
		}
	}
	if revert == -1 || add < revert {
		t.Errorf("want the revert of v1 before the add of v2: %v", f.calls)
	}

	plan, err = PlanFeedPatch("inst1", "CP-2026-0003", "")
	if err != nil {
		t.Fatal(err)
	}
	if r := plan.Steps[0].Reverts; len(r) != 1 || r[0].SHA != "bbbb222" {
		t.Errorf("supersede reverts %+v", r)
	}
	if _, err := PlanFeedPatch("inst1", "CP-2026-0002", ""); err == nil || !strings.Contains(err.Error(), "superseded by CP-2026-0003") {
		t.Errorf("a superseded patch: %v", err)
	}
}

func TestPlanFeedPatchRefusals(t *testing.T) {
	f := &patchFake{running: "eln\n", outputs: map[string]string{"list": patchListWith("aaaa111 CP-2026-0006 v1: Fix")}}
	patchTestSetup(t, f)
	fx := newFixture()
	fx.addEntry("CP-2026-0001", 2, "high", "global", "none")
	fx.addEntry("CP-2026-0002", 1, "high", "global", ">=4.0.3")
	fx.addEntry("CP-2026-0003", 1, "high", "global", ">=4.0.0, <4.0.5").FixedIn = "4.0.2"
	fx.addEntry("CP-2026-0004", 1, "high", "global", ">=4.0.0").PatchSchema = 2
	fx.addEntry("CP-2026-0005", 1, "high", "global", ">=4.0.0", patchfeed.Requirement{ID: "CP-2026-0002", Version: 1})
	fx.addEntry("CP-2026-0006", 1, "high", "global", ">=4.0.0")
	stubFeed(t, fx)
	for id, want := range map[string]string{
		"CP-2026-0099": "not in the patch index",
		"CP-2026-0001": "withdrawn",
		"CP-2026-0002": "it is for ELN >=4.0.3",
		"CP-2026-0003": "already contains the fix",
		"CP-2026-0004": "schema 2",
		"CP-2026-0005": "cannot be applied to ELN 4.0.2",
		"CP-2026-0006": "already applied",
		"not-an-id":    "is not a patch id",
	} {
		if _, err := PlanFeedPatch("inst1", id, ""); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", id, err, want)
		}
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)
	if _, err := PlanFeedPatch("inst1", "CP-2026-0006", ""); err == nil || !strings.Contains(err.Error(), "--from") {
		t.Errorf("air-gapped without --from: %v", err)
	}
}

// A private patch is planned (it is named) but needs agreement, as do
// local patches next to it.
func TestPlanFeedPatchPrivateAndLocalPatches(t *testing.T) {
	f := &patchFake{running: "eln\n", outputs: map[string]string{"list": patchListWith("1a2b3c4 Fix the README"), "add": "ok\n"}}
	patchTestSetup(t, f)
	fx := newFixture()
	fx.addEntry("CP-2026-0001", 1, "bugfix", "private", ">=4.0.0")
	stubFeed(t, fx)
	plan, err := PlanFeedPatch("inst1", "CP-2026-0001", "")
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]bool{}
	for _, c := range plan.Confirmations() {
		kinds[c.Kind] = true
	}
	if !kinds[ConfirmPrivate] || !kinds[ConfirmLocalPatches] || kinds[ConfirmRequires] {
		t.Errorf("confirmations %v", kinds)
	}
	var need *ConfirmationNeeded
	if _, err := ApplyFeedPlan(plan, FeedOptions{PrivateConfirmed: true}); !errors.As(err, &need) || need.Kind != ConfirmLocalPatches ||
		!strings.Contains(err.Error(), "make sure of that yourself") || !strings.Contains(err.Error(), "--local-patches-checked") {
		t.Fatalf("local patches: %v", err)
	}
	if _, err := ApplyFeedPlan(plan, FeedOptions{PrivateConfirmed: true, LocalPatchesChecked: true}); err != nil {
		t.Fatal(err)
	}
}

// --from: a copy of the feed in a folder, checked the same way.
func TestPlanFeedPatchFromFolder(t *testing.T) {
	f := &patchFake{running: "eln\n", outputs: map[string]string{"list": patchListNone, "add": "ok\n"}}
	patchTestSetup(t, f)
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)
	fx := newFixture()
	fx.addEntry("CP-2026-0001", 1, "high", "global", ">=4.0.0")
	stubFeed(t, fx)
	folder := t.TempDir()
	_ = os.MkdirAll(filepath.Join(folder, "patches", "CP-2026-0001"), 0755)
	_ = os.WriteFile(filepath.Join(folder, "patches", "index.yml"), fx.indexBytes(t), 0644)
	_ = os.WriteFile(filepath.Join(folder, "patches", "CP-2026-0001", "v1.patch"), fx.files["CP-2026-0001/v1.patch"], 0644)

	plan, err := PlanFeedPatch("inst1", "CP-2026-0001", folder)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyFeedPlan(plan, FeedOptions{}); err != nil {
		t.Fatal(err)
	}
	if len(fx.gets) != 0 {
		t.Errorf("downloaded %v from an air-gapped installation", fx.gets)
	}
	// a changed copy is refused
	_ = os.WriteFile(filepath.Join(folder, "patches", "CP-2026-0001", "v1.patch"), []byte("changed"), 0644)
	plan, _ = PlanFeedPatch("inst1", "CP-2026-0001", folder)
	if _, err := ApplyFeedPlan(plan, FeedOptions{}); err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Errorf("err = %v", err)
	}
}

// A feed patch can't be reverted while an applied feed patch requires it.
func TestRevertGuardNamesDependants(t *testing.T) {
	f := &patchFake{running: "eln\n", outputs: map[string]string{
		"list": patchListWith("aaaa111 CP-2026-0001 v1: Fix", "bbbb222 CP-2026-0002 v1: Fix"), "revert": "ok\n"}}
	patchTestSetup(t, f)
	fx := newFixture()
	fx.addEntry("CP-2026-0001", 1, "low", "global", ">=4.0.0")
	fx.addEntry("CP-2026-0002", 1, "high", "global", ">=4.0.0", patchfeed.Requirement{ID: "CP-2026-0001", Version: 1})
	stubFeed(t, fx)
	if _, err := LoadFeedIndex(RefreshAlways); err != nil {
		t.Fatal(err)
	}
	if _, err := RevertPatch("inst1", "aaaa111"); err == nil || !strings.Contains(err.Error(), "while CP-2026-0002 v1 require it") {
		t.Errorf("err = %v", err)
	}
	if f.lastCall("revert") != nil || f.snapshot != 0 {
		t.Error("the refused revert ran")
	}
	if _, err := RevertPatch("inst1", "bbbb222"); err != nil {
		t.Errorf("the dependant itself: %v", err)
	}
}

// The trace of local patches: found ones are added, gone ones dropped, an
// add records its source, a reset and a fresh app volume clear it; a local
// patch next to feed patches needs agreement.
func TestLocalPatchTrace(t *testing.T) {
	f := &patchFake{running: "eln\n", outputs: map[string]string{"list": patchListWith("1a2b3c4 Fix the README", "aaaa111 CP-2026-0001 v1: Fix"), "add": "ok\n", "reset": "ok\n"}}
	patchTestSetup(t, f)
	list, _ := ListPatches("inst1")
	SyncLocalTrace("inst1", list)
	trace := LocalPatches("inst1")
	if len(trace) != 1 || trace[0].SHA != "1a2b3c4" || trace[0].Source != core.LocalPatchSourceFound {
		t.Fatalf("found: %+v", trace)
	}
	onDisk, _ := os.ReadFile(core.Conf.ConfigFileUsed())
	if !strings.Contains(string(onDisk), "local_patches") {
		t.Errorf("the trace was not saved:\n%s", onDisk)
	}
	list, _ = parsePatchList(patchListWith("aaaa111 CP-2026-0001 v1: Fix"))
	SyncLocalTrace("inst1", list)
	if trace := LocalPatches("inst1"); len(trace) != 0 {
		t.Errorf("a gone patch stayed: %+v", trace)
	}

	// adding next to a feed patch: agreement first, then the source is kept
	src := filepath.Join(t.TempDir(), "0001-Speed-up.patch")
	_ = os.WriteFile(src, feedPatchFile("x", 1), 0644)
	f.lists = []string{patchListWith("aaaa111 CP-2026-0001 v1: Fix")}
	var need *ConfirmationNeeded
	if _, err := AddPatchFromPath("inst1", src, false); !errors.As(err, &need) || need.Kind != ConfirmFeedPatches || f.lastCall("add") != nil {
		t.Fatalf("err = %v", err)
	}
	f.lists = []string{
		patchListWith("aaaa111 CP-2026-0001 v1: Fix"),
		patchListWith("aaaa111 CP-2026-0001 v1: Fix", "5e6f7a8 Speed up"),
	}
	if _, err := AddPatchFromPath("inst1", src, true); err != nil {
		t.Fatal(err)
	}
	trace = LocalPatches("inst1")
	if len(trace) != 1 || trace[0].SHA != "5e6f7a8" || trace[0].Source != "Speed-up.patch" {
		t.Errorf("added: %+v", trace)
	}

	// reset: everything goes
	f.lists = []string{patchListWith("aaaa111 CP-2026-0001 v1: Fix", "5e6f7a8 Speed up")}
	if _, err := ResetPatches("inst1"); err != nil {
		t.Fatal(err)
	}
	if trace := LocalPatches("inst1"); len(trace) != 0 {
		t.Errorf("reset kept %+v", trace)
	}
	// a fresh app volume (upgrade, maintain reset) clears it too
	setLocalPatches("inst1", []LocalPatch{{SHA: "1111111", Subject: "x", Source: "found"}})
	if !AfterFreshAppVolume("inst1") || len(LocalPatches("inst1")) != 0 {
		t.Error("a fresh app volume kept the trace")
	}
}

// What the checks found: a critical line only for critical patches;
// AfterFreshAppVolume offers again what applies to the (new) version.
func TestCriticalPatchesOnlyCritical(t *testing.T) {
	f := &patchFake{running: "eln\n", outputs: map[string]string{"list": patchListWith("aaaa111 CP-2026-0003 v1: Fix")}}
	patchTestSetup(t, f)
	fx := newFixture()
	fx.addEntry("CP-2026-0001", 1, "bugfix", "global", ">=4.0.0")
	fx.addEntry("CP-2026-0002", 1, "critical", "global", ">=4.0.0", patchfeed.Requirement{ID: "CP-2026-0001", Version: 1})
	fx.addEntry("CP-2026-0003", 1, "critical", "global", ">=4.0.0")
	fx.addEntry("CP-2026-0004", 1, "high", "global", ">=4.0.0")
	fx.addEntry("CP-2026-0005", 1, "critical", "private", ">=4.0.0")
	stubFeed(t, fx)

	DailyFeedCheck()
	lines := CriticalPatches()
	if len(lines) != 1 || lines[0].ID != "CP-2026-0002" || !strings.Contains(lines[0].Message, "CRITICAL patch CP-2026-0002 for inst1: Fix CP-2026-0002. Apply: ") ||
		!strings.Contains(lines[0].Message, "instance settings patch add --feed CP-2026-0002") {
		t.Errorf("lines %+v", lines)
	}
	st := ReadFeedState().Instances["inst1"]
	chain := map[string]string{}
	for _, o := range st.Offers {
		chain[o.ID] = o.ChainSeverity
	}
	if chain["CP-2026-0001"] != "critical" || chain["CP-2026-0004"] != "high" || len(st.Offers) != 3 {
		t.Errorf("offers %+v", st.Offers)
	}
	content, _ := os.ReadFile(feedStatePath())
	var raw map[string]any
	if err := json.Unmarshal(content, &raw); err != nil {
		t.Errorf("state is not JSON: %v", err)
	}
	if lost := FeedPatchesLost("inst1"); len(lost) != 1 || lost[0] != "CP-2026-0003 v1" {
		t.Errorf("lost %v", lost)
	}
	// after a fresh app volume, CP-2026-0003 is offered again
	AfterFreshAppVolume("inst1")
	if lines := CriticalPatches(); len(lines) != 2 {
		t.Errorf("after a fresh app volume: %+v", lines)
	}
	// a stopped instance is not read by the daily check
	f.running = ""
	f.calls = nil
	DailyFeedCheck()
	if f.lastCall("list") != nil {
		t.Error("the daily check started a container to read a stopped instance")
	}
}
