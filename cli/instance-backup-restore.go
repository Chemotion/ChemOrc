package cli

import (
	"fmt"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/spf13/cobra"
)

// The flags of `instance backup restore` that answer its questions; quiet
// mode needs one of each pair.
const (
	flagTakeName      = "take-name"
	flagNewName       = "new-name"
	flagMoveBackups   = "move-backups"
	flagKeepBackups   = "keep-backups"
	flagMoveSchedules = "move-schedules"
	flagDropSchedules = "drop-schedules"
	flagRemoveRetired = "remove-retired"
	flagKeepRetired   = "keep-retired"
)

// replaceInstance is engine.InstanceReplace; tests replace it.
var replaceInstance = engine.InstanceReplace

var restoreActiveCmd = &cobra.Command{
	Use:   "restore [<stamp> | <archive id>]",
	Short: "Restore an instance from a full snapshot or an archive: a new instance replaces it, the old one is kept, retired",
	Long: "Restore an instance by replacement: the old instance is turned off and kept as retired-<name>-<YYYYMMDD>, untouched; " +
		"a new instance, with a new suffix, is made from the snapshot and takes over its address and port (and, if you agree, its name, " +
		"backups and schedules). Without a stamp, the newest full snapshot is restored: this is also how a failed upgrade is rolled back. " +
		"Any failure undoes everything. Database-only snapshots (--db-only) can't be restored. " +
		"With --" + core.RemoteFlag + " the snapshot or archive comes from the remote place of its kind (`instance backup list --" + core.RemoteFlag + "`).",
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		instanceName, err := targetInstance(cmd)
		if err != nil {
			return err
		}
		if core.IsRetired(instanceName) {
			return toError("%s is retired: restore the instance that replaced it", instanceName)
		}
		target := ""
		if len(args) > 0 {
			target = args[0]
		}
		remote := core.ToBool(flagVal(cmd, core.RemoteFlag))
		var stamp, archiveID string
		if remote {
			stamp, archiveID, err = remoteRestoreSource(cmd, instanceName, target)
		} else {
			stamp, archiveID, err = restoreSource(cmd, instanceName, target)
		}
		if err != nil {
			return err
		}
		if err := checkRestoreType(cmd, target, archiveID != ""); err != nil {
			return err
		}
		if archiveID == "" && !remote {
			if err := ensureRestoreKeys(cmd, instanceName, stamp); err != nil {
				return err
			}
		}
		opts, err := restoreChoices(cmd, instanceName)
		if err != nil {
			return err
		}
		from := "snapshot " + stamp
		if stamp == "" && archiveID == "" {
			from = "its newest full snapshot"
		} else if archiveID != "" {
			from = "archive " + archiveID
		}
		if remote {
			from += " at its remote place"
		}
		ok, err := confirmAction(toSprintf("Restore %s from %s: turn it off, keep it as a retired instance and build a new one in its place?", instanceName, from), true, "")
		if err != nil || !ok {
			if err == nil {
				core.ZBoth.Info().Msg("Operation cancelled.")
			}
			return err
		}
		wanted := stamp // a failed fetch leaves no stamp to name
		switch {
		case remote && archiveID != "":
			core.ZBoth.Info().Msgf("Making a snapshot of %s from archive %s at its remote place first...", instanceName, archiveID)
			if stamp, err = remoteArchiveToSet(instanceName, archiveID); err != nil {
				return toError("could not restore archive %s from the remote place: %w", archiveID, err)
			}
		case remote:
			core.ZBoth.Info().Msgf("Fetching snapshot %s of %s from its remote place first...", stamp, instanceName)
			if stamp, err = fetchRemoteSnapshot(instanceName, stamp); err != nil {
				return toError("could not fetch snapshot %s from the remote place: %w", wanted, err)
			}
			if !core.DryRun() {
				if err := ensureRestoreKeys(cmd, instanceName, stamp); err != nil {
					return err
				}
			}
		case archiveID != "":
			core.ZBoth.Info().Msgf("Making a snapshot of %s from archive %s first...", instanceName, archiveID)
			if stamp, err = backup.ArchiveToSnapshotSet(instanceName, archiveID); err != nil {
				return toError("could not restore archive %s: %w", archiveID, err)
			}
		}
		if core.DryRun() && (remote || archiveID != "") {
			// no snapshot was made, so there is none to plan the rest with
			core.LogInfo("[DRY-RUN] would then turn %s off, keep it as a retired instance and build a new one from that snapshot", instanceName)
			return nil
		}
		opts.Stamp = stamp
		res, err := replaceInstance(instanceName, opts)
		if err != nil {
			return toError("restore failed: %w", err)
		}
		if core.DryRun() {
			return nil
		}
		core.ZBoth.Info().Msgf("Restored %s from snapshot %s: %s now runs as %s; the old instance is %s.", instanceName, res.Stamp, res.NewName, res.Internal.New,
			map[bool]string{true: "removed", false: res.RetiredName + " (retired, off)"}[res.RetiredRemoved])
		core.ZBoth.Info().Msg("What changed, for scripts that use these names (refer to instances by their given name to be safe):")
		for _, line := range engine.PortingSummary(res) {
			core.ZBoth.Info().Msg("  " + line)
		}
		if !res.RetiredRemoved {
			core.ZBoth.Info().Msgf("Remove %s when it is no longer needed (`%s instance maintain remove -n %s`); `system maintain cleanup` suggests it too.", res.RetiredName, core.CommandForCLI, res.RetiredName)
		}
		return nil
	},
}

