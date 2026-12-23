package cli

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/parcel"
)

// parcelTestStubDockerSaveLoad layers a "docker save"/"docker load" stub on
// top of testSetup's default ExecCommandDir mock, which otherwise just
// returns a generic success with no file written - parcel.ExportParcel needs
// a real file at the "-o" path to checksum/bundle.
func parcelTestStubDockerSaveLoad(t *testing.T) {
	t.Helper()
	origExecCommandDir := core.ExecCommandDir
	t.Cleanup(func() { core.ExecCommandDir = origExecCommandDir })
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		if len(args) > 0 && args[0] == "save" {
			for i, a := range args {
				if a == "-o" && i+1 < len(args) {
					_ = os.WriteFile(args[i+1], []byte("fake docker save tar content"), 0644)
				}
			}
			return nil, nil
		}
		if len(args) > 0 && args[0] == "load" {
			return nil, nil
		}
		return origExecCommandDir(dir, stdin, name, args...)
	}
}

// TestAdvancedParcelExportCLI closes a zero-coverage gap: `system maintain parcel
// export` had no CLI-layer test at all before this.
func TestAdvancedParcelExportCLI(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	parcelTestStubDockerSaveLoad(t)

	composePath := filepath.Join(t.TempDir(), "compose.yml")
	if err := os.WriteFile(composePath, []byte("services:\n  eln:\n    image: eln-image:4.0.0\n    ports:\n      - \"4000:4000\"\n"), 0644); err != nil {
		t.Fatalf("failed to write fixture compose file: %v", err)
	}
	outPath := filepath.Join(t.TempDir(), "test.parcel.tar")

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "system", "maintain", "parcel", "export", "--use", composePath, "--out", outPath})
		if err := rootCmd.Execute(); err != nil {
			t.Errorf("system maintain parcel export failed: %v", err)
		}
	})
	if !strings.Contains(output, "Parcel written to") {
		t.Errorf("expected a success message, got: %s", output)
	}
	if _, err := os.Stat(outPath); err != nil {
		t.Errorf("expected the parcel file to exist at %s: %v", outPath, err)
	}
	if _, err := os.Stat(outPath + core.ParcelChecksumSuffix); err != nil {
		t.Errorf("expected the detached checksum file next to the parcel: %v", err)
	}
	if _, err := os.Stat(composePath); err != nil {
		t.Errorf("the --use compose file must survive the export: %v", err)
	}
}

// TestAdvancedParcelImportCLI closes a zero-coverage gap: `system maintain parcel
// import` had no CLI-layer test at all before this. testSetup's default
// embedded compose fixture (payload/compose.yml) is used both to build the
// parcel and, forced by ImportParcel, to create the new instance from it.
func TestAdvancedParcelImportCLI(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	parcelTestStubDockerSaveLoad(t)

	parcelPath := filepath.Join(t.TempDir(), "test.parcel.tar")
	if err := parcel.ExportParcel("embedded", parcelPath, "", ""); err != nil {
		t.Fatalf("failed to build test parcel: %v", err)
	}

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "system", "maintain", "parcel", "import", parcelPath, "--name", "airgapinst", "--address", "http://localhost"})
		if err := rootCmd.Execute(); err != nil {
			t.Errorf("system maintain parcel import failed: %v", err)
		}
	})
	if !strings.Contains(output, "Successfully created a new instance from parcel") {
		t.Errorf("expected a success message, got: %s", output)
	}
	// InstanceCreate appends a fresh port to a bare "http://localhost"
	// address (engine/instance-new.go), so check the prefix rather than an
	// exact match.
	if got := core.Conf.GetString(core.JoinKey(core.InstancesWord, "airgapinst", "accessAddress")); !strings.HasPrefix(got, "http://localhost") {
		t.Errorf("expected the new instance to be registered with a localhost address, got accessAddress=%q", got)
	}
}

