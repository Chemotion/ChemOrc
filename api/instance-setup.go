package api

import (
	"maps"
	"net/http"
	"sync"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/proxy"
	"github.com/gomarten/marten"
)

// The setup of a created instance (its images downloaded, its containers
// made, and the instance turned on if wanted) runs after the request that
// created it has answered: the dashboard shows the download on the new
// instance's page meanwhile. It holds the single-operation gate like any
// operation, so other changes wait until it ends, and what it does is
// followed through /api/operations/current (core.Progress).
const (
	setupNone        = "none"        // nothing runs and nothing failed
	setupWaiting     = "waiting"     // another operation holds the gate
	setupDownloading = "downloading" // images are being downloaded
	setupStarting    = "starting"    // the instance is being turned on
	setupFailed      = "failed"      // the last attempt failed; Retry runs it again
)

// setupGateRetry is how often a setup job asks for the gate while another
// operation holds it.
var setupGateRetry = 500 * time.Millisecond

// setupJobs counts the setup jobs running; the tests wait for them.
var setupJobs sync.WaitGroup

type setupInfo struct {
	State string `json:"state"`
	Error string `json:"error,omitempty"`
	Start bool   `json:"start"`
}

// jobStates holds the state of background jobs by name: what is not there
// is setupNone.
type jobStates struct {
	mu sync.Mutex
	m  map[string]setupInfo
}

func (j *jobStates) set(name string, info setupInfo) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if info.State == setupNone {
		delete(j.m, name)
		return
	}
	if j.m == nil {
		j.m = map[string]setupInfo{}
	}
	j.m[name] = info
}

func (j *jobStates) get(name string) setupInfo {
	j.mu.Lock()
	defer j.mu.Unlock()
	if info, ok := j.m[name]; ok {
		return info
	}
	return setupInfo{State: setupNone}
}

// all is a copy of the states of the jobs there are.
func (j *jobStates) all() map[string]setupInfo {
	j.mu.Lock()
	defer j.mu.Unlock()
	return maps.Clone(j.m)
}

// active says whether a job is waiting, downloading or starting.
func (j *jobStates) active() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, info := range j.m {
		if info.State != setupFailed {
			return true
		}
	}
	return false
}

// instanceSetups are the setups of the created instances, by instance name.
var instanceSetups jobStates

func setSetup(name string, info setupInfo) { instanceSetups.set(name, info) }

// The admin account given when an instance was created waits here, in
// memory only, until the instance has started from this server (the setup
// with start, or the first Start or Restart in the dashboard) and its ELN
// answers; then it replaces the default admin account, once, in the
// background. Its password is never written anywhere: when the server stops
// before that, it is gone (the dashboard then says so, and the Users page
// still offers to secure the account); it is dropped with the instance.
const (
	adminPending = "pending" // given; waiting for the first start
	adminDone    = "done"    // the default admin account is replaced
	adminFailed  = "failed"  // not set up; adminError says why
)

type adminSetup struct {
	account *engine.AdminAccount // nil once taken
	state   string
	err     string
}

var adminSetups = struct {
	mu sync.Mutex
	m  map[string]*adminSetup
}{m: map[string]*adminSetup{}}

// setAdminPending keeps the admin account of a new instance for its setup;
// nil forgets what an earlier instance of that name had.
func setAdminPending(name string, a *engine.AdminAccount) {
	adminSetups.mu.Lock()
	defer adminSetups.mu.Unlock()
	if a == nil {
		delete(adminSetups.m, name)
		return
	}
	adminSetups.m[name] = &adminSetup{account: a, state: adminPending}
	core.LogDecision(name, "admin account").Str("choice", "pending").
		Msg("An admin account is given for the new instance: it replaces the default one once the instance has started")
}

// takeAdmin hands over the pending admin account of the instance, once;
// nil when there is none.
func takeAdmin(name string) *engine.AdminAccount {
	adminSetups.mu.Lock()
	defer adminSetups.mu.Unlock()
	s, ok := adminSetups.m[name]
	if !ok || s.account == nil {
		return nil
	}
	a := s.account
	s.account = nil
	return a
}

// finishAdmin records how the setup of the admin account ended; a pending
// one that was not taken is dropped with reason.
func finishAdmin(name string, err error) {
	adminSetups.mu.Lock()
	defer adminSetups.mu.Unlock()
	s, ok := adminSetups.m[name]
	if !ok {
		return
	}
	s.account = nil
	if err != nil {
		s.state, s.err = adminFailed, err.Error()
		return
	}
	s.state, s.err = adminDone, ""
}

// adminState is the state of the admin account given for the instance:
// "" when none was given (or the server has restarted since).
func adminState(name string) (state, errText string) {
	adminSetups.mu.Lock()
	defer adminSetups.mu.Unlock()
	if s, ok := adminSetups.m[name]; ok {
		return s.state, s.err
	}
	return "", ""
}

// adminWaiting says whether an admin account waits for the instance's start.
func adminWaiting(name string) bool {
	adminSetups.mu.Lock()
	defer adminSetups.mu.Unlock()
	s, ok := adminSetups.m[name]
	return ok && s.account != nil
}

