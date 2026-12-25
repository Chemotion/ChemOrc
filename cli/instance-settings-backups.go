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

// The flags of `instance settings backups archives` and of the recovery from an archive
// location: input for non-interactive mode, each skipping its prompt.
// Credentials are only ever read from files, never taken as a value.
const (
	flagLocation            = "location"
	flagArchiveLocation     = "archive-location"
	flagSnapshotLocation    = "snapshot-location"
	flagStorageLoginsFile   = "storage-logins-file"
	flagStorageKeyFile      = "storage-key-file"
	flagArchivePasswordFile = "archive-password-file"
	flagTakeOver            = "take-over"
)

// storageLoginPrompt starts the prompts for the logins of a storage; their
// answers stay out of the log (see unloggedAnswer).
const storageLoginPrompt = "Storage login: "

// placeCmds are the commands of `instance settings backups archives` and
// `instance settings backups snapshots`, by kind.
type placeCmds struct {
	menu, show, set, test, local, both, remoteOnly *cobra.Command
}

// placeMenus are the place commands of each kind.
var placeMenus = map[string]*placeCmds{
	core.BackupKindArchive:  newPlaceCmds(core.BackupKindArchive),
	core.BackupKindSnapshot: newPlaceCmds(core.BackupKindSnapshot),
}

// settingsArchivesCmd and settingsSnapshotsCmd are the menus of `instance
// settings backups archives` and `instance settings backups snapshots`.
var (
	settingsArchivesCmd  = placeMenus[core.BackupKindArchive].menu
	settingsSnapshotsCmd = placeMenus[core.BackupKindSnapshot].menu
)

// settingsBackupsCmd is the menu of `instance settings backups`: where each
// kind of backup is kept.
var settingsBackupsCmd = &cobra.Command{
	Use:         "backups",
	Annotations: traits(readOnly),
	Short:       "Keep the snapshots and the archives of an instance on this computer, at a remote place, or both",
	Long: "Snapshots (full copies, each restored in one step) and archives (the incremental, encrypted restic history) each have a place of their own: " +
		"this computer, one remote place (an S3 bucket, an SFTP server and others restic knows), or both.",
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runMenu(cmd, labeledSubItems(cmd,
			[2]string{"snapshots", "snapshots - where the full copies are kept"},
			[2]string{"archives", "archives - where the incremental, encrypted history is kept"},
		), "Choose a kind of backup:")
	},
}

func init() {
	settingsBackupsCmd.AddCommand(settingsSnapshotsCmd, settingsArchivesCmd)
}

// flagRemoteOnly names the command that keeps a kind only at its remote
// place; flagKeepLocal keeps it on this computer too.
const (
	flagRemoteOnly = "remote-only"
	flagKeepLocal  = "keep-local"
)

// remoteOnlyNote says, per kind, what a run does when the kind is kept only
// at its remote place.
var remoteOnlyNote = map[string]string{
	core.BackupKindSnapshot: "A snapshot run passes the set through the backup folder: it is sent there and removed here, as are the full sets on this computer that are not there yet.",
	core.BackupKindArchive:  "An archive is made there directly; the archives on this computer stay there.",
}

// kindWhat is what a kind is, for the help: its one-line explanation.
var kindWhat = map[string]string{
	core.BackupKindSnapshot: "snapshots (full copies, each restored in one step)",
	core.BackupKindArchive:  "archives (the incremental, encrypted restic history)",
}

// locationInputFlags are the flags that give the place; with none of them
// `test` tries the one stored.
var locationInputFlags = []string{flagLocation, flagStorageLoginsFile, flagStorageKeyFile, flagArchivePasswordFile}

func anyFlagChanged(cmd *cobra.Command, names []string) bool {
	return slices.ContainsFunc(names, func(n string) bool { return flagChanged(cmd, n) })
}

