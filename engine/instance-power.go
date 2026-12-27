package engine

import (
	"context"
	"errors"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/proxy"
)

// pingKey names the values the ping reads from its context.
type pingKey string

const (
	pingInstanceKey     pingKey = "instance"
	pingLastResponseKey pingKey = "lastResponse"
)

// errUnknownAuthority: the instance answers, with a certificate of its own.
var errUnknownAuthority = errors.New("ping failed because: certificate signed by unknown authority")

// IsInstancePingable waits until the instance named in ctx answers.
func IsInstancePingable(ctx context.Context) (err error) {
	givenName := ctx.Value(pingInstanceKey).(string)
	lastResponse, _ := ctx.Value(pingLastResponseKey).(*string)
	var response string
	for {
		response = InstancePing(givenName)
		if lastResponse != nil {
			*lastResponse = response
		}
		if response == "200 OK" {
			err = nil
			return
		}
		if strings.Contains(response, "x509") {
			err = errUnknownAuthority
			return
		}
		if strings.Contains(response, "unsupported protocol scheme") ||
			strings.Contains(response, "no such host") ||
			strings.Contains(response, "invalid port") ||
			strings.Contains(response, "invalid control character") {
			err = core.ToError("ping failed with permanent error: %s", response)
			return
		}
		core.LogDebug("Ping attempt for %s failed: %s", givenName, response)
		select {
		case <-ctx.Done():
			err = ctx.Err()
			return
		case <-time.After(core.PingInterval):
		}
	}
}

// InstanceStart starts docker containers for the specified instance.
func InstanceStart(givenName string) (err error) {
	done := core.ActionStart("on", givenName)
	defer func() { done(err, recover()) }()
	status := core.InstanceStatus(givenName)
	if status == core.StatusUp {
		// "Up" means at least one container runs: after an interrupted start
		// others may only be Created, or a container (the db after a snapshot)
		// was left running. Take the normal path anyway: `compose up -d`
		// starts what isn't running and recreates only the containers whose
		// configuration changed, so changes made while the instance was off
		// still apply.
		core.LogInfo("The instance called %s is already partly running; bringing all its services up to date.", givenName)
	}

	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would create the host folders of %s, rewrite %s, run `compose up -d` and wait for the instance to answer", givenName, core.OrcComposeFilename)
		return nil
	}

	name := core.GetInternalName(givenName)
	accessAddr := core.AccessAddressOf(givenName)
	if err := prepareStart(givenName, name); err != nil {
		return err
	}
	if status != core.StatusUp {
		if err := refuseAnsweredPort(givenName); err != nil {
			return err
		}
	}

	waitFor := core.PingTimeoutDefault
	if status == core.StatusExited {
		waitFor = core.PingTimeoutExited
	}
	startTime := time.Now()
	instanceDir := core.WorkPath(core.InstancesWord, name)
	// an image can be missing, e.g. of a service that was just turned on
	if err := core.PullMissing(givenName, instanceDir); errors.Is(err, core.ErrPullCancelled) {
		return core.Stopped(err)
	} else if err != nil {
		return core.Failure(err, "Could not download the images of the instance '%s'", givenName)
	}
	defer compose.EndStartWait(givenName)
	if err := startContainers(givenName, instanceDir); err != nil {
		return err
	}
	// networks left behind by a switch of its networks (per-link/shared)
	compose.PruneStaleNetworks(givenName)
	proxy.LeftProxyNetwork(givenName)
	// compose does not wait when no service depends on eln's health
	compose.WaitWhileStarting(givenName)
	timedWait := core.TimeStep(givenName, "wait for the instance to answer")
	lastResponse, err := waitForAnswer(givenName, waitFor)
	waitTime := int(time.Since(startTime).Seconds())
	timedWait(err)
	if err != nil {
		return startupCheckError(givenName, accessAddr, lastResponse, waitTime, err)
	}

	core.LogDone("Successfully started instance called %s in %d seconds at %s.", "start the instance called %s (then wait %d seconds for it at %s)", givenName, waitTime, accessAddr)
	return nil
}

