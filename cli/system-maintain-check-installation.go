package cli

import (
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/patch"
	"github.com/Chemotion/chemOrc/engine/proxy"
	"github.com/spf13/cobra"
)

// checkInstallationCmd is what the daily job of the installation key runs
// (engine/installation-check-schedule.go). It is hidden and in no menu: it checks
// the key's copies, heals what it can and logs, and logs an error line for
// each critical feed patch an instance lacks and a line for each proxy
// certificate that needs attention; it starts nothing.
var checkInstallationCmd = &cobra.Command{
	Use: "check-installation",
	// the daily check writes only through WriteConfig's own lock, when free,
	// so it runs beside the dashboard (engine.CheckInstallation)
	Annotations: traits(readOnly),
	Args:        cobra.NoArgs,
	Hidden:      true,
	Short:       "Check this installation's identity key and its copies (run by the daily job)",
	RunE: func(_ *cobra.Command, _ []string) error {
		res, err := engine.CheckInstallation(engine.InstallationDaily)
		if err != nil {
			return err
		}
		if res.ID != "" {
			core.ZLog.Debug().Str("installation", res.ID).Msg("Checked the installation key.")
		}
		// critical feed patches the instances lack: one error line each, so
		// the daily job leaves them in the log (the pre-run's update check
		// has just looked at the feed when its day was due)
		for _, c := range patch.CriticalPatches() {
			core.ZLog.Error().Str("instance", c.Instance).Str("patch", c.ID).Msg(c.Message)
		}
		for _, w := range proxy.CertificateWarnings(time.Now()) {
			event := core.ZLog.Warn()
			if w.Expired {
				event = core.ZLog.Error()
			}
			event.Str("check", "certificates").Msg(w.Message)
		}
		return nil
	},
}

// isCheckInstallationCommand reports whether cmd is the daily check, which
// does the check itself.
func isCheckInstallationCommand(cmd *cobra.Command) bool {
	return cmd == checkInstallationCmd
}

// installationAtStart is the installation part of the root pre-run, once
// per top-level invocation: it makes the identity key on a first run, heals
// its copies, and installs the daily check. Not while a chemCLI takeover is
// pending (chem_orc.yml must not exist before it); never fails the command.
func installationAtStart(cmd *cobra.Command) {
	if core.PendingMigration != "" || isCheckInstallationCommand(cmd) {
		return
	}
	if _, err := engine.CheckInstallation(engine.InstallationAtStart); err != nil {
		core.ZBoth.Warn().Err(err).Msg("Could not check this installation's identity key; it is tried again at the next run.")
		return
	}
	engine.EnsureInstallationSchedule()
}
