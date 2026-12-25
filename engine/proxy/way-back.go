package proxy

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/Chemotion/chemOrc/core"
)

// The way back of a changed proxy. The settings the proxy last started with
// are kept in its folder (core.ProxyWorkedFile). When it does not start with
// other ones (a port that is taken, an image that can't be downloaded, a web
// server that ends at once), its files are written for the former settings
// again and it is started with those, so the instances stay reachable.

// settle bounds and paces the watch over a proxy just started; variables for
// the tests.
var (
	settleTime = core.ProxySettleTime
	settlePoll = core.ProxySettlePoll
)

func workedPath() string {
	return filepath.Join(core.ProxyCompanion.Dir(), core.ProxyWorkedFile)
}

// noteWorked writes down that the proxy runs with settings.
func noteWorked(settings ProxySettings) {
	if core.DryRun() {
		return
	}
	content, err := yaml.Marshal(settings)
	if err == nil {
		err = core.WriteFileAtomic(workedPath(), content, 0o644)
	}
	if err != nil {
		core.LogWarn(err, "Could not write down the settings the reverse proxy works with")
	}
}

// workedSettings are the settings the proxy last started with; false when
// none are known.
func workedSettings() (settings ProxySettings, ok bool) {
	content, err := os.ReadFile(workedPath())
	if err != nil || yaml.Unmarshal(content, &settings) != nil || settings.Type == "" {
		return ProxySettings{}, false
	}
	return settings, true
}

// noteRunning keeps before, the settings about to be replaced, when the
// proxy runs with them and nothing is written down yet.
func noteRunning(before ProxySettings) {
	if _, known := workedSettings(); known {
		return
	}
	if status, err := ProxyStatus(); err == nil && status == "Running" {
		noteWorked(before)
	}
}

// watchStart waits until the proxy's web server has run for settleTime, and
// returns why it did not: `compose up` is content with a container that ends
// right after. A container that can't be asked about is taken to run.
func watchStart(settings ProxySettings) error {
	if core.DryRun() {
		return nil
	}
	container := proxyContainerName(settings.Type)
	restartsBefore := -1
	for deadline := time.Now().Add(settleTime); ; time.Sleep(settlePoll) {
		out, err := core.ExecCommand(nil, core.Virtualizer, "inspect", "--type", "container", "--format", "{{.State.Status}} {{.RestartCount}}", container)
		fields := strings.Fields(string(out))
		if err != nil || len(fields) != 2 {
			core.LogDecision("", "proxy watch").Str("choice", "taken to run").AnErr("reason", err).Msg("The state of the reverse proxy's container is not known")
			return nil
		}
		restarts, _ := strconv.Atoi(fields[1])
		if restartsBefore < 0 {
			restartsBefore = restarts
		}
		if state := fields[0]; restarts > restartsBefore || (state != "running" && state != "created") {
			return errors.New(lastWords(container))
		}
		if !time.Now().Before(deadline) {
			return nil
		}
	}
}

// lastWords says that container ended, with the last lines of its log.
func lastWords(container string) string {
	said := "the web server ended right after its start"
	if out, err := core.ExecCommand(nil, core.Virtualizer, "logs", "--tail", "5", container); err == nil {
		if lines := strings.TrimSpace(core.LastLines(out, 5)); lines != "" {
			said += "; it said: " + lines
		}
	}
	return said
}

// ErrWentBack marks the error of a start after which the proxy runs with its
// former settings again.
var ErrWentBack = errors.New("the former proxy runs again")

// wentBackError is errStart in words that say so.
type wentBackError struct{ error }

func (e wentBackError) Is(target error) bool { return target == ErrWentBack }
func (e wentBackError) Unwrap() error        { return e.error }

// goBack puts the proxy back to the settings it worked with, after it did
// not start with failed (errStart says why). The error it returns always
// names errStart, and what the proxy runs with now.
func goBack(failed, worked ProxySettings, errStart error) error {
	core.LogDecision("", "proxy way back").Str("from", failed.Type).Str("to", worked.Type).AnErr("reason", errStart).
		Msgf("The %s proxy did not start; going back to the former %s proxy", failed.Type, worked.Type)
	err := writeProxyFiles(worked)
	if err == nil {
		connectRunningInstances()
		if errRefresh := refreshPublicURLs(); errRefresh != nil {
			core.LogWarn(errRefresh, "Could not set the instances' public addresses back to the former proxy's")
		}
		if err = pullProxyImages(); err == nil {
			err = bringUp(worked)
		}
	}
	if err != nil {
		return core.ToError("the %s proxy did not start: %w. The former %s proxy could not be started again either: %w", failed.Type, errStart, worked.Type, err)
	}
	pruneProxyNetworks()
	return wentBackError{core.ToError("the %s proxy did not start: %w. chemOrc went back: the %s proxy runs again with its former settings", failed.Type, errStart, worked.Type)}
}
