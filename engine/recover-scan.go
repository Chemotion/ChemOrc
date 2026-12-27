package engine

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/Chemotion/chemOrc/engine/takeover"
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
	// setsInternal is the internal name the files of Sets start with when
	// that is not Internal (the sets of an older name, mergeSource).
	setsInternal string
	// archiveNewer: the sets are of an older instance of this name, and the
	// archive is the newer one's
	archiveNewer bool
	// ArchiveDir is its restic repository; HasArchivePassword tells
	// whether its password was found (in a credentials file given for the
	// run, or the scanned folder's own).
	ArchiveDir         string `json:"archiveDir"`
	HasArchivePassword bool   `json:"hasArchivePassword"`
	archivePassword    string
	// ArchiveLocation is where the archives are when that is not
	// ArchiveDir: named by a file in it, or given (RecoverySourcesAt, which
	// also lists the archives).
	ArchiveLocation string `json:"archiveLocation"`
	location        *backup.RemotePlace
	archives        []backup.ResticSnapshotInfo
	// SnapshotLocation is the remote place of its snapshots that a recovery
	// was given (RecoverySourcesAtSnapshots), RemoteSets the sets there,
	// newest first.
	SnapshotLocation string             `json:"snapshotLocation"`
	RemoteSets       []backup.RemoteSet `json:"remoteSets"`
	snapLocation     *backup.RemotePlace
	snapRepo         backup.ResticRepo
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

// setsOwner is the internal name the files of its sets start with.
func (s RecoverySource) setsOwner() string {
	if s.setsInternal != "" {
		return s.setsInternal
	}
	return s.Internal
}

// hasArchive: an archive was found, in a folder or elsewhere.
func (s RecoverySource) hasArchive() bool { return s.ArchiveDir != "" || s.location != nil }

// ArchiveFirst: without a chosen set it is rebuilt from its newest archive,
// though it has sets: they are of an older instance of its name.
func (s RecoverySource) ArchiveFirst() bool { return s.archiveNewer }

// NeededKeys are the backup keys not found that a rebuild from the set of
// stamp ("" what it is rebuilt from by itself) needs.
func (s RecoverySource) NeededKeys(stamp string) []string {
	if stamp == "" && s.archiveNewer {
		return nil // an archive is not encrypted with them
	}
	return s.MissingKeys
}

// hasRemoteSets: full snapshot sets were found at a remote place.
func (s RecoverySource) hasRemoteSets() bool {
	return slices.ContainsFunc(s.RemoteSets, func(r backup.RemoteSet) bool { return r.Full })
}

// Recoverable says whether the source can be rebuilt, and if not why: under
// its own name, which may not be a reserved one (core.ReservedNameReason).
func (s RecoverySource) Recoverable() (bool, string) {
	if reason := core.ReservedNameReason(s.GivenName); reason != "" {
		return false, core.ToSprintf("its name is reserved (%s): restore its files under another name with `instance new from-backup --db … --data … --name <new name>`", reason)
	}
	switch {
	case len(s.Sets) > 0, s.hasArchive() && s.HasArchivePassword, s.hasRemoteSets() && s.HasArchivePassword, s.LooseDB != "":
		return true, ""
	case s.hasArchive():
		return false, core.ToSprintf("the password of its archive was not found: give a copy of the %s of the installation that made it", core.CredentialsFilename)
	}
	return false, "no full snapshot set, archive or chemCLI 0.2 backup"
}

// HasSchedule: its newest set records a backup schedule, which can be set
// up again. An instance of which only an archive, or only snapshots at a
// remote place, are left may have one too: what they record is known once
// they are read (PrepareRecovery).
func (s RecoverySource) HasSchedule() bool {
	return s.Schedule.Any() || (len(s.Sets) == 0 && (s.hasArchive() || s.hasRemoteSets()) && s.HasArchivePassword)
}

// HasBackupsToCopy: there are snapshot sets, or an archive folder, that
// can be copied into the new instance.
func (s RecoverySource) HasBackupsToCopy() bool {
	return s.SetsDir != "" || (s.ArchiveDir != "" && s.ArchiveLocation == "")
}

