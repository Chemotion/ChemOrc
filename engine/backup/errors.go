package backup

import (
	"errors"

	"github.com/Chemotion/chemOrc/core"
)

// The failures callers tell apart with errors.Is instead of reading their
// words.
var (
	// ErrNoRemotePlace: the backups of a kind have no remote place to work with.
	ErrNoRemotePlace = errors.New("no remote place")
	// ErrNoSuchSet: nothing at the remote place is named by the target.
	ErrNoSuchSet = errors.New("no such snapshot set at the remote place")
	// ErrSetAmbiguous: the target is the start of more than one set.
	ErrSetAmbiguous = errors.New("the target matches more than one snapshot set")
	// ErrSetIncomplete: the set is there, but a part of it is not.
	ErrSetIncomplete = errors.New("the snapshot set is not complete")
	// ErrAllInstancesUpkeep: a schedule or a prune for every instance at once
	// is not offered (core.AllInstancesUpkeep).
	ErrAllInstancesUpkeep = errors.New("not offered for all instances")
)

// AllInstancesUpkeepRefusal is the ErrAllInstancesUpkeep for what (a
// schedule, a prune); nil when it is offered.
func AllInstancesUpkeepRefusal(what string) error {
	if core.AllInstancesUpkeep {
		return nil
	}
	return markedError{core.ToSprintf("%s is set for each instance, not for all of them at once: use --name. "+
		"A schedule for all instances that is still there is turned off with `%s instance backup schedule --%s --snapshot disabled`, and the same for its other jobs",
		what, core.CommandForCLI, core.AllInstancesFlag), ErrAllInstancesUpkeep}
}

// markedError says a failure in its own words and is the sentinel mark.
type markedError struct {
	msg  string
	mark error
}

func (e markedError) Error() string        { return e.msg }
func (e markedError) Is(target error) bool { return target == e.mark }

// NoRemotePlaceError is an ErrNoRemotePlace naming the kind (snapshot or
// archive; "" for either) of givenName, and the command that sets a place.
func NoRemotePlaceError(givenName, kind string) error {
	if kind == "" {
		return markedError{core.ToError("%s has no remote place for its snapshots or archives (`instance settings backups`)", givenName).Error(), ErrNoRemotePlace}
	}
	return markedError{core.ToError("the %ss of %s have no remote place: set one first (`instance settings backups %ss set`)", kind, givenName, kind).Error(), ErrNoRemotePlace}
}