// checkRestoreType refuses a target that is not of the kind --type names.
func checkRestoreType(cmd *cobra.Command, target string, isArchive bool) error {
	typeFlag, err := backupTypeFlag(cmd)
	if err != nil || typeFlag == "" || target == "" {
		return err
	}
	found := core.BackupKindSnapshot
	if isArchive {
		found = core.BackupKindArchive
	}
	if typeFlag != found {
		return toError("%s is of the kind %s, not %s as --type says", target, found, typeFlag)
	}
	return nil
}

// ensureRestoreKeys makes sure the key of the snapshot of stamp (""
// the newest full one) is known, before anything is asked or changed.
func ensureRestoreKeys(cmd *cobra.Command, instanceName, stamp string) error {
	full, err := backup.RestorableSnapshots(instanceName)
	if err != nil {
		return err
	}
	for i, s := range full {
		if s.TimestampStr == stamp || (stamp == "" && i == 0) {
			set := backup.SnapshotSetOf(instanceName, s)
			return ensureSetKeys(cmd, set.DB, set.Data, set.Folder, set.Settings, set.Secrets, set.Compose)
		}
	}
	return ensureSetKeys(cmd)
}

// restoreSource resolves what is restored: a snapshot stamp (or a unique
// start of it), an archive ID, or with no target the --type (asked
// interactively; snapshot in quiet mode). A snapshot that isn't full is
// refused with the reason. An empty stamp and ID mean the newest full
// snapshot.
func restoreSource(cmd *cobra.Command, instanceName, target string) (stamp, archiveID string, err error) {
	snapshots, err := backup.GetSnapshotsInfo(instanceName)
	if err != nil {
		return "", "", toError("failed to list snapshots: %w", err)
	}
	if target != "" {
		// a whole stamp settles it; otherwise the archives matter too
		var archives []backup.ResticSnapshotInfo
		var errArchives error
		if !exactSnapshot(target, snapshots) {
			if core.DryRun() && !readsLikeStamp(target) {
				return "", target, nil // a dry run doesn't open the archives to look
			}
			archives, errArchives = backup.ResticSnapshots(instanceName)
		}
		stamp, archiveID, err = pickRestoreTarget(target, snapshots, archives)
		if err != nil && errArchives != nil {
			return "", "", toError("%w; the archives of %s could not be listed: %w", err, instanceName, errArchives)
		}
		return stamp, archiveID, err
	}

	typeFlag, err := backupTypeFlag(cmd)
	if err != nil {
		return "", "", err
	}
	if typeFlag == "" && !quietMode() {
		if typeFlag, err = prompter.Select("Restore from:", []string{core.BackupKindSnapshot, core.BackupKindArchive}); err != nil {
			return "", "", err
		}
	}
	switch typeFlag {
	case "", core.BackupKindSnapshot:
		full, err := backup.RestorableSnapshots(instanceName)
		if err != nil {
			return "", "", err
		}
		if len(full) == 0 {
			return "", "", toError("%s has no full snapshot to restore; take one with `instance backup snapshot`", instanceName)
		}
		if quietMode() {
			return "", "", nil // the newest, which the restore names
		}
		options := make([]string, len(full))
		for i, s := range full {
			options[i] = snapshotChoiceLabel(s, i == 0)
		}
		picked, err := prompter.Select("Which snapshot?", options)
		if err != nil {
			return "", "", err
		}
		return strings.Fields(picked)[0], "", nil
	case core.BackupKindArchive:
		if core.DryRun() {
			return "", "", errDryRunArchives()
		}
		archives, err := backup.ResticSnapshots(instanceName)
		if err != nil {
			return "", "", toError("failed to list restic archives: %w", err)
		}
		if len(archives) == 0 {
			return "", "", toError("no restic archives found")
		}
		if quietMode() {
			return "", "", toError("give the archive's ID as an argument in quiet mode")
		}
		var options []string
		for _, a := range archives {
			options = append(options, fmt.Sprintf("%s (%s)", a.ID, a.Time.Format("2006-01-02 15:04:05")))
		}
		picked, err := prompter.Select("Which archive?", options)
		if err != nil {
			return "", "", err
		}
		return "", strings.Fields(picked)[0], nil
	}
	return "", "", invalidBackupType(typeFlag)
}