// backendNamed is the backend a location starts with.
func backendNamed(location string) (core.RemoteBackend, bool) {
	return backup.RemotePlace{Location: location}.Backend()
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

// chooseBackend asks which storage.
func chooseBackend() (core.RemoteBackend, error) {
	backends := core.RemoteBackends
	titles := make([]string, len(backends))
	for i, b := range backends {
		titles[i] = b.Title
	}
	picked, err := prompter.Select("Which kind of storage?", titles)
	if err != nil {
		return core.RemoteBackend{}, err
	}
	i := slices.Index(titles, picked)
	if i < 0 {
		return core.RemoteBackend{}, toError("%q is no choice", picked)
	}
	return backends[i], nil
}

// gatherLocation resolves the place from the flags, asking for what is
// missing; quiet mode needs it all from flags (what is stored, in place, for
// the same storage, counts as given). place says what is stored already.
func gatherLocation(cmd *cobra.Command, place backup.PlaceInfo, locationFlag string) (backup.RemotePlace, error) {
	l := backup.RemotePlace{Location: strings.TrimSpace(flagVal(cmd, locationFlag))}
	if l.Location == "" {
		if quietMode() {
			return l, toError("quiet mode needs --%s", locationFlag)
		}
		location, err := askLocation()
		if err != nil {
			return l, err
		}
		l.Location = location
	}
	b, ok := backendNamed(l.Location)
	if !ok {
		return l, l.Validate() // says what a location starts with
	}
	// what is stored counts for the same kind of storage; the engine decides
	// whether it is the same server
	stored := func(name string) bool {
		s, ok := backendNamed(place.Location)
		return ok && s.Scheme == b.Scheme && slices.Contains(place.Set, name)
	}
	storedKey := place.HasKeyFile
	if s, ok := backendNamed(place.Location); !ok || s.Scheme != b.Scheme {
		storedKey = false
	}
	var err error
	if l.Variables, err = gatherLogins(cmd, b, stored); err != nil {
		return l, err
	}
	if l.KeyFile, err = gatherKeyFile(cmd, b, storedKey); err != nil {
		return l, err
	}
	return l, nil
}

// askLocation asks for the storage and then its location.
func askLocation() (string, error) {
	b, err := chooseBackend()
	if err != nil {
		return "", err
	}
	prefix := b.Scheme + ":"
	location, err := prompter.String("Location, for example "+b.Example+":", func(s string) error {
		if !strings.HasPrefix(strings.TrimSpace(s), prefix) {
			return toError("it must start with %s", prefix)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(location), nil
}

// gatherLogins reads the logins of storage b from --storage-logins-file or
// asks for them; quiet mode needs the file unless stored says each required
// one is stored already.
func gatherLogins(cmd *cobra.Command, b core.RemoteBackend, stored func(name string) bool) (map[string]string, error) {
	variables := map[string]string{}
	switch {
	case flagChanged(cmd, flagStorageLoginsFile):
		content, err := readSecretFile(cmd, flagStorageLoginsFile)
		if err != nil {
			return variables, err
		}
		return parseCredentials(content)
	case quietMode():
		var missing []string
		for _, v := range b.Vars {
			if v.Required && !stored(v.Name) {
				missing = append(missing, v.Name)
			}
		}
		if len(missing) > 0 {
			return variables, toError("quiet mode needs the logins for %s: give --%s, a file of NAME=value lines with %s", b.Title, flagStorageLoginsFile, strings.Join(missing, ", "))
		}
	default:
		for _, v := range b.Vars {
			note := ""
			if stored(v.Name) {
				note = " (one is stored; leave it empty to keep it)"
			} else if !v.Required {
				note = " (may be empty)"
			}
			if v.Hint != "" {
				consoleln("  " + v.Hint)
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
					return variables, err
				}
				if value = strings.TrimSpace(value); value != "" || !v.Required || stored(v.Name) {
					break
				}
				core.ZBoth.Warn().Msgf("%s must be given.", v.Name)
			}
			if value != "" {
				variables[v.Name] = value
			}
		}
	}
	return variables, nil
}

// gatherKeyFile reads the key file of storage b from --storage-key-file or
// asks for its path; "" when b takes none or none is given. storedKey says
// one is stored already.
func gatherKeyFile(cmd *cobra.Command, b core.RemoteBackend, storedKey bool) (string, error) {
	switch {
	case flagChanged(cmd, flagStorageKeyFile):
		content, err := readSecretFile(cmd, flagStorageKeyFile)
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(content) == "" {
			return "", toError("the file given with --%s is empty", flagStorageKeyFile)
		}
		return content, nil
	case b.KeyFile == "":
	case quietMode():
		if b.KeyFileRequired && !storedKey {
			return "", toError("quiet mode needs the key file for %s: give --%s <path>: %s", b.Title, flagStorageKeyFile, b.KeyFile)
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
			return "", err
		}
		if path = strings.TrimSpace(path); path != "" {
			content, err := os.ReadFile(path)
			if err != nil {
				return "", toError("cannot read %s: %w", path, err)
			}
			warnIfReadable(path, "storage-key-file")
			return string(content), nil
		}
	}
	return "", nil
}

// sayChecking tells the user a try of a place can take a while; quiet says
// nothing.
func sayChecking() {
	if !quietMode() {
		core.ZBoth.Info().Msgf("Checking the place (this can take up to %d s)…", core.PlaceReachSeconds)
	}
}

// checkLocation tries the location; when archives there need their own
// password it is asked for (interactively), once.
func checkLocation(cmd *cobra.Command, name, kind string, l backup.RemotePlace, password string) (backup.PlaceCheck, string, error) {
	sayChecking()
	res, err := backup.CheckLocation(name, kind, l, password)
	if errors.Is(err, backup.ErrArchivePassword) && password == "" && !quietMode() && !flagChanged(cmd, flagArchivePasswordFile) {
		core.ZBoth.Info().Msg(err.Error())
		if password, err = hiddenInput("Password of the archives there:"); err != nil {
			return res, "", err
		}
		res, err = backup.CheckLocation(name, kind, l, password)
	}
	return res, password, err
}

// locationOf shows a location without anything a log must not hold.
func locationOf(l string) string { return core.RedactSecrets(l) }

// newPlaceCmds makes the commands that keep the backups of kind at a
// remote place, here, or both.
func newPlaceCmds(kind string) *placeCmds {
	kinds := kind + "s"
	c := &placeCmds{}
	c.menu = &cobra.Command{
		Use:         kinds,
		Annotations: traits(readOnly),
		Short:       "Keep the " + kinds + " of an instance on this computer, at a remote place (a bucket, another server), or both",
		Long: "By default the " + kindWhat[kind] + " of an instance are kept in its folder. They can also, or only, be kept in an S3 bucket, on an SFTP server, a restic REST server, " +
			"Azure, Google, Backblaze B2 or Swift, so that they survive the machine: one remote place per kind, in a restic repository opened with the instance's archive password. " +
			"Each run of the kind writes to every place it is kept; each place has its own prune and retention (`instance backup schedule`). " +
			"Where to log in is stored beside the " + kinds + ", readable by their owner only; it is not in backups, support bundles or the file explorer.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runMenu(cmd, labeledSubItems(cmd,
				[2]string{"show", "show - where the " + kinds + " are kept"},
				[2]string{"folder", "folder - the folder on this computer they are kept in"},
				[2]string{"set", "set - a remote place for the " + kinds},
				[2]string{"test", "test - try a place, or the one set, without changing anything"},
				[2]string{"both", "both - keep the " + kinds + " on this computer and at the remote place"},
				[2]string{flagRemoteOnly, flagRemoteOnly + " - keep the " + kinds + " only at the remote place"},
				[2]string{"local", "local - keep the " + kinds + " only on this computer again"},
			), "Choose where the "+kinds+" are kept:")
		},
	}
	c.show = &cobra.Command{
		Use:         "show",
		Annotations: traits(readOnly),
		Short:       "Show where the " + kinds + " of an instance are kept (never the logins)",
		Args:        cobra.NoArgs,
		RunE:        func(cmd *cobra.Command, _ []string) error { return runPlaceShow(cmd, kind) },
	}
	c.set = &cobra.Command{
		Use:   "set",
		Short: "Keep the " + kinds + " of an instance at a remote place: a bucket or another server",
		Long: "Choose the storage, its location and logins (asked for, or given with --" + flagLocation + ", --" + flagStorageLoginsFile + " and --" + flagStorageKeyFile + "), " +
			"which are tried before anything is stored. Where backups exist there already, their password is asked for (--" + flagArchivePasswordFile + "); " +
			"backups of another instance there are taken over only when confirmed (--" + flagTakeOver + "). " +
			"A new place keeps the " + kinds + " only there, unless --" + flagKeepLocal + " is given; a place set again keeps its choice. " +
			"What is on this computer stays there. Quiet mode needs everything from flags.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return runPlaceSet(cmd, kind) },
	}
	c.test = &cobra.Command{
		Use:         "test",
		Annotations: traits(readOnly),
		Short:       "Try a remote place for the " + kinds + " of an instance, or the one set, and change nothing",
		Long: "Try the location with the same input as `set` (or, without any of its flags, the location stored) and say what is there. " +
			"Nothing is stored and nothing is written at the location.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return runPlaceTest(cmd, kind) },
	}
	c.local = &cobra.Command{
		Use:   "local",
		Short: "Keep the " + kinds + " of an instance only on this computer again",
		Long: "The " + kinds + " at the remote place stay there; " + core.NameCLI + " no longer lists, sends to or prunes them. The stored logins stay in the credentials file under a kept key (`system maintain credentials forget` drops them). " +
			"New " + kinds + " are kept on this computer (`instance settings backups " + kinds + " folder`). " +
			"When the " + kinds + " are kept only at the remote place, those there are the only copies: it asks first, and quiet mode needs --" + flagForce + ".",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return runPlaceLocal(cmd, kind) },
	}
	c.both = &cobra.Command{
		Use:   "both",
		Short: "Keep the " + kinds + " of an instance on this computer and at its remote place",
		Long:  "The " + kinds + " are made on this computer, and each run of `instance backup " + kind + "` sends there what it makes, and what an earlier run could not send.",
		Args:  cobra.NoArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return runPlaceKeepLocal(cmd, kind, true) },
	}
	c.remoteOnly = &cobra.Command{
		Use:   flagRemoteOnly,
		Short: "Keep the " + kinds + " of an instance only at its remote place",
		Long:  "The " + kinds + " are kept at the remote place only. " + remoteOnlyNote[kind],
		Args:  cobra.NoArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return runPlaceKeepLocal(cmd, kind, false) },
	}
	c.menu.AddCommand(c.show, c.set, c.test, c.both, c.remoteOnly, c.local)
	addPlaceFlags(c, kinds)
	return c
}

