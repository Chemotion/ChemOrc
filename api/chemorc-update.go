package api

import (
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/gomarten/marten"
)

// The answer of the last look at GitHub for a newer chemOrc, kept for
// core.UpdateCheckCacheTTL: the dashboard asks on every page load.
var (
	updateMu      sync.Mutex
	updateAskedAt time.Time
	updateLatest  string
	updateErr     error
)

// forgetUpdateCheck drops the kept answer.
func forgetUpdateCheck() {
	updateMu.Lock()
	defer updateMu.Unlock()
	updateAskedAt, updateLatest, updateErr = time.Time{}, "", nil
}

// latestChemOrc is the latest release, from the cache when it is recent.
func latestChemOrc() (string, error) {
	updateMu.Lock()
	defer updateMu.Unlock()
	if !updateAskedAt.IsZero() && time.Since(updateAskedAt) < core.UpdateCheckCacheTTL {
		return updateLatest, updateErr
	}
	updateLatest, updateErr = engine.CheckLatestVersion()
	updateAskedAt = time.Now()
	return updateLatest, updateErr
}

// handleChemOrcUpdateCheck says whether a newer chemOrc is released (the
// check of `system maintain update`); an air-gapped installation never asks.
func handleChemOrcUpdateCheck(c *marten.Ctx) error {
	resp := marten.M{"current": core.VersionCLI, "latest": "", "available": false, "airgapped": core.Airgapped(), "checkFailed": false}
	if core.Airgapped() {
		return c.OK(resp)
	}
	latest, err := latestChemOrc()
	if err != nil {
		core.ZLog.Debug().Err(err).Msg("Could not read the latest chemOrc release for the dashboard")
		resp["checkFailed"] = true
		return c.OK(resp)
	}
	resp["latest"], resp["available"] = latest, engine.NewerThanThis(latest)
	return c.OK(resp)
}

// restart is what the dashboard hands to the new program after an update:
// the program's path (read before it was swapped: a running program's own
// path names the retired file afterwards).
var (
	restartMu      sync.Mutex
	restartProgram string
)

// scheduleRestart stops the server soon, once the answer to the update has
// reached the page. Tests replace it.
var scheduleRestart = func() {
	time.AfterFunc(core.UpdateRestartDelay, Shutdown)
}

// TakeRestart tells, after the server has stopped, whether the new program
// is to be started in its place: its path and the environment to start it
// with (the session token and the page's session, so the open page stays
// signed in). It reports true once.
func TakeRestart() (program string, env []string, ok bool) {
	restartMu.Lock()
	defer restartMu.Unlock()
	if restartProgram == "" {
		return "", nil, false
	}
	program, restartProgram = restartProgram, ""
	// a generated token may be shorter than the least --token accepts
	tokenEnv := core.GUITokenEnv
	if tokenExplicit {
		tokenEnv = core.ServerTokenEnv
	}
	for _, kept := range os.Environ() {
		if name, _, _ := strings.Cut(kept, "="); name != core.ServerTokenEnv && name != core.GUITokenEnv && name != core.GUISessionEnv {
			env = append(env, kept)
		}
	}
	if APIToken != "" {
		env = append(env, tokenEnv+"="+APIToken)
	}
	if session := currentSessionCookieToken(); session != "" {
		env = append(env, core.GUISessionEnv+"="+session)
	}
	return program, env, true
}

// AdoptToken makes token the generated session token, as handed over by the
// program that was replaced (core.GUITokenEnv).
func AdoptToken(token string) {
	setToken(token, false)
}

// AdoptSession makes id the session of the page, as handed over by the
// program that was replaced (core.GUISessionEnv).
func AdoptSession(id string) {
	sessionCookieToken.Store(id)
}

// handleChemOrcUpdate is `system maintain update` for the dashboard: it
// replaces the program with the latest release (the old one stays as
// chemOrc.old, without the execute permission) and has the dashboard hand
// over to the new one.
func handleChemOrcUpdate(c *marten.Ctx) error {
	if core.Airgapped() {
		return c.BadRequest("this installation is air-gapped: chemOrc is not downloaded; replace the program by hand from a machine that has network access")
	}
	forgetUpdateCheck()
	latest, err := latestChemOrc()
	if err != nil {
		return c.BadRequest("could not find out which chemOrc release is the latest, so nothing was changed: " + err.Error())
	}
	if !engine.NewerThanThis(latest) {
		return c.BadRequest("chemOrc " + core.VersionCLI + " is already up to date: the latest release is " + latest)
	}
	if core.DryRun() {
		return c.OK(marten.M{"status": "success", "version": latest, "restarting": false,
			"message": "[DRY-RUN] would replace chemOrc " + core.VersionCLI + " with " + latest + " and restart the dashboard on it"})
	}
	program, err := engine.CurrentExecutable()
	if err != nil {
		return c.ServerError("could not locate the running program: " + err.Error())
	}
	if err := engine.SelfUpdate(latest); err != nil {
		return c.ServerError("chemOrc " + latest + " was not put in place: " + err.Error())
	}
	forgetUpdateCheck()
	restartMu.Lock()
	restartProgram = program
	restartMu.Unlock()
	scheduleRestart()
	return c.JSON(http.StatusOK, marten.M{"status": "success", "version": latest, "restarting": true,
		"message": "chemOrc is updated to " + latest + "; the dashboard restarts on it."})
}

// RequestRestartForTest asks for the hand-over of the dashboard to the
// program at path, as a finished update does.
func RequestRestartForTest(path string) {
	restartMu.Lock()
	restartProgram = path
	restartMu.Unlock()
}
