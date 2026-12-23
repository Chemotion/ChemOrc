package patch

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/compose"
)

// patchFake stands in for docker: `compose ps --services` answers with the
// running services, `chemotion patch ...` with the given output/error per
// subcommand. It records every chemotion argv and, for `add`, what was
// staged on the host at that moment.
type patchFake struct {
	running  string            // compose ps --status running --services
	outputs  map[string]string // by patch subcommand (list, add, revert, reset)
	lists    []string          // successive answers to list, before outputs["list"]
	errs     map[string]error
	calls    [][]string
	staged   []string // files in the staging folder during `add`
	snapshot int
}

func patchTestSetup(t *testing.T, f *patchFake) (instanceDir string) {
	t.Helper()
	coretest.CoreTestFixture(t)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "name"), "inst1-123")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "image"), "complat/chemotion:eln-4.0.2")
	// the record of local patches is written to chem_orc.yml
	core.Conf.Set("version", "3.0")
	core.Conf.Set(core.JoinKey(core.StateWord, "version"), core.VersionCLI)
	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	if err := core.Conf.WriteConfig(); err != nil {
		t.Fatal(err)
	}
	instanceDir = core.WorkPath(core.InstancesWord, "inst1-123")
	if err := os.MkdirAll(instanceDir, 0755); err != nil {
		t.Fatal(err)
	}
	origExec, origCall, origSnap, origWait := core.ExecCommandDir, core.CallVirtualizerDir, PatchSnapshot, compose.WaitForELN
	t.Cleanup(func() {
		core.ExecCommandDir, core.CallVirtualizerDir, PatchSnapshot, compose.WaitForELN = origExec, origCall, origSnap, origWait
	})
	compose.WaitForELN = func(string) error { return nil }
	PatchSnapshot = func(string, string) error { f.snapshot++; return nil }
	core.CallVirtualizerDir = func(dir string, args []string) error {
		f.calls = append(f.calls, args)
		return nil
	}
	core.ExecCommandDir = func(dir string, _ io.Reader, _ string, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		if strings.Contains(joined, "ps --status running --services") {
			return []byte(f.running), nil
		}
		_, after, ok := strings.Cut(joined, "chemotion patch ")
		if !ok {
			t.Fatalf("unexpected command: %s", joined)
		}
		f.calls = append(f.calls, args)
		sub := strings.Fields(after)[0]
		if sub == "add" {
			_ = filepath.WalkDir(filepath.Join(dir, core.PatchStagingFolder), func(p string, d os.DirEntry, err error) error {
				if err == nil && !d.IsDir() {
					rel, _ := filepath.Rel(filepath.Join(dir, core.PatchStagingFolder), p)
					f.staged = append(f.staged, filepath.ToSlash(rel))
				}
				return nil
			})
		}
		out := f.outputs[sub]
		if sub == "list" && len(f.lists) > 0 {
			out, f.lists = f.lists[0], f.lists[1:]
		}
		return []byte("bash: cannot set terminal process group (-1): Inappropriate ioctl for device\nbash: no job control in this shell\n" + out), f.errs[sub]
	}
	return instanceDir
}

// lastCall is the last `chemotion patch <sub>` argv the fake saw (a change
// is followed by a list that updates the record of local patches).
func (f *patchFake) lastCall(sub string) []string {
	for _, v := range slices.Backward(f.calls) {
		if strings.Contains(strings.Join(v, " "), "chemotion patch "+sub) {
			return v
		}
	}
	return nil
}

const (
	patchListNone = "[patch] no patches: /chemotion/app is the v4.0.2 release tree.\n"
	patchListTwo  = `[patch] patches on top of v4.0.2 (git describe: v4.0.2-3-g1a2b3c4-dirty):
  989d489 2026-11-10 Fix the README
        from: 0001-Fix-the-README.patch 0123456789abcdef0123456789abcdef01234567
  5e6f7a8 2026-11-11 Speed up the search
        from: https://example.org/eln.git 89abcdef0123456789abcdef0123456789abcdef
  1a2b3c4 2026-11-12 Revert "Fix the README"
        from:
`
)

