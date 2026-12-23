package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/patch"
	"github.com/Chemotion/chemOrc/engine/patchfeed"
	"github.com/spf13/cobra"
)

// writeFeedState leaves what a check of the patch feed found.
func writeFeedState(t *testing.T, instance string, offers ...patch.FeedOffer) {
	t.Helper()
	state := map[string]any{"instances": map[string]any{instance: map[string]any{"eln": "4.0.2", "checked": time.Now().UTC(), "offers": offers}}}
	content, _ := json.Marshal(state)
	if err := os.WriteFile(core.WorkPath(core.PatchFeedStateFilename), content, 0600); err != nil {
		t.Fatal(err)
	}
}

// Only critical patches get the red line on every interactive run; quiet
// runs and scheduled jobs print nothing; `instance check status` lists
// every severity.
func TestCriticalPatchLine(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	planted := &cobra.Command{Use: "plantedpatch", Hidden: true, RunE: func(*cobra.Command, []string) error { return nil }}
	rootCmd.AddCommand(planted)
	defer rootCmd.RemoveCommand(planted)
	writeFeedState(t, "testinst",
		patch.FeedOffer{ID: "CP-2026-0001", Version: 1, Subject: "Escape the export name", Severity: "critical", ChainSeverity: "critical"},
		patch.FeedOffer{ID: "CP-2026-0002", Version: 1, Subject: "Fix the search", Severity: "high", ChainSeverity: "high"},
		patch.FeedOffer{ID: "CP-2026-0003", Version: 1, Subject: "Fix a typo", Severity: "bugfix", ChainSeverity: "critical"},
	)
	run := func(cron bool, args ...string) string {
		t.Helper()
		env := ""
		if cron {
			env = core.IfaceCron
		}
		t.Setenv(core.InvokedByEnv, env)
		return captureOutput(func() {
			rootCmd.SetArgs(args)
			_ = Execute()
		})
	}
	console := run(false, "plantedpatch")
	if n := strings.Count(console, "CRITICAL patch"); n != 1 ||
		!strings.Contains(console, "CRITICAL patch CP-2026-0001 for testinst: Escape the export name. Apply: chemOrc instance settings patch add --feed CP-2026-0001") {
		t.Errorf("interactive run: %d lines:\n%s", n, console)
	}
	if strings.Contains(console, "CP-2026-0002") {
		t.Errorf("a high patch got a line on every command:\n%s", console)
	}
	if console := run(true, "plantedpatch"); strings.Contains(console, "CRITICAL") {
		t.Errorf("a scheduled job printed the line:\n%s", console)
	}
	setModes(true, false)
	if console := run(false, "plantedpatch"); console != "" && strings.Contains(console, "CRITICAL") {
		t.Errorf("a quiet run printed:\n%s", console)
	}
	setModes(false, false)
	console = run(false, "instance", "check", "status", "-i", "testinst")
	if !strings.Contains(console, "Patches: 3 offered by the feed: CP-2026-0001 v1 critical, CP-2026-0002 v1 high, CP-2026-0003 v1 critical") {
		t.Errorf("status:\n%s", console)
	}
}

// feedFolder writes a copy of a feed (index and files) into a folder, as
// an air-gapped admin brings it: CP-2026-0002 (high) requires CP-2026-0001.
func feedFolder(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeFeedCopy(t, dir)
	return dir
}

// writeFeedCopy writes the feed of feedFolder into dir.
func writeFeedCopy(t *testing.T, dir string) {
	t.Helper()
	idx := &patchfeed.Index{Schema: 1, Generated: time.Date(2026, 12, 8, 13, 0, 0, 0, time.UTC)}
	for i, sev := range []string{"bugfix", "high"} {
		id := fmt.Sprintf("CP-2026-000%d", i+1)
		content := []byte(fmt.Sprintf("From 0123456789abcdef0123456789abcdef01234567 Mon Sep 17 00:00:00 2001\nSubject: [PATCH] %s v1: Fix %d\n\n---\ndiff --git a/a b/a\n", id, i))
		e := patchfeed.Entry{ID: id, Version: 1, PatchSchema: 1, Subject: fmt.Sprintf("Fix %d", i), File: patchfeed.FileName(id, 1),
			SHA256: patchfeed.SHA256(content), AppliesTo: ">=4.0.0", Severity: sev, Scope: "global", RequiresRestart: true}
		if i == 1 {
			e.Requires = []patchfeed.Requirement{{ID: "CP-2026-0001", Version: 1}}
		}
		idx.Patches = append(idx.Patches, e)
		if err := os.MkdirAll(filepath.Join(dir, id), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, id, "v1.patch"), content, 0644); err != nil {
			t.Fatal(err)
		}
	}
	out, err := idx.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.yml"), out, 0644); err != nil {
		t.Fatal(err)
	}
}

// setModes sets quiet and dry-run for the next run. A run's config write
// leaves both as explicit values that shadow --quiet and --dry-run (see
// core.WriteConfig), so later runs in one test set them directly.
func setModes(quiet, dryRun bool) {
	resetCommandFlagsRecursively(rootCmd)
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), quiet)
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), dryRun)
}

func feedAdds(calls []string) (adds []string) {
	for _, c := range calls {
		if strings.Contains(c, "chemotion patch add") {
			adds = append(adds, c)
		}
	}
	return adds
}

