package engine

import (
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/rs/zerolog"
)

// containerMatchSetup registers an instance and stubs docker ps: it answers
// with psOut and records the argv.
func containerMatchSetup(t *testing.T, givenName, internalName, psOut string) *[][]string {
	t.Helper()
	coretest.CoreTestFixture(t)
	origZBoth, origExecDir := core.ZBoth, core.ExecCommandDir
	t.Cleanup(func() { core.ZBoth, core.ExecCommandDir = origZBoth, origExecDir })
	core.ZBoth = zerolog.New(io.Discard)
	core.Conf.Set(core.JoinKey(core.InstancesWord, givenName, "name"), internalName)
	calls := &[][]string{}
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		*calls = append(*calls, args)
		return []byte(psOut), nil
	}
	return calls
}

// A service is matched by its compose service label, exactly: `--filter
// name=db` also matched dbupgrade (a substring/regex match on names).
func TestGetColumnMatchesServiceByLabel(t *testing.T) {
	calls := containerMatchSetup(t, "inst1", "inst1-123", "inst1-123-db-1\n")
	core.GetColumn("inst1", "Names", core.ServiceDB)
	want := []string{"ps", "-a",
		"--filter", "label=" + core.LabelProject + "=inst1-123",
		"--filter", "label=" + core.LabelComposeService + "=" + core.ServiceDB,
		"--format", "{{.Names}}"}
	if len(*calls) != 1 || !slices.Equal((*calls)[0], want) {
		t.Errorf("argv = %q, want %q", *calls, want)
	}
	for _, a := range (*calls)[0] {
		if strings.HasPrefix(a, "name=") {
			t.Errorf("still filters by name: %q", a)
		}
	}
}

// InstanceStatus leaves out the dbupgrade service (a one-off that exits) by
// its service label, not by "dbupgrade" anywhere in the line: an instance
// whose name contains it must not lose every container and read "unknown".
func TestInstanceStatusSkipsDBUpgradeByService(t *testing.T) {
	for _, c := range []struct {
		givenName, internalName, psOut, want string
	}{
		{"dbupgrade", "dbupgrade-1a2b3c",
			"eln\tUp 2 minutes dbupgrade-1a2b3c-eln-1\ndb\tUp 2 minutes dbupgrade-1a2b3c-db-1\n" + core.ServiceDBUpgrade + "\tExited (0) 1 minute ago dbupgrade-1a2b3c-dbupgrade-1\n",
			core.StatusUp},
		{"plain", "plain-1a2b3c",
			"eln\tCreated plain-1a2b3c-eln-1\n" + core.ServiceDBUpgrade + "\tExited (0) 1 minute ago plain-1a2b3c-dbupgrade-1\n",
			core.StatusCreated},
		{"plain", "plain-1a2b3c",
			"eln\tExited (0) 1 minute ago plain-1a2b3c-eln-1\n",
			core.StatusExited},
	} {
		calls := containerMatchSetup(t, c.givenName, c.internalName, c.psOut)
		if got := core.InstanceStatus(c.givenName); got != c.want {
			t.Errorf("%s: status %q, want %q (ps said %q)", c.internalName, got, c.want, c.psOut)
		}
		if args := (*calls)[0]; args[len(args)-1] != `{{.Label "`+core.LabelComposeService+`"}}`+"\t{{.Status}} {{.Names}}" {
			t.Errorf("format = %q", args[len(args)-1])
		}
	}
}