// addPlaceFlags gives the place commands of a kind their flags.
func addPlaceFlags(c *placeCmds, kinds string) {
	for _, sub := range []*cobra.Command{c.show, c.set, c.test, c.both, c.remoteOnly, c.local} {
		sub.Flags().StringP("name", "n", "", "Name of the instance")
	}
	for _, sub := range []*cobra.Command{c.set, c.test} {
		sub.Flags().String(flagLocation, "", "The remote place of the "+kinds+", restic's way: s3:https://host/bucket/folder, sftp://user@host//path, rest:https://host/folder, azure:container:/folder, gs:bucket:/folder, b2:bucket:folder, swift:container:/folder")
		addLocationInputFlags(sub)
	}
	c.local.Flags().Bool(flagForce, false, "Go back to this computer without asking (required in quiet mode when the "+kinds+" are kept only at the remote place)")
	c.set.Flags().Bool(flagTakeOver, false, "Accept "+kinds+" of another instance at the location as this instance's (quiet mode refuses them without it)")
	c.set.Flags().Bool(flagKeepLocal, false, "Keep the "+kinds+" on this computer too; each run sends to the place what it makes (a new place keeps them only there; a place set again keeps its choice)")
}

// runPlaceShow says where the backups of kind are kept (never the logins).
func runPlaceShow(cmd *cobra.Command, kind string) error {
	kinds := kind + "s"
	name, err := targetInstance(cmd)
	if err != nil {
		return err
	}
	p, err := backup.PlaceOf(name, kind)
	if err != nil {
		return toError("could not tell where the %s of %s are: %w", kinds, name, err)
	}
	if p.Problem != "" {
		return toError("%s (`instance settings backups %s set`, or `local` for this computer only)", p.Problem, kinds)
	}
	if p.Location == "" {
		core.ZBoth.Info().Msgf("The %s of %s are kept on this computer, in %s.", kinds, name, p.Folder)
		return nil
	}
	if p.Local {
		core.ZBoth.Info().Msgf("The %s of %s are kept on this computer (%s) and at %s.", kinds, name, p.Folder, locationOf(p.Location))
	} else {
		core.ZBoth.Info().Msgf("The %s of %s are kept only at %s.", kinds, name, locationOf(p.Location))
	}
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
}

