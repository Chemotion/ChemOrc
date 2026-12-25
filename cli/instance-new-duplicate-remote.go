package cli

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/spf13/cobra"
)

var duplicateRemoteCmd = &cobra.Command{
	Use:   "remote <host>",
	Short: "Duplicate an instance of " + core.NameCLI + " onto another host over SSH",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		host, err := resolveConnectServer(args)
		if err != nil {
			return err
		}

		sourceName := namedInstance(cmd)
		if sourceName == "" {
			if sourceName, err = selectInstanceOrError("duplicate remote"); err != nil {
				return err
			}
		}
		if err := instanceValidate(sourceName); err != nil {
			return err
		}

		remoteName := sourceName
		if flagChanged(cmd, "remote-name") {
			remoteName = flagVal(cmd, "remote-name")
		}
		// the name is the remote work folder's to take: its chemOrc refuses
		// one in use there; here only its form is checked
		if err := core.InstanceNameFormValidate(remoteName); err != nil {
			return toError("invalid --remote-name %q: %w", remoteName, err)
		}

		// No logical default: unlike duplicate local's hardcoded localhost,
		// a real remote host needs its own real public address/domain.
		var remoteAddress string
		switch {
		case flagChanged(cmd, "remote-address"):
			remoteAddress = flagVal(cmd, "remote-address")
			if err := addressValidate(remoteAddress); err != nil {
				return err
			}
		case quietMode():
			return toError("required value not provided: --remote-address must be set in quiet mode")
		default:
			if remoteAddress, err = promptAddress("Enter the public web address/domain for this instance on the remote host (e.g. https://chemotion.example.org):"); err != nil {
				return err
			}
		}

		sshUser, err := resolveOptionalStringFlag(cmd, "ssh-user", "Enter the SSH user for the remote host (blank = default):", "")
		if err != nil {
			return err
		}
		sshPort, err := resolveOptionalStringFlag(cmd, "ssh-port", "Enter the SSH port for the remote host:", "22")
		if err != nil {
			return err
		}

		// Where chemOrc lives on the remote host: its work folder (where the
		// restore must run so the instance lands in that folder's
		// chem_orc.yml) and its executable (a non-interactive SSH shell's
		// PATH often lacks it).
		remoteDir, err := resolveOptionalStringFlag(cmd, "remote-dir", "Enter the folder of "+core.NameCLI+" on the remote host (blank = the SSH user's home):", "")
		if err != nil {
			return err
		}
		remoteCLI := flagVal(cmd, "remote-cli")
		if remoteCLI == "" {
			remoteCLI = core.NameCLI
		}

		includeExternal, err := resolveIncludeExternal(cmd)
		if err != nil {
			return err
		}

		sourceCompose := core.WorkPath(core.InstancesWord, core.GetInternalName(sourceName), core.ComposeFilename)
		if !core.ExistingFile(sourceCompose) {
			return toError("cannot find the compose file of %s at %s", sourceName, sourceCompose)
		}

		if err := ensureOwnBackupKey(cmd, sourceName); err != nil {
			return err
		}
		ok, err := resolveConfirm(fmt.Sprintf("This will create a new instance '%s' on %s from a fresh snapshot of '%s'. The source instance is left running untouched. Continue?", remoteName, host, sourceName), true)
		if err != nil {
			return err
		}
		if !ok {
			core.ZBoth.Info().Msg("Operation cancelled.")
			return nil
		}

		if core.DryRun() {
			core.ZBoth.Info().Msgf("[DRY-RUN] Would snapshot %s, transfer the backup to %s via scp, and run 'instance new from-backup' there as '%s'. Nothing was changed on either host.", sourceName, host, remoteName)
			return nil
		}

		// Ship exactly the set this snapshot took (not "the newest set").
		// It is a full snapshot; includeExternal decides whether its folder
		// archive is shipped and restored.
		core.ZBoth.Info().Msgf("Creating a snapshot of %s...", sourceName)
		set, err := backup.TakeSnapshot(sourceName, core.PortionFull)
		if err != nil {
			return toError("failed to snapshot source instance: %w", err)
		}
		dbPath, dataPath, externalPath := set.DB, set.Data, set.Folder
		if !includeExternal {
			externalPath = ""
		}

		// The key of an encrypted set, before anything is sent: without it
		// the other host can't open the set.
		keyPath, keyID := "", ""
		if backup.IsEncryptedFile(dbPath) {
			var removeKey func()
			if keyPath, keyID, removeKey, err = setKeyFile(set.Manifest); err != nil {
				return err
			}
			defer removeKey()
		}

		// Staging lives under the remote home: "~/" stays outside the quotes
		// on the remote command line (remoteShellPath) and becomes a
		// home-relative path for scp (scpRemotePath).
		const stagingParent = "~/.chemorc_transfer"
		stagingDir := fmt.Sprintf("%s/%s-%s", stagingParent, remoteName, time.Now().Format(core.FileStampLayout))
		// private: the staging folder holds the dump, the secrets and the key
		mkdir := "umask 077 && mkdir -p " + remoteShellPath(stagingDir) + " && chmod 700 " + remoteShellPath(stagingParent) + " " + remoteShellPath(stagingDir)
		if _, err := runSSHExec(host, sshUser, sshPort, mkdir); err != nil {
			return toError("failed to create staging directory on remote host: %w", err)
		}
		defer func() {
			// The parent goes too when no other transfer is using it.
			cleanup := "rm -rf " + remoteShellPath(stagingDir) + "; rmdir " + remoteShellPath(stagingParent) + " 2>/dev/null; true"
			if _, err := runSSHExec(host, sshUser, sshPort, cleanup); err != nil {
				core.ZBoth.Warn().Err(err).Msgf("Failed to remove the remote staging folder %s: remove it by hand, it holds the instance's database dump and secrets", stagingDir)
			}
		}()

		// The remote restore uses the source's own compose file, so the
		// duplicate runs the same ELN version (and services) as the dump it
		// restores - the rule `instance new duplicate local` follows too.
		remoteComposePath := stagingDir + "/" + core.ComposeFilename
		// an encrypted set keeps its .age names, its manifest beside them
		// and travels with its key, given to the remote restore for that
		// run only (--key-file; it is not stored there)
		enc := ""
		if backup.IsEncryptedFile(dbPath) {
			enc = core.BackupEncryptedSuffix
		}
		remoteDBPath := stagingDir + "/backup" + core.SnapshotDBSuffix + enc
		remoteDataPath := stagingDir + "/backup" + core.SnapshotDataSuffix + enc
		core.ZBoth.Info().Msgf("Copying the compose file and the database and data backups to %s...", host)
		if err := scpToRemote(sourceCompose, host, sshUser, sshPort, remoteComposePath); err != nil {
			return toError("failed to copy the source compose file to remote host: %w", err)
		}
		if err := scpToRemote(dbPath, host, sshUser, sshPort, remoteDBPath); err != nil {
			return toError("failed to copy database backup to remote host: %w", err)
		}
		if err := scpToRemote(dataPath, host, sshUser, sshPort, remoteDataPath); err != nil {
			return toError("failed to copy data backup to remote host: %w", err)
		}

		// The instance folder (never its backups) and, with it, its settings,
		// next to the dump, where `instance new from-backup` finds them.
		remoteExternalPath := ""
		if externalPath != "" {
			remoteExternalPath = stagingDir + "/backup" + core.SnapshotFolderSuffix + enc
			core.ZBoth.Info().Msg("Copying the instance folder and its settings...")
			if err := scpToRemote(externalPath, host, sshUser, sshPort, remoteExternalPath); err != nil {
				return toError("failed to copy the instance folder to remote host: %w", err)
			}
			if set.Settings != "" {
				if err := scpToRemote(set.Settings, host, sshUser, sshPort, stagingDir+"/backup"+core.SnapshotSettingsSuffix+enc); err != nil {
					return toError("failed to copy the instance's settings to remote host: %w", err)
				}
			}
		}

		remoteCommand := remoteRestoreCommand(remoteDir, remoteCLI, remoteName, remoteAddress, remoteComposePath, remoteDBPath, remoteDataPath, remoteExternalPath)

		// The source's keys (OTP_SECRET_KEY: without it the copy wipes every
		// user's 2FA). scp keeps the file's 0600; the staging folder goes
		// afterwards.
		if set.Secrets != "" {
			remoteSecretsPath := stagingDir + "/backup" + core.SnapshotSecretsSuffix + enc
			if err := scpToRemote(set.Secrets, host, sshUser, sshPort, remoteSecretsPath); err != nil {
				return toError("failed to copy the instance's keys to remote host: %w", err)
			}
			remoteCommand += " --secrets " + remoteShellPath(remoteSecretsPath)
		}
		// The source's compose files, next to the dump, where `instance new
		// from-backup` looks for them: the copy gets the source's
		// compose.override.yml (its compose.yml is --use above).
		if set.Compose != "" {
			if err := scpToRemote(set.Compose, host, sshUser, sshPort, stagingDir+"/backup"+core.SnapshotComposeSuffix+enc); err != nil {
				return toError("failed to copy the instance's compose files to remote host: %w", err)
			}
		}
		if enc != "" {
			if err := scpToRemote(set.Manifest, host, sshUser, sshPort, stagingDir+"/backup"+core.BackupManifestSuffix); err != nil {
				return toError("failed to copy the snapshot's manifest to remote host: %w", err)
			}
			remoteKeyPath := stagingDir + "/backup" + core.BackupKeyFileSuffix
			if err := scpToRemote(keyPath, host, sshUser, sshPort, remoteKeyPath); err != nil {
				return toError("failed to copy the backup key to remote host: %w", err)
			}
			remoteCommand += " --" + flagKeyFile + " " + remoteShellPath(remoteKeyPath)
			core.LogDecision(sourceName, "backup key").Str("choice", "shipped").Str("key_id", keyID).
				Msgf("The snapshot is encrypted: its key %s goes to %s for the restore only, and is removed with the staging folder.", keyID, host)
		}

		core.ZBoth.Info().Msgf("Restoring into new instance '%s' on %s...", remoteName, host)
		out, err := runSSHExec(host, sshUser, sshPort, remoteCommand)
		if err != nil {
			return toError("remote restore failed on %s: %w; the reason is in the log of the %s there (`system check log --level error`)\n%s", host, err, core.NameCLI, string(out))
		}
		if remoteOut := strings.TrimSpace(string(out)); remoteOut != "" {
			core.ZBoth.Info().Msg(remoteOut)
		}

		core.ZBoth.Info().Msgf("Successfully duplicated %s to %s as %s.", sourceName, host, remoteName)
		return nil
	},
}

