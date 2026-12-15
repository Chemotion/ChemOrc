package cli

import (
	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/spf13/cobra"
)

var cleanupAdvancedRootCmd = &cobra.Command{
	Use:   "cleanup",
	Args:  cobra.NoArgs,
	Short: "Remove stale Docker containers, volumes, networks and images",
	Long: `Remove stale Docker containers, volumes and networks of this installation,
then suggest removing the retired instances (those a restore replaced),
with the space it frees, then offer the Chemotion images no container uses: this installation's
images that nothing references any more (selected), and Chemotion images
this installation didn't use (not selected; a warning before the final yes).
Images are removed only interactively: quiet mode lists none and removes
none, --dry-run lists them without removing.`,
	RunE: func(cmd *cobra.Command, _ []string) error {
		if err := cleanupResources(cmd); err != nil {
			return err
		}
		if err := cleanupRetired(); err != nil {
			return err
		}
		return cleanupImages()
	},
}

// cleanupResources removes the stale containers, volumes and networks.
func cleanupResources(cmd *cobra.Command) error {
	stale, foreign, err := engine.ListCleanupResources()
	if err != nil {
		return toError("failed to list stale resources: %w", err)
	}
	// Stale-looking resources that don't carry this installation's id
	// are another installation's on this host, or older than the
	// label: named, never removed.
	if len(foreign) > 0 {
		core.ZBoth.Info().Msgf("Found %d Docker resource(s) that look stale but are not this installation's (another or no installation id); they are left alone:", len(foreign))
		for _, r := range foreign {
			owner := r.Installation
			if owner == "" {
				owner = "none"
			}
			core.ZBoth.Info().Msgf("  - [%s] Name: %s (Instance: %s, Label: %s, Installation: %s)", r.Type, r.Name, r.Instance, r.LabelKey, owner)
		}
	}
	if len(stale) == 0 {
		core.ZBoth.Info().Msg("No stale Docker resources found.")
		return nil
	}

	core.ZBoth.Info().Msgf("Found %d stale Docker resource(s):", len(stale))
	for _, r := range stale {
		core.ZBoth.Info().Msgf("  - [%s] Name: %s (Instance: %s, Label: %s)", r.Type, r.Name, r.Instance, r.LabelKey)
	}

	// Stale volumes can hold a removed instance's data: quiet mode needs
	// --force to remove them, rather than doing nothing with exit 0.
	remove := core.ToBool(flagVal(cmd, "force"))
	if !remove {
		if remove, err = confirmAction("Do you want to permanently remove these stale resources?", false, "pass --force to remove them without asking"); err != nil {
			return err
		}
	}
	if remove {
		if err := engine.RemoveStaleResources(stale); err != nil {
			return toError("failed to remove some stale resources: %w", err)
		}
		core.ShowDone("Stale resources cleanup completed successfully!", "remove the stale resources")
	} else {
		core.ZBoth.Info().Msg("Cleanup cancelled. Stale resources left untouched.")
	}
	return nil
}

func init() {
	cleanupAdvancedRootCmd.Flags().Bool("force", false, "Remove the stale containers, volumes and networks without asking (required in quiet mode; never images)")
}
