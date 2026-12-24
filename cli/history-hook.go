package cli

import (
	"errors"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/history"
	"github.com/Chemotion/chemOrc/engine/proxy"
	"github.com/spf13/cobra"
)

// The CLI's hook into the history of chemOrc's files (engine/history/history.go):
// every command without readOnly is an action. Before it runs, hand
// edits made since the last record are committed on their own
// (historyBeforeCommand, from the root pre-run); after it ends, its changes
// are committed (historyAfterCommand, from dispatch and Execute, so a
// command picked from a menu and one that fails are recorded too). Both do
// nothing while the history is off, in a dry run, and for the dashboard's
// own commands (the dashboard records each operation itself, api/api.go).

// historyCurrentPath is the command whose changes are still to be recorded;
// historyCurrentBackup says whether that is a backup job.
var (
	historyCurrentPath   string
	historyCurrentBackup bool
)

func historyBeforeCommand(cmd *cobra.Command) {
	path := commandPath(cmd)
	if core.DryRun() || isReadOnly(cmd) || isSelfLocking(cmd) {
		return
	}
	historyAfterCommand(nil) // a command started from another one's RunE
	historyCurrentPath, historyCurrentBackup = path, isBackupJob(cmd)
	history.HistoryBeforeAction(historyIface())
}

func historyAfterCommand(err error) {
	if historyCurrentPath == "" {
		return
	}
	iface := historyIface()
	path := historyCurrentPath
	historyCurrentPath, historyCurrentBackup = "", false
	failed := err != nil && !errors.Is(err, errUserExit) && !errors.Is(err, errUserCancelled)
	// Instances may have come, gone or moved: the proxy follows (no-op
	// without a configured proxy), and its files go into this record.
	proxy.RefreshProxy()
	history.HistoryRecord(path, iface, failed)
}
