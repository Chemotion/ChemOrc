package compose

import (
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// What the ELN image does before its program runs: `make all-eln` (or
// all-worker) migrates the database, compiles the assets and more. It can
// take long on a large instance, and nothing answers meanwhile, so the
// health check fails and Docker says "unhealthy" once the start period is
// over. As long as that make runs, the container is at work, not broken.
const startupMake = "make all-"

// startupSteps are the steps of the start worth a name, by what the process
// list of the container shows. The first match counts.
var startupSteps = []struct{ process, phase string }{
	{"db:migrate", "migrating the database"},
	{"assets:precompile", "compiling the assets"},
	{"rdkitrebuild", "rebuilding the structure search"},
	{"waiteln.sh", "waiting for the ELN"},
}

// startupBooting is the phase after startupMake: the program has started but
// does not answer yet, and Docker says "unhealthy" until its next check.
const startupBooting = "starting its program"

// lastPreparing is when each container was last seen preparing its start, by
// container ID. It tells a program that just started from one that stopped
// answering.
var (
	lastPreparing      = map[string]time.Time{}
	lastPreparingMutex sync.Mutex
)

// StartupPhase says what the eln or worker container of an instance does
// while it still prepares its start ("migrating the database"), "" when it
// does not: its program runs, it is off, or it restarts over and over. A
// program that was seen preparing has core.ELNBootLimit to pass its
// health check. Only what Docker confirms counts; a question it can't answer
// is "". A seam for tests.
var StartupPhase = func(givenName, service string) string {
	if !preparesItsStart(service) {
		return ""
	}
	container := serviceContainer(givenName, service)
	if container == "" {
		return ""
	}
	// Docker restarted it: its start failed, whatever it is trying now
	state, err := core.ExecCommand(nil, core.Virtualizer, "inspect", "--format",
		"{{.RestartCount}} {{.State.Status}} {{if .State.Health}}{{.State.Health.Status}}{{end}}", container)
	fields := strings.Fields(string(state))
	if err != nil || len(fields) < 2 || fields[0] != "0" || fields[1] != "running" {
		return ""
	}
	processes, err := core.ExecCommand(nil, core.Virtualizer, "top", container)
	if err != nil {
		core.LogDebugErr(err, "Could not read the processes of %s of %s", service, givenName)
		return ""
	}
	phase := startupPhaseOf(string(processes))
	lastPreparingMutex.Lock()
	defer lastPreparingMutex.Unlock()
	if phase != "" {
		lastPreparing[container] = time.Now()
		return phase
	}
	answers := len(fields) < 3 || fields[2] == "healthy" // without a health check nothing to wait for
	if seen, ok := lastPreparing[container]; ok && !answers && time.Since(seen) < core.ELNBootLimit {
		return startupBooting
	}
	delete(lastPreparing, container)
	return ""
}

// serviceContainer is the ID of the one container of a service of an
// instance, "" when there is none, several, or Docker does not answer.
func serviceContainer(givenName, service string) string {
	id, err := core.ExecCommand(nil, core.Virtualizer, "ps", "-q",
		"--filter", "label="+core.LabelProject+"="+core.GetInternalName(givenName),
		"--filter", "label="+core.LabelComposeService+"="+service)
	container := strings.TrimSpace(string(id))
	if err != nil || container == "" || strings.ContainsAny(container, " \n") {
		return ""
	}
	return container
}

// preparesItsStart says whether a service runs the ELN image, which prepares
// its start.
func preparesItsStart(service string) bool {
	return service == core.PrimaryService || service == core.ServiceWorker
}

// startupPhaseOf reads the phase from a container's process list.
func startupPhaseOf(processes string) string {
	if !strings.Contains(processes, startupMake) {
		return ""
	}
	for _, s := range startupSteps {
		if strings.Contains(processes, s.process) {
			return s.phase
		}
	}
	return "preparing its start"
}

// WaitWhilePreparing waits as long as the eln container of an instance still
// prepares its start, at most core.ELNPrepareLimit, and tells the user
// each phase once. It reports whether it waited at all, so that the caller
// looks again at what had failed before.
func WaitWhilePreparing(givenName string) (waited bool) {
	deadline := time.Now().Add(core.ELNPrepareLimit)
	told, stepDone := "", func() {}
	defer func() { stepDone() }()
	for time.Now().Before(deadline) {
		phase := StartupPhase(givenName, core.PrimaryService)
		if phase == "" {
			return waited
		}
		if phase != told {
			core.LogInfo("The ELN of %s is still %s. On a large instance this can take long; waiting for it.", givenName, phase)
			stepDone()
			told, stepDone = phase, core.StartStep(givenName, "The ELN is "+phase)
		}
		waited = true
		if core.Interrupted() != nil {
			core.LogInfo("Not waiting any longer for the ELN of %s: the operation was interrupted.", givenName)
			return false
		}
		hintLogs(givenName)
		time.Sleep(core.ELNPreparePoll)
	}
	core.LogWarn(nil, "The ELN of %s still prepares its start after %s; not waiting any longer.", givenName, core.ELNPrepareLimit)
	return false
}

// WaitWhileUnhealthyRunning waits while the eln container still runs and
// Docker does not call it healthy yet, at most core.ELNUnhealthyLimit. A first
// start can take longer than the health check allows, whatever the process
// list shows; the check goes on after its start period and passes once the
// ELN answers. It reports whether the ELN got healthy after it was not, so
// that the caller starts what had failed on it again. An ELN already healthy
// at the first look gives false when another service is unhealthy (that one
// failed), else true (it turned healthy after compose gave up). A container that
// exited, restarts over and over (Docker restarted it since the wait began:
// its restarts come seconds apart once it has run a while, so its state
// rarely shows them) or has gone, and a question Docker cannot answer, end
// the wait, and so does a signal that interrupts the operation.
func WaitWhileUnhealthyRunning(givenName string) bool {
	started, limit := time.Now(), core.ELNUnhealthyLimit
	restartsAtStart, restartsKnown := 0, false
	var stepDone func()
	defer func() {
		if stepDone != nil {
			stepDone()
		}
	}()
	for {
		states, err := serviceStates(givenName)
		rt := states[core.PrimaryService]
		if err != nil || rt.State != "running" || rt.Health == "" {
			core.LogInfo("Not waiting any longer for the ELN of %s: it is %q (health %q) after %s%s.", givenName, rt.State, rt.Health, time.Since(started).Round(time.Second), errSuffix(err))
			return false
		}
		if rt.Health == "healthy" {
			if stepDone == nil {
				// healthy at the first look: either another service is what failed, or the
				// ELN turned healthy between compose giving up and this look
				if unhealthy := unhealthyIn(states); len(unhealthy) > 0 {
					core.LogInfo("The ELN of %s is healthy: what compose found unhealthy is another service (%s).", givenName, strings.Join(unhealthy, ", "))
					return false
				}
				core.LogInfo("The ELN of %s is healthy and no service is unhealthy: it turned healthy after compose gave up; starting the services that wait for it.", givenName)
				return true
			}
			core.LogInfo("The ELN of %s turned healthy after %s; starting the services that wait for it.", givenName, time.Since(started).Round(time.Second))
			return true
		}
		if stepDone == nil {
			core.LogInfo("The ELN of %s is running but not healthy yet (%s). A first start can take long; waiting up to %s for it.", givenName, rt.Health, limit)
			stepDone = core.StartStep(givenName, "Waiting for the ELN to become healthy")
		}
		if time.Since(started) >= limit {
			core.LogWarn(nil, "The ELN of %s is still not healthy after %s; not waiting any longer.", givenName, limit)
			return false
		}
		if restarts, ok := restartCount(rt.container); ok && restartsKnown && restarts > restartsAtStart {
			core.LogDecision(givenName, "eln health wait").Str("choice", "stop").Int("restarts", restarts-restartsAtStart).
				Msgf("Not waiting any longer for the ELN of %s: it crashed and Docker restarted it %d time(s) in %s. See its log (`instance check logs --service eln`).", givenName, restarts-restartsAtStart, time.Since(started).Round(time.Second))
			return false
		} else if ok && !restartsKnown {
			restartsAtStart, restartsKnown = restarts, true
		}
		if core.Interrupted() != nil {
			core.LogInfo("Not waiting any longer for the ELN of %s: the operation was interrupted.", givenName)
			return false
		}
		hintLogs(givenName)
		time.Sleep(core.ELNPreparePoll)
	}
}

// restartCount is how often Docker restarted the container; false when
// it is not known (no ID) or Docker can't say. A seam for tests.
var restartCount = func(container string) (int, bool) {
	if container == "" {
		return 0, false
	}
	out, err := core.ExecCommand(nil, core.Virtualizer, "inspect", "--format", "{{.RestartCount}}", container)
	if err != nil {
		return 0, false
	}
	count, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return 0, false
	}
	return count, true
}

