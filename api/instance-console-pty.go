package api

import (
	"fmt"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/creack/pty"
	"github.com/gomarten/marten"
	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin: func(r *http.Request) bool {
		return isOwnOrigin(r) // requestGuard already refused others
	},
}

// consoleCommand builds the console process; a variable so tests can run a
// stand-in instead of `docker compose exec`.
var consoleCommand = func(dir string, args []string) *exec.Cmd {
	cmd := exec.Command(core.Virtualizer, args...)
	cmd.Env = core.ComposeEnv() // args name the instance's compose files; keep chemOrc's own COMPOSE_FILE out
	cmd.Dir = dir
	return cmd
}

// consoleReapGrace is how long a console process gets to end after its
// hang-up before it is killed.
var consoleReapGrace = 5 * time.Second

// reapConsole closes the console's terminal, hangs up on its process and
// waits for it, killing it if it hasn't ended within consoleReapGrace. The
// explicit SIGHUP is needed: closing ptmx doesn't take effect while the
// output pump is still blocked reading it. (On Windows Signal fails and the
// kill after the grace period ends the process.)
func reapConsole(cmd *exec.Cmd, ptmx *os.File) {
	_ = ptmx.Close()
	_ = cmd.Process.Signal(syscall.SIGHUP)
	done := make(chan struct{})
	go func() {
		defer recoverToLog("console reaper")
		_ = cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(consoleReapGrace):
		_ = cmd.Process.Kill()
		<-done
	}
}

// consoleSessions counts the console websockets being served, so tests can
// wait for a handler to finish before they reset the globals it reads, and
// Shutdown can wait for the consoles it closed to be reaped.
var consoleSessions sync.WaitGroup

// The close reasons a console's websocket ends with. The dashboard starts a
// fresh console after consoleEndedReason (the user typed `exit`), not after
// a shutdown.
// Limits of a console's connection: a message from the browser (a paste) is
// at most consoleReadLimit bytes; a browser that takes nothing for
// consoleWriteWait, or answers no ping for consolePongWait (a closed laptop, a
// lost network), ends the console rather than keep its process for ever.
const (
	consoleReadLimit = 1 << 20
	consoleWriteWait = 30 * time.Second
	consoleMaxCells  = 2000 // columns or rows
)

// Variables for tests.
var (
	consolePongWait   = 90 * time.Second
	consolePingPeriod = 30 * time.Second
)

// keepConsoleAlive pings the browser until stop is closed, and ends the
// reading once it hasn't answered for consolePongWait.
func keepConsoleAlive(ws *websocket.Conn, stop <-chan struct{}) {
	_ = ws.SetReadDeadline(time.Now().Add(consolePongWait))
	ws.SetPongHandler(func(string) error { return ws.SetReadDeadline(time.Now().Add(consolePongWait)) })
	go func() {
		defer recoverToLog("console ping")
		tick := time.NewTicker(consolePingPeriod)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tick.C:
				if ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(consoleWriteWait)) != nil {
					return
				}
			}
		}
	}()
}

const (
	consoleEndedReason    = "console ended"
	consoleShutdownReason = "chemOrc is shutting down"
)

// liveConsoles are the console websockets being served. A hijacked
// connection is outside http.Server.Shutdown's reach, so Shutdown closes
// them through closeConsoles; that ends each handler's input loop, and the
// handler then reaps its process.
var (
	liveConsolesMu sync.Mutex
	liveConsoles   = map[*websocket.Conn]string{} // the instance and console type, for the log
)

func trackConsole(ws *websocket.Conn, what string) (untrack func()) {
	liveConsolesMu.Lock()
	liveConsoles[ws] = what
	liveConsolesMu.Unlock()
	return func() {
		liveConsolesMu.Lock()
		delete(liveConsoles, ws)
		liveConsolesMu.Unlock()
	}
}

// closeConsoles ends every console being served, telling the browser why,
// and waits up to wait for their processes to be reaped. It returns how
// many it closed.
func closeConsoles(wait time.Duration) int {
	liveConsolesMu.Lock()
	conns := make(map[*websocket.Conn]string, len(liveConsoles))
	maps.Copy(conns, liveConsoles)
	liveConsolesMu.Unlock()
	deadline := time.Now().Add(time.Second)
	for ws, what := range conns {
		core.ZLog.Info().Str("console", what).Msg("Closing the console: the dashboard is shutting down")
		_ = ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseGoingAway, consoleShutdownReason), deadline)
		_ = ws.Close()
	}
	if len(conns) == 0 {
		return 0
	}
	done := make(chan struct{})
	go func() {
		defer recoverToLog("console shutdown wait")
		consoleSessions.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(wait):
		core.ZLog.Warn().Dur("waited", wait).Msg("Consoles still ending after the dashboard shut down")
	}
	return len(conns)
}

