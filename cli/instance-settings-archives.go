package cli

import (
	"errors"
	"os"
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/spf13/cobra"
)

// The flags of `instance settings archives` and of the recovery from an archive
// location: input for non-interactive mode, each skipping its prompt.
// Credentials are only ever read from files, never taken as a value.
const (
	flagLocation            = "location"
	flagArchiveLocation     = "archive-location"
	flagCredentialsFile     = "credentials-file"
	flagStorageKeyFile      = "storage-key-file"
	flagArchivePasswordFile = "archive-password-file"
	flagTakeOver            = "take-over"
)

// storageLoginPrompt starts the prompts for the logins of a storage; their
// answers stay out of the log (see unloggedAnswer).
const storageLoginPrompt = "Storage login: "

// archiveStaysNote is said when the archives go elsewhere.
const archiveStaysNote = "The archives made so far stay in the instance's folder; they are not copied to the new place."

// settingsArchivesCmd is the menu of `instance settings archives`.
var settingsArchivesCmd = &cobra.Command{
	Use:   "archives",
	Short: "Keep the archives of an instance in a bucket or on another server instead of its folder",
	Long: "By default the restic archives of an instance are kept in its folder. They can be kept in an S3 bucket, on an SFTP server, a restic REST server, " +
		"Azure, Google, Backblaze B2 or Swift instead, so that they survive the machine. The snapshots stay in the folder. " +
		"Where to log in is stored in the archive folder, readable by its owner only; it is not in archives, support bundles or the file explorer.",
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runMenu(cmd, labeledSubItems(cmd,
			[2]string{"show", "show - where the archives are kept"},
			[2]string{"set", "set - keep the archives in a bucket or on another server"},
			[2]string{"test", "test - try a place, or the one set, without changing anything"},
			[2]string{"local", "local - keep the archives in the instance's folder again"},
		), "Choose an archive storage operation:")
	},
}

// locationInputFlags are the flags that give the place; with none of them
// `test` tries the one stored.
var locationInputFlags = []string{flagLocation, flagCredentialsFile, flagStorageKeyFile, flagArchivePasswordFile}

func anyFlagChanged(cmd *cobra.Command, names []string) bool {
	return slices.ContainsFunc(names, func(n string) bool { return flagChanged(cmd, n) })
}

// archiveBackendNamed is the backend a location starts with.
func archiveBackendNamed(location string) (core.ArchiveBackend, bool) {
	return backup.ArchiveLocation{Location: location}.Backend()
}

// warnIfReadable warns when other users can read the file given with flag:
// it is used all the same.
func warnIfReadable(path, flag string) {
	if info, err := os.Stat(path); err == nil && info.Mode().Perm()&0o077 != 0 {
		core.ZBoth.Warn().Msgf("%s (--%s) can be read by other users of this machine. It holds a secret: make it private (chmod 600) and delete it when it is no longer needed.", path, flag)
	}
}

// readSecretFile reads the file named by flag, warning when it is readable
// by others; secret content is never printed or logged.
func readSecretFile(cmd *cobra.Command, flag string) (string, error) {
	path := flagVal(cmd, flag)
	content, err := os.ReadFile(path)
	if err != nil {
		return "", toError("cannot read the file given with --%s: %w", flag, err)
	}
	warnIfReadable(path, flag)
	return string(content), nil
}

// parseCredentials reads NAME=value lines; blank lines and # comments are
// ignored. An error names the line, never its content.
func parseCredentials(content string) (map[string]string, error) {
	vars := map[string]string{}
	for i, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, value, ok := strings.Cut(line, "=")
		name = strings.TrimSpace(name)
		if !ok || name == "" {
			return nil, toError("line %d of the credentials file is not NAME=value", i+1)
		}
		vars[name] = strings.TrimSpace(value)
	}
	return vars, nil
}

// archivePasswordFromFlag is the first line of --archive-password-file.
func archivePasswordFromFlag(cmd *cobra.Command) (string, error) {
	if !flagChanged(cmd, flagArchivePasswordFile) {
		return "", nil
	}
	content, err := readSecretFile(cmd, flagArchivePasswordFile)
	if err != nil {
		return "", err
	}
	first, _, _ := strings.Cut(content, "\n")
	if first = strings.TrimSpace(first); first == "" {
		return "", toError("the file given with --%s is empty: its first line is the archive password", flagArchivePasswordFile)
	}
	return first, nil
}

// chooseArchiveBackend asks which storage.
func chooseArchiveBackend() (core.ArchiveBackend, error) {
	backends := core.ArchiveBackends
	titles := make([]string, len(backends))
	for i, b := range backends {
		titles[i] = b.Title
	}
	picked, err := prompter.Select("Where should the archives be kept?", titles)
	if err != nil {
		return core.ArchiveBackend{}, err
	}
	i := slices.Index(titles, picked)
	if i < 0 {
		return core.ArchiveBackend{}, toError("%q is no choice", picked)
	}
	return backends[i], nil
}

