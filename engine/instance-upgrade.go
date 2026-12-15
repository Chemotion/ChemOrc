package engine

import (
	"os"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/Chemotion/chemOrc/engine/history"
	"github.com/Chemotion/chemOrc/engine/patch"
	"github.com/chigopher/pathlib"
	vercompare "github.com/hashicorp/go-version"
	"github.com/rs/zerolog"
)

// UpgradeRequired returns a list of instances that require upgrades based on stable versions
func UpgradeRequired() (toUpgrade []string) {
	if core.Conf.IsSet(core.JoinKey(core.StateWord, "latest_eln")) {
		if latestVersion, err := vercompare.NewVersion(core.Conf.GetString(core.JoinKey(core.StateWord, "latest_eln"))); err == nil {
			instances, errInst := core.GetInstances()
			if errInst == nil {
				for givenName, inst := range instances {
					if imageVersion := core.ElnVersionFromImage(inst.Image); imageVersion != "" {
						if imVer, err := vercompare.NewVersion(imageVersion); err == nil {
							if latestVersion.GreaterThan(imVer) {
								toUpgrade = append(toUpgrade, givenName)
							}
						}
					}
				}
			} else {
				for _, givenName := range core.AllInstances() {
					if imageVersion := core.ElnVersionFromImage(core.Conf.GetString(core.JoinKey(core.InstancesWord, givenName, "image"))); imageVersion != "" {
						if imVer, err := vercompare.NewVersion(imageVersion); err == nil {
							if latestVersion.GreaterThan(imVer) {
								toUpgrade = append(toUpgrade, givenName)
							}
						}
					}
				}
			}
		}
	}
	return
}

// ComposeTargetVersion is the ELN version a compose source installs, when
// chemOrc knows it: the built-in compose file (ComposeEmbedded) is
// LatestForThisCLIRelease, a pinned URL is its ElnComposeURLs key. Any other
// file or URL gives "" (unknown until it is read).
func ComposeTargetVersion(use string) string {
	if use == core.ComposeEmbedded {
		return core.LatestForThisCLIRelease
	}
	for version, url := range core.ElnComposeURLs {
		if url == use {
			return version
		}
	}
	return ""
}

// UpgradeNotice is the warning to show before an upgrade from
// currentVersion to targetVersion, or "" if there is nothing to warn about.
// Crossing from ELN 3 (or older) to 4 breaks REST API clients built on
// ChemotionApi's releases for 3.x (31x): they refuse ELN 4 servers.
func UpgradeNotice(currentVersion, targetVersion string) string {
	current, errCurrent := vercompare.NewVersion(currentVersion)
	target, errTarget := vercompare.NewVersion(targetVersion)
	if errCurrent != nil || errTarget != nil {
		return ""
	}
	if current.Segments()[0] < 4 && target.Segments()[0] >= 4 {
		return core.ToSprintf("ELN %s changes the REST API. Scripts and tools built on ChemotionApi 31x (312, 314: for ELN 3.x) refuse ELN 4 servers and stop working until they move to ChemotionApi 40x (401, 402: for ELN 4.0). Check your integrations before upgrading: %s", targetVersion, core.ChemotionApiURL)
	}
	return ""
}

