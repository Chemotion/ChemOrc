package cli

import (
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/spf13/cobra"
)

// elnGuarded reports whether the command at path (below the root, as
// commandPath gives it) acts on one existing instance, and so is refused on
// an instance below core.MinimumELNVersion unless it has belowMinimum. New
// `instance` commands are guarded without further ado; `instance new` makes
// a new instance and acts on none.
func elnGuarded(path string) bool {
	switch path {
	case "on", "off", "restart", "instance":
		return true
	case "instance new":
		return false
	}
	if path == "instance new duplicate" || strings.HasPrefix(path, "instance new duplicate ") {
		return true // copies the chosen instance
	}
	return strings.HasPrefix(path, "instance ") && !strings.HasPrefix(path, "instance new ")
}

// refuseBelowMinimumELN refuses the command at path (below root) on
// givenName when its ELN is below core.MinimumELNVersion and the command
// isn't one of the few still allowed; nil otherwise (see
// core.RefuseBelowMinimumELN).
func refuseBelowMinimumELN(root *cobra.Command, path, givenName string) error {
	cmd := commandAt(root, path)
	// setting up a sign-in changes the instance's ELN too
	guarded := elnGuarded(path) || strings.HasPrefix(path, "system plugins sign-in ") && cmd != nil && readsInstance(cmd)
	if givenName == "" || !guarded || runsBelowMinimum(cmd) {
		return nil
	}
	return core.RefuseBelowMinimumELN(givenName)
}

// commandAt is the command at path below root, by name only; nil when there
// is none. Unlike cobra's Find it leaves the commands' flag sets alone.
func commandAt(root *cobra.Command, path string) *cobra.Command {
	cmd := root
	for name := range strings.FieldsSeq(path) {
		i := slices.IndexFunc(cmd.Commands(), func(c *cobra.Command) bool { return c.Name() == name })
		if i < 0 {
			return nil
		}
		cmd = cmd.Commands()[i]
	}
	return cmd
}

// elnGuardFor is the guard for cmd on the instance it is to act on. With
// --all-instances there is no one such instance, and the selected one has no
// say: the schedule it sets runs backups only, which every instance may have.
func elnGuardFor(cmd *cobra.Command) error {
	if allInstances(cmd) {
		return nil
	}
	return refuseBelowMinimumELN(cmd.Root(), commandPath(cmd), namedInstance(cmd))
}

// warnBelowMinimumELN names the instances that must be upgraded before
// chemOrc manages them again.
func warnBelowMinimumELN() {
	if old := core.InstancesBelowMinimumELN(); len(old) > 0 {
		core.ZBoth.Warn().Msgf("These instances run an ELN older than %s, which %s no longer manages: %s. Upgrade each one (`%s instance upgrade -i <name>`); until then they can only be upgraded, turned off, backed up or removed.", core.MinimumELNVersion, core.NameCLI, strings.Join(old, ", "), core.CommandForCLI)
	}
}
