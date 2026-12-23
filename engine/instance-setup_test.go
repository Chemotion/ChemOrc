package engine

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

func TestOptionalServicesNameEveryOptionalServiceWithItsPurpose(t *testing.T) {
	got := OptionalServices()
	if len(got) != len(core.ServiceElnLinks) {
		t.Fatalf("OptionalServices has %d entries, want %d", len(got), len(core.ServiceElnLinks))
	}
	for _, s := range got {
		if s.Name == "" || s.Purpose == "" {
			t.Errorf("optional service %+v lacks a name or a purpose", s)
		}
		if slices.Contains([]string{core.PrimaryService, core.ServiceWorker, core.ServiceDB}, s.Name) {
			t.Errorf("core service %s is listed as optional", s.Name)
		}
	}
}

func TestServiceModelWithoutSwitchesTheNamedServicesOff(t *testing.T) {
	raw, err := ServiceModelWithout([]string{"spectra", "pdftext", "spectra"})
	if err != nil {
		t.Fatal(err)
	}
	var model map[string]core.ServiceModel
	if err := json.Unmarshal([]byte(raw), &model); err != nil {
		t.Fatal(err)
	}
	if len(model) != 2 || model["spectra"].Enabled || model["pdftext"].Enabled {
		t.Errorf("model = %v, want spectra and pdftext off and nothing else", model)
	}
	if raw, err := ServiceModelWithout(nil); err != nil || raw != "" {
		t.Errorf("nothing skipped = %q, %v; want no model", raw, err)
	}
	for _, bad := range []string{core.PrimaryService, core.ServiceDB, "nonsense"} {
		if _, err := ServiceModelWithout([]string{bad}); err == nil {
			t.Errorf("skipping %s was accepted", bad)
		}
	}
}

// the compose file of the setup tests: the eln service and one optional one
const setupTestCompose = `services:
  eln:
    image: chemotion/eln:4.2.3
    ports:
      - "4000:4000"
  spectra:
    image: chemotion/spectra:1
`

func setupTestInstance(t *testing.T, details map[string]string) (calls *[]string) {
	t.Helper()
	coretest.CoreTestFixture(t)
	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	origCall, origExec := core.CallVirtualizerDir, core.ExecCommand
	t.Cleanup(func() { core.CallVirtualizerDir, core.ExecCommand = origCall, origExec })
	var got []string
	core.CallVirtualizerDir = func(_ string, args []string) error {
		got = append(got, strings.Join(args, " "))
		return nil
	}
	core.ExecCommand = func(_ io.Reader, _ string, _ ...string) ([]byte, error) {
		return []byte("Error: No such volume"), errors.New("exit status 1")
	}
	compose := filepath.Join(t.TempDir(), "compose.yml")
	if err := core.WriteFileDefault(compose, []byte(setupTestCompose)); err != nil {
		t.Fatal(err)
	}
	details["givenName"], details["name"], details["accessAddress"], details["use"] = "late", "late-abc12", "http://localhost", compose
	if err := InstanceCreate(details); err != nil {
		t.Fatalf("InstanceCreate: %v", err)
	}
	return &got
}

func TestInstanceCreateCanLeaveTheDownloadForLater(t *testing.T) {
	calls := setupTestInstance(t, map[string]string{DetailDeferSetup: "true"})
	for _, c := range *calls {
		if strings.Contains(c, "pull") || strings.Contains(c, "up") {
			t.Errorf("a deferred creation ran %q", c)
		}
	}
	if !slices.Contains(core.AllInstances(), "late") {
		t.Error("the instance is not in the configuration")
	}
	if _, err := os.Stat(core.WorkPath(core.InstancesWord, "late-abc12", core.ComposeFilename)); err != nil {
		t.Errorf("the compose file is missing: %v", err)
	}
}

func TestInstanceCreateWithoutOptionalServicesTurnsThemOff(t *testing.T) {
	raw, err := ServiceModelWithout([]string{"spectra"})
	if err != nil {
		t.Fatal(err)
	}
	setupTestInstance(t, map[string]string{DetailServiceModel: raw, DetailDeferSetup: "true"})
	models, err := core.ServiceModels("late")
	if err != nil {
		t.Fatal(err)
	}
	if models["spectra"].Enabled {
		t.Error("spectra stayed on")
	}
	if !models[core.PrimaryService].Enabled {
		t.Error("the eln service is off")
	}
}

func TestInstanceSetupDownloadsTheImagesAndMakesTheContainers(t *testing.T) {
	calls := setupTestInstance(t, map[string]string{DetailDeferSetup: "true"})
	*calls = nil
	if err := InstanceSetup("late"); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(*calls, "\n")
	if !strings.Contains(joined, "up --no-start") {
		t.Errorf("setup made no containers: %q", joined)
	}
}

func TestInstanceSetupReportsAFailedStep(t *testing.T) {
	setupTestInstance(t, map[string]string{DetailDeferSetup: "true"})
	core.CallVirtualizerDir = func(_ string, args []string) error {
		if slices.Contains(args, "up") {
			return coretest.ErrStubFailed
		}
		return nil
	}
	if err := InstanceSetup("late"); err == nil {
		t.Fatal("a failed compose up was not reported")
	}
	if err := InstanceSetup("nope"); err == nil {
		t.Error("an unknown instance was accepted")
	}
}