// KeepsArchiveAt: its archives or snapshots are at a bucket or server,
// where the new instance can go on using them instead of copying.
func (s RecoverySource) KeepsArchiveAt() bool {
	return s.ArchiveLocation != "" || s.SnapshotLocation != ""
}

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
			archive += " (no password)"
		}
		parts = append(parts, archive)
	}
	if n := len(s.RemoteSets); n > 0 {
		parts = append(parts, core.ToSprintf("%d snapshot(s) at %s, newest %s", n, s.SnapshotLocation, s.RemoteSets[0].Time.Format("2006-01-02 15:04")))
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
	recoveryRemoteSetsAt = backup.RemoteSetsAt
	recoveryFetchSet     = backup.FetchSetInto
)

// generatedSuffix matches the suffix GetNewUniqueID gives an internal name.
var generatedSuffix = regexp.MustCompile(`-[0-9a-f]{8}$`)

// recoveryConfigName is what a copied chem_orc.yml (or chemCLI 0.2's
// chem_cli.yml) says of an internal name: its given name and address, and
// the folders chosen for its backups, by kind.
type recoveryConfigName struct {
	given, address string
	folders        map[string]string
}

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
					names[internal] = recoveryConfigName{given, conf.GetString(core.JoinKey(core.InstancesWord, given, "accessaddress")),
						conf.GetStringMapString(core.JoinKey(core.InstancesWord, given, core.BackupFoldersKey))}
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
			if e.IsDir() && !strings.HasPrefix(e.Name(), ".") && !(parent == folder && e.Name() == core.InstancesWord) {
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
// restic repositories (instances/*/archive, opened with the password in a
// credentials file given for the run or the scanned folder's own
// core.CredentialsFilename) and chemCLI 0.2's loose backup.sql.gz and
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
	scanOwnCredentials(abs)
	found := map[string]*RecoverySource{}
	get := func(internal string) *RecoverySource {
		if found[internal] == nil {
			found[internal] = &RecoverySource{Internal: internal}
		}
		return found[internal]
	}
	candidates := recoveryCandidateDirs(abs)
	claimed := map[string]bool{}
	scanCandidateDirs(candidates, claimed, get)
	scanChosenFolders(names, claimed, get)
	// a folder that is a restic repository itself (an archive folder chosen
	// for an instance, scanned directly) is named by its snapshots
	for _, dir := range candidates {
		if !claimed[dir] {
			scanRepositoryFolder(dir, get)
		}
	}

	var sources []RecoverySource
	for internal, src := range found {
		if ok, _ := src.Recoverable(); !ok && !src.hasArchive() {
			continue
		}
		completeScanned(src, internal, names)
		sources = append(sources, *src)
	}
	sources = mergeSameName(sources)
	slices.SortFunc(sources, func(a, b RecoverySource) int { return strings.Compare(a.GivenName, b.GivenName) })
	core.LogDecision("", "recovery scan").Str("folder", abs).Int("found", len(sources)).
		Msgf("Found the backups of %d instance(s) in %s.", len(sources), abs)
	return sources, nil
}

// newestBackup is the time of the newest backup a source found by a scan
// has: a set, an archive listed, or a loose dump.
func (s RecoverySource) newestBackup() time.Time {
	newest := s.LooseTime
	if len(s.Sets) > 0 && s.Sets[0].Time.After(newest) {
		newest = s.Sets[0].Time
	}
	if len(s.archives) > 0 && s.archives[0].Time.After(newest) {
		newest = s.archives[0].Time
	} else if len(s.archives) == 0 && s.ArchiveDir != "" {
		// an archive folder whose archives were not listed: the time of its
		// newest archive it records, or when it last changed
		if at := backup.ArchiveFolderTime(s.ArchiveDir); at.After(newest) {
			newest = at
		}
	}
	return newest
}

// mergeSameName makes one source of the sources a scan found under several
// internal names of one given name (an instance that was replaced left
// backups under each name it had), as RecoverySourcesAt does: the newest
// one is the source, with its internal name; the archives of one
// repository are combined, and what it lacks (sets, an archive, loose
// dumps) is taken from the others, newest first.
func mergeSameName(sources []RecoverySource) []RecoverySource {
	slices.SortStableFunc(sources, func(a, b RecoverySource) int {
		if c := strings.Compare(a.GivenName, b.GivenName); c != 0 {
			return c
		}
		if c := b.newestBackup().Compare(a.newestBackup()); c != 0 {
			return c
		}
		return strings.Compare(b.Internal, a.Internal)
	})
	var merged []RecoverySource
	for _, src := range sources {
		if n := len(merged); n == 0 || merged[n-1].GivenName != src.GivenName {
			merged = append(merged, src)
			continue
		}
		into := &merged[len(merged)-1]
		mergeSource(into, src)
		core.LogDecision(into.GivenName, "recovery scan").Str("choice", "merged").Str("internal", into.Internal).Str("other", src.Internal).
			Msgf("The backups of %s under %s and %s are of one instance; offered as one, with the newest name %s.", into.GivenName, into.Internal, src.Internal, into.Internal)
	}
	return merged
}

