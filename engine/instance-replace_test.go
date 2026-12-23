package engine

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/backup"
)

// replaceFixture is instance main (main-123), running, with a full
// snapshot, an archive with its password, and a schedule; the crontab and
// the start/stop seams are fakes. It returns the snapshot's stamp, the
// crontab and the given names started.
func replaceFixture(t *testing.T) (stamp string, crontab *string, started *[]string) {
	t.Helper()
	coretest.DuplicateTestSetup(t, "main")
	core.Conf.Set(core.JoinKey(core.StateWord, core.SelectorWord), "main")
	_ = core.WriteConfig(false)
	coretest.SetArchivePassword(t, "main-123", "s3cr3t")
	archive := core.InstanceArchiveDir("main-123")
	if err := os.MkdirAll(archive, 0700); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(archive, "config"), []byte("repo"), 0600)

	text := ""
	crontab = &text
	t.Cleanup(core.SetCrontabMocksForTest(func() (string, error) { return text, nil }, func(c string) error { text = c; return nil }))
	if err := backup.SetBackupSchedule("main", backup.BackupSchedule{SnapshotEnabled: true, SnapshotCron: "0 2 * * *"}); err != nil {
		t.Fatal(err)
	}

	set, err := backup.TakeSnapshot("main", core.PortionFull)
	if err != nil {
		t.Fatal(err)
	}
	// the old instance runs: its project's containers are Up
	exec := core.ExecCommand
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		if j := strings.Join(args, " "); strings.Contains(j, "ps -a") && strings.Contains(j, "=main-123") {
			return []byte("eln\tUp 3 minutes main-123-eln-1\n"), nil
		}
		return exec(stdin, name, args...)
	}

	var calls []string
	started = &calls
	origStart, origStop, origRefresh, origNow := replaceStart, replaceStop, replaceRefreshProxy, replaceNow
	t.Cleanup(func() {
		replaceStart, replaceStop, replaceRefreshProxy, replaceNow = origStart, origStop, origRefresh, origNow
	})
	replaceStart = func(givenName string) error { calls = append(calls, givenName); return nil }
	replaceStop = func(string) error { return nil }
	replaceRefreshProxy = func() {}
	replaceNow = func() time.Time { return time.Date(2026, 12, 7, 10, 0, 0, 0, time.Local) }
	return set.Stamp, crontab, started
}

// The workflow: the new instance takes the name, the backups (renamed to
// its internal name, with the archive and its password) and the schedules;
// the old one is retired, untouched; the porting summary names the change.
func TestInstanceReplace_TakesOver(t *testing.T) {
	stamp, crontab, started := replaceFixture(t)
	res, err := InstanceReplace("main", ReplaceOptions{TakeName: true, MoveBackups: true, MoveSchedules: true})
	if err != nil {
		t.Fatal(err)
	}
	newInternal := core.GetInternalName("main")
	if newInternal == "main-123" || !strings.HasPrefix(newInternal, "main-") || res.Internal != (PortedName{"main-123", newInternal}) {
		t.Fatalf("new internal %s, result %+v", newInternal, res.Internal)
	}
	retired := "retired-main-20261207"
	if core.GetInternalName(retired) != "main-123" || core.InstanceRetired(retired) == nil || core.InstanceRetired(retired).ReplacedBy != "main" {
		t.Errorf("the retired instance: %s %+v", core.GetInternalName(retired), core.InstanceRetired(retired))
	}
	if !core.ExistingDir(core.WorkPath(core.InstancesWord, "main-123", "shared")) {
		t.Error("the retired instance's folder was touched")
	}
	moved, _ := filepath.Glob(filepath.Join(core.InstanceBackupDir(newInternal), newInternal+"-*-"+stamp+"*"))
	if len(moved) < 5 {
		t.Errorf("the backups did not move, renamed: %v", moved)
	}
	if left, _ := os.ReadDir(core.InstanceBackupDir("main-123")); len(left) != 0 {
		t.Errorf("left with the retired instance: %v", left)
	}
	if list, _ := backup.RestorableSnapshots("main"); len(list) != 1 || list[0].TimestampStr != stamp {
		t.Errorf("the new instance lists %+v", list)
	}
	if coretest.ArchivePasswordOf(t, newInternal) != "s3cr3t" || coretest.ArchivePasswordOf(t, "main-123") != "" {
		t.Error("the archive password did not move with the archive")
	}
	if strings.Contains(*crontab, "FOR main-123\n") || !strings.Contains(*crontab, "FOR "+newInternal) {
		t.Errorf("schedules:\n%s", *crontab)
	}
	if !backup.RecordedSchedule("main").SnapshotEnabled || backup.RecordedSchedule(retired).Any() {
		t.Errorf("recorded schedules: main %+v, retired %+v", backup.RecordedSchedule("main"), backup.RecordedSchedule(retired))
	}
	if strings.Join(*started, ",") != "main" || selectedInstance() != "main" {
		t.Errorf("started %v, selected %s", *started, selectedInstance())
	}
	if len(res.Containers) == 0 || res.Containers[0].Old == res.Containers[0].New || len(PortingSummary(res)) < 2 {
		t.Errorf("porting: %+v", res)
	}
	if err := core.ValidateConfig(core.Conf.ConfigFileUsed()); err != nil {
		t.Errorf("chem_orc.yml no longer validates: %v", err)
	}
}