// runPlaceSet tries a remote place for the backups of kind and makes it
// theirs.
func runPlaceSet(cmd *cobra.Command, kind string) error {
	kinds := kind + "s"
	name, err := targetInstance(cmd)
	if err != nil {
		return err
	}
	place, err := backup.PlaceOf(name, kind)
	if err != nil {
		return toError("could not tell where the %s of %s are: %w", kinds, name, err)
	}
	local, err := placeKeepsLocal(cmd, name, kinds, place)
	if err != nil {
		return err
	}
	l, err := gatherLocation(cmd, place, flagLocation)
	if err != nil {
		return err
	}
	l.Local = local
	password, err := archivePasswordFromFlag(cmd)
	if err != nil {
		return err
	}
	res, password, err := checkLocation(cmd, name, kind, l, password)
	if err != nil {
		return err // names the location and the reason
	}
	core.ZBoth.Info().Msg(res.Message)
	takeOver, proceed, err := confirmTakeOver(cmd, name, kind, l, res)
	if err != nil || !proceed {
		return err
	}
	check, err := backup.SetLocation(name, kind, l, password, takeOver)
	if err != nil {
		return toError("could not set the %s location: %w", kind, err)
	}
	if core.DryRun() {
		return nil
	}
	if check.KeptKey != "" {
		core.ZBoth.Info().Msg(backup.PlaceLoginsKeptNotice(name, kind, place.Location, check.KeptKey))
	}
	if l.Local {
		core.ZBoth.Info().Msgf("The %s of %s are kept on this computer and at %s from now on; each `instance backup %s` sends there what it makes.", kinds, name, locationOf(l.Location), kind)
	} else {
		core.ZBoth.Info().Msgf("The %s of %s are kept only at %s from now on. %s", kinds, name, locationOf(l.Location), remoteOnlyNote[kind])
	}
	core.ZBoth.Info().Msgf("Prune them there on a schedule of their own: `instance backup schedule --%s weekly`.", pruneFlag(core.PlaceName(kind, core.BackupPlaceRemote)))
	core.ZBoth.Info().Msg(backup.ArchivePasswordNotice(name, false))
	core.ZBoth.Warn().Msgf("Keep the archive password safe: the %s at the location cannot be opened without it.", kinds)
	return nil
}

