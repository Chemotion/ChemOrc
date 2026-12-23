package cli

import (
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
