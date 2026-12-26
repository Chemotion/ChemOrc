package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/config"
)

func servicesAPIFixture(t *testing.T) http.Handler {
	t.Helper()
	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatal(err)
	}
	compose := "services:\n  db:\n    image: postgres:15\n  eln:\n    image: complat/chemotion:eln-4.0.2\n  spectra:\n    image: complat/chemotion:spectra-4.0.1\n"
	if err := core.WriteFileDefault(core.JoinPath(instDir, core.ComposeFilename), []byte(compose)); err != nil {
		t.Fatal(err)
	}
	return NewServer()
}

func post(t *testing.T, server http.Handler, path, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// The list carries the per-service detail; version and rollback refuse
// what they can't do with 400 and the reason.
func TestServiceVersionAPI(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	server := servicesAPIFixture(t)

	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, httptest.NewRequest("GET", "/api/instances/testinst/services", nil))
	var details []compose.ServiceDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &details); err != nil || len(details) != 3 {
		t.Fatalf("details %v err %v: %s", details, err, rec.Body)
	}
	for _, d := range details {
		if d.Purpose == "" || d.Purpose != core.ServicePurpose(d.Name) {
			t.Errorf("%s: purpose %q", d.Name, d.Purpose)
		}
		if d.Name == "db" && d.Movable {
			t.Error("db is movable")
		}
		if d.Name == "spectra" && (!d.Movable || d.Image != "complat/chemotion:spectra-4.0.1") {
			t.Errorf("spectra = %+v", d)
		}
	}

	for _, c := range []struct{ path, body, want string }{
		{"/api/instances/testinst/services/spectra/version", `{}`, "target"},
		{"/api/instances/testinst/services/db/version", `{"target":"postgres:16"}`, "full ELN upgrade"},
		{"/api/instances/testinst/services/spectra/version", `{"target":"other/spectra:1"}`, "service matrix"},
		{"/api/instances/testinst/services/spectra/rollback", ``, "no previous image"},
	} {
		code, out := post(t, server, c.path, c.body)
		if errText, _ := out["error"].(string); code != http.StatusBadRequest || !strings.Contains(errText, c.want) {
			t.Errorf("%s %s: %d %v, want 400 %q", c.path, c.body, code, out, c.want)
		}
	}
}

// The known-bad notice is shown until the dashboard clears it.
func TestKnownBadImagesNotice(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	orig := applyKnownBadImages
	t.Cleanup(func() { applyKnownBadImages = orig; knownBad.notices = nil })
	applyKnownBadImages = func() []engine.KnownBadImages {
		return []engine.KnownBadImages{{Instance: "testinst", Changes: []compose.ImageChange{{Service: "ketchersvc", Image: "k:2", Reason: "renders blank", Current: "k:1"}}}}
	}
	rememberKnownBadImages()
	server := NewServer()
	info := func() []any {
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, httptest.NewRequest("GET", "/api/system/info", nil))
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		notices, _ := out["knownBadImages"].([]any)
		return notices
	}
	if got := info(); len(got) != 1 || !strings.Contains(got[0].(string), "k:1 is known to be bad") {
		t.Fatalf("notices = %v", got)
	}
	if code, _ := post(t, server, "/api/system/known-bad-images/clear", ""); code != http.StatusOK {
		t.Fatalf("clear: %d", code)
	}
	if got := info(); len(got) != 0 {
		t.Errorf("not cleared: %v", got)
	}
}

// The dashboard's system info carries the notice that GitHub has not been
// reached for over a week, and nothing otherwise.
func TestSystemInfoCarriesTheGitHubNotice(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	server := NewServer()
	notice := func() string {
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, httptest.NewRequest("GET", "/api/system/info", nil))
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		s, _ := out["githubNotice"].(string)
		return s
	}
	if got := notice(); got != "" {
		t.Errorf("notice without a failure: %q", got)
	}
	key := func(k string) string { return core.JoinKey(core.StateWord, k) }
	core.Conf.Set(key(core.GitHubReachedKey), time.Now().Add(-10*24*time.Hour))
	core.Conf.Set(key(core.GitHubFailingSinceKey), time.Now().Add(-time.Hour))
	if got := notice(); !strings.Contains(got, "has not reached GitHub since") {
		t.Errorf("notice = %q", got)
	}
}

// msconvert goes on and off with spectra: the toggle refuses it with 400
// and names the service to switch.
func TestToggleOfAServiceThatGoesWithAnotherIsRefused(t *testing.T) {
	defer apiTestSetup(t)()
	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatal(err)
	}
	compose := "services:\n  db:\n    image: postgres:15\n  eln:\n    image: complat/chemotion:eln-4.0.2\n  spectra:\n    image: complat/chemotion:spectra-4.0.1\n  msconvert:\n    image: complat/chemotion:msconvert-4.0.1\n"
	if err := core.WriteFileDefault(core.JoinPath(instDir, core.ComposeFilename), []byte(compose)); err != nil {
		t.Fatal(err)
	}
	code, out := post(t, NewServer(), "/api/instances/testinst/services/msconvert/toggle", ``)
	if errText, _ := out["error"].(string); code != http.StatusBadRequest || errText != "msconvert goes on and off with spectra: switch spectra instead." {
		t.Errorf("%d %v", code, out)
	}
}

// The files of the list that no service owns say what they hold.
func TestConfigListDescribesTheOwnerlessFiles(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	server := servicesAPIFixture(t)

	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, httptest.NewRequest("GET", "/api/instances/testinst/configs", nil))
	var files []config.ConfigFileInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &files); err != nil || len(files) == 0 {
		t.Fatalf("files %v err %v: %s", files, err, rec.Body)
	}
	for _, f := range files {
		want := map[string]string{core.InstanceEnvFilename: core.EnvFilePurpose, core.WelcomeMessageFile: core.WelcomeMessagePurpose}[f.Name]
		if f.Purpose != want {
			t.Errorf("%s: purpose %q, want %q", f.Name, f.Purpose, want)
		}
	}
}
