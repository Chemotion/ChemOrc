package engine

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/Chemotion/chemOrc/engine/compose"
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
	for _, s := range slices.Backward(u.steps) {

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

// selectedInstance is the instance chem_orc.yml names as selected.
func selectedInstance() string {
	return core.Conf.GetString(core.JoinKey(core.StateWord, core.SelectorWord))
}

// moveBackupFolders moves the backups of the instance oldInternal to
// newInternal: each file of backup/ (a set's files renamed to the new
// internal name, so the new instance lists them) and archive/ whole. A
// folder chosen for a kind of backups stays where it is and goes to the new
// instance (carryBackupFolders): its sets are renamed in place. It returns
// how to move them back.
func moveBackupFolders(oldInternal, newInternal string) (back func() error, err error) {
	var moved [][2]string // from, to
	oldBackup, oldArchive := core.InstanceBackupDir(oldInternal), core.InstanceArchiveDir(oldInternal)
	giveBack := func() error { return nil }
	back = func() error {
		var errs []error
		for _, m := range slices.Backward(moved) {
			if err := core.MovePath(m[1], m[0]); err != nil {
				errs = append(errs, err)
				continue
			}
			if strings.HasSuffix(m[0], core.BackupManifestSuffix) {
				if err := backup.SetManifestInstance(m[0], oldInternal); err != nil {
					errs = append(errs, err)
				}
			}
		}
		// the chosen folders go back last, and a failure there is told too:
		// the caller then keeps the new instance's backups
		if err := giveBack(); err != nil {
			errs = append(errs, err)
		}
		return errors.Join(errs...)
	}
	if giveBack, err = carryBackupFolders(oldInternal, newInternal); err != nil {
		return back, err
	}
	move := func(from, to string) error {
		if _, err := os.Lstat(to); err == nil {
			return core.ToError("%s already exists", to)
		}
		if err := core.MovePath(from, to); err != nil {
			return err
		}
		moved = append(moved, [2]string{from, to})
		return nil
	}
	newBackup := core.InstanceBackupDir(newInternal)
	if err := os.MkdirAll(newBackup, 0755); err != nil {
		return back, err
	}
	if oldBackup == newBackup {
		_ = os.Remove(core.DefaultBackupFolder(newInternal, core.BackupKindSnapshot)) // an empty one only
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
		if oldBackup == newBackup && name == e.Name() {
			continue // the chosen folder's own files stay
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
	newArchive := core.InstanceArchiveDir(newInternal)
	if oldArchive != newArchive && core.ExistingDir(oldArchive) {
		_ = os.Remove(newArchive) // an empty one only
		if err := move(oldArchive, newArchive); err != nil {
			return back, err
		}
	}
	return back, nil
}

// carryBackupFolders gives the folders chosen for the backups of the
// instance oldInternal (chem_orc.yml) to the instance newInternal, and
// mounts the snapshot folder in the new one's compose.orc.yml. It returns
// how to give them back.
func carryBackupFolders(oldInternal, newInternal string) (giveBack func() error, err error) {
	giveBack = func() error { return nil }
	instances, err := core.GetInstances()
	if err != nil {
		return giveBack, err
	}
	var oldGiven, newGiven string
	for given, inst := range instances {
		switch inst.Name {
		case oldInternal:
			oldGiven = given
		case newInternal:
			newGiven = given
		}
	}
	if oldGiven == "" || newGiven == "" || len(instances[oldGiven].BackupFolders) == 0 {
		return giveBack, nil
	}
	folders := instances[oldGiven].BackupFolders
	oldKey := core.JoinKey(core.InstancesWord, oldGiven, core.BackupFoldersKey)
	newKey := core.JoinKey(core.InstancesWord, newGiven, core.BackupFoldersKey)
	// record moves the folders from one key to the other; written: whether
	// chem_orc.yml has them on the key to (a failure after that leaves them
	// there, so the caller has to give them back)
	record := func(from, to string) (written bool, err error) {
		// Replace, not Set: a Set key hides the rest of its section from
		// the GetStringMap that renames a section
		if err := core.Conf.Replace(from, nil); err != nil {
			return false, err
		}
		if err := core.Conf.Replace(to, folders); err != nil {
			return false, err
		}
		if err := core.WriteConfig(false); err != nil {
			return false, err
		}
		if folders[core.BackupKindSnapshot] == "" {
			return true, nil
		}
		given, internal := newGiven, newInternal
		if to == oldKey {
			given, internal = oldGiven, oldInternal
		}
		return true, rewriteBackupMount(given, internal)
	}
	giveBackRecorded := func() error { _, err := record(newKey, oldKey); return err }
	if written, err := record(oldKey, newKey); err != nil {
		if written {
			core.LogDecision(newGiven, "backup folders").Str("choice", "give back").Str("reason", err.Error()).
				Msgf("The folders chosen for the backups of %s were given to %s, but its mount could not be written; the undo gives them back: %v", oldGiven, newGiven, err)
			return giveBackRecorded, err
		}
		// not written: memory alone may be half changed
		_ = core.Conf.Replace(newKey, nil)
		_ = core.Conf.Replace(oldKey, folders)
		return giveBack, err
	}
	core.LogDecision(newGiven, "backup folders").Str("choice", "carried").Str("from", oldGiven).Str("snapshots", folders[core.BackupKindSnapshot]).Str("archives", folders[core.BackupKindArchive]).
		Msgf("%s takes over the folders chosen for the backups of %s.", newGiven, oldGiven)
	return giveBackRecorded, nil
}

// rewriteBackupMount writes compose.orc.yml of an instance again, so it
// mounts its snapshot folder (an instance without compose files has none).
func rewriteBackupMount(givenName, internal string) error {
	if !core.ExistingFile(core.WorkPath(core.InstancesWord, internal, core.ComposeFilename)) {
		return nil
	}
	inst, err := core.GetInstance(givenName)
	if err != nil {
		return err
	}
	return compose.WriteOverrideCompose(givenName, map[string]string{"name": internal, "accessAddress": inst.AccessAddress})
}

// portingNames are the names of the containers and volumes of the instance
// whose internal name is internal: by service and by volume key.
func portingNames(internal string) (containers, volumes map[string]string) {
	containers, volumes = map[string]string{}, map[string]string{}
	dir := core.WorkPath(core.InstancesWord, internal)
	if c, err := core.ReadYAML(core.JoinPath(dir, core.ComposeFilename)); err == nil {
		for svc := range c.GetStringMap("services") {
			containers[svc] = internal + "-" + svc + "-1"
		}
	}
	if o, err := core.ReadYAML(core.JoinPath(dir, core.OrcComposeFilename)); err == nil {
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
	slices.Sort(keys)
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
	chosen, set, err := replaceSnapshot(givenName, opts.Stamp)
	if err != nil {
		return res, err
	}

	// 3. the names
	newGiven, err := replaceNewName(givenName, opts)
	if err != nil {
		return res, err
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
	if err := retireForReplace(undo, givenName, retiredName, newGiven); err != nil {
		return res, err
	}

	// 6. the schedules: the retired instance keeps none
	oldSched, err := takeSchedulesOff(undo, givenName, oldInternal, retiredName)
	if err != nil {
		return res, err
	}

	// 7. the new instance
	// backupsStuck: moving the backups back failed, so some are still in the
	// new instance; removing it must not delete them
	backupsStuck := false
	details, err := buildReplacement(undo, res, inst.AccessAddress, set, chosen, opts.TakeName, &backupsStuck)
	if err != nil {
		return res, err
	}

	if err := core.Interrupted(); err != nil {
		return res, err
	}
	// 5. the backups, one continuous history
	if opts.MoveBackups {
		if err := carryBackupsToNew(undo, givenName, oldInternal, newInternal, &backupsStuck); err != nil {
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

	finishReplace(&res, opts.RemoveRetired)
	return res, nil
}

// replaceNewName is the given name of the new instance: givenName when it
// takes the name over, else opts.NewName, which must be free.
func replaceNewName(givenName string, opts ReplaceOptions) (string, error) {
	if opts.TakeName {
		return givenName, nil
	}
	newGiven := opts.NewName
	all := core.AllInstances()
	if newGiven == "" || newGiven == givenName || core.ElementInSlice(newGiven, &all) != -1 {
		return "", core.ToError("the new instance needs a name of its own; %q is taken or empty", newGiven)
	}
	if err := core.RefuseReservedName(newGiven, "instance restore"); err != nil {
		return "", err
	}
	return newGiven, nil
}

// finishReplace logs the porting summary and, with removeRetired, removes
// the retired instance (a failure there is only a warning).
func finishReplace(res *ReplaceResult, removeRetired bool) {
	// 9. the porting summary
	oldContainers, oldVolumes := portingNames(res.Internal.Old)
	newContainers, newVolumes := portingNames(res.Internal.New)
	res.Containers, res.Volumes = ported(oldContainers, newContainers), ported(oldVolumes, newVolumes)
	for _, line := range PortingSummary(*res) {
		core.LogDecision(res.OldName, "porting").Msg(line)
	}

	// 8. the retired instance
	if removeRetired && core.Interrupted() == nil {
		if _, errRemove := RemoveInstance(res.RetiredName, true, false); errRemove != nil {
			core.LogWarn(errRemove, "The restore is done, but removing %s failed; remove it with `instance maintain remove`", res.RetiredName)
		} else {
			res.RetiredRemoved = true
		}
	}
	core.LogDecision(res.OldName, "retired instance").Str("choice", map[bool]string{true: "removed", false: "kept"}[res.RetiredRemoved]).
		Msgf("%s is %s.", res.RetiredName, map[bool]string{true: "removed", false: "kept, off: turn it on only to look at it, and remove it when it is no longer needed"}[res.RetiredRemoved])
}

// buildReplacement builds the new instance of res from set at address,
// with the proxy routing, backup encryption and retention the old one has
// now; details are those it
// was built with. backupsStuck tells its undo step to keep its backups.
func buildReplacement(undo *undoStack, res ReplaceResult, address string, set backup.SnapshotSet, chosen backup.SnapshotInfo, takeName bool, backupsStuck *bool) (details map[string]string, err error) {
	givenName, newGiven, retiredName := res.OldName, res.NewName, res.RetiredName
	oldInternal, newInternal := res.Internal.Old, res.Internal.New
	details = map[string]string{
		"givenName":          newGiven,
		"name":               newInternal,
		"accessAddress":      address,
		DetailComposeArchive: set.Compose,
		DetailCopiedFrom:     retiredName,
		"secrets":            set.Secrets,
		DetailSettings:       set.Settings,
	}
	details[DetailKeepsPort] = "true"
	// the routing the instance has now, not the one of the set, and before
	// compose.orc.yml and the proxy's routes are written
	noProxy := core.InstanceNoProxy(retiredName)
	details[DetailNoProxy] = strconv.FormatBool(noProxy)
	core.LogDecision(givenName, "proxy routing").Str("choice", map[bool]string{true: "own port", false: "routed"}[noProxy]).Str("reason", "the instance it replaces has it now").
		Msgf("%s keeps the proxy routing %s had (kept out of the reverse proxy: %v).", newGiven, givenName, noProxy)
	keepPublishedPort(details, address, oldInternal)
	if takeName {
		details[DetailKeepsName] = "true" // not a new name, even a reserved one
	}
	if chosen.ELNVersion != "" && chosen.ELNVersion != "unknown" {
		details[DetailELNVersion] = chosen.ELNVersion
	}
	if err := InstanceRestore(details, set.DB, set.Data, set.Folder); err != nil {
		return details, core.ToError("could not build the new instance: %w", err)
	}
	undo.push("remove the new instance "+newGiven, func() error {
		if !*backupsStuck {
			_, err := RemoveInstance(newGiven, true, true)
			return err
		}
		keptIn, err := RemoveInstance(newGiven, true, false)
		if err != nil {
			return core.ToError("the backups of %s could not be moved back, so the new instance was left as it is, with its backup and archive folders in %s; move them by hand into %s, then remove the new instance: %w",
				givenName, core.WorkPath(core.InstancesWord, newInternal), core.WorkPath(core.InstancesWord, oldInternal), err)
		}
		return core.ToError("the backups of %s could not be moved back; the part still in the new instance is kept in %s: move the folders in it into %s by hand",
			givenName, keptIn, core.WorkPath(core.InstancesWord, oldInternal))
	})
	// the backup encryption the instance has now, not the one of the set
	if enc := backup.EncryptionOf(retiredName); enc.Recipient != "" {
		// the new instance holds a copy of the key it encrypts to, so that
		// removing the retired one with its backups leaves it
		known, err := backup.ShareKey(newInternal, enc.KeyID)
		if err == nil && !known {
			err = core.ToError("the backup key %s that %s encrypts to is not here", enc.KeyID, givenName)
		}
		if err != nil && !enc.Enabled {
			// off: nothing is encrypted to it now; the record goes along, so
			// that switching encryption on again uses the key once it is back
			core.LogDecision(givenName, "backup encryption").Str("choice", "carry without key").Str("key_id", enc.KeyID).Str("reason", err.Error()).
				Msgf("%s keeps the backup encryption of %s, which is off, without its key %s (%v): put the key back before switching encryption on again.", newGiven, givenName, enc.KeyID, err)
			core.LogWarn(nil, "The backup key %s of %s is not in %s; it is needed to switch encryption on again and to restore the sets encrypted with it.", enc.KeyID, newGiven, core.CredentialsPath())
			err = nil
		}
		if err != nil {
			core.LogDecision(givenName, "backup encryption").Str("choice", "undo").Str("key_id", enc.KeyID).Str("reason", err.Error()).
				Msgf("%s can't keep the backup encryption of %s: %v", newGiven, givenName, err)
			return details, core.ToError("could not give %s the backup key %s: %w", newGiven, enc.KeyID, err)
		}
		core.Conf.Set(core.JoinKey(core.InstancesWord, newGiven, core.BackupEncryptionKey), backup.EncryptionRecord(enc))
		if err := core.WriteConfig(false); err != nil {
			return details, err
		}
		core.LogDecision(givenName, "backup encryption").Str("choice", map[bool]string{true: "on", false: "off"}[enc.Enabled]).Str("key_id", enc.KeyID).
			Msgf("%s keeps the backup encryption %s had (on: %v, key %s).", newGiven, givenName, enc.Enabled, enc.KeyID)
	}
	// the retention the instance has now, not the one of the set: the
	// backups are one history, pruned by the same rules
	if err := carryRetention(retiredName, newGiven); err != nil {
		return details, err
	}
	core.LogDecision(givenName, "build").Str("choice", newInternal).Msgf("Built %s from snapshot %s at %s.", newGiven, chosen.TimestampStr, details["accessAddress"])
	return details, nil
}

// carryRetention gives the instance named to the retention of the backups,
// and of each place, that the instance named from has (a record from lacks
// is dropped from to too), and writes chem_orc.yml.
func carryRetention(from, to string) error {
	changed := false
	for _, key := range []string{core.BackupRetentionKey, core.BackupRetentionPlacesKey} {
		value := core.Conf.Get(core.JoinKey(core.InstancesWord, from, key))
		if value == nil && !core.Conf.IsSet(core.JoinKey(core.InstancesWord, to, key)) {
			continue
		}
		if err := core.Conf.Replace(core.JoinKey(core.InstancesWord, to, key), value); err != nil {
			return err
		}
		changed = true
	}
	if !changed {
		return nil
	}
	if err := core.WriteConfig(false); err != nil {
		return err
	}
	r := backup.RetentionOf(to)
	core.LogDecision(to, "backup retention").Str("choice", "carried").Str("from", from).Int("keep_days", r.KeepDays).Int("keep_weekly", r.KeepWeekly).Int("keep_monthly", r.KeepMonthly).
		Msgf("%s keeps the backup retention %s has (%d days, %d weekly, %d monthly, and that of each place).", to, from, r.KeepDays, r.KeepWeekly, r.KeepMonthly)
	return nil
}

// replaceSnapshot chooses the full snapshot of stamp ("" the newest), checks
// that its keys are here and its encrypted files read to their end, and
// that there is room for the new instance beside the old one.
func replaceSnapshot(givenName, stamp string) (chosen backup.SnapshotInfo, set backup.SnapshotSet, err error) {
	chosen, err = ChooseFullSnapshot(givenName, stamp)
	if err != nil {
		return chosen, set, err
	}
	reason := "the newest full snapshot"
	if stamp != "" {
		reason = "asked for"
	}
	core.LogDecision(givenName, "snapshot").Str("choice", chosen.TimestampStr).Str("reason", reason).
		Msgf("Restoring %s from snapshot %s (taken %s, ELN %s).", givenName, chosen.TimestampStr, chosen.Time.Format("2006-01-02 15:04:05"), chosen.ELNVersion)
	set = backup.SnapshotSetOf(givenName, chosen)
	// an encrypted set needs its key: missing or wrong, nothing is changed
	if err := backup.RequireKeys(set.DB, set.Data, set.Folder, set.Settings, set.Secrets, set.Compose); err != nil {
		return chosen, set, err
	}
	// and every encrypted file is read to its end (it only reads), so a
	// damaged set is refused before the old instance is stopped
	if err := backup.VerifyEncryptedFiles(set.DB, set.Data, set.Folder, set.Settings, set.Secrets, set.Compose); err != nil {
		return chosen, set, err
	}
	if chosen.Encrypted {
		core.LogDecision(givenName, "snapshot key").Str("choice", chosen.KeyID).Msgf("Snapshot %s is encrypted with the key %s, which is here.", chosen.TimestampStr, chosen.KeyID)
	}
	var need uint64
	for _, f := range []string{set.DB, set.Data, set.Folder} {
		if info, errStat := os.Stat(f); errStat == nil {
			need += uint64(info.Size())
		}
	}
	need *= 3 // compressed: the new database and data take more
	if free, errFree := core.FreeSpace(core.WorkDir); errFree == nil {
		if free < need {
			return chosen, set, core.ToError("not enough free space for the new instance beside the old one: %s free, about %s needed", core.HumanBytes(free), core.HumanBytes(need))
		}
		core.LogDecision(givenName, "free space").Str("choice", "enough").Uint64("free", free).Uint64("need", need).
			Msgf("%s free, about %s needed.", core.HumanBytes(free), core.HumanBytes(need))
	} else {
		core.LogWarn(errFree, "Could not tell the free space; going on")
	}
	return chosen, set, nil
}

// retireForReplace renames the old instance's section to retiredName, marks
// it retired (replaced by newGiven) and moves the selection to the new name.
func retireForReplace(undo *undoStack, givenName, retiredName, newGiven string) error {
	selected, current := selectedInstance(), core.CurrentInstance
	if err := renameInstanceSection(givenName, retiredName); err != nil {
		return core.ToError("could not rename %s: %w", givenName, err)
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
		return err
	}
	core.LogDecision(givenName, "retire").Str("choice", retiredName).Msgf("%s is now %s, retired; its folder, project and volumes keep their names.", givenName, retiredName)
	return nil
}

// takeSchedulesOff takes the schedules, and the record of them, off the
// retired instance; oldSched is what it had.
func takeSchedulesOff(undo *undoStack, givenName, oldInternal, retiredName string) (oldSched backup.BackupSchedule, err error) {
	oldSched, err = backup.ScheduleOfInternal(oldInternal, backup.RecordedSchedule(retiredName))
	if err != nil {
		return oldSched, core.ToError("could not read the schedules of %s: %w", givenName, err)
	}
	if oldSched.Supported && oldSched.Any() {
		if err := core.RemoveInstanceCronJobs(oldInternal); err != nil {
			return oldSched, core.ToError("could not take the schedules off %s: %w", givenName, err)
		}
		undo.push("put the schedules of "+givenName+" back", func() error { return backup.RestoreScheduleOfInternal(oldInternal, givenName, oldSched) })
	}
	// and no record of one (the section moved with the name)
	if recorded := core.Conf.Get(backup.InstanceScheduleKey(retiredName)); recorded != nil {
		if err := core.Conf.Replace(backup.InstanceScheduleKey(retiredName), nil); err != nil {
			return oldSched, err
		}
		undo.push("record the schedules of "+givenName+" again", func() error {
			// Replace, not Set: a Set key hides the rest of its section
			// from the GetStringMap that gives the section its name back
			return core.Conf.Replace(backup.InstanceScheduleKey(retiredName), recorded) // the next undo step writes chem_orc.yml
		})
		if err := core.WriteConfig(false); err != nil {
			return oldSched, err
		}
	}
	return oldSched, nil
}

// carryBackupsToNew moves the backup folders of the old instance, and the
// credentials that open them, to the new one: one continuous history.
// backupsStuck is set when moving them back fails.
func carryBackupsToNew(undo *undoStack, givenName, oldInternal, newInternal string, backupsStuck *bool) error {
	back, errMove := moveBackupFolders(oldInternal, newInternal)
	credentialsMoved := false
	undo.push("move the backups back to "+givenName, func() error {
		if credentialsMoved {
			if err := core.MoveCredentials(newInternal, oldInternal); err != nil {
				*backupsStuck = true
				return err
			}
		}
		if err := back(); err != nil {
			*backupsStuck = true
			return err
		}
		return nil
	})
	if errMove != nil {
		return core.ToError("could not move the backups: %w", errMove)
	}
	// what opens them goes with them: the password, the remote places
	// and the backup keys
	if err := core.MoveCredentials(oldInternal, newInternal); err != nil {
		return core.ToError("could not move the credentials of the backups: %w", err)
	}
	credentialsMoved = true
	return nil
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
	file := core.WorkPath(core.InstancesWord, oldInternal, core.ComposeFilename)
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
