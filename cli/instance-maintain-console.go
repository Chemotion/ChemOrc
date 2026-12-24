package cli

import (
	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/spf13/cobra"
)

var consoleInstanceRootCmd = &cobra.Command{
	Use:         "console",
	Annotations: traits(readOnly),
	Args:        cobra.NoArgs,
	Short:       "Allow users to interact with an instance's command line interface",
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runMenu(cmd, labeledSubItems(cmd,
			[2]string{"shell", "shell - a command line in the ELN container"},
			[2]string{"rails", "rails - the Ruby on Rails console"},
			[2]string{"psql", "psql - the PostgreSQL console"},
		), "Choose a console:")
	},
}

// newConsoleCmd builds the subcommand for one console type (a member of
// core.ConsoleTypes); the old spellings stay as its aliases.
func newConsoleCmd(use, consoleType, short string, aliases ...string) *cobra.Command {
	return &cobra.Command{
		Use:         use,
		Annotations: traits(readOnly),
		Aliases:     aliases,
		Args:        cobra.NoArgs,
		Short:       short,
		RunE: func(_ *cobra.Command, _ []string) error {
			engine.DropIntoConsole(core.CurrentInstance, consoleType)
			return nil
		},
	}
}

func init() {
	consoleInstanceRootCmd.AddCommand(
		newConsoleCmd("shell", "shell", "Open a shell in the instance's ELN container", "bash", "sh"),
		newConsoleCmd("rails", "railsc", "Open the Ruby on Rails console of the instance", "railsc", "ruby"),
		newConsoleCmd("psql", "psql", "Open the PostgreSQL console of the instance", "postgres", "postgresql"),
	)
}
