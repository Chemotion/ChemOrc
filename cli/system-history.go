package cli

import (
	"fmt"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/history"
	"github.com/spf13/cobra"
)

// `system history`: the history of chemOrc's own files in a local git
// repository (engine/history/history.go). Off by default.
var historyAdvancedRootCmd = &cobra.Command{
	Use:         "history",
	Annotations: traits(readOnly),
	Args:        cobra.NoArgs,
	Short:       "Keep a history of " + core.NameCLI + "'s own files (off by default)",
	Long: "Keep a history of " + core.NameCLI + "'s own files (chem_orc.yml and the instances' compose files) in a local git repository below the work folder, " +
		"with one entry per action that changes them. It is not a backup: databases and attachments are not in it. " +
		"It keeps the secrets in those files (the instances' keys, restic passwords) for as long as it lasts. Needs git.",
	RunE: func(cmd *cobra.Command, _ []string) error {
		if !history.HistoryEnabled() {
			core.ZBoth.Info().Msg("The history of chemOrc's files is off.")
			if problem := history.HistoryGitProblem(); problem != "" {
				core.ZBoth.Info().Msg(problem)
			}
			return runMenu(cmd, labeledSubItems(cmd,
				[2]string{"enable", "enable - turn the history on"},
			), "Select history action:")
		}
		return runMenu(cmd, labeledSubItems(cmd,
			[2]string{"list", "list - the records, newest first"},
			[2]string{"show", "show - one record and the files it changed"},
			[2]string{"diff", "diff - the changes of a record, or between two"},
			[2]string{"restore", "restore - put the files back as they were in a record"},
			[2]string{"prune", "prune - drop the older records (and the secrets in them)"},
			[2]string{"disable", "disable - turn the history off"},
		), "Select history action:")
	},
}

var historyListCmd = &cobra.Command{
	Use:         "list",
	Annotations: traits(readOnly),
	Args:        cobra.NoArgs,
	Short:       "List the records of the history, newest first (id, date, what changed)",
	RunE: func(_ *cobra.Command, _ []string) error {
		entries, err := history.HistoryList()
		if err != nil {
			return err
		}
		var b strings.Builder
		for _, e := range entries {
			fmt.Fprintf(&b, "%s  %s  %s\n", e.ID, e.Date, e.Subject)
		}
		historyPrint(b.String(), true)
		return nil
	},
}

var historyShowCmd = &cobra.Command{
	Use:         "show <id>",
	Annotations: traits(readOnly),
	Args:        cobra.MaximumNArgs(1),
	Short:       "Show one record of the history and the files it changed",
	RunE: func(_ *cobra.Command, args []string) error {
		id, err := resolvePositionalOrPrompt(args, 0, "Id of the record (from `system history list`):")
		if err != nil {
			return err
		}
		out, err := history.HistoryShow(id)
		if err != nil {
			return err
		}
		historyPrint(out, true)
		return nil
	},
}

var historyDiffCmd = &cobra.Command{
	Use:         "diff <id> [<id>]",
	Annotations: traits(readOnly),
	Args:        cobra.MaximumNArgs(2),
	Short:       "Show the changes of one record, or between two records",
	Long: "Show the changes of one record, or between two records (the older id first). " +
		"The output can contain secrets (keys in compose.orc.yml, passwords in chem_orc.yml).",
	RunE: func(_ *cobra.Command, args []string) error {
		from, err := resolvePositionalOrPrompt(args, 0, "Id of the record (from `system history list`):")
		if err != nil {
			return err
		}
		to := ""
		if len(args) > 1 {
			to = args[1]
		}
		out, err := history.HistoryDiff(from, to)
		if err != nil {
			return err
		}
		historyPrint(out, false)
		return nil
	},
}

