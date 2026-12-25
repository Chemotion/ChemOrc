package engine

import (
	"errors"
	"os"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/Chemotion/chemOrc/engine/history"
	"github.com/Chemotion/chemOrc/engine/patch"
	vercompare "github.com/hashicorp/go-version"
	"github.com/rs/zerolog"
	"github.com/spf13/viper"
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

// upgradeNow is the clock of the names of the old compose files; a seam.
var upgradeNow = time.Now

// InstanceUpgrade swaps an instance's compose file for the one at use and
// recreates its containers. pull says whether to pull the new images first:
// callers that already pulled them (a staged upgrade's preparation step, or
// UpgradeFromParcel, whose images are docker load-ed) pass false, so an
// "upgrade only" never pulls again; a missing image then aborts before any
// change. An ErrUpgradeNotRecorded means that the upgrade itself worked.
func InstanceUpgrade(givenName, use string, pull bool) (err error) {
	done := core.ActionStart("upgrade", givenName)
	defer func() { done(err, recover()) }()
	defer core.HoldInterrupt("upgrade of " + givenName)(&err)
	core.LogDecision(givenName, "upgrade source").Str("choice", ComposeSourceKindOf(use)).Str("from", core.GetELNVersion(givenName)).
		Str("to", ComposeTargetVersion(use)).Str("compose", use).Str("reason", composeSourceReason(use)).Msg("Upgrade versions")
	if _, shutDown := InstanceShutDownStatus(givenName); !shutDown {
		return core.ToError("Cannot upgrade an instance that is not properly shut down. Please turn it off before continuing.")
	}
	warnOfLostPatches(givenName)
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would upgrade %s to the compose file %s (pull: %v): replace its compose file, rewrite %s, take its containers down, remove the app volume and recreate the containers", givenName, use, pull, core.OrcComposeFilename)
		return nil
	}

	name := core.GetInternalName(givenName)
	newComposeFile, err := fetchComposeFile(use)
	if err != nil {
		return err
	}
	newCompose, newImage, err := readUpgradeTarget(givenName, use, newComposeFile)
	if err != nil {
		return err
	}
	if err := pullForUpgrade(givenName, &newCompose, newComposeFile, pull); err != nil {
		return err
	}
	if err := core.Interrupted(); err != nil {
		os.Remove(newComposeFile)
		return err
	}
	composeFile := core.WorkPath(core.InstancesWord, name, core.ComposeFilename)
	if err := carryPortOver(givenName, composeFile, newComposeFile); err != nil {
		return err
	}
	// while compose.yml names the old image, whose files the copies are of
	ownEdits := config.ReadOwnEdits(givenName)
	oldComposeFile, err := swapComposeFiles(name, composeFile, newComposeFile)
	if err != nil {
		return err
	}
	orcPath := core.WorkPath(core.InstancesWord, name, core.OrcComposeFilename)
	orcBefore, errOrc := os.ReadFile(orcPath)
	restorePins := dropPins(givenName, newImage)
	// Write compose.orc.yml first so that all compose commands use the updated override
	var stop *upgradeStop
	// a step that ends the operation is undone like one that fails
	errFatal := catchFatal(func() {
		if stop = overrideForUpgrade(givenName, name); stop == nil {
			stop = replaceContainers(givenName, name, newImage)
		}
	})
	if errFatal != nil {
		stop = &upgradeStop{msg: core.ToSprintf("The upgrade of %s failed", givenName), cause: errFatal}
	}
	if stop != nil {
		restorePins()
		err := putOldComposeFilesBack(givenName, composeFile, oldComposeFile, func() error {
			if errOrc != nil { // there was none
				return os.Remove(orcPath)
			}
			return core.WriteFileAtomic(orcPath, orcBefore, core.PrivateFileMode)
		}, stop)
		if stop.volumeRemoved {
			// last: the pins and files are back whatever happens to the write
			recordLostAppVolume(givenName)
		}
		return err
	}
	return recordUpgrade(givenName, use, newImage, ownEdits)
}

