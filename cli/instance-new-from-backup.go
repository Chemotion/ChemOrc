package cli

import (
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/spf13/cobra"
)

var restoreInstanceRootCmd = &cobra.Command{
	Use:         "from-backup",
	Annotations: traits(namesNewInstance),
	Args:        cobra.NoArgs,
	Short:       "Restore an instance of " + core.NameCLI + " from backup files, or rebuild a site from its copied backups (--scan)",
	Long: "Restore one instance from named backup files (--db, --data; the rest of their snapshot set is found next to them), " +
		"or, with --snapshot-location <location>, rebuild the instances whose snapshots are at a remote place, the same way, " +
		"or, with --archive-location <location>, rebuild the instances whose archives are in a bucket or on a server (their password, and logins in files, are asked for: --storage-logins-file, --storage-key-file, --archive-password-file, or all taken from a copy of the old installation's " + core.CredentialsFilename + " given with --credentials-file; the archives stay there and the new instance goes on using them), " +
		"or, with --scan <folder>, rebuild the instances whose backups were copied into that folder from another machine " +
		"(instances/<name>/backup and instances/<name>/archive, opened with the password in the folder's " + core.CredentialsFilename + " or in the copy given with --credentials-file, or chemCLI 0.2's backup.sql.gz and backup.data.tar.gz): " +
		"each under its own name, address and port, from its newest full snapshot (or the one chosen), from its newest archive when no snapshot survived. " +
		"Each is started and checked; one summary at the end. Quiet mode needs --instances and the answers (--copy-backups or --leave-backups, " +
		"--recreate-schedules or --skip-schedules).",
	RunE: func(cmd *cobra.Command, _ []string) error {
		var ways []string
		for _, f := range []string{flagScan, flagArchiveLocation, flagSnapshotLocation} {
			if flagChanged(cmd, f) {
				ways = append(ways, "--"+f)
			}
		}
		if len(ways) > 1 {
			return toError("%s are ways to find the backups; give one", strings.Join(ways, " and "))
		}
		if flagChanged(cmd, flagCredentialsFile) {
			f := flagVal(cmd, flagCredentialsFile)
			if _, err := backup.AddCredentialsFile(f); err != nil {
				return toError("cannot use the credentials file %s: %w", f, err)
			}
		}
		switch {
		case flagChanged(cmd, flagScan):
			return recoverFromScan(cmd, flagVal(cmd, flagScan))
		case flagChanged(cmd, flagArchiveLocation):
			return recoverFromLocation(cmd, flagArchiveLocation)
		case flagChanged(cmd, flagSnapshotLocation):
			return recoverFromLocation(cmd, flagSnapshotLocation)
		}
		if flagChanged(cmd, flagInstances) {
			return toError("--%s goes with --%s, --%s or --%s", flagInstances, flagScan, flagArchiveLocation, flagSnapshotLocation)
		}
		db, err := resolveString(cmd, "db", "Please enter the absolute path of your database backup file (e.g. /path/to/backup.sql.gz)", fileValidate)
		if err != nil {
			return err
		}
		data, err := resolveString(cmd, "data", "Please enter the absolute path of your data backup file (e.g. /path/to/backup.data.tar.gz)", fileValidate)
		if err != nil {
			return err
		}
		// The instance folder: --folder, else the one of the dump's set.
		folder := ""
		if flagChanged(cmd, "folder") {
			folder = flagVal(cmd, "folder")
			if err := fileValidate(folder); err != nil {
				return toError("cannot use the folder archive %q: %w", folder, err)
			}
		} else if p := backup.SetFileFor(db, core.SnapshotFolderSuffix); p != "" && strings.HasSuffix(backup.PlainName(db), core.SnapshotDBSuffix) {
			folder = p
			core.ZBoth.Info().Msgf("Restoring the instance folder of the snapshot too (%s).", p)
		}
		details := make(map[string]string)
		// The settings (services, networks, configuration keys): --settings,
		// else the ones next to the dump (InstanceRestore looks for them).
		if flagChanged(cmd, "settings") {
			details[engine.DetailSettings] = flagVal(cmd, "settings")
			if err := fileValidate(details[engine.DetailSettings]); err != nil {
				return toError("cannot use settings file %q: %w", details[engine.DetailSettings], err)
			}
		}
		// The keys of the dump: --secrets, else the .secrets.env next to the
		// dump (InstanceRestore looks for it).
		if flagChanged(cmd, "secrets") {
			details["secrets"] = flagVal(cmd, "secrets")
			if err := fileValidate(details["secrets"]); err != nil {
				return toError("cannot use secrets file %q: %w", details["secrets"], err)
			}
		}
		// The compose files of the snapshot set the dump belongs to: they
		// bring its ELN release and the admin's file (no question then).
		if archive := backup.ComposeArchiveForFile(db); archive != "" && core.ExistingFile(archive) {
			details[engine.DetailComposeArchive] = archive
		}
		// an encrypted set opens only with its key: asked for before anything else
		if err := ensureSetKeys(cmd, db, data, folder, details[engine.DetailSettings], details["secrets"], details[engine.DetailComposeArchive],
			backup.SetFileFor(db, core.SnapshotSettingsSuffix), backup.SetFileFor(db, core.SnapshotSecretsSuffix)); err != nil {
			return err
		}
		firstInstance := len(core.AllInstances()) == 0
		create, err := processInstanceCreateCmd(cmd, details)
		if err != nil {
			return err
		}
		if !create {
			return nil
		}
		if firstInstance {
			if err := offerAdoptInstallation(db, core.ToBool(flagVal(cmd, flagAdoptInstallation))); err != nil {
				return err
			}
		}
		if err := engine.InstanceRestore(details, db, data, folder); err != nil {
			return toError("restore failed: %w", err)
		}
		return offerStartAfterRestore(cmd, details["givenName"])
	},
}

