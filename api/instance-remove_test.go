package api

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// addTestInstance adds an instance whose folder name differs from the given
// name, as every real one does.
func addTestInstance(t *testing.T, given string) {
	t.Helper()
	key := func(k string) string { return core.JoinKey(core.InstancesWord, given, k) }
	core.Conf.Set(key("name"), given+"-12345678")
	core.Conf.Set(key("accessAddress"), "http://localhost:4001")
	core.Conf.Set(key("image"), "eln-image-3.1.2")
	core.Conf.Set(key("port"), 4001)
	if err := core.WriteConfig(false); err != nil {
		t.Fatal(err)
	}
}

// The dashboard removes the instance it shows, which is the selected one:
// the removal goes ahead, and once it succeeded the first instance that is
// not retired (by name) is the selected one, saved.
func TestRemoveSelectedInstanceSelectsAnother(t *testing.T) {
	defer apiTestSetup(t)()
	addTestInstance(t, "zeta")
	addTestInstance(t, "main")
	addTestInstance(t, "alpha")
	core.SetRetired("alpha", &core.Retired{Since: "2026-01-01", ReplacedBy: "main"})

	rec := doRequest(t, "DELETE", "/api/instances/testinst", "")
	if status, msg := streamStatus(t, rec); rec.Code != http.StatusOK || status != "success" {
		t.Fatalf("remove the selected instance: %d %q %q", rec.Code, status, msg)
	}
	if got := core.SelectedInstance(); got != "main" {
		t.Errorf("selected after removal = %q, want main (alpha is retired)", got)
	}
	if got := core.Conf.GetString(core.JoinKey(core.StateWord, core.SelectorWord)); got != "main" {
		t.Errorf("saved selection = %q, want main", got)
	}
	if slicesHas(core.AllInstances(), "testinst") {
		t.Error("the removed instance is still configured")
	}
}

func slicesHas(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// A removal that fails leaves the selection as it was; the only instance
// is refused; a dry run changes nothing.
func TestRemoveSelectedInstanceKeepsSelectionOnFailure(t *testing.T) {
	defer apiTestSetup(t)()
	rec := doRequest(t, "DELETE", "/api/instances/testinst", "")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "only instance") {
		t.Errorf("the only instance: %d %s", rec.Code, rec.Body)
	}

	addTestInstance(t, "main")
	failing := core.CallVirtualizerDir
	core.CallVirtualizerDir = func(dir string, args []string) error {
		if strings.Contains(strings.Join(args, " "), "down") {
			return errors.New("docker is not answering")
		}
		return failing(dir, args)
	}
	rec = doRequest(t, "DELETE", "/api/instances/testinst", "")
	if status, _ := streamStatus(t, rec); status != "error" {
		t.Errorf("a failed removal answered %q", status)
	}
	if got := core.SelectedInstance(); got != "testinst" {
		t.Errorf("selected after a failed removal = %q, want testinst", got)
	}
	core.CallVirtualizerDir = failing

	rec = doRequest(t, "DELETE", "/api/instances/testinst?dry-run=true", "")
	if status, _ := streamStatus(t, rec); status != "success" {
		t.Errorf("dry run answered %q", status)
	}
	if got := core.SelectedInstance(); got != "testinst" {
		t.Errorf("selected after a dry run = %q, want testinst", got)
	}
	if !slicesHas(core.AllInstances(), "testinst") {
		t.Error("a dry run removed the instance")
	}
}
