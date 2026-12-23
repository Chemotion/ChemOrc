package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/Chemotion/chemOrc/engine/parcel"
	"go.yaml.in/yaml/v3"
)

// The dashboard hands out the parcel request of an instance as a file, also
// for an instance below the ELN minimum (the request is how an air-gapped
// one gets to ELN 4), and lists the versions it can name.
func TestParcelRequestAPI(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(core.JoinPath(instDir, core.ComposeFilename), []byte("services:\n  eln:\n    image: eln-image-3.1.2\n")); err != nil {
		t.Fatal(err)
	}
	origExec, origFS := core.ExecCommandDir, config.DefaultConfigsFS
	t.Cleanup(func() { core.ExecCommandDir, config.DefaultConfigsFS = origExec, origFS })
	embedded := "services:\n  eln:\n    image: c:eln-" + core.LatestForThisCLIRelease + "\n  db:\n    image: c:db-1\n"
	config.DefaultConfigsFS = fstest.MapFS{"payload/compose.yml": &fstest.MapFile{Data: []byte(embedded)}}
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		if out, ok := coretest.AnswerPlatform(args, core.PlatformLinuxArm64, nil); ok {
			return out, nil
		}
		return origExec(dir, stdin, name, args...)
	}
	server := NewServer()

	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, httptest.NewRequest("GET", "/api/instances/testinst/parcel-request/targets", nil))
	var targets struct {
		Targets []parcelTarget `json:"targets"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &targets); rec.Code != http.StatusOK || err != nil ||
		len(targets.Targets) != 1 || targets.Targets[0] != (parcelTarget{Version: core.LatestForThisCLIRelease, Upgrade: true}) {
		t.Fatalf("targets: %d %s (%v)", rec.Code, rec.Body, err)
	}

	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, httptest.NewRequest("GET", "/api/instances/testinst/parcel-request", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("request: %d %s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Content-Disposition"); !strings.Contains(got, "testinst"+core.ParcelRequestSuffix) {
		t.Errorf("Content-Disposition = %q", got)
	}
	var req parcel.ParcelRequest
	if err := yaml.Unmarshal(rec.Body.Bytes(), &req); err != nil || req.Instance != "testinst" || req.Platform != core.PlatformLinuxArm64 ||
		req.TargetElnVersion != core.LatestForThisCLIRelease || len(req.Services) != 2 || req.Services["db"] != "c:db-1" {
		t.Errorf("request = %+v (%v)\n%s", req, err, rec.Body)
	}

	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, httptest.NewRequest("GET", "/api/instances/testinst/parcel-request?eln_version=3.1.2", nil))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("a version below the minimum: %d %s", rec.Code, rec.Body)
	}
}
