package core

import (
	"errors"
	"testing"
)

// A message that ends with a full stop is joined to its cause by a colon
// alone.
func TestFatalErrorJoinsMessageAndCause(t *testing.T) {
	for msg, want := range map[string]string{
		"Could not stop lab.": "Could not stop lab: no reply",
		"Could not stop lab":  "Could not stop lab: no reply",
	} {
		if got := (&fatalError{msg: msg, err: errors.New("no reply")}).Error(); got != want {
			t.Errorf("%q: got %q, want %q", msg, got, want)
		}
	}
}
