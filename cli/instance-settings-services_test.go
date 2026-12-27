package cli

import (
	"os"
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
	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(instDir); err != nil {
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
  spectra:
    image: complat/chemotion:spectra-4.0.1
  msconvert:
    image: complat/chemotion:msconvert-4.0.1
`)
	if err := core.WriteFileDefault(core.JoinPath(instDir, core.ComposeFilename), mockCompose); err != nil {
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
	// a service that goes with another one names that one
	if _, err := resolveServiceName("testinst", []string{"msconvert"}); err == nil || !strings.Contains(err.Error(), "goes on and off with spectra") {
		t.Errorf("msconvert: %v", err)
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
		{Name: "spectra", Enabled: true, Source: core.ServiceHere, Image: "s:2", Default: "s:1", ImageWhy: "pinned",
			Product: "chem-spectra-app 1.7.0", Pin: "s:2", PreviousImage: "s:1", Movable: true,
			Options: []compose.ServiceOption{{Image: "s:1", Product: "chem-spectra-app 1.6.0", Relation: "older"}, {Image: "s:2", Relation: "current"}},
			Runtime: compose.ServiceRuntime{State: "running", Health: "healthy"}},
		{Name: "db", Enabled: true, Source: core.ServiceHere, Image: "d:1", Default: "d:1"},
		{Name: "converter", Source: core.ServiceElsewhere, Address: "https://c.example.org/", Image: "c:1"},
		{Name: "pdftext", Enabled: true, Unused: true, Source: core.ServiceElsewhere, Address: "http://p:8080", Image: "p:1"},
		{Name: "ketchersvc", Source: core.ServiceOff, Address: "https://k.example.org/render", Image: "k:1"},
	}), "\n")
	for _, want := range []string{"spectra: on, running, healthy", "runs s:2 (chem-spectra-app 1.7.0)\n    chosen for this instance", "this ELN release comes with: s:1",
		"allowed: s:1 (chem-spectra-app 1.6.0, older)", "previous: s:1", "db: on, no container",
		"converter: on, from another server\n    address: https://c.example.org/\n    here it would run c:1", "services address pdftext http://p:8080` removes it",
		"ketchersvc: off, no container\n    came from: https://k.example.org/render", "changes only with a full ELN upgrade"} {
		if !strings.Contains(lines, want) {
			t.Errorf("lacks %q:\n%s", want, lines)
		}
	}
	if strings.Contains(lines, "runs d:1\n    chosen") {
		t.Errorf("a service on the release's own image needs no reason:\n%s", lines)
	}
	if got := imageWhyText(compose.ImageKnownBad, "blank"); got != "used because the release's own image has a known problem: blank" {
		t.Errorf("known bad: %q", got)
	}
}

// address gives the ELN another server and here the container back; disable
// and enable keep the address.
func TestServicesAddress(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	servicesMatrixFixture(t)
	use := func() compose.ServiceStatus {
		t.Helper()
		services, err := compose.ListInstanceServices("testinst")
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range services {
			if s.Name == "ketchersvc" {
				return s
			}
		}
		return compose.ServiceStatus{}
	}
	const address = "https://ketcher.example.org/render/"
	for _, step := range []struct {
		args    []string
		source  string
		address string
	}{
		{[]string{"address", "ketchersvc", "https://ketcher.example.org"}, core.ServiceElsewhere, address},
		{[]string{"disable", "ketchersvc"}, core.ServiceOff, address},
		{[]string{"enable", "ketchersvc"}, core.ServiceElsewhere, address},
		{[]string{"address", "ketchersvc", "here"}, core.ServiceHere, ""},
	} {
		if err := runServices(t, step.args...); err != nil {
			t.Fatalf("%v: %v", step.args, err)
		}
		if s := use(); s.Source != step.source || s.Address != step.address {
			t.Errorf("after %v: %+v", step.args, s)
		}
	}
	for _, args := range [][]string{{"address", "ketchersvc"}, {"address", "ketchersvc", "ketcher.example.org"}, {"address", "eln", "https://x.org"}} {
		if err := runServices(t, args...); err == nil {
			t.Errorf("%v was taken", args)
		}
	}
}

func TestInstanceServices(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	// Write mock compose files so that services list works
	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatalf("failed to create temp instDir: %v", err)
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
	if err := core.WriteFileDefault(core.JoinPath(instDir, core.ComposeFilename), mockCompose); err != nil {
		t.Fatalf("failed to write compose.yml: %v", err)
	}

	// 1. List services
	outList := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "settings", "services", "list", "--name", "testinst"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outList, "without it: "+core.ServiceStops("ketchersvc")) {
		t.Errorf("list services should say what stops working, output: %s", outList)
	}
	if !strings.Contains(outList, "ketchersvc: on,") {
		t.Errorf("list services failed, output: %s", outList)
	}

	// 2. Disable ketchersvc
	outDisable := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "settings", "services", "disable", "ketchersvc", "--name", "testinst"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outDisable, "ketchersvc is off: "+core.ServiceStops("ketchersvc")) {
		t.Errorf("disable should say what stops working, output: %s", outDisable)
	}
	if !strings.Contains(outDisable, "Service ketchersvc successfully disabled") {
		t.Errorf("disable service failed, output: %s", outDisable)
	}

	// 3. Verify ketchersvc is disabled in the services list
	outList2 := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "settings", "services", "list", "--name", "testinst"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outList2, "ketchersvc: off,") {
		t.Errorf("verifying disabled service failed, output: %s", outList2)
	}

	// 4. Enable ketchersvc
	outEnable := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "settings", "services", "enable", "ketchersvc", "--name", "testinst"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outEnable, "Service ketchersvc successfully enabled") {
		t.Errorf("enable service failed, output: %s", outEnable)
	}

	// 5. Verify ketchersvc is enabled again
	outList3 := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "settings", "services", "list", "--name", "testinst"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outList3, "ketchersvc: on,") {
		t.Errorf("verifying enabled service failed, output: %s", outList3)
	}
}

// Quiet mode prints nothing when a service goes off: the line about what
// stops working goes to the log only.
func TestInstanceServicesQuietIsSilent(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatal(err)
	}
	compose := "services:\n  db:\n    image: postgres:15\n  eln:\n    image: complat/chemotion:eln-4.0.2\n  ketchersvc:\n    image: complat/chemotion:ketchersvc-4.0.2\n"
	if err := core.WriteFileDefault(core.JoinPath(instDir, core.ComposeFilename), []byte(compose)); err != nil {
		t.Fatal(err)
	}
	// InitLog (run by captureOutput) reads quiet from os.Args
	origArgs := os.Args
	os.Args = append(append([]string{}, origArgs...), "--quiet")
	defer func() { os.Args = origArgs; core.InitLog() }()
	out := captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "instance", "settings", "services", "disable", "ketchersvc", "--name", "testinst"})
		if err := rootCmd.Execute(); err != nil {
			t.Errorf("disable: %v", err)
		}
	})
	if strings.TrimSpace(out) != "" {
		t.Errorf("quiet mode printed: %q", out)
	}
}
