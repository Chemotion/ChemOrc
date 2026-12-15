package cli

import (
	"path/filepath"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// Restoring the first instance from another installation's snapshot offers
// to take that installation's identity over; only a yes adopts it, and
// quiet mode never asks.
func TestFromBackupOffersToAdoptTheBackupsInstallation(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	core.Conf.Set(core.InstancesWord, map[string]any{}) // a folder without instances
	mine, mineID, _ := core.NewInstallationKey()
	if err := core.SetInstallation(mine, nil); err != nil {
		t.Fatal(err)
	}
	theirs, theirsID, _ := core.NewInstallationKey()
	db := filepath.Join(t.TempDir(), "site-4.0.2-20261201-120000"+core.SnapshotDBSuffix)
	if err := core.WriteInstallationFile(filepath.Join(filepath.Dir(db), "site-4.0.2-20261201-120000"+core.SnapshotInstallationSuffix), theirs, true); err != nil {
		t.Fatal(err)
	}

	asked := 0
	for _, tc := range []struct {
		quiet, yes bool
		want       string
	}{
		{quiet: true, yes: true, want: mineID},
		{yes: false, want: mineID},
		{yes: true, want: theirsID},
	} {
		core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), tc.quiet)
		prompter = stubPrompter{confirmFn: func() bool { asked++; return tc.yes }}
		if err := offerAdoptInstallation(db, false); err != nil {
			t.Fatal(err)
		}
		if got := core.InstallationID(); got != tc.want {
			t.Errorf("quiet=%v yes=%v: id %s, want %s", tc.quiet, tc.yes, got, tc.want)
		}
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), false)
	if asked != 2 {
		t.Errorf("asked %d times; quiet mode must not ask", asked)
	}
	if prev := core.InstallationPreviousIDs(); len(prev) != 1 || prev[0] != mineID {
		t.Errorf("the replaced id should stay a previous id: %v", prev)
	}
	if _, fileID, err := core.ReadInstallationFile(core.InstallationFilePath()); err != nil || fileID != theirsID {
		t.Errorf("the key's copy: %q, %v", fileID, err)
	}
	// once adopted, the same backup asks no more
	if err := offerAdoptInstallation(db, false); err != nil || asked != 2 {
		t.Errorf("asked again for the installation's own id: %v", err)
	}
	// without a copy beside the dump, nothing is asked
	if err := offerAdoptInstallation(filepath.Join(t.TempDir(), "x.sql.gz"), false); err != nil || asked != 2 {
		t.Errorf("asked without a copy: %v", err)
	}
}