// exactSnapshot reports whether target is the whole stamp of a snapshot.
func exactSnapshot(target string, snapshots []backup.SnapshotInfo) bool {
	for _, s := range snapshots {
		if s.TimestampStr == target {
			return true
		}
	}
	return false
}

// readsLikeStamp tells whether target can be a snapshot's stamp or the start of
// one, as an archive's ID hardly ever can.
func readsLikeStamp(target string) bool { return strings.Trim(target, "0123456789-") == "" }

// errDryRunArchives: an archive can only be picked from the list, which a dry
// run does not read.
func errDryRunArchives() error {
	return toError("a dry run does not open the archives, so there is no list to choose from: give the archive's ID as an argument")
}

// pickRestoreTarget says which snapshot or archive a target (a stamp, an
// archive ID, or the start of either) names. A whole stamp is that snapshot;
// otherwise a target that starts more than one snapshot stamp or archive ID
// (counting both kinds) is refused, with the candidates listed.
func pickRestoreTarget(target string, snapshots []backup.SnapshotInfo, archives []backup.ResticSnapshotInfo) (stamp, archiveID string, err error) {
	var candidates []string
	var picked backup.SnapshotInfo
	for _, s := range snapshots {
		if s.TimestampStr == target {
			picked, candidates = s, []string{"snapshot " + s.TimestampStr}
			break
		}
		if strings.HasPrefix(s.TimestampStr, target) {
			picked = s
			candidates = append(candidates, "snapshot "+s.TimestampStr)
		}
	}
	snapshotCandidates := len(candidates)
	var archiveFound string
	if snapshotCandidates == 0 || !exactSnapshot(target, snapshots) {
		for _, a := range archives {
			if a.ID == target {
				archiveFound, candidates = a.ID, append(candidates[:snapshotCandidates:snapshotCandidates], "archive "+a.ID)
				break
			}
			if strings.HasPrefix(a.ID, target) {
				archiveFound = a.ID
				candidates = append(candidates, "archive "+a.ID)
			}
		}
	}
	switch {
	case len(candidates) > 1:
		return "", "", toError("%q matches more than one snapshot or archive; give more of it. It matches: %s", target, strings.Join(candidates, ", "))
	case snapshotCandidates == 1:
		if !picked.Full {
			return "", "", toError("%s", backup.NotRestorableReason(picked))
		}
		return picked.TimestampStr, "", nil
	case archiveFound != "":
		return "", archiveFound, nil
	}
	return "", "", toError("%q is neither a snapshot stamp nor an archive ID (see `instance backup list`)", target)
}

