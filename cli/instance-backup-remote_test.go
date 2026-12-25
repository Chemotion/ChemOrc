package cli

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/backup"
)

const remoteSnapLocation = "s3:https://s3.example.org/bucket/testinst-snapshots"

// remoteSetJSON is a restic listing holding one full snapshot set of
// internal, taken at stamp.
func remoteSetJSON(t *testing.T, internal, stamp string, age time.Duration) string {
	t.Helper()
	var paths []string
	for _, suffix := range []string{".sql.gz", ".data.tar.gz", ".folder.tar.gz", ".settings.yml"} {
		paths = append(paths, core.RemoteSnapshotMount+"/"+internal+"-4.0.2-"+stamp+suffix)
	}
	b, err := json.Marshal([]map[string]any{{
		"id": "feedface0123456789", "time": time.Now().Add(-age).UTC().Format(time.RFC3339), "paths": paths,
		"hostname": core.ArchiveHostPrefix + internal, "tags": []string{core.RemoteSnapshotTag, stamp},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// withSnapshotPlace gives testinst a snapshot place (kept here too when
// local) at the storage f, which then lists one set taken at stamp.
func withSnapshotPlace(t *testing.T, f *archStorage, local bool, stamp string) {
	t.Helper()
	args := []string{"instance", "settings", "backups", "snapshots", "set", "-n", "testinst", "--location", remoteSnapLocation, "--storage-logins-file", archCreds(t)}
	if local {
		args = append(args, "--keep-local")
	}
	if _, err := runArch(t, true, args...); err != nil {
		t.Fatal(err)
	}
	f.snapshots = remoteSetJSON(t, core.InternalNameOrEmpty("testinst"), stamp, time.Hour)
}

// writeLocalSet writes a full snapshot set of testinst taken at stamp.
func writeLocalSet(t *testing.T, stamp string) {
	t.Helper()
	dir := core.InstanceBackupDir(core.InternalNameOrEmpty("testinst"))
	if err := core.MkdirAllDefault(dir); err != nil {
		t.Fatal(err)
	}
	prefix := core.JoinPath(dir, core.InternalNameOrEmpty("testinst")+"-4.0.2-"+stamp)
	for _, suffix := range []string{core.SnapshotDBSuffix, core.SnapshotDataSuffix} {
		if err := core.WriteFileDefault(prefix+suffix, []byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	coretest.WriteFullSetParts(t, prefix)
}

// lineHas: a line of out holds all of words.
func lineHas(out string, words ...string) bool {
	for _, line := range strings.Split(out, "\n") {
		all := true
		for _, w := range words {
			all = all && strings.Contains(line, w)
		}
		if all {
			return true
		}
	}
	return false
}

func TestListAndPruneTheRemotePlace(t *testing.T) {
	archSetup(t)
	f := &archStorage{}
	f.install(t)

	if _, err := runArch(t, true, "instance", "backup", "list", "-n", "testinst", "--remote", "--type", "snapshot"); err == nil || !strings.Contains(err.Error(), "no remote place") {
		t.Errorf("listing a place that isn't set: %v", err)
	}
	withSnapshotPlace(t, f, true, "20260701-020000")

	out, err := runArch(t, false, "instance", "backup", "list", "-n", "testinst", "--remote", "--type", "snapshot")
	if err != nil || !strings.Contains(out, "20260701-020000") || !strings.Contains(out, "KEEP") || !strings.Contains(out, remoteSnapLocation) {
		t.Errorf("remote list: %v\n%s", err, out)
	}
	noSecretsLeaked(t, out, archSecretKey, archAccessID)

	out, err = runArch(t, false, "instance", "backup", "list", "-n", "testinst", "--type", "snapshot")
	if err != nil || !strings.Contains(out, "--remote") {
		t.Errorf("the list here doesn't point to the remote place: %v\n%s", err, out)
	}

	// each list says where a set is, and which full set is not sent yet
	writeLocalSet(t, "20260701-020000")
	writeLocalSet(t, "20260702-020000")
	out, err = runArch(t, false, "instance", "backup", "list", "-n", "testinst", "--type", "snapshot")
	if err != nil || !lineHas(out, "20260701-020000", "here and there") || !lineHas(out, "20260702-020000", "NOT YET SENT") {
		t.Errorf("where the sets are: %v\n%s", err, out)
	}
	out, err = runArch(t, false, "instance", "backup", "list", "-n", "testinst", "--remote", "--type", "snapshot")
	if err != nil || !lineHas(out, "20260701-020000", "here and there") {
		t.Errorf("where the sets there are: %v\n%s", err, out)
	}
	// a place that doesn't answer holds up no list
	f.slow = true
	out, err = runArch(t, false, "instance", "backup", "list", "-n", "testinst", "--type", "snapshot")
	if err != nil || !strings.Contains(out, "the remote place did not answer within 30 s; where each backup is was not checked") || strings.Contains(out, "NOT YET SENT") || !strings.Contains(out, "20260702-020000") {
		t.Errorf("a slow place: %v\n%s", err, out)
	}
	f.slow = false

	// the one set is the newest and kept: nothing is forgotten
	n := len(f.calls)
	out, err = runArch(t, false, "instance", "backup", "prune", "-n", "testinst", "--remote", "--type", "snapshot", "--force")
	if err != nil || !strings.Contains(out, "Nothing to prune") {
		t.Errorf("remote prune: %v\n%s", err, out)
	}
	for _, c := range f.calls[n:] {
		if strings.Contains(c, " forget ") {
			t.Errorf("a kept set was forgotten: %s", c)
		}
	}
	if _, err := runArch(t, true, "instance", "backup", "prune", "-n", "testinst", "--remote", "--type", "archive", "--force"); err == nil || !strings.Contains(err.Error(), "no remote place") {
		t.Errorf("pruning a place that isn't set: %v", err)
	}
}

// A place that is there but can't be read is reported as that, by the list
// and by the restore, not as a place that was never set.
func TestAnUnreadablePlaceIsNotAMissingOne(t *testing.T) {
	archSetup(t)
	if err := os.WriteFile(core.CredentialsPath(), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := runArch(t, true, "instance", "backup", "list", "-n", "testinst", "--remote", "--type", "snapshot"); err == nil || !strings.Contains(err.Error(), "can't be read") {
		t.Errorf("listing: %v", err)
	}
	if _, err := runRestore(t, "--quiet", "--remote", "--take-name", "--move-backups"); err == nil || !strings.Contains(err.Error(), "can't be read") || strings.Contains(err.Error(), "no remote place") {
		t.Errorf("restoring: %v", err)
	}
}

func TestRestoreFromTheRemotePlace(t *testing.T) {
	archSetup(t)
	f := &archStorage{}
	f.install(t)
	got := restoreFixture(t)
	withSnapshotPlace(t, f, false, "20260701-020000")

	var fetched []string
	origFetch := fetchRemoteSnapshot
	t.Cleanup(func() { fetchRemoteSnapshot = origFetch })
	fetchRemoteSnapshot = func(givenName, target string) (string, error) {
		fetched = append(fetched, target)
		return "20260701-020000", nil
	}

	if _, err := runRestore(t, "--quiet", "--remote", "20270101", "--take-name", "--move-backups"); err == nil || len(fetched) != 0 {
		t.Errorf("a stamp that isn't there: %v, fetched %v", err, fetched)
	}
	if _, err := runRestore(t, "--quiet", "--remote", "20260701", "--take-name", "--move-backups"); err != nil {
		t.Fatal(err)
	}
	if len(fetched) != 1 || fetched[0] != "20260701-020000" || *got == nil || (*got).Stamp != "20260701-020000" {
		t.Errorf("fetched %v, restored %+v", fetched, *got)
	}
	// without a target, quiet: the newest full set there
	fetched, *got = nil, nil
	if _, err := runRestore(t, "--quiet", "--remote", "--take-name", "--move-backups"); err != nil {
		t.Fatal(err)
	}
	if len(fetched) != 1 || fetched[0] != "20260701-020000" {
		t.Errorf("newest: fetched %v", fetched)
	}
}

func TestTheScheduleAndRetentionOfTheRemotePlaces(t *testing.T) {
	archSetup(t)
	f := &archStorage{}
	f.install(t)
	crontab := ""
	defer core.SetCrontabMocksForTest(func() (string, error) { return crontab, nil }, func(c string) error { crontab = c; return nil })()

	remotePrune := pruneFlag(core.PlaceName(core.BackupKindSnapshot, core.BackupPlaceRemote))
	if err := runSchedule(t, "-q", "instance", "backup", "schedule", "-n", "testinst", "--"+remotePrune, "daily"); err == nil || !strings.Contains(err.Error(), "remote place") {
		t.Errorf("a prune of a place that isn't set: %v", err)
	}
	withSnapshotPlace(t, f, true, "20260701-020000")
	if err := runSchedule(t, "-q", "instance", "backup", "schedule", "-n", "testinst", "--snapshot", "daily", "--"+remotePrune, "weekly", "--prune-archive-local", "weekly"); err != nil {
		t.Fatal(err)
	}
	sched, _ := backup.GetBackupSchedule("testinst")
	if !sched.SnapshotEnabled || sched.Prunes.SnapshotRemote.Cron != core.SchedulePeriods[core.ScheduleJobPruneSnapshotRemote]["weekly"] ||
		sched.Prunes.ArchiveLocal.Cron != core.SchedulePeriods[core.ScheduleJobPruneArchiveLocal]["weekly"] || sched.Prunes.SnapshotLocal.Enabled {
		t.Errorf("schedule: %+v", sched)
	}
	if !strings.Contains(crontab, "'--type' 'snapshot' '--remote' '--force'") {
		t.Errorf("the crontab has no prune of the remote place:\n%s", crontab)
	}
	place := core.PlaceName(core.BackupKindSnapshot, core.BackupPlaceRemote)
	if err := runSchedule(t, "-q", "instance", "backup", "schedule", "-n", "testinst", "--place", place, "--keep-days", "3"); err != nil {
		t.Fatal(err)
	}
	if r := backup.PlaceRetention("testinst", place); r.KeepDays != 3 {
		t.Errorf("the remote retention: %+v", r)
	}
	if r := backup.RetentionOf("testinst"); r.KeepDays == 3 {
		t.Errorf("the retention here changed too: %+v", r)
	}
	if err := runSchedule(t, "-q", "instance", "backup", "schedule", "-n", "testinst", "--place", "elsewhere", "--keep-days", "3"); err == nil {
		t.Error("an unknown place was accepted")
	}
	if err := core.ValidateConfig(core.Conf.ConfigFileUsed()); err != nil {
		t.Errorf("the stored file is not valid: %v", err)
	}
}

func TestRecoveryFromASnapshotPlace(t *testing.T) {
	archSetup(t)
	origAt, origPrepare, origRecover := recoverySourcesAtSnapshots, prepareRecovery, recoverInstance
	t.Cleanup(func() {
		recoverySourcesAtSnapshots, prepareRecovery, recoverInstance = origAt, origPrepare, origRecover
	})
	var gotLocation backup.RemotePlace
	recoverySourcesAtSnapshots = func(l backup.RemotePlace, password string) ([]engine.RecoverySource, error) {
		gotLocation = l
		return []engine.RecoverySource{{GivenName: "main", Internal: "main-1a2b3c4d", SnapshotLocation: l.Location, HasArchivePassword: true,
			RemoteSets: []backup.RemoteSet{{Stamp: "20260702-020000", Full: true, Time: time.Now()}, {Stamp: "20260701-020000", Full: true, Time: time.Now().Add(-24 * time.Hour)}}}}, nil
	}
	var gotStamp string
	prepareRecovery = func(s engine.RecoverySource, stamp string) (engine.PreparedRecovery, error) {
		gotStamp = stamp
		return engine.PreparedRecovery{Source: s, From: "snapshot " + stamp}, nil
	}
	recoverInstance = func(p engine.PreparedRecovery, o engine.RecoverOptions) (engine.RecoverResult, error) {
		return engine.RecoverResult{GivenName: p.Source.GivenName, From: p.From, Address: "http://localhost:4000", BackupsCopied: o.CopyBackups}, nil
	}
	pw := archFile(t, "pw.txt", archOldPass+"\n", 0o600)
	base := []string{"instance", "new", "from-backup", "--snapshot-location", remoteSnapLocation, "--storage-logins-file", archCreds(t), "--archive-password-file", pw}
	out, err := runArch(t, true, append(base, "--instances", "main", "--copy-backups", "--recreate-schedules")...)
	if err != nil {
		t.Fatalf("recovery: %v\n%s", err, out)
	}
	if gotLocation.Location != remoteSnapLocation || gotStamp != "" {
		t.Errorf("location %q, stamp %q", gotLocation.Location, gotStamp)
	}
	noSecretsLeaked(t, out, archSecretKey, archAccessID, archOldPass)

	// interactive: the set is chosen
	prompter = stubPrompter{confirmFn: func() bool { return true }, passwordFn: func() string { return archOldPass },
		multiFn:  func(options []string, selected []bool) []int { return []int{0} },
		selectFn: func(options []string) string { return options[1] }}
	if out, err = runArch(t, false, "instance", "new", "from-backup", "--snapshot-location", remoteSnapLocation, "--storage-logins-file", archCreds(t)); err != nil {
		t.Fatalf("interactive recovery: %v\n%s", err, out)
	}
	if gotStamp != "20260701-020000" || !strings.Contains(out, "its snapshots stay at "+remoteSnapLocation) {
		t.Errorf("stamp %q\n%s", gotStamp, out)
	}
	if _, err := runArch(t, true, append(base, "--archive-location", archLocation)...); err == nil || !strings.Contains(err.Error(), "give one") {
		t.Errorf("two places: %v", err)
	}
}

// withArchivePlace gives testinst an archive place (kept here too) at the
// storage f, which then lists archives with these IDs, the oldest last.
func withArchivePlace(t *testing.T, f *archStorage, ages map[string]time.Duration) {
	t.Helper()
	f.snapshots = "[]" // one storage answers for both places
	if _, err := runArch(t, true, "instance", "settings", "backups", "archives", "set", "-n", "testinst", "--location", archLocation, "--storage-logins-file", archCreds(t), "--keep-local"); err != nil {
		t.Fatal(err)
	}
	internal := core.InternalNameOrEmpty("testinst")
	var list []map[string]any
	for id, age := range ages {
		list = append(list, map[string]any{"id": id, "time": time.Now().Add(-age).UTC().Format(time.RFC3339), "paths": []string{"/data"}, "hostname": core.ArchiveHostPrefix + internal, "tags": []string{internal}})
	}
	b, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	f.snapshots = string(b)
}

const (
	newArchive = "aaaa000011112222"
	twinOne    = "bbbb000011112222"
	twinTwo    = "bbbb999911112222"
	oldArchive = "cccc000011112222"
	keptOld    = "cccc999911112222"
)

// The archives at their remote place are listed, pruned past the retention
// only after a yes, and found by the start of their ID.
func TestTheArchivesOfTheRemotePlace(t *testing.T) {
	archSetup(t)
	f := &archStorage{}
	f.install(t)
	withArchivePlace(t, f, map[string]time.Duration{newArchive: time.Hour, twinOne: 26 * time.Hour, twinTwo: 50 * time.Hour, keptOld: time.Since(time.Date(2016, 6, 15, 12, 0, 0, 0, time.UTC)), oldArchive: time.Since(time.Date(2016, 6, 14, 12, 0, 0, 0, time.UTC))})

	// both kinds asked for: the one without a place is told, not an error
	out, err := runArch(t, false, "instance", "backup", "list", "-n", "testinst", "--remote")
	if err != nil || !lineHas(out, newArchive, "KEEP") || !strings.Contains(out, "have no remote place") {
		t.Errorf("list of both kinds: %v\n%s", err, out)
	}
	pruned := func() bool {
		return strings.Contains(strings.Join(f.calls, "\n"), " forget ")
	}
	args := []string{"instance", "backup", "prune", "-n", "testinst", "--remote", "--type", "archive"}
	if _, err := runArch(t, true, args...); err == nil || !strings.Contains(err.Error(), "--force") || pruned() {
		t.Errorf("a quiet prune without --force: %v, pruned %v", err, pruned())
	}
	prompter = stubPrompter{confirmFn: func() bool { return false }}
	if out, err := runArch(t, false, args...); err != nil || !strings.Contains(out, "aborted") || pruned() {
		t.Errorf("a prune answered with no: %v\n%s", err, out)
	}
	prompter = stubPrompter{confirmFn: func() bool { return true }}
	if out, err := runArch(t, false, args...); err != nil || !lineHas(out, oldArchive, "PRUNE") || !pruned() {
		t.Errorf("a prune answered with yes: %v\n%s", err, out)
	}
}

// What `restore --remote` restores: the archive a start of an ID names, the
// one picked from a list, never a guess.
func TestRestoreAnArchiveFromTheRemotePlace(t *testing.T) {
	archSetup(t)
	f := &archStorage{}
	f.install(t)
	got := restoreFixture(t)
	withArchivePlace(t, f, map[string]time.Duration{newArchive: time.Hour, twinOne: 26 * time.Hour, twinTwo: 50 * time.Hour})
	var made []string
	orig := remoteArchiveToSet
	t.Cleanup(func() { remoteArchiveToSet = orig })
	remoteArchiveToSet = func(_, id string) (string, error) {
		made = append(made, id)
		return "20260101-120000", nil
	}
	choices := []string{"--remote", "--take-name", "--move-backups"}
	for _, c := range []struct {
		name    string
		args    []string
		archive string
		refusal string
	}{
		{"a whole ID", []string{"--quiet", newArchive}, newArchive, ""},
		{"the start of an ID", []string{"--quiet", "bbbb9"}, twinTwo, ""},
		{"a start of two", []string{"--quiet", "bbbb"}, "", "more than one archive"},
		{"unknown", []string{"--quiet", "dddd"}, "", "neither a snapshot nor an archive"},
		{"unknown, of a kind", []string{"--quiet", "dddd", "--type", "archive"}, "", "is no archive at the remote place"},
		{"nothing named", []string{"--quiet"}, "", "archive's ID"},
		{"the other kind", []string{"--quiet", "--type", "snapshot"}, "", "no remote place"},
	} {
		made, *got = nil, nil
		_, err := runRestore(t, append(append([]string{}, choices...), c.args...)...)
		if c.refusal != "" {
			if err == nil || !strings.Contains(err.Error(), c.refusal) || len(made) != 0 || *got != nil {
				t.Errorf("%s: %v, made %v", c.name, err, made)
			}
			continue
		}
		if err != nil || len(made) != 1 || made[0] != c.archive || *got == nil {
			t.Errorf("%s: %v, made %v", c.name, err, made)
		}
	}
	// interactive: the only kind with a place is not asked about
	made = nil
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), false)
	prompter = stubPrompter{confirmFn: func() bool { return true }, selectFn: func(options []string) string {
		for _, o := range options {
			if strings.HasPrefix(o, twinOne) {
				return o
			}
		}
		t.Errorf("asked something else: %v", options)
		return options[0]
	}}
	if _, err := runRestore(t, choices...); err != nil || len(made) != 1 || made[0] != twinOne {
		t.Errorf("picked from the list: %v, made %v", err, made)
	}
}

// --type decides which place is read: an archive can be restored while the
// place of the snapshots doesn't answer.
func TestRestoreReadsOnlyThePlaceOfItsType(t *testing.T) {
	archSetup(t)
	f := &archStorage{}
	f.install(t)
	restoreFixture(t)
	withSnapshotPlace(t, f, true, "20260701-020000")
	withArchivePlace(t, f, map[string]time.Duration{newArchive: time.Hour})
	orig := remoteArchiveToSet
	t.Cleanup(func() { remoteArchiveToSet = orig })
	remoteArchiveToSet = func(_, _ string) (string, error) { return "20260101-120000", nil }

	f.calls = nil
	if _, err := runRestore(t, "--quiet", "--remote", "--type", "archive", newArchive, "--take-name", "--move-backups"); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) == 0 || strings.Contains(strings.Join(f.calls, "\n"), "testinst-snapshots") {
		t.Errorf("the place of the snapshots was read: %v", f.calls)
	}
}

// A dry run reads no remote place and no archive: it says what would be
// fetched, and names no other snapshot as the one to restore.
func TestADryRunOfARestoreFromElsewhere(t *testing.T) {
	archSetup(t)
	f := &archStorage{}
	f.install(t)
	got := restoreFixture(t)
	withSnapshotPlace(t, f, true, "20260701-020000")
	withArchivePlace(t, f, map[string]time.Duration{newArchive: time.Hour})
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), false)
	f.calls = nil
	for _, c := range []struct{ name, target, kind, want string }{
		{"a snapshot", "20260701-020000", "", "would fetch snapshot set 20260701-020000"},
		{"the newest", "", "", "would fetch snapshot set (the newest)"},
		{"an archive", newArchive, "", "would restore archive " + newArchive},
		{"digits that are an archive", "20260701", "archive", "would restore archive 20260701"},
	} {
		args := []string{"--dry-run", "--remote", "--take-name", "--move-backups"}
		if c.target != "" {
			args = append(args, c.target)
		}
		if c.kind != "" {
			args = append(args, "--type", c.kind)
		}
		prompter = stubPrompter{confirmFn: func() bool { return true }}
		out, err := runRestore(t, args...)
		if err != nil || !strings.Contains(out, c.want) || !strings.Contains(out, "would then turn testinst off") {
			t.Errorf("%s: %v\n%s", c.name, err, out)
		}
	}
	if _, err := runRestore(t, "--dry-run", "--remote", "--type", "archive", "--take-name", "--move-backups"); err == nil || !strings.Contains(err.Error(), "a dry run does not open the archives") {
		t.Errorf("an archive without its ID: %v", err)
	}
	if len(f.calls) != 0 || *got != nil {
		t.Errorf("calls %v, restored %+v", f.calls, *got)
	}
}

// A recovery from a place in a dry run says that the place was not read,
// instead of that it holds nothing.
func TestADryRunOfARecoveryFromAPlace(t *testing.T) {
	archSetup(t)
	f := &archStorage{}
	f.install(t)
	pw := archFile(t, "pw.txt", archOldPass+"\n", 0o600)
	for _, flag := range []string{"--snapshot-location", "--archive-location"} {
		out, err := runArch(t, false, "--dry-run", "instance", "new", "from-backup", flag, remoteSnapLocation, "--storage-logins-file", archCreds(t), "--archive-password-file", pw, "--instances", "main,second", "--copy-backups", "--skip-schedules")
		if err != nil || !strings.Contains(out, "Would rebuild main,second from the") || !strings.Contains(out, "was not checked") || len(f.calls) != 0 {
			t.Errorf("%s: %v, calls %v\n%s", flag, err, f.calls, out)
		}
	}
}

// A fetch that fails names the snapshot that was wanted.
func TestAFailedFetchNamesTheSnapshot(t *testing.T) {
	archSetup(t)
	f := &archStorage{}
	f.install(t)
	restoreFixture(t)
	withSnapshotPlace(t, f, true, "20260701-020000")
	orig := fetchRemoteSnapshot
	t.Cleanup(func() { fetchRemoteSnapshot = orig })
	fetchRemoteSnapshot = func(_, _ string) (string, error) { return "", os.ErrDeadlineExceeded }
	if _, err := runRestore(t, "--quiet", "--remote", "--take-name", "--move-backups"); err == nil || !strings.Contains(err.Error(), "fetch snapshot 20260701-020000 from") {
		t.Errorf("error: %v", err)
	}
}
