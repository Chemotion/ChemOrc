package engine

import (
	"os"
	"path/filepath"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
)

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
// ("" the newest); without a set, or when the sets are of an older instance
// of this name than the archive, its newest archive, turned into a full
// set in a staging folder of the work folder (as a restore from an archive
// does: backup.ArchiveToSet); without either, chemCLI 0.2's loose files.
// Each choice is a decision line.
func PrepareRecovery(src RecoverySource, stamp string) (p PreparedRecovery, err error) {
	p.Source = src
	switch {
	case stamp == "" && src.archiveNewer:
		if done, err := prepareFromArchive(&p); err != nil || done {
			return p, err
		}
	case len(src.Sets) > 0:
		if err := prepareFromSet(&p, stamp); err != nil {
			return p, err
		}
	case src.hasRemoteSets() && src.HasArchivePassword:
		if done, err := prepareFromRemoteSet(&p, stamp); err != nil || done {
			return p, err
		}
	case src.hasArchive() && src.HasArchivePassword:
		if done, err := prepareFromArchive(&p); err != nil || done {
			return p, err
		}
	case src.LooseDB != "":
		p.DB, p.Data, p.From = src.LooseDB, src.LooseData, "chemCLI 0.2 backup of "+src.LooseTime.Format("2006-01-02 15:04")
		core.LogDecision(src.GivenName, "recover from").Str("choice", "chemCLI 0.2 backup").Str("file", filepath.Base(src.LooseDB)).Str("reason", "no snapshot set or archive").
			Msgf("%s is rebuilt from chemCLI 0.2's backup files (%s).", src.GivenName, filepath.Dir(src.LooseDB))
		return p, nil
	default:
		_, why := src.Recoverable()
		return p, core.ToError("%s can't be recovered: %s", src.GivenName, why)
	}
	return p, prepareSettings(&p)
}

// prepareFromSet chooses the full set of stamp ("" the newest) of p's
// source, whose keys must be there.
func prepareFromSet(p *PreparedRecovery, stamp string) error {
	src := p.Source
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
			return core.ToError("%s has no full snapshot %s", src.GivenName, stamp)
		}
	}
	p.Set = backup.SnapshotSetIn(src.SetsDir, chosen)
	// an encrypted set needs its key, before anything is made
	if err := backup.RequireKeys(p.Set.DB, p.Set.Data, p.Set.Folder, p.Set.Settings, p.Set.Secrets, p.Set.Compose); err != nil {
		return err
	}
	if err := backup.VerifyEncryptedFiles(p.Set.DB, p.Set.Data, p.Set.Folder, p.Set.Settings, p.Set.Secrets, p.Set.Compose); err != nil {
		return err
	}
	p.From, p.ELNVersion = "snapshot "+chosen.TimestampStr, chosen.ELNVersion
	core.LogDecision(src.GivenName, "recover from").Str("choice", "snapshot").Str("stamp", chosen.TimestampStr).Str("reason", reason).
		Msgf("%s is rebuilt from its snapshot %s (taken %s).", src.GivenName, chosen.TimestampStr, chosen.Time.Format("2006-01-02 15:04"))
	return nil
}

// prepareFromRemoteSet fetches the full set of stamp ("" the newest) at
// the remote snapshot place of p's source into a staging folder. done says
// that nothing more is to be prepared (a dry run).
func prepareFromRemoteSet(p *PreparedRecovery, stamp string) (done bool, err error) {
	src := p.Source
	var chosen *backup.RemoteSet
	reason := "the newest full snapshot at the remote place"
	for i, s := range src.RemoteSets {
		if s.Full && (stamp == "" || s.Stamp == stamp) {
			chosen = &src.RemoteSets[i]
			break
		}
	}
	if stamp != "" {
		reason = "chosen"
	}
	if chosen == nil {
		return false, core.ToError("%s has no full snapshot %s at %s", src.GivenName, stamp, src.SnapshotLocation)
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would fetch snapshot %s of %s from %s and rebuild it from that", chosen.Stamp, src.GivenName, src.SnapshotLocation)
		p.From = "snapshot " + chosen.Stamp + " at " + src.SnapshotLocation
		return true, nil
	}
	if err := core.NamePartValidate(src.Internal); err != nil {
		return false, core.ToError("the snapshots of %s name no usable folder: %w", src.GivenName, err)
	}
	staging := core.WorkPath(core.InstancesWord, ".recover-"+src.Internal)
	p.cleanup = func() {
		if err := os.RemoveAll(staging); err != nil {
			core.LogWarn(err, "Could not remove %s; remove it by hand", staging)
		}
	}
	core.LogDecision(src.GivenName, "recover from").Str("choice", "remote snapshot").Str("stamp", chosen.Stamp).Str("location", src.SnapshotLocation).Str("reason", reason).
		Msgf("%s is rebuilt from its snapshot %s at %s (taken %s), fetched first.", src.GivenName, chosen.Stamp, src.SnapshotLocation, chosen.Time.Format("2006-01-02 15:04"))
	if err := recoveryFetchSet(src.snapRepo, *chosen, staging, src.Internal); err != nil {
		p.Cleanup()
		return false, core.ToError("cannot fetch the snapshot of %s: %w", src.GivenName, err)
	}
	sets, err := backup.SnapshotsIn(staging, src.Internal)
	if err != nil || len(sets) == 0 || !sets[0].Full {
		p.Cleanup()
		return false, core.ToError("the snapshot fetched for %s is not complete", src.GivenName)
	}
	p.Set = backup.SnapshotSetIn(staging, sets[0])
	if err := backup.RequireKeys(p.Set.DB, p.Set.Data, p.Set.Folder, p.Set.Settings, p.Set.Secrets, p.Set.Compose); err != nil {
		p.Cleanup()
		return false, err
	}
	p.From, p.ELNVersion = "snapshot "+chosen.Stamp+" at "+src.SnapshotLocation, sets[0].ELNVersion
	return false, nil
}

