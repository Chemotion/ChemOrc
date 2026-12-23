package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// `system instances` prints the list; in quiet mode it prints nothing and
// the list goes to the log, as for the other listings.
func TestSystemInstancesQuietWritesToTheLog(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	defer resetCommandFlagsRecursively(rootCmd)

	out := captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "instances"})
		if err := Execute(); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "testinst") {
		t.Errorf("the list lacks the instance:\n%s", out)
	}

	// the first run's write of the configuration pinned quiet=false in this
	// process's Conf (one command per process outside tests)
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), true)
	// the logger reads -q from the process's arguments
	origArgs := os.Args
	os.Args = []string{origArgs[0], "--quiet", "system", "instances"}
	defer func() { os.Args = origArgs }()
	out = captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "system", "instances"})
		if err := Execute(); err != nil {
			t.Fatal(err)
		}
	})
	if strings.Contains(out, "testinst") {
		t.Errorf("quiet mode printed the list:\n%s", out)
	}
	log, _ := os.ReadFile(core.LogPath(core.LogFilename))
	if !strings.Contains(string(log), "The following instances of") || !strings.Contains(string(log), "testinst") {
		t.Errorf("the list is not in the log:\n%s", log)
	}
}
