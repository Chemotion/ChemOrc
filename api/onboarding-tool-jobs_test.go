package api

import (
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/dozzle"
)

// toolJobState is the state of the background job of an onboarding step, as
// the answer of the onboarding says it.
func toolJobState(t *testing.T, step string) (state, errText string) {
	t.Helper()
	_, answer := onboardingCall(t, "GET", "/api/system/onboarding", "")
	jobs, _ := answer["toolJobs"].(map[string]any)
	job, _ := jobs[step].(map[string]any)
	state, _ = job["state"].(string)
	errText, _ = job["error"].(string)
	return state, errText
}

func fastGateRetry(t *testing.T) {
	t.Helper()
	orig := setupGateRetry
	setupGateRetry = 5 * time.Millisecond
	t.Cleanup(func() { setupGateRetry = orig })
}

// A plugin's "yes" in the background answers at once; its images are pulled
// and it is started by a job afterwards, and the step is done then.
func TestOnboardingToolInTheBackgroundPullsAfterTheAnswer(t *testing.T) {
	onboardingAPISetup(t)
	fastGateRetry(t)
	log := recordDocker(nil)
	code, answer := onboardingCall(t, "POST", "/api/system/onboarding/dozzle", `{"choice":"do","background":true}`)
	if code != http.StatusOK {
		t.Fatalf("do: %d %v", code, answer)
	}
	// the request holds the gate until it has answered, so the job waits
	if jobs, _ := answer["toolJobs"].(map[string]any); jobs["dozzle"] == nil {
		t.Errorf("the answer does not report the job: %v", answer)
	}
	waitForSetup(t)
	if state, _ := toolJobState(t, "dozzle"); state != "" && state != setupNone {
		t.Errorf("state after the job: %q", state)
	}
	if !dozzle.Tool.Configured() || !log.has("up -d") {
		t.Errorf("not started: configured %t, calls %v", dozzle.Tool.Configured(), log.calls)
	}
	_, after := onboardingCall(t, "GET", "/api/system/onboarding", "")
	if _, states := onboardingStates(t, after); states["dozzle"] != "done" {
		t.Errorf("states: %v", states)
	}
}

// The job waits for the setup of an instance to end before it asks for the
// gate, so the instance's download comes first.
func TestOnboardingToolJobWaitsForTheInstanceSetup(t *testing.T) {
	onboardingAPISetup(t)
	fastGateRetry(t)
	log := recordDocker(nil)
	setSetup("first", setupInfo{State: setupDownloading, Start: true})
	t.Cleanup(func() { setSetup("first", setupInfo{State: setupNone}) })
	if code, answer := onboardingCall(t, "POST", "/api/system/onboarding/dozzle", `{"choice":"do","background":true}`); code != http.StatusOK {
		t.Fatalf("do: %d %v", code, answer)
	}
	time.Sleep(60 * time.Millisecond)
	if state, _ := toolJobState(t, "dozzle"); state != setupWaiting {
		t.Errorf("while the instance downloads the job is %q, want waiting", state)
	}
	if log.has("up -d") || dozzle.Tool.Configured() {
		t.Errorf("it started while the instance was being set up: %v", log.calls)
	}
	if label, _, busy := currentOperation(); busy {
		t.Errorf("the waiting job holds the gate: %s", label)
	}
	setSetup("first", setupInfo{State: setupNone})
	waitForSetup(t)
	if !dozzle.Tool.Configured() || !log.has("up -d") {
		t.Errorf("not started after the instance was set up: %v", log.calls)
	}
}