// placeKeepsLocal says whether the backups stay on this computer too: as
// --keep-local says, as a place set again had it, or, for a new place
// without flags, as asked.
func placeKeepsLocal(cmd *cobra.Command, name, kinds string, place backup.PlaceInfo) (bool, error) {
	local := place.Location != "" && place.Local
	switch {
	case flagChanged(cmd, flagKeepLocal):
		local = core.ToBool(flagVal(cmd, flagKeepLocal))
	case place.Location == "" && !quietMode() && !anyFlagChanged(cmd, locationInputFlags):
		onlyThere := "only at the remote place (they are made there)"
		picked, err := prompter.Select(toSprintf("Where should the %s of %s be kept?", kinds, name), []string{onlyThere, "on this computer and at the remote place (each run sends there what it makes)"})
		if err != nil {
			return false, err
		}
		local = picked != onlyThere
	}
	return local, nil
}

// confirmTakeOver decides about backups of other instances at the place:
// taken over with --take-over or when confirmed; refused in quiet mode.
// proceed is false when the user declined.
func confirmTakeOver(cmd *cobra.Command, name, kind string, l backup.RemotePlace, res backup.PlaceCheck) (takeOver, proceed bool, err error) {
	kinds := kind + "s"
	takeOver = core.ToBool(flagVal(cmd, flagTakeOver))
	if len(res.Others) == 0 {
		return takeOver, true, nil
	}
	core.ZBoth.Warn().Msgf("The %s there are of %s, not of %s. Pruning the %s of %s would delete theirs too.", kinds, strings.Join(res.Others, ", "), name, kinds, name)
	switch {
	case takeOver:
		core.LogDecision(name, kind+" location").Str("choice", "take over").Str("reason", "--"+flagTakeOver).Msgf("The %s of %s at %s are taken over.", kinds, strings.Join(res.Others, ", "), locationOf(l.Location))
	case quietMode():
		return false, false, toError("%s: %w. Give --%s to take them over as the %s of %s", strings.Join(res.Others, ", "), backup.ErrArchivesOfOthers, flagTakeOver, kinds, name)
	default:
		ok, err := prompter.Confirm(toSprintf("Take over these %s as the %s of %s?", kinds, kinds, name), false)
		if err != nil {
			return false, false, err
		}
		if !ok {
			core.ZBoth.Info().Msg("The location was not set.")
			return false, false, nil
		}
		takeOver = true
	}
	return takeOver, true, nil
}

