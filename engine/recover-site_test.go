package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/Chemotion/chemOrc/engine/config"
)

// copySetsAs copies the snapshot sets of oldInternal in from into to, as
// the sets of newInternal (its settings file naming it), the way a copied
// work folder of another machine holds them.
func copySetsAs(t *testing.T, from, oldInternal, to, newInternal string) {
	t.Helper()
	if err := os.MkdirAll(to, 0755); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(from)
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), oldInternal+"-") {
			continue
		}
		content, err := os.ReadFile(filepath.Join(from, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(e.Name(), core.SnapshotSettingsSuffix) {
			content = []byte(strings.ReplaceAll(string(content), oldInternal, newInternal))
		}
		if err := os.WriteFile(filepath.Join(to, newInternal+strings.TrimPrefix(e.Name(), oldInternal)), content, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

// recoveryFixture is a scan folder of another machine's work folder, and
// an empty work folder (Docker, the crontab and starting are fakes):
//   - main (main-1a2b3c4d): a full snapshot set, address
//     http://localhost:4000, a daily snapshot schedule;
//   - bench (bench-0f0f0f0f): only an archive, with its password file;
//   - legacy (legacy-0a0b0c0d): chemCLI 0.2's loose backup files.
//
// It returns the scan folder, the crontab and the given names started.
func recoveryFixture(t *testing.T) (scan string, crontab *string, started *[]string) {
	t.Helper()
	coretest.AllPortsFree(t) // the ports the instances name may be in use here
	origFS := config.DefaultConfigsFS
	t.Cleanup(func() { config.DefaultConfigsFS = origFS })
	config.DefaultConfigsFS = os.DirFS("..") // the compose template of a rebuilt instance
	coretest.DuplicateTestSetup(t, "main")
	text := ""
	crontab = &text
	t.Cleanup(core.SetCrontabMocksForTest(func() (string, error) { return text, nil }, func(c string) error { text = c; return nil }))
	if err := backup.SetBackupSchedule("main", backup.BackupSchedule{SnapshotEnabled: true, SnapshotCron: "0 2 * * *"}); err != nil {
		t.Fatal(err)
	}
	if err := backup.SetRetention("main", backup.Retention{KeepDays: 40, KeepWeekly: 5, KeepMonthly: 30}); err != nil {
		t.Fatal(err)
	}
	set, err := backup.TakeSnapshot("main", core.PortionFull)
	if err != nil {
		t.Fatal(err)
	}

	scan = t.TempDir()
	copySetsAs(t, set.Dir, "main-123", filepath.Join(scan, core.InstancesWord, "main-1a2b3c4d", core.InstanceBackupFolder), "main-1a2b3c4d")
	archive := filepath.Join(scan, core.InstancesWord, "bench-0f0f0f0f", core.InstanceArchiveFolder)
	if err := os.MkdirAll(archive, 0700); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(archive, "config"), []byte("repo"), 0600)
	// the copied work folder's credentials file holds the archive's password
	_ = os.WriteFile(filepath.Join(scan, core.CredentialsFilename), []byte("version: 1\ninstances:\n  bench-0f0f0f0f:\n    archive_password: archive-pass\n"), 0600)
	t.Cleanup(backup.ResetKeyringForTest)
	loose := filepath.Join(scan, core.InstancesWord, "legacy-0a0b0c0d", filepath.FromSlash(core.ChemCLIBackupFolder))
	if err := os.MkdirAll(loose, 0755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(loose, "backup.sql.gz"), coretest.FakeDumpGz(), 0600)
	_ = os.WriteFile(filepath.Join(loose, "backup.data.tar.gz"), coretest.FakeTarGz("x"), 0600)

	// this machine's work folder has no instance and no schedule yet
	if _, err := RemoveInstance("main", true, true); err != nil {
		t.Fatal(err)
	}
	text = ""

	// the archive: one snapshot, which turns into main's set as bench's
	origArchives, origToSet := recoveryArchives, recoveryArchiveToSet
	t.Cleanup(func() { recoveryArchives, recoveryArchiveToSet = origArchives, origToSet })
	recoveryArchives = func(repo backup.ResticRepo) ([]backup.ResticSnapshotInfo, error) {
		if repo.Password != "archive-pass" || repo.Dir != archive {
			t.Errorf("the archive was opened as %+v", repo)
		}
		return []backup.ResticSnapshotInfo{{ID: "abcdef0123456789", Time: time.Now().Add(-time.Hour)}}, nil
	}
	recoveryArchiveToSet = func(repo backup.ResticRepo, id string, target backup.ArchiveSetTarget) (string, error) {
		copySetsAs(t, filepath.Join(scan, core.InstancesWord, "main-1a2b3c4d", core.InstanceBackupFolder), "main-1a2b3c4d", target.Dir, target.Internal)
		// bench lived at another address
		matches, _ := filepath.Glob(filepath.Join(target.Dir, "*"+core.SnapshotSettingsSuffix))
		for _, m := range matches {
			content, _ := os.ReadFile(m)
			_ = os.WriteFile(m, []byte(strings.ReplaceAll(string(content), "localhost:4000", "localhost:4200")), 0600)
		}
		return set.Stamp, nil
	}

	// the compose file of a loose dump's release (never downloaded in a test)
	origDownload := core.DownloadFile
	t.Cleanup(func() { core.DownloadFile = origDownload })
	core.DownloadFile = func(_ string, dest string) (string, error) {
		err := os.WriteFile(dest, []byte("services:\n  eln:\n    image: eln-test:4.1.0\n    ports:\n      - \"4000:4000\"\n"), 0644)
		return dest, err
	}

	var calls []string
	started = &calls
	origStart, origRefresh := replaceStart, replaceRefreshProxy
	t.Cleanup(func() { replaceStart, replaceRefreshProxy = origStart, origRefresh })
	replaceStart = func(givenName string) error { calls = append(calls, givenName); return nil }
	replaceRefreshProxy = func() {}
	return scan, crontab, started
}

func sourceNamed(t *testing.T, sources []RecoverySource, given string) RecoverySource {
	t.Helper()
	for _, s := range sources {
		if s.GivenName == given {
			return s
		}
	}
	t.Fatalf("no source %s in %+v", given, sources)
	return RecoverySource{}
}

// The scan finds every kind of backup, each instance once, with its name,
// address and schedule; nothing is changed.
func TestScanForRecovery(t *testing.T) {
	scan, _, _ := recoveryFixture(t)
	sources, err := ScanForRecovery(scan)
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 3 {
		t.Fatalf("found %d: %+v", len(sources), sources)
	}
	main := sourceNamed(t, sources, "main")
	if main.Internal != "main-1a2b3c4d" || len(main.Sets) != 1 || main.Address != "http://localhost:4000" || !main.Schedule.SnapshotEnabled || main.Schedule.SnapshotCron != "0 2 * * *" {
		t.Errorf("main: %+v", main)
	}
	bench := sourceNamed(t, sources, "bench")
	if bench.ArchiveDir == "" || !bench.HasArchivePassword || len(bench.Sets) != 0 {
		t.Errorf("bench: %+v", bench)
	}
	if ok, why := bench.Recoverable(); !ok {
		t.Errorf("bench is not recoverable: %s", why)
	}
	legacy := sourceNamed(t, sources, "legacy")
	if !strings.HasSuffix(legacy.LooseDB, "backup.sql.gz") || !strings.HasSuffix(legacy.LooseData, "backup.data.tar.gz") {
		t.Errorf("legacy: %+v", legacy)
	}
	for _, s := range sources {
		if strings.Contains(s.Describe(), "archive-pass") {
			t.Error("the description shows the archive password")
		}
	}
	if len(core.AllInstances()) != 0 {
		t.Error("the scan made an instance")
	}

	// an archive without its password is listed, not recoverable
	_ = os.Remove(filepath.Join(scan, core.CredentialsFilename))
	backup.ResetKeyringForTest()
	sources, _ = ScanForRecovery(scan)
	if ok, why := sourceNamed(t, sources, "bench").Recoverable(); ok || !strings.Contains(why, core.CredentialsFilename) {
		t.Errorf("bench without its password: %v %s", ok, why)
	}
}

// The recovery rebuilds each instance under its own name and address,
// from its set, its archive or the loose files; with consent the backups
// come along and the schedule is set up again; each is started.
func TestRecoverInstance(t *testing.T) {
	scan, crontab, started := recoveryFixture(t)
	sources, err := ScanForRecovery(scan)
	if err != nil {
		t.Fatal(err)
	}
	recover := func(given string, opts RecoverOptions) RecoverResult {
		t.Helper()
		p, err := PrepareRecovery(sourceNamed(t, sources, given), "")
		if err != nil {
			t.Fatal(err)
		}
		defer p.Cleanup()
		res, err := RecoverInstance(p, opts)
		if err != nil {
			t.Fatalf("%s: %v", given, err)
		}
		return res
	}

	res := recover("main", RecoverOptions{RecreateSchedule: true, CopyBackups: true})
	inst, _ := core.GetInstance("main")
	if inst.AccessAddress != "http://localhost:4000" || inst.Name == "main-1a2b3c4d" || !strings.HasPrefix(inst.Name, "main-") || res.Internal != inst.Name {
		t.Errorf("main: %+v, result %+v", inst, res)
	}
	if !res.Started || !res.BackupsCopied || !res.ScheduleRecreated || len(res.Warnings) != 0 || !strings.HasPrefix(res.From, "snapshot ") {
		t.Errorf("result %+v", res)
	}
	if list, _ := backup.RestorableSnapshots("main"); len(list) != 1 {
		t.Errorf("the backups were not copied: %+v", list)
	}
	if r := backup.RetentionOf("main"); r.KeepDays != 40 || r.KeepWeekly != 5 || r.KeepMonthly != 30 {
		t.Errorf("the retention of the backups was not carried: %+v", r)
	}
	if !strings.Contains(*crontab, "SNAPSHOT FOR "+inst.Name) || !backup.RecordedSchedule("main").SnapshotEnabled {
		t.Errorf("the schedule was not set up again:\n%s", *crontab)
	}
	if entries, _ := os.ReadDir(filepath.Join(scan, core.InstancesWord, "main-1a2b3c4d", core.InstanceBackupFolder)); len(entries) == 0 {
		t.Error("the scanned folder was changed")
	}

	// from the archive: a set made in a staging folder, gone afterwards; the
	// schedule is the one the archive records
	res = recover("bench", RecoverOptions{RecreateSchedule: true, CopyBackups: true})
	bench, _ := core.GetInstance("bench")
	if bench.AccessAddress != "http://localhost:4200" || !strings.HasPrefix(res.From, "archive abcdef01") || !res.BackupsCopied || !res.ScheduleRecreated {
		t.Errorf("bench: %+v, result %+v", bench, res)
	}
	// the archive comes with its password (the copy itself runs in busybox)
	if pass := coretest.ArchivePasswordOf(t, bench.Name); pass != "archive-pass" {
		t.Errorf("the archive password did not come along: %q", pass)
	}
	if staged, _ := filepath.Glob(core.WorkPath(core.InstancesWord, ".recover-*")); len(staged) != 0 {
		t.Errorf("staging left: %v", staged)
	}
	if !strings.Contains(*crontab, "SNAPSHOT FOR "+bench.Name) {
		t.Errorf("the schedule the archive records was not set up again:\n%s", *crontab)
	}

	// chemCLI 0.2's loose files: the default address
	res = recover("legacy", RecoverOptions{CopyBackups: true})
	legacy, _ := core.GetInstance("legacy")
	if legacy.Name == "" || !strings.HasPrefix(res.From, "chemCLI 0.2 backup") || res.BackupsCopied {
		t.Errorf("legacy: %+v, result %+v", legacy, res)
	}
	if strings.Join(*started, ",") != "main,bench,legacy" {
		t.Errorf("started %v", *started)
	}
	if err := core.ValidateConfig(core.Conf.ConfigFileUsed()); err != nil {
		t.Errorf("chem_orc.yml no longer validates: %v", err)
	}

	// again: the name is taken; another instance at its port: refused
	p, _ := PrepareRecovery(sourceNamed(t, sources, "main"), "")
	if _, err := RecoverInstance(p, RecoverOptions{}); err == nil || !strings.Contains(err.Error(), "already has an instance main") {
		t.Errorf("taken name: %v", err)
	}
	other := sourceNamed(t, sources, "main")
	other.GivenName = "other"
	p, _ = PrepareRecovery(other, "")
	if _, err := RecoverInstance(p, RecoverOptions{}); err == nil || !strings.Contains(err.Error(), "port 4000") {
		t.Errorf("taken port: %v", err)
	}
}

// An instance rebuilt that does not start is kept and reported; one that
// can't be built leaves nothing behind.
func TestRecoverInstance_Failures(t *testing.T) {
	scan, _, _ := recoveryFixture(t)
	sources, _ := ScanForRecovery(scan)
	replaceStart = func(string) error { return core.ToError("no answer within 120 seconds") }
	p, _ := PrepareRecovery(sourceNamed(t, sources, "main"), "")
	res, err := RecoverInstance(p, RecoverOptions{RecreateSchedule: true})
	if err == nil || !strings.Contains(err.Error(), "did not start") || res.Started || res.ScheduleRecreated {
		t.Errorf("err %v, result %+v", err, res)
	}
	if all := core.AllInstances(); len(all) != 1 {
		t.Errorf("the rebuilt instance was not kept: %v", all)
	}

	// a damaged dump: refused before anything is made
	legacy := sourceNamed(t, sources, "legacy")
	_ = os.WriteFile(legacy.LooseDB, []byte("not a dump"), 0600)
	p, _ = PrepareRecovery(legacy, "")
	if _, err := RecoverInstance(p, RecoverOptions{}); err == nil {
		t.Error("a damaged dump was restored")
	}
	if all := core.AllInstances(); len(all) != 1 {
		t.Errorf("a failed build left %v", all)
	}
}

// Under --dry-run nothing is made.
func TestRecoverInstance_DryRun(t *testing.T) {
	scan, crontab, started := recoveryFixture(t)
	sources, _ := ScanForRecovery(scan)
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	t.Cleanup(func() { core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), false) })
	for _, given := range []string{"main", "bench"} {
		p, err := PrepareRecovery(sourceNamed(t, sources, given), "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := RecoverInstance(p, RecoverOptions{RecreateSchedule: true, CopyBackups: true}); err != nil {
			t.Fatal(err)
		}
		p.Cleanup()
	}
	entries, _ := os.ReadDir(core.WorkPath(core.InstancesWord))
	for _, e := range entries {
		if !strings.Contains(e.Name(), core.RemovedFolderInfix) {
			t.Errorf("dry run made %s", e.Name())
		}
	}
	if len(core.AllInstances()) != 0 || *crontab != "" || len(*started) != 0 {
		t.Errorf("dry run changed something: %v %q %v", core.AllInstances(), *crontab, *started)
	}
}

