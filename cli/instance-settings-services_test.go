package cli

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/config"
)

// manageServicesExtraTestFixture writes a minimal instance compose.yml so
// compose.ListInstanceServices (which resolveServiceName depends on) succeeds.
func manageServicesExtraTestFixture(t *testing.T) {
	t.Helper()
	instDir := core.WorkDir.Join(core.InstancesWord, "testinst-12345")
	if err := instDir.MkdirAll(); err != nil {
		t.Fatalf("failed to create instance dir: %v", err)
	}
	mockCompose := []byte(`version: '3.9'
services:
  db:
    image: postgres:15
  eln:
    image: complat/chemotion:eln-4.0.2
  ketchersvc:
    image: complat/chemotion:ketchersvc-4.0.2
`)
	if err := instDir.Join(core.ComposeFilename).WriteFile(mockCompose); err != nil {
		t.Fatalf("failed to write compose.yml: %v", err)
	}
}

// TestManageServicesEnableQuietModeNoArgs covers resolveServiceName's
// quiet-mode error path (cli/instance-settings-services.go) when no service name is
// given at all (the explicit-name path is TestInstanceServices in root_test.go).
func TestManageServicesEnableQuietModeNoArgs(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	manageServicesExtraTestFixture(t)

	rootCmd.SetArgs([]string{"--quiet", "instance", "settings", "services", "enable", "--name", "testinst"})
	if err := rootCmd.Execute(); err == nil {
		t.Errorf("expected an error for `manage services enable` with no service name in quiet mode")
	} else if !strings.Contains(err.Error(), "service name is required in quiet mode") {
		t.Errorf("unexpected error: %v", err)
	}
}

// TestManageServicesEnableInteractiveFallback covers resolveServiceName's
// interactive prompter.Select fallback when no positional service name is
// given and not in quiet mode.
func TestManageServicesEnableInteractiveFallback(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	manageServicesExtraTestFixture(t)

	var offeredServices []string
	prompter = stubPrompter{
		selectFn: func(options []string) string {
			offeredServices = append([]string{}, options...)
			if len(options) == 0 {
				return ""
			}
			return options[0]
		},
	}

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "settings", "services", "enable", "--name", "testinst"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("manage services enable (interactive) failed: %v", err)
		}
	})
	if len(offeredServices) == 0 {
		t.Fatalf("expected the interactive service picker to be offered a non-empty list")
	}
	if !strings.Contains(output, "successfully enabled") {
		t.Errorf("expected a success message for the picked service, got: %s", output)
	}
}

// TestManageServicesEnableInvalidName covers the "service not found"
// validation error (resolveServiceName) for a bad explicit name.
func TestManageServicesEnableInvalidName(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	manageServicesExtraTestFixture(t)

	rootCmd.SetArgs([]string{"instance", "settings", "services", "enable", "not-a-real-service", "--name", "testinst"})
	if err := rootCmd.Execute(); err == nil {
		t.Errorf("expected an error for an unknown service name")
	} else if !strings.Contains(err.Error(), "not found") {
		t.Errorf("unexpected error: %v", err)
	}
}

// servicesMatrixFixture adds a service matrix for the fixture's ELN 4.0.2:
// ketchersvc may also run ketchersvc-4.0.3.
func servicesMatrixFixture(t *testing.T) {
	t.Helper()
	manageServicesExtraTestFixture(t)
	fsys, ok := config.DefaultConfigsFS.(fstest.MapFS)
	if !ok {
		t.Fatal("testSetup's payload is not a MapFS")
	}
	fsys[core.MatrixPayloadPath] = &fstest.MapFile{Data: []byte(`schema: 1
releases:
  "4.0.2":
    services:
      db: {image: "postgres:15"}
      eln: {image: complat/chemotion:eln-4.0.2}
      ketchersvc:
        image: complat/chemotion:ketchersvc-4.0.2
        alternatives: [{image: complat/chemotion:ketchersvc-4.0.3}]
`)}
}

func runServices(t *testing.T, args ...string) error {
	t.Helper()
	rootCmd.SetArgs(append([]string{"--quiet", "instance", "settings", "services"}, append(args, "--name", "testinst")...))
	return rootCmd.Execute()
}

// In quiet mode version needs its target, refuses db, and pins an image
// outside the matrix only with --unsupported.
func TestServicesVersionQuietRules(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	servicesMatrixFixture(t)

	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"version", "ketchersvc"}, "second argument"},
		{[]string{"version", "db", "postgres:16"}, "full ELN upgrade"},
		{[]string{"version", "ketchersvc", "other/ketcher:1"}, "--unsupported"},
		{[]string{"version", "ketchersvc", "9.9"}, "allowed: complat/chemotion:ketchersvc-4.0.2, complat/chemotion:ketchersvc-4.0.3"},
		{[]string{"rollback", "ketchersvc"}, "no previous image"},
	} {
		if err := runServices(t, c.args...); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: err = %v, want %q", c.args, err, c.want)
		}
	}
}

// A version by its tag pins the matrix's image; rollback goes back.
func TestServicesVersionAndRollback(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	servicesMatrixFixture(t)

	if err := runServices(t, "version", "ketchersvc", "4.0.3"); err != nil {
		t.Fatal(err)
	}
	m, _ := core.ServiceModels("testinst")
	if m["ketchersvc"].Image != "complat/chemotion:ketchersvc-4.0.3" || m["ketchersvc"].PreviousImage != "complat/chemotion:ketchersvc-4.0.2" {
		t.Fatalf("model = %+v", m["ketchersvc"])
	}
	if err := runServices(t, "rollback", "ketchersvc"); err != nil {
		t.Fatal(err)
	}
	m, _ = core.ServiceModels("testinst")
	if m["ketchersvc"].Image != "" || m["ketchersvc"].PreviousImage != "complat/chemotion:ketchersvc-4.0.3" {
		t.Fatalf("model after rollback = %+v", m["ketchersvc"])
	}
	if err := runServices(t, "version", "ketchersvc", "other/ketcher:1", "--unsupported"); err != nil {
		t.Fatal(err)
	}
	if m, _ = core.ServiceModels("testinst"); !m["ketchersvc"].Unsupported {
		t.Errorf("model = %+v", m["ketchersvc"])
	}
}

func TestServiceListLines(t *testing.T) {
	lines := strings.Join(serviceListLines([]compose.ServiceDetail{
		{ServiceStatus: compose.ServiceStatus{Name: "spectra", Enabled: true, Image: "s:2", Default: "s:1", ImageWhy: "pinned"},
			Product: "chem-spectra-app 1.7.0", Pin: "s:2", PreviousImage: "s:1", Movable: true,
			Options: []compose.ServiceOption{{Image: "s:1", Product: "chem-spectra-app 1.6.0", Relation: "older"}, {Image: "s:2", Relation: "current"}},
			Runtime: compose.ServiceRuntime{State: "running", Health: "healthy"}},
		{ServiceStatus: compose.ServiceStatus{Name: "db", Enabled: true, Image: "d:1", Default: "d:1"}},
	}), "\n")
	for _, want := range []string{"spectra: on, running, healthy", "runs s:2 (chem-spectra-app 1.7.0) [pinned]", "matrix default: s:1",
		"allowed: s:1 (chem-spectra-app 1.6.0, older)", "previous: s:1", "db: on, no container", "changes only with a full ELN upgrade"} {
		if !strings.Contains(lines, want) {
			t.Errorf("lacks %q:\n%s", want, lines)
		}
	}
}