func TestParsePatchList(t *testing.T) {
	list, err := parsePatchList(core.CleanPatchOutput(patchListNone))
	if err != nil || list.Release != "v4.0.2" || len(list.Patches) != 0 {
		t.Fatalf("no patches: got %+v, %v", list, err)
	}

	list, err = parsePatchList(patchListTwo)
	if err != nil {
		t.Fatal(err)
	}
	if list.Release != "v4.0.2" || len(list.Patches) != 2 {
		t.Fatalf("got %+v, want two patches on v4.0.2 (the revert folded in)", list)
	}
	readme, search := list.Patches[0], list.Patches[1]
	if readme.SHA != "989d489" || !readme.Reverted || readme.RevertedBy != "1a2b3c4" || readme.Source != "0001-Fix-the-README.patch 0123456789abcdef0123456789abcdef01234567" {
		t.Errorf("README patch = %+v, want reverted by 1a2b3c4", readme)
	}
	if search.Reverted || search.Date != "2026-11-11" || search.Subject != "Speed up the search" {
		t.Errorf("search patch = %+v, want applied", search)
	}
	if list.Applied() != 1 {
		t.Errorf("Applied() = %d, want 1", list.Applied())
	}

	if _, err := parsePatchList("something else entirely"); err == nil {
		t.Error("expected an error for output that is not a patch list")
	}
}

// A revert that is itself reverted puts the patch back in effect, in both
// spellings git uses for it.
func TestFoldRevertsOfReverts(t *testing.T) {
	for _, again := range []string{`Revert "Revert "A""`, `Reapply "A"`} {
		got := foldReverts([]PatchEntry{
			{SHA: "aaaa", Subject: "A"},
			{SHA: "bbbb", Subject: `Revert "A"`},
			{SHA: "cccc", Subject: again},
		})
		if len(got) != 1 || got[0].SHA != "aaaa" || got[0].Reverted {
			t.Errorf("%s: got %+v, want A applied and the reverts folded", again, got)
		}
	}
	// A revert whose patch isn't listed stays an entry of its own.
	got := foldReverts([]PatchEntry{{SHA: "bbbb", Subject: `Revert "gone"`}})
	if len(got) != 1 || got[0].Reverted {
		t.Errorf("got %+v, want the lone revert kept as applied", got)
	}
}

// eln running: exec in it; eln down: a one-off eln container that starts nothing
// else. The job-control noise of `bash -i` is dropped either way.
func TestListPatchesWhereItRuns(t *testing.T) {
	for _, tc := range []struct {
		running string
		want    string
	}{
		{"db\neln\nworker\n", "compose exec -T eln chemotion patch list"},
		{"db\n", "compose run --rm --no-deps --cap-add DAC_OVERRIDE -T eln chemotion patch list"},
		{"", "compose run --rm --no-deps --cap-add DAC_OVERRIDE -T eln chemotion patch list"},
	} {
		f := &patchFake{running: tc.running, outputs: map[string]string{"list": patchListNone}}
		patchTestSetup(t, f)
		list, err := ListPatches("inst1")
		if err != nil || list.Release != "v4.0.2" {
			t.Fatalf("running %q: got %+v, %v", tc.running, list, err)
		}
		if got := strings.Join(f.calls[0], " "); got != tc.want {
			t.Errorf("running %q: ran %q, want %q", tc.running, got, tc.want)
		}
	}
}