// Nothing survived but a bucket: the instance is found by the host name of
// its archives, under each internal name it had, and goes on archiving there.
func TestRecoverFromLocation(t *testing.T) {
	recoveryFixture(t)
	location := backup.RemotePlace{Location: "s3:https://s3.example.org/b/chem", Variables: map[string]string{"AWS_ACCESS_KEY_ID": "i", "AWS_SECRET_ACCESS_KEY": "s"}}
	day := func(n int) time.Time { return time.Date(2026, 1, n, 10, 0, 0, 0, time.UTC) }
	orig := recoveryArchivesAt
	t.Cleanup(func() { recoveryArchivesAt = orig })
	recoveryArchivesAt = func(l backup.RemotePlace, password string) (backup.ResticRepo, map[string][]backup.ResticSnapshotInfo, error) {
		return backup.ResticRepo{Location: &l, Password: password}, map[string][]backup.ResticSnapshotInfo{
			"chem-11111111": {{ID: "aaaaaaaa11111111", Time: day(1)}},
			"chem-22222222": {{ID: "bbbbbbbb22222222", Time: day(3)}, {ID: "cccccccc33333333", Time: day(2)}},
		}, nil
	}
	recoveryArchives = func(backup.ResticRepo) ([]backup.ResticSnapshotInfo, error) {
		t.Error("the archives were listed twice")
		return nil, nil
	}
	sources, err := RecoverySourcesAt(location, "pw")
	if err != nil || len(sources) != 1 {
		t.Fatalf("sources %+v, %v", sources, err)
	}
	src := sources[0]
	if ok, why := src.Recoverable(); !ok || src.GivenName != "chem" || src.Internal != "chem-22222222" || len(src.archives) != 3 {
		t.Errorf("source %+v (%s)", src, why)
	}
	if d := src.Describe(); !strings.Contains(d, "3 archive(s), newest 2026-01-03") || !strings.Contains(d, location.Location) {
		t.Errorf("described as %q", d)
	}
	p, err := PrepareRecovery(src, "")
	if err != nil || !strings.HasPrefix(p.From, "archive bbbbbbbb") {
		t.Fatalf("prepared %+v, %v", p, err)
	}
	defer p.Cleanup()
	res, err := RecoverInstance(p, RecoverOptions{CopyBackups: true})
	if err != nil || !res.BackupsCopied {
		t.Fatalf("result %+v, %v", res, err)
	}
	place, err := backup.PlaceOf("chem", core.BackupKindArchive)
	if err != nil || place.Location != location.Location || backup.ArchivePassword("chem") != "pw" {
		t.Errorf("the instance archives at %+v, %v", place, err)
	}
	if f := backup.BackupFreshness("chem", day(4)); f.Archive == nil || !f.Archive.Equal(day(3)) {
		t.Errorf("the newest archive is of %v", f.Archive)
	}
}