// prepareStart makes the host folders of the instance whose folder is name,
// writes compose.orc.yml again, and refuses files that can't be started.
func prepareStart(givenName, name string) error {
	// Create host directories before starting containers to prevent Docker daemon from creating them as root-owned
	for _, folder := range core.InstanceHostFolders {
		dirPath := core.WorkPath(core.InstancesWord, name, folder)
		if folder == core.InstanceBackupFolder {
			dirPath = core.InstanceBackupDir(name) // the one mounted at /backup
		}
		if err := os.MkdirAll(dirPath, 0755); err != nil {
			return core.Failure(err, "Could not create directory %s on the host system. Please check folder permissions.", dirPath)
		}
	}

	// Update/correct compose.orc.yml before starting if compose.yml exists
	if err := compose.RewriteOrcFile(givenName); err != nil {
		return core.Failure(err, "Could not update the docker compose override configuration file for %s.", givenName)
	}

	// chemOrc mounts the snapshot folder at /backup; the admin's file may not
	if err := backup.CheckBackupMount(givenName); err != nil {
		return core.Failure(err, "Refusing to start the instance '%s'", givenName)
	}

	// What the compose files claim on the host that another instance
	// claims too: each clash is named; a shared named volume refuses.
	if err := compose.CheckClashes(givenName); err != nil {
		return core.Failure(err, "Refusing to start the instance '%s'", givenName)
	}
	return nil
}

// refuseAnsweredPort refuses the start of an instance that is off when a
// program already answers on its published port: that program would pass the
// startup check, whatever Docker does with the mapping (Docker Desktop
// publishes a port that WSL already uses).
func refuseAnsweredPort(givenName string) error {
	if url, server, answered := PortAnswered(givenName); answered {
		who := "another program"
		if server != "" {
			who = "a server announcing itself as '" + server + "'"
		}
		return core.Failure(&core.OpError{Op: "startup check", OpID: core.CurrentOpID(), Instance: givenName, Output: server,
			Err: core.ToError("%s already answers at %s before the instance was started", who, url)},
			"Refusing to start the instance '%s': %s already answers at %s, the port the instance is published on, so the startup check could not tell the two apart. Stop that program, or change the instance's port.", givenName, who, url)
	}
	return nil
}

// startContainers runs `compose up` for the instance whose folder is
// instanceDir, again where that can help.
func startContainers(givenName, instanceDir string) error {
	composeUp := func(flags ...string) error {
		timedUp := core.TimeStep(givenName, "compose up")
		// the services that wait for eln keep compose here while it prepares
		stop := compose.WatchStartup(givenName)
		errUp := core.CallVirtualizerDir(instanceDir, append([]string{"compose", "up", "-d"}, flags...))
		stop()
		timedUp(errUp)
		return errUp
	}
	errUp := composeUp()
	// Containers that are off name their networks by id, and compose looks at
	// that only while they run: after a network was removed and made again (the
	// proxy's, or by `docker network prune`), only new containers can start.
	if failedOnMissingNetwork(errUp) {
		core.LogDecision(givenName, "start again").Str("choice", "new containers").Str("reason", "a network its containers were made with is gone").
			Msgf("A network the containers of %s were made with is gone; starting it again with new containers. Its data is in volumes and stays.", givenName)
		errUp = composeUp("--force-recreate")
	}
	// compose gives up on the services that wait for an eln Docker calls
	// unhealthy; while it only prepares its start, or is slow to get healthy,
	// wait and start them then. Only an ELN that was not healthy and then got
	// so is a reason to try again, and only a few times: another service
	// that is unhealthy fails the start.
	for try := 1; failedOnUnhealthy(errUp) && try <= core.StartUnhealthyRetries; try++ {
		if !compose.WaitWhilePreparing(givenName) && !compose.WaitWhileUnhealthyRunning(givenName) {
			break
		}
		core.LogDecision(givenName, "start again").Int("try", try).Int("of", core.StartUnhealthyRetries).
			Msgf("The ELN of %s got healthy after compose gave up on it; starting the services that wait for it again (%d of %d).", givenName, try, core.StartUnhealthyRetries)
		time.Sleep(core.StartRetryPause)
		errUp = composeUp()
	}
	if failedOnUnhealthy(errUp) {
		unhealthy := compose.UnhealthyServices(givenName)
		which := "a service that others wait for is unhealthy"
		if len(unhealthy) > 0 {
			which = core.ToSprintf("unhealthy: %s", strings.Join(unhealthy, ", "))
		}
		return core.Failure(errUp, "Could not start the instance '%s': %s, so the services that depend on it were not started. Details are in %s; '%s instance check logs' shows the container logs", givenName, which, core.LogFilename, core.CommandForCLI)
	}
	if errUp != nil {
		return core.Failure(errUp, "Could not start the instance '%s'. Details are in %s; '%s instance check logs' shows the container logs", givenName, core.LogFilename, core.CommandForCLI)
	}
	return nil
}

