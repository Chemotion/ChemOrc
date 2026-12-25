package api

import (
	"fmt"
	"net/http"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/gomarten/marten"
)

// The GUI is deliberately single-operation: every mutating request must hold
// this gate, so exactly one operation (especially docker operations) runs at a
// time. A second mutating request gets 409 Conflict immediately — the frontend
// blocks its interface with the operation modal instead of queueing work.
// GETs pass freely so status reads stay live while an operation runs.
var (
	opGate    = make(chan struct{}, 1)
	opLock    sync.Mutex
	opCurrent string
	opTitle   string
	opStarted time.Time
)

// externalOperationLabel names the busy operation when it runs outside the
// dashboard (a scheduled backup or a terminal command holds the operation lock).
const externalOperationLabel = "a chemOrc command outside the dashboard (e.g. a scheduled backup)"

// historyIfaceGUI is the Chemorc-Iface trailer of the dashboard's records
// in the history of chemOrc's files.
const historyIfaceGUI = "gui"

// beginOperation tries to acquire the single-operation gate. On success it
// records the label and returns a release func; on failure (another operation
// holds the gate) it returns ok=false.
func beginOperation(label string) (release func(), ok bool) {
	return beginTitledOperation(label, label)
}

// beginTitledOperation is beginOperation with the words people see for it.
// What it does meanwhile is followed (core.Progress).
func beginTitledOperation(label, title string) (release func(), ok bool) {
	select {
	case opGate <- struct{}{}:
		// The operation lock keeps this operation apart from chemOrc
		// commands outside the dashboard — scheduled backups run while it
		// is open. Don't wait: the interface reports "busy" at once.
		if err := core.AcquireOpsLock(0); err != nil {
			<-opGate
			core.ZBoth.Debug().Err(err).Msgf("Operation lock busy: %s", label)
			return nil, false
		}
		opLock.Lock()
		opCurrent, opTitle = label, title
		opStarted = time.Now()
		opLock.Unlock()
		core.ZBoth.Debug().Msgf("Operation gate acquired: %s", label)
		// free lets the gate and the lock go, whatever happens before
		free := func() {
			opLock.Lock()
			opCurrent, opTitle = "", ""
			opLock.Unlock()
			core.ReleaseOpsLock()
			<-opGate
			core.ZBoth.Debug().Msgf("Operation gate released: %s", label)
		}
		started := false
		defer func() {
			if !started {
				free()
			}
		}()
		// The images referenced before and after every change go into the
		// image record: what a change stops referencing is
		// already there.
		engine.RecordImageReferences()
		endProgress := core.ProgressBegin()
		started = true
		return func() {
			defer free()
			endProgress()
			engine.RecordImageReferences()
		}, true
	default:
		return nil, false
	}
}

// currentOperation reports the operation holding the gate, if any.
func currentOperation() (label string, since time.Time, active bool) {
	opLock.Lock()
	defer opLock.Unlock()
	return opCurrent, opStarted, opCurrent != ""
}

// currentOperationTitle says in words what that operation does.
func currentOperationTitle() string {
	opLock.Lock()
	defer opLock.Unlock()
	return opTitle
}

// recoverToLog guards long-lived background goroutines: the request-recovery
// middleware cannot catch panics off the request goroutine (e.g. a engine
// logFatal), and an unrecovered one would take the whole server down.
// Use as: defer recoverToLog("pty reader")
func recoverToLog(what string) {
	if r := recover(); r != nil {
		if fatal := core.FatalToError(r); fatal != nil {
			core.ZBoth.Error().Err(fatal).Msgf("recovered a failure in the %s goroutine", what)
			return
		}
		core.ZBoth.Error().Str("panic", core.RedactSecrets(fmt.Sprint(r))).Str("stack", string(debug.Stack())).Msgf("recovered panic in %s goroutine", what)
	}
}

