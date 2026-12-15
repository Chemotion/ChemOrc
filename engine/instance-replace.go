package engine

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/Chemotion/chemOrc/engine/proxy"
	"github.com/rs/zerolog"
)

// Restore by replacement: there is no in-place restore. The old
// instance is turned off and kept, retired; a new one, with a fresh suffix,
// is made from a full snapshot and takes over its address and port. Every
// step is a decision line, and a failure undoes all of them.

// ReplaceOptions are the user's choices for a restore by replacement.
type ReplaceOptions struct {
	// Stamp of the full snapshot to restore; "" for the newest.
	Stamp string `json:"stamp"`
	// TakeName: the new instance takes the old one's given name (consent).
	TakeName bool `json:"takeName"`
	// NewName is the new instance's given name when it doesn't take the old one.
	NewName string `json:"newName"`
	// MoveBackups: backup/ and archive/ (with the archive password) go to
	// the new instance, one continuous history.
	MoveBackups bool `json:"moveBackups"`
	// MoveSchedules: the old instance's backup schedule goes to the new one;
	// the retired instance never keeps one.
	MoveSchedules bool `json:"moveSchedules"`
	// RemoveRetired: the retired instance is removed after the new one runs.
	RemoveRetired bool `json:"removeRetired"`
}

// PortedName is one name that changed: an old one and the new one.
type PortedName struct {
	Old string `json:"old"`
	New string `json:"new"`
}

// ReplaceResult says what a restore by replacement did.
type ReplaceResult struct {
	Stamp          string       `json:"stamp"`
	OldName        string       `json:"oldName"`
	NewName        string       `json:"newName"`
	RetiredName    string       `json:"retiredName"`
	RetiredRemoved bool         `json:"retiredRemoved"`
	BackupsMoved   bool         `json:"backupsMoved"`
	SchedulesMoved bool         `json:"schedulesMoved"`
	Internal       PortedName   `json:"internal"`
	Containers     []PortedName `json:"containers"`
	Volumes        []PortedName `json:"volumes"`
}

// Seams of the restore by replacement; tests replace them. Start and stop
// turn a fatal log line into an error.
var (
	replaceStart        = func(givenName string) error { return catchFatal(func() { InstanceStart(givenName) }) }
	replaceStop         = func(givenName string) error { return catchFatal(func() { InstanceStop(givenName) }) }
	replaceRefreshProxy = proxy.RefreshProxy
	replaceNow          = time.Now
)

// catchFatal runs f and returns the error of a LogFatal in it.
func catchFatal(f func()) (err error) {
	defer func() {
		if r := recover(); r != nil {
			if err = core.FatalToError(r); err == nil {
				panic(r)
			}
		}
	}()
	f()
	return nil
}

// undoStack records how to undo the steps done so far, newest last.
type undoStack struct {
	givenName string
	steps     []undoStep
}

type undoStep struct {
	what string
	do   func() error
}

func (u *undoStack) push(what string, do func() error) {
	u.steps = append(u.steps, undoStep{what, do})
}

// run undoes every step, newest first, whatever fails: each is a decision
// line; the failures are returned together.
func (u *undoStack) run() error {
	var errs []error
	for i := len(u.steps) - 1; i >= 0; i-- {
		s := u.steps[i]
		if err := s.do(); err != nil {
			core.LogDecision(u.givenName, "undo").Str("step", s.what).Str("choice", "failed").Err(err).Msgf("Could not undo: %s", s.what)
			errs = append(errs, core.ToError("%s: %w", s.what, err))
			continue
		}
		core.LogDecision(u.givenName, "undo").Str("step", s.what).Str("choice", "undone").Msgf("Undone: %s", s.what)
	}
	return errors.Join(errs...)
}

// RetiredName is the given name an instance gets when it is retired on day:
// retired-<name>-<date>, numbered when taken.
func RetiredName(givenName string, day time.Time) string {
	base := core.RetiredPrefix + givenName + "-" + day.Format(core.RetiredNameLayout)
	name := base
	all := core.AllInstances()
	for n := 2; core.ElementInSlice(name, &all) != -1; n++ {
		name = core.ToSprintf("%s-%d", base, n)
	}
	return name
}