// upgradeStop is why an upgrade stopped after the compose files were swapped.
type upgradeStop struct {
	msg           string // what failed, for the user
	afterUndo     string // goes on msg once the old compose files are back
	cause         error
	overrideKept  bool // compose.orc.yml is still the one from before
	volumeRemoved bool // the app volume is gone
}

// oldFileNotBack is the end of an error after which the old compose file
// could not be renamed back: where it is, and what to do with it.
func oldFileNotBack(oldComposeFile, composeFile string, errRestore error) error {
	return core.ToError("The old compose file could not be put back: it is %s (%w). Rename it to %s before you turn the instance on or repeat the upgrade", oldComposeFile, errRestore, composeFile)
}

// warnOfLostPatches names the patches an upgrade drops: they live in the app
// volume, which starts fresh.
func warnOfLostPatches(givenName string) {
	if lost := patch.FeedPatchesLost(givenName); len(lost) > 0 {
		core.LogInstance(givenName, zerolog.WarnLevel).Strs("feed_patches", lost).
			Msgf("The upgrade drops the feed patches %s of %s (patches live in the app volume, which starts fresh); afterwards `%s instance settings patch available` offers again those that still apply to the new version.", strings.Join(lost, ", "), givenName, core.CommandForCLI)
	}
	if local := patch.LocalPatches(givenName); len(local) > 0 {
		core.LogInstance(givenName, zerolog.WarnLevel).Int("local_patches", len(local)).
			Msgf("The upgrade drops the %d local patch(es) of %s; add them again afterwards if the new version still needs them.", len(local), givenName)
	}
}

// CheckUpgradeTarget refuses a compose file that can't be upgraded to: one
// that can't be read, or an ELN older than chemOrc manages or the instance
// runs. An upgrade asks before its first step, so that a refusal costs no
// download, no snapshot and no stopped instance. It changes nothing.
func CheckUpgradeTarget(givenName, use string) error {
	file, err := fetchComposeFile(use)
	if err != nil {
		return err
	}
	defer os.Remove(file)
	newCompose, err := compose.ParseCompose(file)
	if err != nil {
		return err
	}
	_, err = upgradeImage(givenName, &newCompose)
	return err
}

// upgradeImage is the ELN image of the compose file, or why the instance
// can't be upgraded to it.
func upgradeImage(givenName string, newCompose *viper.Viper) (string, error) {
	image := newCompose.GetString(core.JoinKey("services", core.PrimaryService, "image"))
	if image == "" {
		return "", core.ToError("Failed to identify %s image in the compose file.", core.PrimaryService)
	}
	if err := core.RefuseImageBelowMinimum(image, "upgrade to"); err != nil {
		return "", err
	}
	return image, core.RefuseOlderELN(givenName, core.ElnVersionFromImage(image))
}

// readUpgradeTarget reads the fetched compose file: an upgrade to an ELN
// below MinimumELNVersion, or older than the instance's, is refused before
// anything is pulled or changed. A
// refusal removes the file, and so does one that can't be read.
func readUpgradeTarget(givenName, use, newComposeFile string) (newCompose viper.Viper, newImage string, err error) {
	usable := false
	defer func() {
		if !usable {
			os.Remove(newComposeFile)
		}
	}()
	if newCompose, err = compose.ParseCompose(newComposeFile); err != nil {
		return newCompose, "", err
	}
	if newImage, err = upgradeImage(givenName, &newCompose); err != nil {
		return newCompose, "", err
	}
	core.WarnNewerELN(givenName, newImage)
	core.LogDecision(givenName, "upgrade image").Str("image", newImage).Str("compose", use).
		Str("reason", "the image of "+core.PrimaryService+" in the new compose file").Msgf("Upgrading %s to %s", givenName, newImage)
	usable = true
	return newCompose, newImage, nil
}

