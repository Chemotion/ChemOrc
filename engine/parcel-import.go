package engine

import (
	"os"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/Chemotion/chemOrc/engine/parcel"
)

// embeddedCompose is the content of the compose file built into this
// chemOrc, which parcel import and upgrade install.
func embeddedCompose() ([]byte, error) {
	content, err := config.GetEmbeddedCompose()
	if err != nil {
		return nil, core.ToError("failed to load the embedded compose file: %w", err)
	}
	return []byte(content), nil
}

// ImportParcel verifies a parcel (VerifyParcel: version, checksums,
// platform), checks that it or this host has every image a new instance
// needs, docker-load's its bundled images, then creates a new instance from
// them using the local chemOrc's own embedded compose file - safe because
// VerifyParcel already guaranteed both sides run the exact same chemOrc
// version. A refusal before the load changes nothing.
func ImportParcel(parcelPath string, details map[string]string) (err error) {
	done := core.ActionStart("parcel import", details["name"])
	defer func() { done(err, recover()) }()
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would verify the parcel %s, load its images and create the instance %s from them.", parcelPath, details["givenName"])
		return nil
	}
	manifest, imagesTarPath, err := verifyParcelWithSpace(parcelPath, details["givenName"])
	if err != nil {
		return err
	}
	defer os.Remove(imagesTarPath)
	content, err := embeddedCompose()
	if err != nil {
		return err
	}
	needed, err := compose.NewInstanceImages(content)
	if err != nil {
		return err
	}
	if err := parcel.CheckParcelImages(manifest, needed, details["givenName"]); err != nil {
		return err
	}

	if err := loadParcelImages(manifest, imagesTarPath, details["givenName"]); err != nil {
		return err
	}

	details["use"] = "embedded"
	return InstanceCreate(details)
}

// LoadParcel verifies a parcel (VerifyParcel, its platform included) and
// docker-load's its images, nothing else: for a parcel of one service image
// (`system maintain parcel image`), which `instance settings services
// version` then uses on an air-gapped host, or a parcel requested for an
// instance's current ELN version, to bring back its images. No instance is
// named, so no image list is checked. It returns the images loaded.
func LoadParcel(parcelPath string) (images []string, err error) {
	done := core.ActionStart("parcel load", "")
	defer func() { done(err, recover()) }()
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would verify the parcel %s and load its images.", parcelPath)
		return nil, nil
	}
	manifest, imagesTarPath, err := verifyParcelWithSpace(parcelPath, "")
	if err != nil {
		return nil, err
	}
	defer os.Remove(imagesTarPath)
	if err := loadParcelImages(manifest, imagesTarPath, ""); err != nil {
		return nil, err
	}
	core.LogDecision("", "parcel load").Strs("images", manifest.Images).Str("choice", "loaded").Msg("Loaded the images of a parcel")
	return manifest.Images, nil
}

// UpgradeFromParcel verifies a parcel (VerifyParcel), checks that it or
// this host has every image the instance needs after the upgrade (a parcel
// requested for another ELN version is refused), docker-load's its bundled
// images, then upgrades an existing instance using the local chemOrc's own embedded
// compose file, via InstanceUpgrade with
// pull=false - the images are already loaded, and no network access is
// assumed in an air-gapped environment. An instance that is running is turned
// off first, once the parcel is verified and loaded; then a full snapshot is
// taken, and without one nothing is upgraded.
func UpgradeFromParcel(parcelPath, givenName string) (err error) {
	done := core.ActionStart("parcel upgrade", givenName)
	defer func() { done(err, recover()) }()
	defer core.HoldInterrupt("upgrade of " + givenName)(&err)
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would verify the parcel %s, load its images and upgrade %s with them.", parcelPath, givenName)
		return nil
	}
	// before the instance is stopped for it
	if err := core.RefuseOlderELN(givenName, core.LatestForThisCLIRelease); err != nil {
		return err
	}
	manifest, imagesTarPath, err := verifyParcelWithSpace(parcelPath, givenName)
	if err != nil {
		return err
	}
	defer os.Remove(imagesTarPath)
	if req := manifest.Request; req != nil {
		if req.TargetElnVersion != core.LatestForThisCLIRelease {
			return core.ToError("the parcel was requested for ELN %s, but `parcel upgrade` installs ELN %s; nothing was changed. Load its images with `%s system maintain parcel load`, or make a request for ELN %s", req.TargetElnVersion, core.LatestForThisCLIRelease, core.CommandForCLI, core.LatestForThisCLIRelease)
		}
		if req.Instance != givenName {
			core.LogDecision(givenName, "parcel request instance").Str("choice", "checked").Str("requested_for", req.Instance).
				Str("reason", "the images decide, not the name").Msgf("The parcel was requested for %s; checking its images against what %s needs", req.Instance, givenName)
		}
	}
	content, err := embeddedCompose()
	if err != nil {
		return err
	}
	needed, err := compose.InstanceImagesFor(givenName, content, true)
	if err != nil {
		return err
	}
	if err := parcel.CheckParcelImages(manifest, needed, givenName); err != nil {
		return err
	}

	if err := loadParcelImages(manifest, imagesTarPath, givenName); err != nil {
		return err
	}

	// Everything the parcel needed is verified and loaded; only now is a
	// running instance turned off, so a bad parcel never costs an outage.
	status, wasOff := InstanceShutDownStatus(givenName)
	if !wasOff {
		core.LogDecision(givenName, "parcel upgrade stop").Str("choice", "stop").Str("status", status).
			Str("reason", "an upgrade needs the instance off").Msg("instance turned off for the parcel upgrade")
		if err := InstanceStop(givenName); err != nil {
			return err
		}
	}

	// the way back: an upgrade migrates the database
	stamp, err := compose.SnapshotBeforeELN(givenName)
	if err != nil {
		if !wasOff {
			core.LogWarn(err, "The snapshot before the upgrade failed; turning %s on again.", givenName)
			if errStart := InstanceStart(givenName); errStart != nil {
				core.LogWarn(errStart, "%s could not be turned on again", givenName)
			}
		}
		return core.ToError("the snapshot before the upgrade failed, %s was not upgraded: %w", givenName, err)
	}
	core.LogInfo("Saved snapshot %s of %s before the upgrade.", stamp, givenName)

	return InstanceUpgrade(givenName, "embedded", false)
}

// loadParcelImages docker-load's the verified images archive of a parcel.
func loadParcelImages(manifest parcel.ParcelManifest, imagesTarPath, givenName string) error {
	core.LogInfo("Loading %d image(s) from the parcel (%s)...", len(manifest.Images), manifest.Platform)
	timed := core.TimeStep(givenName, "load parcel images")
	_, err := core.ExecCommand(nil, core.Virtualizer, "load", "-i", imagesTarPath)
	timed(err)
	if err != nil {
		return core.ToError("docker load failed: %w", err)
	}
	return nil
}

// verifyParcelWithSpace is parcel.VerifyParcel, which wants room for the
// images archive in the work folder, and a check of the room for them in
// Docker's storage. Nothing is extracted or loaded when either is short.
func verifyParcelWithSpace(parcelPath, givenName string) (parcel.ParcelManifest, string, error) {
	manifest, imagesTarPath, err := parcel.VerifyParcel(parcelPath, givenName)
	if err != nil {
		return manifest, imagesTarPath, err
	}
	if info, errStat := os.Stat(imagesTarPath); errStat == nil {
		if err := core.RequireImageSpace(givenName, "loading the images of the parcel", uint64(info.Size())); err != nil {
			os.Remove(imagesTarPath)
			return manifest, "", err
		}
	}
	return manifest, imagesTarPath, nil
}
