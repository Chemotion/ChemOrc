package takeover

// This file is part of the chemCLI 0.2 takeover, which is deprecated: remove
// it once chemOrc is the standard (docs/development/removing-the-takeover.md, "Removing the
// chemCLI takeover").

import (
	"slices"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
)

// FinishTakeover writes each instance's compose.orc.yml as chemOrc writes it
// for the instances it made, once the taken-over configuration is loaded:
// the takeover itself carried only chemCLI's entries. Among what this adds
// is the /backup mount on the instance's backup folder (chemCLI's was
// shared/backup), where the takeover moved chemCLI's backups and where
// snapshots look for the image's dump. A failure is logged; the next
// command that writes the file tries again.
func FinishTakeover() {
	instances := core.AllInstances()
	slices.Sort(instances)
	for _, given := range instances {
		inst, err := core.GetInstance(given)
		if err != nil {
			core.LogWarn(err, "Could not read %s to write its %s", given, core.OrcComposeFilename)
			continue
		}
		if err := compose.WriteOverrideCompose(given, map[string]string{"name": inst.Name, "accessAddress": inst.AccessAddress}); err != nil {
			core.LogWarn(err, "Could not write %s of %s as chemOrc writes it; the next command that changes it tries again", core.OrcComposeFilename, given)
			continue
		}
		core.LogDecision(given, "takeover").Str("choice", "orc compose written").
			Msgf("Wrote %s of %s as chemOrc writes it for its own instances.", core.OrcComposeFilename, given)
	}
}
