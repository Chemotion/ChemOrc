package compose

import (
	"errors"
	"io"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

const (
	topHead      = "UID   PID   PPID  C  STIME TTY  TIME     CMD\nroot  10  1  0  20:15  ?  00:00:00  /tini -- /embed/run.sh\n"
	topMigrating = topHead + "root 20 10 0 20:15 ? 00:00:00 make all-eln\nroot 30 20 0 20:15 ? 00:00:01 ruby /usr/bin/bundle exec dotenv rake db:migrate\n"
	topAssets    = topHead + "root 20 10 0 20:15 ? 00:00:00 make all-eln\nroot 30 20 0 20:15 ? 00:00:01 ruby bin/rake assets:precompile\n"
	topWorker    = topHead + "root 20 10 0 20:15 ? 00:00:00 make all-worker\nroot 30 20 0 20:15 ? 00:00:00 bash ./scripts/waiteln.sh\n"
	topOther     = topHead + "root 20 10 0 20:15 ? 00:00:00 make all-eln\nroot 30 20 0 20:15 ? 00:00:00 bash ./scripts/permissions.sh\n"
	topRunning   = topHead + "root 20 10 0 20:15 ? 00:00:00 puma 6.4 (tcp://0.0.0.0:4000) [app]\n"
)

// startupDocker answers the Docker calls of StartupPhase and serviceStates.
func startupDocker(t *testing.T, restarts, processes, status string, errTop error) {
	t.Helper()
	orig := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = orig })
	clear(lastPreparing)
	core.ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
		switch args[0] {
		case "ps":
			if args[1] == "-q" {
				return []byte("c0ffee\n"), nil
			}
			return []byte(status), nil
		case "inspect":
			return []byte(restarts + " running unhealthy\n"), nil
		case "top":
			return []byte(processes), errTop
		}
		t.Errorf("unexpected docker %q", args)
		return nil, nil
	}
}

func TestStartupPhase(t *testing.T) {
	imagesInstance(t, false)
	for _, c := range []struct {
		name, service, restarts, processes string
		errTop                             error
		want                               string
	}{
		{"migrating", "eln", "0", topMigrating, nil, "migrating the database"},
		{"assets", "eln", "0", topAssets, nil, "compiling the assets"},
		{"another step", "eln", "0", topOther, nil, "preparing its start"},
		{"worker waits", "worker", "0", topWorker, nil, "waiting for the ELN"},
		{"its program runs", "eln", "0", topRunning, nil, ""},
		{"restarted by Docker", "eln", "3", topMigrating, nil, ""},
		{"docker can't tell", "eln", "0", "", errors.New("no such container"), ""},
		{"a service without such a start", "spectra", "0", topMigrating, nil, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			startupDocker(t, c.restarts, c.processes, "", c.errTop)
			if got := StartupPhase("img", c.service); got != c.want {
				t.Errorf("phase %q, want %q", got, c.want)
			}
		})
	}
}

// After its preparation the program needs a moment until it answers: that
// still counts as starting, but not for ever, not once it answers, and not
// for a container that was never seen preparing or has stopped.
func TestStartupPhaseBooting(t *testing.T) {
	imagesInstance(t, false)
	startupDocker(t, "0", "", "", nil)
	state, processes := "0 running unhealthy\n", topMigrating
	core.ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
		switch args[0] {
		case "ps":
			return []byte("c0ffee\n"), nil
		case "inspect":
			return []byte(state), nil
		}
		return []byte(processes), nil
	}
	orig := core.ELNBootLimit
	t.Cleanup(func() { core.ELNBootLimit = orig })
	// ask answers after the container was seen migrating (or not)
	ask := func(migrated bool, then string, limit time.Duration) string {
		clear(lastPreparing)
		core.ELNBootLimit = limit
		if migrated {
			state, processes = "0 running unhealthy\n", topMigrating
			if got := StartupPhase("img", "eln"); got != "migrating the database" {
				t.Fatalf("phase %q while migrating", got)
			}
		}
		state, processes = then, topRunning
		return StartupPhase("img", "eln")
	}
	for _, c := range []struct {
		name     string
		migrated bool
		state    string
		limit    time.Duration
		want     string
	}{
		{"boots", true, "0 running unhealthy\n", time.Hour, startupBooting},
		{"boots within the start period", true, "0 running starting\n", time.Hour, startupBooting},
		{"answers", true, "0 running healthy\n", time.Hour, ""},
		{"no health check", true, "0 running \n", time.Hour, ""},
		{"never answers", true, "0 running unhealthy\n", 0, ""},
		{"stopped", true, "0 exited unhealthy\n", time.Hour, ""},
		{"restarted by Docker", true, "1 running starting\n", time.Hour, ""},
		{"not seen preparing", false, "0 running unhealthy\n", time.Hour, ""},
	} {
		if got := ask(c.migrated, c.state, c.limit); got != c.want {
			t.Errorf("%s: phase %q, want %q", c.name, got, c.want)
		}
	}
}

