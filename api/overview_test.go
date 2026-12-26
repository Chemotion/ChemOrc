package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
)

type overviewEntry struct {
	Name, Status, Address, ServicesError string
	Services                             []struct{ Name, Source string }
	BackupFreshness                      *struct{ Limit string }
}

// The overview has every instance, in order, with its address, its status and
// the optional services the Services page counts for it. One without its files
// says so and doesn't keep the others from being shown.
func TestOverviewOfAllInstances(t *testing.T) {
	defer apiTestSetup(t)()
	server := NewServer()
	const files = "services:\n  db:\n    image: d\n  eln:\n    image: e\n  spectra:\n    image: s\n  msconvert:\n    image: m\n  converter:\n    image: c\n"
	add := func(name string) {
		core.Conf.Set(core.JoinKey(core.InstancesWord, name, "name"), name+"-1")
		core.Conf.Set(core.JoinKey(core.InstancesWord, name, "accessAddress"), "http://"+name+".example.org")
	}
	for _, name := range []string{"a", "b", "c", "d", "e", "nofiles"} {
		add(name)
		if name == "nofiles" {
			continue
		}
		dir := core.WorkPath(core.InstancesWord, name+"-1")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := core.WriteFileDefault(core.JoinPath(dir, core.ComposeFilename), []byte(files)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := compose.ToggleService("b", "converter", false); err != nil {
		t.Fatal(err)
	}

	// the proxy is reached at https; c is kept out of it
	proxyFile := core.ProxyCompanion.ComposePath()
	if err := os.MkdirAll(filepath.Dir(proxyFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(proxyFile, []byte(core.ProxyPublicKey+":\n  scheme: https\n  port: 443\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	core.Conf.Set(core.JoinKey(core.InstancesWord, "c", core.NoProxyKey), true)

	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, httptest.NewRequest("GET", "/api/system/overview", nil))
	var got []overviewEntry
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("%d %s (%v)", rec.Code, rec.Body, err)
	}
	var names []string
	for _, i := range got {
		names = append(names, i.Name)
		if i.Status == "" || i.BackupFreshness == nil || i.Services == nil {
			t.Errorf("%s is not complete: %+v", i.Name, i)
		}
		if (i.ServicesError != "") != (i.Name == "nofiles" || i.Name == "testinst") {
			t.Errorf("%s: services error %q", i.Name, i.ServicesError)
		}
		if i.Name == "testinst" || i.Name == "nofiles" {
			continue
		}
		scheme := "https://"
		if i.Name == "c" {
			scheme = "http://"
		}
		if i.Address != scheme+i.Name+".example.org" {
			t.Errorf("%s: address %q", i.Name, i.Address)
		}
		sources := map[string]string{}
		for _, s := range i.Services {
			sources[s.Name] = s.Source
		}
		// the same as the Services page
		want := map[string]string{}
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, httptest.NewRequest("GET", "/api/instances/"+i.Name+"/services", nil))
		var details []struct {
			Name, Source string
			Optional     bool
			GoesWith     string `json:"goes_with"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &details); err != nil {
			t.Fatalf("%s: %s (%v)", i.Name, rec.Body, err)
		}
		for _, d := range details {
			if d.Optional && d.GoesWith == "" {
				want[d.Name] = d.Source
			}
		}
		if len(want) != 2 || !reflect.DeepEqual(sources, want) {
			t.Errorf("%s: services %v, the Services page has %v", i.Name, sources, want)
		}
		if off := sources["converter"] == core.ServiceOff; off != (i.Name == "b") {
			t.Errorf("%s: converter %q", i.Name, sources["converter"])
		}
	}
	if want := []string{"a", "b", "c", "d", "e", "nofiles", "testinst"}; !reflect.DeepEqual(names, want) {
		t.Errorf("instances %v, want %v", names, want)
	}
}

// Without an instance the answer is an empty list.
func TestOverviewWithoutInstances(t *testing.T) {
	defer apiTestSetup(t)()
	server := NewServer()
	core.Conf.Set(core.InstancesWord, map[string]any{})
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, httptest.NewRequest("GET", "/api/system/overview", nil))
	var got []overviewEntry
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got == nil || len(got) != 0 {
		t.Errorf("%d %s (%v)", rec.Code, rec.Body, err)
	}
}
