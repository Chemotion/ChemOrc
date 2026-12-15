package engine

import (
	"io"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/Chemotion/chemOrc/engine/parcel"
	"github.com/chigopher/pathlib"
)

func TestImportParcelUsesEmbeddedComposeAndCreatesInstance(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.SetConfigFile(core.WorkDir.Join(core.DefaultConfigFilepath).String())
	config.DefaultConfigsFS = fstest.MapFS{
		"payload/compose.yml": &fstest.MapFile{Data: []byte(parcelTestComposeBody)},
	}

	loadCalled := parcelTestStubDocker(t)

	origCallVirtualizerDir := core.CallVirtualizerDir
	t.Cleanup(func() { core.CallVirtualizerDir = origCallVirtualizerDir })
	var composeUpCalled bool
	core.CallVirtualizerDir = func(dir string, args []string) error {
		composeUpCalled = true
		return nil
	}

	composePath := pathlib.NewPath(t.TempDir()).Join("compose.yml")
	if err := composePath.WriteFile([]byte(parcelTestComposeBody)); err != nil {
		t.Fatalf("failed to write fixture compose file: %v", err)
	}
	parcelPath := pathlib.NewPath(t.TempDir()).Join("test.parcel.tar").String()
	origStub := parcelTestStubDocker
	_ = origStub // keep the same stub active across export+import
	if err := parcel.ExportParcel(composePath.String(), parcelPath, "", ""); err != nil {
		t.Fatalf("ExportParcel failed: %v", err)
	}

	details := map[string]string{
		"givenName":     "airgapinst",
		"name":          "airgapinst-abc12",
		"accessAddress": "http://localhost",
	}
	if err := ImportParcel(parcelPath, details); err != nil {
		t.Fatalf("ImportParcel failed: %v", err)
	}

	if !*loadCalled {
		t.Error("expected docker load to have been called")
	}
	if !composeUpCalled {
		t.Error("expected InstanceCreate's compose up to have been called")
	}
	if details["use"] != "embedded" {
		t.Errorf("expected ImportParcel to force details[\"use\"]=\"embedded\", got %q", details["use"])
	}
	if got := core.Conf.GetString(core.JoinKey(core.InstancesWord, "airgapinst", "name")); got != "airgapinst-abc12" {
		t.Errorf("expected the new instance to be registered in Conf, got name=%q", got)
	}
}

// On a clean host `--airgap` writes chem_orc.yml (cli_state only) before the
// import creates the first instance; the import must still select it, or
// the next command fails "The active instance ” is not defined". An
// existing selection must stay.
func TestImportParcelSelectsInstanceWhenNoneSelected(t *testing.T) {
	for _, tc := range []struct{ name, selectedBefore, want string }{
		{"nothing selected", "", "airgapinst"},
		{"selection kept", "other", "other"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			coretest.CoreTestFixture(t)
			origCurrent := core.CurrentInstance
			t.Cleanup(func() { core.CurrentInstance = origCurrent })
			core.CurrentInstance = tc.selectedBefore
			cfg := core.WorkDir.Join(core.DefaultConfigFilepath)
			core.Conf.SetConfigFile(cfg.String())
			core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)
			core.Conf.Set(core.JoinKey(core.StateWord, core.SelectorWord), tc.selectedBefore)
			if tc.selectedBefore != "" { // a selection is only kept when it is an instance
				core.Conf.Set(core.JoinKey(core.InstancesWord, tc.selectedBefore, "name"), tc.selectedBefore+"-1")
			}
			if err := core.WriteConfig(true); err != nil {
				t.Fatal(err)
			}
			core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), false) // the export below refuses air-gapped
			config.DefaultConfigsFS = fstest.MapFS{
				"payload/compose.yml": &fstest.MapFile{Data: []byte(parcelTestComposeBody)},
			}
			parcelTestStubDocker(t)
			origCallVirtualizerDir := core.CallVirtualizerDir
			t.Cleanup(func() { core.CallVirtualizerDir = origCallVirtualizerDir })
			core.CallVirtualizerDir = func(dir string, args []string) error { return nil }

			parcelPath := pathlib.NewPath(t.TempDir()).Join("p.tar").String()
			if err := parcel.ExportParcel("embedded", parcelPath, "", ""); err != nil {
				t.Fatalf("ExportParcel failed: %v", err)
			}
			details := map[string]string{"givenName": "airgapinst", "name": "airgapinst-abc12", "accessAddress": "http://localhost"}
			if err := ImportParcel(parcelPath, details); err != nil {
				t.Fatalf("ImportParcel failed: %v", err)
			}

			if core.CurrentInstance != tc.want {
				t.Errorf("CurrentInstance = %q, want %q", core.CurrentInstance, tc.want)
			}
			written, err := core.ReadYAML(cfg.String())
			if err != nil {
				t.Fatal(err)
			}
			if got := written.GetString(core.JoinKey(core.StateWord, core.SelectorWord)); got != tc.want {
				t.Errorf("%s in %s = %q, want %q", core.SelectorWord, core.DefaultConfigFilepath, got, tc.want)
			}
		})
	}
}

