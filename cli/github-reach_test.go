package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// `instance check status` says, in one line, that GitHub has not been
// reached for over a week; not when it has, nor in a quiet run, nor on an
// air-gapped installation.
func TestStatusReportsGitHubNotReached(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	key := func(k string) string { return core.JoinKey(core.StateWord, k) }
	run := func() string { return captureOutput(reportGitHubReach) }

	if out := run(); strings.Contains(out, "GitHub") {
		t.Errorf("said something with no failure:\n%s", out)
	}
	core.Conf.Set(key(core.GitHubReachedKey), time.Now().Add(-10*24*time.Hour))
	core.Conf.Set(key(core.GitHubFailingSinceKey), time.Now().Add(-time.Hour))
	if out := run(); strings.Count(out, "has not reached GitHub since") != 1 {
		t.Errorf("want exactly one line:\n%s", out)
	}
	core.Conf.Set(key("quiet"), true)
	if out := run(); strings.Contains(out, "GitHub") {
		t.Errorf("a quiet run printed it:\n%s", out)
	}
	core.Conf.Set(key("quiet"), false)
	core.Conf.Set(key("airgap"), true)
	if out := run(); strings.Contains(out, "GitHub") {
		t.Errorf("an air-gapped installation was warned:\n%s", out)
	}
}
