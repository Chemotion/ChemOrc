package cli

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/spf13/cobra"
)

var systemLogCmd = &cobra.Command{
	Use:         "log",
	Annotations: traits(readOnly, startupFree),
	Args:        cobra.NoArgs,
	Short:       "Show " + core.NameCLI + "'s own log, filtered, without needing jq",
	Long: "Show " + core.NameCLI + "'s own log (" + core.LogDisplayName + ", " + core.LogFolder + "/" + core.LogWarnFilename + " and their rotated, compressed files), oldest line first, " +
		"as readable lines: time, level, message and the key fields (instance, action, outcome, duration, error, reference, op, run, iface). " +
		"Every filter given must match: --run and --op take the ids of a reference (`reference 1a2b3c4d/5e6f7a` is --op 1a2b3c4d/5e6f7a, or --run 1a2b3c4d --op 5e6f7a); " +
		"--op also matches the lines of the operations inside it. --level is the lowest level shown; --since is a duration back from now (90m, 2h, 3d) " +
		"or a time (2026-12-08 14:30). --json passes the lines through as they were written. " +
		"The warn file reaches back further than the full log: older warnings and errors are shown too. " +
		"It reads files only, so it works when " + core.NameCLI + " cannot start normally (no Docker, a broken configuration, the dashboard running). " +
		"It prints nothing in quiet mode.",
	RunE: func(cmd *cobra.Command, _ []string) error {
		if core.QuietRun() {
			return toError("the log cannot be shown in quiet mode: it prints nothing")
		}
		filter, err := logFilterFrom(cmd)
		if err != nil {
			return err
		}
		limit, _ := cmd.Flags().GetInt("limit")
		if limit < 0 {
			return toError("--limit must be 0 (all lines) or more, got %d", limit)
		}
		asJSON, _ := cmd.Flags().GetBool("json")
		shown := 0
		show := func(e core.LogEntry) error {
			shown++
			if asJSON {
				_, err := fmt.Fprintf(os.Stdout, "%s\n", e.Raw)
				return err
			}
			_, err := fmt.Fprintln(os.Stdout, core.FormatLogEntry(e))
			return err
		}
		if limit > 0 {
			// Only the newest lines, as the dashboard shows them.
			var newest []core.LogEntry
			newest, _, err = core.LastLogEntries(filter, limit)
			for _, e := range newest {
				if err == nil {
					err = show(e)
				}
			}
		} else {
			err = core.ReadLog(filter, show)
		}
		if err != nil {
			return err
		}
		if shown == 0 {
			// stderr with --json, so that stdout stays what a pipe expects
			out := os.Stdout
			if asJSON {
				out = os.Stderr
			}
			fmt.Fprintln(out, "No log lines match.")
		}
		core.ZLog.Debug().Int("lines", shown).Msg("Showed the log")
		return nil
	},
}

// logFilterFrom reads the filter flags of `system check log`.
func logFilterFrom(cmd *cobra.Command) (core.LogFilter, error) {
	var filter core.LogFilter
	filter.Run, _ = cmd.Flags().GetString("run")
	filter.Op, _ = cmd.Flags().GetString("op")
	filter.Instance, _ = cmd.Flags().GetString("instance")
	filter.Run, filter.Op = strings.TrimSpace(filter.Run), strings.TrimSpace(filter.Op)
	if level, _ := cmd.Flags().GetString("level"); level != "" {
		parsed, err := core.ParseLogLevel(level)
		if err != nil {
			return filter, err
		}
		filter.MinLevel, filter.LevelSet = parsed, true
	}
	if since, _ := cmd.Flags().GetString("since"); since != "" {
		parsed, err := core.ParseLogSince(since, time.Now())
		if err != nil {
			return filter, err
		}
		filter.Since = parsed
	}
	return filter, nil
}

func init() {
	systemLogCmd.Flags().String("run", "", "only the lines of this run (the first part of a reference)")
	systemLogCmd.Flags().String("op", "", "only the lines of this operation and those inside it (an op id, or a whole reference <run>/<op>)")
	systemLogCmd.Flags().String("instance", "", "only the lines about this instance")
	systemLogCmd.Flags().String("level", "", "the lowest level shown: trace, debug, info, warn or error")
	systemLogCmd.Flags().String("since", "", "only newer lines: a duration back from now (90m, 2h, 3d) or a time (2026-12-08 14:30)")
	systemLogCmd.Flags().Int("limit", 0, "only the newest this many matching lines (default 0: all of them)")
	systemLogCmd.Flags().Bool("json", false, "print the lines as they were written (JSON), for jq and scripts")
}