// TestAdvancedParcelUpgradeCLI closes a zero-coverage gap: `system maintain parcel
// upgrade` had no CLI-layer test at all before this.
func TestAdvancedParcelUpgradeCLI(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	parcelTestStubDockerSaveLoad(t)

	// engine.InstanceUpgrade reads the existing
	// instance's real compose.yml from disk - the default testinst fixture
	// only registers Conf entries, not an on-disk instance directory.
	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatalf("failed to create instance dir: %v", err)
	}
	composeContent := "services:\n  eln:\n    image: eln-image:4.0.0\n    ports:\n      - \"4000:4000\"\n"
	if err := core.WriteFileDefault(core.JoinPath(instDir, core.ComposeFilename), []byte(composeContent)); err != nil {
		t.Fatalf("failed to write fixture compose.yml: %v", err)
	}

	parcelPath := filepath.Join(t.TempDir(), "test.parcel.tar")
	if err := parcel.ExportParcel("embedded", parcelPath, "", ""); err != nil {
		t.Fatalf("failed to build test parcel: %v", err)
	}

	// Running, interactive: the user is asked before it is turned off; "no"
	// leaves it running, "yes" turns it off and upgrades it.
	testRunningState = true
	var questions []string
	answer := false
	prompter = confirmAnswerPrompter{questionLogPrompter{stubPrompter{}, &questions}, &answer}
	rootCmd.SetArgs([]string{"system", "maintain", "parcel", "upgrade", parcelPath, "--name", "testinst"})
	if err := rootCmd.Execute(); !errors.Is(err, errUserExit) {
		t.Errorf("declining to turn the instance off: %v", err)
	}
	if !testRunningState || len(questions) != 1 || questions[0] != "testinst is running and will be turned off for the upgrade. Go on?" {
		t.Errorf("declined: running %v, questions %q", testRunningState, questions)
	}
	resetCommandFlagsRecursively(rootCmd)
	answer, questions = true, nil
	rootCmd.SetArgs([]string{"system", "maintain", "parcel", "upgrade", parcelPath, "--name", "testinst"})
	if err := rootCmd.Execute(); err != nil {
		t.Errorf("accepted: %v", err)
	}
	if len(questions) < 1 || !strings.Contains(questions[0], "will be turned off") {
		t.Errorf("accepted: questions %q", questions)
	}
	resetCommandFlagsRecursively(rootCmd)

	// Running, quiet: turned off and upgraded without a question.
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), true)
	defer core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), false)
	prompter = stubPrompter{confirmFn: func() bool { t.Error("quiet mode asked"); return false }}
	testRunningState = true
	stopped := false
	innerCall := core.CallVirtualizer
	core.CallVirtualizer = func(args []string) error {
		stopped = stopped || strings.Contains(strings.Join(args, " "), "stop")
		return innerCall(args)
	}
	rootCmd.SetArgs([]string{"--quiet", "system", "maintain", "parcel", "upgrade", parcelPath, "--name", "testinst"})
	if err := rootCmd.Execute(); err != nil {
		t.Errorf("quiet upgrade of a running instance failed: %v", err)
	}
	if !stopped {
		t.Error("the instance was not turned off")
	}
	resetCommandFlagsRecursively(rootCmd)

	// --start starts it again, in quiet mode too.
	testRunningState = true
	rootCmd.SetArgs([]string{"--quiet", "system", "maintain", "parcel", "upgrade", parcelPath, "--name", "testinst", "--start"})
	if err := rootCmd.Execute(); err != nil {
		t.Errorf("--start: %v", err)
	}
	if !testRunningState {
		t.Error("--start did not start the instance again")
	}
	resetCommandFlagsRecursively(rootCmd)
	testRunningState = false

	// Shut down: quiet-mode upgrade from the parcel should proceed and succeed.
	testRunningState = false
	rootCmd.SetArgs([]string{"--quiet", "system", "maintain", "parcel", "upgrade", parcelPath, "--name", "testinst"})
	if err := rootCmd.Execute(); err != nil {
		t.Errorf("system maintain parcel upgrade on a shut-down instance failed: %v", err)
	}
}