// A failed job says why, leaves the step to be answered again, and a new
// "yes" runs it again; while one is running another is refused.
func TestOnboardingToolJobFailureCanBeRetried(t *testing.T) {
	onboardingAPISetup(t)
	fastGateRetry(t)
	recordDocker(nil)
	failing := true
	orig := core.CallVirtualizerDir
	core.CallVirtualizerDir = func(dir string, args []string) error {
		if failing && slices.Contains(args, "up") {
			return os.ErrDeadlineExceeded
		}
		return orig(dir, args)
	}
	t.Cleanup(func() { core.CallVirtualizerDir = orig })
	onboardingCall(t, "POST", "/api/system/onboarding/dozzle", `{"choice":"do","background":true}`)
	waitForSetup(t)
	state, errText := toolJobState(t, "dozzle")
	if state != setupFailed || !strings.Contains(errText, "Dozzle") {
		t.Fatalf("after a failure: %q %q", state, errText)
	}
	_, answer := onboardingCall(t, "GET", "/api/system/onboarding", "")
	if _, states := onboardingStates(t, answer); states["dozzle"] != "pending" {
		t.Errorf("the step must be offered again: %v", states)
	}
	failing = false
	if code, answer := onboardingCall(t, "POST", "/api/system/onboarding/dozzle", `{"choice":"do","background":true}`); code != http.StatusOK {
		t.Fatalf("retry: %d %v", code, answer)
	}
	waitForSetup(t)
	if state, _ := toolJobState(t, "dozzle"); state == setupFailed || !dozzle.Tool.Configured() {
		t.Errorf("after the retry: %q", state)
	}
}

func TestOnboardingToolJobRefusesASecondWhileOneRuns(t *testing.T) {
	onboardingAPISetup(t)
	setSetup("first", setupInfo{State: setupDownloading})
	t.Cleanup(func() { setSetup("first", setupInfo{State: setupNone}) })
	toolJobs.set("dozzle", setupInfo{State: setupWaiting})
	t.Cleanup(func() { toolJobs.set("dozzle", setupInfo{State: setupNone}) })
	if code, _ := onboardingCall(t, "POST", "/api/system/onboarding/dozzle", `{"choice":"do","background":true}`); code != http.StatusBadRequest {
		t.Errorf("a second job: %d, want 400", code)
	}
}

// The flag is for the plugins: the history is done in the request, and a
// dry run describes and starts no job.
func TestOnboardingToolJobInADryRunStartsNothing(t *testing.T) {
	onboardingAPISetup(t)
	log := recordDocker(nil)
	rec := doRequest(t, "POST", "/api/system/onboarding/dozzle?dry-run=true", `{"choice":"do","background":true}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "DRY-RUN") {
		t.Fatalf("dry run: %d %s", rec.Code, rec.Body)
	}
	waitForSetup(t)
	if state, _ := toolJobState(t, "dozzle"); state != "" {
		t.Errorf("a dry run started a job: %q", state)
	}
	if dozzle.Tool.Configured() || len(log.calls) > 0 {
		t.Errorf("a dry run changed something: %v", log.calls)
	}
}

// While an instance is being set up (the gate is held for its download), the
// onboarding's answers still go through: they only record a choice or queue a
// job of their own.
func TestOnboardingAnswersAreNotBlockedByTheInstanceSetup(t *testing.T) {
	onboardingAPISetup(t)
	fastGateRetry(t)
	recordDocker(nil)
	release, ok := beginTitledOperation("setup first", "Downloading the images of first")
	if !ok {
		t.Fatal("the gate is not free")
	}
	released := false
	t.Cleanup(func() {
		if !released {
			release()
		}
	})
	if code, answer := onboardingCall(t, "POST", "/api/system/onboarding/history", `{"choice":"skip"}`); code != http.StatusOK {
		t.Errorf("skipping the history: %d %v", code, answer)
	}
	// a plugin started inside the request is a docker operation: it takes
	// the gate and is refused while the download holds it
	if code, answer := onboardingCall(t, "POST", "/api/system/onboarding/dozzle", `{"choice":"do"}`); code != http.StatusConflict || answer["status"] != "busy" {
		t.Errorf("a plugin started in the request: %d %v, want a busy answer", code, answer)
	}
	if code, answer := onboardingCall(t, "POST", "/api/system/onboarding/dozzle", `{"choice":"do","background":true}`); code != http.StatusOK {
		t.Errorf("dozzle in the background: %d %v", code, answer)
	}
	released = true
	release()
	waitForSetup(t)
}
