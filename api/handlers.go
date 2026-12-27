package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"runtime/debug"
	"slices"
	"sync"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/gomarten/marten"
)

func emailValidate(input string) error {
	return core.EmailValidate(input)
}

func passwordValidate(input string) error {
	return core.PasswordValidate(input)
}

func nameValidate(input string) error {
	return core.NameValidate(input)
}

// newInstanceNameValidate accepts a name a new instance may take:
// well-formed, not taken, not reserved (core.NewInstanceNameValidate). A
// reserved name's refusal is logged as a decision.
func newInstanceNameValidate(input string) error {
	if err := core.NewInstanceNameValidate(input); err != nil {
		_ = core.RefuseReservedName(input, "dashboard")
		return err
	}
	return nil
}

func instanceValidate(input string) error {
	return core.InstanceValidate(input)
}

func instanceUpValidate(input string) error {
	if err := instanceValidate(input); err != nil {
		return err
	}
	if status, up := engine.InstanceUpStatus(input); !up {
		return fmt.Errorf("instance %s is %s (must be Up)", input, status)
	}
	return nil
}

type flushingWriter struct {
	writer  io.Writer
	flusher http.Flusher
	text    core.TerminalTextWriter // colours and the like are for a terminal
	mu      sync.Mutex
	gone    bool // the client went away (a reload, a closed tab)
}

// Write sends p to the client and flushes. It never fails: once the client
// has gone, the rest of the output is dropped and the operation runs on.
// An error here would stop the copy of a docker command's output, and
// docker would die of the broken pipe (exit 255) half way through.
func (fw *flushingWriter) Write(p []byte) (int, error) {
	fw.mu.Lock()
	defer fw.mu.Unlock()
	if fw.gone {
		return len(p), nil
	}
	fw.text.W = fw.writer
	if _, err := fw.text.Write(p); err != nil {
		fw.gone = true
		core.ZLog.Info().Err(err).Msg("The dashboard stopped reading an operation's output (page reloaded or closed); the operation goes on, its output is in the log")
		return len(p), nil
	}
	if fw.flusher != nil {
		fw.flusher.Flush()
	}
	return len(p), nil
}

// dryRunPerRequest runs a request with ?dry-run=true as a dry run of its
// own (core.RunDry): core.DryRun is true for what the request runs, the
// operation gate's bookkeeping included, and stays false for the requests
// answered meanwhile (a status poll must see the real status). A server
// started with --dry-run runs every request dry anyway.
func dryRunPerRequest(next marten.Handler) marten.Handler {
	return func(c *marten.Ctx) error {
		if !c.QueryBool("dry-run") {
			return next(c)
		}
		var err error
		core.RunDry(func() { err = next(c) })
		return err
	}
}

// streamText starts an answer of plain text sent as it is written.
func streamText(c *marten.Ctx) *flushingWriter {
	c.Writer.Header().Set("Content-Type", "text/plain; charset=utf-8")
	c.Writer.Header().Set("Transfer-Encoding", "chunked")
	c.Writer.Header().Set("X-Content-Type-Options", "nosniff")
	c.Writer.WriteHeader(http.StatusOK)
	flusher, _ := c.Writer.(http.Flusher)
	return &flushingWriter{writer: c.Writer, flusher: flusher}
}

// startStreamWriter applies the shared setup for streamed docker output:
// chunked headers, a flushing writer, and routing of `name`'s virtualizer
// output into the response. Defer the returned cleanup.
func startStreamWriter(c *marten.Ctx, name string) (*flushingWriter, func()) {
	fw := streamText(c)
	core.InstanceOutputWriters.Store(name, fw)
	return fw, func() { core.InstanceOutputWriters.Delete(name) }
}

// runRecovered executes action, converting a panic into a returned error. A
// engine fatal comes back as itself, with its cause, so callers can errors.Is/As
// it; any other panic is a bug and is logged with its stack.
func runRecovered(action func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			if err = core.FatalToError(r); err == nil {
				err = errors.New(core.RedactSecrets(fmt.Sprint(r)))
				core.ZLog.Error().Err(err).Str("stack", string(debug.Stack())).Msg("recovered panic in an operation")
			}
		}
	}()
	return action()
}

