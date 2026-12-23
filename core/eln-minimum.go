package core

import (
	"errors"
	"slices"
)

// ErrELNBelowMinimum marks a refusal because an ELN (an instance's, or the
// one a compose file installs) is older than MinimumELNVersion.
var ErrELNBelowMinimum = errors.New("ELN version below the minimum")

// belowMinimumError is a refusal that reads as its own message and matches
// ErrELNBelowMinimum with errors.Is.
type belowMinimumError struct{ msg string }

func (e belowMinimumError) Error() string        { return e.msg }
func (e belowMinimumError) Is(target error) bool { return target == ErrELNBelowMinimum }

// refuseImageBelowMinimum refuses to install image, the eln image of a
// compose file, when its ELN is older than MinimumELNVersion; action names
// what was attempted ("create an instance with").
func RefuseImageBelowMinimum(image, action string) error {
	version := ElnVersionFromImage(image)
	if ELNBelowMinimum(version) {
		return belowMinimumError{ToSprintf("cannot %s ELN %s (%s): %s installs ELN %s and newer only", action, version, image, NameCLI, MinimumELNVersion)}
	}
	if version == "" {
		ZLog.Debug().Msgf("The ELN version of %s can't be read from its tag; allowing it", image)
	}
	return nil
}

// RefuseBelowMinimumELN is the guard for actions on an existing instance:
// an instance whose eln image is older than
// MinimumELNVersion may only be upgraded, stopped, backed up, listed or
// removed; the CLI (cli/eln-guard.go) and the API (api/eln-guard.go) call
// this before anything else. It returns the refusal, telling the user how
// to upgrade, or nil: also when the version can't be read from the image
// (a custom tag), which is logged at debug level.
func RefuseBelowMinimumELN(givenName string) error {
	image := Conf.GetString(JoinKey(InstancesWord, givenName, "image"))
	version := ElnVersionFromImage(image)
	if ELNBelowMinimum(version) {
		return belowMinimumError{ToSprintf("%s runs ELN %s; %s manages ELN %s and newer only. Upgrade it first: `%s instance upgrade -i %s` (in the dashboard: Upgrade). Until then it can only be upgraded, turned off, backed up or removed", givenName, version, NameCLI, MinimumELNVersion, CommandForCLI, givenName)}
	}
	if version == "" && image != "" {
		ZLog.Debug().Msgf("The ELN version of %s can't be read from its image %s; allowing the action", givenName, image)
	}
	return nil
}

// InstancesBelowMinimumELN lists, sorted, the instances whose eln image is
// older than MinimumELNVersion: they must be upgraded.
func InstancesBelowMinimumELN() (names []string) {
	for _, givenName := range AllInstances() {
		if ELNBelowMinimum(GetELNVersion(givenName)) {
			names = append(names, givenName)
		}
	}
	slices.Sort(names)
	return
}