// waitForAnswer waits up to waitFor until the instance answers, and longer
// while its ELN prepares its start. lastResponse is what it said last.
func waitForAnswer(givenName string, waitFor time.Duration) (lastResponse string, err error) {
	ping := func() error {
		ctx := context.WithValue(context.Background(), pingInstanceKey, givenName)
		ctx = context.WithValue(ctx, pingLastResponseKey, &lastResponse)
		ctx, cancel := context.WithTimeout(ctx, waitFor)
		defer cancel()
		if core.StartSpinner != nil {
			return core.StartSpinner(core.ToSprintf(" Pinging instance called %s.", givenName), IsInstancePingable, ctx)
		}
		return IsInstancePingable(ctx)
	}
	err = ping()
	for errors.Is(err, context.DeadlineExceeded) && compose.WaitWhilePreparing(givenName) {
		err = ping()
	}
	return lastResponse, err
}

// startupCheckError is what a failed startup check (err, after waitTime
// seconds) ends the start with: nil for a certificate of the instance's own,
// which is only a warning.
func startupCheckError(givenName, accessAddr, lastResponse string, waitTime int, err error) error {
	if errors.Is(err, errUnknownAuthority) {
		core.LogWarn(nil, "Ping failed because of an SSL error. This might be because the instance is using a self-signed certificate. Please check if you can access the instance at %s. If you can, then you can ignore this warning.", accessAddr)
	} else if errors.Is(err, context.DeadlineExceeded) {
		return core.Failure(&core.OpError{Op: "startup check", OpID: core.CurrentOpID(), Instance: givenName, Output: lastResponse, Err: core.ToError("no answer within %d seconds: %w", waitTime, err)},
			"The instance '%s' did not respond in time. Please try accessing it in your browser or run '%s instance check logs' to inspect the container logs", givenName, core.CommandForCLI)
	} else {
		// Not a timeout (e.g. the progress display couldn't start): report
		// what actually failed instead of claiming the instance didn't answer.
		return core.Failure(&core.OpError{Op: "startup check", OpID: core.CurrentOpID(), Instance: givenName, Output: lastResponse, Err: core.ToError("ping failed after %d seconds: %w", waitTime, err)},
			"The startup check of the instance '%s' failed", givenName)
	}
	return nil
}

// failedOnUnhealthy says whether `compose up` failed because a service that
// others wait for is unhealthy.
func failedOnUnhealthy(err error) bool {
	op, ok := errors.AsType[*core.OpError](err)
	return ok && strings.Contains(op.Output, "unhealthy")
}

// failedOnMissingNetwork says whether `compose up` failed because a
// container names a network that does not exist any more.
func failedOnMissingNetwork(err error) bool {
	op, ok := errors.AsType[*core.OpError](err)
	return ok && missingNetwork.MatchString(op.Output)
}

var missingNetwork = regexp.MustCompile(`network [0-9a-f]{64} not found`)

// InstanceStop stops the specified instance containers.
func InstanceStop(givenName string) (err error) {
	done := core.ActionStart("off", givenName)
	defer func() { done(err, recover()) }()
	status := core.InstanceStatus(givenName)
	if core.ElementInSlice(status, &[]string{core.StatusExited, core.StatusCreated}) == -1 {
		instanceDir := core.WorkPath(core.InstancesWord, core.GetInternalName(givenName))
		if err := core.CallVirtualizerDir(instanceDir, []string{"compose", "stop", "--timeout", core.StopTimeoutSeconds}); err == nil {
			core.LogDone("Successfully stopped instance called %s.", "stop the instance called %s", givenName)
		} else {
			return core.Failure(err, "Could not stop the instance '%s'.", givenName)
		}
	} else {
		core.LogWarn(nil, "Cannot stop instance %s. It seems to be %s.", givenName, status)
	}
	return nil
}

// InstanceRestart stops and restarts the specified instance containers.
func InstanceRestart(givenName string) (err error) {
	done := core.ActionStart("restart", givenName)
	defer func() { done(err, recover()) }()
	if err := InstanceStop(givenName); err != nil {
		return err
	}
	return InstanceStart(givenName)
}
