package core

import (
	"errors"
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
