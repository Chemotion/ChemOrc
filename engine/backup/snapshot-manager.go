package backup

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// SnapshotInfo is one snapshot set of an instance, as listed: the names of
// its files (see SnapshotSet), whether it is full (restorable) and whether
// the retention keeps it.
type SnapshotInfo struct {
	TimestampStr string    `json:"timestampStr"`
	Time         time.Time `json:"time"`
	DBFile       string    `json:"dbFile,omitempty"`
	DataFile     string    `json:"dataFile,omitempty"`
	FolderFile   string    `json:"folderFile,omitempty"`
	SettingsFile string    `json:"settingsFile,omitempty"`
	SecretsFile  string    `json:"secretsFile,omitempty"`
	// Full: the set holds everything a restore needs (SnapshotSet.Full);
	// a database-only set is listed, but not restorable.
	Full bool `json:"full"`
	// Incomplete: files of the set are missing, as after an interrupted
	// snapshot — neither a full set nor a database-only one (Reason says
	// what is missing).
	Incomplete bool `json:"incomplete"`
	// a copy of the installation's key (SnapshotInstallationSuffix)
	InstallationFile string `json:"installationFile,omitempty"`
	// the compose files and `docker compose config` (SnapshotComposeSuffix)
	ComposeFile string `json:"composeFile,omitempty"`
	// the tails of the containers' logs (SnapshotLogsSuffix)
	LogsFile string `json:"logsFile,omitempty"`
	Keep     bool   `json:"keep"`
	Reason   string `json:"reason"`
	// Unsent: a full set kept past the retention because the snapshots are
	// kept only at the remote place and it is not there yet, so it is the
	// only copy (GetSnapshotsInfo).
	Unsent     bool   `json:"unsent"`
	ELNVersion string `json:"elnVersion,omitempty"`
	// the plain manifest of an encrypted set (BackupManifestSuffix)
	ManifestFile string `json:"manifestFile,omitempty"`
	// Encrypted: the set's files are encrypted (BackupEncryptedSuffix),
	// with the key KeyID (from its manifest); KeyPresent: that key is here
	// (GetSnapshotsInfo).
	Encrypted  bool   `json:"encrypted"`
	KeyID      string `json:"keyId,omitempty"`
	KeyPresent bool   `json:"keyPresent"`
	// Verified: the result of the last `instance backup verify` of this
	// set; nil when it never was.
	Verified *VerifyResult `json:"verified,omitempty"`
	// Where the set is (core.BackupWhere*): GetSnapshotsInfo says "here";
	// MarkSnapshotsWhere looks at the remote place; "" when that could
	// not be read.
	Where string `json:"where"`
}

// files are the names of the set's files, "" for a part it doesn't hold.
func (s SnapshotInfo) files() []string {
	return []string{s.DBFile, s.DataFile, s.FolderFile, s.SettingsFile, s.SecretsFile, s.InstallationFile, s.ComposeFile, s.LogsFile, s.ManifestFile}
}

// SnapshotFileRegexp matches the files of an instance's snapshot sets,
// "<name>-<elnVersion>-<YYYYMMDD-HHMMSS><suffix>[.age]" (sets of the first
// pre-releases have a two-digit year, YYMMDD-HHMMSS: still read), capturing the version
// (optional; it may itself contain "-", e.g. "4.0.2-rc1"), the stamp, the
// suffix without its leading dot and, for an encrypted file, the
// BackupEncryptedSuffix. The stamp is anchored to the end, so the version
// is whatever lies between the name and the stamp. An encrypted set's
// manifest (BackupManifestSuffix) is one of its files.
func SnapshotFileRegexp(name string) *regexp.Regexp {
	return regexp.MustCompile(core.ToSprintf(`^%s-(?:([A-Za-z0-9._+-]+)-)?([0-9]{8}-[0-9]{6}|[0-9]{6}-[0-9]{6})\.(data\.data\.tar\.gz|data\.tar\.gz|sql\.gz|folder\.tar\.gz|settings\.yml|secrets\.env|installation\.yml|compose\.tar\.gz|logs\.tar\.gz|%s)(%s)?$`,
		regexp.QuoteMeta(name), regexp.QuoteMeta(strings.TrimPrefix(core.BackupManifestSuffix, ".")), regexp.QuoteMeta(core.BackupEncryptedSuffix)))
}