// Nothing survived but the remote place of the snapshots: the instance is
// found by the host of its sets, rebuilt from the newest one fetched, and
// goes on sending its snapshots there.
func TestRecoverFromSnapshotLocation(t *testing.T) {
	scan, _, _ := recoveryFixture(t)
	location := backup.RemotePlace{Location: "s3:https://s3.example.org/b/chem-snapshots", Variables: map[string]string{"AWS_ACCESS_KEY_ID": "i", "AWS_SECRET_ACCESS_KEY": "s"}}
	sets, err := backup.SnapshotsIn(filepath.Join(scan, core.InstancesWord, "main-1a2b3c4d", core.InstanceBackupFolder), "main-1a2b3c4d")
	if err != nil || len(sets) == 0 {
		t.Fatalf("the fixture's sets: %v", err)
	}
	stamp := sets[0].TimestampStr
	full := func(id, s string, at time.Time) backup.RemoteSet {
		return backup.RemoteSet{ID: id, Stamp: s, Time: at, Instance: "chem-22222222", Full: true}
	}
	origAt, origFetch := recoveryRemoteSetsAt, recoveryFetchSet
	t.Cleanup(func() { recoveryRemoteSetsAt, recoveryFetchSet = origAt, origFetch })
	recoveryRemoteSetsAt = func(l backup.RemotePlace, password string) (backup.ResticRepo, map[string][]backup.RemoteSet, error) {
		return backup.ResticRepo{Location: &l, Password: password}, map[string][]backup.RemoteSet{
			"chem-22222222": {full("aaaa0001", stamp, time.Now().Add(-time.Hour)), full("aaaa0002", "20260101-020000", time.Now().Add(-48*time.Hour))},
		}, nil
	}
	fetched := ""
	recoveryFetchSet = func(repo backup.ResticRepo, set backup.RemoteSet, dir, internal string) error {
		fetched = set.Stamp
		copySetsAs(t, filepath.Join(scan, core.InstancesWord, "main-1a2b3c4d", core.InstanceBackupFolder), "main-1a2b3c4d", dir, internal)
		return nil
	}
	sources, err := RecoverySourcesAtSnapshots(location, "pw")
	if err != nil || len(sources) != 1 {
		t.Fatalf("sources %+v, %v", sources, err)
	}
	src := sources[0]
	if ok, why := src.Recoverable(); !ok || src.GivenName != "chem" || len(src.RemoteSets) != 2 || !src.KeepsArchiveAt() {
		t.Errorf("source %+v (%s)", src, why)
	}
	if d := src.Describe(); !strings.Contains(d, "2 snapshot(s) at "+location.Location) {
		t.Errorf("described as %q", d)
	}
	p, err := PrepareRecovery(src, "")
	if err != nil || fetched != stamp || !strings.Contains(p.From, location.Location) {
		t.Fatalf("prepared %+v, %v (fetched %q)", p, err, fetched)
	}
	defer p.Cleanup()
	res, err := RecoverInstance(p, RecoverOptions{CopyBackups: true})
	if err != nil || !res.BackupsCopied {
		t.Fatalf("result %+v, %v", res, err)
	}
	place, err := backup.PlaceOf("chem", core.BackupKindSnapshot)
	if err != nil || place.Location != location.Location || !place.Local || backup.ArchivePassword("chem") != "pw" {
		t.Errorf("the instance sends its snapshots to %+v, %v", place, err)
	}
}