// mergeSource adds to into (the newer) what other, an older source of the
// same given name, has and into lacks. Sets taken keep the internal name
// their files start with, and bring the keys they need (only theirs: the
// keys of sets not used are not asked for).
func mergeSource(into *RecoverySource, other RecoverySource) {
	if len(into.Sets) == 0 && len(other.Sets) > 0 {
		into.SetsDir, into.Sets, into.Schedule = other.SetsDir, other.Sets, other.Schedule
		into.setsInternal = other.setsOwner()
		into.archiveNewer = into.hasArchive() && into.HasArchivePassword
		into.KeyIDs, into.MissingKeys = slices.Clone(other.KeyIDs), slices.Clone(other.MissingKeys)
		if into.Address == "" {
			into.Address = other.Address
		}
		core.LogDecision(into.GivenName, "recovery scan").Str("choice", "older sets").Str("internal", into.Internal).Str("sets", into.setsInternal).
			Msgf("%s has no snapshot sets under %s; the ones under %s are used.", into.GivenName, into.Internal, into.setsInternal)
	}
	switch {
	case !into.hasArchive() && other.hasArchive():
		into.ArchiveDir, into.ArchiveLocation, into.location = other.ArchiveDir, other.ArchiveLocation, other.location
		into.archivePassword, into.archives = other.archivePassword, other.archives
	case into.ArchiveDir != "" && into.ArchiveDir == other.ArchiveDir:
		for _, a := range other.archives {
			if !slices.ContainsFunc(into.archives, func(b backup.ResticSnapshotInfo) bool { return b.ID == a.ID }) {
				into.archives = append(into.archives, a)
			}
		}
		slices.SortFunc(into.archives, func(a, b backup.ResticSnapshotInfo) int { return b.Time.Compare(a.Time) })
		if into.archivePassword == "" {
			into.archivePassword = other.archivePassword
		}
	}
	if into.LooseDB == "" && other.LooseDB != "" {
		into.LooseDB, into.LooseData, into.LooseTime = other.LooseDB, other.LooseData, other.LooseTime
	}
	into.HasArchivePassword = into.archivePassword != ""
}

// scanOwnCredentials: a copied work folder brings its credentials file, the
// archive passwords, remote places and backup keys of its instances; it is
// added for the run.
func scanOwnCredentials(abs string) {
	if own := filepath.Join(abs, core.CredentialsFilename); core.ExistingFile(own) {
		if _, err := backup.AddCredentialsFile(own); err != nil {
			core.LogWarn(err, "The credentials file of the scanned folder can't be used")
		}
	}
}