// The failure-injected restore: the new instance never gets healthy. All is
// undone: the old name, the backups and the schedules are back, the new
// instance is gone, and the old one runs again.
func TestInstanceReplace_UndoesEverythingOnFailure(t *testing.T) {
	_, crontab, started := replaceFixture(t)
	before := *crontab
	backupsBefore, _ := os.ReadDir(core.InstanceBackupDir("main-123"))
	cfgBefore, _ := os.ReadFile(core.Conf.ConfigFileUsed())
	replaceStart = func(givenName string) error {
		*started = append(*started, givenName+"@"+core.GetInternalName(givenName))
		if core.GetInternalName(givenName) != "main-123" {
			return errors.New("no answer within 120 seconds")
		}
		return nil
	}
	_, err := InstanceReplace("main", ReplaceOptions{TakeName: true, MoveBackups: true, MoveSchedules: true})
	if err == nil || !strings.Contains(err.Error(), "everything was put back") {
		t.Fatalf("err = %v", err)
	}
	if core.GetInternalName("main") != "main-123" || core.IsRetired("main") {
		t.Errorf("main is %s, retired %v", core.GetInternalName("main"), core.IsRetired("main"))
	}
	if all := core.AllInstances(); len(all) != 1 {
		t.Errorf("instances left: %v", all)
	}
	if backupsAfter, _ := os.ReadDir(core.InstanceBackupDir("main-123")); len(backupsAfter) != len(backupsBefore) {
		t.Errorf("backups %d, were %d", len(backupsAfter), len(backupsBefore))
	}
	if !core.ExistingFile(filepath.Join(core.InstanceArchiveDir("main-123"), "config")) {
		t.Error("the archive did not come back")
	}
	if *crontab != before {
		t.Errorf("schedules:\n%s\nwere\n%s", *crontab, before)
	}
	if cfgAfter, _ := os.ReadFile(core.Conf.ConfigFileUsed()); string(cfgAfter) != string(cfgBefore) {
		t.Errorf("chem_orc.yml:\n%s\nwas\n%s", cfgAfter, cfgBefore)
	}
	entries, _ := os.ReadDir(core.WorkPath(core.InstancesWord))
	if len(entries) != 1 {
		t.Errorf("instances/ holds %v", entries)
	}
	if n := len(*started); n != 2 || (*started)[n-1] != "main@main-123" {
		t.Errorf("starts: %v; want the new one, then the old one again", *started)
	}
}

