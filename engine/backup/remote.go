package backup

import (
	"context"
	"errors"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// Remote places: the snapshots and the archives of an instance can each be
// kept at one remote place, in a restic repository opened with the
// instance's archive password (RemotePlace, PlaceOf).
//
//   - A snapshot set is sent there whole by the run that takes it: its files
//     are backed up into the snapshot place's repository, tagged
//     RemoteSnapshotTag and its stamp, with the host of the instance
//     (sendPending). Fetched back, the files go into the backup folder, and
//     the set is restored as any other (FetchRemoteSnapshot).
//   - Archives kept here and there are copied from the repository here with
//     `restic copy` by the run that makes them: the remote place holds the
//     same archives, without a second database dump (InstanceArchive). Kept
//     only there, they are made there.
//
// Each run sends what an earlier one could not. A send prunes nothing: each
// place has a prune job of its own (PruneRemote).

// RemoteSet is a snapshot set at the remote place of an instance's
// snapshots, as listed: the restic snapshot that holds it, the stamp and
// instance (internal name) it was taken of, its files, and whether the
// place's retention keeps it.
type RemoteSet struct {
	ID         string    `json:"id"`
	Stamp      string    `json:"stamp"`
	Time       time.Time `json:"time"`
	Instance   string    `json:"instance"`
	Files      []string  `json:"files"`
	ELNVersion string    `json:"elnVersion,omitempty"`
	Encrypted  bool      `json:"encrypted"`
	Full       bool      `json:"full"`
	Keep       bool      `json:"keep"`
	Reason     string    `json:"reason"`
	// Where: core.BackupWhereBoth when the set is on this computer too,
	// else core.BackupWhereThere.
	Where string `json:"where"`
}

// remoteSetsOf reads the snapshot sets out of the restic snapshots of a
// snapshot place, newest first; anything else there is passed over: a
// snapshot whose ID is not restic's or whose instance can't be a folder
// name, and the files of a set that are not a set's (only those are
// fetched).
func remoteSetsOf(list []ResticSnapshotInfo) []RemoteSet {
	sets := []RemoteSet{}
	for _, a := range list {
		if !slices.Contains(a.Tags, core.RemoteSnapshotTag) {
			continue
		}
		s := RemoteSet{ID: a.ID, Time: a.Time, Instance: strings.TrimPrefix(a.Hostname, core.ArchiveHostPrefix)}
		if !resticSnapshotIDPattern.MatchString(s.ID) || core.NamePartValidate(s.Instance) != nil {
			core.LogDebug("Passing over the snapshot %q of %q at a snapshot place: not a set chemOrc sent", s.ID, s.Instance)
			continue
		}
		for _, tag := range a.Tags {
			if tag != core.RemoteSnapshotTag {
				s.Stamp = tag
			}
		}
		// the set's own time, as here: a set sent by a later run than the
		// one that took it is as old as its stamp says
		t, err := time.ParseInLocation(core.FileStampLayout, s.Stamp, time.Local)
		if err != nil {
			core.LogDebug("Passing over the snapshot %q at a snapshot place: its stamp %q is none of chemOrc's", s.ID, s.Stamp)
			continue
		}
		s.Time = t
		re := SnapshotFileRegexp(s.Instance)
		parts := map[string]bool{}
		for _, p := range a.Paths {
			// only a file directly in the snapshot folder, of this set's
			// stamp, once
			clean := path.Clean(p)
			f := path.Base(clean)
			m := re.FindStringSubmatch(f)
			if m == nil || path.Dir(clean) != core.RemoteSnapshotMount || m[2] != s.Stamp {
				core.LogDebug("Passing over %q in the set %s at a snapshot place: not a file of the set", p, s.ID)
				continue
			}
			if slices.Contains(s.Files, f) {
				continue
			}
			s.Files = append(s.Files, f)
			parts[m[3]] = true
			if s.ELNVersion == "" {
				s.ELNVersion = m[1]
			}
			s.Encrypted = s.Encrypted || m[4] != ""
		}
		slices.Sort(s.Files)
		s.Full = parts["sql.gz"] && (parts["data.tar.gz"] || parts["data.data.tar.gz"]) && parts["folder.tar.gz"] && parts["settings.yml"]
		sets = append(sets, s)
	}
	slices.SortFunc(sets, func(a, b RemoteSet) int { return b.Time.Compare(a.Time) })
	return sets
}

// markRemoteSets marks the sets (newest first) the retention r keeps at
// now, by the rules of the snapshots here (markRetention).
func markRemoteSets(sets []RemoteSet, now time.Time, r Retention) {
	asSets := make([]SnapshotInfo, len(sets))
	for i, s := range sets {
		asSets[i] = SnapshotInfo{TimestampStr: s.ID, Time: s.Time, Full: s.Full}
	}
	markRetention(asSets, now, r)
	for i := range sets {
		sets[i].Keep, sets[i].Reason = asSets[i].Keep, asSets[i].Reason
	}
}

// RemoteSnapshots lists the snapshot sets at the remote place of givenName's
// snapshots, newest first, marked by the place's retention. Nothing changes,
// here or there.
func RemoteSnapshots(givenName string) ([]RemoteSet, error) {
	return remoteSnapshots(givenName, ResticRepo.Snapshots)
}

// RemoteSnapshotsShared is RemoteSnapshots, only to show the list
// (sharedSnapshots).
func RemoteSnapshotsShared(givenName string) ([]RemoteSet, error) {
	return remoteSnapshots(givenName, sharedUnbounded)
}

// placeReader reads what is in the repository of a remote place.
type placeReader func(ResticRepo) ([]ResticSnapshotInfo, error)

func sharedUnbounded(r ResticRepo) ([]ResticSnapshotInfo, error) { return r.sharedSnapshots(0) }

func sharedWithin(r ResticRepo) ([]ResticSnapshotInfo, error) { return r.sharedSnapshots(whereTimeout) }

func readWithin(r ResticRepo) ([]ResticSnapshotInfo, error) { return r.snapshotsWithin(whereTimeout) }

func remoteSnapshots(givenName string, read placeReader) ([]RemoteSet, error) {
	repo, err := RemotePlaceRepo(givenName, core.BackupKindSnapshot)
	if err != nil {
		return nil, err
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would list the snapshot sets of %s at %s", givenName, repo.Location.Location)
		return []RemoteSet{}, nil
	}
	list, err := read(repo)
	if err != nil {
		return nil, err
	}
	sets := remoteSetsOf(list)
	markRemoteSets(sets, time.Now(), PlaceRetention(givenName, core.PlaceName(core.BackupKindSnapshot, core.BackupPlaceRemote)))
	name := core.GetInternalName(givenName)
	here, err := SnapshotsIn(core.InstanceBackupDir(name), name)
	if err != nil {
		core.LogDebugErr(err, "Could not list the snapshots of %s here to tell which sets there are here too", givenName)
	}
	markWhere(sets, here)
	return sets, nil
}

// markWhere says of each set there whether it is among the sets here
// (by its stamp).
func markWhere(there []RemoteSet, here []SnapshotInfo) {
	stamps := map[string]bool{}
	for _, s := range here {
		stamps[s.TimestampStr] = true
	}
	for i := range there {
		there[i].Where = core.BackupWhereThere
		if stamps[there[i].Stamp] {
			there[i].Where = core.BackupWhereBoth
		}
	}
}

// whereTimeout bounds the look at a remote place made only for the
// where-marks of a list here (core.BackupWhereTimeout).
var whereTimeout = core.BackupWhereTimeout

// WhereTimeoutError: the remote place did not answer within Seconds, so the
// where-marks were not set.
type WhereTimeoutError struct{ Seconds int }

func (e WhereTimeoutError) Error() string {
	return core.ToSprintf("the remote place did not answer within %d s", e.Seconds)
}

// snapshotsWithin lists the repository like Snapshots, but gives up after d:
// restic is ended after so long too (rounded up to a second). On giving up,
// the docker run is ended and waited for, so that the files it was given
// (the password, a place's key) are gone when this returns; the container
// itself ends by its own bound.
func (r ResticRepo) snapshotsWithin(d time.Duration) ([]ResticSnapshotInfo, error) {
	seconds := boundSeconds(d)
	type answer struct {
		out string
		err error
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan answer, 1)
	core.Go(func() {
		// --no-lock: a read that may be ended leaves no stale lock behind
		out, err := r.runContext(ctx, seconds, []string{"snapshots", "--no-lock", "--json"}, nil)
		done <- answer{out, err}
	})
	select {
	case a := <-done:
		if a.err != nil {
			if endedByTimeout(a.err) {
				return nil, r.gaveUp(d)
			}
			return nil, core.ToError("failed to run restic snapshots: %w", a.err)
		}
		return parseResticSnapshots(a.out)
	case <-time.After(d):
		cancel()
		<-done
		return nil, r.gaveUp(d)
	}
}

// gaveUp logs that the remote place did not answer within d and returns the
// error that says so.
func (r ResticRepo) gaveUp(d time.Duration) error {
	seconds := boundSeconds(d)
	core.LogDecision(r.Label, "remote place read").Str("choice", "gave up").Int("seconds", seconds).
		Msgf("The remote place of %s did not answer within %d s.", r.Label, seconds)
	return WhereTimeoutError{Seconds: seconds}
}

// boundSeconds is a bound in whole seconds, rounded up, at least one.
func boundSeconds(d time.Duration) int { return max(1, int(math.Ceil(d.Seconds()))) }

// endedByTimeout reports whether restic, run under `timeout`, was ended by
// it: timeout's own status, restic's when it is told to stop (resticEnded),
// or that of the signal itself.
func endedByTimeout(err error) bool {
	switch core.ExitCodeOf(err) {
	case core.TimeoutExitCode, resticEnded, core.SIGTERMExitCode:
		return true
	}
	return false
}

// whereNotChecked logs that the where-marks of a list of givenName's kind
// were left empty, and why.
func whereNotChecked(givenName, kind string, err error) {
	core.LogInfo("Decision: where each %s of %s is was not checked: %v", kind, givenName, err)
}

// MarkSnapshotsWhere says of each set here (GetSnapshotsInfo) whether it is
// at the remote place of givenName's snapshots too: both, or, a full set,
// not sent yet; a database-only set stays here. Without a remote place
// every set is here only. The sets kept past the retention because they
// are not yet there are settled with what is there (keepUnsent). When the
// place can't be read, each set's Where is "" and the error is returned. It
// reads the place, nothing more.
func MarkSnapshotsWhere(givenName string, sets []SnapshotInfo) error {
	return markSnapshotsWhere(givenName, sets, readWithin)
}

// MarkSnapshotsWhereShared is MarkSnapshotsWhere, only to show the list
// (sharedSnapshots).
func MarkSnapshotsWhereShared(givenName string, sets []SnapshotInfo) error {
	return markSnapshotsWhere(givenName, sets, sharedWithin)
}

func markSnapshotsWhere(givenName string, sets []SnapshotInfo, read placeReader) error {
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return core.ToError("invalid instance name")
	}
	for i := range sets {
		sets[i].Where = core.BackupWhereHere
	}
	if _, elsewhere := readPlace(name, core.BackupKindSnapshot); !elsewhere || len(sets) == 0 {
		return nil
	}
	there, err := snapshotsAtPlace(givenName, read)
	if err != nil {
		for i := range sets {
			sets[i].Where = ""
		}
		return err
	}
	sent := map[string]bool{}
	for _, s := range there {
		sent[s.Stamp] = true
	}
	for i := range sets {
		switch {
		case sent[sets[i].TimestampStr]:
			sets[i].Where = core.BackupWhereBoth
		case sets[i].Full:
			sets[i].Where = core.BackupWhereUnsent
		}
	}
	keepUnsent(givenName, sets, there, true)
	return nil
}

