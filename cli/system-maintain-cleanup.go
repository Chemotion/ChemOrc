package cli

import (
	"errors"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/spf13/cobra"
)

var cleanupAdvancedRootCmd = &cobra.Command{
	Use:   "cleanup",
	Args:  cobra.NoArgs,
	Short: "Remove stale Docker containers, volumes, networks and images",
	Long: `Clean up in two steps.

1. Stale Docker resources: one scan lists the stale containers, volumes and
networks of this installation and the Chemotion images no container uses.
The containers, volumes and networks are removed together, after one
question. The images are picked one by one and removed after a question of
their own: this installation's images that nothing references any more are
selected; Chemotion images this installation didn't use are not selected,
with a warning before the final yes. Images are removed only interactively:
quiet mode lists none and removes none, --dry-run lists them without
removing.

2. Retired instances (those a restore replaced): suggest removing them, with
the space it frees; the images only they used are then offered.`,
	RunE: func(cmd *cobra.Command, _ []string) error {
		offered, failed, err := cleanupStale(cmd)
		if err != nil {
			return errors.Join(failed, err)
		}
		removed, err := cleanupRetired()
		if err == nil && removed > 0 && offered != nil {
			err = cleanupFreedImages(offered)
		}
		return errors.Join(failed, err)
	},
}

// cleanupStale is the step "Stale Docker resources": it scans the stale
// containers, volumes and networks and the unused images, lists both, then
// removes each after its own question. A half of the scan that fails is
// shown and returned as failed, and the other half carries on; err ends the
// whole cleanup. offered holds the IDs of the images offered, nil when the
// images were not listed.
func cleanupStale(cmd *cobra.Command) (offered []string, failed, err error) {
	stale, foreign, errResources := engine.ListCleanupResources()
	var images engine.ImageCleanup
	var errImages error
	if quietMode() {
		core.LogDecision("", "image cleanup").Str("choice", "skipped").Str("reason", "quiet mode").
			Msg("Images are never listed or removed in quiet mode")
	} else {
		images, errImages = scanImages()
	}

	if errResources != nil {
		errResources = toError("failed to list stale resources: %w", errResources)
		core.ZBoth.Warn().Err(errResources).Msg("The stale containers, volumes and networks are not offered")
	} else {
		printStaleResources(stale, foreign)
	}
	switch {
	case quietMode():
	case errImages != nil:
		core.ZBoth.Warn().Err(errImages).Msg("The unused images are not offered")
	default:
		printImageCandidates(images.Tracked, images.Untracked)
	}

	pruned := false
	if errResources == nil && len(stale) > 0 {
		if pruned, err = pruneStaleResources(cmd, stale); err != nil {
			return nil, errImages, err
		}
	}
	if quietMode() {
		return nil, errResources, nil
	}

	// A pruned container may have been all that used an image: list again,
	// so that such an image is offered too.
	if pruned {
		before := imageIDs(images)
		if images, errImages = scanImages(); errImages != nil {
			core.ZBoth.Warn().Err(errImages).Msg("The unused images are not offered")
		} else if freed := imagesExcept(images, before); len(freed.Tracked)+len(freed.Untracked) > 0 {
			consoleln("Listed after removing the stale resources:")
			printImageCandidates(freed.Tracked, freed.Untracked)
		}
	}
	if errImages != nil {
		return nil, errors.Join(errResources, errImages), nil
	}
	if _, err := pickAndRemoveImages(images.Tracked, images.Untracked, false, removeImages); err != nil {
		return nil, errResources, err
	}
	// Running the cleanup settles the one-off.
	settleImageOneOff(core.ImageOneOffDone)
	// not nil, even with no image: the images were listed
	return append([]string{}, imageIDs(images)...), errResources, nil
}

// printStaleResources lists what the prune would remove, and apart from it
// what looks stale but is not this installation's.
func printStaleResources(stale, foreign []engine.StaleResource) {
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
		core.ZBoth.Info().Msg("No stale containers, volumes or networks found.")
		return
	}

	core.ZBoth.Info().Msgf("Found %d stale Docker resource(s):", len(stale))
	for _, r := range stale {
		core.ZBoth.Info().Msgf("  - [%s] Name: %s (Instance: %s, Label: %s)", r.Type, r.Name, r.Instance, r.LabelKey)
	}
}

// pruneStaleResources removes the stale containers, volumes and networks
// after asking; it reports whether it did.
func pruneStaleResources(cmd *cobra.Command, stale []engine.StaleResource) (pruned bool, err error) {
	// Stale volumes can hold a removed instance's data: quiet mode needs
	// --force to remove them, rather than doing nothing with exit 0.
	remove := core.ToBool(flagVal(cmd, "force"))
	if !remove {
		if remove, err = confirmAction("Do you want to permanently remove these stale resources?", false, "pass --force to remove them without asking"); err != nil {
			return false, err
		}
	}
	if !remove {
		core.ZBoth.Info().Msg("Cleanup cancelled. Stale resources left untouched.")
		return false, nil
	}
	if removed, err := engine.RemoveStaleResources(stale); err != nil {
		return removed > 0, toError("failed to remove some stale resources: %w", err)
	}
	core.ShowDone("Stale resources cleanup completed successfully!", "remove the stale resources")
	return true, nil
}

func init() {
	cleanupAdvancedRootCmd.Flags().Bool("force", false, "Remove the stale containers, volumes and networks without asking (required in quiet mode; never images)")
}