// ELN 3.x images have no patch command: every operation refuses clearly,
// before a snapshot or anything else.
func TestPatchUnsupportedImage(t *testing.T) {
	f := &patchFake{
		running: "eln\n",
		outputs: map[string]string{"list": "Unknown command: patch\n"},
		errs:    map[string]error{"list": errors.New("exit status 2")},
	}
	patchTestSetup(t, f)
	dir := t.TempDir()
	patchFile := filepath.Join(dir, "0001-x.patch")
	_ = os.WriteFile(patchFile, []byte("From abc\nSubject: x\n---\ndiff --git a/README.md b/README.md\n"), 0644)

	ops := map[string]func() error{
		"list":   func() error { _, err := ListPatches("inst1"); return err },
		"add":    func() error { _, err := AddPatchFromPath("inst1", patchFile, false); return err },
		"revert": func() error { _, err := RevertPatch("inst1", "989d489"); return err },
		"reset":  func() error { _, err := ResetPatches("inst1"); return err },
	}
	for name, op := range ops {
		if err := op(); !errors.Is(err, ErrPatchUnsupported) {
			t.Errorf("%s: err = %v, want ErrPatchUnsupported", name, err)
		}
	}
	if f.snapshot != 0 {
		t.Errorf("took %d snapshots on an image that cannot patch", f.snapshot)
	}
}

func TestAddPatchFromRepo(t *testing.T) {
	sha := "0123456789ABCDEF0123456789abcdef01234567"
	f := &patchFake{running: "eln\n", outputs: map[string]string{"list": patchListNone, "add": "[patch] applied 0123456789 as 1a2b3c4: x\n"}}
	patchTestSetup(t, f)

	out, err := AddPatchFromRepo("inst1", "https://example.org/eln.git", []string{sha}, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "applied 0123456789") || strings.Contains(out, "job control") {
		t.Errorf("output = %q", out)
	}
	last := strings.Join(f.lastCall("add"), " ")
	if !strings.HasSuffix(last, "chemotion patch add https://example.org/eln.git "+strings.ToLower(sha)) {
		t.Errorf("ran %q", last)
	}
	if f.snapshot != 1 {
		t.Errorf("snapshots = %d, want 1 before the add", f.snapshot)
	}

	for _, tc := range []struct {
		url  string
		shas []string
	}{
		{"https://example.org/eln.git", nil},
		{"https://example.org/eln.git", []string{"989d489"}}, // not a full SHA
		{"--upload-pack=evil", []string{sha}},
		{"", []string{sha}},
		{"ext::sh -c evil", []string{sha}},
		{"file:///etc", []string{sha}},
		{"/etc/passwd", []string{sha}},
		{"./repo", []string{sha}},
		{"../repo.git", []string{sha}},
		{"repo.git", []string{sha}},
		{"https://example.org/eln.git\n--x", []string{sha}},
		{"https://example.org/a b", []string{sha}},
	} {
		if _, err := AddPatchFromRepo("inst1", tc.url, tc.shas, false); err == nil {
			t.Errorf("AddPatchFromRepo(%q, %v) succeeded, want an error", tc.url, tc.shas)
		}
	}
}

// Air-gapped: a repository add would make the container fetch from the
// network and is refused; patch files work.
func TestAddPatchAirgapped(t *testing.T) {
	f := &patchFake{running: "eln\n", outputs: map[string]string{"list": patchListNone, "add": "[patch] applied\n"}}
	patchTestSetup(t, f)
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)

	_, err := AddPatchFromRepo("inst1", "https://example.org/eln.git", []string{"0123456789abcdef0123456789abcdef01234567"}, false)
	if err == nil || !strings.Contains(err.Error(), "air-gapped") {
		t.Fatalf("err = %v, want an air-gap refusal", err)
	}
	if len(f.calls) != 0 || f.snapshot != 0 {
		t.Errorf("the refusal ran %v and %d snapshots", f.calls, f.snapshot)
	}

	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "0001-x.patch"), []byte("From abc\n\ndiff --git a/x b/x\n"), 0644)
	if _, err := AddPatchFromPath("inst1", dir, false); err != nil {
		t.Errorf("a patch folder must work air-gapped: %v", err)
	}
}