// ErrPlaceNotReadDryRun: under --dry-run a remote place is not read, so
// what it holds is not known (and is not taken for nothing).
var ErrPlaceNotReadDryRun = errors.New("the remote place is not read under --dry-run")

// snapshotsAtPlace are the sets at the remote place of givenName's
// snapshots, read with read, which has the bound whereTimeout (not under --dry-run:
// ErrPlaceNotReadDryRun). A failure is logged and returned.
func snapshotsAtPlace(givenName string, read placeReader) ([]RemoteSet, error) {
	repo, err := RemotePlaceRepo(givenName, core.BackupKindSnapshot)
	var list []ResticSnapshotInfo
	if err == nil && core.DryRun() {
		err = ErrPlaceNotReadDryRun
	}
	if err == nil {
		list, err = read(repo)
	}
	if err != nil {
		whereNotChecked(givenName, core.BackupKindSnapshot, err)
		return nil, err
	}
	return remoteSetsOf(list), nil
}

// MarkArchivesWhere says of each archive here (ResticSnapshots) whether it
// is at the remote place of givenName's archives too: both, or not copied
// there yet. Without a remote place they are here only; kept only there,
// the list is the remote place's. When the place can't be read, each
// archive's Where is "" and the error is returned.
func MarkArchivesWhere(givenName string, archives []ResticSnapshotInfo) error {
	return markArchivesWhere(givenName, archives, readWithin)
}