// operationTitles say what a changing request does, by its route; {name} is
// the route's :name, and so on.
var operationTitles = map[string]string{
	"POST /api/instances":                                       "Creating a new instance",
	"DELETE /api/instances/:name":                               "Removing {name}",
	"POST /api/instances/:name/setup":                           "Downloading the images of {name}",
	"POST /api/instances/:name/switch":                          "Selecting {name}",
	"POST /api/instances/:name/start":                           "Starting {name}",
	"POST /api/instances/:name/stop":                            "Stopping {name}",
	"POST /api/instances/:name/restart":                         "Restarting {name}",
	"POST /api/instances/:name/reset":                           "Resetting {name}",
	"POST /api/instances/:name/replace":                         "Replacing {name}",
	"POST /api/instances/:name/duplicate":                       "Duplicating {name}",
	"POST /api/instances/:name/upgrade":                         "Upgrading {name}",
	"POST /api/instances/:name/copy/in":                         "Copying a file into {name}",
	"POST /api/instances/:name/address":                         "Changing the address of {name}",
	"POST /api/instances/:name/proxy-routing":                   "Changing the proxy routing of {name}",
	"POST /api/instances/:name/privileges":                      "Changing the privileges of {name}",
	"POST /api/instances/:name/networks":                        "Changing the networks of {name}",
	"POST /api/instances/:name/patches/add":                     "Applying a patch to {name}",
	"POST /api/instances/:name/patches/feed":                    "Applying a patch to {name}",
	"POST /api/instances/:name/patches/revert":                  "Taking back a patch of {name}",
	"POST /api/instances/:name/patches/reset":                   "Taking back all patches of {name}",
	"POST /api/instances/:name/patches/restart":                 "Restarting {name}",
	"POST /api/instances/:name/backup":                          "Backing up {name}",
	"POST /api/instances/from-backup":                           "Creating an instance from backup files",
	"POST /api/instances/:name/backups/verify":                  "Checking a backup of {name}",
	"POST /api/instances/:name/backups/prune":                   "Deleting old backups of {name}",
	"POST /api/instances/:name/backups/schedule":                "Saving the backup schedule of {name}",
	"POST /api/instances/:name/backups/retention":               "Saving how long backups of {name} are kept",
	"POST /api/instances/:name/backups/encryption":              "Changing the backup encryption of {name}",
	"POST /api/instances/:name/backups/location/test":           "Trying a remote place for the backups of {name}",
	"POST /api/instances/:name/backups/location":                "Changing the remote place of the backups of {name}",
	"POST /api/instances/:name/backups/location/local":          "Changing where the backups of {name} are kept",
	"POST /api/instances/:name/backups/folder/check":            "Trying a folder for the backups of {name}",
	"POST /api/instances/:name/backups/folder":                  "Moving the backups of {name} to another folder",
	"DELETE /api/instances/:name/backups/location":              "Keeping the backups of {name} in its folder only again",
	"POST /api/instances/:name/services/:service/toggle":        "Switching {service} of {name} on or off",
	"POST /api/instances/:name/services/:service/source":        "Changing where {name} gets {service} from",
	"POST /api/instances/:name/services/sources":                "Changing where {name} gets its services from",
	"POST /api/instances/:name/services/:service/check":         "Asking the server {name} gets {service} from",
	"POST /api/instances/:name/services/:service/version":       "Changing the version of {service} of {name}",
	"POST /api/instances/:name/services/:service/rollback":      "Going back to the former version of {service} of {name}",
	"POST /api/instances/:name/parcel/upgrade":                  "Upgrading {name} from a parcel",
	"POST /api/instances/:name/configs/file":                    "Saving a configuration file of {name}",
	"DELETE /api/instances/:name/configs/file":                  "Deleting a configuration file of {name}",
	"POST /api/instances/:name/env-settings":                    "Saving the settings of {name}",
	"POST /api/instances/:name/env-settings/test-mail":          "Sending a test e-mail from {name}",
	"POST /api/instances/:name/config/:kind":                    "Saving the configuration of {name}",
	"DELETE /api/instances/:name/config/:kind":                  "Deleting a part of the configuration of {name}",
	"POST /api/instances/:name/users":                           "Creating a user of {name}",
	"PUT /api/instances/:name/users/:user":                      "Changing a user of {name}",
	"POST /api/instances/:name/users/:user/unlock":              "Unlocking a user of {name}",
	"POST /api/instances/:name/users/:user/reset-2fa":           "Resetting two-factor sign-in of a user of {name}",
	"DELETE /api/instances/:name/users/:user":                   "Deleting a user of {name}",
	"POST /api/system/chemorc-update":                           "Updating " + core.NameCLI,
	"POST /api/system/proxy/start":                              "Starting the reverse proxy",
	"POST /api/system/proxy/stop":                               "Stopping the reverse proxy",
	"POST /api/system/proxy/remove":                             "Removing the reverse proxy",
	"POST /api/system/proxy/configure":                          "Setting up the reverse proxy",
	"POST /api/system/proxy/certificate/check":                  "Checking the certificate",
	"POST /api/system/sign-in/shibboleth/idp/check":             "Checking the IdP's metadata",
	"POST /api/system/sign-in/shibboleth/idp":                   "Setting the Apache up for the IdP",
	"POST /api/system/sign-in/shibboleth/apache":                "Choosing the Apache of the Shibboleth sign-in",
	"POST /api/system/sign-in/shibboleth/off":                   "Taking Shibboleth off",
	"POST /api/instances/:name/sign-in/shibboleth/registration": "Noting the registration of {name}",
	"POST /api/instances/:name/sign-in/shibboleth":              "Changing the Shibboleth sign-in of {name}",
	"POST /api/instances/:name/sign-in/shibboleth/app-id":       "Changing the Shibboleth applicationId of {name}",
	"POST /api/instances/:name/sign-in/shibboleth/check":        "Checking the Shibboleth sign-in of {name}",
	"POST /api/instances/:name/sign-in/oidc":                    "Changing the OpenID Connect sign-in of {name}",
	"POST /api/instances/:name/sign-in/oidc/disable":            "Switching the OpenID Connect sign-in of {name} off",
	"POST /api/instances/:name/sign-in/oidc/test":               "Checking the OpenID Connect sign-in of {name}",
	"POST /api/system/addresses/test":                           "Testing the internet addresses",
	"POST /api/system/dozzle/start":                             "Starting Dozzle",
	"POST /api/system/dozzle/stop":                              "Stopping Dozzle",
	"POST /api/system/dozzle/configure":                         "Setting up Dozzle",
	"POST /api/system/goaccess/start":                           "Starting the " + core.GoAccessTitle,
	"POST /api/system/goaccess/stop":                            "Stopping the " + core.GoAccessTitle,
	"POST /api/system/goaccess/configure":                       "Setting up the " + core.GoAccessTitle,
	"POST /api/system/glances/start":                            "Starting the " + core.GlancesTitle,
	"POST /api/system/glances/stop":                             "Stopping the " + core.GlancesTitle,
	"POST /api/system/glances/configure":                        "Setting up the " + core.GlancesTitle,
	"POST /api/system/telemetry/enable":                         "Turning telemetry on",
	"POST /api/system/telemetry/disable":                        "Turning telemetry off",
	"POST /api/system/telemetry/register":                       "Registering for the mailing list",
	"POST /api/system/alerts/mail":                              "Setting up alerts by e-mail",
	"POST /api/system/alerts/webhook":                           "Setting up alerts through a webhook",
	"POST /api/system/alerts/remove":                            "Stopping alerts",
	"POST /api/system/alerts/test":                              "Sending a test alert",
	"POST /api/system/cleanup/prune":                            "Removing leftovers",
	"POST /api/system/cleanup/images/remove":                    "Removing unused images",
	"POST /api/system/backups/schedule":                         "Saving the backup schedule of all instances",
	"POST /api/system/backups/run":                              "Working on the backups of all instances",
	"POST /api/system/recovery/scan":                            "Looking for the backups of a site",
	"POST /api/system/recovery/run":                             "Rebuilding instances from backups",
	"POST /api/system/parcel/load":                              "Loading the images of a parcel",
	"POST /api/system/parcel/import":                            "Creating an instance from a parcel",
	"POST /api/system/parcel/export":                            "Building a parcel",
	"POST /api/system/parcel/image":                             "Building a parcel",
	"POST /api/system/onboarding/:step":                         "Setting up chemOrc",
	"POST /api/system/history/enable":                           "Turning the history of chemOrc's files on",
	"POST /api/system/history/disable":                          "Turning the history of chemOrc's files off",
	"POST /api/system/credentials/forget":                       "Forgetting the logins of a removed instance",
	"POST /api/system/history/prune":                            "Deleting old history of chemOrc's files",
	"POST /api/system/history/restore":                          "Restoring an earlier state of chemOrc's files",
	"POST /api/workspace/file":                                  "Saving a file",
}

