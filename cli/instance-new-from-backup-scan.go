package cli

import (
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/spf13/cobra"
)

// The flags of `instance new from-backup --scan` and of the locations: which instances,
// and the answers to its questions; quiet mode needs --instances, and one
// of each pair that applies.
const (
	flagScan              = "scan"
	flagCredentialsFile   = "credentials-file"
	flagInstances         = "instances"
	flagRecreateSchedules = "recreate-schedules"
	flagSkipSchedules     = "skip-schedules"
	flagCopyBackups       = "copy-backups"
	flagLeaveBackups      = "leave-backups"
	flagAdoptInstallation = "adopt-installation"
)

// singleRestoreFlags are the flags of a restore from named files, which a
// scan takes none of: it rebuilds each instance under its own name and
// address, from its own files, and always starts them (the health check).
var singleRestoreFlags = []string{"db", "data", "folder", "settings", "secrets", "name", "suffix", "address", "use", "start"} // not --key-file: both take it

// Seams of the recovery; tests replace them.
var (
	scanForRecovery   = engine.ScanForRecovery
	recoverySourcesAt = engine.RecoverySourcesAt
	// recoverySourcesAtSnapshots finds the instances at a snapshot place
	recoverySourcesAtSnapshots = engine.RecoverySourcesAtSnapshots
	prepareRecovery            = engine.PrepareRecovery
	recoverInstance            = engine.RecoverInstance
	recoverSite                = engine.RecoverSite
)

// checkRecoveryFlags refuses the flags that would do nothing: the answers of
// a rebuild without one, the logins of a remote place without a location,
// and the identity of another installation where instances exist.
func checkRecoveryFlags(cmd *cobra.Command) error {
	atLocation := flagChanged(cmd, flagArchiveLocation) || flagChanged(cmd, flagSnapshotLocation)
	if !atLocation && !flagChanged(cmd, flagScan) {
		for _, f := range []string{flagInstances, flagRecreateSchedules, flagSkipSchedules, flagCopyBackups, flagLeaveBackups} {
			if flagChanged(cmd, f) {
				return toError("--%s goes with --%s, --%s or --%s", f, flagScan, flagArchiveLocation, flagSnapshotLocation)
			}
		}
	}
	if !atLocation {
		for _, f := range []string{flagStorageLoginsFile, flagStorageKeyFile, flagArchivePasswordFile} {
			if flagChanged(cmd, f) {
				return toError("--%s goes with --%s or --%s", f, flagArchiveLocation, flagSnapshotLocation)
			}
		}
	}
	if core.ToBool(flagVal(cmd, flagAdoptInstallation)) && len(core.AllInstances()) > 0 {
		return toError("--%s works only in a work folder without instances", flagAdoptInstallation)
	}
	return nil
}

// recoverFromScan is `instance new from-backup --scan <folder>`: it lists the
// instances whose backups folder holds (engine.ScanForRecovery), rebuilds the
// chosen ones one after the other, a failure not stopping the rest, and
// ends with one summary; it fails when any instance failed.
func recoverFromScan(cmd *cobra.Command, folder string) error {
	if err := rejectSingleRestoreFlags(cmd, flagScan); err != nil {
		return err
	}
	if err := fileValidateDir(folder); err != nil {
		return err
	}
	sources, err := scanForRecovery(folder)
	if err != nil {
		return toError("could not scan %s: %w", folder, err)
	}
	if len(sources) == 0 {
		return toError("found no backups in %s: it should hold instances/<name>/backup (full snapshot sets), instances/<name>/archive (opened with the %s of the installation that made it) or chemCLI 0.2's backup.sql.gz and backup.data.tar.gz", folder, core.CredentialsFilename)
	}
	core.ZBoth.Info().Msgf("Found the backups of %d instance(s) in %s:", len(sources), folder)
	return recoverSources(cmd, sources)
}

