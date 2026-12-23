package cli

import (
	"github.com/Chemotion/chemOrc/core"
	"os"
)

// startTextMenuFlag is the root flag that stores the text menu as the start.
const startTextMenuFlag = "cli"

func initFlags() {
	core.ZBoth.Debug().Msg("Start: initialize flags")
	rootCmd.PersistentFlags().StringVarP(&core.CurrentInstance, "selected-instance", "i", "", toSprintf("select an existing instance of %s when starting %s", core.NameProject, core.NameCLI))
	rootCmd.PersistentFlags().BoolP("quiet", "q", false, toSprintf("use %s in scripted mode i.e. without an interactive prompt", core.NameCLI))
	rootCmd.PersistentFlags().BoolP("debug", "d", false, "enable logging of debug messages")
	rootCmd.PersistentFlags().Bool("dry-run", false, "show what commands would be executed without running them")
	rootCmd.PersistentFlags().Bool("airgap", false, "mark this installation as air-gapped (sticky - persists to chem_orc.yml once passed, even on the very first run): chemOrc will refuse to contact the outside world on every future invocation, with or without this flag")
	rootCmd.PersistentFlags().Bool("accept-rootful-docker", false, "accept the risk of a Docker engine that runs as root (sticky - persists to chem_orc.yml once passed; --accept-rootful-docker=false takes it back): on Linux, root in a container is then root on the machine, and "+core.NameCLI+" refuses to act unless you accept that. Docker's rootless mode, and Docker Desktop, need no acceptance: "+core.RootlessGuideURL)
	rootCmd.PersistentFlags().Bool("accessible", false, "accessible mode (sticky - persists to chem_orc.yml once passed; --accessible=false turns it off): a marker before each menu item for what it does, a colour-blind-safe palette, and plain prompts for screen readers. It turns on by itself, for that run only, on a terminal without colour (NO_COLOR, TERM=dumb)")
	rootCmd.PersistentFlags().Bool(startTextMenuFlag, false, "start with the text menu, not the dashboard (without a command, "+core.NameCLI+" opens the dashboard where a display exists, else the text menu; this flag stores the text menu, `"+core.NameCLI+" gui` the dashboard)")
	core.ZBoth.Debug().Msg("End: initialize flags")
}