// "unhealthy" counts as "starting" while the container prepares its start,
// and stays what it is otherwise.
func TestServiceStatesWhilePreparing(t *testing.T) {
	imagesInstance(t, false)
	status := "eln\trunning\tUp 25 minutes (unhealthy)\nspectra\trunning\tUp 25 minutes (unhealthy)\n"
	for processes, want := range map[string]string{topMigrating: "starting", topRunning: "unhealthy"} {
		startupDocker(t, "0", processes, status, nil)
		states, err := serviceStates("img")
		if err != nil || states["eln"].Health != want || states["spectra"].Health != "unhealthy" {
			t.Errorf("states %+v (%v), want eln %s", states, err, want)
		}
	}
}

// stubStartupPhase answers the phases in turn, then "".
func stubStartupPhase(t *testing.T, phases ...string) {
	t.Helper()
	origPhase, origPoll, origLimit := StartupPhase, core.ELNPreparePoll, core.ELNPrepareLimit
	t.Cleanup(func() {
		StartupPhase, core.ELNPreparePoll, core.ELNPrepareLimit = origPhase, origPoll, origLimit
	})
	core.ELNPreparePoll = time.Millisecond
	StartupPhase = func(string, string) string {
		if len(phases) == 0 {
			return ""
		}
		p := phases[0]
		phases = phases[1:]
		return p
	}
}

func TestWaitWhilePreparing(t *testing.T) {
	stubStartupPhase(t)
	if WaitWhilePreparing("img") {
		t.Error("waited for an ELN that does not prepare")
	}
	stubStartupPhase(t, "migrating the database", "migrating the database", "compiling the assets")
	if !WaitWhilePreparing("img") {
		t.Error("did not wait")
	}
	// never done: given up after the limit
	stubStartupPhase(t)
	StartupPhase = func(string, string) string { return "migrating the database" }
	core.ELNPrepareLimit = 20 * time.Millisecond
	if WaitWhilePreparing("img") {
		t.Error("an ELN that never gets done counts as done")
	}
}

// A new ELN image that needs longer than the wait for a service, because it
// migrates the database, is waited for.
func TestChangeServiceVersionWaitsForAPreparingELN(t *testing.T) {
	f := newChangeFixture(t)
	var phases atomic.Int32
	phases.Store(30)
	stubStartupPhase(t)
	StartupPhase = func(string, string) string {
		if phases.Load() == 0 {
			return ""
		}
		phases.Add(-1)
		return "migrating the database"
	}
	f.states = func([]string) map[string]ServiceRuntime {
		health := "healthy"
		if phases.Load() > 0 {
			health = "starting"
		}
		return map[string]ServiceRuntime{"eln": {State: "running", Health: health}, "worker": {State: "running"}}
	}
	res, err := ChangeServiceVersion("img", "eln", "c:eln-4.0.2b", false)
	if err != nil || !res.Healthy {
		t.Errorf("res %+v, err %v", res, err)
	}
}

