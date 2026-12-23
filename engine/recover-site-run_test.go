package engine

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/backup"
)

// RecoverSite prepares every source before it rebuilds the first, then
// rebuilds one after the other: a failure stops none of the rest, and what
// was prepared is cleaned up in every case.
func TestRecoverSite_OrderFailureCleanup(t *testing.T) {
	scan, _, started := recoveryFixture(t)
	sources, err := ScanForRecovery(scan)
	if err != nil {
		t.Fatal(err)
	}
	chosen := []RecoverySource{sourceNamed(t, sources, "main"), sourceNamed(t, sources, "bench"), sourceNamed(t, sources, "legacy")}
	var steps []string
	cleaned := 0
	opts := SiteRecoveryOptions{
		Stamps:      map[string]string{},
		CopyBackups: true,
		Prepare: func(s RecoverySource, stamp string) (PreparedRecovery, error) {
			steps = append(steps, "prepare "+s.GivenName)
			if s.GivenName == "bench" {
				return PreparedRecovery{}, errors.New("the archive is damaged")
			}
			p, err := PrepareRecovery(s, stamp)
			p.cleanup = func() { cleaned++ }
			return p, err
		},
		Rebuild: func(p PreparedRecovery, o RecoverOptions) (RecoverResult, error) {
			steps = append(steps, "rebuild "+p.Source.GivenName)
			if p.Source.GivenName == "main" {
				return RecoverResult{}, errors.New("does not start")
			}
			return RecoverInstance(p, o)
		},
	}
	out, err := RecoverSite(chosen, opts)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(steps, ", "); got != "prepare main, prepare bench, prepare legacy, rebuild main, rebuild legacy" {
		t.Errorf("order: %s", got)
	}
	if len(out) != 3 || out[0].Name != "bench" || out[0].Err == nil || out[1].Name != "main" || out[1].Err == nil || out[2].Name != "legacy" || out[2].Err != nil {
		t.Errorf("outcomes: %+v", out)
	}
	if cleaned != 2 {
		t.Errorf("cleaned %d of the 2 prepared", cleaned)
	}
	if strings.Join(*started, ",") != "legacy" {
		t.Errorf("started %v", *started)
	}
}

// The identity is offered once, after preparing and before the first
// rebuild; a refusal to ask cleans up and rebuilds nothing.
func TestRecoverSite_Adoption(t *testing.T) {
	scan, _, started := recoveryFixture(t)
	sources, _ := ScanForRecovery(scan)
	chosen := []RecoverySource{sourceNamed(t, sources, "main")}
	asked := 0
	opts := SiteRecoveryOptions{OfferAdoption: func(id string) (bool, string, error) {
		asked++
		return false, "test", errors.New("not today")
	}}
	// the fixture's set carries no key copy of another installation: not offered
	if _, err := RecoverSite(chosen, opts); err != nil {
		t.Fatal(err)
	}
	if asked != 0 {
		t.Errorf("asked %d times without another identity", asked)
	}
	if len(*started) != 1 {
		t.Errorf("started %v", *started)
	}
	// not the first instances: never offered
	if _, err := RecoverSite([]RecoverySource{sourceNamed(t, sources, "legacy")}, opts); err != nil || asked != 0 {
		t.Errorf("asked %d, err %v", asked, err)
	}
}

// Facts a form needs come from the sources, and nothing of a password
// reaches the log.
func TestRecoverySource_Facts(t *testing.T) {
	scan, _, _ := recoveryFixture(t)
	sources, _ := ScanForRecovery(scan)
	main, bench, legacy := sourceNamed(t, sources, "main"), sourceNamed(t, sources, "bench"), sourceNamed(t, sources, "legacy")
	if !main.HasSchedule() || !bench.HasSchedule() || legacy.HasSchedule() {
		t.Error("schedule facts")
	}
	if !main.HasBackupsToCopy() || !bench.HasBackupsToCopy() || legacy.HasBackupsToCopy() {
		t.Error("backups to copy facts")
	}
	if main.KeepsArchiveAt() {
		t.Error("a folder is not a location")
	}
	if !CanAdoptInstallation(sources) {
		// archive-only and loose sources are read only once prepared
		t.Error("a first recovery with sources not yet read may offer adoption")
	}
	if got := StillMissingKeys(sources, nil); len(got) != 0 {
		t.Errorf("missing keys %v", got)
	}
}

// A site recovered from a bucket never writes the archive password or the
// storage keys into the log.
func TestRecoverSite_NoSecretsInLog(t *testing.T) {
	recoveryFixture(t)
	buf, _ := coretest.CaptureLog(t)
	location := backup.RemotePlace{Location: "s3:https://s3.example.org/b/chem", Variables: map[string]string{"AWS_ACCESS_KEY_ID": "key-id-secret", "AWS_SECRET_ACCESS_KEY": "storage-secret"}}
	orig := recoveryArchivesAt
	t.Cleanup(func() { recoveryArchivesAt = orig })
	recoveryArchivesAt = func(l backup.RemotePlace, password string) (backup.ResticRepo, map[string][]backup.ResticSnapshotInfo, error) {
		return backup.ResticRepo{Location: &l, Password: password}, map[string][]backup.ResticSnapshotInfo{
			"chem-11111111": {{ID: "aaaaaaaa11111111", Time: time.Now()}},
		}, nil
	}
	sources, err := RecoverySourcesAt(location, "archive-pw-secret")
	if err != nil {
		t.Fatal(err)
	}
	out, err := RecoverSite(sources, SiteRecoveryOptions{CopyBackups: true})
	if err != nil || len(out) != 1 || out[0].Err != nil {
		t.Fatalf("outcomes %+v, %v", out, err)
	}
	for _, secret := range []string{"archive-pw-secret", "key-id-secret", "storage-secret"} {
		if strings.Contains(buf.String(), secret) {
			t.Errorf("the log holds %q", secret)
		}
	}
}

// An instance of which only snapshots at a remote place are left may record
// a schedule too: what the newest set records is known once it is read.
func TestRecoverySourceAtASnapshotPlaceMayHaveASchedule(t *testing.T) {
	s := RecoverySource{GivenName: "main", RemoteSets: []backup.RemoteSet{{Stamp: "20261201-100000", Full: true}}, HasArchivePassword: true}
	if !s.HasSchedule() {
		t.Error("a source with full sets at a remote place offers no schedule")
	}
	s.HasArchivePassword = false
	if s.HasSchedule() {
		t.Error("sets that can't be opened offer a schedule")
	}
}