// operationTitle says what the request does, in words; its method and path
// where operationTitles has none.
func operationTitle(method, path string) string {
	got := strings.Split(path, "/")
	best, title := -1, method+" "+path
	for route, words := range operationTitles {
		m, pattern, _ := strings.Cut(route, " ")
		want := strings.Split(pattern, "/")
		if m != method || len(want) != len(got) {
			continue
		}
		literal, fits := 0, true
		for i, part := range want {
			if name, ok := strings.CutPrefix(part, ":"); ok {
				words = strings.ReplaceAll(words, "{"+name+"}", got[i])
			} else if part == got[i] {
				literal++
			} else {
				fits = false
				break
			}
		}
		if fits && literal > best { // a fixed part goes before a variable one
			best, title = literal, words
		}
	}
	return title
}

// handleCurrentOperation tells what the running operation is and does: for
// the waiting page, and for one that was loaded meanwhile (after a reload,
// or in another tab). Its age is in seconds: the two clocks may differ.
func handleCurrentOperation(c *marten.Ctx) error {
	label, since, active := currentOperation()
	resp := marten.M{"active": active}
	if active {
		resp["operation"] = label
		resp["startedAt"] = since.UTC().Format(time.RFC3339)
		resp["seconds"] = int(time.Since(since).Seconds())
		resp["title"] = currentOperationTitle()
		p := core.CurrentProgress()
		resp["step"], resp["done"], resp["total"] = p.Step, p.Done, p.Total
		resp["lines"] = append([]string{}, p.Lines...)
		if p.LogsHint != nil {
			resp["logsHint"] = marten.M{"instance": p.LogsHint.Instance, "service": p.LogsHint.Service, "dozzle": p.LogsHint.DozzlePath, "minutes": int(core.ELNLogsHintAfter.Minutes())}
		}
		pulling, stalled := core.PullState()
		resp["pulling"] = pulling
		if !stalled.IsZero() {
			resp["notice"] = fmt.Sprintf("No progress for %d min. Check the network connection. The download goes on by itself when the network is back.", int(time.Since(stalled).Minutes()))
		}
	}
	return c.JSON(http.StatusOK, resp)
}

