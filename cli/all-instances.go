package cli

import (
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/spf13/cobra"
)

// allInstances reports whether the command was told --all-instances.
func allInstances(cmd *cobra.Command) bool {
	return flagChanged(cmd, core.AllInstancesFlag) && core.ToBool(flagVal(cmd, core.AllInstancesFlag))
}

// backupTargets are the instances --all-instances acts on, sorted: every
// instance but retired ones (which keep no schedule and get no new backups).
var backupTargets = func() []string {
	var targets []string
	for _, givenName := range core.AllInstances() {
		if core.IsRetired(givenName) {
			continue
		}
		targets = append(targets, givenName)
	}
	slices.Sort(targets)
	return targets
}

// forEachInstance runs one for every backup target, whatever the others'
// outcome, and says in one summary what was done and what failed; it fails
// when one did. what names the job ("snapshot").
func forEachInstance(what string, one func(givenName string) error) error {
	targets := backupTargets()
	if len(targets) == 0 {
		core.ZBoth.Info().Msgf("No instance to run the %s for.", what)
		return nil
	}
	warnReservedNames(what)
	var done, failed []string
	for _, givenName := range targets {
		core.ZBoth.Info().Msgf("The %s of %s...", what, givenName)
		if err := one(givenName); err != nil {
			core.ZBoth.Warn().Err(err).Msgf("The %s of %s failed", what, givenName)
			failed = append(failed, givenName+" ("+err.Error()+")")
			continue
		}
		done = append(done, givenName)
	}
	summary := core.ZLog.Info().Str("job", what).Str("instance", core.AllInstancesLabel).Strs("done", done).Int("failed", len(failed))
	if len(failed) > 0 {
		summary.Msgf("The %s of %s: %d done, %d failed", what, core.AllInstancesLabel, len(done), len(failed))
		return toError("the %s failed for %d of %d instances: %s", what, len(failed), len(targets), strings.Join(failed, "; "))
	}
	summary.Msgf("The %s of %s: all %d done", what, core.AllInstancesLabel, len(done))
	core.ZBoth.Info().Msgf("The %s of %s is done: %s.", what, core.AllInstancesLabel, strings.Join(done, ", "))
	return nil
}

// warnReservedNames warns, once per run of a job on every instance, about
// the instances with a name chemOrc reserves (a chemCLI takeover may bring
// one): they are backed up like the others, under their names.
func warnReservedNames(what string) {
	names, reasons := core.ReservedInstancesInUse()
	if len(names) == 0 {
		return
	}
	core.LogDecision("", "reserved name").Str("choice", "kept").Str("job", what).Strs("instances", names).
		Msgf("The %s of %s includes instances with reserved names: %s.", what, core.AllInstancesLabel, strings.Join(names, ", "))
	core.ZBoth.Warn().Strs("reserved", names).Msg(core.ReservedNamesWarning(names, reasons))
}

// addAllInstancesUpkeepFlag is addAllInstancesFlag for a schedule or a prune
// of every instance: not shown unless that is offered.
func addAllInstancesUpkeepFlag(cmd *cobra.Command, what string) {
	addAllInstancesFlag(cmd, what)
	cmd.Flags().Lookup(core.AllInstancesFlag).Hidden = !core.AllInstancesUpkeep
}

// addAllInstancesFlag gives a backup command --all-instances.
func addAllInstancesFlag(cmd *cobra.Command, what string) {
	cmd.Flags().Bool(core.AllInstancesFlag, false, what+" every instance (but retired ones), one after the other, with one summary")
}