// rejectSingleRestoreFlags refuses the flags of a restore from named files
// next to flag, which rebuilds each instance from its own files.
func rejectSingleRestoreFlags(cmd *cobra.Command, flag string) error {
	for _, f := range singleRestoreFlags {
		if flagChanged(cmd, f) {
			return toError("--%s rebuilds each instance under its own name and address from its own files; it takes none of --%s", flag, strings.Join(singleRestoreFlags, ", --"))
		}
	}
	return nil
}

// recoverFromLocation is `instance new from-backup --archive-location
// <location>` (or --snapshot-location, flag): the instances whose archives
// or snapshots are in a bucket or on a server (engine.RecoverySourcesAt,
// engine.RecoverySourcesAtSnapshots), rebuilt as --scan rebuilds them.
func recoverFromLocation(cmd *cobra.Command, flag string) error {
	kinds, find := "archives", recoverySourcesAt
	if flag == flagSnapshotLocation {
		kinds, find = "snapshots", recoverySourcesAtSnapshots
	}
	if err := rejectSingleRestoreFlags(cmd, flag); err != nil {
		return err
	}
	kind := core.BackupKindArchive
	if flag == flagSnapshotLocation {
		kind = core.BackupKindSnapshot
	}
	password, err := archivePasswordFromFlag(cmd)
	if err != nil {
		return err
	}
	// a copy of the credentials file has the logins; the login flags win
	l := backup.RemotePlace{Location: strings.TrimSpace(flagVal(cmd, flag))}
	if flagChanged(cmd, flagStorageLoginsFile) || flagChanged(cmd, flagStorageKeyFile) || !backup.FillFromGiven(kind, &l, &password) {
		if l, err = gatherLocation(cmd, backup.PlaceInfo{}, flag); err != nil {
			return err
		}
		if password == "" {
			backup.FillFromGiven(kind, &l, &password)
		}
	}
	if password == "" {
		if quietMode() {
			return toError("quiet mode needs --%s: the password of the %s at %s", flagArchivePasswordFile, kinds, locationOf(l.Location))
		}
		if password, err = hiddenInput("Password of the " + kinds + " at " + locationOf(l.Location) + ":"); err != nil {
			return err
		}
	}
	sayChecking()
	sources, err := find(l, password)
	if err != nil {
		return err // names the location and the reason
	}
	if len(sources) == 0 && core.DryRun() {
		names := flagVal(cmd, flagInstances)
		if names == "" {
			names = "the instances you choose"
		}
		core.ZBoth.Info().Msgf("[DRY-RUN] Would rebuild %s from the %s at %s. A dry run does not read the place, so whether they are there was not checked.", names, kinds, locationOf(l.Location))
		return nil
	}
	if len(sources) == 0 {
		return toError("found no %s of instances at %s", kinds, locationOf(l.Location))
	}
	core.ZBoth.Info().Msgf("Found the %s of %d instance(s) at %s:", kinds, len(sources), locationOf(l.Location))
	return recoverSources(cmd, sources)
}

