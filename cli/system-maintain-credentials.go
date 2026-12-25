package cli

import (
	"maps"
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/spf13/cobra"
)

// credentialsRootCmd looks after the credentials file: whether a copy of
// it is kept, and a copy for safekeeping.
var credentialsRootCmd = &cobra.Command{
	Use:         "credentials",
	Annotations: traits(readOnly),
	Args:        cobra.NoArgs,
	Short:       "Keep a copy of " + core.CredentialsFilename + ", which opens the backups",
	Long: core.CredentialsFilename + " in the work folder holds what opens the backups of every instance: the remote places with their logins, " +
		"the archive passwords and the backup keys. " + core.CredentialsLossWarning,
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runMenu(cmd, subItems(cmd, "status", "copy", "acknowledge", "forget"), "Choose what to do with "+core.CredentialsFilename+":")
	},
}

var credentialsStatusCmd = &cobra.Command{
	Use:         "status",
	Annotations: traits(readOnly),
	Args:        cobra.NoArgs,
	Short:       "Say whether a copy of the current " + core.CredentialsFilename + " is kept",
	RunE: func(cmd *cobra.Command, _ []string) error {
		version, exists := core.CredentialsVersion()
		if !exists {
			core.ZBoth.Info().Msgf("There is no %s yet: no instance has a remote place, an archive password or a backup key.", core.CredentialsPath())
			return nil
		}
		c, err := core.ReadCredentials()
		if err != nil {
			return err
		}
		folders := slices.Sorted(maps.Keys(c.Instances))
		core.ZBoth.Info().Msgf("%s, version %s, holds the backup secrets of: %s.", core.CredentialsPath(), core.ShortCredentialsVersion(version), strings.Join(folders, ", "))
		if _, unsaved := core.CredentialsUnsaved(); unsaved {
			core.ZBoth.Warn().Msgf("No copy of this version is kept yet. %s", credentialsCopyHint())
		} else {
			core.ZBoth.Info().Msg("A copy of this version was saved.")
		}
		return nil
	},
}

var credentialsCopyCmd = &cobra.Command{
	Use:   "copy",
	Args:  cobra.NoArgs,
	Short: "Write a copy of " + core.CredentialsFilename + " for safekeeping",
	Long: "Write a copy of " + core.CredentialsFilename + " to a file that is not there yet (--output, else asked), readable only by you, " +
		"and record that a copy of this version is kept. Keep the copy apart from the backups: on another machine, a USB stick or in a password manager.",
	RunE: func(cmd *cobra.Command, _ []string) error {
		dest, err := resolveString(cmd, flagOutput, "Where should the copy go (a new file)?", newPathValidate)
		if err != nil {
			return err
		}
		version, err := core.CopyCredentials(dest)
		if err != nil {
			return err
		}
		if !core.DryRun() {
			core.ZBoth.Info().Msgf("Wrote a copy of %s (version %s) to %s, readable only by you. Keep it apart from the backups.", core.CredentialsFilename, core.ShortCredentialsVersion(version), dest)
		}
		return nil
	},
}

var credentialsAcknowledgeCmd = &cobra.Command{
	Use:   "acknowledge",
	Args:  cobra.NoArgs,
	Short: "Record that a copy of the current " + core.CredentialsFilename + " is kept elsewhere",
	Long: "Record that you keep a copy of the current version of " + core.CredentialsFilename + " (copied by other means), " +
		"so that the notice about it ends until it changes again.",
	RunE: func(cmd *cobra.Command, _ []string) error {
		version, unsaved := core.CredentialsUnsaved()
		if version == "" {
			core.ZBoth.Info().Msgf("There is no %s yet: nothing to keep a copy of.", core.CredentialsFilename)
			return nil
		}
		if !unsaved {
			core.ZBoth.Info().Msgf("A copy of this version (%s) was saved already.", core.ShortCredentialsVersion(version))
			return nil
		}
		ok, err := confirmAction("Do you keep a copy of "+core.CredentialsFilename+", version "+core.ShortCredentialsVersion(version)+"?", true, "")
		if err != nil || !ok {
			return err
		}
		if err := core.MarkCredentialsSaved(version, "acknowledged on the command line"); err != nil {
			return err
		}
		core.ShowDone("Recorded that a copy of %s (version %s) is kept.", "", core.CredentialsFilename, core.ShortCredentialsVersion(version))
		return nil
	},
}