// pullForUpgrade pulls the images of the fetched compose file when pull says
// so and there is room for them. Whatever stops it removes the file.
func pullForUpgrade(givenName string, newCompose *viper.Viper, newComposeFile string, pull bool) error {
	if !pull {
		core.LogDecision(givenName, "upgrade pull").Str("choice", "skip").
			Str("reason", "the images were pulled or loaded before (a prepared upgrade, or a parcel)").Msg("Not pulling the images again")
		return nil
	}
	var targetImages []string
	for _, svc := range core.GetSubHeadings(newCompose, "services") {
		targetImages = append(targetImages, newCompose.GetString(core.JoinKey("services", svc, "image")))
	}
	missing := core.MissingImages(targetImages)
	if err := core.RequireImageSpace(givenName, core.ToSprintf("pulling %d image(s) for the upgrade of %s", len(missing), givenName), uint64(len(missing))*core.DiskPullEstimateBytes); err != nil {
		os.Remove(newComposeFile)
		return err
	}
	if _, err := compose.ParseAndPullCompose(newComposeFile); err != nil { // it failed or was cancelled
		os.Remove(newComposeFile)
		return err
	}
	return nil
}

// carryPortOver gives the new compose file the bind address and host port of
// the old one, so the instance stays published exactly as before (e.g. only
// on 127.0.0.1:4100). An entry that can't be read aborts, and removes the new
// file, before any file of the instance is touched.
func carryPortOver(givenName, oldComposeFile, newComposeFile string) error {
	bindPrefix, hostPort, set, err := core.PublishedExposure(oldComposeFile)
	if !set && err == nil {
		core.LogWarn(nil, "The entry %s was not found in the existing %s, remember to configure the new file as per your settings.", core.JoinKey("services", core.PrimaryService, "ports"), core.ComposeFilename)
		return nil
	}
	if err == nil {
		err = core.CarryOverExposure(newComposeFile, bindPrefix, hostPort)
	}
	if err != nil {
		os.Remove(newComposeFile)
		return core.ToError("cannot carry the published port of %s over to the new compose file; nothing was changed. Write %s in %s as e.g. `4100:4000` or `127.0.0.1:4100:4000`, then try again: %w", givenName, core.JoinKey("services", core.PrimaryService, "ports"), oldComposeFile, err)
	}
	return nil
}

// freeOldComposeName is where the compose file an upgrade replaces is kept in
// the instance folder name: old.<stamp>.compose.yml, numbered when an upgrade
// of the same second has taken that.
func freeOldComposeName(name string) string {
	base := "old." + upgradeNow().Format(core.FileStampLayout)
	path := core.WorkPath(core.InstancesWord, name, base+"."+core.ComposeFilename)
	for n := 2; ; n++ {
		if _, err := os.Lstat(path); err != nil {
			return path
		}
		path = core.WorkPath(core.InstancesWord, name, core.ToSprintf("%s-%d.%s", base, n, core.ComposeFilename))
	}
}

// swapComposeFiles puts the new compose file in the place of composeFile, the
// one of the instance in the folder name, and returns where the old one is
// kept. When it can't, the old one is in its place again and the new one is
// removed.
func swapComposeFiles(name, composeFile, newComposeFile string) (kept string, err error) {
	kept = freeOldComposeName(name)
	if err := core.RenamePath(composeFile, kept); err != nil {
		if errRemove := os.Remove(newComposeFile); errRemove != nil {
			core.LogWarn(err, "Failed to create backup of the old compose file.")
			return "", core.ToError("Failed to remove the new compose file: %w", errRemove)
		}
		return "", core.ToError("Failed to create backup of the old compose file: %w", err)
	}
	core.LogInfo("The old compose file is now called: %s.", kept)
	if err := core.RenamePath(newComposeFile, composeFile); err != nil {
		if errRestore := core.RenamePath(kept, composeFile); errRestore != nil {
			return "", core.ToError("Failed to rename the new compose file: %w. %w", err, oldFileNotBack(kept, composeFile, errRestore))
		}
		os.Remove(newComposeFile)
		return "", core.ToError("Failed to rename the new compose file: %w", err)
	}
	return kept, nil
}

