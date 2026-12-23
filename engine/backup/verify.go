package backup

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// VerifyResult is the outcome of reading a backup through without restoring
// it: a snapshot set (Kind VerifyKindSnapshot, Target its stamp) or the
// instance's archive repository (Kind VerifyKindArchive, Target "").
type VerifyResult struct {
	Kind   string    `json:"kind"`
	Target string    `json:"target,omitempty"`
	Time   time.Time `json:"time"`
	OK     bool      `json:"ok"`
	// Reason says what is wrong when OK is false.
	Reason string `json:"reason,omitempty"`
	// Files is how many files of a snapshot set were read.
	Files int `json:"files,omitempty"`
}

const (
	VerifyKindSnapshot = core.VerifyKindSnapshot
	VerifyKindArchive  = core.VerifyKindArchive
)

// verifyKey is the key of a result in the record file.
func verifyKey(kind, target string) string {
	if kind == VerifyKindArchive {
		return VerifyKindArchive
	}
	return VerifyKindSnapshot + ":" + target
}

func verifyRecordPath(name string) string {
	return filepath.Join(core.InstanceBackupDir(name), core.BackupVerifyFilename)
}

// VerifyRecords are the results recorded next to the backups of an instance,
// by key (verifyKey); none when nothing was verified yet or the record can't
// be read.
func VerifyRecords(givenName string) map[string]VerifyResult {
	records := map[string]VerifyResult{}
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return records
	}
	data, err := os.ReadFile(verifyRecordPath(name))
	if err != nil {
		return records
	}
	if err := json.Unmarshal(data, &records); err != nil {
		core.LogDebugErr(err, "Could not read the verification record of %s", givenName)
		return map[string]VerifyResult{}
	}
	return records
}

// ArchiveVerifyResult is the recorded result of the last check of the
// instance's archive; nil when it never was checked.
func ArchiveVerifyResult(givenName string) *VerifyResult {
	if r, ok := VerifyRecords(givenName)[verifyKey(VerifyKindArchive, "")]; ok {
		return &r
	}
	return nil
}

