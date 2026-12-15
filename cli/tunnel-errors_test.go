package cli

import (
	"os/exec"
	"strings"
	"testing"
)

// What ssh and scp say about a failure is in the error, and so in the log.
func TestSSHFailuresCarryTheirReason(t *testing.T) {
	origSSH, origSCP := sshTunnelCommand, scpCommand
	t.Cleanup(func() { sshTunnelCommand, scpCommand = origSSH, origSCP })
	failing := func(string, ...string) *exec.Cmd {
		return exec.Command("sh", "-c", "echo 'ssh: Could not resolve hostname nohost' >&2; exit 255")
	}
	sshTunnelCommand, scpCommand = failing, failing
	_, errSSH := runSSHExec("nohost", "", "", "true")
	errSCP := scpToRemote("f", "nohost", "", "", "~/f")
	for _, err := range []error{errSSH, errSCP} {
		if err == nil || !strings.Contains(err.Error(), "exit status 255: ssh: Could not resolve hostname nohost") {
			t.Errorf("err = %v, want the reason", err)
		}
	}
}

func TestErrorTextKeepsTheEnd(t *testing.T) {
	var e errorText
	for range 500 {
		_, _ = e.Write([]byte("a long line of noise\n"))
	}
	_, _ = e.Write([]byte("the reason\n"))
	if len(e.tail) > errorTextLimit || !strings.HasSuffix(string(e.tail), "the reason\n") {
		t.Errorf("kept %d bytes, ending in %q", len(e.tail), e.tail[len(e.tail)-20:])
	}
	if e.explain(nil) != nil {
		t.Error("an error out of nothing")
	}
}