// MarkArchivesWhereShared is MarkArchivesWhere, only to show the list
// (sharedSnapshots).
func MarkArchivesWhereShared(givenName string, archives []ResticSnapshotInfo) error {
	return markArchivesWhere(givenName, archives, sharedWithin)
}

func markArchivesWhere(givenName string, archives []ResticSnapshotInfo, read placeReader) error {
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return core.ToError("invalid instance name")
	}
	l, elsewhere := readPlace(name, core.BackupKindArchive)
	if !elsewhere || (l != nil && !l.Local) || len(archives) == 0 {
		return nil
	}
	repo, err := RemotePlaceRepo(givenName, core.BackupKindArchive)
	var there []ResticSnapshotInfo
	if err == nil && core.DryRun() {
		err = ErrPlaceNotReadDryRun
	}
	if err == nil {
		there, err = read(repo)
	}
	if err != nil {
		for i := range archives {
			archives[i].Where = ""
		}
		whereNotChecked(givenName, core.BackupKindArchive, err)
		return err
	}
	copied := map[string]bool{}
	for _, a := range there {
		copied[archiveKey(a)] = true
	}
	for i := range archives {
		archives[i].Where = core.BackupWhereUnsent
		if copied[archiveKey(archives[i])] {
			archives[i].Where = core.BackupWhereBoth
		}
	}
	return nil
}

// RemoteArchives lists the archives at the remote place of givenName's
// archives, newest first, marked by the place's retention.
func RemoteArchives(givenName string) ([]ResticSnapshotInfo, error) {
	return remoteArchives(givenName, ResticRepo.Snapshots)
}

// RemoteArchivesShared is RemoteArchives, only to show the list
// (sharedSnapshots).
func RemoteArchivesShared(givenName string) ([]ResticSnapshotInfo, error) {
	return remoteArchives(givenName, sharedUnbounded)
}

