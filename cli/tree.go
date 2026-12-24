package cli

import (
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/spf13/cobra"
)

// The command tree. Besides on, off, restart, switch and gui, chemOrc has two
// branches:
//
//	instance ▸  what acts on the chosen instance (-i), and making a new one
//	system ▸    what acts on the whole installation
//
// Each ▸ is a command that shows a menu when run bare and has the real
// commands as subcommands. Flags only supply input in quiet mode; they never
// replace a subcommand. This file builds the groups and wires the commands
// the other files define; the menus offer only what applies to the state of
// the instance.

// instanceCmd is the branch of the chosen instance.
var instanceCmd = &cobra.Command{
	Use: "instance",
	// below the minimum, the menus offer only what is allowed
	Annotations: traits(readOnly, belowMinimum),
	Args:        cobra.NoArgs,
	Short:       "Act on the chosen instance of " + core.NameProject + " (-i): check, back up, change settings, upgrade, maintain; or make a new one, also by duplicating this one",
	// Root's persistent pre-run runs automatically via cobra.EnableTraverseRunHooks.
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		if inInstanceNew(cmd) {
			// makes a new instance: needs none to exist, ignores -i
			return warnIfSelectedInstanceIgnored("instance new")(cmd, args)
		}
		allIns := core.AllInstances()
		numIns := len(allIns)
		if numIns == 1 && core.CurrentInstance != allIns[0] {
			if err := selectOnlyInstance(cmd, allIns[0]); err != nil {
				return err
			}
		}
		if numIns == 0 {
			return toError("no instances found to manage; create one first with `%s instance new fresh`", core.CommandForCLI)
		}
		core.GetInternalName(core.CurrentInstance)
		// again: the selection may have changed just above
		return elnGuardFor(cmd)
	},
	RunE: func(cmd *cobra.Command, _ []string) error {
		items := subItems(cmd, "check", "backup", "settings")
		if instanceIsRunning() {
			items = append(items, subItems(cmd, "users")...)
		}
		items = append(items, subItems(cmd, "upgrade", "maintain", "new")...)
		return runMenu(cmd, items, "Choose what to do with "+core.CurrentInstance+":")
	},
}

// selectOnlyInstance makes the one instance there is the selected one. A
// command that only reads doesn't hold the configuration lock, so for it the
// selection is kept in memory; any other command stores it.
func selectOnlyInstance(cmd *cobra.Command, only string) error {
	core.ZBoth.Info().Msgf("Changing selected instance to %s as it is the only instance.", only)
	if isReadOnly(cmd) {
		core.SetCurrentInstance(only)
		return nil
	}
	return engine.InstanceSwitch(only)
}

// inInstanceNew reports whether cmd is `instance new` or one of its
// subcommands: the part of the instance branch that makes a new instance
// rather than acting on the chosen one. `instance new duplicate` is the
// exception: it copies the chosen instance, so the instance checks apply.
func inInstanceNew(cmd *cobra.Command) bool {
	path := commandPath(cmd)
	if path == "instance new duplicate" || strings.HasPrefix(path, "instance new duplicate ") {
		return false
	}
	return path == "instance new" || strings.HasPrefix(path, "instance new ")
}

// instanceIsRunning reports whether the selected instance is neither exited
// nor merely created (the state in which users, consoles and ping make sense).
func instanceIsRunning() bool {
	status := core.InstanceStatus(core.CurrentInstance)
	return core.ElementInSlice(status, &[]string{core.StatusExited, core.StatusCreated}) == -1
}

// instanceCheckCmd groups what only looks at the instance.
var instanceCheckCmd = &cobra.Command{
	Use:         "check",
	Annotations: traits(readOnly, belowMinimum),
	Args:        cobra.NoArgs,
	Short:       "Look at the instance: its status, its logs, whether its backups read back intact",
	RunE: func(cmd *cobra.Command, _ []string) error {
		items := subItems(cmd, "status")
		if core.InstanceStatus(core.CurrentInstance) != core.StatusCreated {
			items = append(items, subItems(cmd, "logs")...)
		}
		items = append(items, subItems(cmd, "log-dump", "backups")...)
		return runMenu(cmd, items, "Choose a check:")
	},
}