// pairChoice answers a question by its pair of flags (yes, no); interactive
// without them it asks (def is the default); quiet mode without them adds
// the pair to missing.
func pairChoice(cmd *cobra.Command, yes, no, question string, def bool, missing *[]string) (bool, error) {
	y, n := core.ToBool(flagVal(cmd, yes)), core.ToBool(flagVal(cmd, no))
	switch {
	case y && n:
		return false, toError("--%s and --%s contradict each other", yes, no)
	case y:
		return true, nil
	case n:
		return false, nil
	case quietMode():
		*missing = append(*missing, "--"+yes+" or --"+no)
		return def, nil
	}
	return prompter.Confirm(question, def)
}

// restoreChoices asks the questions of a restore by replacement, or reads
// their answers from the flags: whether the new instance takes the old
// name (declining asks again, with a warning, then for a name), whether
// the backups and the schedules move (default yes), and whether the
// retired instance goes (kept by default; not asked when it is not
// running, as a broken or stopped one is kept). Quiet mode refuses unless
// every choice is given.
func restoreChoices(cmd *cobra.Command, instanceName string) (engine.ReplaceOptions, error) {
	var opts engine.ReplaceOptions
	var missing []string
	newName := flagVal(cmd, flagNewName)
	switch {
	case core.ToBool(flagVal(cmd, flagTakeName)) && newName != "":
		return opts, toError("--%s and --%s contradict each other", flagTakeName, flagNewName)
	case core.ToBool(flagVal(cmd, flagTakeName)):
		opts.TakeName = true
	case newName != "":
		if err := newInstanceValidate(newName); err != nil {
			return opts, err
		}
		opts.NewName = newName
	case quietMode():
		missing = append(missing, "--"+flagTakeName+" or --"+flagNewName)
	default:
		take, err := prompter.Confirm(toSprintf("Should the new instance take the name %q (scripts and schedules that use it keep working)?", instanceName), true)
		if err != nil {
			return opts, err
		}
		if !take {
			sure, err := prompter.Confirm(toSprintf("Scripts, schedules and bookmarks that refer to %q may break, and %q becomes the retired instance's. Use another name anyway?", instanceName, instanceName), false)
			if err != nil {
				return opts, err
			}
			take = !sure
		}
		if take {
			opts.TakeName = true
		} else {
			name, err := prompter.String("Name of the new instance", newInstanceValidate)
			if err != nil {
				return opts, err
			}
			opts.NewName = name
		}
	}
	var err error
	if opts.MoveBackups, err = pairChoice(cmd, flagMoveBackups, flagKeepBackups,
		"Move the backups (snapshots, the archive and its password) to the new instance, as one continuous history?", true, &missing); err != nil {
		return opts, err
	}
	if sched, errSched := backup.GetBackupSchedule(instanceName); errSched == nil && sched.Supported && sched.Any() {
		if opts.MoveSchedules, err = pairChoice(cmd, flagMoveSchedules, flagDropSchedules,
			"Move the backup schedules to the new instance (the retired one keeps none)?", true, &missing); err != nil {
			return opts, err
		}
	}
	running := core.InstanceStatus(instanceName) == core.StatusUp
	switch {
	case core.ToBool(flagVal(cmd, flagRemoveRetired)) && core.ToBool(flagVal(cmd, flagKeepRetired)):
		return opts, toError("--%s and --%s contradict each other", flagRemoveRetired, flagKeepRetired)
	case core.ToBool(flagVal(cmd, flagRemoveRetired)):
		opts.RemoveRetired = true
	case core.ToBool(flagVal(cmd, flagKeepRetired)), !running:
		// a broken or stopped instance is kept: there may be something to look at
	case quietMode():
		missing = append(missing, "--"+flagRemoveRetired+" or --"+flagKeepRetired)
	default:
		if opts.RemoveRetired, err = prompter.Confirm("Remove the old instance once the new one runs? (No keeps it, retired and off)", false); err != nil {
			return opts, err
		}
	}
	if len(missing) > 0 {
		return opts, toError("quiet mode doesn't guess the choices of a restore; give %s", strings.Join(missing, ", "))
	}
	return opts, nil
}

