package parcel

import (
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// ParcelFileName is the suggested name of a parcel file:
// <instance>-<ELN version>-<platform, / as ->-<YYYYMMDD-HHMMSS>.parcel.<format>,
// compressed if format is "". The one rule behind the dashboard's suggestion for the file to write.
func ParcelFileName(instance, elnVersion, platform, format string, at time.Time) string {
	if format == "" {
		format = core.ParcelFormatGzip
	}
	return instance + "-" + elnVersion + "-" + strings.ReplaceAll(platform, "/", "-") + "-" + at.Format(core.FileStampLayout) + core.ParcelFileSuffix + format
}

// SuggestParcelForRequest is the suggested parcel file name for the parcel
// request at requestPath (its instance, target ELN version and platform) and
// that name in the request's own folder.
func SuggestParcelForRequest(requestPath string, at time.Time) (name, path string, err error) {
	req, err := ReadParcelRequest(requestPath)
	if err != nil {
		return "", "", err
	}
	name = ParcelFileName(req.Instance, req.TargetElnVersion, req.Platform, req.Format, at)
	path = filepath.Join(filepath.Dir(requestPath), name)
	core.ZLog.Debug().Str("request", requestPath).Str("suggested", path).Msg("Suggested a parcel file name from the parcel request")
	return name, path, nil
}

// SuggestParcelForInstance is the suggested parcel file name for a parcel of
// an instance: the instance, the ELN version it runs and the engine's
// platform.
func SuggestParcelForInstance(givenName string, at time.Time) (string, error) {
	if !slices.Contains(core.AllInstances(), givenName) {
		return "", core.ToError("there is no instance named %q", givenName)
	}
	platform, err := core.EnginePlatform()
	if err != nil {
		return "", err
	}
	name := ParcelFileName(givenName, core.GetELNVersion(givenName), platform, "", at)
	core.ZLog.Debug().Str("instance", givenName).Str("suggested", name).Msg("Suggested a parcel file name for the instance")
	return name, nil
}