// dropPins lets go of the pinned images the matrix of the new release doesn't
// allow (previous_image keeps them); a failed upgrade puts them back with
// restore.
func dropPins(givenName, newImage string) (restore func()) {
	modelsBefore, _ := core.ServiceModels(givenName)
	pinsDropped, errPins := compose.ReconcilePins(givenName, true)
	if errPins != nil {
		core.LogWarn(errPins, "Could not check the pinned images of %s against ELN %s", givenName, core.ElnVersionFromImage(newImage))
	}
	return func() {
		for _, service := range pinsDropped {
			core.SetServiceModel(givenName, service, modelsBefore[service])
		}
	}
}

// overrideForUpgrade writes compose.orc.yml for the new compose file, and
// returns the details to write it with, also when that failed.
func overrideForUpgrade(givenName, name string) *upgradeStop {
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
	if err := compose.WriteOverrideCompose(givenName, details); err != nil {
		return &upgradeStop{
			msg:       core.ToSprintf("Failed to write %s for the new release. ABORT!", core.OrcComposeFilename),
			afterUndo: " Nothing was changed", cause: err, overrideKept: true,
		}
	}
	return nil
}

// replaceContainers takes away the containers of the instance in the folder
// name and its app volume, once the new image is known to be here, and makes
// those of the new release, without starting them.
func replaceContainers(givenName, name, newImage string) *upgradeStop {
	instanceDir := core.WorkPath(core.InstancesWord, name)
	if image := compose.ELNImage(givenName); image != "" {
		newImage = image // the release matrix may replace the release's own
	}
	if errInspect := core.CallVirtualizer([]string{"image", "inspect", newImage}); errInspect != nil {
		return &upgradeStop{
			msg:   core.ToSprintf("New image %s is not available locally. Pull the image or check your connection. ABORT!", newImage),
			cause: core.ToError("new image %s not found locally: %w", newImage, errInspect),
		}
	}
	if errDown := core.CallVirtualizerDir(instanceDir, []string{"compose", "down", "--timeout", core.StopTimeoutSeconds, "--remove-orphans"}); errDown != nil {
		return &upgradeStop{msg: core.ToSprintf("Failed to stop %s. Check log. ABORT!", givenName), cause: errDown}
	}
	if errInterrupt := core.Interrupted(); errInterrupt != nil {
		// the last moment: without its app volume the instance needs the
		// steps that follow
		return &upgradeStop{
			msg:       core.ToSprintf("The upgrade of %s was stopped; its containers are removed and the instance is off", givenName),
			afterUndo: ": repeat the upgrade, or turn it on to use it as before", cause: errInterrupt,
		}
	}
	core.RemoveLeftoverHelpers(name, core.InstallationID())
	if errRm := core.CallVirtualizerDir(instanceDir, []string{"volume", "rm", "-f", name + "_chemotion_app"}); errRm != nil {
		return &upgradeStop{
			msg:       "Failed to remove old app volume. Check log. ABORT! The containers are removed and the instance is off",
			afterUndo: "; repeat the upgrade, or turn it on to use it as before", cause: errRm,
		}
	}
	argvUp := []string{"compose", "up", "--no-start"}
	core.LogInfo("Starting %s with command: %s", core.Virtualizer, strings.Join(argvUp, " "))
	timedUp := core.TimeStep(givenName, "compose up")
	errUp := core.CallVirtualizerDir(instanceDir, argvUp)
	timedUp(errUp)
	if errUp != nil {
		return &upgradeStop{
			msg:       core.ToSprintf("Failed to initialize upgraded %s. Check log. ABORT! The containers and the app volume were removed", givenName),
			afterUndo: " and the old compose file is back: repeat the upgrade, or turn it on to use the version it has (it makes them again)",
			cause:     errUp, volumeRemoved: true,
		}
	}
	return nil
}