// ChooseFullSnapshot is the full snapshot of givenName with stamp, or the
// newest one for "". A set that isn't full is refused with the reason.
func ChooseFullSnapshot(givenName, stamp string) (backup.SnapshotInfo, error) {
	all, err := backup.GetSnapshotsInfo(givenName)
	if err != nil {
		return backup.SnapshotInfo{}, err
	}
	for _, s := range all {
		if stamp == "" && s.Full {
			return s, nil
		}
		if stamp != "" && s.TimestampStr == stamp {
			if !s.Full {
				return backup.SnapshotInfo{}, core.ToError("%s", backup.NotRestorableReason(s))
			}
			return s, nil
		}
	}
	if stamp != "" {
		return backup.SnapshotInfo{}, core.ToError("%s has no snapshot %s (see `instance backup list`)", givenName, stamp)
	}
	return backup.SnapshotInfo{}, core.ToError("%s has no full snapshot to restore (take one with `instance backup snapshot`)", givenName)
}

// renameInstanceSection gives the section of chem_orc.yml of from the name
// to, in memory; the caller writes the configuration.
func renameInstanceSection(from, to string) error {
	section := core.Conf.GetStringMap(core.JoinKey(core.InstancesWord, from))
	if err := core.Conf.Replace(core.JoinKey(core.InstancesWord, from), nil); err != nil {
		return err
	}
	return core.Conf.Replace(core.JoinKey(core.InstancesWord, to), section)
}

// moveInstanceKey moves key of the section of from to that of to, in
// memory; nothing when from has none.
func moveInstanceKey(from, to, key string) {
	value := core.Conf.Get(core.JoinKey(core.InstancesWord, from, key))
	if value == nil {
		return
	}
	core.Conf.Set(core.JoinKey(core.InstancesWord, to, key), value)
	_ = core.Conf.Replace(core.JoinKey(core.InstancesWord, from, key), nil) // a map of maps: can't fail
}

// selectedInstance is the instance chem_orc.yml names as selected.
func selectedInstance() string {
	return core.Conf.GetString(core.JoinKey(core.StateWord, core.SelectorWord))
}

// moveBackupFolders moves the backups of the instance oldInternal to
// newInternal: each file of backup/ (a set's files renamed to the new
// internal name, so the new instance lists them) and archive/ whole. It
// returns how to move them back.
func moveBackupFolders(oldInternal, newInternal string) (back func() error, err error) {
	var moved [][2]string // from, to
	back = func() error {
		var errs []error
		for i := len(moved) - 1; i >= 0; i-- {
			if err := os.Rename(moved[i][1], moved[i][0]); err != nil {
				errs = append(errs, err)
				continue
			}
			if strings.HasSuffix(moved[i][0], core.BackupManifestSuffix) {
				if err := backup.SetManifestInstance(moved[i][0], oldInternal); err != nil {
					errs = append(errs, err)
				}
			}
		}
		return errors.Join(errs...)
	}
	move := func(from, to string) error {
		if _, err := os.Lstat(to); err == nil {
			return core.ToError("%s already exists", to)
		}
		if err := os.Rename(from, to); err != nil {
			return err
		}
		moved = append(moved, [2]string{from, to})
		return nil
	}
	oldBackup, newBackup := core.InstanceBackupDir(oldInternal), core.InstanceBackupDir(newInternal)
	if err := os.MkdirAll(newBackup, 0755); err != nil {
		return back, err
	}
	entries, err := os.ReadDir(oldBackup)
	if err != nil && !os.IsNotExist(err) {
		return back, err
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, oldInternal+"-") {
			name = newInternal + strings.TrimPrefix(name, oldInternal)
		}
		if err := move(filepath.Join(oldBackup, e.Name()), filepath.Join(newBackup, name)); err != nil {
			return back, err
		}
		// an encrypted set's manifest names its instance: the new one now
		if name != e.Name() && strings.HasSuffix(name, core.BackupManifestSuffix) {
			if err := backup.SetManifestInstance(filepath.Join(newBackup, name), newInternal); err != nil {
				return back, err
			}
		}
	}
	oldArchive, newArchive := core.InstanceArchiveDir(oldInternal), core.InstanceArchiveDir(newInternal)
	if core.ExistingDir(oldArchive) {
		_ = os.Remove(newArchive) // an empty one only
		if err := move(oldArchive, newArchive); err != nil {
			return back, err
		}
	}
	return back, nil
}

