package api

import (
	"errors"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/gorilla/websocket"
)

// standInConsole makes the console endpoint run script under sh instead of
// `docker compose exec`, for the length of the test.
func standInConsole(t *testing.T, script string) {
	t.Helper()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh to stand in for the console")
	}
	// the endpoint checks the instance's compose files before it starts
	// anything; the stand-in doesn't read them
	dir := core.WorkPath(core.InstancesWord, core.GetInternalName("testinst"))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, f := range core.InstanceComposeFiles {
		if err := os.WriteFile(filepath.Join(dir, f), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	orig := consoleCommand
	consoleCommand = func(dir string, _ []string) *exec.Cmd {
		cmd := exec.Command("sh", "-c", script)
		cmd.Dir = dir
		return cmd
	}
	t.Cleanup(func() { consoleCommand = orig })
}

func dialConsole(t *testing.T) *websocket.Conn {
	t.Helper()
	ts := httptest.NewServer(NewServer())
	t.Cleanup(ts.Close)
	dialer := websocket.Dialer{HandshakeTimeout: 5 * time.Second}
	conn, _, err := dialer.Dial(consoleTestWSURL(t, ts.URL, "/api/instances/testinst/console/ws"), nil)
	if err != nil {
		t.Fatalf("websocket dial failed: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

// readUntilClose reads the console until it closes and returns the close
// frame the server sent.
func readUntilClose(t *testing.T, conn *websocket.Conn) *websocket.CloseError {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	for {
		_, _, err := conn.ReadMessage()
		if err == nil {
			continue
		}
		if ce, ok := errors.AsType[*websocket.CloseError](err); ok {
			return ce
		}
		t.Fatalf("the console ended without a close frame: %v", err)
	}
}

// A console whose process ends (the user typed `exit`) closes normally, with
// the reason the dashboard answers with a fresh console.
func TestConsoleEndsNormallyWhenItsProcessExits(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	defer consoleSessions.Wait()
	standInConsole(t, "echo bye; exit 0")

	ce := readUntilClose(t, dialConsole(t))
	if ce.Code != websocket.CloseNormalClosure || ce.Text != consoleEndedReason {
		t.Errorf("close = %d %q, want %d %q", ce.Code, ce.Text, websocket.CloseNormalClosure, consoleEndedReason)
	}
}

// Shutting the dashboard down closes every open console as going away and
// waits for its process to be reaped.
func TestShutdownClosesOpenConsoles(t *testing.T) {
	if signal.Ignored(syscall.SIGHUP) || sighupBlocked() {
		// An ignored or blocked hang-up is inherited by the console's
		// process, which then ends only at the kill after the grace period.
		t.Skip("this process ignores or blocks SIGHUP; the hang-up cannot be observed")
	}
	teardown := apiTestSetup(t)
	defer teardown()
	defer consoleSessions.Wait()
	standInConsole(t, "echo ready; exec sleep 60")

	conn := dialConsole(t)
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	_, first, err := conn.ReadMessage()
	if err != nil || !strings.Contains(string(first), "ready") { // the process runs
		t.Fatalf("console output %q, %v; want ready", first, err)
	}

	start := time.Now()
	if n := closeConsoles(10 * time.Second); n != 1 {
		t.Fatalf("closeConsoles closed %d consoles, want 1", n)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("closing took %s; the process should end at the hang-up, not at the kill", took)
	}
	ce := readUntilClose(t, conn)
	if ce.Code != websocket.CloseGoingAway || ce.Text != consoleShutdownReason {
		t.Errorf("close = %d %q, want %d %q", ce.Code, ce.Text, websocket.CloseGoingAway, consoleShutdownReason)
	}
	liveConsolesMu.Lock()
	left := len(liveConsoles)
	liveConsolesMu.Unlock()
	if left != 0 {
		t.Errorf("%d consoles still registered after the shutdown", left)
	}
}

func TestCloseConsolesWithNoneOpen(t *testing.T) {
	if n := closeConsoles(time.Second); n != 0 {
		t.Errorf("closeConsoles = %d with no console open", n)
	}
}

// sighupBlocked says whether this process was started with SIGHUP blocked
// (Linux: the SigBlk mask of /proc/self/status), which a child inherits.
func sighupBlocked() bool {
	status, err := os.ReadFile("/proc/self/status")
	return err == nil && signalInMask(string(status), "SigBlk", 1)
}

// signalInMask says whether signal number sig is set in the mask field of
// a /proc status text.
func signalInMask(status, field string, sig uint) bool {
	for line := range strings.Lines(status) {
		if value, ok := strings.CutPrefix(line, field+":"); ok {
			mask, err := strconv.ParseUint(strings.TrimSpace(value), 16, 64)
			return err == nil && mask&(1<<(sig-1)) != 0
		}
	}
	return false
}

// A blocked hang-up is read from the process status.
func TestSignalInMask(t *testing.T) {
	status := "Name:\tx\nSigBlk:\t0000000000000001\nSigIgn:\t0000000000000000\n"
	if !signalInMask(status, "SigBlk", 1) || signalInMask(status, "SigIgn", 1) || signalInMask(status, "SigBlk", 2) {
		t.Error("misread the masks")
	}
}

// A browser that is gone without saying so (it answers no ping) ends the
// console and its process.
func TestConsoleEndsWhenTheBrowserIsSilent(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	origWait, origPing := consolePongWait, consolePingPeriod
	consolePongWait, consolePingPeriod = 300*time.Millisecond, 50*time.Millisecond
	defer func() { consolePongWait, consolePingPeriod = origWait, origPing }()
	defer consoleSessions.Wait()
	standInConsole(t, "exec sleep 60")
	conn := dialConsole(t)
	// reading answers the pings: the console stays
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	if _, _, err := conn.ReadMessage(); err == nil || websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseAbnormalClosure) {
		t.Fatalf("the console of an answering browser ended: %v", err)
	}
	// no more reading, no more answers
	deadline := time.Now().Add(10 * time.Second)
	for {
		liveConsolesMu.Lock()
		left := len(liveConsoles)
		liveConsolesMu.Unlock()
		if left == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the console of a silent browser stays")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