// instanceSettingsCmd groups what changes the instance's configuration.
var instanceSettingsCmd = &cobra.Command{
	Use:         "settings",
	Annotations: traits(readOnly),
	Args:        cobra.NoArgs,
	Short:       "Change the instance's configuration files, services, address, privileges, archive storage and ELN patches",
	RunE: func(cmd *cobra.Command, _ []string) error {
		items := subItems(cmd, "config", "services", "address", "privileges", "networks")
		items = append(items, labeledSubItems(cmd, [2]string{"archives", "archives - keep the archives in a bucket or on another server"})...)
		if core.InstanceStatus(core.CurrentInstance) != core.StatusCreated {
			items = append(items, subItems(cmd, "patch")...)
		}
		return runMenu(cmd, items, "Choose a setting:")
	},
}

// instanceMaintainCmd groups consoles and what removes or wipes the instance.
var instanceMaintainCmd = &cobra.Command{
	Use:         "maintain",
	Annotations: traits(readOnly, belowMinimum),
	Args:        cobra.NoArgs,
	Short:       "Open a console in the instance, copy files in or out, reset the ELN's code (the app volume) or remove it",
	RunE: func(cmd *cobra.Command, _ []string) error {
		var items []menuItem
		status := core.InstanceStatus(core.CurrentInstance)
		if instanceIsRunning() {
			items = append(items, subItems(cmd, "console")...)
		}
		if status == core.StatusExited {
			items = append(items, subItems(cmd, "reset")...)
		}
		if len(core.AllInstances()) > 1 {
			items = append(items, subItems(cmd, "remove")...)
		}
		items = append(items, subItems(cmd, "files")...)
		return runMenu(cmd, items, "Choose a maintenance operation:")
	},
}

// instanceNewCmd groups the ways to get a new instance.
var instanceNewCmd = &cobra.Command{
	Use:         "new",
	Annotations: traits(readOnly),
	Args:        cobra.NoArgs,
	Short:       "Create a new instance: fresh, from a backup or as a duplicate of an existing one (to restore an existing instance, or roll back an upgrade, use `instance backup restore`)",
	RunE: func(cmd *cobra.Command, _ []string) error {
		items := subItems(cmd, "fresh", "from-backup")
		if len(core.AllInstances()) > 0 {
			items = append(items, subItems(cmd, "duplicate")...)
		}
		return runMenu(cmd, items, "Choose how to create the new instance:")
	},
}

// systemCmd is the branch of the whole installation.
var systemCmd = &cobra.Command{
	Use:               "system",
	Annotations:       traits(readOnly),
	Args:              cobra.NoArgs,
	Short:             "Act on the whole " + core.NameCLI + " installation: instances, checks and the log, plug-ins, history, telemetry, completion with Tab, maintenance",
	PersistentPreRunE: warnIfSelectedInstanceIgnored("system"),
	RunE: func(cmd *cobra.Command, _ []string) error {
		var items []menuItem
		if len(core.AllInstances()) > 0 {
			items = append(items, subItems(cmd, "instances")...)
		}
		items = append(items, subItems(cmd, "check", "plugins", "history", "telemetry", "completion", "maintain")...)
		return runMenu(cmd, items, "")
	},
}

// systemCheckCmd groups what only looks at the installation: the system
// and Docker, and chemOrc's own log.
var systemCheckCmd = &cobra.Command{
	Use:         "check",
	Annotations: traits(readOnly),
	Args:        cobra.NoArgs,
	Short:       "Look at the installation: the system and Docker, chemOrc's log",
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runMenu(cmd, subItems(cmd, "info", "addresses", "log"), "")
	},
}

// systemPluginsCmd groups the optional services next to the instances.
var systemPluginsCmd = &cobra.Command{
	Use:         "plugins",
	Annotations: traits(readOnly),
	Args:        cobra.NoArgs,
	Short:       "The reverse proxy, the log viewer, the Network and the System Dashboard, how users sign in, and alerts about failed jobs",
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runMenu(cmd, labeledSubItems(cmd, append(companionMenuPairs(cmd),
			[2]string{"sign-in", "sign-in - how users sign in to the ELN"},
			[2]string{"alerts", "alerts - a message when a scheduled job fails"})...), "Choose a plug-in:")
	},
}

