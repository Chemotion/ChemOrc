package engine

import (
	"testing"

	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/Chemotion/chemOrc/engine/parcel"
)

// A name that is no instance, from a dashboard request, must come back as an
// error from the engine paths the API reaches: none of them may end the
// process (or panic) through a fatal.
func TestUnknownInstanceIsAnErrorEverywhereTheAPIReaches(t *testing.T) {
	coretest.SpectraConfigTestFixture(t, "real", "real-123", "")
	const ghost = "ghost"
	for name, call := range map[string]func() error{
		"ListInstanceServices": func() error { _, err := compose.ListInstanceServices(ghost); return err },
		"GetBackupSchedule":    func() error { _, err := backup.GetBackupSchedule(ghost); return err },
		"SetBackupSchedule":    func() error { return backup.SetBackupSchedule(ghost, backup.BackupSchedule{}) },
		"BuildParcelRequest":   func() error { _, err := parcel.BuildParcelRequest(ghost, "", ""); return err },
		"GetStructuredConfig":  func() error { _, err := config.GetStructuredConfig(ghost, "spectra"); return err },
		"ImageStructuredKeys":  func() error { _, err := config.ImageStructuredKeys(ghost, "spectra"); return err },
		"InstanceServicesList": func() error { _, err := ListInstanceConfigsOf(ghost); return err },
	} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("%s(unknown instance) panicked: %v", name, r)
				}
			}()
			if err := call(); err == nil {
				t.Errorf("%s(unknown instance) returned no error", name)
			}
		}()
	}
}

// ListInstanceConfigsOf is config.ListInstanceConfigs, named for the table above.
func ListInstanceConfigsOf(name string) (any, error) {
	return config.ListInstanceConfigs(name)
}
