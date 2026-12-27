package engine

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/rs/zerolog"
)

// RecoverOptions are the user's choices for one recovered instance.
type RecoverOptions struct {
	// RecreateSchedule: the backup schedule its set records is set up again.
	RecreateSchedule bool
	// CopyBackups: its snapshot sets and archive (with the password) are
	// copied into the new instance, one continuous history; the scanned
	// folder is left as it is.
	CopyBackups bool
}

// RecoverResult says what a recovery did for one instance.
type RecoverResult struct {
	GivenName         string `json:"givenName"`
	Internal          string `json:"internal"`
	Address           string `json:"address"`
	From              string `json:"from"`
	BackupsCopied     bool   `json:"backupsCopied"`
	ScheduleRecreated bool   `json:"scheduleRecreated"`
	Started           bool   `json:"started"`
	// Warnings are what went wrong after the instance was rebuilt.
	Warnings []string `json:"warnings"`
}

// RecoverInstance rebuilds the instance p was prepared for: under its own
// name, address and port, with its settings, its keys and its compose
// files (InstanceRestore, which removes a half-built instance again); with
// opts.CopyBackups its backups come along; then it is started and checked
// (the health check of `on`); with opts.RecreateSchedule its backup
// schedule is set up again. The name, address or port being taken in this
// work folder is refused before anything is made. An instance that was
// rebuilt but does not start is kept, for a look, and reported as failed.
func RecoverInstance(p PreparedRecovery, opts RecoverOptions) (res RecoverResult, err error) {
	src := p.Source
	givenName := src.GivenName
	done := core.ActionStart("recover", givenName)
	defer func() { done(err, recover()) }()
	defer core.HoldInterrupt("recovery of " + givenName)(&err)
	decide := func(decision string) *zerolog.Event { return core.LogDecision(givenName, decision) }
	res = RecoverResult{GivenName: givenName, From: p.From}

	all := core.AllInstances()
	if core.ElementInSlice(givenName, &all) != -1 {
		return res, core.ToError("this work folder already has an instance %s", givenName)
	}
	if err := core.TextValidate(givenName); err != nil || strings.ContainsAny(givenName, `./\:`) || strings.ToLower(givenName) != givenName {
		return res, core.ToError("%q can't be an instance name here; restore its files with `instance new from-backup --db … --data … --name <new name>`", givenName)
	}
	if err := core.RefuseReservedName(givenName, "recover"); err != nil {
		return res, core.ToError("%w; restore its files with `instance new from-backup --db … --data … --name <new name>`", err)
	}
	address, reason := src.Address, "the set's own"
	if address == "" {
		address, reason = core.AddressDefault, "none recorded"
	}
	ports := core.AllPorts()
	if _, _, port := core.SplitAddress(address); port != 0 && core.ElementInSlice(port, &ports) != -1 {
		return res, core.ToError("port %d of %s is taken by another instance of this work folder", port, address)
	}
	if insts, errInsts := core.GetInstances(); errInsts == nil && address != core.AddressDefault {
		for other, inst := range insts {
			if inst.AccessAddress == address {
				return res, core.ToError("%s already has the address %s", other, address)
			}
		}
	}
	decide("address").Str("choice", address).Str("reason", reason).Msgf("%s gets the address %s (%s).", givenName, address, reason)

	internal := core.ToSprintf("%s-%s", givenName, core.GetNewUniqueID())
	details := &NewInstance{
		GivenName:     givenName,
		Name:          internal,
		AccessAddress: address,
		Use:           core.ComposeEmbedded,
	}
	if p.Set.DB != "" {
		details.ComposeArchive = p.Set.Compose
		details.SecretsFile = p.Set.Secrets
		details.SettingsFile = p.Set.Settings
	}
	if p.ELNVersion != "" && p.ELNVersion != "unknown" {
		details.ELNVersion = p.ELNVersion
	}
	decide("name").Str("choice", givenName).Str("internal", internal).Str("was", src.Internal).
		Msgf("%s keeps its name; its internal name is now %s (was %s).", givenName, internal, src.Internal)
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would rebuild %s (%s) from %s at %s, copy its backups: %v, recreate its schedule: %v, start and check it",
			givenName, internal, p.From, address, opts.CopyBackups, opts.RecreateSchedule && src.Schedule.Any())
		return res, nil
	}
	if err := InstanceRestore(details, p.DB, p.Data, p.Set.Folder); err != nil {
		return res, err
	}
	res.Internal, res.Address = internal, details.AccessAddress

	if opts.CopyBackups && (src.SetsDir != "" || src.hasArchive() || src.snapLocation != nil) {
		if err := copyRecoveredBackups(src, givenName, internal); err != nil {
			res.Warnings = append(res.Warnings, core.ToSprintf("its backups were not copied: %v", err))
			core.LogWarn(err, "%s is rebuilt, but its backups could not be copied", givenName)
		} else {
			res.BackupsCopied = true
		}
	}
	decide("backups").Bool("copied", res.BackupsCopied).Bool("asked", opts.CopyBackups).
		Msgf("The backups of %s: %s.", givenName, map[bool]string{true: "copied into the instance", false: "left where they were found"}[res.BackupsCopied])

	replaceRefreshProxy()
	if err := replaceStart(givenName); err != nil {
		return res, core.ToError("%s was rebuilt, but did not start or answer: %w. It is kept for a look (`instance check logs -i %s`); remove it with `instance maintain remove -n %s` to try again", givenName, err, givenName, givenName)
	}
	res.Started = true
	decide("start").Str("choice", "healthy").Msgf("%s runs at %s.", givenName, res.Address)

	if src.Schedule.Any() {
		if opts.RecreateSchedule && src.Schedule.Supported {
			// the prune of a remote place the instance has not could only
			// fail: the rest of the schedule is set up without it
			sched, dropped := backup.WithoutUnplacedRemotePrunes(internal, src.Schedule)
			for _, place := range dropped {
				res.Warnings = append(res.Warnings, core.ToSprintf("the prune of %s was not set up: %s has no remote place for it", place, givenName))
				decide("schedule").Str("place", place).Str("choice", "prune dropped").Str("reason", "no remote place").
					Msgf("%s has no remote place for the prune of %s: that prune is not set up.", givenName, place)
			}
			if err := backup.SetBackupSchedule(givenName, sched); err != nil {
				res.Warnings = append(res.Warnings, core.ToSprintf("its backup schedule was not set up: %v", err))
				core.LogWarn(err, "%s runs, but its backup schedule could not be set up", givenName)
			} else {
				res.ScheduleRecreated = true
			}
		}
		decide("schedule").Bool("recreated", res.ScheduleRecreated).Bool("asked", opts.RecreateSchedule).
			Msgf("The backup schedule of %s: %s.", givenName, map[bool]string{true: "set up again", false: "not set up"}[res.ScheduleRecreated])
	}
	return res, nil
}