// runPlaceTest tries a place for the backups of kind, or the one set, and
// changes nothing.
func runPlaceTest(cmd *cobra.Command, kind string) error {
	kinds := kind + "s"
	name, err := targetInstance(cmd)
	if err != nil {
		return err
	}
	place, err := backup.PlaceOf(name, kind)
	if err != nil {
		return toError("could not tell where the %s of %s are: %w", kinds, name, err)
	}
	var l backup.RemotePlace
	password := ""
	if anyFlagChanged(cmd, locationInputFlags) || place.Location == "" {
		if l, err = gatherLocation(cmd, place, flagLocation); err != nil {
			return err
		}
		if password, err = archivePasswordFromFlag(cmd); err != nil {
			return err
		}
	} else {
		l = backup.RemotePlace{Location: place.Location} // the engine fills in what is stored
	}
	res, _, err := checkLocation(cmd, name, kind, l, password)
	if err != nil {
		return err
	}
	core.ZBoth.Info().Msgf("%s: %s", locationOf(l.Location), res.Message)
	if len(res.Others) > 0 {
		core.ZBoth.Warn().Msgf("The %s there are of %s, not of %s.", kinds, strings.Join(res.Others, ", "), name)
	}
	return nil
}

// runPlaceLocal keeps the backups of kind only on this computer again,
// asking first when those at the remote place are the only copies.
func runPlaceLocal(cmd *cobra.Command, kind string) error {
	kinds := kind + "s"
	name, err := targetInstance(cmd)
	if err != nil {
		return err
	}
	place, err := backup.PlaceOf(name, kind)
	if err != nil {
		return toError("could not tell where the %s of %s are: %w", kinds, name, err)
	}
	if place.Location == "" && place.Problem == "" {
		core.ZBoth.Info().Msgf("The %s of %s are kept on this computer only already.", kinds, name)
		return nil
	}
	where := locationOf(place.Location)
	if place.Problem != "" {
		core.ZBoth.Warn().Msg(place.Problem)
		where = "the storage"
	}
	question := toSprintf("Keep the %s of %s only on this computer again? Those at %s stay there and %s no longer lists or prunes them", kinds, name, where, core.NameCLI)
	// kept only there (or a place that can't be read), the backups
	// there are the only copies
	onlyThere := !place.Local
	if onlyThere {
		question = backup.OnlyCopiesWarning(name, kind, where) + toSprintf(" Keep the %s only on this computer again?", kinds)
	}
	if !core.DryRun() && !flagOn(cmd, flagForce) && (!quietMode() || onlyThere) {
		ok, err := confirmAction(question, false, toSprintf("pass --%s to go back to this computer all the same", flagForce))
		if err != nil {
			return err
		}
		if !ok {
			core.ZBoth.Info().Msg("Operation cancelled.")
			return nil
		}
	}
	keptKey, err := backup.RemoveLocationKeeping(name, kind)
	if err != nil {
		return toError("could not keep the %s on this computer only: %w", kinds, err)
	}
	if core.DryRun() {
		return nil
	}
	core.ZBoth.Info().Msgf("The %s of %s are kept on this computer only again, in %s. The %s at %s stay there; %s no longer lists or prunes them.", kinds, name, place.Folder, kinds, where, core.NameCLI)
	if keptKey != "" {
		core.ZBoth.Info().Msg(backup.PlaceLoginsKeptNotice(name, kind, where, keptKey))
	}
	return nil
}

// runPlaceKeepLocal keeps the backups of kind, which have a remote place,
// on this computer and there (local) or only there.
func runPlaceKeepLocal(cmd *cobra.Command, kind string, local bool) error {
	kinds := kind + "s"
	name, err := targetInstance(cmd)
	if err != nil {
		return err
	}
	if err := backup.SetPlaceLocal(name, kind, local); err != nil {
		return toError("could not change where the %s are kept: %w", kinds, err)
	}
	if core.DryRun() {
		return nil
	}
	p, _ := backup.PlaceOf(name, kind)
	if local {
		core.ZBoth.Info().Msgf("The %s of %s are kept on this computer and at %s; each `instance backup %s` sends there what it makes, and what is not there yet.", kinds, name, locationOf(p.Location), kind)
	} else {
		core.ZBoth.Info().Msgf("The %s of %s are kept only at %s from now on. %s", kinds, name, locationOf(p.Location), remoteOnlyNote[kind])
	}
	return nil
}

// addLocationInputFlags gives a command the flags that give a location's
// logins and password; only files, never values.
func addLocationInputFlags(cmd *cobra.Command) {
	cmd.Flags().String(flagStorageLoginsFile, "", "A file of NAME=value lines with the logins of the storage (# comments and blank lines are ignored); read by "+core.NameCLI+" itself")
	cmd.Flags().String(flagStorageKeyFile, "", "The key file of the storage (an SSH private key, a Google service account file); its content is stored")
	cmd.Flags().String(flagArchivePasswordFile, "", "A file whose first line is the password of the restic repository at the place (the instance's archive password)")
}
