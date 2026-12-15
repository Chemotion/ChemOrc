package engine

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/compose"
)

// powerTestSetup configures WorkDir/Conf with a single instance
// "inst1" -> "inst1-123" inside a fresh temp dir with an accessAddress set.
// WorkDir/Conf are restored automatically via t.Cleanup (coreTestFixture).
func powerTestSetup(t *testing.T) {
	t.Helper()
	coretest.CoreTestFixture(t)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "name"), "inst1-123")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "accessAddress"), "http://localhost:4000")
}

// powerTestRecoverFatal runs f and, if it panics with a logFatal-raised
// *fatalError, converts that into a returned error. Any other panic value is
// re-raised, since that would indicate a real bug rather than a controlled
// abort.
func powerTestRecoverFatal(f func()) (ferr error) {
	defer func() {
		if r := recover(); r != nil {
			if fe := core.FatalToError(r); fe != nil {
				ferr = fe
			} else {
				panic(r)
			}
		}
	}()
	f()
	return
}

// --- IsInstancePingable ---

func TestIsInstancePingable_Success(t *testing.T) {
	origInstancePing := InstancePing
	defer func() { InstancePing = origInstancePing }()

	InstancePing = func(givenName string) string { return "200 OK" }

	ctx := context.WithValue(context.Background(), pingInstanceKey, "inst1")
	if err := IsInstancePingable(ctx); err != nil {
		t.Fatalf("expected no error on immediate 200 OK, got: %v", err)
	}
}

func TestIsInstancePingable_X509Error(t *testing.T) {
	origInstancePing := InstancePing
	defer func() { InstancePing = origInstancePing }()

	InstancePing = func(givenName string) string {
		return "Get \"https://x\": x509: certificate signed by unknown authority"
	}

	ctx := context.WithValue(context.Background(), pingInstanceKey, "inst1")
	err := IsInstancePingable(ctx)
	if err == nil {
		t.Fatalf("expected an error for x509 response")
	}
	if !strings.Contains(err.Error(), "certificate signed by unknown authority") {
		t.Errorf("unexpected error message: %v", err)
	}
}

func TestIsInstancePingable_PermanentErrors(t *testing.T) {
	origInstancePing := InstancePing
	defer func() { InstancePing = origInstancePing }()

	permanentResponses := []string{
		"unsupported protocol scheme \"\"",
		"dial tcp: lookup nosuchhost: no such host",
		"parse \"http://x:abc\": invalid port \":abc\" after host",
		"parse \"http://x\\x00\": net/url: invalid control character in URL",
	}

	for _, resp := range permanentResponses {
		InstancePing = func(givenName string) string { return resp }
		ctx := context.WithValue(context.Background(), pingInstanceKey, "inst1")
		err := IsInstancePingable(ctx)
		if err == nil {
			t.Fatalf("[%s] expected a permanent error", resp)
		}
		if !strings.Contains(err.Error(), "permanent error") {
			t.Errorf("[%s] expected error to mention 'permanent error', got: %v", resp, err)
		}
	}
}

func TestIsInstancePingable_RetriesThenSucceeds(t *testing.T) {
	origInstancePing := InstancePing
	origPingInterval := core.PingInterval
	defer func() { InstancePing = origInstancePing; core.PingInterval = origPingInterval }()

	core.PingInterval = 5 * time.Millisecond

	callCount := 0
	InstancePing = func(givenName string) string {
		callCount++
		if callCount < 3 {
			return "connection refused"
		}
		return "200 OK"
	}

	ctx, cancel := context.WithTimeout(context.WithValue(context.Background(), pingInstanceKey, "inst1"), 200*time.Millisecond)
	defer cancel()

	err := IsInstancePingable(ctx)
	if err != nil {
		t.Fatalf("expected eventual success after retries, got error: %v", err)
	}
	if callCount != 3 {
		t.Errorf("expected exactly 3 calls to InstancePing, got %d", callCount)
	}
}

func TestIsInstancePingable_ContextCancelled(t *testing.T) {
	origInstancePing := InstancePing
	origPingInterval := core.PingInterval
	defer func() { InstancePing = origInstancePing; core.PingInterval = origPingInterval }()

	// Interval far longer than the context timeout, so ctx.Done() always wins the select.
	core.PingInterval = 1 * time.Second

	InstancePing = func(givenName string) string { return "connection refused" }

	ctx, cancel := context.WithTimeout(context.WithValue(context.Background(), pingInstanceKey, "inst1"), 50*time.Millisecond)
	defer cancel()

	err := IsInstancePingable(ctx)
	if err == nil {
		t.Fatalf("expected an error when the context is cancelled")
	}
	if err != context.DeadlineExceeded {
		t.Errorf("expected context.DeadlineExceeded, got: %v", err)
	}
}