// copyRecoveredBackups copies the backups of src into the instance whose
// internal name is internal: each file of its sets (renamed to the new
// internal name, so the instance lists them) and its archive folder whole
// (by a busybox container: restic's files may be root's), with the archive
// password when the archive had no copy of its own.
// Archives kept elsewhere stay there, and the instance goes on using them.
func copyRecoveredBackups(src RecoverySource, givenName, internal string) error {
	if src.SetsDir != "" {
		dest := core.InstanceBackupDir(internal)
		if err := os.MkdirAll(dest, 0755); err != nil {
			return err
		}
		entries, err := os.ReadDir(src.SetsDir)
		if err != nil {
			return err
		}
		owner := src.setsOwner()
		re := backup.SnapshotFileRegexp(owner)
		for _, e := range entries {
			if !e.Type().IsRegular() || !re.MatchString(e.Name()) {
				continue
			}
			to := filepath.Join(dest, internal+strings.TrimPrefix(e.Name(), owner))
			if core.ExistingFile(to) {
				continue
			}
			mode := os.FileMode(core.SnapshotFileMode)
			if info, err := e.Info(); err == nil {
				mode = info.Mode().Perm()
			}
			if err := core.CopyFileMode(filepath.Join(src.SetsDir, e.Name()), to, mode); err != nil {
				return err
			}
			if strings.HasSuffix(to, core.BackupManifestSuffix) {
				if err := backup.SetManifestInstance(to, internal); err != nil {
					return core.ToError("could not record %s in the copied manifest %s: %w", internal, filepath.Base(to), err)
				}
			}
		}
		// the keys of the encrypted sets, when the scanned folder had them
		for _, id := range src.KeyIDs {
			if err := backup.KeepScannedKey(internal, id); err != nil {
				return core.ToError("could not keep the backup key %s with the copied backups: %w", id, err)
			}
		}
	}
	if src.snapLocation != nil {
		if err := backup.KeepRecoveredPlace(givenName, internal, core.BackupKindSnapshot, *src.snapLocation, src.archivePassword); err != nil {
			return err
		}
	}
	if src.location != nil {
		if err := backup.KeepRecoveredPlace(givenName, internal, core.BackupKindArchive, *src.location, src.archivePassword); err != nil {
			return err
		}
		if len(src.archives) > 0 { // else the next archive tells how old the newest is
			if err := backup.WriteArchiveStamp(internal, src.archives[0].Time); err != nil {
				core.LogWarn(err, "The time of the newest archive of %s could not be recorded; its age will show wrong until the next one", givenName)
			}
		}
		return nil
	}
	if src.ArchiveDir != "" {
		dest := core.InstanceArchiveDir(internal)
		if err := os.MkdirAll(dest, 0700); err != nil {
			return err
		}
		from, errFrom := filepath.Abs(src.ArchiveDir)
		to, errTo := filepath.Abs(dest)
		if errFrom != nil || errTo != nil {
			return core.ToError("cannot resolve the archive folders")
		}
		if err := core.CallVirtualizer(core.HelperRun("-v", from+":/from:ro", "-v", to+":/to", core.ImageBusybox, "cp", "-a", "/from/.", "/to/")); err != nil {
			return core.ToError("could not copy the archive: %w", err)
		}
		core.ClaimFolderContents(dest)
		if src.archivePassword != "" && backup.ArchivePassword(givenName) == "" {
			if err := backup.SetArchivePasswordOf(internal, src.archivePassword); err != nil {
				return core.ToError("could not keep the archive password of the copied archive: %w", err)
			}
		}
	}
	return nil
}