// gatherLocation resolves the place from the flags, asking for what is
// missing; quiet mode needs it all from flags (what is stored, in place, for
// the same storage, counts as given). place says what is stored already.
func gatherLocation(cmd *cobra.Command, place backup.ArchivePlace, locationFlag string) (backup.ArchiveLocation, error) {
	l := backup.ArchiveLocation{Location: strings.TrimSpace(flagVal(cmd, locationFlag))}
	if l.Location == "" {
		if quietMode() {
			return l, toError("quiet mode needs --%s", locationFlag)
		}
		b, err := chooseArchiveBackend()
		if err != nil {
			return l, err
		}
		prefix := b.Scheme + ":"
		l.Location, err = prompter.String("Location, for example "+b.Example+":", func(s string) error {
			if !strings.HasPrefix(strings.TrimSpace(s), prefix) {
				return toError("it must start with %s", prefix)
			}
			return nil
		})
		if err != nil {
			return l, err
		}
		l.Location = strings.TrimSpace(l.Location)
	}
	b, ok := archiveBackendNamed(l.Location)
	if !ok {
		return l, l.Validate() // says what a location starts with
	}
	// what is stored counts for the same kind of storage; the engine decides
	// whether it is the same server
	stored := func(name string) bool {
		s, ok := archiveBackendNamed(place.Location)
		return ok && s.Scheme == b.Scheme && slices.Contains(place.Set, name)
	}
	storedKey := place.HasKeyFile
	if s, ok := archiveBackendNamed(place.Location); !ok || s.Scheme != b.Scheme {
		storedKey = false
	}
	l.Variables = map[string]string{}
	switch {
	case flagChanged(cmd, flagCredentialsFile):
		content, err := readSecretFile(cmd, flagCredentialsFile)
		if err != nil {
			return l, err
		}
		if l.Variables, err = parseCredentials(content); err != nil {
			return l, err
		}
	case quietMode():
		var missing []string
		for _, v := range b.Vars {
			if v.Required && !stored(v.Name) {
				missing = append(missing, v.Name)
			}
		}
		if len(missing) > 0 {
			return l, toError("quiet mode needs the logins for %s: give --%s, a file of NAME=value lines with %s", b.Title, flagCredentialsFile, strings.Join(missing, ", "))
		}
	default:
		for _, v := range b.Vars {
			note := ""
			if stored(v.Name) {
				note = " (one is stored; leave it empty to keep it)"
			} else if !v.Required {
				note = " (may be empty)"
			}
			msg := storageLoginPrompt + v.Label + " (" + v.Name + ")" + note + ":"
			var value string
			var err error
			for {
				if v.Secret {
					value, err = hiddenInput(msg)
				} else {
					value, err = prompter.String(msg, nil)
				}
				if err != nil {
					return l, err
				}
				if value = strings.TrimSpace(value); value != "" || !v.Required || stored(v.Name) {
					break
				}
				core.ZBoth.Warn().Msgf("%s must be given.", v.Name)
			}
			if value != "" {
				l.Variables[v.Name] = value
			}
		}
	}
	switch {
	case flagChanged(cmd, flagStorageKeyFile):
		content, err := readSecretFile(cmd, flagStorageKeyFile)
		if err != nil {
			return l, err
		}
		if strings.TrimSpace(content) == "" {
			return l, toError("the file given with --%s is empty", flagStorageKeyFile)
		}
		l.KeyFile = content
	case b.KeyFile == "":
	case quietMode():
		if b.KeyFileRequired && !storedKey {
			return l, toError("quiet mode needs the key file for %s: give --%s <path>: %s", b.Title, flagStorageKeyFile, b.KeyFile)
		}
	default:
		optional := !b.KeyFileRequired || storedKey
		msg := "Path of the key file. " + b.KeyFile
		if storedKey {
			msg += " (one is stored; leave it empty to keep it)"
		} else if optional {
			msg += " (may be empty)"
		}
		path, err := prompter.String(msg+":", func(s string) error {
			if strings.TrimSpace(s) == "" && optional {
				return nil
			}
			return fileValidate(strings.TrimSpace(s))
		})
		if err != nil {
			return l, err
		}
		if path = strings.TrimSpace(path); path != "" {
			content, err := os.ReadFile(path)
			if err != nil {
				return l, toError("cannot read %s: %w", path, err)
			}
			warnIfReadable(path, "storage-key-file")
			l.KeyFile = string(content)
		}
	}
	return l, nil
}