func remoteArchives(givenName string, read placeReader) ([]ResticSnapshotInfo, error) {
	if !KeptLocally(givenName, core.BackupKindArchive) {
		return ResticSnapshots(givenName) // made there
	}
	repo, err := RemotePlaceRepo(givenName, core.BackupKindArchive)
	if err != nil {
		return nil, err
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would list the archives of %s at %s", givenName, repo.Location.Location)
		return []ResticSnapshotInfo{}, nil
	}
	archives, err := read(repo)
	if err != nil {
		return nil, err
	}
	markArchives(archives, time.Now(), PlaceRetention(givenName, core.PlaceName(core.BackupKindArchive, core.BackupPlaceRemote)))
	here := map[string]bool{}
	name := core.GetInternalName(givenName)
	if dir := resticRepoDir(name); core.ExistingFile(filepath.Join(dir, "config")) {
		password, _ := GetResticPassword(givenName, false)
		local := ResticRepo{Label: givenName, Dir: dir, Password: password, ReadOnly: true}
		if list, err := local.Snapshots(); err == nil {
			for _, a := range list {
				here[archiveKey(a)] = true
			}
		} else {
			core.LogDebugErr(err, "Could not list the archives of %s here to tell which archives there are here too", givenName)
		}
	}
	for i := range archives {
		archives[i].Where = core.BackupWhereThere
		if here[archiveKey(archives[i])] {
			archives[i].Where = core.BackupWhereBoth
		}
	}
	return archives, nil
}

// sendPending sends the full snapshot sets here that are not at the remote
// place of givenName's snapshots yet, as one restic snapshot each: the one
// a run just took (stamp), and any an earlier run could not send, as far as
// the place's retention keeps them (pendingSets). Kept only there, each set
// is removed here once it is sent: the backup folder is then where a set
// waits to be sent. A failed send ends the run with an error and leaves the
// set here, for the next run to send. Nothing happens without a remote
// place, and nothing is pruned.
func sendPending(givenName, stamp string) error {
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return core.ToError("invalid instance name")
	}
	if _, elsewhere := readPlace(name, core.BackupKindSnapshot); !elsewhere {
		return nil
	}
	repo, err := RemotePlaceRepo(givenName, core.BackupKindSnapshot)
	if err != nil {
		return core.ToError("snapshot %s of %s was taken here, but not sent to its remote place: %w", stamp, givenName, err)
	}
	where := repo.Location.Location
	dir := core.InstanceBackupDir(name)
	here, err := SnapshotsIn(dir, name)
	if err != nil {
		return err
	}
	list, err := repo.Snapshots()
	if err != nil {
		return core.ToError("snapshot %s of %s was taken here, but %s could not be read to send it there: %w", stamp, givenName, where, err)
	}
	markVerified(givenName, here)
	r := PlaceRetention(givenName, core.PlaceName(core.BackupKindSnapshot, core.BackupPlaceRemote))
	pending := pendingSets(here, remoteSetsOf(list), time.Now(), r)
	var catchUp []string
	for _, s := range pending {
		if s.TimestampStr != stamp {
			catchUp = append(catchUp, s.TimestampStr)
		}
	}
	core.LogDecision(givenName, "remote snapshot").Str("choice", "send").Str("stamp", stamp).Strs("not_yet_sent", catchUp).Str("location", where).Bool("kept_here", repo.Location.Local).
		Msgf("Sending %d snapshot set(s) of %s to %s: the one just taken (%s) and %d an earlier run did not send.", len(pending), givenName, where, stamp, len(catchUp))
	for _, s := range pending {
		if err := sendSet(repo, name, SnapshotSetIn(dir, s)); err != nil {
			return err
		}
		if !repo.Location.Local {
			// no set stays here to tell the age of the newest one
			writeSnapshotStamp(name, s.Time)
			removeSnapshotStamp(dir, name, s.TimestampStr)
			core.LogDecision(givenName, "remote snapshot").Str("choice", "removed here").Str("stamp", s.TimestampStr).Str("reason", "kept only at the remote place").
				Msgf("Snapshot %s of %s is kept only at %s: removed it here.", s.TimestampStr, givenName, where)
		}
	}
	return nil
}

// pendingSets are the full sets of here (newest first) that are not among
// the sets there, and that the retention r of the place keeps among all of
// them: a set the place would prune at once is not sent. Database-only and
// incomplete sets are never sent, nor is one that failed its last verification
// (Verified): there it would look sound, and take the place of a good one.
// Newest first.
func pendingSets(here []SnapshotInfo, there []RemoteSet, now time.Time, r Retention) []SnapshotInfo {
	sent := map[string]bool{}
	all := []SnapshotInfo{}
	for _, s := range there {
		sent[s.Stamp] = true
		all = append(all, SnapshotInfo{TimestampStr: s.Stamp, Time: s.Time, Full: s.Full})
	}
	candidates := map[string]bool{}
	for _, s := range here {
		if s.Full && !sent[s.TimestampStr] && (s.Verified == nil || s.Verified.OK) {
			candidates[s.TimestampStr] = true
			all = append(all, SnapshotInfo{TimestampStr: s.TimestampStr, Time: s.Time, Full: true})
		}
	}
	slices.SortStableFunc(all, func(a, b SnapshotInfo) int { return b.Time.Compare(a.Time) })
	markRetention(all, now, r)
	keep := map[string]bool{}
	for _, s := range all {
		if candidates[s.TimestampStr] && s.Keep {
			keep[s.TimestampStr] = true
		}
	}
	var pending []SnapshotInfo
	for _, s := range here {
		if keep[s.TimestampStr] {
			pending = append(pending, s)
		}
	}
	return pending
}