// afterStartFromDashboard sets up the admin account that waits for the
// instance's first start, in the background: the start that answered is not
// held up, and a failure of this step is reported in the setup state, not
// as a failed start. It waits its turn for the single-operation gate.
func afterStartFromDashboard(name string) {
	if core.DryRun() || !adminWaiting(name) {
		return
	}
	setupJobs.Add(1)
	go func() {
		defer setupJobs.Done()
		defer recoverToLog("admin account setup")
		defer trackActiveOp()()
		label := "admin " + name
		release := waitForGate(label, "Setting up the admin account of "+name, func() bool { return true })
		defer release()
		historyBeforeAction(historyIfaceGUI)
		setUpPendingAdmin(name)
		state, _ := adminState(name)
		historyRecord(label, historyIfaceGUI, state == adminFailed)
	}()
}

func getSetup(name string) setupInfo { return instanceSetups.get(name) }

// waitForGate asks for the single-operation gate until it is free and ready
// says to go: what runs in the background after a request has answered
// waits its turn like any other operation, and never blocks the user.
func waitForGate(label, title string, ready func() bool) (release func()) {
	for {
		if ready() {
			if release, ok := beginTitledOperation(label, title); ok {
				return release
			}
		}
		time.Sleep(setupGateRetry)
	}
}

// startSetup runs the setup of the instance in the background.
func startSetup(name string, start bool) {
	setSetup(name, setupInfo{State: setupWaiting, Start: start})
	setupJobs.Add(1)
	go runSetup(name, start)
}

func runSetup(name string, start bool) {
	defer setupJobs.Done()
	defer recoverToLog("instance setup")
	defer trackActiveOp()()
	label := "setup " + name
	release := waitForGate(label, "Downloading the images of "+name, func() bool { return true })
	defer release()
	// whatever ends this early must not leave the setup running for ever
	ended := false
	defer func() {
		if !ended {
			setSetup(name, setupInfo{State: setupFailed, Error: "the setup ended unexpectedly; see the log", Start: start})
		}
	}()
	historyBeforeAction(historyIfaceGUI)
	setSetup(name, setupInfo{State: setupDownloading, Start: start})
	err := runRecovered(func() error {
		if err := engine.InstanceSetup(name); err != nil {
			return err
		}
		if start {
			setSetup(name, setupInfo{State: setupStarting, Start: start})
			return engine.InstanceStart(name)
		}
		return nil
	})
	// without the start (or after a failure) the account waits for the
	// instance's first start from the dashboard
	if err == nil && start {
		setUpPendingAdmin(name)
	}
	final := setupInfo{State: setupNone}
	if err != nil {
		final = setupInfo{State: setupFailed, Error: core.RedactSecrets(err.Error()), Start: start}
		core.ZBoth.Error().Err(err).Str("instance", name).Msg("The setup of the new instance failed")
	}
	setSetup(name, final)
	ended = true
	proxy.RefreshProxy()
	historyRecord(label, historyIfaceGUI, err != nil)
}

// setUpPendingAdmin replaces the default admin account of the instance,
// which has just started and answers, with the one given at its creation.
// A failure leaves the instance as it is: the Users page finishes it.
func setUpPendingAdmin(name string) {
	a := takeAdmin(name)
	if a == nil {
		return
	}
	err := runRecovered(func() error { return engine.SetUpAdminAccount(name, *a) })
	if err != nil {
		core.ZBoth.Error().Err(engine.WithoutEmails(err)).Str("instance", name).Msg("The admin account given for the new instance could not be set up")
	}
	finishAdmin(name, err)
}

// handleSetupState is the state of the setup of an instance, for the page of
// an instance that was just created.
func handleSetupState(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	// admin: how the admin account given at creation fared (adminPending,
	// adminDone, adminFailed with adminError), "" when none was given
	out := struct {
		setupInfo
		Admin      string `json:"admin,omitempty"`
		AdminError string `json:"adminError,omitempty"`
	}{setupInfo: getSetup(name)}
	out.Admin, out.AdminError = adminState(name)
	return c.OK(out)
}

// handleSetupRetry runs the setup of an instance again, after it failed (or
// was left undone); {"start": false} leaves the instance off afterwards.
func handleSetupRetry(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	req := struct {
		Start *bool `json:"start"`
	}{}
	if err := bindOptional(c, &req); err != nil {
		return c.BadRequest(err.Error())
	}
	start := req.Start == nil || *req.Start
	if st := getSetup(name).State; st != setupNone && st != setupFailed {
		return c.BadRequest("the setup of " + name + " is already running")
	}
	if start {
		if refused, err := retiredGuard(c, name); refused {
			return err
		}
	}
	if core.DryRun() {
		return c.OK(marten.M{"message": "[DRY-RUN] would download the images of " + name + " and make its containers"})
	}
	startSetup(name, start)
	return c.JSON(http.StatusAccepted, marten.M{"message": "Downloading the images of " + name, "state": setupWaiting})
}

// handleOptionalServices lists the services a new instance can be made
// without, each with what it is for.
func handleOptionalServices(c *marten.Ctx) error {
	return c.OK(engine.OptionalServices())
}
