package core

import (
	"strings"
	"testing"
)

// Under `go test` the real exec seam refuses, before running anything,
// to make, remove or (dis)connect a Docker network: a test that gets past
// the stubs fails instead of leaving networks on the developer's machine.
// Looking at networks is still allowed.
func TestExecRefusesRealNetworkChangesInTests(t *testing.T) {
	for _, args := range [][]string{
		{"network", "create", "chemorc-test-should-not-exist"},
		{"network", "rm", "chemorc-test-should-not-exist"},
		{"network", "connect", "n", "c"},
	} {
		func() {
			defer func() {
				if r := recover(); r == nil || !strings.Contains(r.(string), "stub core.ExecCommand") {
					t.Errorf("%q: recovered %v, want a refusal", args, r)
				}
			}()
			_, _ = ExecCommandDir(t.TempDir(), nil, Virtualizer, args...)
		}()
	}
	if changesNetworks([]string{"network", "ls"}) || changesNetworks([]string{"network", "inspect", "x"}) || changesNetworks([]string{"volume", "rm", "x"}) {
		t.Error("a query or a non-network command counts as a network change")
	}
}