// setKeyFile is the key file (here) of the encrypted set whose manifest is
// setKeyFile writes the key of the encrypted set whose manifest is manifest
// from the credentials file into a short-lived owner-only file, to be sent
// to the remote host; remove takes it away again.
func setKeyFile(manifest string) (path, keyID string, remove func(), err error) {
	remove = func() {}
	m, err := backup.ReadManifest(manifest)
	if err != nil {
		return "", "", remove, toError("cannot read the snapshot's manifest: %w", err)
	}
	content, ok := backup.StoredKey(m.KeyID)
	if !ok {
		return "", m.KeyID, remove, toError("the key %s of the snapshot is not in %s; a key given with --%s can't be shipped, put your copy of %s back first", m.KeyID, core.CredentialsPath(), flagKeyFile, core.CredentialsFilename)
	}
	f, err := os.CreateTemp(core.WorkDir, core.BackupKeyScratchPrefix+"*") // created 0600
	if err != nil {
		return "", m.KeyID, remove, toError("cannot write the backup key for the copy: %w", err)
	}
	remove = func() { _ = os.Remove(f.Name()) }
	_, err = f.Write(content)
	if errClose := f.Close(); err == nil {
		err = errClose
	}
	if err != nil {
		remove()
		return "", m.KeyID, func() {}, toError("cannot write the backup key for the copy: %w", err)
	}
	return f.Name(), m.KeyID, remove, nil
}

