package engine

import (
	"slices"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
)

// KnownBadImages are the services of one instance that a newer service
// matrix moved off a known-bad image (compose.ImageKnownBad), now written
// into its compose.orc.yml: the running containers change at the next
// restart.
type KnownBadImages struct {
	Instance string                `json:"instance"`
	Changes  []compose.ImageChange `json:"changes"`
}

// ApplyKnownBadImages finds, for every instance, the services whose image
// the service matrix lists as known bad with its ELN release while
// compose.orc.yml still names it (a chemOrc update brought the entry), and
// writes compose.orc.yml again, so that the replacement is pinned there. It
// returns what it changed, by instance name; the next interactive run tells
// the user once (the file no longer differs afterwards) and offers a
// restart. This replaces chemCLI 0.2's patch mechanism for image problems.
// Errors of one instance are logged and skipped.
func ApplyKnownBadImages() []KnownBadImages {
	instances, err := core.GetInstances()
	if err != nil {
		core.LogDebugErr(err, "No instances read for the known-bad image check")
		return nil
	}
	names := make([]string, 0, len(instances))
	for name := range instances {
		names = append(names, name)
	}
	slices.Sort(names)
	var applied []KnownBadImages
	for _, givenName := range names {
		changes, err := compose.PendingImageChanges(givenName)
		if err != nil {
			core.LogDebugErr(err, "No known-bad image check for %s", givenName)
			continue
		}
		var bad []compose.ImageChange
		for _, c := range changes {
			if c.Why == compose.ImageKnownBad {
				bad = append(bad, c)
			}
		}
		if len(bad) == 0 {
			continue
		}
		details := map[string]string{"name": instances[givenName].Name, "accessAddress": instances[givenName].AccessAddress}
		if err := compose.WriteOverrideCompose(givenName, details); err != nil {
			core.LogWarn(err, "Could not replace the known-bad images of %s in %s", givenName, core.OrcComposeFilename)
			continue
		}
		applied = append(applied, KnownBadImages{Instance: givenName, Changes: bad})
	}
	return applied
}
