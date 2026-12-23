package cli

import (
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/spf13/cobra"
)

// removeRetired is engine.RemoveInstance; tests replace it.
var removeRetired = engine.RemoveInstance

// cleanupRetired suggests removing the retired instances, with the space
// it frees, all selected: interactively only (quiet mode and --dry-run list
// them and remove none). Their backups are kept, moved aside; the images
// only they used are offered afterwards. removed counts the instances it
// removed.
func cleanupRetired() (removed int, err error) {
	candidates := engine.ListRetiredCandidates()
	if len(candidates) == 0 {
		return 0, nil
	}
	core.ZBoth.Info().Msgf("Found %d retired instance(s), replaced by a restore; removing them frees space:", len(candidates))
	labels := make([]string, len(candidates))
	selected := make([]bool, len(candidates))
	for i, c := range candidates {
		labels[i] = toSprintf("%s (replaced by %s on %s): about %s, its volumes %s%s", c.GivenName, c.ReplacedBy, c.Since,
			core.HumanBytes(uint64(c.Bytes())), strings.Join(c.Volumes, ", "), retiredImagesNote(c))
		selected[i] = true
		core.ZBoth.Info().Msgf("  - %s", labels[i])
	}
	if quietMode() || core.DryRun() {
		core.ZBoth.Info().Msgf("Remove them interactively, or with `%s instance maintain remove -n <name>`.", core.CommandForCLI)
		return 0, nil
	}
	picked, err := prompter.MultiSelect("Remove these retired instances (their backups are kept)?", labels, selected)
	if err != nil {
		return 0, err
	}
	for _, i := range picked {
		c := candidates[i]
		keptIn, err := removeRetired(c.GivenName, true, false)
		if err != nil {
			core.ZBoth.Warn().Err(err).Msgf("Could not remove %s", c.GivenName)
			continue
		}
		removed++
		core.ZBoth.Info().Msgf("Removed %s.", c.GivenName)
		if keptIn != "" {
			core.ZBoth.Info().Msgf("Its backups are kept in %s.", keptIn)
		}
	}
	return removed, nil
}

// retiredImagesNote names the images only a retired instance uses.
func retiredImagesNote(c engine.RetiredCandidate) string {
	if len(c.Images) == 0 {
		return ""
	}
	return "; and images only it uses (offered next): " + strings.Join(c.Images, ", ")
}

// retiredRefusal refuses to start a retired instance unless confirmed, or
// --force-retired in quiet mode.
func retiredRefusal(cmd *cobra.Command, givenName string) error {
	r := core.InstanceRetired(givenName)
	if r == nil || core.ToBool(flagVal(cmd, "force-retired")) {
		return nil
	}
	reason := toSprintf("%s is retired: %s replaced it on %s and has its address and port, so both can't run; turn it on only to look at it, and remove it when it is no longer needed", givenName, r.ReplacedBy, r.Since)
	if quietMode() {
		return toError("%s (pass --force-retired to turn it on anyway)", reason)
	}
	core.ZBoth.Warn().Msg(reason)
	sure, err := prompter.Confirm("Turn it on anyway?", false)
	if err != nil {
		return err
	}
	if !sure {
		return errUserExit
	}
	core.ZLog.Info().Str("decision", "retired instance on").Str("choice", "confirmed").Msgf("Turning the retired %s on, as confirmed.", givenName)
	return nil
}
