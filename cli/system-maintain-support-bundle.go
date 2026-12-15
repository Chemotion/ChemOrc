package cli

import (
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/spf13/cobra"
)

// supportBundleCmd writes one archive of the whole installation for whoever
// helps with a problem (engine.SupportBundle), secrets removed.
var supportBundleCmd = &cobra.Command{
	Use:   "support-bundle",
	Args:  cobra.NoArgs,
	Short: "Put what is needed to diagnose a problem into one archive, secrets removed",
	Long: "Put what is needed to diagnose a problem into one archive (" + core.SupportBundlePrefix + "-<time>.tar.gz in the current folder, or --output): " +
		core.NameCLI + "'s log " + core.LogFilename + " with its rotated files, " + core.DefaultConfigFilepath + ", each instance's compose files and " +
		"what Docker Compose makes of them, the last lines of each container's log, Docker's version and information, " +
		"this installation's containers, networks and volumes, the free disk space and the reverse proxy's configuration. " +
		"Passwords, tokens and keys are replaced by " + core.Redacted + "; the ELN's own log files, which can hold your users' data, are left out " +
		"unless --with-pii adds them (the last lines of each). " +
		"The archive is readable only by you: look through it before you share it.",
	RunE: func(cmd *cobra.Command, _ []string) error {
		dest, _ := cmd.Flags().GetString("output")
		withPII, _ := cmd.Flags().GetBool("with-pii")
		if dest == "" {
			infix := ""
			if withPII {
				infix = core.SupportBundlePIIInfix
			}
			dest = toSprintf("%s%s-%s.tar.gz", core.SupportBundlePrefix, infix, time.Now().Format(core.FileStampLayout))
		}
		core.ZBoth.Info().Msgf("Writing the support bundle %s...", dest)
		if err := engine.SupportBundle(dest, withPII); err != nil {
			return err
		}
		if !core.DryRun() {
			core.ZBoth.Info().Msgf("Wrote %s: secrets removed, readable only by you. Look through it before you share it; its README.txt lists what it holds.", dest)
			if withPII {
				core.ZBoth.Warn().Msgf("%s holds the ELN's own log files, which hold your users' personal data (names, e-mail and IP addresses, what they did). Share it only as your data-protection rules allow, and delete it when it is no longer needed.", dest)
			}
		}
		return nil
	},
}

func init() {
	supportBundleCmd.Flags().Bool("with-pii", false, toSprintf("also include the last %d lines of each of the ELN's own log files, which hold your users' personal data (secrets are still removed)", core.SupportBundleELNLogTail))
	supportBundleCmd.Flags().String("output", "", "the archive to write (default: "+core.SupportBundlePrefix+"-<time>.tar.gz in the current folder); never overwritten")
}
