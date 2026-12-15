package core

import (
	"path/filepath"
	"testing"
)

func TestLockFileNamesAreHidden(t *testing.T) {
	for _, name := range []string{ConfigLockFilename, OpsLockFilename, LogLockFilename, SidecarLockPath("x/chem_orc.yml")} {
		if base := filepath.Base(name); base[0] != '.' || filepath.Ext(base) != ".lock" {
			t.Errorf("%s is not a hidden lock file name", name)
		}
	}
	if got, want := filepath.Base(SidecarLockPath("/w/chem_orc.yml")), ".chem_orc.yml.lock"; got != want {
		t.Errorf("sidecar lock = %s, want %s", got, want)
	}
}
