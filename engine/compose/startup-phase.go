package compose

import (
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
	id, err := core.ExecCommand(nil, core.Virtualizer, "ps", "-q",
		"--filter", "label="+core.LabelProject+"="+core.GetInternalName(givenName),
		"--filter", "label="+core.LabelComposeService+"="+service)
	container := strings.TrimSpace(string(id))
	if err != nil || container == "" || strings.ContainsAny(container, " \n") {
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
		time.Sleep(core.ELNPreparePoll)
	}
	core.LogWarn(nil, "The ELN of %s still prepares its start after %s; not waiting any longer.", givenName, core.ELNPrepareLimit)
	return false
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
