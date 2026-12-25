package core

import (
	"errors"

	vercompare "github.com/hashicorp/go-version"
)

// ErrELNNewerThanShipped marks a refusal because a backup is of an ELN newer
// than the one this chemOrc ships.
var ErrELNNewerThanShipped = errors.New("ELN version newer than this " + NameCLI + " knows")

// newerThanShippedError is a refusal that reads as its own message and
// matches ErrELNNewerThanShipped with errors.Is.
type newerThanShippedError struct{ msg string }

func (e newerThanShippedError) Error() string        { return e.msg }
func (e newerThanShippedError) Is(target error) bool { return target == ErrELNNewerThanShipped }

// RefuseNewerELN refuses to make an instance from a backup of ELN version
// when it is newer than LatestForThisCLIRelease: a newer ELN can need keys
// this chemOrc doesn't carry over and refuse settings it writes.
func RefuseNewerELN(version string) error {
	if !ELNNewerThanShipped(version) {
		return nil
	}
	return newerThanShippedError{ToSprintf("the backup is of ELN %s, newer than ELN %s of this %s: it could lose keys and settings the newer ELN needs. Update %s first (`%s system maintain update`), then restore the backup. If there is no newer %s yet, name a compose file for ELN %s yourself (`--use <path or URL>`)", version, LatestForThisCLIRelease, NameCLI, NameCLI, CommandForCLI, NameCLI, version)}
}

// WarnNewerELN warns when image, the eln image of a compose file someone
// named, is newer than LatestForThisCLIRelease.
func WarnNewerELN(givenName, image string) {
	if version := ElnVersionFromImage(image); ELNNewerThanShipped(version) {
		LogWarn(nil, "%s gets ELN %s, newer than ELN %s of this %s, which may not know the keys and settings it needs. Better: update %s first (`%s system maintain update`).", givenName, version, LatestForThisCLIRelease, NameCLI, NameCLI, CommandForCLI)
	}
}

// RefuseOlderELN refuses to give the instance ELN version when that is older
// than the one it runs: its database is made for the newer one. Versions that
// can't be read are not compared.
func RefuseOlderELN(givenName, version string) error {
	runs := GetELNVersion(givenName)
	now, errNow := vercompare.NewVersion(runs)
	target, errTarget := vercompare.NewVersion(version)
	if errNow != nil || errTarget != nil || !target.Core().LessThan(now.Core()) {
		return nil
	}
	return ToError("%s runs ELN %s; an upgrade never goes back to an older one (ELN %s), which can't use its database. Update %s first if ELN %s came from a newer one; to go back, restore a snapshot of the older ELN (`%s instance backup restore`)", givenName, runs, version, NameCLI, runs, CommandForCLI)
}