// eln and worker get the long start period, also over a compose file that
// says nothing or less; no other service does.
func TestOrcStartPeriod(t *testing.T) {
	dir := imagesInstance(t, false)
	generate(t)
	doc, err := core.ReadYamlNode(dir + "/" + core.OrcComposeFilename)
	if err != nil {
		t.Fatal(err)
	}
	services := core.FindMapValue(doc.Content[0], "services")
	for i := 0; i < len(services.Content); i += 2 {
		name := services.Content[i].Value
		got := ""
		if h := core.FindMapValue(services.Content[i+1], "healthcheck"); h != nil {
			got = core.FindMapValue(h, "start_period").Value
		}
		want := ""
		if name == "eln" || name == "worker" {
			want = core.ELNStartPeriod
		}
		if got != want {
			t.Errorf("%s: start_period %q, want %q", name, got, want)
		}
	}
	if !strings.Contains(core.ELNStartPeriod, "h") {
		t.Errorf("start period %s is shorter than the image's own", core.ELNStartPeriod)
	}
}

// Whoever waits for a change sees each thing the ELN does while it starts,
// and the step around it again afterwards.
func TestWatchStartup(t *testing.T) {
	stubStartupPhase(t)
	phases := make(chan string)
	StartupPhase = func(string, string) string { return <-phases }
	defer core.ProgressBegin()()
	defer core.ProgressStep("Starting the containers")()
	stop := WatchStartup("img")
	for _, c := range []struct{ phase, step string }{
		{"migrating the database", "The ELN is migrating the database"},
		{"compiling the assets", "The ELN is compiling the assets"},
		{"", "Starting the containers"},
	} {
		// the second one is taken when the first has been told
		phases <- c.phase
		phases <- c.phase
		if got := core.CurrentProgress().Step; got != c.step {
			t.Errorf("phase %q: step %q, want %q", c.phase, got, c.step)
		}
	}
	close(phases)
	stop()
	stop()
	if got := core.CurrentProgress().Step; got != "Starting the containers" {
		t.Errorf("step %q afterwards", got)
	}
}

// After a restart the ELN is waited for until it is healthy; one that
// stopped is an error.
func TestWaitForELN(t *testing.T) {
	stubStartupPhase(t)
	orig := serviceStates
	t.Cleanup(func() { serviceStates = orig })
	state := ServiceRuntime{State: "running", Health: "healthy"}
	serviceStates = func(string) (map[string]ServiceRuntime, error) {
		return map[string]ServiceRuntime{"eln": state}, nil
	}
	if err := WaitForELN("img"); err != nil {
		t.Error(err)
	}
	state = ServiceRuntime{State: "exited"}
	if err := WaitForELN("img"); err == nil || !strings.Contains(err.Error(), "eln exited") {
		t.Errorf("err = %v", err)
	}
}

// A start whose outcome is judged elsewhere is waited for only while the
// container says it is starting.
func TestWaitWhileStarting(t *testing.T) {
	origStates, origWait := serviceStates, WaitForELN
	t.Cleanup(func() { serviceStates, WaitForELN = origStates, origWait })
	waited := 0
	WaitForELN = func(string) error { waited++; return errors.New("eln exited") }
	for _, c := range []struct {
		health string
		err    error
		want   int
	}{{"starting", nil, 1}, {"healthy", nil, 0}, {"", nil, 0}, {"starting", errors.New("no docker"), 0}} {
		waited = 0
		serviceStates = func(string) (map[string]ServiceRuntime, error) {
			return map[string]ServiceRuntime{"eln": {State: "running", Health: c.health}}, c.err
		}
		WaitWhileStarting("img")
		if waited != c.want {
			t.Errorf("health %q, err %v: waited %d times, want %d", c.health, c.err, waited, c.want)
		}
	}
}

// stubStates makes the services answer as given, one answer per look and the
// last one from then on.
func stubStates(t *testing.T, answers ...map[string]ServiceRuntime) {
	t.Helper()
	orig, origPoll, origRestarts := serviceStates, core.ELNPreparePoll, restartCount
	t.Cleanup(func() { serviceStates, core.ELNPreparePoll, restartCount = orig, origPoll, origRestarts })
	core.ELNPreparePoll = time.Millisecond
	restartCount = func(string) (int, bool) { return 0, true }
	serviceStates = func(string) (map[string]ServiceRuntime, error) {
		a := answers[0]
		if len(answers) > 1 {
			answers = answers[1:]
		}
		return a, nil
	}
}