// --- InstanceStart / InstanceStop / InstanceRestart ---

func TestInstanceStart_Success(t *testing.T) {
	origCallVirtualizerDir := core.CallVirtualizerDir
	origExecCommand := core.ExecCommand
	origInstancePing := InstancePing
	origStartSpinner := core.StartSpinner
	defer func() {
		core.CallVirtualizerDir = origCallVirtualizerDir
		core.ExecCommand = origExecCommand
		InstancePing = origInstancePing
		core.StartSpinner = origStartSpinner
	}()

	powerTestSetup(t)
	core.StartSpinner = nil
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		return []byte(""), nil
	}
	InstancePing = func(givenName string) string { return "200 OK" }

	var capturedDir string
	var capturedArgs []string
	core.CallVirtualizerDir = func(dir string, args []string) error {
		capturedDir = dir
		capturedArgs = args
		return nil
	}

	InstanceStart("inst1")

	expectedDir := core.WorkDir.Join(core.InstancesWord, "inst1-123").String()
	if capturedDir != expectedDir {
		t.Errorf("expected CallVirtualizerDir dir %q, got %q", expectedDir, capturedDir)
	}
	joined := strings.Join(capturedArgs, " ")
	if !strings.Contains(joined, "compose up -d") {
		t.Errorf("expected argv to contain `compose up -d`, got: %s", joined)
	}

	// Directories that must be pre-created for the instance should now exist.
	pullinDir := core.WorkDir.Join(core.InstancesWord, "inst1-123", "shared", "pullin")
	if exists, _ := pullinDir.Exists(); !exists {
		t.Errorf("expected %s to be created", pullinDir.String())
	}
}

func TestInstanceStart_VirtualizerFails(t *testing.T) {
	origCallVirtualizerDir := core.CallVirtualizerDir
	origExecCommand := core.ExecCommand
	defer func() {
		core.CallVirtualizerDir = origCallVirtualizerDir
		core.ExecCommand = origExecCommand
	}()

	powerTestSetup(t)
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		return []byte(""), nil
	}
	core.CallVirtualizerDir = func(dir string, args []string) error { return coretest.ErrStubFailed }

	err := powerTestRecoverFatal(func() { InstanceStart("inst1") })
	if err == nil {
		t.Fatalf("expected a fatal error when the virtualizer call fails")
	}
	if !strings.Contains(err.Error(), "Could not start the instance") {
		t.Errorf("unexpected error message: %v", err)
	}
}

func TestInstanceStop_Success(t *testing.T) {
	origCallVirtualizerDir := core.CallVirtualizerDir
	origExecCommand := core.ExecCommand
	defer func() {
		core.CallVirtualizerDir = origCallVirtualizerDir
		core.ExecCommand = origExecCommand
	}()

	powerTestSetup(t)
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		return []byte(""), nil
	}

	var capturedArgs []string
	core.CallVirtualizerDir = func(dir string, args []string) error {
		capturedArgs = args
		return nil
	}

	InstanceStop("inst1")

	joined := strings.Join(capturedArgs, " ")
	if !strings.Contains(joined, "compose stop") {
		t.Errorf("expected argv to contain `compose stop`, got: %s", joined)
	}
}

func TestInstanceStop_VirtualizerFails(t *testing.T) {
	origCallVirtualizerDir := core.CallVirtualizerDir
	origExecCommand := core.ExecCommand
	defer func() {
		core.CallVirtualizerDir = origCallVirtualizerDir
		core.ExecCommand = origExecCommand
	}()

	powerTestSetup(t)
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		return []byte(""), nil
	}
	core.CallVirtualizerDir = func(dir string, args []string) error { return coretest.ErrStubFailed }

	err := powerTestRecoverFatal(func() { InstanceStop("inst1") })
	if err == nil {
		t.Fatalf("expected a fatal error when the virtualizer call fails")
	}
	if !strings.Contains(err.Error(), "Could not stop the instance") {
		t.Errorf("unexpected error message: %v", err)
	}
}

