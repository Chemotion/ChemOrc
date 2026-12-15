package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// An instance whose creation is still running is in the in-memory config but
// is not one yet: the list leaves it out and a switch to it is refused with
// that reason (the dashboard, answering meanwhile, must not offer or select
// it; a failed creation takes it back out).
func TestInstanceBeingCreatedIsNeitherListedNorSwitchable(t *testing.T) {
	defer apiTestSetup(t)()
	core.Conf.Set(core.JoinKey(core.InstancesWord, "half", "name"), "half-1")
	done := core.MarkInstanceCreating("half")

	rec := doRequest(t, "GET", "/api/instances", "")
	var names []string
	if err := json.Unmarshal(rec.Body.Bytes(), &names); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s (%v)", rec.Code, rec.Body, err)
	}
	for _, n := range names {
		if n == "half" {
			t.Errorf("the list has the instance being created: %v", names)
		}
	}
	rec = doRequest(t, "POST", "/api/instances/half/switch", "")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "still being created") {
		t.Errorf("switch to an instance being created: %d %s", rec.Code, rec.Body)
	}
	if core.SelectedInstance() == "half" {
		t.Error("the switch took effect")
	}

	// once its creation failed and it is gone, the refusal says so
	done()
	_ = core.Conf.Replace(core.JoinKey(core.InstancesWord, "half"), nil)
	rec = doRequest(t, "POST", "/api/instances/half/switch", "")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "no instance called half") {
		t.Errorf("switch to an instance that doesn't exist: %d %s", rec.Code, rec.Body)
	}
}

// With no instance the list is [], not null (the dashboard reads its length).
func TestInstanceListIsAnEmptyArrayWithoutInstances(t *testing.T) {
	defer apiTestSetup(t)()
	_ = core.Conf.Replace(core.InstancesWord, nil)
	rec := doRequest(t, "GET", "/api/instances", "")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Errorf("list without instances: %d %q", rec.Code, rec.Body)
	}
}
