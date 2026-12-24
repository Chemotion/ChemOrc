package cli

import (
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/spf13/cobra"
)

var logInstanceRootCmd = &cobra.Command{
	Use:         "logs",
	Annotations: traits(readOnly, belowMinimum),
	Args:        cobra.NoArgs,
	Short:       "Get logs of an instance of " + core.NameCLI,
	RunE: func(cmd *cobra.Command, _ []string) error {
		if quietMode() {
			return toError("logs cannot be printed in quiet mode")
		}
		services := core.GetServices(core.CurrentInstance)
		var logOf []string
		switch {
		case flagChanged(cmd, "all") && core.ToBool(flagVal(cmd, "all")):
			if flagChanged(cmd, "service") {
				core.ZBoth.Warn().Msgf("You used the `--service` and `--all` flags. Ignoring the `--service` flag.")
			}
			logOf = services
		case flagChanged(cmd, "service"):
			svc := strings.ToLower(flagVal(cmd, "service"))
			if core.ElementInSlice(svc, &services) == -1 {
				return toError("no service called %s found associated with the instance called %s", svc, core.CurrentInstance)
			}
			logOf = []string{svc}
		default:
			selected, err := prompter.Select("Please select the service whose logs you want", append([]string{"all services"}, services...))
			if err != nil {
				return err
			}
			if selected == "all services" {
				logOf = services
			} else {
				logOf = []string{selected}
			}
		}
		var args []string
		args = append(args, "--tail", flagVal(cmd, "tail"))
		if core.ToBool(flagVal(cmd, "details")) {
			args = append(args, "--details")
		}
		if core.ToBool(flagVal(cmd, "timestamps")) {
			args = append(args, "--timestamps")
		}
		if flagChanged(cmd, "since") {
			args = append(args, "--since", flagVal(cmd, "since"))
		}
		if flagChanged(cmd, "until") {
			args = append(args, "--until", flagVal(cmd, "until"))
		}
		follow := core.ToBool(flagVal(cmd, "follow"))
		return engine.InstanceLog(core.CurrentInstance, args, &logOf, follow)
	},
}

var logDumpCmd = &cobra.Command{
	Use:         "log-dump",
	Annotations: traits(readOnly, belowMinimum),
	Short:       "Dump all logs of an instance into a timestamped archive file",
	Long: "Dump all logs of an instance into a timestamped archive file (logs-<instance>-<time>.tar.gz) in the current folder: " +
		"the containers' output, the ELN's own log files, and " + core.NameCLI + "'s log " + core.LogDisplayName + " with its rotated files. " +
		core.LogDisplayName + " covers every instance of this work folder, not only the dumped one, so the archive is readable only by you: " +
		"check it before you share it.",
	Args: cobra.NoArgs,
	RunE: func(_ *cobra.Command, _ []string) error {
		// The instance to dump has a logical default: the globally selected
		// instance (-i/--selected-instance) — no positional argument needed.
		instance := core.CurrentInstance
		if err := core.InstanceValidate(instance); err != nil {
			return toError("no such instance %q: %w", instance, err)
		}

		timestamp := time.Now().Format(core.FileStampLayout)
		destFile := toSprintf("logs-%s-%s.tar.gz", instance, timestamp)

		core.ZBoth.Info().Msgf("Dumping logs for instance %s into %s...", instance, destFile)
		if err := engine.DumpInstanceLogs(instance, destFile); err != nil {
			return toError("failed to dump logs: %w", err)
		}
		core.ShowDone("Successfully dumped logs to %s", "dump the logs to %s", destFile)
		return nil
	},
}

func init() {
	logInstanceRootCmd.Flags().String("service", core.PrimaryService, "show the log of a given service")
	logInstanceRootCmd.Flags().Bool("all", false, "show the logs of all services")
	logInstanceRootCmd.Flags().Bool("details", false, toSprintf("--details flag as received by %s logs command", core.Virtualizer))
	logInstanceRootCmd.Flags().Bool("follow", false, toSprintf("--follow flag as received by %s logs command", core.Virtualizer))
	logInstanceRootCmd.Flags().BoolP("timestamps", "t", false, toSprintf("--timestamps flag as received by %s logs command", core.Virtualizer))
	logInstanceRootCmd.Flags().String("since", "", toSprintf("--since flag as received by %s logs command", core.Virtualizer))
	logInstanceRootCmd.Flags().String("until", "", toSprintf("--until flag as received by %s logs command", core.Virtualizer))
	logInstanceRootCmd.Flags().StringP("tail", "n", "all", toSprintf("--tail flag as received by %s logs command", core.Virtualizer))
}
