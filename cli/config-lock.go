package cli

import (
	"errors"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/spf13/cobra"
)

// commandPath returns cmd's path below the root command ("instance check status").
func commandPath(cmd *cobra.Command) string {
	return strings.TrimSpace(strings.TrimPrefix(cmd.CommandPath(), cmd.Root().Name()))
}

// lockConfigFor takes chem_orc.lock before a command that may change
// chem_orc.yml, and refuses to run it while another chemOrc process — most
// likely the dashboard — holds the lock; a backup command (backupJob)
// runs anyway, without it. Then it takes the operation lock, waiting up to
// core.OpsLockWait for a dashboard action or another backup to finish, so
// no two operations change an instance at once. A dry run changes nothing,
// so it doesn't lock.
func lockConfigFor(cmd *cobra.Command) error {
	path := commandPath(cmd)
	if core.DryRun() || isReadOnly(cmd) || isSelfLocking(cmd) {
		return nil
	}
	if err := core.AcquireConfigLock(); err != nil {
		if !errors.Is(err, core.ErrConfigLocked) {
			return err
		}
		if !isBackupJob(cmd) {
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
// chem_orc.yml before this one got the locks. --airgap and --accessible keep
// what this run was started with. The selected instance stays too: the user
// saw its name in the menu or gave it. When it is gone, a command from a
// menu ends here rather than act on another one; any other run goes on with
// the selection of the file, as if it had been started now.
func refreshConfig(root *cobra.Command) error {
	passed := map[string]any{}
	for _, name := range []string{"airgap", "accessible"} {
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