func TestInstanceRestart_Success(t *testing.T) {
	origCallVirtualizerDir := core.CallVirtualizerDir
	origExecCommand := core.ExecCommand
	origInstancePing := InstancePing
	origStartSpinner := core.StartSpinner
	defer func() {
		core.CallVirtualizerDir = origCallVirtualizerDir
		core.ExecCommand = origExecCommand
		InstancePing = origInstancePing
		core.StartSpinner = origStartSpinner
	}()

	powerTestSetup(t)
	core.StartSpinner = nil
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		return []byte(""), nil
	}
	InstancePing = func(givenName string) string { return "200 OK" }

	var calls []string
	core.CallVirtualizerDir = func(dir string, args []string) error {
		calls = append(calls, strings.Join(args, " "))
		return nil
	}

	InstanceRestart("inst1")

	if len(calls) != 2 {
		t.Fatalf("expected exactly 2 virtualizer calls (stop then start), got %d: %v", len(calls), calls)
	}
	if !strings.Contains(calls[0], "compose stop") {
		t.Errorf("expected the first call to be `compose stop`, got: %s", calls[0])
	}
	if !strings.Contains(calls[1], "compose up -d") {
		t.Errorf("expected the second call to be `compose up -d`, got: %s", calls[1])
	}
}

func TestInstanceRestart_StopFails(t *testing.T) {
	origCallVirtualizerDir := core.CallVirtualizerDir
	origExecCommand := core.ExecCommand
	defer func() {
		core.CallVirtualizerDir = origCallVirtualizerDir
		core.ExecCommand = origExecCommand
	}()

	powerTestSetup(t)
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		return []byte(""), nil
	}
	core.CallVirtualizerDir = func(dir string, args []string) error { return coretest.ErrStubFailed }

	err := powerTestRecoverFatal(func() { InstanceRestart("inst1") })
	if err == nil {
		t.Fatalf("expected a fatal error when the stop step fails")
	}
	if !strings.Contains(err.Error(), "Could not stop the instance") {
		t.Errorf("unexpected error message: %v", err)
	}
}

// When the startup check fails for a reason other than a timeout (here: the
// progress display can't start), the error must say what failed, not always
// report "timed out ... did not respond" and send users after a healthy
// instance.
func TestInstanceStartReportsRealPingError(t *testing.T) {
	origCall, origExec, origPing, origSpinner := core.CallVirtualizerDir, core.ExecCommand, InstancePing, core.StartSpinner
	t.Cleanup(func() {
		core.CallVirtualizerDir, core.ExecCommand, InstancePing, core.StartSpinner = origCall, origExec, origPing, origSpinner
	})
	powerTestSetup(t)
	core.ExecCommand = func(io.Reader, string, ...string) ([]byte, error) { return []byte(""), nil }
	core.CallVirtualizerDir = func(string, []string) error { return nil }
	InstancePing = func(string) string { return "200 OK" }
	core.StartSpinner = func(string, func(context.Context) error, context.Context) error {
		return errors.New("could not open TTY")
	}

	defer func() {
		r := recover()
		err := core.FatalToError(r)
		if err == nil {
			t.Fatalf("expected a startup failure, got %v", r)
		}
		if strings.Contains(err.Error(), "timed out") || !strings.Contains(err.Error(), "could not open TTY") {
			t.Errorf("failure message = %q, want the real cause, not a timeout", err.Error())
		}
	}()
	InstanceStart("inst1")
}

// `on` makes sure every service that should run is
// up. An instance with any container running counts as Up — after an
// interrupted start, or with the db a snapshot left running. `on` must then
// still take the normal path: rewrite the override and run plain
// `compose up -d`, which starts what isn't running and recreates only changed
// containers. `--no-recreate` would silently skip changes
// made while the instance was off (Traefik labels, for one).
func TestInstanceStart_AlreadyUpStartsRemainingServices(t *testing.T) {
	origCallVirtualizerDir, origExecCommand := core.CallVirtualizerDir, core.ExecCommand
	origInstancePing, origStartSpinner := InstancePing, core.StartSpinner
	defer func() {
		core.CallVirtualizerDir, core.ExecCommand = origCallVirtualizerDir, origExecCommand
		InstancePing, core.StartSpinner = origInstancePing, origStartSpinner
	}()
	powerTestSetup(t)
	core.StartSpinner = nil
	InstancePing = func(givenName string) string { return "200 OK" }
	instDir := core.WorkDir.Join(core.InstancesWord, "inst1-123")
	if err := os.MkdirAll(instDir.String(), 0755); err != nil {
		t.Fatal(err)
	}
	compose := "services:\n  eln:\n    image: complat/chemotion:eln-4.0.2\n  db:\n    image: complat/chemotion:db-4.0.1\n"
	if err := os.WriteFile(instDir.Join(core.ComposeFilename).String(), []byte(compose), 0644); err != nil {
		t.Fatal(err)
	}
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		return []byte("Up 5 minutes (healthy) inst1-123-eln-1\nCreated inst1-123-ketchersvc-1\n"), nil
	}
	var calls [][]string
	core.CallVirtualizerDir = func(dir string, args []string) error {
		calls = append(calls, args)
		return nil
	}

	InstanceStart("inst1")

	if len(calls) != 1 || strings.Join(calls[0], " ") != "compose up -d" {
		t.Errorf("want exactly `compose up -d` (no --no-recreate), got %v", calls)
	}
	if exists, _ := instDir.Join(core.OrcComposeFilename).Exists(); !exists {
		t.Errorf("the override must be rewritten on an already-Up instance too")
	}
}