// sendSet backs up the files of set into the snapshot place repo, as one
// restic snapshot tagged with its stamp.
func sendSet(repo ResticRepo, name string, set SnapshotSet) error {
	args := []string{"backup", "--host", core.ArchiveHostPrefix + name, "--tag", core.RemoteSnapshotTag, "--tag", set.Stamp}
	for _, f := range set.files() {
		if f != "" {
			args = append(args, core.RemoteSnapshotMount+"/"+filepath.Base(f))
		}
	}
	timed := core.TimeStep(repo.Label, "remote snapshot send")
	_, err := repo.Run(args, []string{"-v", resticAbs(set.Dir) + ":" + core.RemoteSnapshotMount + ":ro"})
	timed(err)
	if err != nil {
		return core.ToError("could not send snapshot %s to %s: %w", set.Stamp, repo.Location.Location, err)
	}
	core.LogDecision(repo.Label, "remote snapshot").Str("choice", "sent").Str("stamp", set.Stamp).Str("location", repo.Location.Location).
		Msgf("Sent snapshot %s of %s to %s.", set.Stamp, repo.Label, repo.Location.Location)
	return nil
}

// makeArchive is ResticBackup; a seam for tests.
var makeArchive = ResticBackup

// InstanceArchive makes an archive of givenName where its archives are
// made: in the archive folder, or directly at their remote place when they
// are kept only there (ResticBackup). Kept here and there, the archives
// here that are not at the remote place yet are then copied there
// (copyPendingArchives): the new one, and any an earlier run could not
// copy. Nothing is pruned.
func InstanceArchive(givenName string) error {
	// made only there: an air-gapped installation can't reach it, and
	// finds that out before the dump, not after it
	if l, elsewhere := readPlace(core.InternalNameOrEmpty(givenName), core.BackupKindArchive); elsewhere && (l == nil || !l.Local) && core.Airgapped() {
		where := "their remote place"
		if l != nil {
			where = l.Location
		}
		core.LogDecision(givenName, "archive").Str("choice", "refuse").Str("reason", "air-gapped, kept only at the remote place").
			Msgf("No archive of %s: this installation is air-gapped, and its archives are kept only at %s.", givenName, where)
		return core.ToError("this installation is air-gapped, and the archives of %s are elsewhere (%s)", givenName, where)
	}
	if err := makeArchive(givenName); err != nil {
		return err
	}
	name := core.InternalNameOrEmpty(givenName)
	if l, _ := readPlace(name, core.BackupKindArchive); l == nil || !l.Local {
		return nil
	}
	if _, err := copyPendingArchives(givenName); err != nil {
		return core.ToError("the archive of %s was made here, but not copied to its remote place: %w", givenName, err)
	}
	return nil
}

// copyPendingArchives copies the archives here that are not at the remote
// place of givenName's archives yet, and that the place's retention keeps
// among all of them, there with `restic copy` (no second database dump).
// An archive counts as there when one there has its time and host. It
// returns how many it copied.
func copyPendingArchives(givenName string) (copied int, err error) {
	done := core.ActionStart("remote archive", givenName)
	defer func() { done(err, recover()) }()
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return 0, core.ToError("invalid instance name")
	}
	remote, err := RemotePlaceRepo(givenName, core.BackupKindArchive)
	if err != nil {
		return 0, err
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would copy the archives of %s that are not at %s yet there", givenName, remote.Location.Location)
		return 0, nil
	}
	localDir := resticRepoDir(name)
	local, err := InstanceResticRepo(givenName)
	if err != nil {
		return 0, err
	}
	here, err := local.Snapshots()
	if err != nil {
		return 0, err
	}
	there, err := remote.Snapshots()
	if err != nil {
		return 0, err
	}
	ids := pendingArchives(here, there, time.Now(), PlaceRetention(givenName, core.PlaceName(core.BackupKindArchive, core.BackupPlaceRemote)))
	if len(ids) == 0 {
		core.LogDecision(givenName, "remote archive").Str("choice", "nothing").Int("here", len(here)).Int("there", len(there)).
			Msgf("%s holds every archive of %s that it should; nothing to copy.", remote.Location.Location, givenName)
		return 0, nil
	}
	args := append([]string{"copy", "--from-repo", core.RemoteFromRepoMount, "--from-password-file", core.ResticPasswordMount}, ids...)
	timed := core.TimeStep(givenName, "remote archive copy")
	_, err = remote.Run(args, []string{"-v", resticAbs(localDir) + ":" + core.RemoteFromRepoMount})
	timed(err)
	// restic, as root, left its lock files here
	core.ClaimFolderContents(localDir)
	if err != nil {
		return 0, core.ToError("could not copy the archives of %s to %s: %w", givenName, remote.Location.Location, err)
	}
	core.LogDecision(givenName, "remote archive").Str("choice", "copied").Strs("ids", ids).Str("location", remote.Location.Location).
		Msgf("Copied %d archive(s) of %s to %s.", len(ids), givenName, remote.Location.Location)
	return len(ids), nil
}