// add --feed in quiet mode: a missing requirement stops it unless
// --with-requires; --dry-run shows the plan and changes nothing.
func TestPatchAddFeed(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "image"), "complat/chemotion:eln-4.0.2")
	calls := patchCLIStub(t, "", map[string]string{"list": "[patch] no patches: /chemotion/app is the v4.0.2 release tree.\n", "add": "[patch] applied\n"}, nil)
	from := feedFolder(t)

	setModes(true, false)
	rootCmd.SetArgs([]string{"instance", "settings", "patch", "add", "--feed", "CP-2026-0002", "--from", from})
	if err := rootCmd.Execute(); err == nil || !strings.Contains(err.Error(), "CP-2026-0001 v1") || !strings.Contains(err.Error(), "--with-requires") {
		t.Errorf("without --with-requires: %v", err)
	}
	if adds := feedAdds(*calls); len(adds) != 0 {
		t.Fatalf("applied without agreement: %v", adds)
	}

	setModes(false, true)
	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "settings", "patch", "add", "--feed", "CP-2026-0002", "--from", from})
		if err := rootCmd.Execute(); err != nil {
			t.Errorf("dry-run: %v", err)
		}
	})
	if !strings.Contains(output, "apply CP-2026-0001 v1 (required)") || !strings.Contains(output, "[DRY-RUN] would take a snapshot") {
		t.Errorf("dry-run output:\n%s", output)
	}
	if adds := feedAdds(*calls); len(adds) != 0 {
		t.Fatalf("dry-run applied: %v", adds)
	}
	setModes(true, false)
	rootCmd.SetArgs([]string{"instance", "settings", "patch", "add", "--feed", "CP-2026-0002", "--from", from, "--with-requires"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("with --with-requires: %v", err)
	}
	adds := feedAdds(*calls)
	if len(adds) != 2 || !strings.HasSuffix(adds[0], "CP-2026-0001-v1.patch") || !strings.HasSuffix(adds[1], "CP-2026-0002-v1.patch") {
		t.Errorf("adds %v", adds)
	}
}

// available draws the tree (dependants indented) and notes local patches.
func TestPatchAvailableTree(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "image"), "complat/chemotion:eln-4.0.2")
	patchCLIStub(t, "eln\n", map[string]string{"list": `[patch] patches on top of v4.0.2 (git describe: v4.0.2-1-g1a2b3c4):
  1a2b3c4 2026-11-10 Fix the README
        from: 0001-Fix-the-README.patch
`}, nil)
	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "settings", "patch", "available", "--from", feedFolder(t)})
		if err := rootCmd.Execute(); err != nil {
			t.Errorf("available: %v", err)
		}
	})
	if !strings.Contains(output, "\n  CP-2026-0001 v1  high (via a patch that requires it)  available") ||
		!strings.Contains(output, "\n    CP-2026-0002 v1  high      available") {
		t.Errorf("tree:\n%s", output)
	}
	if !strings.Contains(output, "testinst has 1 local patch(es) — check compatibility yourself") {
		t.Errorf("no local-patch note:\n%s", output)
	}
}

// A local patch next to feed patches: quiet mode needs
// --local-patches-checked.
func TestPatchAddLocalNextToFeedPatches(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	calls := patchCLIStub(t, "eln\n", map[string]string{"list": `[patch] patches on top of v4.0.2 (git describe: v4.0.2-1-g1a2b3c4):
  aaaa111 2026-11-10 CP-2026-0001 v1: Fix 0
        from: CP-2026-0001-v1.patch
`, "add": "[patch] applied\n"}, nil)
	src := filepath.Join(t.TempDir(), "0001-a.patch")
	if err := os.WriteFile(src, []byte("From x\nSubject: a\n---\ndiff --git a/README.md b/README.md\n"), 0644); err != nil {
		t.Fatal(err)
	}
	setModes(true, false)
	rootCmd.SetArgs([]string{"instance", "settings", "patch", "add", src})
	if err := rootCmd.Execute(); err == nil || !strings.Contains(err.Error(), "--local-patches-checked") || !strings.Contains(err.Error(), "CP-2026-0001 v1") {
		t.Errorf("err = %v", err)
	}
	if len(feedAdds(*calls)) != 0 {
		t.Fatal("added without agreement")
	}
	setModes(true, false)
	rootCmd.SetArgs([]string{"instance", "settings", "patch", "add", src, "--local-patches-checked"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if len(feedAdds(*calls)) != 1 {
		t.Errorf("adds %v", *calls)
	}
}

// A feed that has no index yet is said so, by `patch available` and by
// `instance check status`, without an error.
func TestNoPatchesPublishedYet(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	output := captureOutput(func() { printAvailable(&patch.AvailableReport{Instance: "testinst", NotPublished: true}) })
	if !strings.Contains(output, "No patches published yet.") {
		t.Errorf("available:\n%s", output)
	}
	state, _ := json.Marshal(map[string]any{"notPublished": time.Now().UTC()})
	if err := os.WriteFile(core.WorkPath(core.PatchFeedStateFilename), state, 0600); err != nil {
		t.Fatal(err)
	}
	output = captureOutput(func() { reportPatchFeed("testinst") })
	if !strings.Contains(output, "Patches: no patches published yet.") {
		t.Errorf("check status:\n%s", output)
	}
}

// With nothing to list, the commands say so in a sentence.
func TestPatchListAndAvailableSayWhenEmpty(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	patchCLIStub(t, "eln\n", map[string]string{"list": "[patch] no patches: /chemotion/app is the v4.0.2 release tree.\n"}, nil)
	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "settings", "patch", "list"})
		if err := rootCmd.Execute(); err != nil {
			t.Errorf("list: %v", err)
		}
	})
	if !strings.Contains(output, "No patches applied.") {
		t.Errorf("list:\n%s", output)
	}
	output = captureOutput(func() { printAvailable(&patch.AvailableReport{Instance: "testinst", ELN: "4.0.2"}) })
	if !strings.Contains(output, "No patches available for ELN 4.0.2.") || strings.Contains(output, "none") {
		t.Errorf("available:\n%s", output)
	}
}
