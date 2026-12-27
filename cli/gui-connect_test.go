package cli

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// gui connect's background goroutines (tunnel monitor, health
// check) must be finished when the command returns: else they go on polling
// the dashboard. Nor are copies of the server's files left behind. The fake tunnel below serves a fake dashboard on the local
// port chemOrc forwards; no request may reach it after Execute returns.
func TestGuiConnectStopsBackgroundWorkOnReturn(t *testing.T) {
	stubOpenBrowser(t)
	teardown := testSetup(t)
	defer teardown()

	var requests atomic.Int64
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if strings.HasPrefix(r.URL.Path, "/api/workspace/file") {
			_, _ = w.Write([]byte(`{"content":"x"}`))
		}
	})
	var servers []*http.Server
	var mu sync.Mutex
	t.Cleanup(func() {
		mu.Lock()
		defer mu.Unlock()
		for _, s := range servers {
			_ = s.Close()
		}
	})

	origCmd := sshTunnelCommand
	t.Cleanup(func() { sshTunnelCommand = origCmd })
	arm, stop := interruptAfter(4 * time.Second)
	defer stop()
	sshTunnelCommand = func(name string, arg ...string) *exec.Cmd {
		for i, a := range arg {
			if a == "-L" && i+1 < len(arg) { // -L 127.0.0.1:<local>:127.0.0.1:<remote>
				local := strings.Split(arg[i+1], ":")[1]
				if ln, err := net.Listen("tcp", "127.0.0.1:"+local); err == nil {
					s := &http.Server{Handler: handler}
					mu.Lock()
					servers = append(servers, s)
					mu.Unlock()
					go func() { _ = s.Serve(ln) }()
				}
				arm()
				return exec.Command("sleep", "30") // the client leaves after a while
			}
		}
		return exec.Command("echo", "gui_state:\n    port: 38999\n    token: faketoken")
	}

	rootCmd.SetArgs([]string{"--quiet", "gui", "connect", "fakehost"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("gui connect: %v", err)
	}
	if requests.Load() == 0 {
		t.Fatal("test setup: the fake dashboard was never reached")
	}
	afterReturn := requests.Load()

	time.Sleep(3 * time.Second) // longer than the health check's interval (2 s)
	if late := requests.Load() - afterReturn; late > 0 {
		t.Errorf("%d requests to the dashboard after gui connect returned", late)
	}
	if left, _ := filepath.Glob("mirror.*"); len(left) != 0 {
		t.Errorf("copies of the server's files on the client: %v", left)
	}
}

