//go:build !windows

package cli

import (
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// Ending a local `gui connect` (Ctrl-C) leaves the headless server running:
// it must not call /api/shutdown on the remote dashboard.
func TestGuiConnectLeavingDoesNotShutTheServerDown(t *testing.T) {
	browser := stubOpenBrowser(t)
	teardown := testSetup(t)
	defer teardown()

	var shutdowns atomic.Int64
	var servers []*http.Server
	var mu sync.Mutex
	t.Cleanup(func() {
		mu.Lock()
		defer mu.Unlock()
		for _, s := range servers {
			_ = s.Close()
		}
	})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/shutdown" {
			shutdowns.Add(1)
		}
		_, _ = w.Write([]byte(`{"content":"x"}`))
	})
	origCmd := sshTunnelCommand
	t.Cleanup(func() { sshTunnelCommand = origCmd })
	sshTunnelCommand = func(name string, arg ...string) *exec.Cmd {
		for i, a := range arg {
			if a == "-L" && i+1 < len(arg) {
				local := strings.Split(arg[i+1], ":")[1]
				if ln, err := net.Listen("tcp", "127.0.0.1:"+local); err == nil {
					s := &http.Server{Handler: handler}
					mu.Lock()
					servers = append(servers, s)
					mu.Unlock()
					go func() { _ = s.Serve(ln) }()
				}
				return exec.Command("sleep", "30")
			}
		}
		return exec.Command("echo", "gui_state:\n    port: 38999\n    token: faketoken")
	}
	rootCmd.SetArgs([]string{"--quiet", "gui", "connect", "fakehost"})
	done := make(chan error, 1)
	go func() { done <- rootCmd.Execute() }()
	deadline := time.Now().Add(20 * time.Second)
	for len(browser.urls()) == 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if len(browser.urls()) == 0 {
		t.Fatal("gui connect never opened the dashboard")
	}
	time.Sleep(200 * time.Millisecond) // the signal handler is installed right after
	if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("gui connect: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("gui connect did not end after SIGINT")
	}
	if n := shutdowns.Load(); n != 0 {
		t.Errorf("the client asked the remote server to shut down (%d request(s))", n)
	}
}