var historyRestoreCmd = &cobra.Command{
	Use:   "restore <id>",
	Args:  cobra.MaximumNArgs(1),
	Short: "Put " + core.NameCLI + "'s files back as they were in a record (files only, not data)",
	Long: "Put " + core.NameCLI + "'s files back as they were in a record of the history, and record that as a new entry. " +
		"Only files are restored: volumes, images and containers are not, so this refuses while an instance it touches is running. " +
		"A compose file from before an upgrade does not fit the upgraded database: roll back with `instance backup restore` instead. " +
		"Files that did not exist then are left as they are.",
	RunE: func(_ *cobra.Command, args []string) error {
		id, err := resolvePositionalOrPrompt(args, 0, "Id of the record to go back to (from `system history list`):")
		if err != nil {
			return err
		}
		ok, err := confirmAction(toSprintf("Put chemOrc's files back as they were in %s?", id), len(args) == 1, "give the id on the command line")
		if err != nil || !ok {
			return err
		}
		result, err := history.HistoryRestore(id, historyIface())
		for _, f := range result.Restored {
			core.ZBoth.Info().Msgf("Restored %s", f)
		}
		if len(result.Kept) > 0 {
			core.ZBoth.Warn().Msgf("These files did not exist in %s and were left as they are: %s", id, strings.Join(result.Kept, ", "))
		}
		for _, folder := range result.ComposeRestored {
			core.ZBoth.Warn().Msgf("The compose file in %s/%s is back as it was in %s. If that is from before an upgrade, the database has been upgraded since and does not fit it: don't start the instance with it, roll back with `%s instance backup restore` (which restores the pre-upgrade snapshot).", core.InstancesWord, folder, id, core.CommandForCLI)
		}
		return err
	},
}

var historyPruneCmd = &cobra.Command{
	Use:   "prune",
	Args:  cobra.NoArgs,
	Short: "Restart the history at the current state, dropping every older record and the secrets in it",
	RunE: func(cmd *cobra.Command, _ []string) error {
		prune := core.ToBool(flagVal(cmd, "force"))
		if !prune {
			var err error
			if prune, err = confirmAction("Drop every older record of the history (it then starts again from the current state)?", false, "pass --force to prune without asking"); err != nil || !prune {
				return err
			}
		}
		return history.HistoryPrune(historyIface())
	},
}

// historyPrint shows out on the terminal. Quiet mode prints nothing: then
// out goes to the log if loggable (a diff isn't: it can carry secrets, and
// chem_orc.log is served by the dashboard).
func historyPrint(out string, loggable bool) {
	if !quietMode() {
		console(out)
		return
	}
	if loggable {
		core.ZLog.Info().Msg(out)
	} else {
		core.ZLog.Info().Msg("Quiet mode: the diff is not shown, and not written to the log (it can contain secrets).")
	}
}

var historyEnableCmd = &cobra.Command{
	Use:   "enable",
	Args:  cobra.NoArgs,
	Short: "Turn the history on (needs git) and record the current state",
	RunE: func(_ *cobra.Command, _ []string) error {
		return history.HistoryEnable(historyIface())
	},
}

var historyDisableCmd = &cobra.Command{
	Use:   "disable",
	Args:  cobra.NoArgs,
	Short: "Turn the history off; its repository is kept unless --delete",
	RunE: func(cmd *cobra.Command, _ []string) error {
		deleteRepo := core.ToBool(flagVal(cmd, "delete"))
		if !flagChanged(cmd, "delete") && history.HistoryRepoExists() {
			var err error
			if deleteRepo, err = resolveConfirm("Also delete the history? It holds old copies of the instances' secret keys; deleting it is the way to drop them.", false); err != nil {
				return err
			}
		}
		return history.HistoryDisable(deleteRepo)
	},
}

// historyIface says how chemOrc was started, for the Chemorc-Iface trailer:
// "cron" for a scheduled backup (a backup command, quiet, no terminal),
// "cli" otherwise. The dashboard records with "gui" (api/api.go).
func historyIface() string {
	if historyCurrentBackup && quietMode() && !stdioIsTerminal() {
		return "cron"
	}
	return "cli"
}

func init() {
	historyAdvancedRootCmd.AddCommand(historyEnableCmd, historyDisableCmd, historyListCmd, historyShowCmd, historyDiffCmd, historyRestoreCmd, historyPruneCmd)
	historyPruneCmd.Flags().Bool("force", false, "Prune without asking (required in quiet mode)")
	historyDisableCmd.Flags().Bool("delete", false, "Also delete the history's repository (and the secrets in it)")
}
