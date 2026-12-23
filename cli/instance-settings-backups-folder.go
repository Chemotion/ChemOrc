package cli

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/spf13/cobra"
)

// The flags of `instance settings backups snapshots|archives folder`: the
// folder (--path, or --default for the instance's own) and the consent to
// move the backups there, which quiet mode needs.
const (
	flagFolderPath    = "path"
	flagFolderDefault = "default"
	flagFolderMove    = "move"
)

// newFolderCmd makes `folder` for the backups of kind: the folder on this
// computer they are kept in.
func newFolderCmd(kind string) *cobra.Command {
	kinds := kind + "s"
	long := "By default the " + kindWhat[kind] + " of an instance are kept in its folder. Another folder can hold them instead: on another disk, behind a link, or on a network mount (sshfs, NFS, SMB). " +
		"It must be empty or hold only this instance's " + kinds + ", may not be used by another instance or by the other kind of backup, and must be writable by you and by Docker: a short container tries it. " +
		"The " + kinds + " there now are moved into the new folder, after a warning that says how much moves and a confirmation (--" + flagFolderMove + " in quiet mode). " +
		"--" + flagFolderDefault + " goes back to the instance's own folder. Removing the instance or uninstalling " + core.NameCLI + " never touches a folder outside the instance's folder."
	if kind == core.BackupKindArchive {
		long += " A network folder works for archives, but a remote place reached over SFTP (`instance settings backups archives set`) is the better choice."
	}
	cmd := &cobra.Command{
		Use:   "folder",
		Short: "Choose the folder on this computer the " + kinds + " of an instance are kept in, and move them there",
		Long:  long,
		Args:  cobra.NoArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return runFolder(cmd, kind) },
	}
	cmd.Flags().StringP("name", "n", "", "Name of the instance")
	cmd.Flags().String(flagFolderPath, "", "The folder to keep the "+kinds+" in, as a full path (made if it doesn't exist); a relative path is taken from the current folder")
	cmd.Flags().Bool(flagFolderDefault, false, "Keep the "+kinds+" in the instance's own folder again")
	cmd.Flags().Bool(flagFolderMove, false, "Move the "+kinds+" there without asking (required in quiet mode when there are any)")
	cmd.MarkFlagsMutuallyExclusive(flagFolderPath, flagFolderDefault)
	return cmd
}

// runFolder moves the backups of kind to the folder chosen, after a
// warning and a confirmation when there are any.
func runFolder(cmd *cobra.Command, kind string) error {
	kinds := kind + "s"
	name, err := getTargetInstance(cmd)
	if err != nil {
		return err
	}
	current, err := backup.LocalFolderOf(name, kind)
	if err != nil {
		return toError("could not tell where the %s of %s are: %w", kinds, name, err)
	}
	path, err := folderPathInput(cmd, name, kinds, current)
	if err != nil || path == nil {
		return err
	}
	change, err := backup.CheckLocalFolder(name, kind, *path)
	if err != nil {
		return toError("%s can't hold the %s of %s: %w", folderWords(*path, current), kinds, name, err)
	}
	if change.Unchanged {
		core.ZBoth.Info().Msg(change.Message)
		return nil
	}
	for _, w := range change.Warnings {
		core.ZBoth.Warn().Msg(w)
	}
	if change.Entries > 0 {
		core.ZBoth.Warn().Msg(change.Message)
		switch {
		case flagOn(cmd, flagFolderMove):
			core.LogDecision(name, kind+" folder").Str("choice", "move").Str("reason", "--"+flagFolderMove).Msgf("Moving %s of %s, as --%s says.", change.Size, kinds, flagFolderMove)
		case quietMode():
			return toError("%s Quiet mode needs --%s to move them", change.Message, flagFolderMove)
		case !core.DryRun():
			ok, err := prompter.Confirm(toSprintf("Move the %s of %s (%s) to %s?", kinds, name, change.Size, change.To), false)
			if err != nil {
				return err
			}
			if !ok {
				core.ZBoth.Info().Msg("Nothing was changed.")
				return nil
			}
		}
	}
	if _, err := backup.SetLocalFolder(name, kind, *path, true); err != nil {
		if errors.Is(err, backup.ErrLocalFolderMove) {
			return toError("%w", err)
		}
		return toError("could not change the folder of the %s of %s: %w", kinds, name, err)
	}
	if core.DryRun() {
		return nil
	}
	core.ZBoth.Info().Msgf("The %s of %s are kept in %s from now on.", kinds, name, change.To)
	if current.Chosen && change.Entries > 0 {
		core.ZBoth.Info().Msgf("The folder %s stays where it is; it is empty now.", change.From)
	}
	return nil
}

// folderPathInput is the folder the user chose: --path (absolute, from the
// current folder), "" for --default, or asked for; nil when the user left.
func folderPathInput(cmd *cobra.Command, name, kinds string, current backup.LocalFolder) (*string, error) {
	switch {
	case flagOn(cmd, flagFolderDefault):
		own := ""
		return &own, nil
	case flagChanged(cmd, flagFolderPath):
		p := strings.TrimSpace(flagVal(cmd, flagFolderPath))
		if p == "" {
			return nil, toError("--%s needs a folder; --%s goes back to the instance's own folder", flagFolderPath, flagFolderDefault)
		}
		if !filepath.IsAbs(p) && !strings.HasPrefix(p, "~") {
			abs, err := filepath.Abs(p)
			if err != nil {
				return nil, err
			}
			p = abs
		}
		return &p, nil
	case quietMode():
		return nil, toError("quiet mode needs --%s <folder> or --%s", flagFolderPath, flagFolderDefault)
	}
	core.ZBoth.Info().Msgf("The %s of %s are kept in %s (%s).", kinds, name, current.Folder, current.Size)
	another, back := "another folder", "the instance's own folder again ("+current.Default+")"
	options := []string{another}
	if current.Chosen {
		options = append(options, back)
	}
	options = append(options, core.ColoredExit)
	picked, err := prompter.Select(toSprintf("Where should the %s of %s be kept?", kinds, name), options)
	if err != nil {
		return nil, err
	}
	switch picked {
	case core.ColoredExit:
		return nil, errUserExit
	case back:
		own := ""
		return &own, nil
	}
	p, err := prompter.String(toSprintf("Full path of the folder, for example %s:", core.BackupFolderExample), func(s string) error {
		if s = strings.TrimSpace(s); s == "" || !(filepath.IsAbs(s) || strings.HasPrefix(s, "~")) {
			return toError("give a full path, such as %s", core.BackupFolderExample)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	p = strings.TrimSpace(p)
	return &p, nil
}

// folderWords names the folder chosen: path, or the instance's own.
func folderWords(path string, current backup.LocalFolder) string {
	if path == "" {
		return current.Default
	}
	return path
}

func init() {
	for kind, cmds := range placeMenus {
		cmds.menu.AddCommand(newFolderCmd(kind))
	}
}
