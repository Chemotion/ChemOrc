package cli

import (
	"errors"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/spf13/cobra"
)

// fetchRemoteSnapshot and remoteArchiveToSet bring a backup from a remote
// place for a restore; tests replace them.
var (
	fetchRemoteSnapshot = backup.FetchRemoteSnapshot
	remoteArchiveToSet  = backup.RemoteArchiveToSnapshotSet
)

// flagPlace names the place whose retention the --keep-* flags of
// `instance backup schedule` set.
const flagPlace = "place"

// placeWords names each place of the backups (core.BackupPlaces) in help
// texts and messages.
var placeWords = map[string]string{
	core.PlaceName(core.BackupKindSnapshot, core.BackupPlaceLocal):  "snapshots on this computer",
	core.PlaceName(core.BackupKindSnapshot, core.BackupPlaceRemote): "snapshots at the remote place",
	core.PlaceName(core.BackupKindArchive, core.BackupPlaceLocal):   "archives on this computer",
	core.PlaceName(core.BackupKindArchive, core.BackupPlaceRemote):  "archives at the remote place",
}

// remotePlaceOf is where the remote place of givenName's backups of kind
// is, or an error naming the command that sets one.
func remotePlaceOf(givenName, kind string) (backup.PlaceInfo, error) {
	p, err := backup.PlaceOf(givenName, kind)
	if err != nil {
		return p, toError("could not tell where the %ss of %s are: %w", kind, givenName, err)
	}
	if p.Problem != "" {
		return p, toError("%s", p.Problem)
	}
	if p.Location == "" {
		return p, backup.NoRemotePlaceError(givenName, kind)
	}
	return p, nil
}

// remotePlaceNote points from the listing here to the remote place of the
// kind, when it has one beside this computer.
func remotePlaceNote(givenName, kind string) {
	if p, err := backup.PlaceOf(givenName, kind); err == nil && p.Location != "" && p.Local {
		core.ZBoth.Info().Msgf("  The %ss of %s are kept at %s too: list them with `instance backup list --%s --type %s`.", kind, givenName, locationOf(p.Location), core.RemoteFlag, kind)
	}
}

// listRemoteSnapshots prints the snapshot sets at the remote place of
// givenName with their KEEP/PRUNE marks and returns them; it deletes
// nothing.
func listRemoteSnapshots(givenName string) ([]backup.RemoteSet, int, error) {
	p, err := remotePlaceOf(givenName, core.BackupKindSnapshot)
	if err != nil {
		return nil, 0, err
	}
	sets, err := backup.RemoteSnapshots(givenName)
	if err != nil {
		return nil, 0, toError("could not list the snapshots of %s at %s: %w", givenName, locationOf(p.Location), err)
	}
	if len(sets) == 0 {
		core.ZBoth.Info().Msgf("No snapshots of %s at %s.", givenName, locationOf(p.Location))
		return sets, 0, nil
	}
	core.ZBoth.Info().Msgf("Snapshots of %s at %s:", givenName, locationOf(p.Location))
	pruneCount := 0
	for _, s := range sets {
		status := "KEEP"
		if !s.Keep {
			status = "PRUNE"
			pruneCount++
		}
		line := toSprintf("  - %s: %s (%s), id %s", s.Stamp, status, s.Reason, shortID(s.ID))
		if !s.Full {
			line += ", not complete"
		}
		if s.Encrypted {
			line += ", encrypted"
		}
		core.ZBoth.Info().Msg(line + whereNote(s.Where, true))
	}
	return sets, pruneCount, nil
}

// listRemoteArchives prints the archives at the remote place of
// givenName's archives with their KEEP/PRUNE marks; it deletes nothing.
func listRemoteArchives(givenName string) ([]backup.ResticSnapshotInfo, int, error) {
	p, err := remotePlaceOf(givenName, core.BackupKindArchive)
	if err != nil {
		return nil, 0, err
	}
	archives, err := backup.RemoteArchives(givenName)
	if err != nil {
		return nil, 0, toError("could not list the archives of %s at %s: %w", givenName, locationOf(p.Location), err)
	}
	if len(archives) == 0 {
		core.ZBoth.Info().Msgf("No archives of %s at %s.", givenName, locationOf(p.Location))
		return archives, 0, nil
	}
	core.ZBoth.Info().Msgf("Archives of %s at %s:", givenName, locationOf(p.Location))
	pruneCount := 0
	for _, a := range archives {
		status := "KEEP"
		if !a.Keep {
			status = "PRUNE"
			pruneCount++
		}
		core.ZBoth.Info().Msgf("  - ID: %s, Time: %s: %s (%s)%s", a.ID, a.Time.Format("2006-01-02 15:04:05"), status, a.Reason, whereNote(a.Where, true))
	}
	return archives, pruneCount, nil
}