// snapshotChoiceLabel is "<stamp>  taken <time>, ELN <version>[  (newest)]";
// the stamp comes first, as the choice.
func snapshotChoiceLabel(s backup.SnapshotInfo, newest bool) string {
	version := s.ELNVersion
	if version == "" {
		version = "unknown"
	}
	label := fmt.Sprintf("%s  taken %s, ELN %s", s.TimestampStr, s.Time.Format("2006-01-02 15:04:05"), version)
	if newest {
		label += "  (newest)"
	}
	return label
}

const startNowQuestion = "Start the instance now?"

// startInstance is engine.InstanceStart; tests replace it.
var startInstance = engine.InstanceStart

// offerStartAfterRestore starts givenName after a restore into a new
// instance when it isn't running: with --start, or when the user agrees
// (default yes). Quiet mode without --start leaves it stopped.
func offerStartAfterRestore(cmd *cobra.Command, givenName string) error {
	return offerStart(cmd, givenName, startNowQuestion)
}

// offerStart is offerStartAfterRestore with its own question: `instance new
// duplicate local` asks about the new instance. The upgrades use it too.
// Where nobody can answer, the instance is left stopped as in quiet mode.
func offerStart(cmd *cobra.Command, givenName, question string) error {
	if core.DryRun() || core.InstanceStatus(givenName) == core.StatusUp {
		return nil
	}
	start, _ := cmd.Flags().GetBool("start")
	if !cmd.Flags().Changed("start") {
		if quietMode() || !stdinIsTerminal() {
			// what was asked for is done: that nobody can answer is no failure
			core.ZBoth.Info().Msgf("%s is stopped: start it with `%s on -i %s` (or pass --start next time).", givenName, core.CommandForCLI, givenName)
			return nil
		}
		var err error
		if start, err = prompter.Confirm(question, true); err != nil {
			return err
		}
	}
	if !start {
		core.ZBoth.Info().Msgf("%s is stopped: start it with `%s on -i %s`.", givenName, core.CommandForCLI, givenName)
		return nil
	}
	return startInstance(givenName)
}

func init() {
	restoreActiveCmd.Flags().StringP("name", "n", "", "Name of the instance to restore (default: the selected one)")
	restoreActiveCmd.Flags().String("type", "", "Without a target: restore from a 'snapshot' (the newest full one in quiet mode) or an 'archive' (quiet mode: give the archive's ID as the argument)")
	restoreActiveCmd.Flags().Bool(core.RemoteFlag, false, "Restore from the remote place of the snapshots or archives (instance settings backups): the snapshot is fetched first, or the archive made into one; see `instance backup list --"+core.RemoteFlag+"`")
	restoreActiveCmd.Flags().Bool(flagTakeName, false, "The new instance takes the old one's name (quiet mode: this or --new-name)")
	restoreActiveCmd.Flags().String(flagNewName, "", "The new instance's name, when it doesn't take the old one's")
	restoreActiveCmd.Flags().Bool(flagMoveBackups, false, "Move the backups (snapshots, archive, password) to the new instance")
	restoreActiveCmd.Flags().Bool(flagKeepBackups, false, "Leave the backups with the retired instance")
	restoreActiveCmd.Flags().Bool(flagMoveSchedules, false, "Move the backup schedules to the new instance")
	restoreActiveCmd.Flags().Bool(flagDropSchedules, false, "Drop the backup schedules (the retired instance keeps none)")
	restoreActiveCmd.Flags().Bool(flagRemoveRetired, false, "Remove the old instance once the new one runs")
	restoreActiveCmd.Flags().Bool(flagKeepRetired, false, "Keep the old instance, retired and off")
	addKeyFileFlag(restoreActiveCmd)
}