// SiteRecoveryOptions are the answers to everything a whole-site recovery
// asks, given before it starts.
type SiteRecoveryOptions struct {
	// Stamps: the full set to rebuild each instance from, by given name
	// ("" or no entry: the newest).
	Stamps map[string]string
	RecoverOptions
	// OfferAdoption decides whether this installation takes over the
	// identity of the one that made the backups; it is called once, with
	// that installation's id, only when these are the first instances and
	// a backup shows another identity. Nil: the identity is kept. It
	// returns the choice and the reason that is logged.
	OfferAdoption func(id string) (adopt bool, reason string, err error)
	// Prepare and Rebuild are the two steps (PrepareRecovery and
	// RecoverInstance when nil); callers' tests replace them.
	Prepare func(src RecoverySource, stamp string) (PreparedRecovery, error)
	Rebuild func(p PreparedRecovery, opts RecoverOptions) (RecoverResult, error)
}

// RecoveryOutcome is what a recovery did for one source.
type RecoveryOutcome struct {
	Name   string
	Result RecoverResult
	Err    error
}

// RecoverSite rebuilds the chosen sources: first every one into something
// to rebuild from (an archive takes a while), then, when these are the
// first instances of the work folder, the installation identity may be
// adopted (opts.OfferAdoption), then one instance after the other, a
// failure not stopping the rest; what was made for them is always removed
// again. The error is only a refused adoption: the outcomes say the rest.
func RecoverSite(chosen []RecoverySource, opts SiteRecoveryOptions) ([]RecoveryOutcome, error) {
	prepare, rebuild := opts.Prepare, opts.Rebuild
	if prepare == nil {
		prepare = PrepareRecovery
	}
	if rebuild == nil {
		rebuild = RecoverInstance
	}
	firstInstances := len(core.AllInstances()) == 0
	var outcomes []RecoveryOutcome
	var prepared []PreparedRecovery
	cleanup := func() {
		for _, p := range prepared {
			p.Cleanup()
		}
	}
	endPrepare := core.ProgressStep("Reading the backups")
	for _, s := range chosen {
		p, err := prepare(s, opts.Stamps[s.GivenName])
		if err != nil {
			outcomes = append(outcomes, RecoveryOutcome{Name: s.GivenName, Err: err})
			continue
		}
		prepared = append(prepared, p)
	}
	endPrepare()
	if firstInstances && opts.OfferAdoption != nil {
		for _, p := range prepared {
			if p.DB == "" {
				continue
			}
			if _, _, ok := InstallationCopyForDump(p.DB); !ok {
				continue // an older backup; another may hold the copy
			}
			if err := OfferInstallationOfDump(p.DB, opts.OfferAdoption); err != nil {
				cleanup()
				return nil, err
			}
			break
		}
	}
	for i, p := range prepared {
		core.ZBoth.Info().Msgf("Rebuilding %s from %s...", p.Source.GivenName, p.From)
		end := core.ProgressStep(core.ToSprintf("Rebuilding %s (%d of %d)", p.Source.GivenName, i+1, len(prepared)))
		res, err := rebuild(p, opts.RecoverOptions)
		end()
		p.Cleanup()
		outcomes = append(outcomes, RecoveryOutcome{Name: p.Source.GivenName, Result: res, Err: err})
	}
	return outcomes, nil
}

