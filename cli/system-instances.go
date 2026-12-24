package cli

import (
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/spf13/cobra"
)

func instanceList() {
	allInstances := core.AllInstances()
	if core.Conf.GetBool(core.JoinKey(core.StateWord, "debug")) {
		core.ZBoth.Debug().Msgf("Currently existing instances are : %s", strings.Join(allInstances, " "))
	}
	if quietMode() {
		// as for the other listings: the list goes to the log
		core.ZBoth.Info().Msgf("The following instances of %s exist: %s", core.NameProject, strings.Join(allInstances, ", "))
		return
	}
	consolef("The following instances of %s exist:\n", core.NameProject)
	for _, inst := range allInstances {
		consoleln(inst)
	}
}

var listInstanceRootCmd = &cobra.Command{
	Use:         "instances",
	Annotations: traits(readOnly),
	Args:        cobra.NoArgs,
	Short:       "Get a list of all instances of " + core.NameProject,
	RunE: func(_ *cobra.Command, _ []string) error {
		instanceList()
		return nil
	},
}

func init() {
}
