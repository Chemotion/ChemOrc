package cli

import (
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/spf13/cobra"
)

// belowMinimumAllowed are the commands, among those that act on one existing
// instance (elnGuarded), that still run on an instance whose ELN is below
// core.MinimumELNVersion: what gets it to ELN 4 safely (upgrade, a backup
// first, its logs if the upgrade fails) and stopping it. Removing and
// listing instances aren't guarded at all. chemOrc installs and manages
// ELN 4 and newer only: anything below must be upgraded to be compatible.
var belowMinimumAllowed = map[string]bool{
	"instance":                 true, // the menus offer only what is allowed
	"instance check":           true,
	"instance check logs":      true,
	"instance check backups":   true,
	"instance check log-dump":  true,
	"instance backup":          true,
	"instance backup snapshot": true,
	"instance backup archive":  true,
	"instance backup list":     true,
	"instance backup prune":    true,
	"instance upgrade":         true,
	"instance maintain":        true,
	"instance maintain remove": true, // removing an instance was never guarded
	"off":                      true,
}

// elnGuarded reports whether the command at path (below the root, as
// commandPath gives it) acts on one existing instance, and so is refused on
// an instance below core.MinimumELNVersion unless belowMinimumAllowed. New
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

// refuseBelowMinimumELN refuses the command at path on givenName when its
// ELN is below core.MinimumELNVersion and the command isn't one of the few
// still allowed; nil otherwise (see core.RefuseBelowMinimumELN).
func refuseBelowMinimumELN(path, givenName string) error {
	if givenName == "" || !elnGuarded(path) || belowMinimumAllowed[path] {
		return nil
	}
	return core.RefuseBelowMinimumELN(givenName)
}

// elnGuardFor is the guard for cmd: the instance it acts on is the selected
// one, or the one named by the --name flag (-n) of the commands that take
// it; a local duplicate's --name is the new instance, which doesn't exist yet.
func elnGuardFor(cmd *cobra.Command) error {
	path := commandPath(cmd)
	givenName := core.CurrentInstance
	if path != "instance new duplicate local" && flagChanged(cmd, "name") {
		givenName = flagVal(cmd, "name")
	}
	return refuseBelowMinimumELN(path, givenName)
}

// warnBelowMinimumELN names the instances that must be upgraded before
// chemOrc manages them again.
func warnBelowMinimumELN() {
	if old := core.InstancesBelowMinimumELN(); len(old) > 0 {
		core.ZBoth.Warn().Msgf("These instances run an ELN older than %s, which %s no longer manages: %s. Upgrade each one (`%s instance upgrade -i <name>`); until then they can only be upgraded, turned off, backed up or removed.", core.MinimumELNVersion, core.NameCLI, strings.Join(old, ", "), core.CommandForCLI)
	}
}