// OfferInstallationOfDump is the installation identity of the backup whose
// database dump is db: when the set keeps a copy of it and it is not this
// installation's own, decide is asked (with its id) whether to take it
// over, the choice is logged, and a yes adopts it (AdoptInstallation).
func OfferInstallationOfDump(db string, decide func(id string) (adopt bool, reason string, err error)) error {
	seed, id, ok := InstallationCopyForDump(db)
	if !ok || id == core.InstallationID() {
		return nil
	}
	adopt, reason, err := decide(id)
	if err != nil {
		return err
	}
	core.LogDecision("", "installation identity").Str("choice", map[bool]string{true: "adopted", false: "kept"}[adopt]).Str("reason", reason).
		Msgf("The backup was made by installation %s: %s.", id, map[bool]string{true: "this installation takes its identity", false: "this one keeps its own"}[adopt])
	if !adopt {
		return nil
	}
	return AdoptInstallation(seed)
}

// CanAdoptInstallation says whether a recovery of sources may offer to take
// over the identity of the installation that made them: only into a work
// folder without instances, and when a backup's own copy shows another
// identity or, for an archive not yet read, may.
func CanAdoptInstallation(sources []RecoverySource) bool {
	if len(core.AllInstances()) > 0 {
		return false
	}
	for _, s := range sources {
		if ok, _ := s.Recoverable(); !ok {
			continue
		}
		db := s.LooseDB
		if len(s.Sets) > 0 {
			db = backup.SnapshotSetIn(s.SetsDir, s.Sets[0]).DB
		}
		if db == "" || len(s.MissingKeys) > 0 {
			return true // read only once the sources are prepared
		}
		if _, id, ok := InstallationCopyForDump(db); ok && id != core.InstallationID() {
			return true
		}
	}
	return false
}

// StillMissingKeys are the backup keys the chosen sources need, each rebuilt
// from its set in stamps, that this work folder has not got (after any key
// file was added).
func StillMissingKeys(chosen []RecoverySource, stamps map[string]string) []string {
	var missing []string
	for _, s := range chosen {
		for _, id := range s.NeededKeys(stamps[s.GivenName]) {
			if !backup.HaveKey(id) && !slices.Contains(missing, id) {
				missing = append(missing, id)
			}
		}
	}
	return missing
}