// writeStreamResult terminates a streamed operation with the final JSON status line.
func writeStreamResult(fw *flushingWriter, err error, successMsg string, data ...map[string]any) {
	result := map[string]any{"status": "success", "message": successMsg}
	if errors.Is(err, core.ErrPullCancelled) {
		result = map[string]any{"status": "error", "cancelled": true, "message": core.RedactSecrets(err.Error())}
	} else if err != nil {
		result = map[string]any{"status": "error", "message": core.RedactSecrets(err.Error())}
	}
	for _, members := range data {
		maps.Copy(result, members)
	}
	line, _ := json.Marshal(result)
	_, _ = fw.Write(append([]byte("\n"), append(line, '\n')...))
}

// streamTarget is the key of the lock and the output stream of an
// operation on name: an instance's internal name, else a companion's name
// (core.Companions). An instance comes first: one with a companion's
// name (a takeover may bring one; new ones are refused) is still an
// instance, and its operations stream under its internal name.
func streamTarget(name string) string {
	if slices.Contains(core.AllInstances(), name) {
		if internal := core.GetInternalName(name); internal != "" {
			return internal
		}
	}
	if c := core.CompanionNamed(name); c != nil {
		return c.Name
	}
	return name
}

func streamVirtualizerAction(c *marten.Ctx, instanceName string, action func() error) error {
	return streamVirtualizerActionResult(c, instanceName, func() (string, error) {
		return "Action completed successfully", action()
	})
}

// streamVirtualizerActionResult is streamVirtualizerAction for an action
// that says what it did: the message of the closing status line is the one
// the action returns (used when it succeeds).
func streamVirtualizerActionResult(c *marten.Ctx, instanceName string, action func() (string, error)) error {
	return streamVirtualizerActionData(c, instanceName, func() (string, map[string]any, error) {
		message, err := action()
		return message, nil, err
	})
}

// streamVirtualizerActionData is streamVirtualizerActionResult for an action
// whose success carries more members for the status line.
func streamVirtualizerActionData(c *marten.Ctx, instanceName string, action func() (string, map[string]any, error)) error {
	targetName := streamTarget(instanceName)

	defer trackActiveOp()()

	fw, cleanup := startStreamWriter(c, targetName)
	defer cleanup()

	message := ""
	var data map[string]any
	err := runRecovered(func() (err error) {
		message, data, err = action()
		return err
	})
	if err != nil {
		c.Set(streamFailedKey, true)
		data = nil
	}
	writeStreamResult(fw, err, message, data)
	return nil
}

// bindOptional reads the JSON body into v. A body that is not there leaves v
// as it is (a client that sends none means the defaults); one that can't be
// read is an error, so a typo never turns into the defaults.
func bindOptional(c *marten.Ctx, v any) error {
	err := c.Bind(v)
	if bindErr, ok := errors.AsType[*marten.BindError](err); ok && bindErr.Message == "empty request body" {
		return nil
	}
	return err
}

// scheduleRefusal is why a schedule can't be set, "" when it can: scheduling
// not supported here, or the cron expression of a job that is on is bad.
func scheduleRefusal(s backup.BackupSchedule) string {
	if !core.Sched.Supported() {
		return "backup scheduling is not supported on this system"
	}
	type job struct {
		label, cron string
		on          bool
	}
	jobs := []job{
		{"snapshot", s.SnapshotCron, s.SnapshotEnabled},
		{"archive", s.ArchiveCron, s.ArchiveEnabled},
	}
	for _, place := range core.BackupPlaces {
		p := s.Prunes.Of(place)
		jobs = append(jobs, job{"prune of " + place, p.Cron, p.Enabled})
	}
	for _, j := range jobs {
		if !j.on {
			continue
		}
		if err := core.Sched.Validate(j.cron); err != nil {
			return fmt.Sprintf("invalid %s cron: %s", j.label, err)
		}
	}
	return ""
}
