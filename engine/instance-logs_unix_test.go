//go:build !windows

package engine

import (
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// A link in the ELN's shared/log (a folder the ELN container writes to) is
// not followed: its target, a file of the host, stays out of the dump that is
// sent to support.
func TestDumpInstanceLogsSkipsLinks(t *testing.T) {
	logTestFixture(t, "inst1", "inst1-123")
	logTestStubExecCommand(t, "web\tweb1\n", nil)
	secret := core.WorkPath("host-secret")
	if err := os.WriteFile(secret, []byte("HOSTSECRET"), 0o600); err != nil {
		t.Fatal(err)
	}
	logDir := core.JoinPath(core.WorkDir, core.InstancesWord, "inst1-123", "shared", "log")
	if err := core.MkdirAllDefault(logDir); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(core.JoinPath(logDir, "app.log"), []byte("fine")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, core.JoinPath(logDir, "planted.log")); err != nil {
		t.Fatal(err)
	}
	destFile := core.WorkPath("dump.tar.gz")
	if err := DumpInstanceLogs("inst1", destFile); err != nil {
		t.Fatal(err)
	}
	contents := logTestReadDump(t, destFile)
	if contents["eln/app.log"] != "fine" {
		t.Errorf("the regular file is missing: %v", keysOfLogTestMap(contents))
	}
	for name, content := range contents {
		if strings.Contains(content, "HOSTSECRET") || strings.Contains(name, "planted") {
			t.Errorf("the link was followed into %s", name)
		}
	}
}