// parcelTestComposeBody has 3 services referencing 2 unique images, to
// exercise composeImages' dedup (eln+worker share an image).
const parcelTestComposeBody = `services:
  eln:
    image: test/chemotion:eln-4.0.0
    ports:
      - "4000:4000"
  worker:
    image: test/chemotion:eln-4.0.0
  db:
    image: postgres:15
`

// parcelTestStubDocker stubs CallVirtualizer (the "compose ... pull" step)
// to always succeed, and ExecCommand to fake `docker save`/`docker load`:
// "save" writes a small deterministic byte string to the -o path so
// downstream checksum/archive logic has a real file to work with; "load"
// just records that it was called.
func parcelTestStubDocker(t *testing.T) (loadCalled *bool) {
	t.Helper()
	origCallVirtualizer := core.CallVirtualizer
	origExecCommand := core.ExecCommand
	t.Cleanup(func() {
		core.CallVirtualizer = origCallVirtualizer
		core.ExecCommand = origExecCommand
	})

	core.CallVirtualizer = func(args []string) error { return nil }

	called := false
	loadCalled = &called
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		if out, ok := coretest.AnswerPlatform(args, core.PlatformLinuxAmd64, nil); ok {
			return out, nil
		}
		if len(args) > 0 && args[0] == "save" {
			for i, a := range args {
				if a == "-o" && i+1 < len(args) {
					_ = os.WriteFile(args[i+1], []byte("fake docker save tar content"), 0644)
				}
			}
			return nil, nil
		}
		if len(args) > 0 && args[0] == "load" {
			*loadCalled = true
			return nil, nil
		}
		return nil, nil
	}
	return loadCalled
}

// A parcel of one image is verified and loaded, and nothing else happens.
func TestLoadParcelLoadsOnly(t *testing.T) {
	coretest.CoreTestFixture(t)
	loadCalled := parcelTestStubDocker(t)
	parcelPath := pathlib.NewPath(t.TempDir()).Join("spectra.parcel").String()
	if err := parcel.ExportImageParcel("c:spectra-4.1.0", parcelPath, "", ""); err != nil {
		t.Fatal(err)
	}
	images, err := LoadParcel(parcelPath)
	if err != nil {
		t.Fatal(err)
	}
	if !*loadCalled || len(images) != 1 || images[0] != "c:spectra-4.1.0" {
		t.Errorf("load %v, images %q", *loadCalled, images)
	}
	if len(core.AllInstances()) != 0 {
		t.Error("an instance was made")
	}
}

// A parcel is not unpacked or loaded when the work folder can't take it.
func TestLoadParcelRefusedWithoutFreeSpace(t *testing.T) {
	coretest.CoreTestFixture(t)
	loadCalled := parcelTestStubDocker(t)
	parcelPath := pathlib.NewPath(t.TempDir()).Join("spectra.parcel").String()
	if err := parcel.ExportImageParcel("c:spectra-4.1.0", parcelPath, "", ""); err != nil {
		t.Fatal(err)
	}
	orig := core.FreeSpace
	t.Cleanup(func() { core.FreeSpace = orig })
	core.FreeSpace = func(string) (uint64, error) { return 1, nil }
	if _, err := LoadParcel(parcelPath); err == nil || !strings.Contains(err.Error(), "not enough free space") {
		t.Fatalf("want a refusal, got %v", err)
	}
	if *loadCalled {
		t.Error("docker load ran despite the refusal")
	}
}