// recoverSources lists the sources found and rebuilds the chosen ones, one
// after the other, a failure not stopping the rest; one summary at the end.
func recoverSources(cmd *cobra.Command, sources []engine.RecoverySource) error {
	for _, s := range sources {
		line := "  " + s.Describe()
		if ok, why := s.Recoverable(); !ok {
			line += " (can't be rebuilt: " + why + ")"
		}
		core.ZBoth.Info().Msg(line)
	}

	chosen, err := chooseRecoverySources(cmd, sources)
	if err != nil || len(chosen) == 0 {
		if err == nil {
			core.ZBoth.Info().Msg("Nothing chosen; nothing rebuilt.")
		}
		return err
	}
	stamps, err := chooseRecoveryStamps(chosen)
	if err != nil {
		return err
	}
	// the keys of encrypted sets that the scan did not find
	var missingKeys []string
	for _, s := range chosen {
		missingKeys = append(missingKeys, s.NeededKeys(stamps[s.GivenName])...)
	}
	if err := ensureBackupKeys(cmd, missingKeys); err != nil {
		return err
	}
	opts, err := recoveryChoices(cmd, chosen)
	if err != nil {
		return err
	}
	names := make([]string, len(chosen))
	atLocation := map[string]string{}
	for i, s := range chosen {
		names[i] = s.GivenName
		if s.ArchiveLocation != "" {
			atLocation[s.GivenName] = "its archives stay at " + locationOf(s.ArchiveLocation)
		} else if s.SnapshotLocation != "" {
			atLocation[s.GivenName] = "its snapshots stay at " + locationOf(s.SnapshotLocation)
		}
	}
	if !quietMode() {
		ok, err := prompter.Confirm(toSprintf("Rebuild %s here, each under its own name and address, and start it?", strings.Join(names, ", ")), true)
		if err != nil || !ok {
			if err == nil {
				core.ZBoth.Info().Msg("Operation cancelled.")
			}
			return err
		}
	}
	flagged := core.ToBool(flagVal(cmd, flagAdoptInstallation))
	site, err := recoverSite(chosen, engine.SiteRecoveryOptions{
		Stamps:         stamps,
		RecoverOptions: opts,
		Prepare:        prepareRecovery,
		Rebuild:        recoverInstance,
		OfferAdoption: func(id string) (bool, string, error) {
			return askAdoptInstallation(id, flagged)
		},
	})
	if err != nil {
		return err
	}
	type outcome struct {
		name string
		res  engine.RecoverResult
		err  error
	}
	var outcomes []outcome
	for _, o := range site {
		outcomes = append(outcomes, outcome{name: o.Name, res: o.Result, err: o.Err})
	}
	if core.DryRun() {
		return nil
	}

	failed := 0
	core.ZBoth.Info().Msg("Recovery summary:")
	for _, o := range outcomes {
		if o.err != nil {
			failed++
			core.ZBoth.Error().Str("instance", o.name).Err(o.err).Msgf("  %s: FAILED: %v", o.name, o.err)
			continue
		}
		line := toSprintf("  %s: rebuilt from %s, runs at %s", o.name, o.res.From, o.res.Address)
		if o.res.BackupsCopied {
			if at := atLocation[o.name]; at != "" {
				line += "; " + at + " and it goes on using them"
			} else {
				line += "; its backups copied in"
			}
		}
		if o.res.ScheduleRecreated {
			line += "; its backup schedule set up again"
		}
		core.ZBoth.Info().Str("instance", o.name).Msg(line)
		for _, w := range o.res.Warnings {
			core.ZBoth.Warn().Str("instance", o.name).Msgf("  %s: %s", o.name, w)
		}
	}
	if failed > 0 {
		return toError("%d of %d instance(s) could not be recovered (see the summary above and %s)", failed, len(outcomes), core.LogDisplayName)
	}
	return nil
}

// fileValidateDir checks that path is a folder.
func fileValidateDir(path string) error {
	if !core.ExistingDir(path) {
		return toError("%s is not a folder", path)
	}
	return nil
}

