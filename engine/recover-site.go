package engine

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/Chemotion/chemOrc/engine/takeover"
	"github.com/rs/zerolog"
)

// Recovery: `instance new from-backup --scan <folder>` rebuilds the
// instances whose backups were copied into a folder from another machine
// (or a lost work folder): instances/<internal>/backup and /archive, a
// set's files on their own, or chemCLI 0.2's loose backup files. Only on
// request, never offered by itself.

// RecoverySource is one instance a recovery found (ScanForRecovery).
type RecoverySource struct {
	// GivenName is the name it had, and gets again; Internal its internal
	// name there, which starts the names of its set files.
	GivenName string `json:"givenName"`
	Internal  string `json:"internal"`
	// Address is the one its newest set records ("" unknown).
	Address string `json:"address"`
	Retired bool   `json:"retired"`
	// Sets are its full snapshot sets in SetsDir, newest first.
	SetsDir string                `json:"setsDir"`
	Sets    []backup.SnapshotInfo `json:"sets"`
	// ArchiveDir is its restic repository; HasArchivePassword tells
	// whether a password file was found for it (in the archive folder, or
	// a set's copy).
	ArchiveDir         string `json:"archiveDir"`
	HasArchivePassword bool   `json:"hasArchivePassword"`
	archivePassword    string
	// ArchiveLocation is where the archives are when that is not
	// ArchiveDir: named by a file in it, or given (RecoverySourcesAt, which
	// also lists the archives).
	ArchiveLocation string `json:"archiveLocation"`
	location        *backup.ArchiveLocation
	archives        []backup.ResticSnapshotInfo
	// LooseDB and LooseData are chemCLI 0.2's newest dump and data
	// archive, of LooseTime.
	LooseDB   string    `json:"looseDB"`
	LooseData string    `json:"looseData"`
	LooseTime time.Time `json:"looseTime"`
	// Schedule is the backup schedule its newest set records.
	Schedule backup.BackupSchedule `json:"schedule"`
	// KeyIDs are the backup keys its encrypted sets need; MissingKeys
	// those not found (in this work folder, the scanned folder's keys
	// folder, or given for this run).
	KeyIDs      []string `json:"keyIds"`
	MissingKeys []string `json:"missingKeys"`
}

// hasArchive: an archive was found, in a folder or elsewhere.
func (s RecoverySource) hasArchive() bool { return s.ArchiveDir != "" || s.location != nil }

// Recoverable says whether the source can be rebuilt, and if not why: under
// its own name, which may not be a reserved one (core.ReservedNameReason).
func (s RecoverySource) Recoverable() (bool, string) {
	if reason := core.ReservedNameReason(s.GivenName); reason != "" {
		return false, core.ToSprintf("its name is reserved (%s): restore its files under another name with `instance new from-backup --db … --data … --name <new name>`", reason)
	}
	switch {
	case len(s.Sets) > 0, s.hasArchive() && s.HasArchivePassword, s.LooseDB != "":
		return true, ""
	case s.hasArchive():
		return false, core.ToSprintf("its archive has no password file (%s, or a snapshot set's *%s): copy it with the archive", core.ResticPasswordFilename, core.SnapshotResticPasswordSuffix)
	}
	return false, "no full snapshot set, archive or chemCLI 0.2 backup"
}

// HasSchedule: its newest set records a backup schedule, which can be set
// up again. An instance of which only an archive is left may have one too:
// what the archive records is known once it is read (PrepareRecovery).
func (s RecoverySource) HasSchedule() bool {
	return s.Schedule.Any() || (len(s.Sets) == 0 && s.hasArchive() && s.HasArchivePassword)
}

// HasBackupsToCopy: there are snapshot sets, or an archive folder, that
// can be copied into the new instance.
func (s RecoverySource) HasBackupsToCopy() bool {
	return s.SetsDir != "" || (s.ArchiveDir != "" && s.ArchiveLocation == "")
}

// KeepsArchiveAt: its archives are at a bucket or server, where the new
// instance can go on using them instead of copying.
func (s RecoverySource) KeepsArchiveAt() bool { return s.ArchiveLocation != "" }

