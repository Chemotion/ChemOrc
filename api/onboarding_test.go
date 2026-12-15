package api

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/Chemotion/chemOrc/engine/dozzle"
	"github.com/Chemotion/chemOrc/engine/history"
)

// onboardingAPISetup is apiTestSetup without the instance: a work folder
// with chem_orc.yml and nothing in it, git there (stubbed), Dozzle's
// compose template from the payload.
func onboardingAPISetup(t *testing.T) {
	t.Helper()
	t.Cleanup(apiTestSetup(t))
	coretest.WithTestHome(t)
	core.Conf = core.NewSafeViper()
	core.Conf.SetConfigFile(core.WorkDir.Join(core.DefaultConfigFilepath).String())
	core.CurrentInstance = ""
	if err := core.WriteConfig(true); err != nil {
		t.Fatal(err)
	}
	origGit, origFS := engine.OnboardingGitCheck, config.DefaultConfigsFS
	t.Cleanup(func() { engine.OnboardingGitCheck, config.DefaultConfigsFS = origGit, origFS })
	engine.OnboardingGitCheck = func() error { return nil }
	config.DefaultConfigsFS = os.DirFS("..")
}

// onboardingCall sends one request and decodes its answer.
func onboardingCall(t *testing.T, method, path, body string) (int, map[string]any) {
	t.Helper()
	rec := doRequest(t, method, path, body)
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s %s: %v (%s)", method, path, err, rec.Body.String())
	}
	return rec.Code, out
}

// onboardingStates is the state of each step of an answer's onboarding.
func onboardingStates(t *testing.T, answer map[string]any) (bool, map[string]string) {
	t.Helper()
	o, _ := answer["onboarding"].(map[string]any)
	states := map[string]string{}
	steps, _ := o["steps"].([]any)
	for _, raw := range steps {
		s := raw.(map[string]any)
		states[s["name"].(string)] = s["state"].(string)
	}
	offer, _ := o["offer"].(bool)
	return offer, states
}

// The dashboard's onboarding: the state, skipping, Dozzle's "do", the
// proxy left to the Plugins page, the Network Dashboard that waits for it,
// what is shared, and the end once every step is answered.
func TestOnboardingAPI(t *testing.T) {
	onboardingAPISetup(t)
	t.Setenv(core.TelemetryURLEnv, "https://telemetry.example.org")
	t.Cleanup(engine.SetTelemetryReceiverAnswersForTest(true))

	code, answer := onboardingCall(t, "GET", "/api/system/onboarding", "")
	offer, states := onboardingStates(t, answer)
	if code != http.StatusOK || !offer || len(states) != 6 || states["history"] != "pending" || states["goaccess"] != "blocked" {
		t.Fatalf("GET on a fresh folder: %d %v", code, answer)
	}

	for _, bad := range []struct{ path, body string }{
		{"/api/system/onboarding/history", `{"choice":"yes"}`},
		{"/api/system/onboarding/weather", `{"choice":"skip"}`},
		{"/api/system/onboarding/telemetry", `{"choice":"do"}`},
		{"/api/system/onboarding/telemetry", `{"choice":"do","email":"not an address"}`},
		{"/api/system/onboarding/goaccess", `{"choice":"do"}`},
		{"/api/system/onboarding/proxy", `{"choice":"do"}`},
	} {
		if code, _ := onboardingCall(t, "POST", bad.path, bad.body); code != http.StatusBadRequest {
			t.Errorf("POST %s %s: %d, want 400", bad.path, bad.body, code)
		}
	}

	code, answer = onboardingCall(t, "POST", "/api/system/onboarding/history", `{"choice":"skip"}`)
	if _, states = onboardingStates(t, answer); code != http.StatusOK || states["history"] != "skipped" {
		t.Errorf("skip history: %d %v", code, answer)
	}

	code, answer = onboardingCall(t, "POST", "/api/system/onboarding/dozzle", `{"choice":"do"}`)
	if _, states = onboardingStates(t, answer); code != http.StatusOK || states["dozzle"] != "done" || !dozzle.Tool.Configured() {
		t.Errorf("do Dozzle: %d %v", code, answer)
	}

	for _, step := range []string{"glances", "proxy", "telemetry"} {
		if code, answer = onboardingCall(t, "POST", "/api/system/onboarding/"+step, `{"choice":"skip"}`); code != http.StatusOK {
			t.Errorf("skip %s: %d %v", step, code, answer)
		}
	}
	if offer, states = onboardingStates(t, answer); offer || states["telemetry"] != "skipped" || engine.TelemetryEnabled() {
		t.Errorf("every step answered: %v", answer)
	}
	onDisk, err := core.ReadYAML(core.Conf.ConfigFileUsed())
	if err != nil {
		t.Fatal(err)
	}
	if got := onDisk.GetStringMapString("cli_state.onboarding"); got["history"] != "skipped" || got["dozzle"] != "done" || got["proxy"] != "skipped" || got["telemetry"] != "skipped" {
		t.Errorf("stored: %v", got)
	}
}

// With an instance (apiTestSetup's), the onboarding isn't offered.
func TestOnboardingAPINotOfferedWithAnInstance(t *testing.T) {
	defer apiTestSetup(t)()
	_, answer := onboardingCall(t, "GET", "/api/system/onboarding", "")
	if offer, _ := onboardingStates(t, answer); offer {
		t.Errorf("an instance exists: %v", answer)
	}
}

// Air-gapped without Dozzle's images: "do" is refused with the reason.
func TestOnboardingAPIAirgappedDozzle(t *testing.T) {
	onboardingAPISetup(t)
	if err := core.PersistAirgap(true); err != nil {
		t.Fatal(err)
	}
	origExec := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = origExec })
	core.ExecCommand = stubNoImages
	code, answer := onboardingCall(t, "POST", "/api/system/onboarding/dozzle", `{"choice":"do"}`)
	if code != http.StatusBadRequest {
		t.Errorf("air-gapped, no image: %d %v", code, answer)
	}
	if dozzle.Tool.Configured() {
		t.Error("Dozzle was configured")
	}
}

// The history's "do" turns it on, with a real git.
func TestOnboardingAPIHistory(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	onboardingAPISetup(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))
	for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE"} {
		t.Setenv(name, "")
		_ = os.Unsetenv(name)
	}
	code, answer := onboardingCall(t, "POST", "/api/system/onboarding/history", `{"choice":"do"}`)
	if _, states := onboardingStates(t, answer); code != http.StatusOK || states["history"] != "done" || !history.HistoryEnabled() {
		t.Errorf("do history: %d %v", code, answer)
	}
	t.Cleanup(func() { _ = history.HistoryDisable(true) })
}

// stubNoImages answers `docker image inspect` with "no such image".
func stubNoImages(_ io.Reader, _ string, args ...string) ([]byte, error) {
	if len(args) > 1 && args[0] == "image" && args[1] == "inspect" {
		return nil, coretest.ErrStubFailed
	}
	return nil, nil
}
