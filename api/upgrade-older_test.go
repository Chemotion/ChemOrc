package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/config"
)

// An upgrade to an older ELN is refused before it downloads, stops or takes
// a snapshot of anything, whatever the action.
func TestAPIUpgradeToAnOlderELNIsRefusedFirst(t *testing.T) {
	defer apiTestSetup(t)()
	core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "image"), "complat/chemotion:eln-4.0.3")
	origFS := config.DefaultConfigsFS
	defer func() { config.DefaultConfigsFS = origFS }()
	config.DefaultConfigsFS = fstest.MapFS{"payload/compose.yml": &fstest.MapFile{
		Data: []byte("services:\n  eln:\n    image: complat/chemotion:eln-4.0.2\n"),
	}}
	apiTestRunningState = true
	server := NewServer()
	for _, action := range []string{"all", "prepare", "pull-only"} {
		req := httptest.NewRequest("POST", "/api/instances/testinst/upgrade", strings.NewReader(`{"use":"embedded","action":"`+action+`"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "never goes back") {
			t.Errorf("%s: status %d: %s", action, rec.Code, rec.Body.String())
		}
	}
	if !apiTestRunningState {
		t.Error("the instance was stopped for an upgrade that is refused")
	}
	entries, _ := os.ReadDir(core.WorkDir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), core.ComposeFilename) {
			t.Errorf("a compose file was left behind: %s", e.Name())
		}
	}
}