// recordLostAppVolume tells the configuration, after a failed upgrade, that
// the app volume is gone and every patch in it. What fails here is a warning.
func recordLostAppVolume(givenName string) {
	if !patch.AfterFreshAppVolume(givenName) {
		return
	}
	if err := core.WriteConfig(false); err != nil {
		core.LogWarn(err, "Could not save that %s has no local patches any more", givenName)
	}
}

// putOldComposeFilesBack undoes swapComposeFiles and overrideForUpgrade, and
// returns the error of the upgrade: why it stopped and, when the old compose
// file can't be put back, where that is.
func putOldComposeFilesBack(givenName, composeFile, oldComposeFile string, putOrcBack func() error, stop *upgradeStop) error {
	if errRestore := core.RenamePath(oldComposeFile, composeFile); errRestore != nil {
		return core.ToError("%s: %w. %w", stop.msg, stop.cause, oldFileNotBack(oldComposeFile, composeFile, errRestore))
	}
	if !stop.overrideKept {
		// compose.orc.yml followed the new image; it goes back with the old compose file
		if errOverride := putOrcBack(); errOverride != nil {
			core.LogWarn(errOverride, "Failed to put the old %s back for instance %s.", core.OrcComposeFilename, givenName)
		}
	}
	return core.ToError("%s%s: %w", stop.msg, stop.afterUndo, stop.cause)
}

// ErrUpgradeNotRecorded is in the error of an upgrade that worked while the
// configuration file could not be told: the instance has the new release, and
// nothing is undone.
var ErrUpgradeNotRecorded = errors.New("the configuration file could not be updated")

// recordUpgrade notes the new release in the configuration and brings the
// config files in line with it. The upgrade is done by then: a configuration
// file that can't be written is an ErrUpgradeNotRecorded that says how to go
// on, a config file that can't be rendered is a warning.
func recordUpgrade(givenName, use, newImage string, ownEdits config.OwnEdits) error {
	oldVersion := core.GetELNVersion(givenName)
	core.Conf.Set(core.JoinKey(core.InstancesWord, givenName, "image"), newImage)
	patch.AfterFreshAppVolume(givenName)
	newVersion := core.GetELNVersion(givenName)
	history.HistoryNote(core.ToSprintf("ELN %s → %s", oldVersion, newVersion))
	errWrite := core.WriteConfig(false)
	// pulled-in config copies replace the image's files whole: render
	// them again from the new image plus the keys the admin set, so
	// the old release's paths don't survive
	if _, errRebuild := config.RebuildPulledInConfigs(givenName, ownEdits); errRebuild != nil {
		core.LogWarn(errRebuild, "Some config files of %s could not be rendered from the new image and keep their old copy; check them with `instance settings config view`", givenName)
	}
	if errWrite != nil {
		return core.ToError("%s is upgraded to ELN %s and its containers are made (it is off), but %w: %s still names ELN %s (%w). Make sure that the file can be read and written and that no other %s is using it; then, with %s off, run `%s`, which makes the containers again and updates the file",
			givenName, newVersion, ErrUpgradeNotRecorded, core.Conf.ConfigFileUsed(), oldVersion, errWrite, core.NameCLI, givenName, repeatUpgradeCommand(givenName, use))
	}
	core.LogInfo("Instance upgraded successfully!")
	return nil
}

// repeatUpgradeCommand is the command that upgrades givenName to use once
// more, without a download or a snapshot.
func repeatUpgradeCommand(givenName, use string) string {
	command := core.ToSprintf("%s instance upgrade -i %s --upgrade-only", core.CommandForCLI, givenName)
	if use != core.ComposeEmbedded {
		command += " --use " + core.ShellQuoteArg(use)
	}
	return command
}