// offerAdoptInstallation, for the first instance of a work folder restored
// from a snapshot that carries another installation's key, asks whether
// this installation takes that identity over, so that a site restored after
// a disaster keeps it (its id, its proxy's names, its telemetry history).
// --adopt-installation (flagged) answers yes; without it, quiet mode never
// adopts.
func offerAdoptInstallation(db string, flagged bool) error {
	return engine.OfferInstallationOfDump(db, func(id string) (bool, string, error) {
		return askAdoptInstallation(id, flagged)
	})
}

// askAdoptInstallation is the question of offerAdoptInstallation, for the
// installation of id.
func askAdoptInstallation(id string, flagged bool) (adopt bool, reason string, err error) {
	if flagged {
		return true, "--" + flagAdoptInstallation, nil
	}
	if quietMode() {
		return false, "quiet mode, no --" + flagAdoptInstallation, nil
	}
	core.ZBoth.Info().Msgf("This backup was made by another %s installation (id %s; this one is %s).", core.NameCLI, id, core.InstallationID())
	adopt, err = prompter.Confirm("Take over that installation's identity, e.g. to recover its site after a disaster?", false)
	return adopt, "asked", err
}

func init() {
	restoreInstanceRootCmd.Flags().StringP("name", "n", "must.be.given", "Name for the new instance")
	restoreInstanceRootCmd.Flags().String("suffix", "", "An assigned suffix, instead of a random one (default: random). Use only if necessary.")
	restoreInstanceRootCmd.Flags().String("use", core.ComposeEmbedded, composeUseHelp("create the instance with")+"; without --use, the backup's own when it has one")
	restoreInstanceRootCmd.Flags().String("address", core.AddressDefault, "Web-address (or hostname) for accessing the instance")
	restoreInstanceRootCmd.Flags().String("db", "", "Absolute path to the database backup file (e.g. /my/path/backup.sql.gz)")
	restoreInstanceRootCmd.Flags().String("data", "", "Absolute path to the database backup file (e.g. /my/path/backup.data.tar.gz)")
	restoreInstanceRootCmd.Flags().String("folder", "", "Path to the snapshot's instance folder archive (.folder.tar.gz: compose files, .env, shared/, services/); by default the one next to --db")
	restoreInstanceRootCmd.Flags().String("settings", "", "Path to the snapshot's settings (.settings.yml: services, networks, configuration); by default the one next to --db")
	restoreInstanceRootCmd.Flags().Bool("start", false, "Start the new instance after a successful restore (default: ask, or no in quiet mode)")
	addKeyFileFlag(restoreInstanceRootCmd)
	restoreInstanceRootCmd.Flags().String("secrets", "", "Path to the snapshot's .secrets.env (OTP_SECRET_KEY etc.); by default the one next to --db is used. Without it users lose their two-factor authentication")
}
