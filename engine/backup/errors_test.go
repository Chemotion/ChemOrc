package backup

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// Every function that needs a remote place says ErrNoRemotePlace when there
// is none, and the real reason when the place is there but can't be read.
func TestNoRemotePlaceIsOneError(t *testing.T) {
	resticTestSetup(t)
	sched := BackupSchedule{Prunes: PruneSchedule{SnapshotRemote: JobTime{Enabled: true, Cron: "0 4 * * *"}}}
	calls := map[string]func() error{
		"snapshot repo": func() error { _, err := RemotePlaceRepo("inst1", core.BackupKindSnapshot); return err },
		"archive repo":  func() error { _, err := RemotePlaceRepo("inst1", core.BackupKindArchive); return err },
		"keep":          func() error { return SetPlaceLocal("inst1", core.BackupKindSnapshot, true) },
		"schedule":      func() error { return needRemotePlaces("inst1", sched) },
	}
	for what, call := range calls {
		if err := call(); !errors.Is(err, ErrNoRemotePlace) || !strings.Contains(err.Error(), "no remote place") {
			t.Errorf("%s without a place: %v", what, err)
		}
	}
	if err := os.WriteFile(core.CredentialsPath(), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	for what, call := range calls {
		err := call()
		if err == nil || errors.Is(err, ErrNoRemotePlace) || !strings.Contains(err.Error(), "can't be read") {
			t.Errorf("%s with an unreadable file: %v", what, err)
		}
	}
}

// The ways a target can miss a set are told apart by errors.Is.
func TestPickRemoteSetSentinels(t *testing.T) {
	sets := []RemoteSet{
		{Stamp: "20260701-010000", ID: "aaa1", Full: true},
		{Stamp: "20260701-020000", ID: "aaa2", Full: true},
		{Stamp: "20260702-010000", ID: "bbb1"},
	}
	for target, want := range map[string]error{
		"nothing": ErrNoSuchSet, "2026070": ErrSetAmbiguous, "bbb1": ErrSetIncomplete,
	} {
		if _, err := PickRemoteSet(sets, target); !errors.Is(err, want) {
			t.Errorf("%q: %v, want %v", target, err, want)
		}
	}
	if _, err := PickRemoteSet(nil, ""); !errors.Is(err, ErrNoSuchSet) {
		t.Errorf("no full set: %v", err)
	}
	if set, err := PickRemoteSet(sets, "aaa2"); err != nil || set.Stamp != "20260701-020000" {
		t.Errorf("%v %v", set, err)
	}
}
