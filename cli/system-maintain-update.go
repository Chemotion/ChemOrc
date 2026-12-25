package cli

import (
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/spf13/cobra"
)

var updateSelfAdvancedRootCmd = &cobra.Command{
	Use:   "update",
	Args:  cobra.NoArgs,
	Short: "Update " + core.NameCLI + " itself",
	RunE: func(cmd *cobra.Command, _ []string) error {
		if core.ToBool(flagVal(cmd, "force")) {
			core.ZBoth.Info().Err(toError("deprecated flag")).Msgf("This flag is now deprecated. The same functionality can be achieved using: %s system maintain update --quiet", core.CommandForCLI)
		}
		if core.ToBool(flagVal(cmd, "disable-autocheck")) {
			if core.ExistingFile(core.Conf.ConfigFileUsed()) {
				core.Conf.Set(core.JoinKey(core.StateWord, "version_checked_on"), time.Now().Add(time.Duration(876576)*time.Hour))
				if err := core.WriteConfig(false); err != nil {
					return toError("could not store the setting: %w", err)
				}
				core.ShowDone("%s no longer looks for a newer version by itself; `%s system maintain update` still does.", "stop looking for a newer version", core.NameCLI, core.CommandForCLI)
			} else if core.CurrentInstance == "" {
				core.ZBoth.Info().Err(toError("no config file")).Msgf("This flag stores the settings in config file which is created only on installation. Please re-run the command after installation.")
			} else {
				return toError("could not find config file %s", core.Conf.ConfigFileUsed())
			}
			return nil
		}
		// Refuse early and cleanly on an air-gapped installation. Without this
		// the command falls all the way through to engine.SelfUpdate's download
		// and dies there on a logFatal - and in quiet mode it gets there
		// without ever asking, since engine.GetLatestVersion() reports the
		// current version when air-gapped, which makes the confirmation
		// "already up to date. Overwrite existing executable?" whose default is
		// yes. Placed after the --disable-autocheck branch above on purpose:
		// that one only writes local configuration and must keep working
		// offline.
		if core.Airgapped() {
			return toError("this installation is marked air-gapped (%s.airgap); refusing to check for or download a %s update - update the executable by hand from a machine that has network access", core.StateWord, core.NameCLI)
		}
		latestVersion, errLatest := engine.CheckLatestVersion()
		if errLatest != nil {
			return toError("could not find out which %s release is the latest, so nothing was changed: %w. Check the network, or update by hand from %s/releases", core.NameCLI, errLatest, core.RepositoryGH)
		}
		if engine.OlderThanThis(latestVersion) {
			core.ZBoth.Info().Str("decision", "self-update").Str("choice", "none").Str("latest", latestVersion).Str("running", core.VersionCLI).
				Msgf("This %s (%s) is newer than the latest release (%s): there is nothing to update.", core.NameCLI, core.VersionCLI, latestVersion)
			return nil
		}
		question := toSprintf("Update %s from version %s to version %s", core.NameCLI, core.VersionCLI, latestVersion)
		upToDate := engine.SameAsThis(latestVersion)
		if upToDate {
			question = toSprintf("%s is already up to date. Overwrite existing executable?", core.NameCLI)
		}
		// In quiet mode resolveConfirm returns the default: update to a newer
		// release, but don't download the same one again.
		proceed, err := resolveConfirm(question, !upToDate)
		if err != nil {
			return err
		}
		if proceed {
			return engine.SelfUpdate(latestVersion)
		}
		return nil
	},
}

func init() {
	updateSelfAdvancedRootCmd.Flags().Bool("force", false, toSprintf("NOW DEPRECATED Force update the %s.", core.NameCLI))
	updateSelfAdvancedRootCmd.Flags().Bool("disable-autocheck", false, toSprintf("Disable auto-check of latest version for %s.", core.NameCLI))
}
