package cli

import (
	"errors"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/spf13/cobra"
)

// readOnlyCommands never write chem_orc.yml, so they run while the dashboard
// does. Everything else is treated as a command that may change the
// configuration and takes chem_orc.lock first (see lockConfigFor) — the
// safe default for commands added later. Bare menus are read-only: the
// command a menu dispatches is checked on its own. Paths are relative to the
// root command; "" is the root menu itself. TestReadOnlyCommandsExist keeps
// the list in step with the command tree.
var readOnlyCommands = map[string]bool{
	"":                     true,
	"gui connect":          true, // client side; talks to a remote dashboard
	"instance":             true,
	"instance backup":      true,
	"instance backup list": true,
	// the key and the settings are only read; a menu's choice is checked on its own
	"instance backup encryption":            true,
	"instance backup encryption status":     true,
	"instance backup encryption key":        true,
	"instance backup encryption key export": true,
	"instance check":                        true,
	"instance check log-dump":               true,
	"instance check logs":                   true,
	// the result of the check is kept next to the backups
	"instance check backups":                   true,
	"instance check status":                    true,
	"instance new duplicate":                   true,
	"instance maintain files":                  true,
	"instance maintain files out":              true,
	"instance maintain":                        true,
	"instance new":                             true,
	"instance maintain console":                true,
	"instance maintain console psql":           true,
	"instance maintain console rails":          true,
	"instance maintain console shell":          true,
	"instance settings":                        true,
	"instance settings backups":                true,
	"instance settings backups archives":       true,
	"instance settings backups archives show":  true,
	"instance settings backups archives test":  true,
	"instance settings backups snapshots":      true,
	"instance settings backups snapshots show": true,
	"instance settings backups snapshots test": true,
	"instance settings config":                 true,
	"instance settings config list":            true,
	"instance settings config view":            true,
	"instance settings config test-mail":       true, // sends one e-mail; nothing is changed
	"instance settings networks":               true, // menus: the choice is checked on its own
	"instance settings privileges":             true,
	"instance settings patch":                  true,
	"instance settings patch list":             true,
	// writes only the record of local patches, through WriteConfig's own
	// lock when free, and its own files in the work folder
	"instance settings patch available": true,
	"instance settings services":        true,
	"instance settings services list":   true,
	"instance users":                    true, // users live in the ELN's database
	"instance users describe":           true,
	"instance users list":               true,
	"system":                            true,
	"system check":                      true,
	"system check info":                 true,
	"system check addresses":            true,
	"system check log":                  true,
	"system completion":                 true, // the user's shell files only
	"system completion enable":          true,
	"system completion disable":         true,
	"system instances":                  true,
	"system history":                    true,
	"system history list":               true,
	"system history show":               true,
	"system history diff":               true,
	"system telemetry":                  true,
	"system telemetry status":           true,
	"system telemetry preview":          true,
	"system maintain":                   true,
	// the daily check writes only through WriteConfig's own lock, when free,
	// so it runs beside the dashboard (engine.CheckInstallation)
	"system maintain check-installation":       true,
	"system maintain files":                    true,
	"system maintain files list":               true,
	"system maintain files view":               true,
	"system maintain parcel":                   true,
	"system maintain support-bundle":           true,
	"system maintain credentials":              true,
	"system maintain credentials status":       true,
	"system plugins":                           true,
	"system plugins dozzle":                    true,
	"system plugins dozzle status":             true,
	"system plugins goaccess":                  true,
	"system plugins goaccess status":           true,
	"system plugins glances":                   true,
	"system plugins glances status":            true,
	"system plugins proxy":                     true,
	"system plugins proxy status":              true,
	"system plugins sign-in shibboleth":        true,
	"system plugins sign-in shibboleth status": true,
	"system plugins sign-in shibboleth check":  true,
	"system plugins sign-in":                   true,
	"system plugins sign-in oidc":              true,
	"system plugins sign-in oidc show":         true,
	"system plugins sign-in oidc test":         true,
}

