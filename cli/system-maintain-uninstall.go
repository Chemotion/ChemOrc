package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/proxy"
	"github.com/rs/zerolog"
	"github.com/spf13/cobra"
)

var uninstallAdvancedRootCmd = &cobra.Command{
	Use:   "uninstall",
	Args:  cobra.NoArgs,
	Short: toSprintf("uninstall %s completely", core.NameCLI),
	RunE: func(_ *cobra.Command, _ []string) error {
		// Security: a script must not be able to wipe the installation.
		// QuietRun also sees a -q given for this run only, and without a
		// terminal (cron, a pipe, ssh without -t) nobody can answer.
		if core.QuietRun() {
			return toError("for security reasons, uninstall will not run in quiet mode")
		}
		if !stdioIsTerminal() {
			return toError("for security reasons, uninstall only runs interactively, in a terminal")
		}
		// Traefik goes with chemOrc: containers of others that use it lose it
		if others, err := proxy.OtherContainers(); err != nil {
			return err
		} else if len(others) > 0 {
			core.ZBoth.Warn().Msgf("Other containers use chemOrc's reverse proxy (Traefik): %s. They can't be reached through it once %s is uninstalled.", strings.Join(others, ", "), core.NameCLI)
			typed, err := prompter.String(toSprintf("Type %q to go on anyway", otherContainersWord), nil)
			if err != nil {
				return err
			}
			if strings.TrimSpace(typed) != otherContainersWord {
				return toError("not confirmed; nothing was changed")
			}
		}
		// Type-to-confirm guard (skipped in a dry run, which removes nothing, and under `go test`).
		if !core.DryRun() && !testing.Testing() {
			typedConfirm, err := prompter.String(toSprintf("Type %q to confirm uninstallation", core.NameCLI), nil)
			if err != nil {
				return err
			}
			if typedConfirm != core.NameCLI {
				return toError("uninstallation confirmation failed: name mismatch")
			}
		}
		if zerolog.GlobalLevel() > zerolog.DebugLevel {
			zerolog.SetGlobalLevel(zerolog.DebugLevel)
		}
		core.ZBoth.Debug().Msgf("Uninstall operates in debug mode!")
		kept := chosenFoldersOfAll()
		question := toSprintf("Are you sure you want to uninstall %s completely; this also removes all instances of %s", core.NameCLI, core.NameProject)
		if len(kept) > 0 {
			question += toSprintf(" (their backups are kept; the folders chosen for them are never touched: %s)", strings.Join(kept, "; "))
		}
		sure, err := prompter.Confirm(question, false)
		if err != nil {
			return err
		}
		if !sure {
			core.ZBoth.Info().Msgf("Nothing was done.")
			if !core.Conf.GetBool(core.JoinKey(core.StateWord, "debug")) {
				zerolog.SetGlobalLevel(zerolog.InfoLevel)
			}
			return nil
		}
		keep, err := prompter.Select("Do you want to keep the log file after successful uninstallation", []string{"yes", "no", core.ColoredExit})
		if err != nil {
			return err
		}
		// The image record goes with the uninstall: read it first, to offer
		// this installation's images afterwards.
		record, errRecord := core.ReadImageRecord()
		if errRecord != nil {
			core.ZLog.Debug().Err(errRecord).Msgf("Could not read %s", core.ImageRecordFilename)
		}
		switch keep {
		case core.ColoredExit:
			return errUserExit
		case "yes":
			err = engine.AdvancedUninstall(false)
		case "no":
			err = engine.AdvancedUninstall(true)
		}
		if err != nil {
			return err
		}
		if len(kept) > 0 && !core.DryRun() {
			core.ZBoth.Info().Msgf("The folders chosen for backups stay where they are: %s. Delete them yourself when they are no longer needed.", strings.Join(kept, "; "))
		}
		if err := offerUninstallImages(record); err != nil {
			return err
		}
		return offerCompletionOff()
	},
}

// offerCompletionOff asks to take completion with Tab away too, where it is
// on: it belongs to the user, whose other installations may use it.
func offerCompletionOff() error {
	shells := engine.CompletionEnabled()
	if len(shells) == 0 || core.DryRun() {
		return nil
	}
	off, err := prompter.Confirm(toSprintf("Also switch off completion with Tab (%s)? Keep it if you use %s in another folder", strings.Join(shells, ", "), core.NameCLI), true)
	if err != nil || !off {
		return err
	}
	for _, shell := range shells {
		if _, err := engine.DisableCompletion(shell); err != nil {
			return toError("could not switch completion off for %s: %w", shell, err)
		}
	}
	return nil
}

func init() {
}

// chosenFoldersOfAll names, for each instance with folders chosen for its
// backups, those folders ("main: snapshots in X and archives in Y").
func chosenFoldersOfAll() []string {
	var kept []string
	for _, given := range core.AllInstances() {
		if text := chosenFoldersText(core.GetInternalName(given)); text != "" {
			kept = append(kept, given+": "+text)
		}
	}
	slices.Sort(kept)
	return kept
}