// parcelRequestInstance gives testinst ELN 4.0.0 with a minimal compose
// file on disk: eln, worker, db and ketcher.
func parcelRequestInstance(t *testing.T) {
	t.Helper()
	core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "image"), "c:eln-4.0.0")
	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatal(err)
	}
	compose := "services:\n  eln:\n    image: c:eln-4.0.0\n  worker:\n    image: c:eln-4.0.0\n  db:\n    image: c:db-4.0.0\n  ketcher:\n    image: c:ketcher-4.0.0\n"
	if err := core.WriteFileDefault(core.JoinPath(instDir, core.ComposeFilename), []byte(compose)); err != nil {
		t.Fatal(err)
	}
}

// `parcel request` with flags writes the request; quiet mode prints
// nothing.
func TestParcelRequestCLIQuiet(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	parcelRequestInstance(t)
	out := filepath.Join(t.TempDir(), "r.yml")
	origArgs := os.Args
	os.Args = append(append([]string{}, origArgs...), "--quiet")
	defer func() { os.Args = origArgs; core.InitLog() }()
	printed := captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "system", "maintain", "parcel", "request", "--name", "testinst", "--eln-version", "4.0.0", "--out", out})
		if err := rootCmd.Execute(); err != nil {
			t.Errorf("parcel request: %v", err)
		}
	})
	if strings.TrimSpace(printed) != "" {
		t.Errorf("quiet mode printed: %q", printed)
	}
	content, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"instance: testinst", "target_eln_version: 4.0.0", "platform: " + core.PlatformLinuxAmd64, "ketcher: c:ketcher-4.0.0", "chemorc_version: " + core.VersionCLI} {
		if !strings.Contains(string(content), want) {
			t.Errorf("the request lacks %q:\n%s", want, content)
		}
	}
	if strings.Contains(string(content), "spectra") {
		t.Errorf("the request names a service the instance doesn't have:\n%s", content)
	}
}

// Interactively the ELN version and the output path are asked for.
func TestParcelRequestCLIInteractive(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	parcelRequestInstance(t)
	out := filepath.Join(t.TempDir(), "asked.yml")
	var offered []string
	prompter = stubPrompter{
		selectFn: func(options []string) string { offered = options; return options[len(options)-1] },
		stringFn: func() string { return out },
	}
	rootCmd.SetArgs([]string{"system", "maintain", "parcel", "request"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("parcel request: %v", err)
	}
	if len(offered) != 2 || !strings.Contains(offered[0], core.LatestForThisCLIRelease) || !strings.Contains(offered[1], "4.0.0") {
		t.Errorf("offered %q", offered)
	}
	content, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "target_eln_version: 4.0.0") {
		t.Errorf("the chosen version is not in the request:\n%s", content)
	}
}

// `export --request` refuses --use and a request of another chemOrc
// version; quiet mode prints nothing for either error.
func TestParcelExportRequestCLIRefusals(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	req := filepath.Join(t.TempDir(), "r.yml")
	content := "chemorc_version: 0.0.1-other\ninstance: x\ntarget_eln_version: 4.0.2\nplatform: linux/amd64\nservices:\n  eln: c:eln-4.0.2\n"
	if err := os.WriteFile(req, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	origArgs := os.Args
	os.Args = append(append([]string{}, origArgs...), "--quiet")
	defer func() { os.Args = origArgs; core.InitLog() }()
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"with --use": {[]string{"--request", req, "--use", "embedded"}, "--use"},
		"version":    {[]string{"--request", req}, "0.0.1-other"},
	} {
		var err error
		printed := captureOutput(func() {
			rootCmd.SetArgs(append([]string{"--quiet", "system", "maintain", "parcel", "export", "--out", filepath.Join(t.TempDir(), "p.tar")}, tc.args...))
			err = rootCmd.Execute()
		})
		resetCommandFlagsRecursively(rootCmd)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: expected a refusal naming %q, got %v", name, tc.want, err)
		}
		if strings.TrimSpace(printed) != "" {
			t.Errorf("%s: quiet mode printed: %q", name, printed)
		}
	}
}

// confirmAnswerPrompter answers every confirmation with *answer, recording
// the questions through its embedded prompter.
type confirmAnswerPrompter struct {
	questionLogPrompter
	answer *bool
}

func (p confirmAnswerPrompter) Confirm(msg string, def bool) (bool, error) {
	_, _ = p.questionLogPrompter.Confirm(msg, def)
	return *p.answer, nil
}