// Describe is the source in one line, as the recovery lists it.
func (s RecoverySource) Describe() string {
	var parts []string
	if n := len(s.Sets); n > 0 {
		parts = append(parts, core.ToSprintf("%d full snapshot(s), newest %s", n, s.Sets[0].Time.Format("2006-01-02 15:04")))
	}
	if s.hasArchive() {
		archive := "an archive"
		if n := len(s.archives); n > 0 {
			archive = core.ToSprintf("%d archive(s), newest %s", n, s.archives[0].Time.Format("2006-01-02 15:04"))
		}
		if s.ArchiveLocation != "" {
			archive += " at " + s.ArchiveLocation
		}
		if !s.HasArchivePassword {
			archive += " (no password file)"
		}
		parts = append(parts, archive)
	}
	if s.LooseDB != "" {
		parts = append(parts, "a chemCLI 0.2 backup of "+s.LooseTime.Format("2006-01-02 15:04"))
	}
	if s.Address != "" {
		parts = append(parts, "at "+s.Address)
	}
	if s.Schedule.Any() {
		parts = append(parts, "with a backup schedule")
	}
	if len(s.KeyIDs) > 0 {
		encrypted := "encrypted (key " + strings.Join(s.KeyIDs, ", ") + ")"
		if len(s.MissingKeys) > 0 {
			encrypted += ", key " + strings.Join(s.MissingKeys, ", ") + " not found"
		}
		parts = append(parts, encrypted)
	}
	label := s.GivenName
	if s.Retired {
		label += " (retired)"
	}
	return core.ToSprintf("%s (%s): %s", label, s.Internal, strings.Join(parts, "; "))
}

// Seams of a recovery from an archive; tests replace them.
var (
	recoveryArchives     = func(repo backup.ResticRepo) ([]backup.ResticSnapshotInfo, error) { return repo.Snapshots() }
	recoveryArchivesAt   = backup.ArchivesAt
	recoveryArchiveToSet = backup.ArchiveToSet
)

// generatedSuffix matches the suffix GetNewUniqueID gives an internal name.
var generatedSuffix = regexp.MustCompile(`-[0-9a-f]{8}$`)

// recoveryConfigName is what a copied chem_orc.yml (or chemCLI 0.2's
// chem_cli.yml) says of an internal name: its given name and address.
type recoveryConfigName struct{ given, address string }

// recoveryConfigNames reads the configuration files in the scanned folder
// (a whole copied work folder has one): internal name -> given name and
// address.
func recoveryConfigNames(folder string) map[string]recoveryConfigName {
	names := map[string]recoveryConfigName{}
	for _, file := range []string{core.DefaultConfigFilepath, core.ChemCLI02ConfigFilename} {
		conf, err := core.ReadYAML(filepath.Join(folder, file))
		if err != nil {
			continue
		}
		for given := range conf.GetStringMap(core.InstancesWord) {
			internal := conf.GetString(core.JoinKey(core.InstancesWord, given, "name"))
			if internal != "" {
				if _, seen := names[internal]; !seen {
					names[internal] = recoveryConfigName{given, conf.GetString(core.JoinKey(core.InstancesWord, given, "accessaddress"))}
				}
			}
		}
	}
	return names
}

// recoveryCandidateDirs are the folders a scan looks in: the folder itself,
// each folder in it, and each in its instances/ (hidden ones left out).
func recoveryCandidateDirs(folder string) []string {
	dirs := []string{folder}
	for _, parent := range []string{folder, filepath.Join(folder, core.InstancesWord)} {
		entries, err := os.ReadDir(parent)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() && !strings.HasPrefix(e.Name(), ".") && !(parent == folder && (e.Name() == core.InstancesWord || e.Name() == core.BackupKeysFolder)) {
				dirs = append(dirs, filepath.Join(parent, e.Name()))
			}
		}
	}
	return dirs
}

// setOwners are the internal names whose sets dir holds, read from the
// settings files (SnapshotSettingsSuffix) of its plain full sets and from
// the manifests (BackupManifestSuffix) of its encrypted ones, which need
// no key.
func setOwners(dir string) []string {
	seen := map[string]bool{}
	var owners []string
	add := func(name, file string) {
		if name != "" && !seen[name] && strings.HasPrefix(filepath.Base(file), name+"-") {
			seen[name] = true
			owners = append(owners, name)
		}
	}
	matches, _ := filepath.Glob(filepath.Join(dir, "*"+core.SnapshotSettingsSuffix))
	for _, m := range matches {
		if settings, err := backup.ReadSettingsFile(m); err == nil {
			name, _ := settings["name"].(string)
			add(name, m)
		}
	}
	manifests, _ := filepath.Glob(filepath.Join(dir, "*"+core.BackupManifestSuffix))
	for _, m := range manifests {
		if manifest, err := backup.ReadManifest(m); err == nil {
			add(backup.ManifestOwner(m, manifest), m)
		}
	}
	return owners
}