// shortID is the start of a restic snapshot ID that restic and the
// listings show.
func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// listRemote lists the remote places of givenName's kinds (typeFlag one of
// them, "" both).
func listRemote(givenName, typeFlag string) error {
	if typeFlag != core.BackupKindArchive {
		if _, _, err := listRemoteSnapshots(givenName); err != nil && typeFlag != "" {
			return err
		} else if err != nil {
			core.ZBoth.Info().Msg(err.Error())
		}
	}
	if typeFlag != core.BackupKindSnapshot {
		if _, _, err := listRemoteArchives(givenName); err != nil && typeFlag != "" {
			return err
		} else if err != nil {
			core.ZBoth.Info().Msg(err.Error())
		}
	}
	return nil
}

// pruneRemote prunes the remote place of givenName's backups of kind past
// its retention, asking first unless force.
func pruneRemote(givenName, kind string, force bool) error {
	var pruneCount int
	var err error
	if kind == core.BackupKindArchive {
		_, pruneCount, err = listRemoteArchives(givenName)
	} else {
		_, pruneCount, err = listRemoteSnapshots(givenName)
	}
	if err != nil {
		return err
	}
	if pruneCount == 0 {
		core.ZBoth.Info().Msgf("All the %ss at the remote place are within its retention. Nothing to prune.", kind)
		return nil
	}
	if !force {
		ok, err := confirmAction(toSprintf("Forget the %d %ss past the retention at the remote place?", pruneCount, kind), false, "pass --force to prune without asking")
		if err != nil {
			return err
		}
		if !ok {
			core.ZBoth.Info().Msg("Cleanup aborted.")
			return nil
		}
	}
	if err := backup.PruneRemote(givenName, kind); err != nil {
		return toError("could not prune the %ss at the remote place: %w", kind, err)
	}
	core.ShowDone("The %ss at the remote place are pruned.", "prune the %ss at the remote place", kind)
	return nil
}

// remoteRestoreSource resolves what is restored from the remote places: a
// snapshot set (its stamp; "" the newest full one) or an archive ID. A
// target is looked for among the sets, then the archives. With --type only the
// place of that kind is read: the other one may not answer.
func remoteRestoreSource(cmd *cobra.Command, givenName, target string) (stamp, archiveID string, err error) {
	typeFlag, err := backupTypeFlag(cmd)
	if err != nil {
		return "", "", err
	}
	var snapPlace, archPlace backup.PlaceInfo
	var errSnap, errArch error
	if typeFlag != core.BackupKindArchive {
		snapPlace, errSnap = backup.PlaceOf(givenName, core.BackupKindSnapshot)
	}
	if typeFlag != core.BackupKindSnapshot {
		archPlace, errArch = backup.PlaceOf(givenName, core.BackupKindArchive)
	}
	if err := errors.Join(errSnap, errArch); err != nil {
		return "", "", toError("could not tell where the backups of %s are: %w", givenName, err)
	}
	if snapPlace.Problem != "" || archPlace.Problem != "" {
		return "", "", toError("%s", snapPlace.Problem+archPlace.Problem)
	}
	if snapPlace.Location == "" && archPlace.Location == "" {
		return "", "", backup.NoRemotePlaceError(givenName, typeFlag)
	}
	if core.DryRun() {
		return remoteTargetUnseen(target, typeFlag, snapPlace, archPlace)
	}
	var sets []backup.RemoteSet
	if snapPlace.Location != "" {
		if sets, err = backup.RemoteSnapshots(givenName); err != nil {
			return "", "", toError("could not list the snapshots at %s: %w", locationOf(snapPlace.Location), err)
		}
	}
	listArchives := func() ([]backup.ResticSnapshotInfo, error) {
		if archPlace.Location == "" {
			return nil, nil
		}
		archives, err := backup.RemoteArchives(givenName)
		if err != nil {
			return nil, toError("could not list the archives at %s: %w", locationOf(archPlace.Location), err)
		}
		return archives, nil
	}
	if target != "" {
		return resolveRemoteTarget(target, typeFlag, sets, listArchives)
	}
	return pickRemoteInteractively(givenName, typeFlag, snapPlace, archPlace, sets, listArchives)
}