// archiveKey is what makes an archive here and its copy there the same:
// restic copy keeps the time and the host.
func archiveKey(a ResticSnapshotInfo) string {
	return a.Hostname + "@" + a.Time.UTC().Format(time.RFC3339Nano)
}

// pendingArchives are the IDs of the archives here that are not there, and
// that the retention r of the place keeps among all of them (an archive the
// place would prune at once, or one it pruned before, is not copied again).
func pendingArchives(here, there []ResticSnapshotInfo, now time.Time, r Retention) []string {
	present := map[string]bool{}
	all := slices.Clone(there)
	for _, a := range there {
		present[archiveKey(a)] = true
	}
	candidates := map[string]bool{}
	for _, a := range here {
		if !present[archiveKey(a)] {
			candidates[a.ID] = true
			all = append(all, a)
		}
	}
	slices.SortStableFunc(all, func(a, b ResticSnapshotInfo) int { return b.Time.Compare(a.Time) })
	markArchives(all, now, r)
	var ids []string
	for _, a := range all {
		if candidates[a.ID] && a.Keep {
			ids = append(ids, a.ID)
		}
	}
	return ids
}

// PruneRemote forgets the snapshot sets or archives (kind) at the remote
// place of givenName that are past the place's retention (`restic forget
// <ids> --prune`); the newest is always kept. Nothing is asked of restic
// when nothing is past it.
func PruneRemote(givenName, kind string) (err error) {
	if err := validKind(kind); err != nil {
		return err
	}
	if kind == core.BackupKindArchive && !KeptLocally(givenName, kind) {
		_, err := pruneArchiveRepo(givenName, false) // the archives are made there
		return err
	}
	done := core.ActionStart("remote "+kind+" prune", givenName)
	defer func() { done(err, recover()) }()
	repo, err := RemotePlaceRepo(givenName, kind)
	if err != nil {
		return err
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would prune the %ss of %s at %s past their retention", kind, givenName, repo.Location.Location)
		return nil
	}
	var ids []string
	total := 0
	if kind == core.BackupKindSnapshot {
		sets, err := RemoteSnapshots(givenName)
		if err != nil {
			return err
		}
		total = len(sets)
		for _, s := range sets {
			if !s.Keep {
				ids = append(ids, s.ID)
			}
		}
	} else {
		archives, err := RemoteArchives(givenName)
		if err != nil {
			return err
		}
		total = len(archives)
		for _, a := range archives {
			if !a.Keep {
				ids = append(ids, a.ID)
			}
		}
	}
	place := core.PlaceName(kind, core.BackupPlaceRemote)
	r := PlaceRetention(givenName, place)
	if len(ids) == 0 {
		core.LogDecision(givenName, "remote prune").Str("choice", "nothing").Str("place", place).Int("count", total).
			Msgf("All %d %s(s) of %s at %s are within the retention (%d days, %d weekly, %d monthly); nothing to forget.", total, kind, givenName, repo.Location.Location, r.KeepDays, r.KeepWeekly, r.KeepMonthly)
		return nil
	}
	core.LogDecision(givenName, "remote prune").Str("choice", "forget").Str("place", place).Strs("ids", ids).Int("kept", total-len(ids)).
		Msgf("Pruning the %ss of %s at %s: forgetting %d of %d, by the retention (%d days, %d weekly, %d monthly).", kind, givenName, repo.Location.Location, len(ids), total, r.KeepDays, r.KeepWeekly, r.KeepMonthly)
	_, err = repo.Run(append(append([]string{"forget"}, ids...), "--prune"), nil)
	return err
}

// PickRemoteSet is the set target names: its whole stamp or ID, or the
// unique start of either; "" is the newest full set.
func PickRemoteSet(sets []RemoteSet, target string) (RemoteSet, error) {
	if target == "" {
		for _, s := range sets {
			if s.Full {
				return s, nil
			}
		}
		return RemoteSet{}, markedError{core.ToError("there is no full snapshot set at the remote place").Error(), ErrNoSuchSet}
	}
	var found []RemoteSet
	for _, s := range sets {
		if s.Stamp == target || s.ID == target {
			found = []RemoteSet{s}
			break
		}
		if strings.HasPrefix(s.Stamp, target) || strings.HasPrefix(s.ID, target) {
			found = append(found, s)
		}
	}
	switch {
	case len(found) == 0:
		return RemoteSet{}, markedError{core.ToError("%q is no snapshot set at the remote place (see `instance backup list --%s`)", target, core.RemoteFlag).Error(), ErrNoSuchSet}
	case len(found) > 1:
		return RemoteSet{}, markedError{core.ToError("%q matches more than one snapshot set at the remote place; give more of it", target).Error(), ErrSetAmbiguous}
	case !found[0].Full:
		return RemoteSet{}, markedError{core.ToError("snapshot set %s at the remote place is not complete and can't be restored", found[0].Stamp).Error(), ErrSetIncomplete}
	}
	return found[0], nil
}

