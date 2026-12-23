package core

import (
	"bytes"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
)

// A dry run is either the whole process's (--dry-run, cli_state.dry-run in
// Conf) or one operation's: the dashboard runs a request with ?dry-run=true
// dry while it answers other requests for real at the same time. The
// operation's dry run belongs to the goroutine that runs it (RunDry), so
// DryRun answers per goroutine and no core function needs a parameter for
// it. A goroutine an operation starts runs dry with it only when started
// with Go.
var (
	dryMu             sync.RWMutex
	dryGoroutines     = map[uint64]int{} // goroutine id -> how many RunDry are running on it
	dryGoroutineCount atomic.Int64
)

// RunDry runs fn as a dry run on the calling goroutine: DryRun reports true
// to everything fn runs there (and on goroutines it starts with Go), and is
// unchanged everywhere else.
func RunDry(fn func()) {
	id := goroutineID()
	dryMu.Lock()
	dryGoroutines[id]++
	dryMu.Unlock()
	dryGoroutineCount.Add(1)
	defer func() {
		dryMu.Lock()
		if dryGoroutines[id]--; dryGoroutines[id] <= 0 {
			delete(dryGoroutines, id)
		}
		dryMu.Unlock()
		dryGoroutineCount.Add(-1)
	}()
	fn()
}

// Go runs fn on a new goroutine, dry when the calling goroutine runs dry.
// Code that an operation runs on a goroutine of its own starts it with Go,
// so that a dry run of the operation stays dry there too.
func Go(fn func()) {
	if runsDry() {
		go RunDry(fn)
		return
	}
	go fn()
}

// runsDry reports whether the calling goroutine runs inside RunDry.
func runsDry() bool {
	if dryGoroutineCount.Load() == 0 {
		return false // no operation runs dry: skip reading the stack
	}
	id := goroutineID()
	dryMu.RLock()
	defer dryMu.RUnlock()
	return dryGoroutines[id] > 0
}

// goroutineID is readGoroutineID, as a variable so that a test can make the
// id unreadable. It is the calling goroutine's id, read from the first line of
// its stack trace ("goroutine 18 [running]:"), which has had that form
// since Go 1. Go has no other way to name the goroutine that runs. It is 0
// if the line cannot be read; then every goroutine reads 0, and a RunDry
// makes all of them dry, as --dry-run would: never fewer than it should.
var goroutineID = readGoroutineID

func readGoroutineID() uint64 {
	var buf [64]byte
	line := bytes.TrimPrefix(buf[:runtime.Stack(buf[:], false)], []byte("goroutine "))
	if end := bytes.IndexByte(line, ' '); end > 0 {
		if id, err := strconv.ParseUint(string(line[:end]), 10, 64); err == nil {
			return id
		}
	}
	return 0
}

// DryRun reports whether the caller runs in dry-run mode: commands and
// destructive filesystem/config changes are logged instead of executed. All
// execution seams (CallVirtualizerDir, ExecCommandDir) and destructive
// operations must consult this. It is true for the whole process under
// --dry-run, and inside RunDry for the operation that runs dry.
func DryRun() bool {
	return Conf.GetBool(JoinKey(StateWord, "dry-run")) || runsDry()
}

// DoneMessage is the message that reports the outcome of a change: done
// says it happened. Under a dry run nothing happened, so it is would
// instead, behind the dry-run marker ("[DRY-RUN] Would " + would). Both are
// formatted with args. An empty would (for a change whose own dry-run line
// was printed already) gives no message: ok is false.
func DoneMessage(done, would string, args ...any) (msg string, ok bool) {
	if !DryRun() {
		return sprintfIfArgs(done, args), true
	}
	if would == "" {
		return "", false
	}
	return sprintfIfArgs("[DRY-RUN] Would "+would, args), true
}

// LogDone logs the outcome of a change at info (see DoneMessage), to the log
// file and the interface as LogInfo does.
func LogDone(done, would string, args ...any) {
	if msg, ok := DoneMessage(done, would, args...); ok {
		LogInfo("%s", msg)
	}
}

// ShowDone is LogDone for the command line: the line goes to the terminal
// as well as to the log file.
func ShowDone(done, would string, args ...any) {
	if msg, ok := DoneMessage(done, would, args...); ok {
		ZBoth.Info().Msg(msg)
	}
}