// remoteTargetUnseen takes the target as given: a dry run does not read what is
// at the remote places. Without --type, and with a place of each kind, a target
// that reads like a snapshot's stamp is one.
func remoteTargetUnseen(target, typeFlag string, snapPlace, archPlace backup.PlaceInfo) (stamp, archiveID string, err error) {
	switch {
	case typeFlag != "":
	case snapPlace.Location == "":
		typeFlag = core.BackupKindArchive
	case archPlace.Location != "" && !readsLikeStamp(target):
		typeFlag = core.BackupKindArchive
	}
	if typeFlag != core.BackupKindArchive {
		return target, "", nil
	}
	if target == "" {
		return "", "", errDryRunArchives()
	}
	return "", target, nil
}

// resolveRemoteTarget finds target among the remote sets, then among the
// archives (by ID or a unique start of it); typeFlag is the only kind looked
// at ("" both).
func resolveRemoteTarget(target, typeFlag string, sets []backup.RemoteSet, listArchives func() ([]backup.ResticSnapshotInfo, error)) (stamp, archiveID string, err error) {
	if set, errSet := backup.PickRemoteSet(sets, target); errSet == nil {
		return set.Stamp, "", nil
	} else if errors.Is(errSet, backup.ErrSetAmbiguous) || errors.Is(errSet, backup.ErrSetIncomplete) {
		return "", "", errSet
	}
	archives, err := listArchives()
	if err != nil {
		return "", "", err
	}
	var found []string
	for _, a := range archives {
		if a.ID == target {
			return "", a.ID, nil
		}
		if strings.HasPrefix(a.ID, target) {
			found = append(found, a.ID)
		}
	}
	switch len(found) {
	case 1:
		return "", found[0], nil
	case 0:
		if typeFlag != "" {
			return "", "", toError("%q is no %s at the remote place (see `instance backup list --%s --type %s`)", target, typeFlag, core.RemoteFlag, typeFlag)
		}
		return "", "", toError("%q is neither a snapshot nor an archive at the remote places (see `instance backup list --%s`)", target, core.RemoteFlag)
	}
	return "", "", toError("%q matches more than one archive at the remote place; give more of it. It matches: %s", target, strings.Join(found, ", "))
}

// pickRemoteInteractively chooses, without a target, the kind (--type, the
// only place there is, or asked) and then the set or archive: asked, or
// in quiet mode the newest full set.
func pickRemoteInteractively(givenName, typeFlag string, snapPlace, archPlace backup.PlaceInfo, sets []backup.RemoteSet, listArchives func() ([]backup.ResticSnapshotInfo, error)) (stamp, archiveID string, err error) {
	if typeFlag == "" {
		switch {
		case archPlace.Location == "":
			typeFlag = core.BackupKindSnapshot
		case snapPlace.Location == "":
			typeFlag = core.BackupKindArchive
		case quietMode():
			typeFlag = core.BackupKindSnapshot
		default:
			if typeFlag, err = prompter.Select("Restore from the remote place of the:", []string{core.BackupKindSnapshot, core.BackupKindArchive}); err != nil {
				return "", "", err
			}
		}
	}
	switch typeFlag {
	case core.BackupKindSnapshot:
		newest, err := backup.PickRemoteSet(sets, "")
		if err != nil {
			return "", "", err
		}
		if quietMode() {
			return newest.Stamp, "", nil
		}
		var options []string
		for _, s := range sets {
			if s.Full {
				options = append(options, toSprintf("%s (%s)", s.Stamp, s.Time.Local().Format("2006-01-02 15:04")))
			}
		}
		picked, err := prompter.Select("Which snapshot?", options)
		if err != nil {
			return "", "", err
		}
		return strings.Fields(picked)[0], "", nil
	case core.BackupKindArchive:
		archives, err := listArchives()
		if err != nil {
			return "", "", err
		}
		if len(archives) == 0 {
			return "", "", toError("there are no archives of %s at the remote place", givenName)
		}
		if quietMode() {
			return "", "", toError("give the archive's ID as an argument in quiet mode")
		}
		var options []string
		for _, a := range archives {
			options = append(options, toSprintf("%s (%s)", a.ID, a.Time.Format("2006-01-02 15:04:05")))
		}
		picked, err := prompter.Select("Which archive?", options)
		if err != nil {
			return "", "", err
		}
		return "", strings.Fields(picked)[0], nil
	}
	return "", "", invalidBackupType(typeFlag)
}