// An ELN that is healthy at the first look is not what failed when another
// service is unhealthy; when none is, the ELN got healthy between compose
// giving up and the first look, and the start is tried again.
func TestWaitWhileUnhealthyRunningFirstLook(t *testing.T) {
	elnHealthy := map[string]ServiceRuntime{"eln": {State: "running", Health: "healthy"}, "spectra": {State: "running", Health: "unhealthy"}}
	stubStates(t, elnHealthy)
	if WaitWhileUnhealthyRunning("img") {
		t.Error("another service's failure counted as the ELN's")
	}
	stubStates(t, map[string]ServiceRuntime{"eln": {State: "running", Health: "healthy"}, "spectra": {State: "running", Health: "healthy"}})
	if !WaitWhileUnhealthyRunning("img") {
		t.Error("an ELN that got healthy before the first look was not tried again")
	}
}

// A signal during the held operation that waits ends the wait; the operation
// undoes itself instead of waiting out the limit.
func TestWaitWhileUnhealthyRunningStopsAtASignal(t *testing.T) {
	stubStates(t, map[string]ServiceRuntime{"eln": {State: "running", Health: "starting"}})
	orig := core.ELNUnhealthyLimit
	core.ELNUnhealthyLimit = time.Minute
	t.Cleanup(func() { core.ELNUnhealthyLimit = orig; core.ForgetInterrupt() })
	var err error
	defer core.HoldInterrupt("start of img")(&err)
	self, ferr := os.FindProcess(os.Getpid())
	if ferr != nil || self.Signal(syscall.SIGTERM) != nil {
		t.Skip("this system cannot signal itself")
	}
	start := time.Now()
	if WaitWhileUnhealthyRunning("img") {
		t.Error("reported a healthy ELN")
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("waited %s after the signal", took)
	}
}

// An ELN that Docker restarts while it is waited for crashes over and over:
// the wait ends at once instead of holding on to the limit.
func TestWaitWhileUnhealthyRunningStopsAtACrashLoop(t *testing.T) {
	stubStates(t, map[string]ServiceRuntime{"eln": {State: "running", Health: "starting", container: "c0ffee"}})
	orig := core.ELNUnhealthyLimit
	core.ELNUnhealthyLimit = time.Minute
	t.Cleanup(func() { core.ELNUnhealthyLimit = orig })
	looks := 0
	restartCount = func(container string) (int, bool) {
		if container != "c0ffee" {
			t.Errorf("asked about %q", container)
		}
		looks++
		return 2 + looks/3, true // restarted after a few looks
	}
	start := time.Now()
	if WaitWhileUnhealthyRunning("img") {
		t.Error("reported a healthy ELN")
	}
	if took := time.Since(start); took > 10*time.Second || looks > 5 {
		t.Errorf("waited %s, %d looks", took, looks)
	}
}

// What an undo starts again is waited for, also when a signal is why it runs.
func TestWaitWhileUnhealthyRunningGoesOnInAnUndo(t *testing.T) {
	stubStates(t, map[string]ServiceRuntime{"eln": {State: "running", Health: "starting"}}, map[string]ServiceRuntime{"eln": {State: "running", Health: "healthy"}})
	orig := core.ELNUnhealthyLimit
	core.ELNUnhealthyLimit = time.Minute
	t.Cleanup(func() { core.ELNUnhealthyLimit = orig; core.ForgetInterrupt() })
	var err error
	defer core.HoldInterrupt("restore of img")(&err)
	self, ferr := os.FindProcess(os.Getpid())
	if ferr != nil || self.Signal(syscall.SIGTERM) != nil {
		t.Skip("this system cannot signal itself")
	}
	for range 200 {
		if core.Interrupted() != nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	_ = core.Undoing(func() error {
		if !WaitWhileUnhealthyRunning("img") {
			t.Error("the undo did not wait for the ELN")
		}
		return nil
	})
}
