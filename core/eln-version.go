package core

import (
	"strings"

	vercompare "github.com/hashicorp/go-version"
)

// ELNBelowMinimum reports whether version is a readable ELN version older
// than MinimumELNVersion. An unreadable one (a custom image tag, "unknown",
// "") is not: chemOrc can't tell, so it doesn't refuse. A pre-release of the
// minimum ("4.0.0-rc1") counts as the minimum.
func ELNBelowMinimum(version string) bool {
	have, err := vercompare.NewVersion(version)
	if err != nil {
		return false
	}
	minimum, _ := vercompare.NewVersion(MinimumELNVersion)
	return have.Core().LessThan(minimum)
}

// ELNNewerThanShipped reports whether version is a readable ELN version newer
// than LatestForThisCLIRelease: one this chemOrc wasn't made for. An
// unreadable one is not, as in ELNBelowMinimum, and a pre-release of the
// shipped version counts as that version.
func ELNNewerThanShipped(version string) bool {
	have, err := vercompare.NewVersion(version)
	if err != nil {
		return false
	}
	shipped, _ := vercompare.NewVersion(LatestForThisCLIRelease)
	return have.Core().GreaterThan(shipped)
}

// ImageTag is the tag of an image reference: what follows the last ":" that
// comes after the last "/", so a registry's port isn't mistaken for it; a
// digest ("@sha256:...") is ignored. "" when the reference has no tag.
func ImageTag(image string) string {
	image, _, _ = strings.Cut(strings.TrimSpace(image), "@")
	colon := strings.LastIndex(image, ":")
	if colon == -1 || colon < strings.LastIndex(image, "/") {
		return ""
	}
	return image[colon+1:]
}

// ElnVersionFromImage is the one parser for the ELN version in an eln image
// reference: the tag (ImageTag) minus everything up to its first "-".
// "complat/chemotion:eln-4.0.2" and
// "my-registry:5000/org/chemotion:eln-4.0.2-rc1@sha256:…" give "4.0.2" and
// "4.0.2-rc1". A tag without "-" is returned whole; no tag gives "". Read
// the version from the eln image only: other services' tags differ.
func ElnVersionFromImage(image string) string {
	tag := ImageTag(image)
	if _, version, found := strings.Cut(tag, "-"); found {
		return version
	}
	return tag
}

// GetELNVersion is the ELN version of an instance's configured image, or
// "unknown".
func GetELNVersion(givenName string) string {
	if version := ElnVersionFromImage(Conf.GetString(JoinKey(InstancesWord, givenName, "image"))); version != "" {
		return version
	}
	return "unknown"
}
