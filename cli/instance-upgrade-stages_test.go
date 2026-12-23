package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
)

// The staged upgrade of the dashboard is reachable without a menu: --prepare
// pulls and snapshots, --upgrade-only upgrades what was prepared, --pull-only
// only pulls, --start starts the instance afterwards.
func TestUpgradeStageFlags(t *testing.T) {
	const oldCompose = "services:\n  eln:\n    image: eln-image:4.0.0\n    ports:\n      - \"4000:4000\"\n"
	for name, tc := range map[string]struct {
		args          []string
		wantPulls     bool
		wantSnapshots int
		wantUpgraded  bool
		wantStarted   bool
		wantErr       string
	}{
		"prepare":             {args: []string{"--prepare"}, wantPulls: true, wantSnapshots: 1},
		"pull only":           {args: []string{"--pull-only"}, wantPulls: true},
		"upgrade only":        {args: []string{"--upgrade-only"}, wantUpgraded: true},
		"upgrade only, start": {args: []string{"--upgrade-only", "--start"}, wantUpgraded: true, wantStarted: true},
		"two stages":          {args: []string{"--prepare", "--upgrade-only"}, wantErr: "at most one"},
	} {
		t.Run(name, func(t *testing.T) {
			defer testSetup(t)()
			instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
			if err := core.MkdirAllDefault(instDir); err != nil {
				t.Fatal(err)
			}
			composePath := core.JoinPath(instDir, core.ComposeFilename)
			if err := core.WriteFileDefault(composePath, []byte(oldCompose)); err != nil {
				t.Fatal(err)
			}
			origSnapshot := snapshotBeforeUpgrade
			defer func() { snapshotBeforeUpgrade = origSnapshot }()
			snapshots := 0
			snapshotBeforeUpgrade = func(string, string) error { snapshots++; return nil }

			pulls, ups := 0, 0
			origDir, origNoDir := core.CallVirtualizerDir, core.CallVirtualizer
			defer func() { core.CallVirtualizerDir, core.CallVirtualizer = origDir, origNoDir }()
			count := func(args []string) {
				joined := strings.Join(args, " ")
				if strings.Contains(joined, "pull") {
					pulls++
				}
				if strings.Contains(joined, "up -d") {
					ups++
				}
			}
			core.CallVirtualizerDir = func(dir string, args []string) error { count(args); return origDir(dir, args) }
			core.CallVirtualizer = func(args []string) error { count(args); return origNoDir(args) }

			rootCmd.SetArgs(append([]string{"--quiet", "instance", "upgrade", "--use", "embedded"}, tc.args...))
			err := rootCmd.Execute()
			resetCommandFlagsRecursively(rootCmd)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error %v; want one containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := pulls > 0; got != tc.wantPulls {
				t.Errorf("%d pull(s); want pulls=%v", pulls, tc.wantPulls)
			}
			if snapshots != tc.wantSnapshots {
				t.Errorf("%d snapshot(s); want %d", snapshots, tc.wantSnapshots)
			}
			got, _ := os.ReadFile(composePath)
			if upgraded := string(got) != oldCompose; upgraded != tc.wantUpgraded {
				t.Errorf("upgraded=%v; want %v", upgraded, tc.wantUpgraded)
			}
			if started := ups > 0; started != tc.wantStarted {
				t.Errorf("%d `up` call(s); want started=%v", ups, tc.wantStarted)
			}
		})
	}
}

// An upgrade that worked, but could not be written to chem_orc.yml, is an
// error that isn't called a failed upgrade.
func TestUpgradeErrorTellsAWorkingUpgradeFromAFailedOne(t *testing.T) {
	notRecorded := toError("upgraded, but %w", engine.ErrUpgradeNotRecorded)
	if err := upgradeError(notRecorded); err == nil || err.Error() != notRecorded.Error() {
		t.Errorf("a working upgrade: %v", err)
	}
	if err := upgradeError(os.ErrPermission); err == nil || !strings.HasPrefix(err.Error(), "upgrade failed: ") {
		t.Errorf("a failed upgrade: %v", err)
	}
}