// A db-only snapshot is refused with the reason; a retired instance can't
// be restored over.
func TestInstanceReplace_Refusals(t *testing.T) {
	replaceFixture(t)
	set, err := backup.TakeSnapshot("main", core.PortionDB)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := InstanceReplace("main", ReplaceOptions{Stamp: set.Stamp, TakeName: true}); err == nil || !strings.Contains(err.Error(), "database-only") {
		t.Errorf("db-only: %v", err)
	}
	if _, err := InstanceReplace("main", ReplaceOptions{NewName: "main"}); err == nil {
		t.Error("a new name that is taken must be refused")
	}
	if _, err := InstanceReplace("main", ReplaceOptions{NewName: "Dozzle"}); err == nil || !strings.Contains(err.Error(), "reserved name") {
		t.Errorf("a reserved new name: %v", err)
	}
	if core.GetInternalName("main") != "main-123" || len(core.AllInstances()) != 1 {
		t.Errorf("a refused new name changed the instances: %v", core.AllInstances())
	}
	core.SetRetired("main", &core.Retired{Since: "2026-12-01", ReplacedBy: "other"})
	if _, err := InstanceReplace("main", ReplaceOptions{TakeName: true}); err == nil || !strings.Contains(err.Error(), "retired") {
		t.Errorf("retired: %v", err)
	}
}

// A failed build: the new instance can't be built (its image
// can't be pulled), so InstanceRestore fails inside, before the build is on
// the undo stack. chem_orc.yml must come back as it was: no second entry for
// the old instance under its retired name.
func TestInstanceReplace_UndoesAFailedBuild(t *testing.T) {
	t.Run("set in this run", func(t *testing.T) { undoesAFailedBuild(t, false) })
	// chem_orc.yml read from the file, as a real run reads it (Viper's config
	// layer, under what this run Sets): a section deleted from the values Set
	// only came back from the file (an entry named retired-v-<date> would stay).
	t.Run("read from the file", func(t *testing.T) { undoesAFailedBuild(t, true) })
}

func undoesAFailedBuild(t *testing.T, fromFile bool) {
	_, crontab, _ := replaceFixture(t)
	if fromFile {
		if err := core.Conf.Reload(); err != nil {
			t.Fatal(err)
		}
	}
	before := *crontab
	cfgBefore, _ := os.ReadFile(core.Conf.ConfigFileUsed())
	callDir := core.CallVirtualizerDir
	t.Cleanup(func() { core.CallVirtualizerDir = callDir })
	core.CallVirtualizerDir = func(dir string, args []string) error {
		if strings.Contains(strings.Join(args, " "), "up --no-start") && !strings.HasSuffix(dir, "main-123") {
			return errors.New("docker compose up failed: manifest unknown")
		}
		return callDir(dir, args)
	}
	_, err := InstanceReplace("main", ReplaceOptions{TakeName: true, MoveBackups: true, MoveSchedules: true})
	if err == nil || !strings.Contains(err.Error(), "everything was put back") {
		t.Fatalf("err = %v", err)
	}
	if all := core.AllInstances(); len(all) != 1 || all[0] != "main" {
		t.Errorf("instances left: %v", all)
	}
	if *crontab != before {
		t.Errorf("schedules changed")
	}
	if cfgAfter, _ := os.ReadFile(core.Conf.ConfigFileUsed()); string(cfgAfter) != string(cfgBefore) {
		t.Errorf("chem_orc.yml:\n%s\nwas\n%s", cfgAfter, cfgBefore)
	}
}

// When the undo can't move the archive back, the new instance is not
// removed together with it: the archive is kept and the error says where.
func TestInstanceReplace_UndoKeepsBackupsItCannotMoveBack(t *testing.T) {
	replaceFixture(t)
	replaceStart = func(g string) error {
		if core.GetInternalName(g) != "main-123" {
			// the archive's old place is taken, so it can't go back
			d := core.InstanceArchiveDir("main-123")
			_ = os.MkdirAll(d, 0700)
			_ = os.WriteFile(filepath.Join(d, "x"), nil, 0600)
			return errors.New("no answer within 120 seconds")
		}
		return nil
	}
	_, err := InstanceReplace("main", ReplaceOptions{TakeName: true, MoveBackups: true})
	if err == nil {
		t.Fatal("expected an error")
	}
	var kept []string
	_ = filepath.Walk(core.WorkPath(core.InstancesWord), func(p string, i os.FileInfo, e error) error {
		if e == nil && !i.IsDir() && filepath.Base(p) == "config" && strings.Contains(p, core.InstanceArchiveFolder) {
			if b, _ := os.ReadFile(p); string(b) == "repo" {
				kept = append(kept, p)
			}
		}
		return nil
	})
	if len(kept) != 1 {
		t.Fatalf("the archive repository exists in %d places: %v", len(kept), kept)
	}
	if !strings.Contains(err.Error(), filepath.Dir(filepath.Dir(kept[0]))) {
		t.Errorf("the error does not say where the archive is (%s): %v", kept[0], err)
	}
	if strings.Contains(err.Error(), "everything was put back") {
		t.Errorf("the error claims everything was put back: %v", err)
	}
}