func handleConsoleWebSocket(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	consoleType := c.Query("type") // e.g. "shell", "railsc", "psql"
	if consoleType == "" {
		consoleType = "shell"
	}
	// the type becomes the argument of `chemotion <type>` in the eln
	// container: only the consoles `instance maintain console` offers may run
	if core.ElementInSlice(consoleType, &core.ConsoleTypes) == -1 {
		return c.BadRequest(fmt.Sprintf("unknown console type %q (one of: %s)", consoleType, strings.Join(core.ConsoleTypes, ", ")))
	}

	consoleSessions.Add(1)
	defer consoleSessions.Done()
	ws, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return err
	}
	defer ws.Close()
	ws.SetReadLimit(consoleReadLimit)
	what := name + "/" + consoleType
	defer trackConsole(ws, what)()
	started := time.Now()
	core.ZLog.Info().Str("console", what).Msg("Console opened")
	defer func() {
		core.ZLog.Info().Str("console", what).Dur("open_for", time.Since(started)).Msg("Console closed")
	}()

	// Get instance dir and build compose command args
	internalName := core.GetInternalName(name)
	instanceDir := core.WorkPath(core.InstancesWord, internalName)

	cmdArgs, err := core.InstanceComposeArgs(instanceDir, []string{"compose", "exec", core.PrimaryService, "chemotion", consoleType})
	if err != nil {
		_ = ws.WriteMessage(websocket.TextMessage, []byte("\r\nFailed to start terminal: "+err.Error()+"\r\n"))
		return nil
	}

	// Execute command with PTY
	cmd := consoleCommand(instanceDir, cmdArgs)

	// Start the command with a pty
	ptmx, err := pty.Start(cmd)
	if err != nil {
		_ = ws.WriteMessage(websocket.TextMessage, []byte("\r\nFailed to start terminal: "+err.Error()+"\r\n"))
		return nil
	}
	// Whichever side ends first, the process must be waited for: an
	// un-waited `docker compose exec` stays behind as a zombie for the life
	// of the GUI server.
	defer reapConsole(cmd, ptmx)

	// Forward output from PTY to WebSocket. When the console process ends
	// (the user typed `exit`), close the websocket too, with a normal close
	// the dashboard answers with a fresh console: that ends the input loop
	// below, which would otherwise wait for the browser to hang up. (After a
	// shutdown or a hang-up the socket is already closed and this close
	// frame goes nowhere.)
	go func() {
		defer recoverToLog("pty reader")
		defer ws.Close()
		defer func() {
			_ = ws.WriteControl(websocket.CloseMessage,
				websocket.FormatCloseMessage(websocket.CloseNormalClosure, consoleEndedReason),
				time.Now().Add(time.Second))
		}()
		buf := make([]byte, 1024)
		for {
			n, err := ptmx.Read(buf)
			if err != nil {
				break
			}
			if n > 0 {
				_ = ws.SetWriteDeadline(time.Now().Add(consoleWriteWait))
				err = ws.WriteMessage(websocket.BinaryMessage, buf[:n])
				if err != nil {
					break
				}
			}
		}
	}()

	stop := make(chan struct{})
	defer close(stop)
	keepConsoleAlive(ws, stop)

	// Forward input from WebSocket to PTY
	for {
		mt, message, err := ws.ReadMessage()
		if err != nil {
			break
		}
		_ = ws.SetReadDeadline(time.Now().Add(consolePongWait))
		// typing in the console is user activity; the websocket is a single
		// request, so the activity middleware saw it only once, at connect
		recordActivity()
		if mt == websocket.TextMessage {
			msgStr := string(message)
			if after, ok := strings.CutPrefix(msgStr, "resize:"); ok {
				// Format: resize:cols,rows
				parts := strings.Split(after, ",")
				if len(parts) == 2 {
					var cols, rows uint16
					_, err1 := fmt.Sscanf(parts[0], "%d", &cols)
					_, err2 := fmt.Sscanf(parts[1], "%d", &rows)
					if err1 == nil && err2 == nil && cols > 0 && rows > 0 && cols <= consoleMaxCells && rows <= consoleMaxCells {
						_ = pty.Setsize(ptmx, &pty.Winsize{
							Cols: cols,
							Rows: rows,
						})
					}
				}
				continue
			}
			_, _ = ptmx.Write(message)
		} else if mt == websocket.BinaryMessage {
			_, _ = ptmx.Write(message)
		}
	}

	return nil
}
