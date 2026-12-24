package compose

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/spf13/viper"
)

// ParseCompose parses a compose file without pulling images
func ParseCompose(use string) (viper.Viper, error) {
	return parseComposeWithPull(use, false)
}

// ParseAndPullCompose parses a compose file and pulls images
func ParseAndPullCompose(use string) (viper.Viper, error) {
	return parseComposeWithPull(use, true)
}

// Dry-run safe: it reads the compose file, writes only a temp file it removes
// before returning, and its pull goes through the virtualizer seam, which
// logs instead of running under --dry-run.
func parseComposeWithPull(use string, pull bool) (compose viper.Viper, err error) {
	var (
		composeFilepath string
		isTemp          bool
	)
	if use == "embedded" {
		dest := core.JoinPath(".", core.ToSprintf("%s.%s", core.GetNewUniqueID(), core.ComposeFilename))
		content, err := config.GetEmbeddedCompose()
		if err != nil {
			return compose, core.Failure(err, "Failed to load embedded compose template.")
		}
		if err := os.WriteFile(dest, []byte(content), 0644); err == nil {
			composeFilepath = dest
			isTemp = true
		} else {
			return compose, core.Failure(err, "Failed to write embedded compose template to disk.")
		}
	} else if core.ExistingFile(use) {
		composeFilepath = use
	} else if _, err = url.ParseRequestURI(use); err == nil {
		var errDownload error
		composeFilepath, errDownload = core.DownloadFile(use, core.JoinPath(".", core.ToSprintf("%s.%s", core.GetNewUniqueID(), core.ComposeFilename)))
		if errDownload != nil {
			return compose, core.Failure(errDownload, "Failed to download compose file from %s", use)
		}
		isTemp = true
	} else {
		return compose, core.Failure(nil, "Failed: %s file not found.", use)
	}
	if isTemp {
		defer func() {
			if errRemove := os.Remove(composeFilepath); errRemove != nil {
				core.LogWarn(errRemove, "Failed to clean up temporary file: %s", composeFilepath)
			}
		}()
	}
	compose, err = core.ReadYAML(composeFilepath)
	if err != nil {
		return compose, core.Failure(err, "Failed to read the file: %s", compose.ConfigFileUsed())
	}
	var imagesNotFound []string
	if pull && core.Airgapped() {
		core.LogWarn(nil, "This installation is marked air-gapped (cli_state.airgap); refusing to pull images for %s - use `system maintain parcel import`/`upgrade` instead.", filepath.Base(composeFilepath))
		pull = false
	}
	if pull {
		core.LogInfo("Pulling images for the services in the compose file %s", filepath.Base(composeFilepath))
		timed := core.TimeStep("", "pull")
		errPull := core.CallVirtualizer([]string{"compose", "-f", composeFilepath, "pull"})
		timed(errPull)
		if errors.Is(errPull, core.ErrPullCancelled) {
			return compose, core.Stopped(errPull)
		}
		if err := errPull; err != nil {
			core.LogWarn(err, "Could not pull the images of the compose file %s; checking which are already on this host", filepath.Base(composeFilepath))
			services := core.GetSubHeadings(&compose, "services")
			for _, service := range services {
				if image := compose.GetString(core.JoinKey("services", service, "image")); image != "" {
					if core.CallVirtualizer([]string{"image", "inspect", image}) != nil {
						imagesNotFound = append(imagesNotFound, image)
					}
				}
			}
		}
	}
	if len(imagesNotFound) > 0 {
		return compose, core.Failure(core.ToError("the image %s is not on this host; please pull it by hand", imagesNotFound[0]), "Cannot use the compose file %s", filepath.Base(composeFilepath))
	}
	return compose, nil
}