// companionMenuPairs are the entries of the plug-in menu: every companion
// of the registry (core.Companions, in its order) that has a command
// here, labelled with its summary.
func companionMenuPairs(cmd *cobra.Command) [][2]string {
	var pairs [][2]string
	for _, c := range core.Companions {
		for _, sub := range cmd.Commands() {
			if sub.Name() == c.Name {
				pairs = append(pairs, [2]string{c.Name, c.Name + " - " + c.Summary})
				break
			}
		}
	}
	return pairs
}

// systemMaintainCmd groups what looks after the installation itself.
var systemMaintainCmd = &cobra.Command{
	Use:         "maintain",
	Annotations: traits(readOnly),
	Args:        cobra.NoArgs,
	Short:       "Clean up, update " + core.NameCLI + ", move parcels, edit its files or uninstall it",
	RunE: func(cmd *cobra.Command, _ []string) error {
		items := labeledSubItems(cmd,
			[2]string{"cleanup", "cleanup - remove stale resources"},
			[2]string{"update", "update - " + core.NameCLI},
			[2]string{"parcel", "parcel - air-gap install/update transfer (Beta)"},
			[2]string{"files", "files - view and edit the work folder's files"},
			[2]string{"support-bundle", "support-bundle - one archive for whoever helps you, secrets removed"},
			[2]string{"credentials", "credentials - keep a copy of the file that opens the backups"},
		)
		if core.ExistingFile(core.Conf.ConfigFileUsed()) {
			items = append(items, labeledSubItems(cmd, [2]string{"uninstall", "uninstall"})...)
		}
		return runMenu(cmd, items, "Choose a maintenance operation:")
	},
}

func init() {
	// root: on, off, restart (power.go), gui (gui.go) and these
	rootCmd.AddCommand(instanceCmd, systemCmd, switchInstanceRootCmd)

	// instance ▸ check
	instanceCmd.AddCommand(instanceCheckCmd, backupsCmd, instanceSettingsCmd, userInstanceRootCmd, upgradeInstanceRootCmd, instanceMaintainCmd, instanceNewCmd)
	instanceCheckCmd.AddCommand(statusInstanceRootCmd, logInstanceRootCmd, logDumpCmd, backupsVerifyCmd)

	// instance ▸ backup
	backupsCmd.AddCommand(backupsListCmd, snapshotInstanceRootCmd, archiveInstanceRootCmd, backupsScheduleCmd, backupsPruneCmd, restoreActiveCmd, backupEncryptionCmd)

	// instance ▸ settings
	instanceSettingsCmd.AddCommand(configInstanceCmd, servicesInstanceCmd, addressInstanceCmd, privilegesInstanceCmd, patchRootCmd, settingsBackupsCmd)

	// instance ▸ maintain
	instanceMaintainCmd.AddCommand(consoleInstanceRootCmd, resetInstanceRootCmd, removeInstanceRootCmd, maintainFilesCmd)

	// instance ▸ new
	instanceNewCmd.AddCommand(newInstanceRootCmd, restoreInstanceRootCmd, duplicateInstanceRootCmd)

	// system
	systemCmd.AddCommand(listInstanceRootCmd, systemCheckCmd, systemPluginsCmd, historyAdvancedRootCmd, telemetryRootCmd, completionRootCmd, systemMaintainCmd)
	systemCheckCmd.AddCommand(infoAdvancedRootCmd, addressesCheckCmd, systemLogCmd)
	systemPluginsCmd.AddCommand(proxyAdvancedRootCmd, dozzleAdvancedRootCmd, goaccessRootCmd, glancesRootCmd, systemSignInCmd, alertsCmd)
	systemMaintainCmd.AddCommand(cleanupAdvancedRootCmd, updateSelfAdvancedRootCmd, parcelAdvancedRootCmd, workspaceRootCmd, credentialsRootCmd, uninstallAdvancedRootCmd, checkInstallationCmd, supportBundleCmd)
}
