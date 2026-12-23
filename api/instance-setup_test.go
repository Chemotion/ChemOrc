package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// setupCompose is a compose file with every service of the ELN release, for
// the creation tests; it returns its path.
func setupCompose(t *testing.T) string {
	t.Helper()
	text := "services:\n  eln:\n    image: eln:4\n    ports:\n      - \"4000:4000\"\n  worker:\n    image: eln:4\n  db:\n    image: db:4\n"
	for _, l := range core.ServiceElnLinks {
		text += "  " + l.Service + ":\n    image: " + l.Service + ":1\n"
	}
	path := filepath.Join(t.TempDir(), "compose.yml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// requestBackgroundCreate asks for a creation whose download runs after the answer.
func requestBackgroundCreate(t *testing.T, extra string) (code int, body map[string]any) {
	t.Helper()
	orig := setupGateRetry
	setupGateRetry = 5 * time.Millisecond
	t.Cleanup(func() { setupGateRetry = orig })
	rec := doRequest(t, "POST", "/api/instances", `{"name":"bg","use":"`+setupCompose(t)+`","address":"http://localhost:4100","background":true`+extra+`}`)
	body = map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return rec.Code, body
}

// waitForSetup waits until the background job of the instance is over.
func waitForSetup(t *testing.T) {
	t.Helper()
	done := make(chan struct{})
	go func() { setupJobs.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the background setup did not end")
	}
}

func setupState(t *testing.T, name string) map[string]any {
	t.Helper()
	rec := doRequest(t, "GET", "/api/instances/"+name+"/setup", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("setup state: %d %s", rec.Code, rec.Body)
	}
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out
}

func TestOptionalServicesRouteListsThemWithTheirPurpose(t *testing.T) {
	defer apiTestSetup(t)()
	rec := doRequest(t, "GET", "/api/system/optional-services", "")
	var got []struct{ Name, Purpose string }
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("%d %s (%v)", rec.Code, rec.Body, err)
	}
	if len(got) != len(core.ServiceElnLinks) || got[0].Name == "" || got[0].Purpose == "" {
		t.Errorf("optional services: %v", got)
	}
}

// A creation in the background answers at once with the instance made; its
// images are downloaded and it is started afterwards, by itself.
func TestBackgroundCreateReturnsThenDownloadsAndStarts(t *testing.T) {
	defer apiTestSetup(t)()
	log := recordDocker(nil)
	code, body := requestBackgroundCreate(t, `,"skipServices":["spectra"],"start":true`)
	if code != http.StatusOK || body["state"] == nil {
		t.Fatalf("create: %d %v", code, body)
	}
	if !slices.Contains(core.AllInstances(), "bg") {
		t.Fatal("the instance is not made when the answer comes")
	}
	waitForSetup(t)
	if st := setupState(t, "bg"); st["state"] != "none" {
		t.Errorf("state after the job = %v", st)
	}
	if !log.has("up --no-start") || !log.has("up -d") {
		t.Errorf("setup calls: %v", log.calls)
	}
	models, _ := core.ServiceModels("bg")
	if models["spectra"].Enabled || !models["converter"].Enabled {
		t.Errorf("service model %v", models)
	}
}

// Without start, or with it false, the instance stays off once its images
// are there: the dashboard starts it when the user clicks Start.
func TestBackgroundCreateWithoutStartLeavesTheInstanceOff(t *testing.T) {
	for _, extra := range []string{``, `,"start":false`} {
		t.Run(extra, func(t *testing.T) {
			defer apiTestSetup(t)()
			log := recordDocker(nil)
			if code, body := requestBackgroundCreate(t, extra); code != http.StatusOK {
				t.Fatalf("create: %d %v", code, body)
			}
			waitForSetup(t)
			if !log.has("up --no-start") {
				t.Errorf("setup calls: %v", log.calls)
			}
			if log.has("up -d") {
				t.Errorf("started though not told to: %v", log.calls)
			}
			if st := setupState(t, "bg"); st["state"] != "none" || st["start"] != false {
				t.Errorf("state after the job = %v", st)
			}
		})
	}
}

func TestBackgroundSetupFailureIsShownAndCanBeRetried(t *testing.T) {
	defer apiTestSetup(t)()
	failing := true
	orig := core.CallVirtualizerDir
	core.CallVirtualizerDir = func(dir string, args []string) error {
		if failing && slices.Contains(args, "--no-start") {
			return os.ErrDeadlineExceeded
		}
		return orig(dir, args)
	}
	if code, body := requestBackgroundCreate(t, `,"start":false`); code != http.StatusOK {
		t.Fatalf("create: %d %v", code, body)
	}
	waitForSetup(t)
	st := setupState(t, "bg")
	if st["state"] != "failed" || !strings.Contains(st["error"].(string), "setup") {
		t.Fatalf("state after a failure = %v", st)
	}
	if !slices.Contains(core.AllInstances(), "bg") {
		t.Error("the instance went with the failed download")
	}
	failing = false
	rec := doRequest(t, "POST", "/api/instances/bg/setup", `{"start":false}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("retry: %d %s", rec.Code, rec.Body)
	}
	waitForSetup(t)
	if st := setupState(t, "bg"); st["state"] != "none" {
		t.Errorf("state after the retry = %v", st)
	}
}

func TestSetupRoutesRefuseWhatCannotBeDone(t *testing.T) {
	defer apiTestSetup(t)()
	if rec := doRequest(t, "POST", "/api/instances/nosuch/setup", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown instance: %d", rec.Code)
	}
	if rec := doRequest(t, "GET", "/api/instances/nosuch/setup", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown instance state: %d", rec.Code)
	}
	for body, want := range map[string]string{
		`{"name":"bg","skipServices":["eln"]}`:      "left out",
		`{"name":"bg","skipServices":["nonsense"]}`: "left out",
	} {
		rec := doRequest(t, "POST", "/api/instances", body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}
	if rec := doRequest(t, "POST", "/api/instances", `{"name":"bg","port":4000,"background":true,"use":"`+setupCompose(t)+`"}`); rec.Code == http.StatusOK {
		t.Errorf("a port of another instance was accepted: %s", rec.Body)
	}
	if slices.Contains(core.AllInstances(), "bg") {
		t.Error("a refused creation left an instance")
	}
}

func TestBackgroundCreateInADryRunStartsNothing(t *testing.T) {
	defer apiTestSetup(t)()
	log := recordDocker(nil)
	rec := doRequest(t, "POST", "/api/instances?dry-run=true", `{"name":"bg","use":"embedded","address":"http://localhost:4100","background":true}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "DRY-RUN") {
		t.Fatalf("dry run: %d %s", rec.Code, rec.Body)
	}
	waitForSetup(t)
	if slices.Contains(core.AllInstances(), "bg") || len(log.calls) > 0 {
		t.Errorf("a dry run changed something: %v %v", core.AllInstances(), log.calls)
	}
	if rec := doRequest(t, "POST", "/api/instances/testinst/setup?dry-run=true", ""); rec.Code != http.StatusOK {
		t.Errorf("dry-run retry: %d %s", rec.Code, rec.Body)
	}
	waitForSetup(t)
}