// FetchRemoteSnapshot brings the snapshot set target ("" the newest full
// one) from the remote place of givenName's snapshots into its backup
// folder, its files named for the instance as it is now, so that it is
// restored as any other set. A set that is here already is not fetched
// again. It returns the set's stamp.
func FetchRemoteSnapshot(givenName, target string) (stamp string, err error) {
	done := core.ActionStart("remote snapshot fetch", givenName)
	defer func() { done(err, recover()) }()
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return "", core.ToError("invalid instance name")
	}
	repo, err := RemotePlaceRepo(givenName, core.BackupKindSnapshot)
	if err != nil {
		return "", err
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would fetch snapshot set %s of %s from %s", map[bool]string{true: "(the newest)", false: target}[target == ""], givenName, repo.Location.Location)
		return "", nil
	}
	sets, err := RemoteSnapshots(givenName)
	if err != nil {
		return "", err
	}
	set, err := PickRemoteSet(sets, target)
	if err != nil {
		return "", err
	}
	dir := core.InstanceBackupDir(name)
	here, err := SnapshotsIn(dir, name)
	if err != nil {
		return "", err
	}
	for _, s := range here {
		if s.TimestampStr != set.Stamp {
			continue
		}
		if !s.Full {
			return "", core.ToError("snapshot %s is on this computer, but not complete: remove its files from %s, then fetch it again", set.Stamp, dir)
		}
		core.LogDecision(givenName, "remote snapshot fetch").Str("choice", "here already").Str("stamp", set.Stamp).
			Msgf("Snapshot %s of %s is on this computer already; it is not fetched again.", set.Stamp, givenName)
		return set.Stamp, nil
	}
	if err := fetchSet(repo, set, dir, name); err != nil {
		return "", err
	}
	return set.Stamp, nil
}

// fetchSet restores the set from repo into a staging folder beside the
// instance folders and moves its files into dir, named for the internal name
// name; a failure leaves none of them there.
func fetchSet(repo ResticRepo, set RemoteSet, dir, name string) (err error) {
	instances, err := filepath.Abs(core.WorkPath(core.InstancesWord))
	if err != nil {
		return err
	}
	stageName := "." + name + ".remote-stage"
	stage := filepath.Join(instances, stageName)
	clean := func() {
		if err := core.CallVirtualizer(core.HelperRun("-v", instances+":/w", core.ImageBusybox, "rm", "-rf", "/w/"+stageName)); err != nil {
			core.LogWarn(err, "Could not remove the staging folder %s; remove it by hand (it may need root)", stage)
		}
	}
	if resticIsDir(stage) {
		clean()
	}
	if err := os.MkdirAll(stage, 0700); err != nil {
		return core.ToError("failed to create the staging folder %s: %w", stage, err)
	}
	defer clean()
	timed := core.TimeStep(repo.Label, "remote snapshot fetch")
	_, err = repo.Run([]string{"restore", set.ID, "--target", "/restore", "--verify"}, []string{"-v", stage + ":/restore"})
	timed(err)
	if err != nil {
		return core.ToError("could not fetch snapshot %s from %s: %w", set.Stamp, repo.Location.Location, err)
	}
	staged := filepath.Join(stage, strings.TrimPrefix(core.RemoteSnapshotMount, "/"))
	// the set's folder must be a folder: a link restored in its place would
	// have what it names handed over and moved
	if err = realStagedFolder(staged); err != nil {
		core.LogDecision(repo.Label, "remote snapshot fetch").Str("choice", "refused").Str("stamp", set.Stamp).Str("reason", err.Error()).
			Msgf("Snapshot %s fetched from %s is not taken: %v.", set.Stamp, repo.Location.Location, err)
		return core.ToError("could not take snapshot %s fetched from %s: %w", set.Stamp, repo.Location.Location, err)
	}
	// restic restored the folder as it was where the set was sent from:
	// another machine's user may own it, private to them
	if owned, errOwned := core.OwnedByCurrentUser(staged); (errOwned != nil && !os.IsNotExist(errOwned)) || (errOwned == nil && !owned) || !openToOwner(staged) {
		if err = claimStage(instances, stageName); err != nil {
			return core.ToError("could not read snapshot %s fetched from %s: %w", set.Stamp, repo.Location.Location, err)
		}
	}
	if err = realStagedFolder(staged); err != nil { // as handed over
		return core.ToError("could not take snapshot %s fetched from %s: %w", set.Stamp, repo.Location.Location, err)
	}
	claimFiles(staged, set.Files)
	if err := ensurePrivateFolder(dir); err != nil {
		return err
	}
	var moved []string
	defer func() {
		if err != nil {
			for _, f := range moved {
				_ = os.Remove(f)
			}
		}
	}()
	manifest := ""
	for _, f := range set.Files {
		dest := f
		if set.Instance != name && strings.HasPrefix(f, set.Instance+"-") {
			dest = name + strings.TrimPrefix(f, set.Instance)
		}
		if err = moveIntoSnapshot(filepath.Join(staged, f), filepath.Join(dir, dest)); err != nil {
			return core.ToError("could not put %s of snapshot %s into %s: %w", f, set.Stamp, dir, err)
		}
		moved = append(moved, filepath.Join(dir, dest))
		if strings.HasSuffix(dest, core.BackupManifestSuffix) {
			manifest = filepath.Join(dir, dest)
		}
	}
	if manifest != "" {
		if err = SetManifestInstance(manifest, name); err != nil {
			return err
		}
	}
	core.LogDecision(repo.Label, "remote snapshot fetch").Str("choice", "fetched").Str("stamp", set.Stamp).Str("from", set.Instance).Str("location", repo.Location.Location).
		Msgf("Fetched snapshot %s of %s from %s into %s.", set.Stamp, repo.Label, repo.Location.Location, dir)
	return nil
}