// bind the command line flags to the configuration
//
// selected-instance is deliberately NOT bound here (unlike debug/quiet/dry-run
// below): Viper's WriteConfig() always serializes via AllSettings(), which
// unconditionally merges in every bound pflag's live value (confirmed against
// the pinned viper version's source and empirically reproduced) — binding
// selected-instance would mean any of the ~12 unrelated WriteConfig() call
// sites elsewhere in the codebase silently persists -i's transient value into
// chem_orc.yml. core.CurrentInstance is already correctly populated in-memory
// via initFlags()'s StringVarP; nothing else reads the config key at runtime
// except InitConf's own guarded load (only fires when CurrentInstance == "",
// i.e. -i was NOT passed) and the two intentional persist points
// (engine.InstanceSwitch, WriteConfig's firstRun branch).
func bindFlags() {
	if core.CompletionRun() {
		return // the flags of the line being typed are not this run's
	}
	core.ZBoth.Debug().Msg("Start: bind flags")
	for _, flag := range []string{"debug", "quiet", "dry-run"} {
		if err := core.Conf.BindPFlag(core.JoinKey(core.StateWord, flag), rootCmd.Flag(flag)); err != nil {
			// fail closed: a broken binding must not silently enable a mode
			core.ZBoth.Warn().Err(err).Msgf("Failed to bind flag: %s. Will ignore command line input.", flag)
			if !core.ExistingFile(core.Conf.ConfigFileUsed()) {
				core.Conf.Set(core.JoinKey(core.StateWord, flag), false)
			}
		}
	}
	// airgap is intentionally NOT bound above (see core.PersistAirgap's doc
	// comment for why) - persist it explicitly, once, only when the flag was
	// actually passed on this invocation. Every later invocation reads it
	// straight back from chem_orc.yml via core.Airgapped(), with or without
	// the flag. Pass the flag's parsed value, not a hardcoded true: Changed is
	// set for `--airgap=false` too, so hardcoding inverted that form into
	// switching air-gap mode ON.
	if flag := rootCmd.Flag("airgap"); flag != nil && flag.Changed {
		airgapped, errParse := rootCmd.Flags().GetBool("airgap")
		if errParse != nil {
			core.ZBoth.Warn().Err(errParse).Msg("Failed to read the --airgap flag; leaving the air-gap setting unchanged.")
		} else if !airgapped || core.Airgapped() || confirmAirgap() {
			if err := core.PersistAirgap(airgapped); err != nil {
				core.ZBoth.Warn().Err(err).Msg("Failed to persist --airgap to the configuration file; it will only apply to this invocation.")
			}
		}
	}
	// accept-rootful-docker is stored the same way, with the value given.
	if flag := rootCmd.Flag("accept-rootful-docker"); flag != nil && flag.Changed {
		accepted, errParse := rootCmd.Flags().GetBool("accept-rootful-docker")
		if errParse != nil {
			core.ZBoth.Warn().Err(errParse).Msg("Failed to read the --accept-rootful-docker flag; leaving the setting unchanged.")
		} else if err := core.PersistRootfulDockerAccepted(accepted); err != nil {
			core.ZBoth.Warn().Err(err).Msg("Failed to persist --accept-rootful-docker to the configuration file; it will only apply to this invocation.")
		}
	}
	// accessible is stored the same way, and only when the user passes it: the
	// automatic accessible mode of a terminal without colour (core.AccessibleRun)
	// is for that run only and never reaches the file.
	if flag := rootCmd.Flag("accessible"); flag != nil && flag.Changed {
		accessible, errParse := rootCmd.Flags().GetBool("accessible")
		if errParse != nil {
			core.ZBoth.Warn().Err(errParse).Msg("Failed to read the --accessible flag; leaving the accessible setting unchanged.")
		} else if err := core.PersistAccessible(accessible); err != nil {
			core.ZBoth.Warn().Err(err).Msg("Failed to persist --accessible to the configuration file; it will only apply to this invocation.")
		}
	}
	core.ZBoth.Debug().Msg("End: bind flags")
}

// confirmAirgap runs when --airgap would switch an installation to
// air-gapped for the first time. Air-gapped installations have many
// limitations and need far more care, so it says so and points to the guide;
// interactively it asks for confirmation (declining leaves the installation
// networked), in quiet mode it only warns. Re-passing --airgap on an
// already air-gapped installation doesn't get here.
func confirmAirgap() bool {
	core.ZBoth.Warn().Msgf("Air-gapped installations are tedious: no self-updates, no image pulls, updates only through parcels from an identical %s build, and several features don't work. Use a networked installation unless you truly cannot. Read %s first.", core.NameCLI, core.AirgapGuideURL)
	if quietMode() {
		return true
	}
	ok, err := prompter.Confirm("Mark this installation as air-gapped anyway?", false)
	if err != nil || !ok {
		core.ZBoth.Info().Msg("Not marking the installation as air-gapped.")
		return false
	}
	return true
}

// startupFreeCommands touch only chemOrc's own log or the user's shell files
// and need nothing of the
// normal start: no Docker and Compose check, no configuration (a broken
// chem_orc.yml is what the admin may be looking into), no locks, no history
// hook, no welcome. The log is exactly what has to stay readable when those
// fail. They never set lastCommand, so the deferred cleanups of Execute that
// touch the configuration don't run for them.
var startupFreeCommands = map[string]bool{
	"system check log":          true,
	"system completion":         true,
	"system completion enable":  true,
	"system completion disable": true,
}

// startupArgs are the command line the start-up check looks at; a variable
// so tests can name another.
var startupArgs = func() []string { return os.Args[1:] }

// startupFreeRun reports whether this run is of a startupFreeCommands
// command. InitConf (a cobra initializer) runs before any command hook and
// has no command at hand, so it asks the command line.
func startupFreeRun() bool {
	found, _, err := rootCmd.Find(startupArgs())
	return err == nil && found != nil && startupFreeCommands[commandPath(found)]
}

// initConf is core.InitConf, but not for a start-up-free command: a missing
// or invalid chem_orc.yml must not stop the log from being read.
func initConf() {
	if startupFreeRun() {
		return
	}
	core.InitConf()
}