// An ELN that migrates its database is not a failed start: when compose gave
// up on it (unhealthy), or it doesn't answer in time, the start waits until
// it is done and goes on. Another failure is reported at once.
func TestInstanceStartWaitsForAPreparingELN(t *testing.T) {
	origDir, origExec, origPing, origSpinner := core.CallVirtualizerDir, core.ExecCommand, InstancePing, core.StartSpinner
	origPhase, origPoll := compose.StartupPhase, core.ELNPreparePoll
	origExited, origDefault, origInterval := core.PingTimeoutExited, core.PingTimeoutDefault, core.PingInterval
	t.Cleanup(func() {
		core.CallVirtualizerDir, core.ExecCommand, InstancePing, core.StartSpinner = origDir, origExec, origPing, origSpinner
		compose.StartupPhase, core.ELNPreparePoll = origPhase, origPoll
		core.PingTimeoutExited, core.PingTimeoutDefault, core.PingInterval = origExited, origDefault, origInterval
	})
	powerTestSetup(t)
	core.StartSpinner = nil
	core.ELNPreparePoll, core.PingInterval = time.Millisecond, time.Millisecond
	core.PingTimeoutExited, core.PingTimeoutDefault = 20*time.Millisecond, 20*time.Millisecond
	core.ExecCommand = func(io.Reader, string, ...string) ([]byte, error) { return []byte(""), nil }

	ups, phases := 0, 0
	compose.StartupPhase = func(string, string) string {
		if phases == 0 {
			return ""
		}
		phases--
		return "migrating the database"
	}
	upError := func(output string) error {
		return &core.OpError{Op: "docker compose up", Output: output, Err: coretest.ErrStubFailed}
	}
	output := "dependency failed to start: container inst1-123-eln-1 is unhealthy"
	core.CallVirtualizerDir = func(_ string, args []string) error {
		if strings.Contains(strings.Join(args, " "), "up -d") {
			if ups++; ups == 1 && output != "" {
				return upError(output)
			}
		}
		return nil
	}
	InstancePing = func(string) string { return "200 OK" }

	phases = 5
	if err := powerTestRecoverFatal(func() { InstanceStart("inst1") }); err != nil || ups != 2 || phases != 0 {
		t.Errorf("unhealthy while preparing: err %v, %d ups, %d phases left", err, ups, phases)
	}

	// compose is content, the ELN answers only once it is done
	ups, phases, output = 0, 100, ""
	InstancePing = func(string) string {
		if phases > 0 {
			return "connection refused"
		}
		return "200 OK"
	}
	if err := powerTestRecoverFatal(func() { InstanceStart("inst1") }); err != nil || ups != 1 {
		t.Errorf("no answer while preparing: err %v, %d ups", err, ups)
	}

	// another reason is not waited for
	ups, phases, output = 0, 5, "port is already allocated"
	if err := powerTestRecoverFatal(func() { InstanceStart("inst1") }); err == nil || phases != 5 {
		t.Errorf("another failure: err %v, %d phases left", err, phases)
	}
}

// A console is not opened in an instance whose containers were only created
// or have stopped.
func TestDropIntoConsoleRefusesCreatedAndExited(t *testing.T) {
	origCallVirtualizerDir, origExecCommand := core.CallVirtualizerDir, core.ExecCommand
	defer func() { core.CallVirtualizerDir, core.ExecCommand = origCallVirtualizerDir, origExecCommand }()
	powerTestSetup(t)
	instDir := core.WorkDir.Join(core.InstancesWord, "inst1-123")
	if err := os.MkdirAll(instDir.String(), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(instDir.Join(core.ComposeFilename).String(), []byte("services:\n  eln:\n    image: complat/chemotion:eln-4.0.2\n"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"Created", "Exited (0) 1 minute ago"} {
		core.ExecCommand = func(io.Reader, string, ...string) ([]byte, error) {
			return []byte(state + " inst1-123-eln-1\n"), nil
		}
		called := false
		core.CallVirtualizerDir = func(string, []string) error { called = true; return nil }
		DropIntoConsole("inst1", "shell")
		if called {
			t.Errorf("a console was opened in an instance that is %q", state)
		}
	}
}