// newestLoosePair is the newest chemCLI 0.2 dump and data archive in dir
// (takeover.ChemCLIBackupRegexp: backup[-<stamp>].sql.gz and .data.tar.gz of one
// name), with its time: the stamp, else the newer file's time.
func newestLoosePair(dir string) (db, data string, at time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", "", at
	}
	type pair struct {
		db, data string
		at       time.Time
	}
	pairs := map[string]*pair{}
	for _, e := range entries {
		m := takeover.ChemCLIBackupRegexp.FindStringSubmatch(e.Name())
		if m == nil || !e.Type().IsRegular() {
			continue
		}
		p := pairs[m[1]]
		if p == nil {
			p = &pair{}
			pairs[m[1]] = p
		}
		path := filepath.Join(dir, e.Name())
		if m[2] == core.SnapshotDBSuffix {
			p.db = path
		} else {
			p.data = path
		}
		t, errStamp := time.ParseInLocation(core.FileStampLayout, m[1], time.Local)
		if info, errInfo := e.Info(); errStamp != nil && errInfo == nil && info.ModTime().After(p.at) {
			t = info.ModTime()
		}
		if t.After(p.at) {
			p.at = t
		}
	}
	for _, p := range pairs {
		if p.db != "" && p.data != "" && p.at.After(at) {
			db, data, at = p.db, p.data, p.at
		}
	}
	return db, data, at
}