// prepareFromArchive turns the newest archive of p's source into a full
// set in a staging folder. done says that nothing more is to be prepared
// (a dry run).
func prepareFromArchive(p *PreparedRecovery) (done bool, err error) {
	src := p.Source
	repo := backup.ResticRepo{Label: src.GivenName, Dir: src.ArchiveDir, Password: src.archivePassword, Location: src.location, ReadOnly: true}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would turn the newest archive of %s into a snapshot set and rebuild it from that", src.GivenName)
		p.From = "its newest archive"
		return true, nil
	}
	archives := src.archives
	if archives == nil {
		if archives, err = recoveryArchives(repo); err != nil {
			return false, core.ToError("cannot read the archive of %s: %w", src.GivenName, err)
		}
	}
	if len(archives) == 0 {
		return false, core.ToError("the archive of %s holds no snapshot", src.GivenName)
	}
	if err := core.NamePartValidate(src.Internal); err != nil {
		return false, core.ToError("the archive of %s names no usable folder: %w", src.GivenName, err)
	}
	staging := core.WorkPath(core.InstancesWord, ".recover-"+src.Internal)
	p.cleanup = func() {
		if err := os.RemoveAll(staging); err != nil {
			core.LogWarn(err, "Could not remove %s; remove it by hand", staging)
		}
	}
	why := "no full snapshot set survived"
	if src.archiveNewer {
		why = "its snapshot sets are of an older instance of this name"
	}
	core.LogDecision(src.GivenName, "recover from").Str("choice", "archive").Str("archive", archives[0].ID).Str("reason", why).
		Msgf("%s is rebuilt from its newest archive (%s), turned into a set first: %s.", src.GivenName, archives[0].Time.Format("2006-01-02 15:04"), why)
	stamp, err := recoveryArchiveToSet(repo, archives[0].ID, backup.ArchiveSetTarget{Dir: staging, Internal: src.Internal, Version: "unknown"})
	if err != nil {
		p.Cleanup()
		return false, core.ToError("cannot turn the archive of %s into a snapshot set: %w", src.GivenName, err)
	}
	sets, err := backup.SnapshotsIn(staging, src.Internal)
	if err != nil || len(sets) == 0 || !sets[0].Full {
		p.Cleanup()
		return false, core.ToError("the set made from the archive of %s is not complete", src.GivenName)
	}
	p.Set = backup.SnapshotSetIn(staging, sets[0])
	p.From, p.ELNVersion = "archive "+archives[0].ID[:min(8, len(archives[0].ID))]+" (as snapshot "+stamp+")", sets[0].ELNVersion
	return false, nil
}

// prepareSettings takes the files of the chosen set, and from its settings
// the address and schedule of the source.
func prepareSettings(p *PreparedRecovery) (err error) {
	p.DB, p.Data = p.Set.DB, p.Set.Data
	if p.Set.Settings != "" {
		if p.Settings, err = backup.ReadSettingsFile(p.Set.Settings); err != nil {
			p.Cleanup()
			return err
		}
	}
	if address, _ := p.Settings["accessaddress"].(string); address != "" {
		p.Source.Address = address
	}
	if p.Settings != nil {
		p.Source.Schedule = backup.ScheduleFromRecord(p.Settings[core.BackupScheduleKey])
	}
	return nil
}