var credentialsForgetCmd = &cobra.Command{
	Use:   "forget [key]",
	Args:  cobra.MaximumNArgs(1),
	Short: "Drop the logins and passwords kept of a removed instance",
	Long: "Drop an entry of " + core.CredentialsFilename + " that belongs to no instance: what `instance maintain remove --with-backups` kept of an instance's remote places " +
		"(under <name>.removed-<date>). Without a key the entries are listed (key, the kinds of remote places with their location, the number of backup keys, when it was removed) and you choose one; " +
		"with a key that one is dropped. Once dropped, " + core.NameCLI + " can no longer open the backups at those places: nothing is deleted there, but without the logins and the archive password nobody can read them. " +
		"The entry of an instance is refused (use `instance settings backups`), and so is an entry whose backups are kept in a folder here (instances/<key>): delete that folder first. " +
		"Keep a copy of the file before (`credentials copy`). Quiet mode needs the key and --force.",
	RunE: func(cmd *cobra.Command, args []string) error {
		force := core.ToBool(flagVal(cmd, "force"))
		key := ""
		if len(args) == 1 {
			key = args[0]
		}
		if key == "" && quietMode() {
			return toError("quiet mode needs the key of the entry to forget (see `%s system maintain credentials status`) and --force", core.CommandForCLI)
		}
		var kept []core.KeptCredential
		if key == "" {
			var err error
			if kept, err = core.KeptCredentials(); err != nil {
				return err
			}
			if len(kept) == 0 {
				core.ZBoth.Info().Msgf("There is nothing to forget: %s holds no entry of a removed instance.", core.CredentialsFilename)
				return nil
			}
			labels := make([]string, len(kept))
			for i, k := range kept {
				labels[i] = keptLabel(k)
			}
			choice, err := prompter.Select("Which entry should "+core.NameCLI+" forget?", append(labels, core.ColoredExit))
			if err != nil {
				return err
			}
			if choice == core.ColoredExit {
				return errUserExit
			}
			key = kept[slices.Index(labels, choice)].Key
		}
		if err := core.CheckForgetCredentials(key); err != nil {
			return err
		}
		if !force {
			ok, err := confirmAction(toSprintf("Forget %s? %s can then no longer open its backups at the remote places, nor its archives, without the logins and the password: keep a copy of %s first", key, core.NameCLI, core.CredentialsFilename), false, "pass --force to forget it without asking")
			if err != nil || !ok {
				return err
			}
		}
		if err := core.ForgetCredentials(key); err != nil {
			return err
		}
		core.ShowDone("Forgot the entry %s of %s.", "forget the entry %s of %s", key, core.CredentialsFilename)
		return nil
	},
}

// keptLabel is an entry as the choice shows it: what it holds, never a
// secret.
func keptLabel(k core.KeptCredential) string {
	var holds []string
	for _, p := range k.Places {
		holds = append(holds, p.Kind+" place "+p.Location)
	}
	if k.HasPassword {
		holds = append(holds, "archive password")
	}
	if k.BackupKeys > 0 {
		holds = append(holds, toSprintf("%d backup key(s)", k.BackupKeys))
	}
	label := k.Key + ": " + strings.Join(holds, ", ")
	if k.Stamp != "" {
		label += " (removed " + k.Stamp + ")"
	}
	return label
}

// credentialsCopyHint is the command that writes a copy of the credentials
// file, ready to run.
func credentialsCopyHint() string {
	return toSprintf("Keep a copy apart from the backups: `%s system maintain credentials copy --%s <file>`.", core.CommandForCLI, flagOutput)
}

// noticeCredentialsChanged tells, after a command that changed the
// credentials file, that a copy of the new version should be kept. Quiet
// mode prints nothing; the dashboard shows the same notice.
func noticeCredentialsChanged() {
	if !core.CredentialsChangedThisRun() {
		return
	}
	if _, unsaved := core.CredentialsUnsaved(); !unsaved {
		return
	}
	core.ZBoth.Warn().Msgf("%s changed. %s Without a copy the remote places, the archives and the encrypted snapshots cannot be opened when this machine is lost.",
		core.CredentialsPath(), credentialsCopyHint())
}

func init() {
	credentialsCopyCmd.Flags().String(flagOutput, "", "The file to write the copy to; it must not be there yet")
	credentialsForgetCmd.Flags().Bool("force", false, "Forget the entry without asking (required in quiet mode)")
	credentialsRootCmd.AddCommand(credentialsStatusCmd, credentialsCopyCmd, credentialsAcknowledgeCmd, credentialsForgetCmd)
}
