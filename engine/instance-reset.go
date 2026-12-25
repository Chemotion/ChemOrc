package engine

import (
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/patch"
)

// ResetInstance stops the containers, removes the app volume, and creates a
// fresh instance. Once the containers are down they are always re-created,
// whether the volume removal worked or not, so a failure never leaves the
// instance without containers; a failure after the volume is gone says so.
func ResetInstance(givenName string) (err error) {
	done := core.ActionStart("reset", givenName)
	defer func() { done(err, recover()) }()
	defer core.HoldInterrupt("reset of " + givenName)(&err)
	status, shutDown := InstanceShutDownStatus(givenName)
	if !shutDown {
		core.LogWarn(nil, "Cannot reset instance %s. It seems to be %s. It must be Exited state i.e. turned-off before resetting.", givenName, status)
		return core.ToError("instance %s is %s", givenName, status)
	}

	target := core.GetInternalName(givenName) + "_chemotion_app"
	instanceDir := core.WorkPath(core.InstancesWord, core.GetInternalName(givenName))
	if core.DryRun() {
		// docker doesn't answer in a dry run: the volume can't be looked up.
		core.LogInfo("[DRY-RUN] would take the containers of %s down, remove its app volume %s and re-create the containers", givenName, target)
		return nil
	}
	out, err := core.ExecCommandDir(instanceDir, nil, core.Virtualizer, "compose", "volumes", "--quiet")
	if err != nil {
		return err
	}

	foundVolume := false
	volumes := strings.SplitSeq(string(out), "\n")
	for volume := range volumes {
		if strings.Contains(volume, "app") && volume == target {
			foundVolume = true
			break
		}
	}

	if !foundVolume {
		return core.ToError("volume name mismatch/indeterminable")
	}

	if err := core.CallVirtualizerDir(instanceDir, []string{"compose", "down", "--timeout", core.StopTimeoutSeconds}); err != nil {
		return core.ToError("failed to `down` the instance %s: %w", givenName, err)
	}

	core.LogInfo("Resetting instance by removing volume %s", target)
	core.RemoveLeftoverHelpers(core.GetInternalName(givenName), core.InstallationID())
	var errRemove error
	if out, err = core.ExecCommand(nil, core.Virtualizer, "volume", "rm", target); err != nil {
		errRemove = core.ToError("removing the app volume %s of %s failed: %w", target, givenName, err)
	} else if strings.TrimSpace(string(out)) != target {
		errRemove = core.ToError("removing the app volume %s of %s failed: %s answered %q", target, givenName, core.Virtualizer, strings.TrimSpace(string(out)))
	} else {
		core.LogInfo("Successfully removed volume %s", target)
	}

	errUp := core.CallVirtualizerDir(instanceDir, []string{"compose", "up", "--no-start"})
	if errRemove == nil {
		// the app volume, and every patch in it, is gone
		if patch.AfterFreshAppVolume(givenName) {
			if err := core.WriteConfig(false); err != nil {
				core.LogWarn(err, "Could not save that %s has no local patches any more", givenName)
			}
		}
	}
	if errUp != nil {
		if errRemove != nil {
			return core.ToError("%w; re-creating the containers of %s failed too, starting it creates them again: %w", errRemove, givenName, errUp)
		}
		return core.ToError("the app volume %s was removed, but re-creating the containers of %s failed; starting it creates both again: %w", target, givenName, errUp)
	}
	if errRemove != nil {
		return core.ToError("%w; the containers were re-created, the instance is as it was", errRemove)
	}
	return nil
}