// remoteRestoreCommand is the command line `instance new duplicate remote` runs
// on the remote host: optionally cd into the remote chemOrc folder, then
// `instance new from-backup` from the staged files, with --use pointing at the
// source's compose file. Paths go through remoteShellPath ("~/..." expanded
// remotely, the rest single-quoted); other values are single-quoted.
func remoteRestoreCommand(remoteDir, remoteCLI, remoteName, remoteAddress, composePath, dbPath, dataPath, externalPath string) string {
	cmdParts := []string{
		remoteShellPath(remoteCLI), "--quiet", "instance", "new", "from-backup",
		"--name", core.ShellQuoteArg(remoteName),
		"--use", remoteShellPath(composePath),
		"--db", remoteShellPath(dbPath),
		"--data", remoteShellPath(dataPath),
		"--address", core.ShellQuoteArg(remoteAddress),
	}
	if externalPath != "" {
		cmdParts = append(cmdParts, "--folder", remoteShellPath(externalPath))
	}
	command := strings.Join(cmdParts, " ")
	if remoteDir != "" {
		command = "cd " + remoteShellPath(remoteDir) + " && " + command
	}
	return command
}

func init() {
	duplicateRemoteCmd.Flags().StringP("name", "n", "", "Name of the source instance to duplicate (default: currently selected instance)")
	duplicateRemoteCmd.Flags().String("remote-name", "", "Name for the duplicate instance on the remote host (default: same as --name)")
	duplicateRemoteCmd.Flags().String("remote-address", "", "Public web address/domain for the duplicate instance on the remote host (required)")
	duplicateRemoteCmd.Flags().String("remote-dir", "", "Folder of "+core.NameCLI+" (its "+core.DefaultConfigFilepath+") on the remote host; ~/ is the remote home (default: the SSH user's home)")
	duplicateRemoteCmd.Flags().String("remote-cli", core.NameCLI, "The "+core.NameCLI+" executable on the remote host, looked up in the remote PATH unless it is a path (e.g. ./"+core.NameCLI+" inside --remote-dir)")
	duplicateRemoteCmd.Flags().String("ssh-user", "", "SSH user for the remote host")
	duplicateRemoteCmd.Flags().String("ssh-port", "", "SSH port for the remote host (default 22)")
	duplicateRemoteCmd.Flags().Bool("external", false, "Include the instance folder (configuration: .env, shared/, services/) and its configuration keys in the duplicate (asked when not given; included in quiet mode)")
}