// A folder: its *.patch files (only those, as the image takes them) are
// staged in shared/pullin/patches/, passed as the matching /shared path and
// removed again; a single file is passed as a file.
func TestAddPatchFromPathStagesAndCleansUp(t *testing.T) {
	f := &patchFake{running: "", outputs: map[string]string{"list": patchListNone, "add": "[patch] applied\n"}}
	instanceDir := patchTestSetup(t, f)

	src := t.TempDir()
	body := []byte("From 0123456789abcdef0123456789abcdef01234567 Mon Sep 17 00:00:00 2001\nSubject: x\n---\ndiff --git a/README.md b/README.md\n")
	for _, n := range []string{"0002-b.patch", "0001-a.patch"} {
		_ = os.WriteFile(filepath.Join(src, n), body, 0644)
	}
	_ = os.WriteFile(filepath.Join(src, "notes.txt"), []byte("not a patch"), 0644)

	if _, err := AddPatchFromPath("inst1", src, false); err != nil {
		t.Fatal(err)
	}
	add := f.lastCall("add")
	target := add[len(add)-1]
	if !strings.HasPrefix(target, core.PatchContainerFolder+"/add-") || strings.HasSuffix(target, ".patch") {
		t.Errorf("add target = %q, want a staging folder below %s", target, core.PatchContainerFolder)
	}
	if strings.Join(add[:len(add)-1], " ") != "compose run --rm --no-deps --cap-add DAC_OVERRIDE -T eln chemotion patch add" {
		t.Errorf("ran %q", strings.Join(add, " "))
	}
	if len(f.staged) != 2 || !strings.HasSuffix(f.staged[0], "/0001-a.patch") || !strings.HasSuffix(f.staged[1], "/0002-b.patch") {
		t.Errorf("staged %v, want the two .patch files only", f.staged)
	}
	if _, err := os.Stat(filepath.Join(instanceDir, core.PatchStagingFolder)); !os.IsNotExist(err) {
		t.Errorf("the staging folder is still there (err %v); eln would copy it into its app folder", err)
	}

	f.staged = nil
	if _, err := AddPatchFromPath("inst1", filepath.Join(src, "0001-a.patch"), false); err != nil {
		t.Fatal(err)
	}
	add = f.lastCall("add")
	if target := add[len(add)-1]; !strings.HasSuffix(target, "/0001-a.patch") {
		t.Errorf("single file add target = %q", target)
	}

	// Not format-patch output, an empty folder, a missing path: refused
	// before the snapshot.
	before := f.snapshot
	_ = os.WriteFile(filepath.Join(src, "bad.patch"), []byte("just text\n"), 0644)
	for _, p := range []string{filepath.Join(src, "bad.patch"), t.TempDir(), filepath.Join(src, "missing")} {
		if _, err := AddPatchFromPath("inst1", p, false); err == nil {
			t.Errorf("AddPatchFromPath(%s) succeeded, want an error", p)
		}
	}
	if f.snapshot != before {
		t.Errorf("a refused add took a snapshot")
	}
}