// selfLockingCommands take chem_orc.lock themselves for as long as they run.
var selfLockingCommands = map[string]bool{
	"gui":          true,
	"gui headless": true,
}

// backupCommands are what scheduled backups run (engine/backup/schedule.go).
// They don't change chem_orc.yml, so while the dashboard holds chem_orc.lock
// they still run: they wait for the operation lock instead (see
// lockConfigFor). Anything in them that would write the configuration fails
// then with core.ErrConfigLocked rather than undo the dashboard's changes; the
// credentials file, where a first archive saves its password, has a lock of
// its own.
var backupCommands = map[string]bool{
	"instance backup snapshot": true,
	"instance backup archive":  true,
	"instance backup prune":    true,
}

// commandPath returns cmd's path below the root command ("instance check status").
func commandPath(cmd *cobra.Command) string {
	return strings.TrimSpace(strings.TrimPrefix(cmd.CommandPath(), cmd.Root().Name()))
}

// lockConfigFor takes chem_orc.lock before a command that may change
// chem_orc.yml, and refuses to run it while another chemOrc process — most
// likely the dashboard — holds the lock; a backup command (backupCommands)
// runs anyway, without it. Then it takes the operation lock, waiting up to
// core.OpsLockWait for a dashboard action or another backup to finish, so
// no two operations change an instance at once. A dry run changes nothing,
// so it doesn't lock.
func lockConfigFor(cmd *cobra.Command) error {
	path := commandPath(cmd)
	if core.DryRun() || readOnlyCommands[path] || selfLockingCommands[path] {
		return nil
	}
	if err := core.AcquireConfigLock(); err != nil {
		if !errors.Is(err, core.ErrConfigLocked) {
			return err
		}
		if !backupCommands[path] {
			return toError("`%s %s` changes the configuration, but the chemOrc dashboard (or another command that changes it) is running in this folder. Use the dashboard, or stop it first, then try again", core.NameCLI, path)
		}
		core.ZBoth.Info().Msgf("The chemOrc dashboard (or another command) is running in this folder; `%s` runs alongside it and leaves chem_orc.yml alone.", path)
	}
	if err := core.AcquireOpsLock(core.OpsLockWait); err != nil {
		if errors.Is(err, core.ErrOpsLocked) {
			return toError("`%s %s` gave up: %w. Try again when it has finished", core.NameCLI, path, err)
		}
		return err
	}
	return refreshConfig(cmd.Root())
}

// refreshConfig takes over what another chemOrc process wrote to
// chem_orc.yml before this one got the locks. --airgap, --accessible and --accept-rootful-docker keep
// what this run was started with. The selected instance stays too: the user
// saw its name in the menu or gave it. When it is gone, a command from a
// menu ends here rather than act on another one; any other run goes on with
// the selection of the file, as if it had been started now.
func refreshConfig(root *cobra.Command) error {
	passed := map[string]any{}
	for _, name := range []string{"airgap", "accessible", "accept-rootful-docker"} {
		if flag := root.Flag(name); flag != nil && flag.Changed {
			key := core.JoinKey(core.StateWord, name)
			passed[key] = core.Conf.GetBool(key)
		}
	}
	changed, err := core.RefreshConfig()
	if !changed || err != nil {
		return err
	}
	for key, value := range passed {
		core.Conf.Set(key, value)
	}
	selected := core.CurrentInstance
	if selected == "" || core.InstanceValidate(selected) == nil {
		return nil
	}
	if flag := root.Flag("selected-instance"); flag != nil && flag.Changed {
		return core.InstanceValidate(selected)
	}
	stored := core.Conf.GetString(core.JoinKey(core.StateWord, core.SelectorWord))
	if core.InstanceValidate(stored) != nil {
		stored = ""
	}
	core.SetCurrentInstance(stored)
	if menuDepth > 0 {
		return toError("%s is no longer an instance: another %s process changed the configuration. Nothing was done; choose again", selected, core.NameCLI)
	}
	return nil
}