// GetSnapshotsInfo lists all snapshots for an instance and marks which should be kept
func GetSnapshotsInfo(givenName string) ([]SnapshotInfo, error) {
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return nil, core.ToError("invalid instance name")
	}

	backups, err := SnapshotsIn(core.InstanceBackupDir(name), name)
	if err != nil {
		return nil, err
	}
	markVerified(givenName, backups)
	markRetention(backups, time.Now(), RetentionOf(givenName))
	if keptOnlyThere(name, core.BackupKindSnapshot) {
		// every set here waits to be sent, unless the place would never
		// take it: the place is not read for a list
		keepUnsent(givenName, backups, nil, false)
	}
	for i := range backups {
		if backups[i].Incomplete {
			backups[i].Reason += "; INCOMPLETE, " + missingParts(backups[i]) + " missing, not restorable"
		}
		if backups[i].Encrypted && backups[i].KeyID != "" {
			backups[i].KeyPresent = HaveKey(backups[i].KeyID)
		}
		backups[i].Where = core.BackupWhereHere
	}
	return backups, nil
}

// markVerified adds the result of its last verification to each of sets.
func markVerified(givenName string, sets []SnapshotInfo) {
	records := VerifyRecords(givenName)
	for i := range sets {
		if r, ok := records[verifyKey(VerifyKindSnapshot, sets[i].TimestampStr)]; ok {
			sets[i].Verified = &r
		}
	}
}

