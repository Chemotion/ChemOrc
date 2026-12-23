package core

import (
	"errors"
	"testing"
)

// An unknown instance is an error, not a fatal: in a dashboard server a
// fatal ends the request (or the whole process), and the name came from a
// user.
func TestInternalNameUnknownInstanceIsAnError(t *testing.T) {
	origConf := Conf
	t.Cleanup(func() { Conf = origConf })
	Conf = NewSafeViper()

	// no instance at all
	if name, err := InternalName("ghost"); err == nil || name != "" {
		t.Errorf("no instances: %q, %v", name, err)
	}
	Conf.Set(JoinKey(InstancesWord, "real", "name"), "real-123")
	name, err := InternalName("real")
	if err != nil || name != "real-123" {
		t.Errorf("known instance: %q, %v", name, err)
	}
	// some instances, but not this one
	name, err = InternalName("ghost")
	if notFound, ok := errors.AsType[*InstanceNotFoundError](err); !ok || name != "" || notFound.InstanceName != "ghost" {
		t.Errorf("unknown instance: %q, %v", name, err)
	}
	if got := InternalNameOrEmpty("ghost"); got != "" {
		t.Errorf("InternalNameOrEmpty(ghost) = %q", got)
	}
	if got := InternalNameOrEmpty("real"); got != "real-123" {
		t.Errorf("InternalNameOrEmpty(real) = %q", got)
	}

	// the fatal variant is unchanged for code that runs inside a command
	func() {
		defer func() {
			if recover() == nil {
				t.Error("GetInternalName of an unknown instance no longer panics")
			}
		}()
		GetInternalName("ghost")
	}()
}
