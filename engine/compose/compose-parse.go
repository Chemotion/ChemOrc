package compose

import (
	"errors"
	"net/url"
	"os"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/chigopher/pathlib"
	"github.com/spf13/viper"
)

// ParseCompose parses a compose file without pulling images
func ParseCompose(use string) viper.Viper {
	return parseComposeWithPull(use, false)
}

// ParseAndPullCompose parses a compose file and pulls images
func ParseAndPullCompose(use string) viper.Viper {
	return parseComposeWithPull(use, true)
}

// Dry-run safe: it reads the compose file, writes only a temp file it removes
// before returning, and its pull goes through the virtualizer seam, which
// logs instead of running under --dry-run.
func parseComposeWithPull(use string, pull bool) (compose viper.Viper) {
	var (
		composeFilepath pathlib.Path
		isTemp          bool
		err             error
	)
	if use == "embedded" {
		dest := pathlib.NewPath(".").Join(core.ToSprintf("%s.%s", core.GetNewUniqueID(), core.ComposeFilename))
		content, err := config.GetEmbeddedCompose()
		if err != nil {
			core.LogFatal(err, "Failed to load embedded compose template.")
		}
		if err := os.WriteFile(dest.String(), []byte(content), 0644); err == nil {
			composeFilepath = *dest
			isTemp = true
		} else {
			core.LogFatal(err, "Failed to write embedded compose template to disk.")
		}
	} else if core.ExistingFile(use) {
		composeFilepath = *pathlib.NewPath(use)
	} else if _, err = url.ParseRequestURI(use); err == nil {
		var errDownload error
		composeFilepath, errDownload = core.DownloadFile(use, pathlib.NewPath(".").Join(core.ToSprintf("%s.%s", core.GetNewUniqueID(), core.ComposeFilename)).String())
		if errDownload != nil {
			core.LogFatal(errDownload, "Failed to download compose file from %s", use)
		}
		isTemp = true
	} else {
		core.LogFatal(nil, "Failed: %s file not found.", use)
	}
	compose, err = core.ReadYAML(composeFilepath.String())
	if err != nil {
		core.LogFatal(err, "Failed to read the file: %s", compose.ConfigFileUsed())
	}
	var imagesNotFound []string
	if pull && core.Airgapped() {
		core.LogWarn(nil, "This installation is marked air-gapped (cli_state.airgap); refusing to pull images for %s - use `system maintain parcel import`/`upgrade` instead.", composeFilepath.Name())
		pull = false
	}
	if pull {
		core.LogInfo("Pulling images for the services in the compose file %s", composeFilepath.Name())
		timed := core.TimeStep("", "pull")
		errPull := core.CallVirtualizer([]string{"compose", "-f", composeFilepath.String(), "pull"})
		timed(errPull)
		if errors.Is(errPull, core.ErrPullCancelled) {
			if isTemp {
				_ = composeFilepath.Remove()
			}
			core.StopCancelled(errPull)
		}
		if err := errPull; err != nil {
			core.LogWarn(err, "Could not pull the images of the compose file %s; checking which are already on this host", composeFilepath.Name())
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
	if isTemp {
		if errRemove := composeFilepath.Remove(); errRemove != nil {
			core.LogWarn(errRemove, "Failed to clean up temporary file: %s", composeFilepath.String())
		}
	}
	if pull && len(imagesNotFound) > 0 {
		for _, image := range imagesNotFound {
			core.LogFatal(core.ToError("the image %s is not on this host; please pull it by hand", image), "Cannot use the compose file %s", composeFilepath.Name())
		}
	}
	return
}