// cancelPullPath is outside the gate: it stops what holds it.
const cancelPullPath = "/api/operations/current/cancel-pull"

// gateExemptPaths are the mutating requests the single-operation gate lets
// through: they touch only a private file or memory, one log line or a
// check of text alone, under their own locks, or they stop what holds the
// gate. The dashboard keeps the same list (lib/util/gate-exempt-paths.js) so
// that it does not block its screen for them; a test keeps both equal.
var gateExemptPaths = []string{
	"/api/auth/exchange",
	LoginCodePath,
	"/api/shutdown",
	"/api/system/cron-failures/clear",
	"/api/system/known-bad-images/clear",
	"/api/system/credentials/acknowledge",
	"/api/system/credentials/download",
	"/api/system/client-log",
	cancelPullPath,
	"/api/system/address-check",
}

// gateExemptPrefixes are the folders of such requests. The onboarding's
// answers only record a choice or queue a job that asks for the gate itself
// once the setup of an instance has ended; an answer that starts a plugin
// within the request takes the gate in its handler.
var gateExemptPrefixes = []string{
	"/api/system/onboarding/",
}

// gateExempt tells whether the single-operation gate lets the path through.
func gateExempt(path string) bool {
	if slices.Contains(gateExemptPaths, strings.TrimSuffix(path, "/")) { // the router takes both
		return true
	}
	return slices.ContainsFunc(gateExemptPrefixes, func(p string) bool { return strings.HasPrefix(path, p) })
}

// busyAnswer is the 409 of a request that finds the gate taken.
func busyAnswer(c *marten.Ctx, method, path string) error {
	label, _, _ := currentOperation()
	title := currentOperationTitle()
	if label == "" {
		// The gate was free; a chemOrc command outside the dashboard holds
		// the operation lock.
		label, title = externalOperationLabel, externalOperationLabel
	}
	core.ZBoth.Debug().Msgf("Operation gate busy: %s %s rejected while %q is running", method, path, label)
	return c.JSON(http.StatusConflict, marten.M{
		"status":    "busy",
		"error":     "another operation is in progress",
		"operation": label,
		"title":     title,
	})
}

// handleCancelPull stops the download of images that the running operation
// waits for; the operation ends there, before it changes anything.
func handleCancelPull(c *marten.Ctx) error {
	if core.DryRun() {
		return c.OK(marten.M{"cancelled": false, "message": "[DRY-RUN] would stop the running download"})
	}
	if _, _, active := currentOperation(); !active || !core.CancelPull() {
		return c.JSON(http.StatusNotFound, marten.M{"error": "nothing is being downloaded now"})
	}
	return c.OK(marten.M{"cancelled": true})
}