// realStagedFolder says why staged, the snapshot folder restored into the
// staging folder, is not a folder of its own (a link, a file, missing).
func realStagedFolder(staged string) error {
	info, err := os.Lstat(staged)
	if err != nil {
		return core.ToError("its folder is missing: %w", err)
	}
	if !info.IsDir() {
		return core.ToError("%s is not a folder (%s)", filepath.Base(staged), info.Mode().Type())
	}
	return nil
}

// openToOwner reports whether its owner may list and change the folder dir.
func openToOwner(dir string) bool {
	info, err := os.Lstat(dir)
	return err == nil && (os.Getuid() < 0 || info.Mode().Perm()&0700 == 0700)
}

// claimStage hands the staging folder stageName in instances, and what is
// in it, to the current user, its folders opened to them (busybox, as
// root; links are neither followed nor changed).
func claimStage(instances, stageName string) error {
	if core.DryRun() || os.Getuid() < 0 {
		return nil
	}
	owner := core.ToSprintf("%d:%d", os.Getuid(), os.Getgid())
	script := core.ToSprintf("chown -R -h %s -- %s && find %s -type d -exec chmod u+rwx -- {} +", owner, core.ShellQuoteArg("/w/"+stageName), core.ShellQuoteArg("/w/"+stageName))
	if err := core.CallVirtualizer(core.HelperRun("-v", instances+":/w", core.ImageBusybox, "sh", "-c", script)); err != nil {
		return err
	}
	core.LogDecision("", "folder owner").Str("folder", filepath.Join(instances, stageName)).Str("choice", "current user").
		Msgf("Handed the fetched snapshot in %s to the current user: it was another user's where it was sent from.", filepath.Join(instances, stageName))
	return nil
}

// RemoteArchiveToSnapshotSet turns an archive at the remote place of
// givenName's archives into a full snapshot set in its backup folder (see
// ArchiveToSnapshotSet). It returns the set's stamp.
func RemoteArchiveToSnapshotSet(givenName, archiveID string) (stamp string, err error) {
	if !KeptLocally(givenName, core.BackupKindArchive) {
		return ArchiveToSnapshotSet(givenName, archiveID) // made there
	}
	done := core.ActionStart("remote archive to snapshot", givenName)
	defer func() { done(err, recover()) }()
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return "", core.ToError("invalid instance name")
	}
	repo, err := RemotePlaceRepo(givenName, core.BackupKindArchive)
	if err != nil {
		return "", err
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would restore archive %s of %s from %s and make a snapshot set of it", archiveID, givenName, repo.Location.Location)
		return "", nil
	}
	stamp, err = ArchiveToSet(repo, archiveID, ArchiveSetTarget{Dir: core.InstanceBackupDir(name), Internal: name, Version: core.GetELNVersion(givenName)})
	if err != nil {
		return stamp, err
	}
	if enc := EncryptionOf(givenName); enc.Enabled {
		if err := encryptStoredSet(givenName, stamp, enc); err != nil {
			return "", err
		}
	}
	return stamp, nil
}

// RemoteSetsAt lists the snapshot sets at a snapshot place, newest first,
// by the internal name of the instance that sent them: what a recovery
// starts with on a machine that knows nothing of them but the place, what
// lets restic in, and the password. Nothing changes there.
func RemoteSetsAt(l RemotePlace, password string) (repo ResticRepo, byInstance map[string][]RemoteSet, err error) {
	if err := l.Validate(); err != nil {
		return repo, nil, err
	}
	if password == "" {
		return repo, nil, core.ToError("the snapshots at %s can't be opened without their password", l.Location)
	}
	repo = ResticRepo{Label: l.Location, Password: password, Location: &l, ReadOnly: true}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would list the snapshot sets at %s", l.Location)
		return repo, nil, nil
	}
	out, err := openLocation(repo)
	switch core.ExitCodeOf(err) {
	case resticNoRepository:
		return repo, nil, core.ToError("there are no snapshots at %s", l.Location)
	case resticWrongPassword:
		return repo, nil, archivePasswordError{core.ToSprintf("the password does not open the snapshots at %s", l.Location)}
	}
	if err != nil {
		return repo, nil, locationError(l, out, err)
	}
	list, err := parseResticSnapshots(out)
	if err != nil {
		return repo, nil, err
	}
	byInstance = map[string][]RemoteSet{}
	for _, s := range remoteSetsOf(list) {
		byInstance[s.Instance] = append(byInstance[s.Instance], s)
	}
	return repo, byInstance, nil
}

// FetchSetInto brings the set from the snapshot place repo into dir, its
// files named for the internal name (a recovery's staging folder).
func FetchSetInto(repo ResticRepo, set RemoteSet, dir, internal string) error {
	return fetchSet(repo, set, dir, internal)
}