func TestAddPatchLeavesOutAppliedPatches(t *testing.T) {
	const readme, search, other = "0123456789abcdef0123456789abcdef01234567", "89abcdef0123456789abcdef0123456789abcdef", "ffffffffffffffffffffffffffffffffffffffff"
	f := &patchFake{running: "eln\n", outputs: map[string]string{"list": patchListTwo, "add": "[patch] applied\n"}}
	patchTestSetup(t, f)
	file := func(dir, name, sha string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("From "+sha+" Mon Sep 17 00:00:00 2001\nSubject: x\n---\ndiff --git a/x b/x\n"), 0644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	dir := t.TempDir()
	applied := file(dir, "1.patch", search)

	// applied already, as a file and from a repository: refused, untouched
	_, errFile := AddPatchFromPath("inst1", applied, false)
	_, errRepo := AddPatchFromRepo("inst1", "https://example.org/eln.git", []string{search}, false)
	for _, err := range []error{errFile, errRepo} {
		if err == nil || !strings.Contains(err.Error(), "already has this: 5e6f7a8 (Speed up the search)") {
			t.Errorf("err = %v, want a refusal that names the patch", err)
		}
	}
	if f.snapshot != 0 || f.lastCall("add") != nil {
		t.Errorf("the refusal took %d snapshots and ran %v", f.snapshot, f.lastCall("add"))
	}

	// a reverted patch can come back, one that gives no commit is not judged
	file(dir, "2.patch", readme)
	file(dir, "3.patch", strings.Repeat("0", 40))
	if _, err := AddPatchFromPath("inst1", dir, false); err != nil {
		t.Fatal(err)
	}
	if len(f.staged) != 2 || !strings.HasSuffix(f.staged[0], "/2.patch") || !strings.HasSuffix(f.staged[1], "/3.patch") {
		t.Errorf("staged %v, want the two that are not applied", f.staged)
	}
	if _, err := AddPatchFromRepo("inst1", "https://example.org/eln.git", []string{search, other}, false); err != nil {
		t.Fatal(err)
	}
	if last := strings.Join(f.lastCall("add"), " "); !strings.HasSuffix(last, "eln.git "+other) {
		t.Errorf("ran %q, want only the patch that is not applied", last)
	}
}

func TestRevertPatch(t *testing.T) {
	f := &patchFake{running: "eln\n", outputs: map[string]string{"list": patchListTwo, "revert": "[patch] reverted 5e6f7a8 as 9f9f9f9.\n"}}
	patchTestSetup(t, f)

	if _, err := RevertPatch("inst1", "5e6f7a8"); err != nil {
		t.Fatal(err)
	}
	if last := strings.Join(f.lastCall("revert"), " "); last != "compose exec -T eln chemotion patch revert 5e6f7a8" {
		t.Errorf("ran %q", last)
	}
	if f.snapshot != 1 {
		t.Errorf("snapshots = %d, want 1", f.snapshot)
	}
	// Already reverted, or not a SHA at all: refused without running revert.
	calls := len(f.calls)
	if _, err := RevertPatch("inst1", "989d489"); err == nil || !strings.Contains(err.Error(), "already reverted") {
		t.Errorf("err = %v, want 'already reverted'", err)
	}
	if _, err := RevertPatch("inst1", "--hard"); err == nil {
		t.Error("a non-SHA argument was accepted")
	}
	// A SHA that is not in the list (e.g. from before the patch was added
	// again): refused before any snapshot.
	if _, err := RevertPatch("inst1", "71b6db6"); err == nil || !strings.Contains(err.Error(), "not a patch of inst1") {
		t.Errorf("err = %v, want 'not a patch of inst1'", err)
	}
	if f.snapshot != 1 {
		t.Errorf("snapshots = %d after refusals, want still 1", f.snapshot)
	}
	for _, c := range f.calls[calls:] {
		if strings.Contains(strings.Join(c, " "), " revert ") {
			t.Errorf("ran %v after a refusal", c)
		}
	}
}

func TestRevertPatchReportsImageError(t *testing.T) {
	f := &patchFake{
		running: "eln\n",
		outputs: map[string]string{"list": patchListTwo, "revert": "[patch] ERROR: reverting 5e6f7a8 conflicts with a later patch: revert that one first.\n"},
		errs:    map[string]error{"revert": errors.New("exit status 1")},
	}
	patchTestSetup(t, f)
	_, err := RevertPatch("inst1", "5e6f7a8")
	if err == nil || !strings.Contains(err.Error(), "conflicts with a later patch") {
		t.Errorf("err = %v, want the image's own message", err)
	}
}

func TestResetPatches(t *testing.T) {
	f := &patchFake{running: "eln\n", outputs: map[string]string{"list": patchListNone}}
	patchTestSetup(t, f)
	out, err := ResetPatches("inst1")
	if err != nil || !strings.Contains(out, "no patches") || f.snapshot != 0 {
		t.Errorf("reset without patches: %q, %v, %d snapshots; want a no-op", out, err, f.snapshot)
	}

	f.outputs["list"] = patchListTwo
	f.outputs["reset"] = "[patch] back to v4.0.2 (was 1a2b3c4; recoverable with: git -C /chemotion/app reset --keep 1a2b3c4).\n"
	out, err = ResetPatches("inst1")
	if err != nil || !strings.Contains(out, "back to v4.0.2") || f.snapshot != 1 {
		t.Errorf("reset: %q, %v, %d snapshots", out, err, f.snapshot)
	}
}

func TestRestartAfterPatch(t *testing.T) {
	f := &patchFake{running: "db\neln\nworker\n"}
	patchTestSetup(t, f)
	waited, answer := 0, error(nil)
	compose.WaitForELN = func(string) error { waited++; return answer }
	if err := RestartAfterPatch("inst1"); err != nil || waited != 1 {
		t.Fatalf("err %v, waited %d times for the ELN", err, waited)
	}
	if got := strings.Join(f.calls[0], " "); got != "compose restart --timeout "+core.StopTimeoutSeconds+" eln worker" {
		t.Errorf("ran %q", got)
	}

	f.calls, f.running = nil, ""
	if err := RestartAfterPatch("inst1"); err != nil || len(f.calls) != 0 {
		t.Errorf("stopped instance: %v, ran %v; want nothing", err, f.calls)
	}

	// only the worker runs: nothing to wait for
	f.running = "db\nworker\n"
	if err := RestartAfterPatch("inst1"); err != nil || waited != 1 {
		t.Errorf("worker alone: %v, waited %d times", err, waited)
	}

	// an ELN that does not come back is said, with what to do
	f.running, answer = "eln\n", errors.New("eln exited")
	if err := RestartAfterPatch("inst1"); err == nil || !strings.Contains(err.Error(), "eln exited") || !strings.Contains(err.Error(), "revert it") {
		t.Errorf("err = %v", err)
	}
}

func TestPatchUnknownInstance(t *testing.T) {
	patchTestSetup(t, &patchFake{})
	if _, err := ListPatches("nope"); err == nil {
		t.Error("expected an error for an unknown instance")
	}
}

// A patch the image lists twice (applied, then reverted) is one row, in the
// order of its first appearance; a later line for it that says it was
// reverted marks it so, and an ordinary repeat adds nothing.
func TestParsePatchListFoldsRepeatedPatches(t *testing.T) {
	out := `[patch] patches on top of v4.0.2 (git describe: v4.0.2-3-g1a2b3c4):
  989d489 2026-11-10 Fix the README
        from: 0001-Fix-the-README.patch 0123456789abcdef0123456789abcdef01234567
  5e6f7a8 2026-11-11 Speed up the search
        from: 0002.patch
  989d489 2026-11-10 Fix the README (reverted)
        from: 0001-Fix-the-README.patch 0123456789abcdef0123456789abcdef01234567
  5e6f7a8abc 2026-11-11 Speed up the search
        from: 0002.patch
`
	list, err := parsePatchList(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Patches) != 2 || list.Patches[0].SHA != "989d489" || list.Patches[1].SHA != "5e6f7a8" {
		t.Fatalf("patches = %+v, want one row each in first-appearance order", list.Patches)
	}
	if !list.Patches[0].Reverted || list.Patches[0].Subject != "Fix the README" {
		t.Errorf("README = %+v, want reverted with its plain subject", list.Patches[0])
	}
	if list.Patches[1].Reverted || list.Applied() != 1 {
		t.Errorf("search = %+v applied=%d", list.Patches[1], list.Applied())
	}
}

// The remote addresses the container may fetch from.
func TestPatchRemoteRepoForms(t *testing.T) {
	for _, ok := range []string{"https://example.org/eln.git", "ssh://git@example.org/x/eln.git", "git@example.org:x/eln.git", "git://example.org/eln.git", "https://user@example.org:8443/eln"} {
		if !patchRemoteRepo.MatchString(ok) {
			t.Errorf("%q was refused", ok)
		}
	}
	for _, bad := range []string{"/etc/passwd", "./repo", "-x@y:z", "ssh://-oProxyCommand=x/y", "git@-host:x", "ext::sh -c x", "file:///x", "https://", "git@host:", "https://example.org/a\x01b", "git@example.org:x/a\x7fb", "https://example.org/a\u0000"} {
		if patchRemoteRepo.MatchString(bad) {
			t.Errorf("%q was accepted", bad)
		}
	}
}
