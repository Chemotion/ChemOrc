//go:build !windows

package api

import (
	"errors"
	"net/http/httptest"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/gorilla/websocket"
)

// stubConsole replaces `docker compose exec ... chemotion <type>` with a
// shell script; the script prints its own pid first so a test can check the
// process is reaped (a zombie still answers signal 0, a reaped pid doesn't).
// The instance gets the compose files a console needs; the arguments each
// console is given are sent on the returned channel.
func stubConsole(t *testing.T, script string) chan []string {
	t.Helper()
	dir := core.JoinPath(core.WorkDir, core.InstancesWord, core.GetInternalName("testinst"))
	if err := core.MkdirAllDefault(dir); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{core.ComposeFilename, core.OrcComposeFilename} {
		if err := core.WriteFileDefault(core.JoinPath(dir, file), []byte("services: {}\n")); err != nil {
			t.Fatal(err)
		}
	}
	orig := consoleCommand
	t.Cleanup(func() { consoleCommand = orig })
	given := make(chan []string, 8)
	consoleCommand = func(_ string, args []string) *exec.Cmd {
		given <- args
		cmd := exec.Command("sh", "-c", "echo pid=$$; "+script)
		return cmd
	}
	return given
}

func dialStubConsole(t *testing.T) (*websocket.Conn, int) {
	t.Helper()
	ts := httptest.NewServer(NewServer())
	t.Cleanup(ts.Close)
	// runs after the conn.Close cleanup below: the handler then ends
	t.Cleanup(consoleSessions.Wait)
	dialer := websocket.Dialer{HandshakeTimeout: 5 * time.Second}
	conn, _, err := dialer.Dial(consoleTestWSURL(t, ts.URL, "/api/instances/testinst/console/ws"), nil)
	if err != nil {
		t.Fatalf("websocket dial failed: %v", err)
	}
	t.Cleanup(func() { conn.Close() })

	var out strings.Builder
	pidLine := regexp.MustCompile(`pid=(\d+)\r?\n`)
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	for !pidLine.MatchString(out.String()) {
		_, msg, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("reading the console's pid: %v (so far %q)", err, out.String())
		}
		out.Write(msg)
	}
	pid, _ := strconv.Atoi(pidLine.FindStringSubmatch(out.String())[1])
	return conn, pid
}

func waitReaped(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("console process %d was never waited for (zombie or still running)", pid)
}

// The browser closing the console must end and reap the process.
func TestConsoleProcessReapedWhenBrowserHangsUp(t *testing.T) {
	t.Cleanup(apiTestSetup(t)) // after dialStubConsole's cleanups
	given := stubConsole(t, "exec cat")

	conn, pid := dialStubConsole(t)
	// the console names the instance's compose files
	if args, want := <-given, "compose -f "+core.ComposeFilename+" -f "+core.OrcComposeFilename+" exec"; !strings.HasPrefix(strings.Join(args, " "), want) {
		t.Errorf("console args %q; want them to start with %q", args, want)
	}
	_ = conn.WriteControl(websocket.CloseMessage,
		websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
	conn.Close()
	waitReaped(t, pid)
}

// A console that ends on its own (`exit`) must be reaped and its websocket
// closed, without waiting for the browser to hang up.
func TestConsoleProcessReapedWhenItExits(t *testing.T) {
	t.Cleanup(apiTestSetup(t)) // after dialStubConsole's cleanups
	stubConsole(t, "exit 0")

	conn, pid := dialStubConsole(t)
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			var netErr interface{ Timeout() bool }
			if errors.As(err, &netErr) && netErr.Timeout() {
				t.Fatal("websocket still open after the console process ended")
			}
			break
		}
	}
	waitReaped(t, pid)
}

// A console that ignores the hang-up is killed after the grace period and
// still reaped.
func TestConsoleProcessKilledWhenItIgnoresHangUp(t *testing.T) {
	t.Cleanup(apiTestSetup(t)) // after dialStubConsole's cleanups
	stubConsole(t, "trap '' HUP; exec cat")
	origGrace := consoleReapGrace
	t.Cleanup(func() { consoleReapGrace = origGrace })
	consoleReapGrace = 100 * time.Millisecond

	conn, pid := dialStubConsole(t)
	conn.Close()
	waitReaped(t, pid)
}

// Typing in the console counts as activity for the idle shutdown.
func TestConsoleInputCountsAsActivity(t *testing.T) {
	t.Cleanup(apiTestSetup(t)) // after dialStubConsole's cleanups
	stubConsole(t, "exec cat")

	conn, _ := dialStubConsole(t)
	stale := time.Now().Add(-time.Hour)
	lastActivityLock.Lock()
	lastActivity = stale
	lastActivityLock.Unlock()

	if err := conn.WriteMessage(websocket.BinaryMessage, []byte("ls\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		lastActivityLock.Lock()
		moved := lastActivity.After(stale)
		lastActivityLock.Unlock()
		if moved {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("console input did not count as activity")
}
