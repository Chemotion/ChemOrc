package engine

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
)

// IsInstancePingable periodically pings the instance url and checks if it's responsive.
// pingKey names the values the ping reads from its context.
type pingKey string

const (
	pingInstanceKey     pingKey = "instance"
	pingLastResponseKey pingKey = "lastResponse"
)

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
			err = core.ToError("ping failed because: certificate signed by unknown authority")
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
func InstanceStart(givenName string) {
	done := core.ActionStart("on", givenName)
	defer func() { done(nil, recover()) }()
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
		return
	}

	// Create host directories before starting containers to prevent Docker daemon from creating them as root-owned
	name := core.GetInternalName(givenName)
	for _, folder := range core.InstanceHostFolders {
		dirPath := core.WorkDir.Join(core.InstancesWord, name, folder).String()
		if err := os.MkdirAll(dirPath, 0755); err != nil {
			core.LogFatal(err, "Could not create directory %s on the host system. Please check folder permissions.", dirPath)
		}
	}

	accessAddr := ""
	if inst, errInst := core.GetInstance(givenName); errInst == nil {
		accessAddr = inst.AccessAddress
	} else {
		core.LogDebugErr(errInst, "GetInstance(%s) failed; falling back to the raw config lookup for accessAddress", givenName)
		accessAddr = core.Conf.GetString(core.JoinKey(core.InstancesWord, givenName, "accessAddress"))
	}

	// Update/correct compose.orc.yml before starting if compose.yml exists
	composePath := core.WorkDir.Join(core.InstancesWord, name, core.ComposeFilename)
	if exists, _ := composePath.Exists(); exists {
		details := map[string]string{
			"name":          name,
			"accessAddress": accessAddr,
		}
		if err := compose.WriteOverrideCompose(givenName, details); err != nil {
			core.LogFatal(err, "Could not update the docker compose override configuration file for %s.", givenName)
		}
	}

	// What the compose files claim on the host that another instance
	// claims too: each clash is named; a shared named volume refuses.
	if err := compose.CheckClashes(givenName); err != nil {
		core.LogFatal(err, "Refusing to start the instance '%s'", givenName)
	}

	// A program other than this instance already answering on its published
	// port would pass the startup check below, whatever Docker does with the
	// mapping (Docker Desktop publishes a port that WSL already uses).
	if status != core.StatusUp {
		if url, server, answered := PortAnswered(givenName); answered {
			who := "another program"
			if server != "" {
				who = "a server announcing itself as '" + server + "'"
			}
			core.LogFatal(&core.OpError{Op: "startup check", OpID: core.CurrentOpID(), Instance: givenName, Output: server,
				Err: core.ToError("%s already answers at %s before the instance was started", who, url)},
				"Refusing to start the instance '%s': %s already answers at %s, the port the instance is published on, so the startup check could not tell the two apart. Stop that program, or change the instance's port.", givenName, who, url)
		}
	}

	waitFor := core.PingTimeoutDefault
	if status == core.StatusExited {
		waitFor = core.PingTimeoutExited
	}
	startTime := time.Now()
	instanceDir := core.WorkDir.Join(core.InstancesWord, name).String()
	// an image can be missing, e.g. of a service that was just turned on
	if err := core.PullMissing(givenName, instanceDir); errors.Is(err, core.ErrPullCancelled) {
		core.StopCancelled(err)
	} else if err != nil {
		core.LogFatal(err, "Could not download the images of the instance '%s'", givenName)
	}
	composeUp := func() error {
		timedUp := core.TimeStep(givenName, "compose up")
		// the services that wait for eln keep compose here while it prepares
		stop := compose.WatchStartup(givenName)
		errUp := core.CallVirtualizerDir(instanceDir, []string{"compose", "up", "-d"})
		stop()
		timedUp(errUp)
		return errUp
	}
	errUp := composeUp()
	// compose gives up on the services that wait for an eln Docker calls
	// unhealthy; while it only prepares its start, wait and start them then
	for failedOnUnhealthy(errUp) && compose.WaitWhilePreparing(givenName) {
		errUp = composeUp()
	}
	if errUp != nil {
		core.LogFatal(errUp, "Could not start the instance '%s'", givenName)
	}
	// networks left behind by a switch of its networks (per-link/shared)
	compose.PruneStaleNetworks(givenName)
	// compose does not wait when no service depends on eln's health
	compose.WaitWhileStarting(givenName)
	timedWait := core.TimeStep(givenName, "wait for the instance to answer")
	var lastResponse string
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
	err := ping()
	for errors.Is(err, context.DeadlineExceeded) && compose.WaitWhilePreparing(givenName) {
		err = ping()
	}

	waitTime := int(time.Since(startTime).Seconds())
	timedWait(err)
	if err != nil {
		if err.Error() == "ping failed because: certificate signed by unknown authority" {
			core.LogWarn(nil, "Ping failed because of an SSL error. This might be because the instance is using a self-signed certificate. Please check if you can access the instance at %s. If you can, then you can ignore this warning.", accessAddr)
		} else if errors.Is(err, context.DeadlineExceeded) {
			core.LogFatal(&core.OpError{Op: "startup check", OpID: core.CurrentOpID(), Instance: givenName, Output: lastResponse, Err: core.ToError("no answer within %d seconds: %w", waitTime, err)},
				"The instance '%s' did not respond in time. Please try accessing it in your browser or run '%s instance check logs' to inspect the container logs", givenName, core.CommandForCLI)
		} else {
			// Not a timeout (e.g. the progress display couldn't start): report
			// what actually failed instead of claiming the instance didn't answer.
			core.LogFatal(&core.OpError{Op: "startup check", OpID: core.CurrentOpID(), Instance: givenName, Output: lastResponse, Err: core.ToError("ping failed after %d seconds: %w", waitTime, err)},
				"The startup check of the instance '%s' failed", givenName)
		}
		return
	}

	core.LogDone("Successfully started instance called %s in %d seconds at %s.", "start the instance called %s (then wait %d seconds for it at %s)", givenName, waitTime, accessAddr)
}

// failedOnUnhealthy says whether `compose up` failed because a service that
// others wait for is unhealthy.
func failedOnUnhealthy(err error) bool {
	var op *core.OpError
	return errors.As(err, &op) && strings.Contains(op.Output, "is unhealthy")
}

// InstanceStop stops the specified instance containers.
func InstanceStop(givenName string) {
	done := core.ActionStart("off", givenName)
	defer func() { done(nil, recover()) }()
	status := core.InstanceStatus(givenName)
	if core.ElementInSlice(status, &[]string{core.StatusExited, core.StatusCreated}) == -1 {
		instanceDir := core.WorkDir.Join(core.InstancesWord, core.GetInternalName(givenName)).String()
		if err := core.CallVirtualizerDir(instanceDir, []string{"compose", "stop", "--timeout", core.StopTimeoutSeconds}); err == nil {
			core.LogDone("Successfully stopped instance called %s.", "stop the instance called %s", givenName)
		} else {
			core.LogFatal(err, "Could not stop the instance '%s'.", givenName)
		}
	} else {
		core.LogWarn(nil, "Cannot stop instance %s. It seems to be %s.", givenName, status)
	}
}

// InstanceRestart stops and restarts the specified instance containers.
func InstanceRestart(givenName string) {
	done := core.ActionStart("restart", givenName)
	defer func() { done(nil, recover()) }()
	InstanceStop(givenName)
	InstanceStart(givenName)
}