// ScanForRecovery lists the instances whose backups are in folder: full
// snapshot sets (instances/*/backup of a copied work folder, a removed
// instance's kept folder, or a set's files directly in the folder),
// restic repositories (instances/*/archive, with restic-password.txt or a
// set's copy of it) and chemCLI 0.2's loose backup.sql.gz and
// backup.data.tar.gz. Each instance once, by its internal name; sorted by
// given name. Nothing is changed.
func ScanForRecovery(folder string) ([]RecoverySource, error) {
	abs, err := filepath.Abs(folder)
	if err != nil {
		return nil, err
	}
	if !core.ExistingDir(abs) {
		return nil, core.ToError("%s is not a folder", folder)
	}
	names := recoveryConfigNames(abs)
	// a copied work folder brings its backup keys (BackupKeysFolder)
	if keys := filepath.Join(abs, core.BackupKeysFolder); core.ExistingDir(keys) {
		backup.AddKeyFolder(keys)
		core.LogDecision("", "backup key").Str("choice", "scanned folder").Str("folder", keys).
			Msgf("The backup keys in %s are used for this recovery.", keys)
	}
	found := map[string]*RecoverySource{}
	get := func(internal string) *RecoverySource {
		if found[internal] == nil {
			found[internal] = &RecoverySource{Internal: internal}
		}
		return found[internal]
	}
	for _, dir := range recoveryCandidateDirs(abs) {
		// the folder's own name, without a removed instance's mark, is the
		// internal name of its archive and loose files
		base, _, _ := strings.Cut(filepath.Base(dir), core.RemovedFolderInfix)
		for _, setsDir := range []string{filepath.Join(dir, core.InstanceBackupFolder), dir} {
			for _, internal := range setOwners(setsDir) {
				sets, err := backup.SnapshotsIn(setsDir, internal)
				if err != nil {
					core.LogWarn(err, "Could not list the snapshot sets in %s", setsDir)
					continue
				}
				var full []backup.SnapshotInfo
				for _, s := range sets {
					if s.Full {
						full = append(full, s)
					}
				}
				src := get(internal)
				if len(full) > 0 && (len(src.Sets) == 0 || full[0].Time.After(src.Sets[0].Time)) {
					src.SetsDir, src.Sets = setsDir, full
				}
			}
		}
		archive := filepath.Join(dir, core.InstanceArchiveFolder)
		if location, ok := backup.ArchiveFolderRepo(archive); ok {
			src := get(base)
			if src.ArchiveDir == "" {
				src.ArchiveDir = archive
				if location != nil {
					src.location, src.ArchiveLocation = location, location.Location
				}
				if pass, err := backup.ReadArchivePasswordFile(filepath.Join(archive, core.ResticPasswordFilename)); err == nil && pass != "" {
					src.archivePassword = pass
				}
			}
		}
		for _, looseDir := range []string{dir, filepath.Join(dir, filepath.FromSlash(core.ChemCLIBackupFolder))} {
			if db, data, at := newestLoosePair(looseDir); db != "" {
				if src := get(base); src.LooseDB == "" || at.After(src.LooseTime) {
					src.LooseDB, src.LooseData, src.LooseTime = db, data, at
				}
			}
		}
	}

	var sources []RecoverySource
	for internal, src := range found {
		if ok, _ := src.Recoverable(); !ok && src.ArchiveDir == "" {
			continue
		}
		src.GivenName = internal
		if n, ok := names[internal]; ok && n.given != "" {
			src.GivenName, src.Address = n.given, n.address
		} else if generatedSuffix.MatchString(internal) {
			src.GivenName = generatedSuffix.ReplaceAllString(internal, "")
		}
		keyIDs := map[string]bool{}
		for _, s := range src.Sets {
			if s.Encrypted && s.KeyID != "" && !keyIDs[s.KeyID] {
				keyIDs[s.KeyID] = true
				src.KeyIDs = append(src.KeyIDs, s.KeyID)
				if !backup.HaveKey(s.KeyID) {
					src.MissingKeys = append(src.MissingKeys, s.KeyID)
				}
			}
		}
		if len(src.Sets) > 0 {
			set := backup.SnapshotSetIn(src.SetsDir, src.Sets[0])
			if settings, err := backup.ReadSettingsFile(set.Settings); err == nil {
				if address, _ := settings["accessaddress"].(string); address != "" {
					src.Address = address
				}
				src.Schedule = backup.ScheduleFromRecord(settings[core.BackupScheduleKey])
				_, src.Retired = settings["retired"]
			}
			// the archive's password: a set's copy when the archive has none
			for _, s := range src.Sets {
				if src.archivePassword != "" || s.ResticPasswordFile == "" {
					continue
				}
				if pass, err := backup.ReadArchivePasswordFile(filepath.Join(src.SetsDir, s.ResticPasswordFile)); err == nil {
					src.archivePassword = pass
				}
			}
		}
		src.Retired = src.Retired || strings.HasPrefix(src.GivenName, core.RetiredPrefix)
		src.HasArchivePassword = src.archivePassword != ""
		sources = append(sources, *src)
	}
	sort.Slice(sources, func(i, j int) bool { return sources[i].GivenName < sources[j].GivenName })
	core.LogDecision("", "recovery scan").Str("folder", abs).Int("found", len(sources)).
		Msgf("Found the backups of %d instance(s) in %s.", len(sources), abs)
	return sources, nil
}

// RecoverySourcesAt lists the instances whose archives are at a location (a
// bucket, a server): what a recovery needs when nothing else survived. An
// instance that was replaced left archives under each internal name it had;
// they count as one, by its given name. Nothing is changed there.
func RecoverySourcesAt(l backup.ArchiveLocation, password string) ([]RecoverySource, error) {
	repo, byInstance, err := recoveryArchivesAt(l, password)
	if err != nil {
		return nil, err
	}
	byName := map[string]*RecoverySource{}
	for internal, archives := range byInstance {
		if err := core.NamePartValidate(internal); err != nil {
			core.LogDecision("", "recovery scan").Str("choice", "skip").Str("instance", internal).Err(err).
				Msg("An archive names an instance that can't be a folder name; it is left out")
			continue
		}
		given := generatedSuffix.ReplaceAllString(internal, "")
		src := byName[given]
		if src == nil {
			src = &RecoverySource{GivenName: given, ArchiveLocation: l.Location, location: repo.Location, HasArchivePassword: true,
				archivePassword: password, Retired: strings.HasPrefix(given, core.RetiredPrefix)}
			byName[given] = src
		}
		if len(src.archives) == 0 || archives[0].Time.After(src.archives[0].Time) {
			src.Internal = internal
		}
		src.archives = append(src.archives, archives...)
		sort.Slice(src.archives, func(i, j int) bool { return src.archives[i].Time.After(src.archives[j].Time) })
	}
	sources := make([]RecoverySource, 0, len(byName))
	for _, src := range byName {
		sources = append(sources, *src)
	}
	sort.Slice(sources, func(i, j int) bool { return sources[i].GivenName < sources[j].GivenName })
	core.LogDecision("", "recovery scan").Str("location", l.Location).Int("found", len(sources)).
		Msgf("Found the archives of %d instance(s) at %s.", len(sources), l.Location)
	return sources, nil
}

