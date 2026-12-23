package cli

import (
	"github.com/Chemotion/chemOrc/core"
)

// confirmRootfulDocker is the start-up check of an engine that runs as root
// on this machine: root in a container is then root on the machine, so a
// run goes on only where the user accepted that risk (--accept-rootful-docker,
// stored in chem_orc.yml). Where it is accepted, one line says so on every
// run. Where it is not, an interactive run asks once and stores a yes; a
// quiet run, or a no, is refused, and so is the takeover of a chemCLI folder
// (it is checked before that). A dry run only says what would be refused.
// Rootless engines, Docker Desktop and an engine that can't be asked pass
// silently.
func confirmRootfulDocker() error {
	if !core.RootfulDocker() {
		return nil
	}
	if core.RootfulDockerAccepted() {
		core.ZBoth.Warn().Msg(core.RootfulDockerWarning())
		return nil
	}
	refusal := core.RootfulDockerRefusal()
	if core.DryRun() {
		core.ZBoth.Warn().Msgf("A dry run goes on, but without --accept-rootful-docker this would be refused: %s", refusal.Error())
		return nil
	}
	if quietMode() {
		return refusal
	}
	core.ZBoth.Warn().Msg(core.RootfulDockerRisk())
	ok, err := prompter.Confirm("I understand the risk", false)
	if err != nil || !ok {
		return refusal
	}
	if err := core.PersistRootfulDockerAccepted(true); err != nil {
		core.ZBoth.Warn().Err(err).Msg("Failed to store that you accepted the risk of a rootful Docker; it will only apply to this run.")
	}
	core.ZBoth.Warn().Msg(core.RootfulDockerWarning())
	return nil
}