// UnhealthyServices are the services of an instance Docker calls unhealthy
// (sorted); none when Docker can't be asked.
func UnhealthyServices(givenName string) []string {
	states, err := serviceStates(givenName)
	if err != nil {
		core.LogDebugErr(err, "Could not read the state of the services of %s", givenName)
		return nil
	}
	return unhealthyIn(states)
}

// unhealthyIn are the services Docker calls unhealthy in states (sorted).
func unhealthyIn(states map[string]ServiceRuntime) []string {
	var unhealthy []string
	for service, rt := range states {
		if rt.Health == "unhealthy" {
			unhealthy = append(unhealthy, service)
		}
	}
	slices.Sort(unhealthy)
	return unhealthy
}

func errSuffix(err error) string {
	if err == nil {
		return ""
	}
	return ": " + err.Error()
}

// WatchStartup says, until the returned function is called, each thing the
// eln container of an instance does while it prepares its start: as a
// message, and as the step whoever waits for the change sees. It looks every
// core.ELNPreparePoll.
func WatchStartup(givenName string) (stop func()) {
	if core.DryRun() {
		return func() {}
	}
	quit, ended := make(chan struct{}), make(chan struct{})
	core.Go(func() {
		defer close(ended)
		ticker := time.NewTicker(core.ELNPreparePoll)
		defer ticker.Stop()
		told, stepDone := "", func() {}
		defer func() { stepDone() }()
		for {
			select {
			case <-quit:
				return
			case <-ticker.C:
			}
			phase := StartupPhase(givenName, core.PrimaryService)
			if phase == told {
				continue
			}
			stepDone()
			told, stepDone = phase, func() {}
			if phase != "" {
				core.LogInfo("The ELN of %s is %s.", givenName, phase)
				stepDone = core.StartStep(givenName, "The ELN is "+phase)
			}
		}
	})
	var once sync.Once
	return func() {
		once.Do(func() { close(quit) })
		<-ended
	}
}

// WaitForELN waits until the eln container of an instance that was just
// restarted passes its health check, and says meanwhile what it does
// (WatchStartup). A preparation takes the time it needs
// (WaitWhilePreparing). A seam for tests.
var WaitForELN = func(givenName string) error {
	timed := core.TimeStep(givenName, "wait for the instance to answer")
	stop := WatchStartup(givenName)
	healthy, why := waitServicesHealthy(givenName, []string{core.PrimaryService}, core.ServiceHealthTimeout)
	stop()
	var err error
	if !healthy {
		err = core.ToError("%s", why)
	}
	timed(err)
	return err
}

// WaitWhileStarting is WaitForELN for a start whose outcome is judged
// elsewhere: it waits only when the eln container is up and its health check
// has not passed yet.
func WaitWhileStarting(givenName string) {
	if !ServiceStarting(givenName, core.PrimaryService) {
		return
	}
	if err := WaitForELN(givenName); err != nil {
		core.LogWarn(err, "The ELN of %s does not answer yet", givenName)
	}
}
