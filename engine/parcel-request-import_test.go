package engine

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/Chemotion/chemOrc/engine/parcel"
)

// parcelCheckDocker fakes Docker for the parcel checks of import, upgrade
// and load: the engine and its images are platform, `image inspect` of an
// Id finds nothing (no image is on the host), save writes a file and load
// is recorded.
type parcelCheckDocker struct {
	platform string
	loaded   bool
}

func parcelCheckFixture(t *testing.T) *parcelCheckDocker {
	t.Helper()
	coretest.CoreTestFixture(t)
	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	origFS := config.DefaultConfigsFS
	t.Cleanup(func() { config.DefaultConfigsFS = origFS })
	config.DefaultConfigsFS = fstest.MapFS{"payload/compose.yml": &fstest.MapFile{Data: []byte(parcelTestComposeBody)}}

	// the instance "air" runs the embedded compose file's services
	core.Conf.Set(core.JoinKey(core.InstancesWord, "air", "name"), "air-1")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "air", "image"), "test/chemotion:eln-4.0.0")
	dir := core.JoinPath(core.WorkDir, core.InstancesWord, "air-1")
	if err := core.MkdirAllDefault(dir); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(core.JoinPath(dir, core.ComposeFilename), []byte(parcelTestComposeBody)); err != nil {
		t.Fatal(err)
	}

	d := &parcelCheckDocker{platform: core.PlatformLinuxAmd64}
	origExec, origCall, origCallDir := core.ExecCommand, core.CallVirtualizer, core.CallVirtualizerDir
	t.Cleanup(func() {
		core.ExecCommand, core.CallVirtualizer, core.CallVirtualizerDir = origExec, origCall, origCallDir
	})
	core.CallVirtualizer = func([]string) error { return nil }
	core.CallVirtualizerDir = func(string, []string) error { return nil }
	core.ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
		if out, ok := coretest.AnswerPlatform(args, d.platform, nil); ok {
			return out, nil
		}
		switch {
		case len(args) == 5 && args[0] == "image" && args[1] == "inspect":
			return nil, coretest.ErrStubFailed
		case len(args) > 2 && args[0] == "save":
			return nil, os.WriteFile(args[2], []byte("saved images"), 0644)
		case len(args) > 0 && args[0] == "load":
			d.loaded = true
		}
		return nil, nil
	}
	return d
}

// requestParcel exports a parcel from a request for "air" that names
// services, for ELN target.
func requestParcel(t *testing.T, services map[string]string, target string) string {
	t.Helper()
	req := parcel.ParcelRequest{ChemOrcVersion: core.VersionCLI, Instance: "air", ElnVersion: "4.0.0", TargetElnVersion: target,
		Platform: core.PlatformLinuxAmd64, Services: services}
	content, err := parcel.MarshalParcelRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	reqPath := filepath.Join(t.TempDir(), "r.yml")
	if err := os.WriteFile(reqPath, content, 0644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "p.tar")
	if err := parcel.ExportRequestParcel(reqPath, out, ""); err != nil {
		t.Fatal(err)
	}
	return out
}

// A request parcel that lacks an image the new instance needs is refused
// before anything is loaded or created.
func TestImportParcelRefusesMissingImage(t *testing.T) {
	d := parcelCheckFixture(t)
	p := requestParcel(t, map[string]string{"eln": "test/chemotion:eln-4.0.0", "worker": "test/chemotion:eln-4.0.0"}, core.LatestForThisCLIRelease)
	details := map[string]string{"givenName": "fresh", "name": "fresh-1", "accessAddress": "http://localhost"}
	err := ImportParcel(p, details)
	if err == nil || !strings.Contains(err.Error(), "db (postgres:15)") || !strings.Contains(err.Error(), "nothing was changed") {
		t.Fatalf("expected a refusal naming the missing db image, got %v", err)
	}
	if d.loaded || len(core.AllInstances()) != 1 {
		t.Errorf("a refused import loaded (%v) or made an instance (%v)", d.loaded, core.AllInstances())
	}
}