// checkLocation tries the location; when archives there need their own
// password it is asked for (interactively), once.
func checkLocation(cmd *cobra.Command, name string, l backup.ArchiveLocation, password string) (backup.ArchiveLocationCheck, string, error) {
	res, err := backup.CheckArchiveLocation(name, l, password)
	if errors.Is(err, backup.ErrArchivePassword) && password == "" && !quietMode() && !flagChanged(cmd, flagArchivePasswordFile) {
		core.ZBoth.Info().Msg(err.Error())
		if password, err = hiddenInput("Password of the archives there:"); err != nil {
			return res, "", err
		}
		res, err = backup.CheckArchiveLocation(name, l, password)
	}
	return res, password, err
}

// locationOf shows a location without anything a log must not hold.
func locationOf(l string) string { return core.RedactSecrets(l) }

var settingsArchivesShowCmd = &cobra.Command{
	Use:   "show",
	Short: "Show where the archives of an instance are kept (never the logins)",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		name, err := getTargetInstance(cmd)
		if err != nil {
			return err
		}
		p, err := backup.ArchivePlaceOf(name)
		if err != nil {
			return toError("could not tell where the archives of %s are: %w", name, err)
		}
		if p.Problem != "" {
			return toError("%s (`instance settings archives set`, or `local` for the instance's folder)", p.Problem)
		}
		if p.Location == "" {
			core.ZBoth.Info().Msgf("The archives of %s are kept in its folder: %s.", name, p.Folder)
			return nil
		}
		core.ZBoth.Info().Msgf("The archives of %s are kept at %s.", name, locationOf(p.Location))
		if len(p.Set) > 0 {
			core.ZBoth.Info().Msgf("  Logins stored for it (names only): %s.", strings.Join(p.Set, ", "))
		} else {
			core.ZBoth.Info().Msg("  No login settings are stored for it.")
		}
		if p.HasKeyFile {
			core.ZBoth.Info().Msg("  A key file is stored for it.")
		}
		if p.FolderArchives {
			core.ZBoth.Info().Msgf("  Older archives are still in %s; they are not listed.", p.Folder)
		}
		return nil
	},
}

var settingsArchivesSetCmd = &cobra.Command{
	Use:   "set",
	Short: "Keep the archives of an instance in a bucket or on another server",
	Long: "Choose the storage, its location and logins (asked for, or given with --" + flagLocation + ", --" + flagCredentialsFile + " and --" + flagStorageKeyFile + "), " +
		"which are tried before anything is stored. Where archives exist already, their password is asked for (--" + flagArchivePasswordFile + "); " +
		"archives of another instance there are taken over only when confirmed (--" + flagTakeOver + "). " +
		"The archives made so far stay in the instance's folder. Quiet mode needs everything from flags.",
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		name, err := getTargetInstance(cmd)
		if err != nil {
			return err
		}
		place, err := backup.ArchivePlaceOf(name)
		if err != nil {
			return toError("could not tell where the archives of %s are: %w", name, err)
		}
		l, err := gatherLocation(cmd, place, flagLocation)
		if err != nil {
			return err
		}
		password, err := archivePasswordFromFlag(cmd)
		if err != nil {
			return err
		}
		res, password, err := checkLocation(cmd, name, l, password)
		if err != nil {
			return err // names the location and the reason
		}
		core.ZBoth.Info().Msg(res.Message)
		takeOver := core.ToBool(flagVal(cmd, flagTakeOver))
		if len(res.Others) > 0 {
			core.ZBoth.Warn().Msgf("The archives there are of %s, not of %s. Pruning the archives of %s would delete theirs too.", strings.Join(res.Others, ", "), name, name)
			switch {
			case takeOver:
				core.LogDecision(name, "archive location").Str("choice", "take over").Str("reason", "--"+flagTakeOver).Msgf("The archives of %s at %s are taken over.", strings.Join(res.Others, ", "), locationOf(l.Location))
			case quietMode():
				return toError("%s: %w. Give --%s to take them over as the archives of %s", strings.Join(res.Others, ", "), backup.ErrArchivesOfOthers, flagTakeOver, name)
			default:
				ok, err := prompter.Confirm(toSprintf("Take over these archives as the archives of %s?", name), false)
				if err != nil {
					return err
				}
				if !ok {
					core.ZBoth.Info().Msg("The location was not set.")
					return nil
				}
				takeOver = true
			}
		}
		if _, err := backup.SetArchiveLocation(name, l, password, takeOver); err != nil {
			return toError("could not set the archive location: %w", err)
		}
		if core.DryRun() {
			return nil
		}
		core.ZBoth.Info().Msgf("The archives of %s are kept at %s from now on.", name, locationOf(l.Location))
		core.ZBoth.Info().Msg(archiveStaysNote)
		core.ZBoth.Info().Msg(backup.ArchivePasswordNotice(name, false))
		core.ZBoth.Warn().Msg("Keep the archive password safe: the archives at the location cannot be opened without it.")
		return nil
	},
}