// scanSets notes the newest full snapshot sets of each instance in setsDir.
func scanSets(setsDir string, get func(internal string) *RecoverySource) {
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

// scanArchive: archive is the archive folder of the instance base, whose
// credentials are those of the folder credsDir (scannedCredentials).
func scanArchive(archive, base, credsDir string, get func(internal string) *RecoverySource) {
	creds := scannedCredentials(credsDir)
	var place *core.CredentialsPlace
	if p, ok := creds.Places[core.BackupKindArchive]; ok {
		place = &p
	}
	if location, ok := backup.ArchiveFolderRepo(archive, place); ok {
		src := get(base)
		if src.ArchiveDir == "" && src.location == nil {
			if core.ExistingDir(archive) {
				src.ArchiveDir = archive
			}
			if location != nil {
				src.location, src.ArchiveLocation = location, location.Location
			}
			src.archivePassword = creds.ArchivePassword
		}
	}
}

// scanCandidateDirs looks in each instance folder found for its sets, its
// archive folder (marked in claimed) and loose files.
func scanCandidateDirs(candidates []string, claimed map[string]bool, get func(internal string) *RecoverySource) {
	for _, dir := range candidates {
		// the folder's own name, without a removed instance's mark, is the
		// internal name of its archive and loose files
		base, _, _ := strings.Cut(filepath.Base(dir), core.RemovedFolderInfix)
		for _, setsDir := range []string{filepath.Join(dir, core.InstanceBackupFolder), dir} {
			scanSets(setsDir, get)
		}
		claimed[filepath.Join(dir, core.InstanceArchiveFolder)] = true
		scanArchive(filepath.Join(dir, core.InstanceArchiveFolder), base, dir, get)
		for _, looseDir := range []string{dir, filepath.Join(dir, filepath.FromSlash(core.ChemCLIBackupFolder))} {
			if db, data, at := newestLoosePair(looseDir); db != "" {
				if src := get(base); src.LooseDB == "" || at.After(src.LooseTime) {
					src.LooseDB, src.LooseData, src.LooseTime = db, data, at
				}
			}
		}
	}
}

// scanChosenFolders looks in the folders the copied chem_orc.yml chose for
// the backups, wherever they are (another disk, a network mount); an
// archive folder found is marked in claimed.
func scanChosenFolders(names map[string]recoveryConfigName, claimed map[string]bool, get func(internal string) *RecoverySource) {
	for internal, n := range names {
		if folder := n.folders[core.BackupKindSnapshot]; folder != "" && core.ExistingDir(folder) {
			scanSets(folder, get)
		}
		if folder := n.folders[core.BackupKindArchive]; folder != "" && core.ExistingDir(folder) {
			claimed[folder] = true
			scanArchive(folder, internal, internal, get)
		}
		if len(n.folders) > 0 {
			core.LogDecision(n.given, "recovery scan").Str("snapshots", n.folders[core.BackupKindSnapshot]).Str("archives", n.folders[core.BackupKindArchive]).
				Msgf("Looked for the backups of %s in the folders chosen for them too.", n.given)
		}
	}
}

// completeScanned fills in what is shown of a source found by a scan: its
// given name and address, the keys its sets need, and what its newest set's
// settings say (address, schedule, retired).
func completeScanned(src *RecoverySource, internal string, names map[string]recoveryConfigName) {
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
	}
	src.Retired = src.Retired || strings.HasPrefix(src.GivenName, core.RetiredPrefix)
	src.HasArchivePassword = src.archivePassword != ""
}

// scanRepositoryFolder: dir is a restic repository (it holds config and
// keys) that no instance's folder named. Its snapshots say whose archives
// they are (the host they were taken as), and the archive passwords of the
// credentials files given for the run and of this work folder's own, kept
// ones included, are tried for it. Each instance found there is offered
// with the folder as its archive; none when no password opens it.
func scanRepositoryFolder(dir string, get func(internal string) *RecoverySource) {
	if !core.ExistingFile(filepath.Join(dir, "config")) || !core.ExistingDir(filepath.Join(dir, "keys")) {
		return
	}
	passwords := backup.GivenArchivePasswords()
	for _, password := range passwords {
		archives, err := recoveryArchives(backup.ResticRepo{Label: filepath.Base(dir), Dir: dir, Password: password, ReadOnly: true})
		if err != nil {
			continue // not its password
		}
		byInstance := map[string][]backup.ResticSnapshotInfo{}
		for _, a := range archives {
			if name, ok := strings.CutPrefix(a.Hostname, core.ArchiveHostPrefix); ok && !slices.Contains(a.Tags, core.RemoteSnapshotTag) && core.NamePartValidate(name) == nil {
				byInstance[name] = append(byInstance[name], a)
			}
		}
		for internal, list := range byInstance {
			src := get(internal)
			if src.ArchiveDir != "" || src.location != nil {
				continue
			}
			slices.SortFunc(list, func(a, b backup.ResticSnapshotInfo) int { return b.Time.Compare(a.Time) })
			src.ArchiveDir, src.archivePassword, src.archives = dir, password, list
			core.LogDecision(internal, "recovery scan").Str("archives", dir).Str("reason", "the folder is a repository that a known password opens").
				Msgf("Found the archives of %s in %s, itself a restic repository.", internal, dir)
		}
		return
	}
	if len(passwords) == 0 {
		core.LogDebug("%s looks like a restic repository, but no credentials file has an archive password to try", dir)
	}
}