// chooseRecoverySources picks the sources to rebuild: --instances (given
// names, comma-separated), else interactively (every recoverable one but
// retired ones preselected); quiet mode needs --instances.
func chooseRecoverySources(cmd *cobra.Command, sources []engine.RecoverySource) ([]engine.RecoverySource, error) {
	byName := map[string]engine.RecoverySource{}
	var recoverable []engine.RecoverySource
	for _, s := range sources {
		byName[s.GivenName] = s
		if ok, _ := s.Recoverable(); ok {
			recoverable = append(recoverable, s)
		}
	}
	var chosen []engine.RecoverySource
	reason := "named by --" + flagInstances
	switch {
	case flagChanged(cmd, flagInstances):
		for name := range strings.SplitSeq(flagVal(cmd, flagInstances), ",") {
			name = strings.TrimSpace(name)
			if name == "" || slices.Contains(sourceNames(chosen), name) {
				continue
			}
			s, ok := byName[name]
			if !ok {
				return nil, toError("found no backups of %q there (found: %s)", name, strings.Join(sourceNames(sources), ", "))
			}
			if ok, why := s.Recoverable(); !ok {
				return nil, toError("%s can't be rebuilt: %s", name, why)
			}
			chosen = append(chosen, s)
		}
	case quietMode():
		return nil, toError("quiet mode doesn't choose the instances to rebuild; name them with --%s %s", flagInstances, strings.Join(sourceNames(recoverable), ","))
	default:
		reason = "chosen"
		if len(recoverable) == 0 {
			return nil, toError("none of them can be rebuilt")
		}
		options := make([]string, len(recoverable))
		selected := make([]bool, len(recoverable))
		for i, s := range recoverable {
			options[i] = s.Describe()
			selected[i] = !s.Retired
		}
		picked, err := prompter.MultiSelect("Which instances should be rebuilt here?", options, selected)
		if err != nil {
			return nil, err
		}
		for _, i := range picked {
			chosen = append(chosen, recoverable[i])
		}
	}
	for _, s := range chosen {
		core.LogDecision(s.GivenName, "recover").Str("choice", "rebuild").Str("reason", reason).Msgf("%s is to be rebuilt from the backups found.", s.GivenName)
	}
	return chosen, nil
}

// sourceNames are the given names of sources.
func sourceNames(sources []engine.RecoverySource) []string {
	names := make([]string, len(sources))
	for i, s := range sources {
		names[i] = s.GivenName
	}
	return names
}

const newestArchiveChoice = "The newest archive (the snapshots are of an older instance of this name)"

// chooseRecoveryStamps asks, for each source with more than one full set,
// which set it is rebuilt from (the newest first, as the default). Sets of
// an older instance of the name come after the newest archive, which is no
// entry; neither is the choice of quiet mode, the newest.
func chooseRecoveryStamps(chosen []engine.RecoverySource) (map[string]string, error) {
	stamps := map[string]string{}
	if quietMode() {
		return stamps, nil
	}
	for _, s := range chosen {
		var options []string
		if s.ArchiveFirst() {
			options = append(options, newestArchiveChoice)
		}
		for i, set := range s.Sets {
			options = append(options, snapshotChoiceLabel(set, i == 0 && !s.ArchiveFirst()))
		}
		if len(s.Sets) == 0 {
			for _, set := range s.RemoteSets {
				if set.Full {
					options = append(options, toSprintf("%s (%s, at %s)", set.Stamp, set.Time.Local().Format("2006-01-02 15:04"), locationOf(s.SnapshotLocation)))
				}
			}
		}
		if len(options) < 2 {
			continue
		}
		picked, err := prompter.Select(toSprintf("Which snapshot of %s?", s.GivenName), options)
		if err != nil {
			return nil, err
		}
		if picked == newestArchiveChoice {
			continue
		}
		stamps[s.GivenName] = strings.Fields(picked)[0]
	}
	return stamps, nil
}

