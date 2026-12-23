package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// TestManageUpgradeCLI closes a zero-coverage gap: `instance upgrade` had no
// CLI-layer test at all before this (only engine.InstanceUpgrade was tested).
func TestManageUpgradeCLI(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	// engine.InstanceUpgrade reads the existing instance's real compose.yml
	// from disk (to migrate its exposed port) — the default testinst fixture
	// only registers Conf entries, not an on-disk instance directory.
	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatalf("failed to create instance dir: %v", err)
	}
	composeContent := "services:\n  eln:\n    image: eln-image:4.0.0\n    ports:\n      - \"4000:4000\"\n"
	if err := core.WriteFileDefault(core.JoinPath(instDir, core.ComposeFilename), []byte(composeContent)); err != nil {
		t.Fatalf("failed to write fixture compose.yml: %v", err)
	}

	// --pull-only in quiet mode: pull path only, no upgrade attempted, no
	// interactive prompts (would hang without the stub prompter).
	rootCmd.SetArgs([]string{"--quiet", "instance", "upgrade", "--pull-only", "--use", "embedded"})
	if err := rootCmd.Execute(); err != nil {
		t.Errorf("manage upgrade --pull-only failed: %v", err)
	}
	// Cobra flags persist their Changed state across Execute() calls within
	// one test; reset before the next sub-case so --pull-only from above
	// doesn't silently linger (it would make upgrade=false and skip the
	// not-shut-down guard entirely, masking the very thing being tested).
	resetCommandFlagsRecursively(rootCmd)

	// Quiet mode, no --pull-only: upgrade=true by default, but the instance
	// is currently "running" (testRunningState), so the not-shut-down guard
	// (cli/instance-upgrade.go) must reject it instead of silently upgrading a
	// live instance.
	testRunningState = true
	rootCmd.SetArgs([]string{"--quiet", "instance", "upgrade"})
	if err := rootCmd.Execute(); err == nil {
		t.Errorf("expected an error upgrading a running instance without stopping it first")
	} else if !strings.Contains(err.Error(), "not properly shut down") {
		t.Errorf("unexpected error: %v", err)
	}
	resetCommandFlagsRecursively(rootCmd)

	// Same guard, now with the instance actually shut down: quiet-mode
	// upgrade should proceed and succeed.
	testRunningState = false
	rootCmd.SetArgs([]string{"--quiet", "instance", "upgrade", "--use", "embedded"})
	if err := rootCmd.Execute(); err != nil {
		t.Errorf("manage upgrade on a shut-down instance failed: %v", err)
	}
}

// The interactive "upgrade now (prepared earlier)" choice must
// not pull again, while a quiet upgrade, which pulls nothing beforehand, still
// pulls during the upgrade.
func TestManageUpgradeCLIPullsOnlyWhenNotPrepared(t *testing.T) {
	for name, tc := range map[string]struct {
		args      []string
		wantPulls bool
	}{
		"interactive upgrade only": {[]string{"instance", "upgrade", "--use", "embedded"}, false},
		"quiet":                    {[]string{"--quiet", "instance", "upgrade", "--use", "embedded"}, true},
	} {
		t.Run(name, func(t *testing.T) {
			teardown := testSetup(t)
			defer teardown()
			instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
			if err := core.MkdirAllDefault(instDir); err != nil {
				t.Fatal(err)
			}
			if err := core.WriteFileDefault(core.JoinPath(instDir, core.ComposeFilename), []byte("services:\n  eln:\n    image: eln-image:4.0.0\n    ports:\n      - \"4000:4000\"\n")); err != nil {
				t.Fatal(err)
			}
			origPrompter := prompter
			defer func() { prompter = origPrompter }()
			prompter = stubPrompter{
				selectFn:  func([]string) string { return "upgrade now (prepared earlier)" },
				confirmFn: func() bool { return false }, // don't start afterwards
			}
			origDir, origNoDir := core.CallVirtualizerDir, core.CallVirtualizer
			defer func() { core.CallVirtualizerDir, core.CallVirtualizer = origDir, origNoDir }()
			pulls := 0
			count := func(args []string) {
				if strings.Contains(strings.Join(args, " "), "pull") {
					pulls++
				}
			}
			core.CallVirtualizerDir = func(dir string, args []string) error { count(args); return origDir(dir, args) }
			core.CallVirtualizer = func(args []string) error { count(args); return origNoDir(args) }

			rootCmd.SetArgs(tc.args)
			err := rootCmd.Execute()
			resetCommandFlagsRecursively(rootCmd)
			if err != nil {
				t.Fatalf("manage upgrade failed: %v", err)
			}
			if got := pulls > 0; got != tc.wantPulls {
				t.Errorf("%d pull(s); want pulls=%v", pulls, tc.wantPulls)
			}
		})
	}
}