// A copied work folder whose chem_orc.yml records folders chosen for the
// backups: the scan looks in them too, under the instances' own names.
func TestScanForRecoveryReadsTheChosenFolders(t *testing.T) {
	scan, _, _ := recoveryFixture(t)
	ext := t.TempDir()
	snapshots, archives := filepath.Join(ext, "snapshots"), filepath.Join(ext, "archives")
	if err := os.Rename(filepath.Join(scan, core.InstancesWord, "main-1a2b3c4d", core.InstanceBackupFolder), snapshots); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(scan, core.InstancesWord, "bench-0f0f0f0f", core.InstanceArchiveFolder), archives); err != nil {
		t.Fatal(err)
	}
	conf := "version: \"3.0\"\ninstances:\n  main:\n    name: main-1a2b3c4d\n    backup_folders:\n      snapshot: " + snapshots +
		"\n  bench:\n    name: bench-0f0f0f0f\n    backup_folders:\n      archive: " + archives + "\n"
	if err := os.WriteFile(filepath.Join(scan, core.DefaultConfigFilepath), []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	sources, err := ScanForRecovery(scan)
	if err != nil {
		t.Fatal(err)
	}
	if main := sourceNamed(t, sources, "main"); main.SetsDir != snapshots || len(main.Sets) != 1 {
		t.Errorf("main: sets in %q (%d); want the one in %s", main.SetsDir, len(main.Sets), snapshots)
	}
	if bench := sourceNamed(t, sources, "bench"); bench.ArchiveDir != archives || !bench.HasArchivePassword {
		t.Errorf("bench: archive %q (password %v); want %s with its password", bench.ArchiveDir, bench.HasArchivePassword, archives)
	}
}

// A recorded schedule with the prune of a remote place the rebuilt instance
// does not have is set up without that prune, not refused whole.
func TestRecoverInstanceDropsARemotePruneWithoutItsPlace(t *testing.T) {
	scan, crontab, _ := recoveryFixture(t)
	sources, _ := ScanForRecovery(scan)
	p, err := PrepareRecovery(sourceNamed(t, sources, "main"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Cleanup()
	p.Source.Schedule.Prunes.ArchiveRemote = backup.JobTime{Enabled: true, Cron: "0 5 * * 0"}
	res, err := RecoverInstance(p, RecoverOptions{RecreateSchedule: true})
	if err != nil {
		t.Fatal(err)
	}
	inst, _ := core.GetInstance("main")
	got := backup.RecordedSchedule("main")
	if !res.ScheduleRecreated || !got.SnapshotEnabled || got.Prunes.ArchiveRemote.Enabled || !strings.Contains(*crontab, "SNAPSHOT FOR "+inst.Name) {
		t.Errorf("result %+v, recorded %+v, crontab:\n%s", res, got, *crontab)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "archive-remote") {
		t.Errorf("warnings %v", res.Warnings)
	}
}
