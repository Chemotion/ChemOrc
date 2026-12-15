package core

import (
	"slices"
	"strings"

	vercompare "github.com/hashicorp/go-version"
)

// The platform (os/architecture) of the Docker engine and of its images. A
// parcel carries images of one platform; it is built for and used on an
// engine of that platform only.

// enginePlatformArgs asks the daemon which platform its containers run on,
// e.g. linux/amd64 (the server's, not the client's: on Docker Desktop they
// differ).
var enginePlatformArgs = []string{"version", "--format", EnginePlatformFormat}

// EnginePlatformArgs is the argv (after the virtualizer) that EnginePlatform
// runs, for tests that answer it through the exec seam.
func EnginePlatformArgs() []string { return slices.Clone(enginePlatformArgs) }

// ImagePlatformArgs is the argv (after the virtualizer) that ImagePlatform
// runs for image.
func ImagePlatformArgs(image string) []string {
	return []string{"image", "inspect", "--format", ImagePlatformFormat, image}
}

// PlatformValidate refuses a platform that is not one of SupportedPlatforms.
func PlatformValidate(platform string) error {
	if !slices.Contains(SupportedPlatforms, platform) {
		return ToError("%q is not a supported platform (supported: %s)", platform, strings.Join(SupportedPlatforms, ", "))
	}
	return nil
}

// EnginePlatform is the platform of the Docker engine (e.g. linux/amd64),
// read from the daemon. A platform chemOrc doesn't support is an error.
func EnginePlatform() (string, error) {
	out, err := ExecCommand(nil, Virtualizer, enginePlatformArgs...)
	if err != nil {
		return "", ToError("cannot ask %s for the platform of its engine (is it running?): %w", Virtualizer, err)
	}
	platform := strings.TrimSpace(string(out))
	if errValid := PlatformValidate(platform); errValid != nil {
		return "", ToError("the %s engine runs on a platform parcels can't be made for: %w", Virtualizer, errValid)
	}
	return platform, nil
}

// ImagePlatform is the platform of a local image (e.g. linux/amd64), from
// `docker image inspect`.
func ImagePlatform(image string) (string, error) {
	out, err := ExecCommand(nil, Virtualizer, ImagePlatformArgs(image)...)
	if err != nil {
		return "", ToError("cannot read the platform of the image %s: %w", image, err)
	}
	return strings.TrimSpace(string(out)), nil
}

// ImagePresent reports whether an image is in the local Docker cache.
func ImagePresent(image string) bool { return imagePresent(image) }

// savePlatformAPI is the Docker API version from which `docker save` can be
// told the platform to save.
var savePlatformAPI = vercompare.Must(vercompare.NewVersion("1.48"))

// SavesOnePlatform reports whether `docker save --platform` works here: the
// client and the engine both must know it. Without it, an engine with the
// containerd image store saves every platform of an image it has.
func SavesOnePlatform() bool {
	out, err := ExecCommand(nil, Virtualizer, "version", "--format", "{{.Client.APIVersion}} {{.Server.APIVersion}}")
	versions := strings.Fields(string(out))
	if err != nil || len(versions) != 2 {
		LogDebug("Can't tell the API version of %s: images are saved without naming the platform", Virtualizer)
		return false
	}
	for _, v := range versions {
		have, errVersion := vercompare.NewVersion(v)
		if errVersion != nil || have.LessThan(savePlatformAPI) {
			LogDebug("%s has API %s: images are saved without naming the platform (that needs %s)", Virtualizer, v, savePlatformAPI)
			return false
		}
	}
	return true
}
