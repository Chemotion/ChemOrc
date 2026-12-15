package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
)

// GET /api/system/compose-sources gives the list engine builds for the CLI
// menu: the built-in file first and the default, a newer ELN only as a
// not-selectable note, the own file last; for an upgrade the instance's
// version is marked current.
func TestComposeSourcesAPI(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	server := NewServer()
	get := func(query string) (int, engine.ComposeSourceList) {
		req := httptest.NewRequest("GET", "/api/system/compose-sources"+query, nil)
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		var list engine.ComposeSourceList
		_ = json.Unmarshal(rec.Body.Bytes(), &list)
		return rec.Code, list
	}

	core.Conf.Set(core.JoinKey(core.StateWord, "latest_eln"), "4.99.0")
	code, list := get("?for=new")
	if code != http.StatusOK || len(list.Sources) < 3 {
		t.Fatalf("for=new: %d %+v", code, list)
	}
	if first := list.Sources[0]; first.Kind != engine.ComposeSourceBuiltIn || first.Version != core.LatestForThisCLIRelease || !first.Selectable {
		t.Errorf("first source = %+v", first)
	}
	if list.Default != list.Sources[0].Value {
		t.Errorf("default %q is not the built-in file %q", list.Default, list.Sources[0].Value)
	}
	if last := list.Sources[len(list.Sources)-1]; last.Kind != engine.ComposeSourceOwn || !last.Selectable {
		t.Errorf("last source = %+v", last)
	}
	newer := list.Newer()
	if newer == nil || newer.Selectable || newer.Version != "4.99.0" || newer.Value != "" {
		t.Errorf("newer entry = %+v", newer)
	}

	core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "image"), "ptrxyz/chemotion:eln-"+core.LatestForThisCLIRelease)
	code, list = get("?for=upgrade&instance=testinst")
	if code != http.StatusOK || !list.Sources[0].Current {
		t.Errorf("for=upgrade: %d, built-in not marked current: %+v", code, list.Sources)
	}

	for _, query := range []string{"?for=upgrade", "?for=upgrade&instance=nosuch", "?for=sideways"} {
		if code, _ := get(query); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", query, code)
		}
	}
}
