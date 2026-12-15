package core

import (
	"errors"
	"testing"

	"github.com/chigopher/pathlib"
)

// coreTestFixture, captureLog, logLines, withTestHome and errStubFailed have
// exported twins in coretest, which the tests of core and its other
// subpackages use. core's own tests keep these copies: they cannot import
// coretest, which imports core.

// coreTestFixture points WorkDir at a fresh temp directory and Conf at a fresh
// SafeViper for the duration of a test, restoring both via t.Cleanup. Shared
// by tests that need nothing beyond a clean workspace + config; each caller
// layers its own additional setup (instance dirs, Conf entries, seam stubs)
// on top.
func coreTestFixture(t *testing.T) {
	t.Helper()
	origWorkDir := WorkDir
	origConf := Conf
	origCurrentInstance := CurrentInstance
	t.Cleanup(func() {
		WorkDir = origWorkDir
		Conf = origConf
		CurrentInstance = origCurrentInstance
	})
	WorkDir = *pathlib.NewPath(t.TempDir())
	Conf = NewSafeViper()
	// InstanceCreate sets CurrentInstance on a first run; a value left over
	// from an earlier test turns the next "first run" into a normal config
	// write on a missing file (an order-dependent panic).
	CurrentInstance = ""
}

// errStubFailed is what a stubbed CallVirtualizer/CallVirtualizerDir returns
// to fake a failed docker command.
var errStubFailed = errors.New("stubbed docker command failed: exit status 1")
