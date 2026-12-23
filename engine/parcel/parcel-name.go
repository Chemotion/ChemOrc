package parcel

import (
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// ParcelFileName is the suggested name of a parcel file:
// <instance>-<ELN version>-<platform, / as ->-<YYYYMMDD-HHMMSS>.parcel.<format>,
// compressed if format is "". It names the parcel a browser downloads.
func ParcelFileName(instance, elnVersion, platform, format string, at time.Time) string {
	if format == "" {
		format = core.ParcelFormatGzip
	}
	return instance + "-" + elnVersion + "-" + strings.ReplaceAll(platform, "/", "-") + "-" + at.Format(core.FileStampLayout) + core.ParcelFileSuffix + format
}
