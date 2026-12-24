package cli

import (
	"github.com/Chemotion/chemOrc/core"
	"github.com/spf13/cobra"
)

// namedInstance is the instance cmd is to act on as it was said, unchecked:
// the one --name (-n) gives, unless that flag names an instance yet to be
// made (namesNewInstance), else the selected one (-i, the stored choice, or
// the only instance, which the `instance` pre-run selects); "" for none.
func namedInstance(cmd *cobra.Command) string {
	if namesExisting(cmd) {
		return flagVal(cmd, "name")
	}
	return core.CurrentInstance
}

// namesExisting reports whether --name was given to cmd and names an
// existing instance.
func namesExisting(cmd *cobra.Command) bool {
	return !hasTrait(cmd, namesNewInstance) && flagChanged(cmd, "name")
}

// targetInstance is namedInstance for a command that needs an instance it
// can work on: there is one, it is not still being created and, when --name
// gave it, it exists.
func targetInstance(cmd *cobra.Command) (string, error) {
	name := namedInstance(cmd)
	if namesExisting(cmd) {
		all := core.AllInstances()
		if core.ElementInSlice(name, &all) == -1 {
			return "", toError("instance %s does not exist", name)
		}
	} else if name == "" {
		return "", toError("no instance specified")
	}
	if core.InstanceCreating(name) {
		return "", toError("the instance %s is still being created", name)
	}
	return name, nil
}
