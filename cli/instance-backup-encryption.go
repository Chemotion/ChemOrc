package cli

import (
	"os"
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/spf13/cobra"
)

// The flags of `instance backup encryption` and of the restores that may
// need a backup key.
const (
	flagNewKey             = "new-key"
	flagIUnderstandKeyLoss = "i-understand-key-loss"
	flagKeyFile            = "key-file"
	flagKeyID              = "key-id"
	flagOutput             = "output"
)

// archivesAlwaysEncrypted says what the switch does not cover.
const archivesAlwaysEncrypted = "This switch is for snapshot sets. Restic archives (`instance backup archive`) are always encrypted by restic; their password is their key."

// backupEncryptionCmd is the menu of `instance backup encryption`.
var backupEncryptionCmd = &cobra.Command{
	Use: "encryption",
	// the key and the settings are only read; a menu's choice is checked on its own
	Annotations: traits(readOnly),
	Short:       "Encrypt the snapshot sets of an instance (off by default), and export its key",
	Long:        "Encrypt the snapshot sets of an instance with age. " + archivesAlwaysEncrypted + " " + core.BackupKeyLossWarning,
	Args:        cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runMenu(cmd, labeledSubItems(cmd,
			[2]string{"status", "status - whether new snapshots are encrypted, and with which key"},
			[2]string{"on", "on - encrypt new snapshots"},
			[2]string{"off", "off - new snapshots are not encrypted (older ones stay as they are)"},
			[2]string{"key", "key - export the key, to keep a copy somewhere safe"},
		), "Choose a backup encryption operation:")
	},
}

// showEncryptionStatus prints the state of the encryption of instanceName.
func showEncryptionStatus(instanceName string) {
	s := backup.GetEncryptionStatus(instanceName)
	state := "off"
	if s.Enabled {
		state = "on"
	}
	core.ZBoth.Info().Msgf("Backup encryption of %s: %s.", instanceName, state)
	if s.KeyID != "" {
		where := "stored in " + s.KeyFile
		if !s.KeyStored {
			where = "NOT in " + core.CredentialsPath() + ": snapshots made with it need a copy of it (--" + flagKeyFile + ")"
		}
		core.ZBoth.Info().Msgf("  Key %s (%s, %s), %s.", s.KeyID, s.Format, s.Algorithm, where)
	}
	core.ZBoth.Info().Msg("  " + archivesAlwaysEncrypted)
	if s.KeyID != "" {
		core.ZBoth.Warn().Msg("  " + core.BackupKeyLossWarning)
	}
}

var backupEncryptionStatusCmd = &cobra.Command{
	Use:         "status",
	Annotations: traits(readOnly),
	Short:       "Show whether new snapshots of an instance are encrypted, and with which key",
	Args:        cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		instanceName, err := targetInstance(cmd)
		if err != nil {
			return err
		}
		showEncryptionStatus(instanceName)
		return nil
	},
}