// A client of a headless server needs no installation of its own: running
// `gui connect` must not make an identity key in the client's folder.
func TestGuiConnectMakesNoInstallationKey(t *testing.T) {
	stubOpenBrowser(t)
	teardown := testSetup(t)
	defer teardown()
	origCmd := sshTunnelCommand
	t.Cleanup(func() { sshTunnelCommand = origCmd })
	arm, stop := interruptAfter(1500 * time.Millisecond)
	defer stop()
	sshTunnelCommand = func(name string, arg ...string) *exec.Cmd {
		if slices.Contains(arg, "-L") {
			arm()
			return exec.Command("sleep", "30")
		}
		return exec.Command("echo", "gui_state:\n    port: 38999\n    token: faketoken")
	}
	_ = os.Remove(core.InstallationFilePath())
	rootCmd.SetArgs([]string{"--quiet", "gui", "connect", "fakehost"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("gui connect: %v", err)
	}
	if core.ExistingFile(core.InstallationFilePath()) {
		t.Errorf("gui connect made %s", core.InstallationFilePath())
	}
}

// TestGuiConnectResolvesRemoteSessionAndTunnels exercises `gui connect` end
// to end: it requires the server as a positional argument, and its SSH calls
// go through the mockable sshTunnelCommand var. The local port defaults to the
// resolved remote GUI port.
func TestGuiConnectResolvesRemoteSessionAndTunnels(t *testing.T) {
	opened := stubOpenBrowser(t)
	teardown := testSetup(t)
	defer teardown()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to allocate a free port for the test: %v", err)
	}
	freePort := ln.Addr().(*net.TCPAddr).Port
	ln.Close()

	origCmd := sshTunnelCommand
	defer func() { sshTunnelCommand = origCmd }()

	var sawTunnelArgs []string
	arm, stop := interruptAfter(1200 * time.Millisecond)
	defer stop()
	sshTunnelCommand = func(name string, arg ...string) *exec.Cmd {
		argsStr := strings.Join(arg, " ")
		if strings.Contains(argsStr, "-N") && strings.Contains(argsStr, "-L") {
			sawTunnelArgs = arg
			arm()
			return exec.Command("sleep", "30")
		}
		// The remote session-info lookup (~/.chemorc_state's gui_state section).
		return exec.Command("echo", fmt.Sprintf("gui_state:\n    port: %d\n    token: faketoken", freePort))
	}

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "gui", "connect", "fakehost"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("gui connect failed: %v", err)
		}
	})

	if want := fmt.Sprintf("http://127.0.0.1:%d/?token=code-for-faketoken", freePort); !opened.contains(want) {
		t.Errorf("expected the local port to default to the resolved remote GUI port %d, output was:\n%s", freePort, output)
	}
	found := false
	prefix := fmt.Sprintf("127.0.0.1:%d:127.0.0.1:%d", freePort, freePort)
	for _, a := range sawTunnelArgs {
		if strings.HasPrefix(a, prefix) {
			found = true
		}
	}
	if !found {
		t.Errorf("expected local==remote port %d in the tunnel args, got: %v", freePort, sawTunnelArgs)
	}
}

// TestGuiConnectSkipsSSHResolutionWhenAllFlagsGiven covers the "all flags
// given" branch (cli/gui-connect.go): when --remote-gui-port and --token
// are both explicitly provided, the SSH-based session-info lookup (`cat
// ~/.chemorc_state`) must be skipped entirely — only the tunnel's own SSH
// call should happen. Previously only the opposite (SSH-resolution) branch
// was tested (TestGuiConnectResolvesRemoteSessionAndTunnels, above). A real
// Execute() of `gui connect` lets Cobra merge a parent's PersistentFlags into
// the command's LocalFlags() cache for the rest of the test binary's run;
// TestCommandTreeSnapshot (tree_test.go, which runs after this file) passes
// with that cache in place.
func TestGuiConnectSkipsSSHResolutionWhenAllFlagsGiven(t *testing.T) {
	opened := stubOpenBrowser(t)
	teardown := testSetup(t)
	defer teardown()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to allocate a free port for the test: %v", err)
	}
	freePort := ln.Addr().(*net.TCPAddr).Port
	ln.Close()

	origCmd := sshTunnelCommand
	defer func() { sshTunnelCommand = origCmd }()

	resolutionCallSeen := false
	arm, stop := interruptAfter(1200 * time.Millisecond)
	defer stop()
	sshTunnelCommand = func(name string, arg ...string) *exec.Cmd {
		argsStr := strings.Join(arg, " ")
		if strings.Contains(argsStr, "-N") && strings.Contains(argsStr, "-L") {
			// The tunnel's own SSH call - expected, let it run briefly then exit.
			arm()
			return exec.Command("sleep", "30")
		}
		// Anything else here means the SSH-based session resolution ran,
		// which it must not when --remote-gui-port/--token are both given.
		resolutionCallSeen = true
		return exec.Command("echo", "should not have been called")
	}

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "gui", "connect", "fakehost",
			"--remote-gui-port", fmt.Sprintf("%d", freePort), "--token", "faketoken",
			"--local-port", fmt.Sprintf("%d", freePort)})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("gui connect failed: %v", err)
		}
	})

	if resolutionCallSeen {
		t.Errorf("expected the SSH-based session resolution to be skipped when --remote-gui-port/--token are both given")
	}
	if want := fmt.Sprintf("http://127.0.0.1:%d/?token=code-for-faketoken", freePort); !opened.contains(want) {
		t.Errorf("expected the explicitly-given port/token to be used, output was:\n%s", output)
	}
}