// InstanceUpgrade swaps an instance's compose file for the one at use and
// recreates its containers. pull says whether to pull the new images first:
// callers that already pulled them (a staged upgrade's preparation step, or
// UpgradeFromParcel, whose images are docker load-ed) pass false, so an
// "upgrade only" never pulls again; a missing image then aborts before any
// change.
func InstanceUpgrade(givenName, use string, pull bool) (err error) {
	done := core.ActionStart("upgrade", givenName)
	defer func() { done(err, recover()) }()
	defer core.HoldInterrupt("upgrade of " + givenName)(&err)
	core.LogDecision(givenName, "upgrade source").Str("choice", ComposeSourceKindOf(use)).Str("from", core.GetELNVersion(givenName)).
		Str("to", ComposeTargetVersion(use)).Str("compose", use).Str("reason", composeSourceReason(use)).Msg("Upgrade versions")
	if _, shutDown := InstanceShutDownStatus(givenName); !shutDown {
		return core.ToError("Cannot upgrade an instance that is not properly shut down. Please turn it off before continuing.")
	}
	if lost := patch.FeedPatchesLost(givenName); len(lost) > 0 {
		core.LogInstance(givenName, zerolog.WarnLevel).Strs("feed_patches", lost).
			Msgf("The upgrade drops the feed patches %s of %s (patches live in the app volume, which starts fresh); afterwards `%s instance settings patch available` offers again those that still apply to the new version.", strings.Join(lost, ", "), givenName, core.CommandForCLI)
	}
	if local := patch.LocalPatches(givenName); len(local) > 0 {
		core.LogInstance(givenName, zerolog.WarnLevel).Int("local_patches", len(local)).
			Msgf("The upgrade drops the %d local patch(es) of %s; add them again afterwards if the new version still needs them.", len(local), givenName)
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would upgrade %s to the compose file %s (pull: %v): replace its compose file, rewrite %s, take its containers down, remove the app volume and recreate the containers", givenName, use, pull, core.OrcComposeFilename)
		return nil
	}

	var newComposeFile pathlib.Path
	name := core.GetInternalName(givenName)
	if use == "embedded" {
		dest := core.WorkDir.Join(core.ToSprintf("%s.%s", core.GetNewUniqueID(), core.ComposeFilename))
		content, err := config.GetEmbeddedCompose()
		if err != nil {
			return core.ToError("Failed to load embedded compose template: %w", err)
		}
		if err := os.WriteFile(dest.String(), []byte(content), 0644); err == nil {
			newComposeFile = *dest
		} else {
			return core.ToError("Failed to write embedded compose template to disk: %w", err)
		}
	} else if core.ExistingFile(use) {
		dest := core.WorkDir.Join(core.ToSprintf("%s.%s", core.GetNewUniqueID(), core.ComposeFilename))
		if err := core.CopyFile(use, dest.String()); err == nil {
			newComposeFile = *dest
		} else {
			return core.ToError("Failed to copy the suggested compose file %s: %w", use, err)
		}
	} else {
		var errDownload error
		newComposeFile, errDownload = core.DownloadFile(use, core.WorkDir.Join(core.ToSprintf("%s.%s", core.GetNewUniqueID(), core.ComposeFilename)).String())
		if errDownload != nil {
			return core.ToError("Download failed: %w", errDownload)
		}
	}
	// Read the target first: an upgrade to an ELN below MinimumELNVersion is
	// refused before anything is pulled or changed.
	newCompose := compose.ParseCompose(newComposeFile.String())
	newImage := newCompose.GetString(core.JoinKey("services", core.PrimaryService, "image"))
	if newImage == "" {
		newComposeFile.Remove()
		return core.ToError("Failed to identify %s image in the compose file.", core.PrimaryService)
	}
	if err := core.RefuseImageBelowMinimum(newImage, "upgrade to"); err != nil {
		newComposeFile.Remove()
		return err
	}
	core.LogDecision(givenName, "upgrade image").Str("image", newImage).Str("compose", use).
		Str("reason", "the image of "+core.PrimaryService+" in the new compose file").Msgf("Upgrading %s to %s", givenName, newImage)
	if pull {
		var targetImages []string
		for _, svc := range core.GetSubHeadings(&newCompose, "services") {
			targetImages = append(targetImages, newCompose.GetString(core.JoinKey("services", svc, "image")))
		}
		missing := core.MissingImages(targetImages)
		if err := core.RequireImageSpace(givenName, core.ToSprintf("pulling %d image(s) for the upgrade of %s", len(missing), givenName), uint64(len(missing))*core.DiskPullEstimateBytes); err != nil {
			newComposeFile.Remove()
			return err
		}
		func() {
			defer func() { // it ends the operation when the pull fails or is cancelled
				if r := recover(); r != nil {
					newComposeFile.Remove()
					panic(r)
				}
			}()
			compose.ParseAndPullCompose(newComposeFile.String())
		}()
	} else {
		core.LogDecision(givenName, "upgrade pull").Str("choice", "skip").
			Str("reason", "the images were pulled or loaded before (a prepared upgrade, or a parcel)").Msg("Not pulling the images again")
	}
	if err := core.Interrupted(); err != nil {
		newComposeFile.Remove()
		return err
	}
	oldComposeFile := core.WorkDir.Join(core.InstancesWord, name, core.ComposeFilename)
	// Carry the bind address and host port over, so the instance stays
	// published exactly as before (e.g. only on 127.0.0.1:4100). An entry
	// that can't be read aborts before any file is touched.
	if bindPrefix, hostPort, set, err := core.PublishedExposure(oldComposeFile.String()); set || err != nil {
		if err == nil {
			err = core.CarryOverExposure(newComposeFile.String(), bindPrefix, hostPort)
		}
		if err != nil {
			newComposeFile.Remove()
			return core.ToError("cannot carry the published port of %s over to the new compose file; nothing was changed. Write %s in %s as e.g. `4100:4000` or `127.0.0.1:4100:4000`, then try again: %w", givenName, core.JoinKey("services", core.PrimaryService, "ports"), oldComposeFile.String(), err)
		}
	} else {
		core.LogWarn(nil, "The entry %s was not found in the existing %s, remember to configure the new file as per your settings.", core.JoinKey("services", core.PrimaryService, "ports"), core.ComposeFilename)
	}
	if err := oldComposeFile.Rename(core.WorkDir.Join(core.InstancesWord, name, core.ToSprintf("old.%s.%s", time.Now().Format(core.FileStampLayout), core.ComposeFilename))); err == nil {
		core.LogInfo("The old compose file is now called: %s.", oldComposeFile.String())
	} else {
		if errRemove := newComposeFile.Remove(); errRemove != nil {
			core.LogWarn(err, "Failed to create backup of the old compose file.")
			return core.ToError("Failed to remove the new compose file: %w", errRemove)
		}
		return core.ToError("Failed to create backup of the old compose file: %w", err)
	}
	if err := newComposeFile.Rename(core.WorkDir.Join(core.InstancesWord, name, core.ComposeFilename)); err != nil {
		if errRestore := oldComposeFile.Rename(core.WorkDir.Join(core.InstancesWord, name, core.ComposeFilename)); errRestore == nil {
			return core.ToError("Failed to rename the new compose file: %w", err)
		} else {
			core.LogWarn(err, "Failed to rename the new compose file: %s.", newComposeFile.String())
			return core.ToError("Failed to restore the old compose file %s (Instance will fail to restart): %w", oldComposeFile.String(), errRestore)
		}
	}
	// Pins the new release's matrix doesn't allow go (previous_image keeps
	// them); a failed upgrade puts them back with the old compose file.
	modelsBefore, _ := core.ServiceModels(givenName)
	pinsDropped, errPins := compose.ReconcilePins(givenName, true)
	if errPins != nil {
		core.LogWarn(errPins, "Could not check the pinned images of %s against ELN %s", givenName, core.ElnVersionFromImage(newImage))
	}
	// Write compose.orc.yml first so that all compose commands use the updated override
	var overrideDetails map[string]string
	func() {
		accessAddr := ""
		if inst, errInst := core.GetInstance(givenName); errInst == nil {
			accessAddr = inst.AccessAddress
		} else {
			core.LogDebugErr(errInst, "GetInstance(%s) failed; falling back to the raw config lookup for accessAddress", givenName)
			accessAddr = core.Conf.GetString(core.JoinKey(core.InstancesWord, givenName, "accessAddress"))
		}
		details := map[string]string{
			"name":          name,
			"accessAddress": accessAddr,
		}
		overrideDetails = details
		errWrite := compose.WriteOverrideCompose(givenName, details)
		if errWrite != nil {
			core.LogWarn(errWrite, "Failed to correct the file %s for instance %s.", core.OrcComposeFilename, givenName)
		}
	}()
	err = nil
	var msg string
	var success bool = true
	instanceDir := core.WorkDir.Join(core.InstancesWord, name).String()
	if errInspect := core.CallVirtualizer([]string{"image", "inspect", newImage}); errInspect != nil {
		success = false
		err = core.ToError("new image %s not found locally: %w", newImage, errInspect)
		msg = core.ToSprintf("New image %s is not available locally. Pull the image or check your connection. ABORT!", newImage)
	}
	if success {
		if errDown := core.CallVirtualizerDir(instanceDir, []string{"compose", "down", "--timeout", core.StopTimeoutSeconds, "--remove-orphans"}); errDown != nil {
			success = false
			err = errDown
			msg = core.ToSprintf("Failed to stop %s. Check log. ABORT!", givenName)
		}
	}
	if errInterrupt := core.Interrupted(); success && errInterrupt != nil {
		// the last moment: without its app volume the instance needs the
		// steps that follow
		success = false
		err = errInterrupt
		msg = core.ToSprintf("The upgrade of %s was stopped; its containers are removed and the instance is off: repeat the upgrade, or turn it on to use it as before.", givenName)
	}
	volumeRemoved := false
	if success {
		if errRm := core.CallVirtualizerDir(instanceDir, []string{"volume", "rm", "-f", name + "_chemotion_app"}); errRm != nil {
			success = false
			err = errRm
			msg = "Failed to remove old app volume. Check log. ABORT! The containers are removed and the instance is off; repeat the upgrade, or turn it on to use it as before."
		} else {
			volumeRemoved = true
		}
	}
	if success {
		argvUp := []string{"compose", "up", "--no-start"}
		core.LogInfo("Starting %s with command: %s", core.Virtualizer, strings.Join(argvUp, " "))
		timedUp := core.TimeStep(givenName, "compose up")
		errUp := core.CallVirtualizerDir(instanceDir, argvUp)
		timedUp(errUp)
		if errUp == nil {
			oldVersion := core.GetELNVersion(givenName)
			core.Conf.Set(core.JoinKey(core.InstancesWord, givenName, "image"), newImage)
			patch.AfterFreshAppVolume(givenName)
			history.HistoryNote(core.ToSprintf("ELN %s → %s", oldVersion, core.GetELNVersion(givenName)))
			if err := core.WriteConfig(false); err != nil {
				core.LogWarn(err, "Upgrade of %s succeeded in Docker but failed to persist the new image tag %s to %s", givenName, newImage, core.Conf.ConfigFileUsed())
			}
			// pulled-in config copies replace the image's files whole: render
			// them again from the new image plus the keys the admin set, so
			// the old release's paths don't survive
			if _, errRebuild := config.RebuildPulledInConfigs(givenName); errRebuild != nil {
				core.LogWarn(errRebuild, "Some config files of %s could not be rendered from the new image and keep their old copy; check them with `instance settings config view`", givenName)
			}
			core.LogInfo("Instance upgraded successfully!")
		} else {
			err = errUp
			msg = core.ToSprintf("Failed to initialize upgraded %s. Check log. ABORT!", givenName)
			if volumeRemoved {
				msg += " The containers and the app volume were removed and the old compose file is back: repeat the upgrade, or turn it on to use the version it has (it makes them again)."
			}
		}
	}
	if err != nil {
		for _, service := range pinsDropped {
			core.SetServiceModel(givenName, service, modelsBefore[service])
		}
		if errRestore := oldComposeFile.Rename(core.WorkDir.Join(core.InstancesWord, name, core.ComposeFilename)); errRestore == nil {
			// compose.orc.yml followed the new image; it goes back with the old compose file
			if errOverride := compose.WriteOverrideCompose(givenName, overrideDetails); errOverride != nil {
				core.LogWarn(errOverride, "Failed to put the old %s back for instance %s.", core.OrcComposeFilename, givenName)
			}
			return core.ToError("%s: %w", msg, err)
		} else {
			core.LogWarn(err, "%s", msg)
			return core.ToError("Failed to restore the old compose file %s: %w", oldComposeFile.String(), errRestore)
		}
	}
	return nil
}