var settingsArchivesTestCmd = &cobra.Command{
	Use:   "test",
	Short: "Try a place for the archives of an instance, or the one set, and change nothing",
	Long: "Try the location with the same input as `set` (or, without any of its flags, the location stored) and say what is there. " +
		"Nothing is stored and nothing is written at the location.",
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		name, err := getTargetInstance(cmd)
		if err != nil {
			return err
		}
		place, err := backup.ArchivePlaceOf(name)
		if err != nil {
			return toError("could not tell where the archives of %s are: %w", name, err)
		}
		var l backup.ArchiveLocation
		password := ""
		if anyFlagChanged(cmd, locationInputFlags) || place.Location == "" {
			if l, err = gatherLocation(cmd, place, flagLocation); err != nil {
				return err
			}
			if password, err = archivePasswordFromFlag(cmd); err != nil {
				return err
			}
		} else {
			l = backup.ArchiveLocation{Location: place.Location} // the engine fills in what is stored
		}
		res, _, err := checkLocation(cmd, name, l, password)
		if err != nil {
			return err
		}
		core.ZBoth.Info().Msgf("%s: %s", locationOf(l.Location), res.Message)
		if len(res.Others) > 0 {
			core.ZBoth.Warn().Msgf("The archives there are of %s, not of %s.", strings.Join(res.Others, ", "), name)
		}
		return nil
	},
}

var settingsArchivesLocalCmd = &cobra.Command{
	Use:   "local",
	Short: "Keep the archives of an instance in its folder again",
	Long: "The archives at the bucket or server stay there; " + core.NameCLI + " no longer lists or prunes them. The stored logins are removed. " +
		"New archives go into the instance's folder.",
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		name, err := getTargetInstance(cmd)
		if err != nil {
			return err
		}
		place, err := backup.ArchivePlaceOf(name)
		if err != nil {
			return toError("could not tell where the archives of %s are: %w", name, err)
		}
		if place.Location == "" && place.Problem == "" {
			core.ZBoth.Info().Msgf("The archives of %s are kept in its folder already.", name)
			return nil
		}
		where := locationOf(place.Location)
		if place.Problem != "" {
			core.ZBoth.Warn().Msg(place.Problem)
			where = "the storage"
		}
		if !quietMode() {
			ok, err := prompter.Confirm(toSprintf("Keep the archives of %s in its folder again? Those at %s stay there and %s no longer lists or prunes them", name, where, core.NameCLI), false)
			if err != nil {
				return err
			}
			if !ok {
				core.ZBoth.Info().Msg("Operation cancelled.")
				return nil
			}
		}
		if err := backup.ArchiveLocationLocal(name); err != nil {
			return toError("could not keep the archives in the folder again: %w", err)
		}
		if core.DryRun() {
			return nil
		}
		core.ZBoth.Info().Msgf("The archives of %s are kept in its folder again. The archives at %s stay there; %s no longer lists or prunes them. Keep their password to open them later.", name, where, core.NameCLI)
		return nil
	},
}

// addLocationInputFlags gives a command the flags that give a location's
// logins and password; only files, never values.
func addLocationInputFlags(cmd *cobra.Command) {
	cmd.Flags().String(flagCredentialsFile, "", "A file of NAME=value lines with the logins of the storage (# comments and blank lines are ignored); read by "+core.NameCLI+" itself")
	cmd.Flags().String(flagStorageKeyFile, "", "The key file of the storage (an SSH private key, a Google service account file); its content is stored")
	cmd.Flags().String(flagArchivePasswordFile, "", "A file whose first line is the password of archives that are there already")
}

func init() {
	settingsArchivesCmd.AddCommand(settingsArchivesShowCmd, settingsArchivesSetCmd, settingsArchivesTestCmd, settingsArchivesLocalCmd)
	for _, c := range []*cobra.Command{settingsArchivesShowCmd, settingsArchivesSetCmd, settingsArchivesTestCmd, settingsArchivesLocalCmd} {
		c.Flags().StringP("name", "n", "", "Name of the instance")
	}
	for _, c := range []*cobra.Command{settingsArchivesSetCmd, settingsArchivesTestCmd} {
		c.Flags().String(flagLocation, "", "The place of the archives, restic's way: s3:https://host/bucket/folder, sftp://user@host//path, rest:https://host/folder, azure:container:/folder, gs:bucket:/folder, b2:bucket:folder, swift:container:/folder")
		addLocationInputFlags(c)
	}
	settingsArchivesSetCmd.Flags().Bool(flagTakeOver, false, "Accept archives of another instance at the location as this instance's (quiet mode refuses them without it)")
}