// recordVerify stores res next to the backups; the results of sets that no
// longer exist are dropped. Nothing is written under --dry-run.
func recordVerify(givenName string, res VerifyResult) error {
	if core.DryRun() {
		return nil
	}
	name := core.GetInternalName(givenName)
	records := VerifyRecords(givenName)
	records[verifyKey(res.Kind, res.Target)] = res
	if sets, err := SnapshotsIn(core.InstanceBackupDir(name), name); err == nil {
		exist := map[string]bool{verifyKey(VerifyKindArchive, ""): true}
		for _, s := range sets {
			exist[verifyKey(VerifyKindSnapshot, s.TimestampStr)] = true
		}
		for key := range records {
			if !exist[key] {
				delete(records, key)
			}
		}
	}
	data, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return err
	}
	path := verifyRecordPath(name)
	tmp := path + ".partial"
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	if err := os.WriteFile(tmp, data, core.PrivateFileMode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// finishVerify logs and records a result.
func finishVerify(givenName string, res VerifyResult, started time.Time) VerifyResult {
	res.Time = time.Now()
	what := res.Kind + " " + res.Target
	event := core.LogDecision(givenName, "backup verify").Str("kind", res.Kind).Str("target", res.Target).
		Bool("ok", res.OK).Dur("took", time.Since(started)).Str("reason", res.Reason)
	if res.OK {
		event.Msgf("Verified %s of %s: no damage found.", strings.TrimSpace(what), givenName)
	} else {
		event.Msgf("Verifying %s of %s FAILED: %s", strings.TrimSpace(what), givenName, res.Reason)
	}
	if err := recordVerify(givenName, res); err != nil {
		core.LogWarn(err, "Could not record the result of verifying %s of %s", strings.TrimSpace(what), givenName)
	}
	return res
}

// VerifyBackup reads a backup of the instance through without restoring it
// and records the result next to it. target is a snapshot stamp (or a unique
// start of it), an archive ID, or "" for the newest snapshot set (the
// archive, when the instance has no snapshot). A backup found damaged is a
// result with OK false, not an error; an error means there was nothing to
// verify or the check could not run.
func VerifyBackup(givenName, target string) (res VerifyResult, err error) {
	done := core.ActionStart("backup verify", givenName)
	defer func() { done(err, recover()) }()
	if core.InternalNameOrEmpty(givenName) == "" {
		return res, core.ToError("invalid instance name")
	}
	snapshots, err := GetSnapshotsInfo(givenName)
	if err != nil {
		return res, err
	}
	if target == "" {
		if len(snapshots) > 0 {
			return VerifySnapshot(givenName, snapshots[0].TimestampStr)
		}
		return VerifyArchive(givenName, "")
	}
	var started []SnapshotInfo
	for _, s := range snapshots {
		if s.TimestampStr == target {
			started = []SnapshotInfo{s}
			break
		}
		if strings.HasPrefix(s.TimestampStr, target) {
			started = append(started, s)
		}
	}
	switch {
	case len(started) == 1:
		return VerifySnapshot(givenName, started[0].TimestampStr)
	case len(started) > 1:
		return res, core.ToError("%q matches several snapshots; give the full stamp", target)
	}
	archives, errArchives := ResticSnapshots(givenName)
	if errArchives == nil {
		for _, a := range archives {
			if strings.HasPrefix(a.ID, target) {
				return VerifyArchive(givenName, target)
			}
		}
	}
	// a remote place that can't be read says nothing of the target
	var refused *RemotePlaceError
	if errors.As(errArchives, &refused) {
		return res, core.ToError("%q is no snapshot stamp of %s, and its archives can't be read to look for it: %w", target, givenName, errArchives)
	}
	return res, core.ToError("%q is neither a snapshot stamp nor an archive ID of %s (see `%s instance backup list`)", target, givenName, core.CommandForCLI)
}

// VerifySnapshot reads the snapshot set of stamp through: every file is read
// to its end (a gzip or tar that is cut short or damaged, a dump without its
// trailer, an encrypted file that fails its authentication), decrypting
// with the key where the set is encrypted (nothing plain is written). A set
// whose files are missing, or whose key is not here, is a failed result.
func VerifySnapshot(givenName, stamp string) (res VerifyResult, err error) {
	started := time.Now()
	snapshots, err := GetSnapshotsInfo(givenName)
	if err != nil {
		return res, err
	}
	var info SnapshotInfo
	found := false
	for _, s := range snapshots {
		if s.TimestampStr == stamp {
			info, found = s, true
			break
		}
	}
	if !found {
		return res, core.ToError("%s has no snapshot %s (see `%s instance backup list`)", givenName, stamp, core.CommandForCLI)
	}
	res = VerifyResult{Kind: VerifyKindSnapshot, Target: stamp}
	if info.Incomplete {
		res.Reason = "the set is incomplete: " + missingParts(info) + " missing"
		return finishVerify(givenName, res, started), nil
	}
	set := SnapshotSetIn(core.InstanceBackupDir(core.GetInternalName(givenName)), info)
	files := set.files()
	if err := RequireKeys(files...); err != nil {
		res.Reason = err.Error()
		return finishVerify(givenName, res, started), nil
	}
	for _, f := range files {
		if f == "" {
			continue
		}
		if err := verifySetFile(f); err != nil {
			res.Reason = core.ToSprintf("%s: %v", filepath.Base(f), err)
			return finishVerify(givenName, res, started), nil
		}
		res.Files++
	}
	res.OK = true
	return finishVerify(givenName, res, started), nil
}

// verifySetFile reads one file of a set through. The archives and the dump
// get the check a snapshot makes when it is taken; any other file (settings,
// keys), if encrypted, is decrypted to its end, else only has to be
// readable.
func verifySetFile(path string) error {
	plain := PlainName(path)
	switch {
	case strings.HasSuffix(plain, ".tar.gz"), strings.HasSuffix(plain, core.SnapshotDBSuffix):
		return VerifyBackupFile(path)
	case IsEncryptedFile(path):
		return VerifyEncryptedFiles(path)
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	return f.Close()
}

// VerifyArchive checks the instance's restic repository with `restic check`
// (its structure and the consistency of its index and snapshots; the data
// packs are not read back, which would read the whole repository). With an
// id, that archive must exist; the check is the repository's all the same,
// and so is the recorded result.
func VerifyArchive(givenName, id string) (res VerifyResult, err error) {
	started := time.Now()
	name := core.GetInternalName(givenName)
	if !resticRepoExists(name) {
		return res, core.ToError("%s has no archive to verify", givenName)
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would run `restic check` on the archive of %s", givenName)
		return res, nil
	}
	repo, err := InstanceResticRepo(givenName)
	if err != nil {
		return res, err
	}
	res = VerifyResult{Kind: VerifyKindArchive}
	var list []ResticSnapshotInfo
	var errOpen error
	if id != "" {
		list, errOpen = repo.Snapshots() // asks a place elsewhere first, too
	} else {
		errOpen = repo.answers()
	}
	if errOpen != nil {
		if res.Reason = archiveLost(errOpen); res.Reason != "" {
			return finishVerify(givenName, res, started), nil
		}
		// a place that is away or refuses the login says nothing about the archive
		return res, core.ToError("the archive of %s was not checked: %w", givenName, errOpen)
	}
	if id != "" && !slices.ContainsFunc(list, func(a ResticSnapshotInfo) bool { return strings.HasPrefix(a.ID, id) }) {
		return res, core.ToError("%s has no archive %s (see `%s instance backup list`)", givenName, id, core.CommandForCLI)
	}
	out, errCheck := repo.Run([]string{"check"}, nil)
	switch {
	case repo.Location == nil && endedByTimeout(errCheck): // ended from outside, as at a shutdown
		return res, core.ToError("the archive of %s was not checked to its end: %w", givenName, errCheck)
	case repo.Location != nil && placeAway(out, errCheck):
		return res, &RemotePlaceError{core.ToError("the archive of %s was not checked to its end: %w", givenName, locationError(*repo.Location, out, errCheck))}
	}
	if errCheck != nil {
		res.Reason = core.ToSprintf("restic check failed: %v", errCheck)
		if tail := lastLines(out, 5); tail != "" {
			res.Reason += " (" + tail + ")"
		}
		return finishVerify(givenName, res, started), nil
	}
	res.OK = true
	return finishVerify(givenName, res, started), nil
}

// damagedRepository matches what restic says of a repository whose own files
// it could read, but which make no sense.
var damagedRepository = regexp.MustCompile(`config cannot be loaded: [^\n]*|config file has zero size|config or key [0-9a-f]+ is damaged[^\n]*|LoadRaw\([^\n]*invalid data returned`)

// archiveLost says what is wrong with an archive whose repository could not
// be opened with err: it is gone, damaged, or has another password. "" when
// err is about the way there (the network, the login), which says nothing
// about the archive.
func archiveLost(err error) string {
	switch core.ExitCodeOf(err) {
	case resticNoRepository:
		return "there is no archive at its place any more"
	case resticWrongPassword:
		return "the archive's password does not open it, or its keys are gone"
	}
	if strings.Contains(err.Error(), s3NoBucket) {
		return "there is no archive at its place any more: the bucket is gone"
	}
	if what := damagedRepository.FindString(err.Error()); what != "" {
		return "the archive is damaged: " + strings.TrimSuffix(what, ")") // of "(output: …)"
	}
	return ""
}

// lastLines are the last n non-empty lines of out, on one line.
func lastLines(out string, n int) string {
	var lines []string
	for l := range strings.SplitSeq(out, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "; ")
}

// verifySnapshot is VerifySnapshot; a seam for tests.
var verifySnapshot = VerifySnapshot