var backupEncryptionOnCmd = &cobra.Command{
	Use:   "on",
	Short: "Encrypt the new snapshots of an instance (with its key; a new key the first time or with --" + flagNewKey + ")",
	Long: "Encrypt every file of the new snapshot sets of an instance with age, to a key kept in " + core.CredentialsFilename + " in the work folder, " +
		"outside the backups. The first time, or with --" + flagNewKey + ", a new key is made; older sets keep the key they were made with. " +
		core.BackupKeyLossWarning + " Quiet mode needs --" + flagIUnderstandKeyLoss + ". " + archivesAlwaysEncrypted,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		instanceName, err := targetInstance(cmd)
		if err != nil {
			return err
		}
		newKey := core.ToBool(flagVal(cmd, flagNewKey))
		understood := core.ToBool(flagVal(cmd, flagIUnderstandKeyLoss))
		core.ZBoth.Warn().Msg(core.BackupKeyLossWarning)
		core.ZBoth.Info().Msg(archivesAlwaysEncrypted)
		switch {
		case understood:
			core.LogDecision(instanceName, "backup encryption").Str("choice", "confirmed").Str("reason", "--"+flagIUnderstandKeyLoss).
				Msgf("The key-loss warning was acknowledged on the command line (--%s).", flagIUnderstandKeyLoss)
		case quietMode():
			return toError("switching backup encryption on needs --%s in quiet mode: %s", flagIUnderstandKeyLoss, core.BackupKeyLossWarning)
		default:
			ok, err := prompter.Confirm(toSprintf("Encrypt the new snapshots of %s? You must keep a copy of the key yourself.", instanceName), false)
			if err != nil {
				return err
			}
			if !ok {
				core.ZBoth.Info().Msg("Backup encryption was not switched on.")
				return nil
			}
		}
		status, made, err := backup.EncryptionOn(instanceName, newKey)
		if err != nil {
			return toError("could not switch backup encryption on: %w", err)
		}
		if core.DryRun() {
			return nil
		}
		if made {
			core.ZBoth.Info().Msgf("Made the backup key %s (%s) for %s: %s. The new snapshots are encrypted with it.", status.KeyID, status.Algorithm, instanceName, status.KeyFile)
			core.ZBoth.Info().Msgf("Keep a copy of it apart from the backups now: a copy of %s, or of the key alone: `%s instance backup encryption key export -n %s --output <file>`.", core.CredentialsFilename, core.CommandForCLI, instanceName)
		} else {
			core.ZBoth.Info().Msgf("The new snapshots of %s are encrypted with its key %s again.", instanceName, status.KeyID)
		}
		return nil
	},
}

var backupEncryptionOffCmd = &cobra.Command{
	Use:   "off",
	Short: "Stop encrypting the new snapshots of an instance (the encrypted ones stay restorable with their key)",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		instanceName, err := targetInstance(cmd)
		if err != nil {
			return err
		}
		if err := backup.EncryptionOff(instanceName); err != nil {
			return toError("could not switch backup encryption off: %w", err)
		}
		if core.DryRun() {
			return nil
		}
		s := backup.GetEncryptionStatus(instanceName)
		core.ZBoth.Info().Msgf("New snapshots of %s are not encrypted.", instanceName)
		if s.KeyID != "" {
			core.ZBoth.Info().Msgf("The snapshots encrypted before stay restorable with their key; keep %s.", core.CredentialsPath())
		}
		return nil
	},
}

// backupEncryptionKeyCmd groups what is done with the key.
var backupEncryptionKeyCmd = &cobra.Command{
	Use:         "key",
	Annotations: traits(readOnly),
	Short:       "Export the backup key of an instance",
	Args:        cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runMenu(cmd, labeledSubItems(cmd, [2]string{"export", "export - show the key or write it to a file"}), "Choose a key operation:")
	},
}

var backupEncryptionKeyExportCmd = &cobra.Command{
	Use:         "export",
	Annotations: traits(readOnly),
	Short:       "Show the backup key of an instance, or write it to a file (--" + flagOutput + "), to keep a copy apart from the backups",
	Long: "Show the backup key of an instance (an age identity file), or write it to a new, read-only file with --" + flagOutput + ". " +
		"Decrypt a file of a set without " + core.NameCLI + " with `age -d -i <key file> <file>.age > <file>` (age " + core.BackupAgeMinVersion + " or newer). " +
		core.BackupKeyLossWarning,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		instanceName, err := targetInstance(cmd)
		if err != nil {
			return err
		}
		output := flagVal(cmd, flagOutput)
		if output == "" && quietMode() {
			return toError("quiet mode prints nothing: give --%s <file> to export the key", flagOutput)
		}
		content, keyID, err := backup.ExportKey(instanceName, flagVal(cmd, flagKeyID))
		if err != nil {
			return toError("could not export the backup key: %w", err)
		}
		if output == "" {
			consoleln(string(content))
			core.ZBoth.Warn().Msg(core.BackupKeyLossWarning)
			return nil
		}
		if core.DryRun() {
			core.ZBoth.Info().Msgf("[DRY-RUN] would write the backup key %s to %s", keyID, output)
			return nil
		}
		if err := writeKeyCopy(output, content); err != nil {
			return toError("could not write the backup key to %s: %w", output, err)
		}
		core.ZBoth.Info().Msgf("Wrote the backup key %s to %s (read-only). Keep it somewhere safe, apart from the backups.", keyID, output)
		return nil
	},
}

