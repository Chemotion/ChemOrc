package cli

import (
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/spf13/cobra"
)

// print system info depending on the debug tag
func systemInfo() {
	info := engine.GetSystemInfo()
	if !quietMode() {
		if core.Conf.GetBool(core.JoinKey(core.StateWord, "debug")) {
			core.ZBoth.Info().Msg("Also writing all information in the log file.")
			core.ZLog.Debug().Msg(info)
		}
		consoleln("This is what we know about the host machine:")
		consoleln(info)
	} else if core.DryRun() {
		// quiet prints nothing and a dry run writes no file: the log has it
		core.ZLog.Info().Msgf("[DRY-RUN] would write a .system.info file with:\n%s", info)
	} else {
		sysFilename := toSprintf("%s.system.info", time.Now().Format(core.FileStampLayout))
		if err := core.WriteFileDefault(core.JoinPath(core.WorkDir, sysFilename), []byte(info+"\n")); err == nil {
			core.ZBoth.Info().Msgf("Written %s containing system information.", sysFilename)
		} else {
			core.ZBoth.Warn().Err(err).Msgf("Failed to write system.info. Writing all information in the log file instead.")
			core.ZLog.Info().Msg(info)
		}
	}
}

var infoAdvancedRootCmd = &cobra.Command{
	Use:         "info",
	Annotations: traits(readOnly),
	Args:        cobra.NoArgs,
	Short:       "get information about the system",
	RunE: func(cmd *cobra.Command, _ []string) error {
		watch, _ := cmd.Flags().GetBool("watch")
		if watch {
			if quietMode() {
				return toError("--watch shows the information on the screen, and quiet mode prints nothing; leave out --quiet or --watch")
			}
			for {
				console("\033[H\033[2J")
				consoleln("System Info (Watching in real-time - Press Ctrl+C to exit):")
				consoleln(engine.GetSystemInfo())
				time.Sleep(2 * time.Second)
			}
		}
		systemInfo()
		return nil
	},
}

func init() {
	infoAdvancedRootCmd.Flags().BoolP("watch", "w", false, "Watch system info in real-time")
}
