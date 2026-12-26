package cli

import (
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/patch"
	"github.com/spf13/cobra"
)

// statusInstanceRootCmd is `instance check status`: the status of the
// instance, whether it answers a ping (when it is up), and its statistics.
// It replaces `stat` and `ping`.
var statusInstanceRootCmd = &cobra.Command{
	Use:         "status",
	Annotations: traits(readOnly),
	Args:        cobra.NoArgs,
	Short:       "Get the status, the ping result and the statistics of " + core.NameProject,
	RunE: func(cmd *cobra.Command, _ []string) error {
		if core.ToBool(flagVal(cmd, "all")) {
			allIns := core.AllInstances()
			if len(allIns) > 1 {
				for _, instance := range allIns {
					core.ZBoth.Info().Msgf("The status of %s is: %s.", instance, core.InstanceStatus(instance))
					reportHealth(instance)
					reportOptionalServices(instance)
					reportBackupFreshness(instance)
					reportPatchFeed(instance)
				}
				return nil
			}
			core.ZBoth.Info().Msgf("You have only one instance of %s. Ignoring the `--all` flag.", core.NameProject)
		}
		status := engine.InstanceStatusReport(core.CurrentInstance)
		if state, err := compose.ReadPrivileges(core.CurrentInstance); err == nil {
			core.ZBoth.Info().Msgf("Privileges: %s.", describePrivileges(state))
			for _, w := range state.Warnings {
				core.ZBoth.Warn().Msgf("Privileges: %s", w)
			}
		} else {
			core.ZBoth.Warn().Msgf("Privileges: unreadable (%s).", err)
		}
		reportHealth(core.CurrentInstance)
		reportOptionalServices(core.CurrentInstance)
		reportBackupFreshness(core.CurrentInstance)
		reportGitHubReach()
		reportPatchFeed(core.CurrentInstance)
		if status == core.StatusUp {
			if response := engine.InstancePing(core.CurrentInstance); response == "200 OK" {
				core.ZBoth.Info().Msgf("Ping: success, received: %s.", response)
			} else {
				core.ZBoth.Warn().Msgf("Ping: failed with response: %s.", response)
			}
		} else {
			core.ZBoth.Info().Msg("Ping: skipped, the instance is not up.")
		}
		return engine.InstanceStat(core.CurrentInstance)
	},
}

// reportHealth says whether every service of givenName runs and what its
// background jobs do, how many users it has, and warns of each problem found.
func reportHealth(givenName string) {
	if core.DryRun() {
		return
	}
	health, err := engine.ReadInstanceHealth(givenName)
	if err != nil {
		core.ZBoth.Warn().Msgf("Services: unreadable (%s).", err)
		return
	}
	if health.Up {
		core.ZBoth.Info().Msgf("Containers: %d of %d running.", health.Running, health.Services)
	}
	if health.Jobs != nil {
		core.ZBoth.Info().Msgf("Background jobs: %s.", health.Jobs.Summary())
	}
	if health.Users != nil {
		core.ZBoth.Info().Msgf("Users: %s.", health.Users.Summary())
	}
	for _, p := range health.Problems {
		core.ZBoth.Warn().Msgf("%s.", p.Text)
	}
}

// reportOptionalServices says how many of the optional services are on.
func reportOptionalServices(givenName string) {
	services, err := engine.ServiceSources(givenName)
	if err != nil {
		core.ZBoth.Warn().Msgf("Optional services: unreadable (%s).", err)
		return
	}
	core.ZBoth.Info().Msgf("Optional services: %s.", engine.ServiceSourcesText(services))
}

// reportBackupFreshness says how old the newest full snapshot and archive
// of givenName are, against which limit, and marks the line OVERDUE when
// either is; the warning itself is the run's one line (announceStaleBackups).
func reportBackupFreshness(givenName string) {
	f := backup.BackupFreshness(givenName, time.Now())
	age := func(at *time.Time, words string) string {
		if at == nil {
			return "none"
		}
		return toSprintf("%s old (%s)", words, at.Format("2006-01-02 15:04"))
	}
	limit := "overdue after " + f.Limit
	if !f.Scheduled {
		limit += ", no schedule"
	}
	if f.Retired {
		limit = "retired: no schedule"
	}
	line := toSprintf("Backups: newest full snapshot %s; newest archive %s; %s.", age(f.Snapshot, f.SnapshotAge), age(f.Archive, f.ArchiveAge), limit)
	if f.Stale {
		// the run's own overdue line (announceStaleBackups) already named it:
		// this one says it in the status, not as a second warning
		core.ZBoth.Info().Bool("overdue", true).Msg(line + " OVERDUE.")
		return
	}
	core.ZBoth.Info().Msg(line)
}

// reportPatchFeed says what the last check of the ELN patch feed offered
// the instance, every severity with its patches, and its local patches.
func reportPatchFeed(givenName string) {
	offers, local, checked, ok := patch.InstanceOffers(givenName)
	if !ok && patch.FeedNotPublished() {
		core.ZBoth.Info().Msg("Patches: no patches published yet.")
		return
	}
	if !ok {
		core.ZBoth.Info().Msgf("Patches: the feed was not checked for %s yet (`%s instance settings patch available`).", givenName, core.CommandForCLI)
		return
	}
	line := "Patches: none offered by the feed"
	if len(offers) > 0 {
		var parts []string
		for _, o := range offers {
			what := toSprintf("%s v%d %s", o.ID, o.Version, o.ChainSeverity)
			if o.Applied > 0 {
				what += toSprintf(" (v%d applied)", o.Applied)
			}
			parts = append(parts, what)
		}
		line = toSprintf("Patches: %d offered by the feed: %s", len(offers), strings.Join(parts, ", "))
	}
	if local > 0 {
		line += toSprintf("; %d local patch(es), check compatibility yourself", local)
	}
	core.ZBoth.Info().Int("offered", len(offers)).Msg(toSprintf("%s (checked %s).", line, checked.Local().Format("2006-01-02 15:04")))
}

func init() {
	statusInstanceRootCmd.Flags().Bool("all", false, "Get status of all instances")
}

// reportGitHubReach gives the one line that chemOrc has not reached GitHub
// for over a week; nothing when it has, when the installation is air-gapped
// or the daily check is off, and nothing in a quiet run (the log has it).
func reportGitHubReach() {
	if notice := core.GitHubUnreachableNotice(time.Now()); notice != "" && !core.QuietRun() {
		core.ZBoth.Warn().Str("check", "github reachable").Msg(notice)
	}
}