// SnapshotsIn lists the snapshot sets in dir whose files start with the
// internal name name (SnapshotFileRegexp), newest first, without the
// retention marks: an instance's backup folder, or one a recovery found.
// A missing folder holds none.
func SnapshotsIn(dir, name string) ([]SnapshotInfo, error) {
	if !core.ExistingDir(dir) {
		return []SnapshotInfo{}, nil
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	re := SnapshotFileRegexp(name)
	groupsMap := make(map[string]*SnapshotInfo)
	for _, file := range files {
		if file.IsDir() {
			continue
		}
		matches := re.FindStringSubmatch(file.Name())
		if len(matches) < 5 {
			continue
		}
		elnVer := matches[1]
		stamp := matches[2]
		fileType := matches[3] // sql.gz, external.tar.gz or data.tar.gz (or data.data.tar.gz)

		info, exists := groupsMap[stamp]
		if !exists {
			t, err := time.ParseInLocation(core.FileStampLayout, stamp, time.Local)
			if err != nil { // a set of the first pre-releases: two-digit year
				if t, err = time.ParseInLocation(core.ChemCLIBackupStampLayout, stamp, time.Local); err != nil {
					continue
				}
			}
			info = &SnapshotInfo{
				TimestampStr: stamp,
				Time:         t,
				ELNVersion:   elnVer,
			}
			groupsMap[stamp] = info
		}

		// Ensure ELNVersion is set if it was found on any of the parts
		if info.ELNVersion == "" && elnVer != "" {
			info.ELNVersion = elnVer
		}
		if matches[4] != "" {
			info.Encrypted = true
		}

		switch fileType {
		case "sql.gz":
			info.DBFile = file.Name()
		case "secrets.env":
			info.SecretsFile = file.Name()
		case "installation.yml":
			info.InstallationFile = file.Name()
		case "compose.tar.gz":
			info.ComposeFile = file.Name()
		case "folder.tar.gz":
			info.FolderFile = file.Name()
		case "settings.yml":
			info.SettingsFile = file.Name()
		case "logs.tar.gz":
			info.LogsFile = file.Name()
		case strings.TrimPrefix(core.BackupManifestSuffix, "."):
			info.ManifestFile = file.Name()
		default:
			info.DataFile = file.Name()
		}
	}

	var backups []SnapshotInfo
	for _, info := range groupsMap {
		info.Full = info.DBFile != "" && info.DataFile != "" && info.FolderFile != "" && info.SettingsFile != ""
		dbOnly := info.DBFile != "" && info.DataFile == "" && info.FolderFile == "" && info.SettingsFile == ""
		info.Incomplete = !info.Full && !dbOnly
		if info.ManifestFile != "" {
			if m, err := ReadManifest(filepath.Join(dir, info.ManifestFile)); err == nil {
				info.KeyID = m.KeyID
				info.Encrypted = info.Encrypted || m.Encrypted
			} else {
				core.LogDebugErr(err, "Could not read the manifest of snapshot %s in %s", info.TimestampStr, dir)
			}
		}
		backups = append(backups, *info)
	}

	// Sort backups newest first (descending time)
	slices.SortFunc(backups, func(a, b SnapshotInfo) int {
		return b.Time.Compare(a.Time)
	})
	if backups == nil {
		backups = []SnapshotInfo{}
	}
	return backups, nil
}

// keptOnlyThere reports whether the backups of kind of the instance whose
// internal name is name are kept only at their remote place; also when the
// place can't be read, so that nothing here is taken for a copy.
func keptOnlyThere(name, kind string) bool {
	l, elsewhere := readPlace(name, kind)
	return elsewhere && (l == nil || !l.Local)
}

// unsentReason begins the reason of a set keepUnsent keeps.
const unsentReason = "Kept until sent: not yet at the remote place, this is the only copy; "

// keepUnsent keeps the full sets of backups (GetSnapshotsInfo, newest
// first) that the retention here would drop, that are not yet at the
// remote place, and that the place's retention takes among the sets there
// (pendingSets): they wait to be sent, and here is the only copy, so no
// prune here may take them. there are the sets at the place, read whether
// it was read: unread, any set may not be there yet. A set that is there,
// and one the place's retention would never take (the catch-up never sends
// it), follow the retention here; one kept before (Unsent) goes back to it.
// It returns the stamps of the outdated sets: dropped here, never sent.
func keepUnsent(givenName string, backups []SnapshotInfo, there []RemoteSet, read bool) (outdated []string) {
	sent := map[string]bool{}
	for _, s := range there {
		sent[s.Stamp] = true
	}
	waiting := map[string]bool{}
	r := PlaceRetention(givenName, core.PlaceName(core.BackupKindSnapshot, core.BackupPlaceRemote))
	for _, s := range pendingSets(backups, there, time.Now(), r) {
		waiting[s.TimestampStr] = true
	}
	for i := range backups {
		b := &backups[i]
		switch {
		case !b.Full:
		case read && sent[b.TimestampStr], !waiting[b.TimestampStr]:
			if b.Unsent {
				b.Keep, b.Unsent = false, false
				b.Reason = strings.TrimPrefix(b.Reason, unsentReason)
			}
			if !b.Keep && !sent[b.TimestampStr] {
				outdated = append(outdated, b.TimestampStr)
			}
		case !b.Keep:
			b.Keep, b.Unsent = true, true
			b.Reason = unsentReason + b.Reason
		}
	}
	return outdated
}

// UnsentWarning says that sets of givenName (stamps) are kept past the
// retention because they did not reach the remote place.
func UnsentWarning(givenName string, stamps []string) string {
	return core.ToSprintf("%d snapshot set(s) of %s are older than the retention and kept here because they are not yet at the remote place, the only copy (%s): sending them there has been failing. Check the remote place and the log of the snapshot runs.",
		len(stamps), givenName, strings.Join(stamps, ", "))
}

// UnsentStamps are the stamps of the sets kept only because they are not
// yet at the remote place (SnapshotInfo.Unsent).
func UnsentStamps(sets []SnapshotInfo) []string {
	var stamps []string
	for _, s := range sets {
		if s.Unsent {
			stamps = append(stamps, s.TimestampStr)
		}
	}
	return stamps
}

// markRetention marks, in backups (newest first), which sets the retention r
// keeps at now, and why. The newest full (restorable) set is always kept,
// whatever r says, so a prune never leaves an instance without one. When that
// one failed its last verification, the newest full set that did not is kept
// as well: the damaged one may not be restorable.
// Full sets share the weekly and monthly places among themselves, and the
// other sets (database-only dumps) theirs: a dump never takes the place of
// a full set.
//
// Weeks and months are those of the calendar, not counted back from now: a
// set stays in its week and month as it grows old. With counted ones every
// prune would drop the very sets that were about to reach the next week or
// month, and none would ever grow old.
func markRetention(backups []SnapshotInfo, now time.Time, r Retention) {
	weekCounts := make(map[string]int)
	monthKept := make(map[string]bool)
	monthsKept := make(map[bool]int)

	for idx := range backups {
		b := &backups[idx]
		// No "active symlink target" safeguard: chemOrc never puts a
		// backup.sql.gz/backup.data.tar.gz symlink into backups/<name>/ (the
		// image's backup script makes them in the instance's shared/backup,
		// and the snapshot removes them there), so it never fired.
		ageDays := int(now.Sub(b.Time).Hours() / 24)
		year, weekNum := b.Time.ISOWeek()
		week := core.ToSprintf("week %d of %d", weekNum, year)
		month := b.Time.Format("2006-01")
		// the keys of the places count full sets apart from the others
		weekKey, monthKey := core.ToSprintf("%v %s", b.Full, week), core.ToSprintf("%v %s", b.Full, month)

		switch {
		case ageDays < r.KeepDays:
			b.Keep = true
			b.Reason = core.ToSprintf("Within the last %d days", r.KeepDays)
		case ageDays < core.RetentionWeeklyUntilDays:
			switch {
			case weekCounts[weekKey] < r.KeepWeekly:
				b.Keep = true
				b.Reason = core.ToSprintf("Weekly retention (%s)", week)
				weekCounts[weekKey]++
			case r.KeepWeekly == 0 && r.KeepMonthly > 0 && !monthKept[monthKey]:
				// no weekly one lasts until the monthly ones begin
				b.Keep = true
				b.Reason = core.ToSprintf("Kept to become the monthly one of %s", month)
				monthKept[monthKey] = true
			default:
				b.Keep = false
				b.Reason = core.ToSprintf("Exceeds weekly limit of %d (%s)", r.KeepWeekly, week)
			}
		default:
			switch {
			case monthKept[monthKey]:
				b.Keep = false
				b.Reason = core.ToSprintf("Exceeds monthly limit of 1 (%s)", month)
			case monthsKept[b.Full] >= r.KeepMonthly:
				b.Keep = false
				b.Reason = core.ToSprintf("Older than the %d monthly snapshots kept (%s)", r.KeepMonthly, month)
			default:
				b.Keep = true
				b.Reason = core.ToSprintf("Monthly retention (%s)", month)
				monthKept[monthKey] = true
				monthsKept[b.Full]++
			}
		}
	}
	newestSeen := false
	for idx := range backups {
		b := &backups[idx]
		if !b.Full {
			continue
		}
		damaged := b.Verified != nil && !b.Verified.OK
		if !b.Keep && (!newestSeen || !damaged) {
			b.Keep = true
			if newestSeen {
				b.Reason = "Newest snapshot without known damage (always kept); " + b.Reason
			} else {
				b.Reason = "Newest restorable snapshot (always kept); " + b.Reason
			}
		}
		newestSeen = true
		if !damaged {
			break
		}
	}
}

// NotRestorableReason says why a set that is not full can't be restored:
// what it lacks, and what to do instead.
func NotRestorableReason(s SnapshotInfo) string {
	what := "an incomplete snapshot"
	if s.DBFile != "" && s.DataFile == "" && s.FolderFile == "" {
		what = "a database-only snapshot (`--db-only`), for manual use"
	}
	return core.ToSprintf("snapshot %s is %s: it has no %s, so it can't be restored. Restore a full snapshot (the default of `instance backup snapshot`), or load the dump by hand", s.TimestampStr, what, missingParts(s))
}

// missingParts names the parts a full set has and s lacks.
func missingParts(s SnapshotInfo) string {
	var missing []string
	for _, part := range []struct{ file, what string }{
		{s.DBFile, "database dump"}, {s.DataFile, "data archive"}, {s.FolderFile, "instance folder"}, {s.SettingsFile, "settings"},
	} {
		if part.file == "" {
			missing = append(missing, part.what)
		}
	}
	return strings.Join(missing, ", ")
}

// RestorableSnapshots lists an instance's full snapshot sets — what a
// restore needs — newest first.
func RestorableSnapshots(givenName string) ([]SnapshotInfo, error) {
	snapshots, err := GetSnapshotsInfo(givenName)
	if err != nil {
		return nil, core.ToError("failed to get backup list: %w", err)
	}
	var complete []SnapshotInfo
	for _, s := range snapshots {
		if s.Full {
			complete = append(complete, s)
		}
	}
	return complete, nil
}

// SnapshotSetOf turns a listed snapshot into the paths of its files.
func SnapshotSetOf(givenName string, s SnapshotInfo) SnapshotSet {
	return SnapshotSetIn(core.InstanceBackupDir(core.GetInternalName(givenName)), s)
}

// SnapshotSetIn turns a snapshot listed in dir (SnapshotsIn) into the
// paths of its files.
func SnapshotSetIn(dir string, s SnapshotInfo) SnapshotSet {
	path := func(f string) string {
		if f == "" {
			return ""
		}
		return filepath.Join(dir, f)
	}
	return SnapshotSet{Stamp: s.TimestampStr, Dir: dir, DB: path(s.DBFile), Data: path(s.DataFile), Folder: path(s.FolderFile), Settings: path(s.SettingsFile),
		Secrets: path(s.SecretsFile), Installation: path(s.InstallationFile), Compose: path(s.ComposeFile), Logs: path(s.LogsFile),
		Manifest: path(s.ManifestFile)}
}

// PruneSnapshots deletes older snapshots that exceed the retention limits,
// and gives the stamps of the sets kept past them only because they are not
// yet at the remote place (keepUnsent). Under --dry-run it only counts what
// it would delete.
func PruneSnapshots(givenName string) (deletedCount int, unsent []string, err error) {
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return 0, nil, core.ToError("invalid instance name")
	}
	snapshots, err := GetSnapshotsInfo(givenName)
	if err != nil {
		return 0, nil, err
	}
	if _, elsewhere := readPlace(name, core.BackupKindSnapshot); elsewhere && slices.ContainsFunc(snapshots, func(s SnapshotInfo) bool { return s.Full && (!s.Keep || s.Unsent) }) {
		// a full set the retention here drops may not be at the place yet:
		// a look there, bounded; when it can't be read, every set that the
		// place would take stays
		there, err := snapshotsAtPlace(givenName, readWithin)
		outdated := keepUnsent(givenName, snapshots, there, err == nil)
		if len(outdated) > 0 {
			core.LogDecision(givenName, "snapshot prune").Str("choice", "prune").Strs("outdated", outdated).Str("reason", "never sent: past the remote place's retention, or damaged").
				Msgf("%d snapshot set(s) of %s are not at the remote place and are never sent there (its retention would not take them, or they are damaged): they follow the retention here.", len(outdated), givenName)
		}
	}
	if unsent = UnsentStamps(snapshots); len(unsent) > 0 && core.DryRun() {
		// the place was not read: these may well be there
		core.LogDecision(givenName, "snapshot prune").Str("choice", "kept").Strs("may_not_be_sent", unsent).Str("reason", ErrPlaceNotReadDryRun.Error()).
			Msgf("[DRY-RUN] %d snapshot set(s) of %s past the retention are counted as kept: the remote place is not read, so whether they are there is not known.", len(unsent), givenName)
		unsent = nil
	} else if len(unsent) > 0 {
		core.LogDecision(givenName, "snapshot prune").Str("choice", "kept").Strs("not_yet_sent", unsent).Str("reason", "not yet at the remote place, the only copy").
			Msgf("Kept %d snapshot set(s) of %s past the retention: they are not yet at the remote place, the only copy.", len(unsent), givenName)
	}

	backupDir := core.InstanceBackupDir(name)
	for _, b := range snapshots {
		if b.Keep {
			continue
		}
		for _, f := range b.files() {
			if f == "" {
				continue
			}
			filePath := core.JoinPath(backupDir, f)
			if core.DryRun() {
				core.LogInfo("[DRY-RUN] would delete %s", filePath)
				deletedCount++
				continue
			}
			if err := os.Remove(filePath); err == nil {
				deletedCount++
			} else if !os.IsNotExist(err) {
				return deletedCount, unsent, err
			}
		}
	}
	return deletedCount, unsent, nil
}