// scannedCredentials is the entry of the scanned instance folder dir in the
// credentials files given for the run, or this work folder's own (where a
// removal keeps the entry of the backups it set aside): by the folder's own name (a removed
// instance's kept folder has one of its own), else by the instance's
// internal name.
func scannedCredentials(dir string) core.InstanceCredentials {
	if entry := backup.GivenCredentialsOf(filepath.Base(dir)); !entry.Empty() {
		return entry
	}
	base, _, _ := strings.Cut(filepath.Base(dir), core.RemovedFolderInfix)
	return backup.GivenCredentialsOf(base)
}

// RecoverySourcesAt lists the instances whose archives are at a location (a
// bucket, a server): what a recovery needs when nothing else survived.
// Nothing is changed there.
func RecoverySourcesAt(l backup.RemotePlace, password string) ([]RecoverySource, error) {
	repo, byInstance, err := recoveryArchivesAt(l, password)
	if err != nil {
		return nil, err
	}
	sources := sourcesByGivenName(byInstance, "An archive",
		func(a backup.ResticSnapshotInfo) time.Time { return a.Time },
		func(src *RecoverySource) *[]backup.ResticSnapshotInfo { return &src.archives })
	for i := range sources {
		src := &sources[i]
		src.ArchiveLocation, src.location, src.HasArchivePassword, src.archivePassword = l.Location, repo.Location, true, password
	}
	core.LogDecision("", "recovery scan").Str("location", l.Location).Int("found", len(sources)).
		Msgf("Found the archives of %d instance(s) at %s.", len(sources), l.Location)
	return sources, nil
}

// RecoverySourcesAtSnapshots lists the instances whose snapshots are at a
// remote snapshot place, as RecoverySourcesAt does for archives. Nothing is
// fetched yet.
func RecoverySourcesAtSnapshots(l backup.RemotePlace, password string) ([]RecoverySource, error) {
	repo, byInstance, err := recoveryRemoteSetsAt(l, password)
	if err != nil {
		return nil, err
	}
	sources := sourcesByGivenName(byInstance, "A snapshot set",
		func(s backup.RemoteSet) time.Time { return s.Time },
		func(src *RecoverySource) *[]backup.RemoteSet { return &src.RemoteSets })
	for i := range sources {
		src := &sources[i]
		src.SnapshotLocation, src.snapLocation, src.snapRepo, src.HasArchivePassword, src.archivePassword = l.Location, repo.Location, repo, true, password
	}
	core.LogDecision("", "recovery scan").Str("location", l.Location).Int("found", len(sources)).
		Msgf("Found the snapshots of %d instance(s) at %s.", len(sources), l.Location)
	return sources, nil
}

// sourcesByGivenName makes a source of every instance found at a remote
// place, sorted by name. An instance that was replaced left backups under
// each internal name it had; they count as one, by its given name, newest
// first. what names a backup in the log, at is its time, and of the
// source's list it belongs to.
func sourcesByGivenName[B any](byInstance map[string][]B, what string, at func(B) time.Time, of func(*RecoverySource) *[]B) []RecoverySource {
	byName := map[string]*RecoverySource{}
	for internal, found := range byInstance {
		if err := core.NamePartValidate(internal); err != nil {
			core.LogDecision("", "recovery scan").Str("choice", "skip").Str("instance", internal).Err(err).
				Msgf("%s names an instance that can't be a folder name; it is left out", what)
			continue
		}
		given := generatedSuffix.ReplaceAllString(internal, "")
		src := byName[given]
		if src == nil {
			src = &RecoverySource{GivenName: given, Retired: strings.HasPrefix(given, core.RetiredPrefix)}
			byName[given] = src
		}
		list := of(src)
		if len(*list) == 0 || at(found[0]).After(at((*list)[0])) {
			src.Internal = internal
		}
		*list = append(*list, found...)
		slices.SortFunc(*list, func(a, b B) int { return at(b).Compare(at(a)) })
	}
	sources := make([]RecoverySource, 0, len(byName))
	for _, src := range byName {
		sources = append(sources, *src)
	}
	slices.SortFunc(sources, func(a, b RecoverySource) int { return strings.Compare(a.GivenName, b.GivenName) })
	return sources
}
