package cli

import (
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

// runGuiConnectForwards runs `gui connect` against a fake ssh whose remote
// state file is state, and returns the -L forwards of the tunnel's ssh
// invocation (local:remote pairs) and the dashboard URL opened.
func runGuiConnectForwards(t *testing.T, state string, extraArgs ...string) (forwards []string, opened string) {
	t.Helper()
	browser := stubOpenBrowser(t)
	teardown := testSetup(t)
	defer teardown()

	var mu sync.Mutex
	orig := sshTunnelCommand
	t.Cleanup(func() { sshTunnelCommand = orig })
	arm, stop := interruptAfter(1500 * time.Millisecond)
	defer stop()
	sshTunnelCommand = func(name string, arg ...string) *exec.Cmd {
		for i, a := range arg {
			if a == "-L" && i+1 < len(arg) {
				mu.Lock()
				// 127.0.0.1:<local>:127.0.0.1:<remote>
				p := strings.Split(arg[i+1], ":")
				forwards = append(forwards, p[1]+":"+p[3])
				mu.Unlock()
			}
		}
		if len(forwards) > 0 {
			arm()
			return exec.Command("sleep", "30") // the client leaves after a while
		}
		return exec.Command("echo", state)
	}
	args := append([]string{"--quiet", "gui", "connect", "fakehost"}, extraArgs...)
	rootCmd.SetArgs(args)
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("gui connect: %v", err)
	}
	for _, u := range browser.urls() {
		if strings.Contains(u, "token=") {
			opened = u
		}
	}
	return forwards, opened
}

// The tunnel forwards the dashboard's port only, also when Dozzle runs on
// the remote host: the dashboard's server serves Dozzle (and Traefik's
// dashboard) under its own address.
func TestGuiConnectForwardsOnlyTheDashboard(t *testing.T) {
	for _, state := range []string{
		"gui_state:\n    port: 38999\n    token: faketoken\n",
		"gui_state:\n    port: 38999\n    token: faketoken\ndozzle_state:\n    port: 8090\n",
	} {
		forwards, opened := runGuiConnectForwards(t, state)
		if len(forwards) != 1 || !strings.HasSuffix(forwards[0], ":38999") {
			t.Errorf("forwards = %v, want only the dashboard's", forwards)
		}
		if strings.Contains(opened, "dozzle") {
			t.Errorf("dashboard URL %q names Dozzle", opened)
		}
	}
}

// The flag for a separate Dozzle forward is gone.
func TestGuiConnectHasNoDozzlePortFlag(t *testing.T) {
	if connectGuiCmd.Flags().Lookup("remote-dozzle-port") != nil {
		t.Error("gui connect still has --remote-dozzle-port")
	}
}

func TestSSHForwardArgsHoldEveryForward(t *testing.T) {
	got := strings.Join(sshForwardArgs("h", "", "", [2]int{1, 2}, [2]int{3, 4}), " ")
	if !strings.Contains(got, "-N -L 127.0.0.1:1:127.0.0.1:2 -L 127.0.0.1:3:127.0.0.1:4") || !strings.HasSuffix(got, "-- h") {
		t.Errorf("argv = %s", got)
	}
	if !strings.Contains(got, "-o ExitOnForwardFailure=yes") {
		t.Errorf("ssh goes on without its forward: %s", got)
	}
	if one := strings.Join(sshTunnelArgs("h", "u", "22", 5, 6), " "); !strings.Contains(one, "-L 127.0.0.1:5:127.0.0.1:6") {
		t.Errorf("single forward argv = %s", one)
	}
}

// The browser and the health probe get the tunnel's own address, 127.0.0.1,
// not "localhost", and the dashboard's Host and Origin checks accept it.
func TestGUIConnectAddressIsLoopbackLiteral(t *testing.T) {
	if got := guiConnectURL(4321, "tok"); got != "http://127.0.0.1:4321/?token=tok" {
		t.Errorf("url = %s", got)
	}
}