// A stop that fails halfway leaves some services off: the undo starts the
// instance again.
func TestInstanceReplace_FailedStopIsUndone(t *testing.T) {
	_, _, started := replaceFixture(t)
	replaceStop = func(string) error { return errors.New("one service did not stop") }
	if _, err := InstanceReplace("main", ReplaceOptions{TakeName: true}); err == nil {
		t.Fatal("expected an error")
	}
	if strings.Join(*started, ",") != "main" {
		t.Errorf("started %v, want the old instance again", *started)
	}
}

// A restore by replacement keeps the published port of the old instance
// when its address names none (a reverse proxy of the administrator's own
// still reaches it), with the host part of the mapping too; the retired
// instance keeps its own compose file as it is.
func TestInstanceReplace_KeepsThePublishedPort(t *testing.T) {
	for _, tc := range []struct {
		name, mapping, wantBind, wantPort string
		takeName                          bool
	}{
		{"port only, name taken", "4000:4000", "", "4000", true},
		{"port only, new name", "4000:4000", "", "4000", false},
		{"host part, name taken", "127.0.0.1:4100:4000", "127.0.0.1:", "4100", true},
		{"host part, new name", "127.0.0.1:4100:4000", "127.0.0.1:", "4100", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			replaceFixture(t)
			oldCompose := core.WorkPath(core.InstancesWord, "main-123", core.ComposeFilename)
			if err := os.WriteFile(oldCompose, []byte("services:\n  eln:\n    image: eln-test:4.0\n    ports:\n      - \""+tc.mapping+"\"\n"), 0644); err != nil {
				t.Fatal(err)
			}
			core.Conf.Set(core.JoinKey(core.InstancesWord, "main", "accessAddress"), "https://eln.example.org")
			core.Conf.Set(core.JoinKey(core.InstancesWord, "main", "port"), tc.wantPort)
			if err := core.WriteConfig(false); err != nil {
				t.Fatal(err)
			}
			opts := ReplaceOptions{TakeName: tc.takeName}
			newGiven := "main"
			if !tc.takeName {
				opts.NewName, newGiven = "main2", "main2"
			}
			if _, err := InstanceReplace("main", opts); err != nil {
				t.Fatal(err)
			}
			bind, port, set, err := core.PublishedExposure(core.WorkPath(core.InstancesWord, core.GetInternalName(newGiven), core.ComposeFilename))
			if err != nil || !set || port != tc.wantPort || bind != tc.wantBind {
				t.Errorf("the new instance publishes %q %q (set %v, %v), want %q %q", bind, port, set, err, tc.wantBind, tc.wantPort)
			}
			if got := core.Conf.GetString(core.JoinKey(core.InstancesWord, newGiven, "port")); got != tc.wantPort {
				t.Errorf("chem_orc.yml has port %q for the new instance, want %q", got, tc.wantPort)
			}
			if b, _ := os.ReadFile(oldCompose); !strings.Contains(string(b), tc.mapping) {
				t.Errorf("the retired instance's compose file changed:\n%s", b)
			}
		})
	}
}