// Upgrade refuses a parcel without an image the instance needs, and one
// requested for another ELN version, before anything is loaded.
func TestUpgradeFromParcelRefusesMissingImageAndOtherTarget(t *testing.T) {
	d := parcelCheckFixture(t)
	partial := requestParcel(t, map[string]string{"eln": "test/chemotion:eln-4.0.0"}, core.LatestForThisCLIRelease)
	if err := UpgradeFromParcel(partial, "air"); err == nil || !strings.Contains(err.Error(), "db (postgres:15)") {
		t.Errorf("expected a refusal naming the missing db image, got %v", err)
	}
	other := requestParcel(t, map[string]string{"eln": "test/chemotion:eln-4.0.0", "worker": "test/chemotion:eln-4.0.0", "db": "postgres:15"}, "4.0.0")
	if err := UpgradeFromParcel(other, "air"); err == nil || !strings.Contains(err.Error(), "requested for ELN 4.0.0") {
		t.Errorf("expected a refusal of a parcel for another ELN version, got %v", err)
	}
	if d.loaded {
		t.Error("docker load ran")
	}
	if got := core.Conf.GetString(core.JoinKey(core.InstancesWord, "air", "image")); got != "test/chemotion:eln-4.0.0" {
		t.Errorf("the instance changed: %s", got)
	}
}

// Import, upgrade and load refuse a parcel for another platform before
// anything is loaded.
func TestParcelConsumersRefuseOtherPlatform(t *testing.T) {
	d := parcelCheckFixture(t)
	d.platform = core.PlatformLinuxArm64
	p := filepath.Join(t.TempDir(), "p.tar")
	if err := parcel.ExportParcel("embedded", p, "", ""); err != nil {
		t.Fatal(err)
	}
	d.platform = core.PlatformLinuxAmd64
	details := map[string]string{"givenName": "fresh", "name": "fresh-1", "accessAddress": "http://localhost"}
	for name, run := range map[string]func() error{
		"import":  func() error { return ImportParcel(p, details) },
		"upgrade": func() error { return UpgradeFromParcel(p, "air") },
		"load":    func() error { _, err := LoadParcel(p); return err },
	} {
		if err := run(); err == nil || !strings.Contains(err.Error(), core.PlatformLinuxArm64) {
			t.Errorf("%s: expected a platform refusal, got %v", name, err)
		}
	}
	if d.loaded || len(core.AllInstances()) != 1 {
		t.Errorf("a refused parcel was loaded (%v) or made an instance (%v)", d.loaded, core.AllInstances())
	}
}

// A full parcel of the embedded compose file passes the image check of an
// import (every image is in it) and is loaded.
func TestImportParcelFullParcelPassesImageCheck(t *testing.T) {
	d := parcelCheckFixture(t)
	p := filepath.Join(t.TempDir(), "p.tar")
	if err := parcel.ExportParcel("embedded", p, "", ""); err != nil {
		t.Fatal(err)
	}
	details := map[string]string{"givenName": "fresh", "name": "fresh-1", "accessAddress": "http://localhost"}
	if err := ImportParcel(p, details); err != nil {
		t.Fatal(err)
	}
	if !d.loaded {
		t.Error("the images were not loaded")
	}
}

// A parcel with an older ELN than the instance runs is refused before
// anything is loaded.
func TestUpgradeFromParcelRefusesAnOlderELN(t *testing.T) {
	d := parcelCheckFixture(t)
	p := requestParcel(t, map[string]string{"eln": "test/chemotion:eln-4.0.0", "worker": "test/chemotion:eln-4.0.0", "db": "postgres:15"}, core.LatestForThisCLIRelease)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "air", "image"), "test/chemotion:eln-99.0.0")
	if err := UpgradeFromParcel(p, "air"); err == nil || !strings.Contains(err.Error(), "never goes back") {
		t.Errorf("UpgradeFromParcel = %v, want a refusal", err)
	}
	if d.loaded {
		t.Error("docker load ran")
	}
}