// writeKeyCopy writes an exported key to path, a new file, read-only.
func writeKeyCopy(path string, content []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, core.PrivateFileMode)
	if err != nil {
		return err
	}
	if _, err := f.Write(content); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return err
	}
	return os.Chmod(path, core.BackupKeyFileMode)
}

// addKeyFileFlag gives a restore command --key-file.
func addKeyFileFlag(cmd *cobra.Command) {
	cmd.Flags().String(flagKeyFile, "", "A backup key file (age identity) for encrypted snapshots whose key is not in "+core.CredentialsFilename+"; used for this run only (more keys are asked for)")
}

// ensureBackupKeys makes sure the keys keyIDs are known before a restore
// changes anything: the files given with --key-file are read first; a key
// still missing is asked for (its key file's path) interactively, and
// refused with its id in quiet mode. A file that doesn't hold it is said so,
// and asked again.
func ensureBackupKeys(cmd *cobra.Command, keyIDs []string) error {
	if cmd != nil && cmd.Flags().Lookup(flagKeyFile) != nil && flagVal(cmd, flagKeyFile) != "" {
		f := flagVal(cmd, flagKeyFile)
		if _, err := backup.AddKeyFile(f); err != nil {
			return toError("cannot use the key file %s: %w", f, err)
		}
	}
	for _, id := range keyIDs {
		for !backup.HaveKey(id) {
			if quietMode() {
				return toError("the backup is encrypted with the key %s, which is not in %s; give its key file with --%s <file>", id, core.CredentialsPath(), flagKeyFile)
			}
			path, err := prompter.String(toSprintf("The backup is encrypted with the key %s, which is not in %s. Path of its key file:", id, core.CredentialsPath()), fileValidate)
			if err != nil {
				return err
			}
			ids, err := backup.AddKeyFile(strings.TrimSpace(path))
			if err != nil {
				core.ZBoth.Warn().Err(err).Msgf("%s can't be used as a key file", path)
				continue
			}
			if !slices.Contains(ids, id) {
				core.ZBoth.Warn().Msgf("%s holds the key(s) %s, not %s.", path, strings.Join(ids, ", "), id)
			}
		}
	}
	return nil
}

// ensureSetKeys is ensureBackupKeys for the encrypted files among files.
func ensureSetKeys(cmd *cobra.Command, files ...string) error {
	return ensureBackupKeys(cmd, backup.MissingKeyIDs(files...))
}

func init() {
	backupEncryptionCmd.AddCommand(backupEncryptionStatusCmd, backupEncryptionOnCmd, backupEncryptionOffCmd, backupEncryptionKeyCmd)
	backupEncryptionKeyCmd.AddCommand(backupEncryptionKeyExportCmd)
	for _, c := range []*cobra.Command{backupEncryptionStatusCmd, backupEncryptionOnCmd, backupEncryptionOffCmd, backupEncryptionKeyExportCmd} {
		c.Flags().StringP("name", "n", "", "Name of the instance")
	}
	backupEncryptionOnCmd.Flags().Bool(flagNewKey, false, "Make a new key (older snapshots keep theirs)")
	backupEncryptionOnCmd.Flags().Bool(flagIUnderstandKeyLoss, false, "Confirm that a lost key means lost backups (quiet mode needs it)")
	backupEncryptionKeyExportCmd.Flags().String(flagOutput, "", "Write the key to this new file (read-only) instead of showing it")
	backupEncryptionKeyExportCmd.Flags().String(flagKeyID, "", "Export this key (default: the instance's current key)")
}