// PreparedRecovery is what a recovery restores an instance from: the files
// of a full set (one made from the archive when no set survived), or
// chemCLI 0.2's loose files; Cleanup removes a set made for it.
type PreparedRecovery struct {
	Source     RecoverySource
	From       string
	Set        backup.SnapshotSet
	DB, Data   string
	Settings   map[string]any
	ELNVersion string
	cleanup    func()
}

// Cleanup removes what PrepareRecovery made (a set from the archive).
func (p PreparedRecovery) Cleanup() {
	if p.cleanup != nil {
		p.cleanup()
	}
}

// PrepareRecovery chooses what src is rebuilt from: its full set of stamp
// ("" the newest); without a set, its newest archive, turned into a full
// set in a staging folder of the work folder (as a restore from an archive
// does: backup.ArchiveToSet); without either, chemCLI 0.2's loose files.
// Each choice is a decision line.
func PrepareRecovery(src RecoverySource, stamp string) (p PreparedRecovery, err error) {
	p.Source = src
	decide := func() *zerolog.Event { return core.LogDecision(src.GivenName, "recover from") }
	switch {
	case len(src.Sets) > 0:
		chosen := src.Sets[0]
		reason := "the newest full snapshot"
		if stamp != "" {
			found := false
			for _, s := range src.Sets {
				if s.TimestampStr == stamp {
					chosen, found, reason = s, true, "chosen"
				}
			}
			if !found {
				return p, core.ToError("%s has no full snapshot %s", src.GivenName, stamp)
			}
		}
		p.Set = backup.SnapshotSetIn(src.SetsDir, chosen)
		// an encrypted set needs its key, before anything is made
		if err := backup.RequireKeys(p.Set.DB, p.Set.Data, p.Set.Folder, p.Set.Settings, p.Set.Secrets, p.Set.Compose); err != nil {
			return p, err
		}
		if err := backup.VerifyEncryptedFiles(p.Set.DB, p.Set.Data, p.Set.Folder, p.Set.Settings, p.Set.Secrets, p.Set.Compose); err != nil {
			return p, err
		}
		p.From, p.ELNVersion = "snapshot "+chosen.TimestampStr, chosen.ELNVersion
		decide().Str("choice", "snapshot").Str("stamp", chosen.TimestampStr).Str("reason", reason).
			Msgf("%s is rebuilt from its snapshot %s (taken %s).", src.GivenName, chosen.TimestampStr, chosen.Time.Format("2006-01-02 15:04"))
	case src.hasArchive() && src.HasArchivePassword:
		repo := backup.ResticRepo{Label: src.GivenName, Dir: src.ArchiveDir, Password: src.archivePassword, Location: src.location, ReadOnly: true}
		if core.DryRun() {
			core.LogInfo("[DRY-RUN] would turn the newest archive of %s into a snapshot set and rebuild it from that", src.GivenName)
			p.From = "its newest archive"
			return p, nil
		}
		archives := src.archives
		if archives == nil {
			if archives, err = recoveryArchives(repo); err != nil {
				return p, core.ToError("cannot read the archive of %s: %w", src.GivenName, err)
			}
		}
		if len(archives) == 0 {
			return p, core.ToError("the archive of %s holds no snapshot", src.GivenName)
		}
		if err := core.NamePartValidate(src.Internal); err != nil {
			return p, core.ToError("the archive of %s names no usable folder: %w", src.GivenName, err)
		}
		staging := core.WorkDir.Join(core.InstancesWord, ".recover-"+src.Internal).String()
		p.cleanup = func() {
			if err := os.RemoveAll(staging); err != nil {
				core.LogWarn(err, "Could not remove %s; remove it by hand", staging)
			}
		}
		decide().Str("choice", "archive").Str("archive", archives[0].ID).Str("reason", "no full snapshot set survived").
			Msgf("%s has no full snapshot set: it is rebuilt from its newest archive (%s), turned into a set first.", src.GivenName, archives[0].Time.Format("2006-01-02 15:04"))
		stamp, err := recoveryArchiveToSet(repo, archives[0].ID, backup.ArchiveSetTarget{Dir: staging, Internal: src.Internal, Version: "unknown"})
		if err != nil {
			p.Cleanup()
			return p, core.ToError("cannot turn the archive of %s into a snapshot set: %w", src.GivenName, err)
		}
		sets, err := backup.SnapshotsIn(staging, src.Internal)
		if err != nil || len(sets) == 0 || !sets[0].Full {
			p.Cleanup()
			return p, core.ToError("the set made from the archive of %s is not complete", src.GivenName)
		}
		p.Set = backup.SnapshotSetIn(staging, sets[0])
		p.From, p.ELNVersion = "archive "+archives[0].ID[:min(8, len(archives[0].ID))]+" (as snapshot "+stamp+")", sets[0].ELNVersion
	case src.LooseDB != "":
		p.DB, p.Data, p.From = src.LooseDB, src.LooseData, "chemCLI 0.2 backup of "+src.LooseTime.Format("2006-01-02 15:04")
		decide().Str("choice", "chemCLI 0.2 backup").Str("file", filepath.Base(src.LooseDB)).Str("reason", "no snapshot set or archive").
			Msgf("%s is rebuilt from chemCLI 0.2's backup files (%s).", src.GivenName, filepath.Dir(src.LooseDB))
		return p, nil
	default:
		_, why := src.Recoverable()
		return p, core.ToError("%s can't be recovered: %s", src.GivenName, why)
	}
	p.DB, p.Data = p.Set.DB, p.Set.Data
	if p.Set.Settings != "" {
		if p.Settings, err = backup.ReadSettingsFile(p.Set.Settings); err != nil {
			p.Cleanup()
			return p, err
		}
	}
	if address, _ := p.Settings["accessaddress"].(string); address != "" {
		p.Source.Address = address
	}
	if p.Settings != nil {
		p.Source.Schedule = backup.ScheduleFromRecord(p.Settings[core.BackupScheduleKey])
	}
	return p, nil
}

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
	details := map[string]string{
		"givenName":     givenName,
		"name":          internal,
		"accessAddress": address,
		"use":           core.ComposeEmbedded,
	}
	if p.Set.DB != "" {
		details[DetailComposeArchive] = p.Set.Compose
		details["secrets"] = p.Set.Secrets
		details[DetailSettings] = p.Set.Settings
	}
	if p.ELNVersion != "" && p.ELNVersion != "unknown" {
		details[DetailELNVersion] = p.ELNVersion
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
	res.Internal, res.Address = internal, details["accessAddress"]

	if opts.CopyBackups && (src.SetsDir != "" || src.hasArchive()) {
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
			if err := backup.SetBackupSchedule(givenName, src.Schedule); err != nil {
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
		re := backup.SnapshotFileRegexp(src.Internal)
		for _, e := range entries {
			if !e.Type().IsRegular() || !re.MatchString(e.Name()) {
				continue
			}
			to := filepath.Join(dest, internal+strings.TrimPrefix(e.Name(), src.Internal))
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
	if src.location != nil {
		if err := backup.KeepArchiveLocation(givenName, internal, *src.location, src.archivePassword); err != nil {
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
		if err := core.CallVirtualizer([]string{"run", "--rm", "-v", from + ":/from:ro", "-v", to + ":/to", core.ImageBusybox, "cp", "-a", "/from/.", "/to/"}); err != nil {
			return core.ToError("could not copy the archive: %w", err)
		}
		core.ClaimFolderContents(dest)
		if src.archivePassword != "" && !core.ExistingFile(filepath.Join(dest, core.ResticPasswordFilename)) {
			if err := backup.WriteArchivePasswordFile(dest, src.archivePassword); err != nil {
				return core.ToError("could not keep the archive password with the archive: %w", err)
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

// StillMissingKeys are the backup keys the chosen sources need that this
// work folder has not got (after any key file was added).
func StillMissingKeys(chosen []RecoverySource) []string {
	var missing []string
	for _, s := range chosen {
		for _, id := range s.MissingKeys {
			if !backup.HaveKey(id) && !slices.Contains(missing, id) {
				missing = append(missing, id)
			}
		}
	}
	return missing
}
