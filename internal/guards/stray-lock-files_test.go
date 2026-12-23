package guards

import (
	"os/exec"
	"path"
	"strings"
	"testing"
)

// A test that runs without a configuration file can leave lock files in its
// package folder; none of them may be committed.
func TestNoLockFilesAreTracked(t *testing.T) {
	out, err := exec.Command("git", "-C", "../..", "ls-files").Output()
	if err != nil {
		t.Skipf("git is not available here: %v", err)
	}
	for _, file := range strings.Split(string(out), "\n") {
		name := path.Base(file)
		if strings.HasPrefix(name, ".") && strings.HasSuffix(name, ".lock") {
			t.Errorf("%s is a lock file under version control", file)
		}
	}
}