// recoveryChoices asks the questions of a recovery once for all the chosen
// instances, or reads their answers from the flags: whether the recorded
// backup schedules are set up again and whether the backups are copied
// into the new instances (both default yes; each only asked when it
// applies). Quiet mode refuses unless every choice that applies is given.
func recoveryChoices(cmd *cobra.Command, chosen []engine.RecoverySource) (engine.RecoverOptions, error) {
	var opts engine.RecoverOptions
	var missing []string
	var scheduled, withBackups, atLocation []string
	for _, s := range chosen {
		if s.HasSchedule() {
			scheduled = append(scheduled, s.GivenName)
		}
		if s.KeepsArchiveAt() {
			atLocation = append(atLocation, s.GivenName)
		}
		if s.HasBackupsToCopy() {
			withBackups = append(withBackups, s.GivenName)
		}
	}
	var err error
	if len(scheduled) > 0 {
		if opts.RecreateSchedule, err = pairChoice(cmd, flagRecreateSchedules, flagSkipSchedules,
			toSprintf("Set up the backup schedules the backups record again (%s)?", strings.Join(scheduled, ", ")), true, &missing); err != nil {
			return opts, err
		}
	}
	if len(withBackups) > 0 {
		if opts.CopyBackups, err = pairChoice(cmd, flagCopyBackups, flagLeaveBackups,
			toSprintf("Copy the backups found (snapshots, the archive and its password) into the new instances, as one continuous history (%s)? The folder scanned is left as it is", strings.Join(withBackups, ", ")), true, &missing); err != nil {
			return opts, err
		}
	}
	if len(atLocation) > 0 && len(withBackups) == 0 {
		// the archives at a location stay there: the instance goes on using
		// them, as one continuous history
		question := toSprintf("Keep using the backups at their remote place for the new instances (%s)? They stay where they are; the new instance adds to them and prunes them. Do this only if the old machine no longer sends or prunes there", strings.Join(atLocation, ", "))
		keep, err := pairChoice(cmd, flagCopyBackups, flagLeaveBackups, question, true, &missing)
		if err != nil {
			return opts, err
		}
		opts.CopyBackups = opts.CopyBackups || keep
	}
	if len(missing) > 0 {
		return opts, toError("quiet mode doesn't guess the choices of a recovery; give %s", strings.Join(missing, ", "))
	}
	core.LogDecision("", "recover").Bool("recreate schedules", opts.RecreateSchedule).Bool("copy backups", opts.CopyBackups).
		Msgf("Recovery choices: schedules set up again: %v; backups copied: %v.", opts.RecreateSchedule, opts.CopyBackups)
	return opts, nil
}

func init() {
	restoreInstanceRootCmd.Flags().String(flagScan, "", "Rebuild the instances whose backups were copied into this folder (instances/<name>/backup and archive, or chemCLI 0.2's backup files), each under its own name and address")
	restoreInstanceRootCmd.Flags().String(flagArchiveLocation, "", "Rebuild the instances whose archives are at this location (a bucket or server, restic's way: s3:https://host/bucket/folder); with --"+flagStorageLoginsFile+", --"+flagStorageKeyFile+" and --"+flagArchivePasswordFile+", else asked")
	restoreInstanceRootCmd.Flags().String(flagCredentialsFile, "", "A copy of the "+core.CredentialsFilename+" of the installation that made the backups: the logins of their remote places, the archive passwords and the backup keys; read for this run only")
	restoreInstanceRootCmd.Flags().String(flagSnapshotLocation, "", "Rebuild the instances whose snapshots are at this remote place (instance settings backups snapshots), each from its newest full snapshot there (or the one chosen); with the same login flags as --"+flagArchiveLocation)
	addLocationInputFlags(restoreInstanceRootCmd)
	restoreInstanceRootCmd.Flags().String(flagInstances, "", "When rebuilding (--scan or a location): the instances to rebuild, comma-separated (quiet mode needs it)")
	restoreInstanceRootCmd.Flags().Bool(flagRecreateSchedules, false, "When rebuilding (--scan or a location): set up the backup schedules the backups record again")
	restoreInstanceRootCmd.Flags().Bool(flagSkipSchedules, false, "When rebuilding (--scan or a location): don't set up the recorded backup schedules")
	restoreInstanceRootCmd.Flags().Bool(flagCopyBackups, false, "When rebuilding (--scan or a location): copy the backups found into the new instances")
	restoreInstanceRootCmd.Flags().Bool(flagLeaveBackups, false, "When rebuilding (--scan or a location): leave the backups found where they are")
	// --key-file: added with the flags of a restore from named files
	restoreInstanceRootCmd.Flags().Bool(flagAdoptInstallation, false, "Take over the identity of the installation that made the backup (into an empty work folder only; asked otherwise, never done in quiet mode without this)")
}