// portingNames are the names of the containers and volumes of the instance
// whose internal name is internal: by service and by volume key.
func portingNames(internal string) (containers, volumes map[string]string) {
	containers, volumes = map[string]string{}, map[string]string{}
	dir := core.WorkDir.Join(core.InstancesWord, internal)
	if c, err := core.ReadYAML(dir.Join(core.ComposeFilename).String()); err == nil {
		for svc := range c.GetStringMap("services") {
			containers[svc] = internal + "-" + svc + "-1"
		}
	}
	if o, err := core.ReadYAML(dir.Join(core.OrcComposeFilename).String()); err == nil {
		for key := range o.GetStringMap("volumes") {
			if n := o.GetString(core.JoinKey("volumes", key, "name")); n != "" {
				volumes[key] = n
			}
		}
	}
	return containers, volumes
}

// ported pairs the old and new names of the same keys, sorted.
func ported(old, new map[string]string) []PortedName {
	keys := make([]string, 0, len(new))
	for k := range new {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var list []PortedName
	for _, k := range keys {
		list = append(list, PortedName{Old: old[k], New: new[k]})
	}
	return list
}

// PortingSummary is the porting summary of a restore, one line each.
func PortingSummary(r ReplaceResult) []string {
	lines := []string{core.ToSprintf("internal name: %s -> %s", r.Internal.Old, r.Internal.New)}
	for _, c := range r.Containers {
		lines = append(lines, core.ToSprintf("container: %s -> %s", c.Old, c.New))
	}
	for _, v := range r.Volumes {
		lines = append(lines, core.ToSprintf("volume: %s -> %s", v.Old, v.New))
	}
	return lines
}

// InstanceReplace restores givenName from one of its full snapshots by
// replacement (opts holds the user's choices):
//
//  1. choose the snapshot; check the free space (old and new data coexist);
//  2. turn the old instance off (it gives up its port, address, proxy route);
//  3. the new instance gets a fresh suffix and, with consent, the old given
//     name (else opts.NewName);
//  4. the old one becomes retired-<name>-<date>, marked retired; its folder,
//     project and volumes keep their names, nothing of it is changed;
//  5. with consent, backup/ and archive/ (with the password) move to the new
//     instance (after it is built);
//  6. the old schedules go; with consent, they move to the new instance;
//  7. the new instance is built from the snapshot (folder, database, data,
//     settings) with the old address and port, the proxy refreshed, started
//     and checked;
//  8. with opts.RemoveRetired, the retired instance is removed;
//  9. the porting summary (internal, container and volume names) is logged.
//
// Any failure up to 7 undoes everything, newest first: the new instance
// goes, backups and schedules move back, the old one gets its name back and
// runs again if it ran. A failure in 8 is only a warning.
func InstanceReplace(givenName string, opts ReplaceOptions) (res ReplaceResult, err error) {
	done := core.ActionStart("instance restore", givenName)
	defer func() { done(err, recover()) }()
	defer core.HoldInterrupt("restore of " + givenName)(&err)
	inst, err := core.GetInstance(givenName)
	if err != nil || inst.Name == "" {
		return res, core.ToError("there is no instance %s", givenName)
	}
	if inst.Retired != nil {
		return res, core.ToError("%s is retired (replaced by %s): restore %s instead", givenName, inst.Retired.ReplacedBy, inst.Retired.ReplacedBy)
	}
	oldInternal := inst.Name
	decide := func(decision string) *zerolog.Event { return core.LogDecision(givenName, decision) }

	// 1. the snapshot, and the space
	chosen, err := ChooseFullSnapshot(givenName, opts.Stamp)
	if err != nil {
		return res, err
	}
	reason := "the newest full snapshot"
	if opts.Stamp != "" {
		reason = "asked for"
	}
	decide("snapshot").Str("choice", chosen.TimestampStr).Str("reason", reason).
		Msgf("Restoring %s from snapshot %s (taken %s, ELN %s).", givenName, chosen.TimestampStr, chosen.Time.Format("2006-01-02 15:04:05"), chosen.ELNVersion)
	set := backup.SnapshotSetOf(givenName, chosen)
	// an encrypted set needs its key: missing or wrong, nothing is changed
	if err := backup.RequireKeys(set.DB, set.Data, set.Folder, set.Settings, set.Secrets, set.Compose); err != nil {
		return res, err
	}
	// and every encrypted file is read to its end (it only reads), so a
	// damaged set is refused before the old instance is stopped
	if err := backup.VerifyEncryptedFiles(set.DB, set.Data, set.Folder, set.Settings, set.Secrets, set.Compose); err != nil {
		return res, err
	}
	if chosen.Encrypted {
		decide("snapshot key").Str("choice", chosen.KeyID).Msgf("Snapshot %s is encrypted with the key %s, which is here.", chosen.TimestampStr, chosen.KeyID)
	}
	var need uint64
	for _, f := range []string{set.DB, set.Data, set.Folder} {
		if info, errStat := os.Stat(f); errStat == nil {
			need += uint64(info.Size())
		}
	}
	need *= 3 // compressed: the new database and data take more
	if free, errFree := core.FreeSpace(core.WorkDir.String()); errFree == nil {
		if free < need {
			return res, core.ToError("not enough free space for the new instance beside the old one: %s free, about %s needed", core.HumanBytes(free), core.HumanBytes(need))
		}
		decide("free space").Str("choice", "enough").Uint64("free", free).Uint64("need", need).
			Msgf("%s free, about %s needed.", core.HumanBytes(free), core.HumanBytes(need))
	} else {
		core.LogWarn(errFree, "Could not tell the free space; going on")
	}

	// 3. the names
	newGiven := givenName
	if !opts.TakeName {
		newGiven = opts.NewName
		all := core.AllInstances()
		if newGiven == "" || newGiven == givenName || core.ElementInSlice(newGiven, &all) != -1 {
			return res, core.ToError("the new instance needs a name of its own; %q is taken or empty", newGiven)
		}
		if err := core.RefuseReservedName(newGiven, "instance restore"); err != nil {
			return res, err
		}
	}
	newInternal := core.ToSprintf("%s-%s", newGiven, core.GetNewUniqueID())
	retiredName := RetiredName(givenName, replaceNow())
	res = ReplaceResult{Stamp: chosen.TimestampStr, OldName: givenName, NewName: newGiven, RetiredName: retiredName, Internal: PortedName{Old: oldInternal, New: newInternal}}
	decide("name").Str("choice", newGiven).Bool("taken over", opts.TakeName).Str("internal", newInternal).Str("retired", retiredName).
		Msgf("The new instance is %s (%s); the old one becomes %s.", newGiven, newInternal, retiredName)

	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would turn %s off, rename it %s, build %s (%s) from snapshot %s at %s, move backups: %v, schedules: %v",
			givenName, retiredName, newGiven, newInternal, chosen.TimestampStr, inst.AccessAddress, opts.MoveBackups, opts.MoveSchedules)
		return res, nil
	}

	undo := &undoStack{givenName: givenName}
	defer func() {
		if err == nil {
			return
		}
		core.LogWarn(err, "The restore of %s failed; undoing it", givenName)
		if errUndo := undo.run(); errUndo != nil {
			err = core.ToError("%w; undoing it failed too, see the log: %w", err, errUndo)
			return
		}
		err = core.ToError("%w; everything was put back: %s has its name, backups and schedules again", err, givenName)
	}()

	// 2. the old instance off
	wasRunning := core.InstanceStatus(givenName) == core.StatusUp
	if wasRunning {
		// before the stop: a stop that fails halfway leaves services off
		undo.push("start "+givenName+" again", func() error { return replaceStart(givenName) })
		if err := replaceStop(givenName); err != nil {
			return res, core.ToError("could not turn %s off: %w", givenName, err)
		}
	}
	decide("turn off").Str("choice", map[bool]string{true: "stopped", false: "was not running"}[wasRunning]).
		Msgf("%s is off; it gives up its port and address.", givenName)
	undo.push("refresh the proxy", func() error { replaceRefreshProxy(); return nil })

	if err := core.Interrupted(); err != nil {
		return res, err
	}

	// 4. retire the old one
	selected, current := selectedInstance(), core.CurrentInstance
	if err := renameInstanceSection(givenName, retiredName); err != nil {
		return res, core.ToError("could not rename %s: %w", givenName, err)
	}
	core.SetRetired(retiredName, &core.Retired{Since: replaceNow().Format(core.RetiredDayLayout), ReplacedBy: newGiven})
	if selected == givenName && newGiven != givenName {
		core.Conf.Set(core.JoinKey(core.StateWord, core.SelectorWord), newGiven)
	}
	if current == givenName && newGiven != givenName {
		core.SetCurrentInstance(newGiven)
	}
	undo.push("give "+givenName+" its name back", func() error {
		forgetInstance(newGiven) // a failed create forgets it too
		core.SetRetired(retiredName, nil)
		if err := renameInstanceSection(retiredName, givenName); err != nil {
			return err
		}
		core.Conf.Set(core.JoinKey(core.StateWord, core.SelectorWord), selected)
		core.SetCurrentInstance(current)
		return core.WriteConfig(false)
	})
	if err := core.WriteConfig(false); err != nil {
		return res, err
	}
	decide("retire").Str("choice", retiredName).Msgf("%s is now %s, retired; its folder, project and volumes keep their names.", givenName, retiredName)

	// 6. the schedules: the retired instance keeps none
	oldSched, errSched := backup.ScheduleOfInternal(oldInternal, backup.RecordedSchedule(retiredName))
	if errSched != nil {
		return res, core.ToError("could not read the schedules of %s: %w", givenName, errSched)
	}
	if oldSched.Supported && oldSched.Any() {
		if err := core.RemoveInstanceCronJobs(oldInternal); err != nil {
			return res, core.ToError("could not take the schedules off %s: %w", givenName, err)
		}
		undo.push("put the schedules of "+givenName+" back", func() error { return backup.RestoreScheduleOfInternal(oldInternal, givenName, oldSched) })
	}
	// and no record of one (the section moved with the name)
	if recorded := core.Conf.Get(backup.InstanceScheduleKey(retiredName)); recorded != nil {
		if err := core.Conf.Replace(backup.InstanceScheduleKey(retiredName), nil); err != nil {
			return res, err
		}
		undo.push("record the schedules of "+givenName+" again", func() error {
			// Replace, not Set: a Set key hides the rest of its section
			// from the GetStringMap that gives the section its name back
			return core.Conf.Replace(backup.InstanceScheduleKey(retiredName), recorded) // the next undo step writes chem_orc.yml
		})
		if err := core.WriteConfig(false); err != nil {
			return res, err
		}
	}

	// 7. the new instance
	details := map[string]string{
		"givenName":          newGiven,
		"name":               newInternal,
		"accessAddress":      inst.AccessAddress,
		DetailComposeArchive: set.Compose,
		DetailCopiedFrom:     retiredName,
		"secrets":            set.Secrets,
		DetailSettings:       set.Settings,
	}
	details[DetailKeepsPort] = "true"
	keepPublishedPort(details, inst.AccessAddress, oldInternal)
	if opts.TakeName {
		details[DetailKeepsName] = "true" // not a new name, even a reserved one
	}
	if chosen.ELNVersion != "" && chosen.ELNVersion != "unknown" {
		details[DetailELNVersion] = chosen.ELNVersion
	}
	if err := InstanceRestore(details, set.DB, set.Data, set.Folder); err != nil {
		return res, core.ToError("could not build the new instance: %w", err)
	}
	// backupsStuck: moving the backups back failed, so some are still in the
	// new instance; removing it must not delete them
	backupsStuck := false
	undo.push("remove the new instance "+newGiven, func() error {
		if !backupsStuck {
			_, err := RemoveInstance(newGiven, true, true)
			return err
		}
		keptIn, err := RemoveInstance(newGiven, true, false)
		if err != nil {
			return core.ToError("the backups of %s could not be moved back, so the new instance was left as it is, with its backup and archive folders in %s; move them by hand into %s, then remove the new instance: %w",
				givenName, core.WorkDir.Join(core.InstancesWord, newInternal), core.WorkDir.Join(core.InstancesWord, oldInternal), err)
		}
		return core.ToError("the backups of %s could not be moved back; the part still in the new instance is kept in %s: move the folders in it into %s by hand",
			givenName, keptIn, core.WorkDir.Join(core.InstancesWord, oldInternal))
	})
	// the backup encryption the instance has now, not the one of the set
	if enc := backup.EncryptionOf(retiredName); enc.Recipient != "" {
		core.Conf.Set(core.JoinKey(core.InstancesWord, newGiven, core.BackupEncryptionKey), backup.EncryptionRecord(enc))
		if err := core.WriteConfig(false); err != nil {
			return res, err
		}
		decide("backup encryption").Str("choice", map[bool]string{true: "on", false: "off"}[enc.Enabled]).Str("key_id", enc.KeyID).
			Msgf("%s keeps the backup encryption %s had (on: %v, key %s).", newGiven, givenName, enc.Enabled, enc.KeyID)
	}
	decide("build").Str("choice", newInternal).Msgf("Built %s from snapshot %s at %s.", newGiven, chosen.TimestampStr, details["accessAddress"])

	if err := core.Interrupted(); err != nil {
		return res, err
	}
	// 5. the backups, one continuous history
	if opts.MoveBackups {
		if err := backup.SaveArchivePassword(retiredName, core.InstanceArchiveDir(oldInternal)); err != nil && core.ExistingDir(core.InstanceArchiveDir(oldInternal)) {
			return res, core.ToError("could not put the archive password into the archive: %w", err)
		}
		back, errMove := moveBackupFolders(oldInternal, newInternal)
		undo.push("move the backups back to "+givenName, func() error {
			moveInstanceKey(newGiven, retiredName, core.ResticPasswordKey)
			if err := back(); err != nil {
				backupsStuck = true
				return err
			}
			return core.WriteConfig(false)
		})
		if errMove != nil {
			return res, core.ToError("could not move the backups: %w", errMove)
		}
		moveInstanceKey(retiredName, newGiven, core.ResticPasswordKey)
		if err := core.WriteConfig(false); err != nil {
			return res, err
		}
		res.BackupsMoved = true
	}
	decide("backups").Str("choice", map[bool]string{true: "moved", false: "kept with the retired instance"}[opts.MoveBackups]).
		Msgf("The backups of %s: %s.", givenName, map[bool]string{true: "moved to " + newGiven, false: "kept with " + retiredName}[opts.MoveBackups])

	if oldSched.Supported && oldSched.Any() && opts.MoveSchedules {
		if err := backup.SetScheduleOfInternal(newInternal, newGiven, oldSched); err != nil {
			return res, core.ToError("could not move the schedules: %w", err)
		}
		res.SchedulesMoved = true
	}
	decide("schedules").Str("choice", map[bool]string{true: "moved", false: "dropped"}[res.SchedulesMoved]).Bool("had", oldSched.Any()).
		Msgf("The schedules of %s: %s.", givenName, map[bool]string{true: "moved to " + newGiven, false: "none kept (a retired instance keeps none)"}[res.SchedulesMoved])

	if err := core.Interrupted(); err != nil {
		return res, err
	}
	replaceRefreshProxy()
	if err := replaceStart(newGiven); err != nil {
		return res, core.ToError("the new instance %s did not start: %w", newGiven, err)
	}
	decide("start").Str("choice", "healthy").Msgf("%s runs at %s.", newGiven, details["accessAddress"])

	// 9. the porting summary
	oldContainers, oldVolumes := portingNames(oldInternal)
	newContainers, newVolumes := portingNames(newInternal)
	res.Containers, res.Volumes = ported(oldContainers, newContainers), ported(oldVolumes, newVolumes)
	for _, line := range PortingSummary(res) {
		decide("porting").Msg(line)
	}

	// 8. the retired instance
	if opts.RemoveRetired && core.Interrupted() == nil {
		if _, errRemove := RemoveInstance(retiredName, true, false); errRemove != nil {
			core.LogWarn(errRemove, "The restore is done, but removing %s failed; remove it with `instance maintain remove`", retiredName)
		} else {
			res.RetiredRemoved = true
		}
	}
	decide("retired instance").Str("choice", map[bool]string{true: "removed", false: "kept"}[res.RetiredRemoved]).
		Msgf("%s is %s.", retiredName, map[bool]string{true: "removed", false: "kept, off: turn it on only to look at it, and remove it when it is no longer needed"}[res.RetiredRemoved])
	return res, nil
}

// keepPublishedPort puts the port the old instance publishes, and the bind
// address in front of it, into details when its address names no port (a
// reverse proxy or firewall rule of the administrator's own may point at
// it). When the compose file can't be read, the new instance gets a fresh
// port, as it would without this.
func keepPublishedPort(details map[string]string, address, oldInternal string) {
	if _, _, port := core.SplitAddress(address); port != 0 {
		return // the address carries it
	}
	file := core.WorkDir.Join(core.InstancesWord, oldInternal, core.ComposeFilename).String()
	bind, host, set, err := core.PublishedExposure(file)
	if _, errPort := strconv.ParseUint(host, 10, 16); err != nil || !set || errPort != nil {
		core.LogDecision(details["givenName"], "port").Str("choice", "fresh").Str("reason", "the published port of the old instance could not be read").
			Msg("The new instance gets a fresh port: the port the old instance publishes could not be read.")
		return
	}
	details[DetailKeptPort], details[DetailKeptBind] = host, bind
	core.LogDecision(details["givenName"], "port").Str("choice", host).Str("bind", bind).Str("reason", "the old instance published it and its address names no port").
		Msgf("The new instance publishes port %s, as the old one did.", host)
}