// When the old port can't be read, the new instance gets a fresh one.
func TestInstanceReplace_FreshPortWhenTheOldOneIsUnreadable(t *testing.T) {
	replaceFixture(t)
	oldCompose := core.WorkPath(core.InstancesWord, "main-123", core.ComposeFilename)
	if err := os.WriteFile(oldCompose, []byte("services:\n  eln:\n    image: eln-test:4.0\n"), 0644); err != nil {
		t.Fatal(err)
	}
	core.Conf.Set(core.JoinKey(core.InstancesWord, "main", "accessAddress"), "https://eln.example.org")
	if _, err := InstanceReplace("main", ReplaceOptions{TakeName: true}); err != nil {
		t.Fatal(err)
	}
	if got := core.Conf.GetString(core.JoinKey(core.InstancesWord, "main", "port")); got == "" {
		t.Error("the new instance has no port")
	}
}

// With the backups kept with the retired instance, its remote places stay
// with it: the schedules that move do not carry the prunes of those places,
// which could only fail; the rest moves.
func TestInstanceReplaceMovesNoRemotePruneWithoutItsPlace(t *testing.T) {
	_, crontab, _ := replaceFixture(t)
	if err := core.UpdateCredentials("test", func(c *core.Credentials) error {
		entry := c.Instances["main-123"]
		entry.Places = map[string]core.CredentialsPlace{core.BackupKindSnapshot: {Location: "s3:https://s3.example.org/bucket/main-snapshots"}}
		c.Instances["main-123"] = entry
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	sched := backup.BackupSchedule{SnapshotEnabled: true, SnapshotCron: "0 2 * * *",
		Prunes: backup.PruneSchedule{SnapshotLocal: backup.JobTime{Enabled: true, Cron: "0 4 * * *"}, SnapshotRemote: backup.JobTime{Enabled: true, Cron: "0 5 * * *"}}}
	if err := backup.SetBackupSchedule("main", sched); err != nil {
		t.Fatal(err)
	}
	buf, _ := coretest.CaptureLog(t)
	if _, err := InstanceReplace("main", ReplaceOptions{TakeName: true, MoveSchedules: true}); err != nil {
		t.Fatal(err)
	}
	newInternal := core.GetInternalName("main")
	got := backup.RecordedSchedule("main")
	if !got.SnapshotEnabled || !got.Prunes.SnapshotLocal.Enabled || got.Prunes.SnapshotRemote.Enabled {
		t.Errorf("recorded schedule of the new instance: %+v", got)
	}
	if !strings.Contains(*crontab, "FOR "+newInternal) || strings.Contains(*crontab, "--"+core.RemoteFlag) {
		t.Errorf("crontab:\n%s", *crontab)
	}
	if !strings.Contains(buf.String(), "snapshot-remote") {
		t.Errorf("no decision line for the dropped prune:\n%s", buf.String())
	}
}

// The new instance keeps the retention the old one has now (not the one of
// the snapshot), so the backups that move are pruned as before.
func TestInstanceReplace_KeepsTheRetention(t *testing.T) {
	stamp, _, _ := replaceFixture(t)
	remote := core.PlaceName(core.BackupKindArchive, core.BackupPlaceRemote)
	if err := backup.SetRetention("main", backup.Retention{KeepDays: 40, KeepWeekly: 5, KeepMonthly: 30}); err != nil {
		t.Fatal(err)
	}
	if err := backup.SetPlaceRetention("main", remote, backup.Retention{KeepDays: 90}); err != nil {
		t.Fatal(err)
	}
	if _, err := InstanceReplace("main", ReplaceOptions{TakeName: true, MoveBackups: true, MoveSchedules: true, Stamp: stamp}); err != nil {
		t.Fatal(err)
	}
	if r := backup.RetentionOf("main"); r.KeepDays != 40 || r.KeepWeekly != 5 || r.KeepMonthly != 30 {
		t.Errorf("the retention was not kept: %+v", r)
	}
	if r := backup.PlaceRetention("main", remote); r.KeepDays != 90 {
		t.Errorf("the retention of the remote place was not kept: %+v", r)
	}
	if err := core.ValidateConfig(core.Conf.ConfigFileUsed()); err != nil {
		t.Errorf("chem_orc.yml no longer validates: %v", err)
	}
}
