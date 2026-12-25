package engine

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

const newerELNCompose = "services:\n  eln:\n    image: eln-test:99.0.0\n    ports:\n      - \"4000:4000\"\n"

// warnsOfNewerELN says whether the log warns of ELN 99.0.0.
func warnsOfNewerELN(t *testing.T, buf *coretest.LogBuffer) bool {
	t.Helper()
	for _, line := range coretest.LogLines(t, buf) {
		if message, _ := line["message"].(string); line["level"] == "warn" && strings.Contains(message, "gets ELN 99.0.0, newer than ELN") {
			return true
		}
	}
	return false
}

// A snapshot of an ELN newer than this chemOrc ships makes no instance,
// unless its compose file is named, which gives a warning.
func TestRestoreRefusesANewerELN(t *testing.T) {
	coretest.DuplicateTestSetup(t, "main")
	buf, _ := coretest.CaptureLog(t)
	stamp := writeTestSet(t, "main-123", "99.0.0", time.Hour, map[string]string{core.ComposeFilename: newerELNCompose})
	prefix := core.WorkPath(core.InstancesWord, "main-123", core.InstanceBackupFolder, "main-123-99.0.0-"+stamp)
	details := map[string]string{"givenName": "newer", "name": "newer-1", "accessAddress": "http://localhost", "use": core.ComposeEmbedded}
	err := InstanceRestore(details, prefix+core.SnapshotDBSuffix, prefix+core.SnapshotDataSuffix, "")
	if !errors.Is(err, core.ErrELNNewerThanShipped) || !strings.Contains(err.Error(), "system maintain update") {
		t.Fatalf("InstanceRestore = %v, want a refusal that says to update", err)
	}
	if core.Conf.IsSet(core.JoinKey(core.InstancesWord, "newer")) || core.ExistingFile(core.WorkPath(core.InstancesWord, "newer-1", core.ComposeFilename)) {
		t.Error("the refused instance was made")
	}

	named := core.WorkPath("named.yml")
	if err := os.WriteFile(named, []byte(newerELNCompose), 0600); err != nil {
		t.Fatal(err)
	}
	details = map[string]string{"givenName": "newer", "name": "newer-2", "accessAddress": "http://localhost", "use": named, DetailUseExplicit: "true"}
	if err := InstanceRestore(details, prefix+core.SnapshotDBSuffix, prefix+core.SnapshotDataSuffix, ""); err != nil {
		t.Fatal(err)
	}
	if !warnsOfNewerELN(t, buf) {
		t.Error("no warning of the newer ELN")
	}
}

// An instance that runs a newer ELN can go back to its own snapshots; one
// that doesn't is refused such a snapshot.
func TestRollbackToANewerELN(t *testing.T) {
	for _, runs := range []string{"99.0.0", "4.0.2"} {
		t.Run("from ELN "+runs, func(t *testing.T) {
			coretest.DuplicateTestSetup(t, "main")
			core.Conf.Set(core.JoinKey(core.InstancesWord, "main", "image"), "eln-test:"+runs)
			writeTestSet(t, "main-123", "99.0.0", time.Hour, map[string]string{core.ComposeFilename: newerELNCompose})
			_, err := rollbackViaReplace(t, "back")
			if runs == "99.0.0" && err != nil {
				t.Errorf("the rollback failed: %v", err)
			}
			if runs != "99.0.0" && !errors.Is(err, core.ErrELNNewerThanShipped) {
				t.Errorf("the rollback = %v, want a refusal", err)
			}
		})
	}
}

// An upgrade to a compose file with a newer ELN warns and goes on.
func TestUpgradeWarnsOfANewerELN(t *testing.T) {
	fx := upgradeTestSetup(t)
	upgradeTestStubVirtualizer(t, "")
	buf, _ := coretest.CaptureLog(t)
	if err := core.WriteFileDefault(fx.newComposeSource, []byte(newerELNCompose)); err != nil {
		t.Fatal(err)
	}
	if _, image, err := readUpgradeTarget(fx.givenName, fx.newComposeSource, fx.newComposeSource); err != nil || image != "eln-test:99.0.0" {
		t.Fatalf("readUpgradeTarget = %q, %v", image, err)
	}
	if !warnsOfNewerELN(t, buf) {
		t.Error("no warning of the newer ELN")
	}
}

// An upgrade never goes back to an older ELN; the same version, a release
// candidate of it and one that can't be read are not refused.
func TestUpgradeRefusesAnOlderELN(t *testing.T) {
	for target, refused := range map[string]bool{"4.1.0": true, "4.2.0": false, "4.2.0-rc1": false, "4.3.0": false, "custom": false} {
		t.Run(target, func(t *testing.T) {
			fx := upgradeTestSetup(t)
			upgradeTestStubVirtualizer(t, "")
			core.Conf.Set(core.JoinKey(core.InstancesWord, fx.givenName, "image"), "eln-test:4.2.0")
			if err := core.WriteFileDefault(fx.newComposeSource, []byte(strings.ReplaceAll(newerELNCompose, "99.0.0", target))); err != nil {
				t.Fatal(err)
			}
			_, _, err := readUpgradeTarget(fx.givenName, fx.newComposeSource, fx.newComposeSource)
			if got := err != nil && strings.Contains(err.Error(), "never goes back"); got != refused {
				t.Errorf("refused %v, want %v (%v)", got, refused, err)
			}
		})
	}
}