// A quiet upgrade from ELN 3 to 4 still emits the API-client
// warning (there's no menu to show it in). In a real quiet run ZBoth writes
// to chem_orc.log only; the test's logger also reaches the console.
func TestManageUpgradeCLIWarnsAboutAPIClients(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "image"), "complat/chemotion:eln-3.1.5")
	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(core.JoinPath(instDir, core.ComposeFilename), []byte("services:\n  eln:\n    image: complat/chemotion:eln-3.1.5\n    ports:\n      - \"4000:4000\"\n")); err != nil {
		t.Fatal(err)
	}
	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "instance", "upgrade", "--use", "embedded"})
		if err := rootCmd.Execute(); err != nil {
			t.Errorf("manage upgrade failed: %v", err)
		}
	})
	resetCommandFlagsRecursively(rootCmd)
	if !strings.Contains(output, core.ChemotionApiURL) {
		t.Errorf("no API-client warning in the output:\n%s", output)
	}
}

// A quiet upgrade snapshots the (stopped) instance
// first, as the interactive "download and upgrade now" does — there is no rollback to ELN
// 3 with chemOrc; --no-backup skips it. The snapshot comes after the
// shut-down check and before anything is upgraded, and a failed snapshot
// upgrades nothing.
func TestManageUpgradeQuietSnapshotsFirst(t *testing.T) {
	for name, tc := range map[string]struct {
		args          []string
		running       bool
		failSnapshot  bool
		wantSnapshots int
		wantErr       string
		wantUpgraded  bool
	}{
		"quiet":                    {args: []string{"--quiet", "instance", "upgrade", "--use", "embedded"}, wantSnapshots: 1, wantUpgraded: true},
		"quiet --no-backup":        {args: []string{"--quiet", "instance", "upgrade", "--use", "embedded", "--no-backup"}, wantUpgraded: true},
		"quiet, instance running":  {args: []string{"--quiet", "instance", "upgrade", "--use", "embedded"}, running: true, wantErr: "not properly shut down"},
		"quiet, snapshot fails":    {args: []string{"--quiet", "instance", "upgrade", "--use", "embedded"}, failSnapshot: true, wantSnapshots: 1, wantErr: "nothing was upgraded"},
		"interactive upgrade only": {args: []string{"instance", "upgrade", "--use", "embedded"}, wantUpgraded: true},
	} {
		t.Run(name, func(t *testing.T) {
			teardown := testSetup(t)
			defer teardown()
			instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
			if err := core.MkdirAllDefault(instDir); err != nil {
				t.Fatal(err)
			}
			oldCompose := "services:\n  eln:\n    image: eln-image:4.0.0\n    ports:\n      - \"4000:4000\"\n"
			composePath := core.JoinPath(instDir, core.ComposeFilename)
			if err := core.WriteFileDefault(composePath, []byte(oldCompose)); err != nil {
				t.Fatal(err)
			}
			origPrompter := prompter
			defer func() { prompter = origPrompter }()
			prompter = stubPrompter{
				selectFn:  func([]string) string { return "upgrade now (prepared earlier)" },
				confirmFn: func() bool { return false },
			}
			origSnapshot := snapshotBeforeUpgrade
			defer func() { snapshotBeforeUpgrade = origSnapshot }()
			snapshots := 0
			snapshotBeforeUpgrade = func(givenName, portion string) error {
				snapshots++
				if givenName != "testinst" || portion != core.PortionFull {
					t.Errorf("snapshot of %q/%q; want testinst/full", givenName, portion)
				}
				if got, _ := os.ReadFile(composePath); string(got) != oldCompose {
					t.Errorf("the compose file changed before the snapshot")
				}
				if tc.failSnapshot {
					return core.ErrELNBelowMinimum // any error
				}
				return nil
			}
			origRunning := testRunningState
			defer func() { testRunningState = origRunning }()
			testRunningState = tc.running

			rootCmd.SetArgs(tc.args)
			err := rootCmd.Execute()
			resetCommandFlagsRecursively(rootCmd)
			if tc.wantErr == "" && err != nil {
				t.Fatalf("manage upgrade failed: %v", err)
			}
			if tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("error %v; want one containing %q", err, tc.wantErr)
			}
			if snapshots != tc.wantSnapshots {
				t.Errorf("%d snapshot(s); want %d", snapshots, tc.wantSnapshots)
			}
			got, _ := os.ReadFile(composePath)
			if upgraded := string(got) != oldCompose; upgraded != tc.wantUpgraded {
				t.Errorf("upgraded=%v; want %v", upgraded, tc.wantUpgraded)
			}
		})
	}
}
