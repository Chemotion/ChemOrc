package cli

import (
	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/spf13/cobra"
)

var switchInstanceRootCmd = &cobra.Command{
	Use:   "switch <name>",
	Short: "Switch to an instance of " + core.NameProject,
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := requireAnInstance(); err != nil {
			return err
		}
		if len(core.AllInstances()) == 1 {
			return toError("cannot switch: you only have one instance")
		}

		positionalGiven := len(args) > 0 && args[0] != ""
		flagGiven := flagChanged(cmd, "selected-instance")

		if positionalGiven && flagGiven {
			return toError("ambiguous target instance: specify it via -i/--selected-instance or as a positional argument to `switch`, not both")
		}

		var givenName string
		switch {
		case positionalGiven:
			givenName = args[0]
		case flagGiven:
			// core.CurrentInstance was already set in-memory by -i's StringVarP binding.
			givenName = core.CurrentInstance
		default:
			var err error
			if givenName, err = selectInstanceOrError("switch to"); err != nil {
				return err
			}
			engine.InstanceSwitch(givenName)
			return nil
		}
		if err := core.InstanceValidate(givenName); err != nil {
			return err
		}
		engine.InstanceSwitch(givenName)
		return nil
	},
}

func init() {
}
