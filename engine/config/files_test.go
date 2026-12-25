package config

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// restoreCall is one AppFileRestorer call.
type restoreCall struct {
	name, content string
	found         bool
}

type imageStub struct {
	reads    []string
	restores []restoreCall
}

// stubImage makes the eln image hold files (path in the app folder ->
// content) and records restores into the app volume.
func stubImage(t *testing.T, files map[string]string) *imageStub {
	t.Helper()
	s := &imageStub{}
	origRead, origRestore := ImageFileReader, AppFileRestorer
	t.Cleanup(func() { ImageFileReader, AppFileRestorer = origRead, origRestore })
	ImageFileReader = func(_, name string) (string, bool, error) {
		s.reads = append(s.reads, name)
		c, ok := files[name]
		return c, ok, nil
	}
	AppFileRestorer = func(_, name, content string, found bool) error {
		s.restores = append(s.restores, restoreCall{name, content, found})
		return nil
	}
	return s
}

func pulledIn(t *testing.T, internal, name string) string {
	t.Helper()
	b, err := os.ReadFile(core.WorkPath(core.InstancesWord, internal, core.PullinFolder, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func writePulled(t *testing.T, internal, name, content string) {
	t.Helper()
	p := core.WorkPath(core.InstancesWord, internal, core.PullinFolder, name)
	if err := core.MkdirAllDefault(filepath.Dir(p)); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(p, []byte(content)); err != nil {
		t.Fatal(err)
	}
}

// 21h: without a pulled-in copy, a set starts from the image's own file and
// keeps everything in it; the key lands where the ELN reads it.
func TestSetStructuredConfig_StartsFromTheImagesFile(t *testing.T) {
	coretest.SpectraConfigTestFixture(t, "alpha", "alpha-123", "")
	img := stubImage(t, map[string]string{"config/spectra.yml": fixture(t, "spectra-image-4.0.2.yml")})

	changed, err := SetStructuredConfigValue("alpha", "spectra", "chemspectra.url", "http://spectra.example.org:4000/", "")
	if err != nil || !changed {
		t.Fatalf("set: changed=%v err=%v", changed, err)
	}
	golden(t, "spectra-set-chemspectra.golden.yml", pulledIn(t, "alpha-123", "config/spectra.yml"))

	// the next set starts from the pulled-in copy, not the image
	img.reads = nil
	if _, err := SetStructuredConfigValue("alpha", "spectra", "nmriumwrapper.url", "/nmrium/v1.3.0/", ""); err != nil {
		t.Fatal(err)
	}
	if len(img.reads) != 0 {
		t.Errorf("read the image although a pulled-in copy exists: %v", img.reads)
	}
	got := pulledIn(t, "alpha-123", "config/spectra.yml")
	if !strings.Contains(got, ":url: http://spectra.example.org:4000/") || !strings.Contains(got, ":url: /nmrium/v1.3.0/") {
		t.Errorf("second set lost the first:\n%s", got)
	}
	recs := core.Conf.GetStringSlice(recordKey("alpha", "spectra"))
	if strings.Join(recs, "|") != "chemspectra.url=http://spectra.example.org:4000/|nmriumwrapper.url=/nmrium/v1.3.0/" {
		t.Errorf("records = %q", recs)
	}

	// setting the same value again changes nothing
	changed, err = SetStructuredConfigValue("alpha", "spectra", "nmriumwrapper.url", "/nmrium/v1.3.0/", "")
	if err != nil || changed {
		t.Errorf("unchanged set: changed=%v err=%v", changed, err)
	}
}

// A set that leaves the image's file as it is writes the copy anyway (the
// user asked for it) but reports no change.
func TestSetStructuredConfig_SameValueAsImage(t *testing.T) {
	coretest.SpectraConfigTestFixture(t, "alpha", "alpha-123", "")
	stubImage(t, map[string]string{"config/spectra.yml": fixture(t, "spectra-image-4.0.2.yml")})
	changed, err := SetStructuredConfigValue("alpha", "spectra", "chemspectra.url", "http://spectra:4000/", "")
	if err != nil || changed {
		t.Errorf("changed=%v err=%v", changed, err)
	}
	if got := pulledIn(t, "alpha-123", "config/spectra.yml"); got != fixture(t, "spectra-image-4.0.2.yml") {
		t.Errorf("copy differs from the image's file:\n%s", got)
	}
}

// A pulled-in file that doesn't parse is an error the user sees, and
// nothing is written.
func TestSetStructuredConfig_ParseFailureIsAnError(t *testing.T) {
	coretest.SpectraConfigTestFixture(t, "alpha", "alpha-123", "")
	stubImage(t, nil)
	broken := "production:\n  :url: [unclosed\n"
	writePulled(t, "alpha-123", "config/spectra.yml", broken)
	if _, err := SetStructuredConfigValue("alpha", "spectra", "chemspectra.url", "x", ""); err == nil || !strings.Contains(err.Error(), "doesn't read as YAML") {
		t.Errorf("err = %v", err)
	}
	if _, err := GetStructuredConfig("alpha", "spectra"); err == nil {
		t.Error("view of a broken file gave no error")
	}
	if got := pulledIn(t, "alpha-123", "config/spectra.yml"); got != broken {
		t.Errorf("broken file was rewritten:\n%s", got)
	}
	if core.Conf.IsSet(recordKey("alpha", "spectra")) {
		t.Error("a failed set was recorded")
	}
}

// Without Docker (the image can't be read) a set fails and writes nothing.
func TestSetStructuredConfig_ImageUnreadable(t *testing.T) {
	coretest.SpectraConfigTestFixture(t, "alpha", "alpha-123", "")
	stubImage(t, nil)
	ImageFileReader = func(string, string) (string, bool, error) { return "", false, errors.New("no docker") }
	if _, err := SetStructuredConfigValue("alpha", "spectra", "chemspectra.url", "x", ""); err == nil || !strings.Contains(err.Error(), "no docker") {
		t.Errorf("err = %v", err)
	}
	p := core.WorkPath(core.InstancesWord, "alpha-123", core.PullinFolder, "config/spectra.yml")
	if ok, _ := core.PathExists(p); ok {
		t.Error("a pulled-in copy was written")
	}
}

// Whole-file delete writes the image's file into the app volume, removes
// the pulled-in copy and the records.
func TestDeleteInstanceConfig_RestoresTheImagesFile(t *testing.T) {
	coretest.SpectraConfigTestFixture(t, "alpha", "alpha-123", "")
	image := fixture(t, "spectra-image-4.0.2.yml")
	img := stubImage(t, map[string]string{"config/spectra.yml": image})
	if _, err := SetStructuredConfigValue("alpha", "spectra", "chemspectra.url", "http://x/", ""); err != nil {
		t.Fatal(err)
	}
	if err := DeleteInstanceConfig("alpha", "config/spectra.yml"); err != nil {
		t.Fatal(err)
	}
	if len(img.restores) != 1 || img.restores[0] != (restoreCall{"config/spectra.yml", image, true}) {
		t.Errorf("restores = %+v", img.restores)
	}
	p := core.WorkPath(core.InstancesWord, "alpha-123", core.PullinFolder, "config/spectra.yml")
	if ok, _ := core.PathExists(p); ok {
		t.Error("pulled-in copy still there")
	}
	if recs := core.Conf.GetStringSlice(recordKey("alpha", "spectra")); len(recs) != 0 {
		t.Errorf("records left: %q", recs)
	}

	// a file the image doesn't have (ketcher_service.yml here): the app copy goes
	writePulled(t, "alpha-123", "config/ketcher_service.yml", "production:\n  :url: me\n")
	if err := DeleteInstanceConfig("alpha", "config/ketcher_service.yml"); err != nil {
		t.Fatal(err)
	}
	if last := img.restores[len(img.restores)-1]; last != (restoreCall{"config/ketcher_service.yml", "", false}) {
		t.Errorf("restore of a file the image lacks = %+v", last)
	}

	// a failed restore leaves the pulled-in copy
	writePulled(t, "alpha-123", "config/converter.yml", "production: {}\n")
	AppFileRestorer = func(string, string, string, bool) error { return errors.New("volume busy") }
	if err := DeleteInstanceConfig("alpha", "config/converter.yml"); err == nil {
		t.Error("a failed restore reported success")
	}
	if ok, _ := core.PathExists(core.WorkPath(core.InstancesWord, "alpha-123", core.PullinFolder, "config/converter.yml")); !ok {
		t.Error("pulled-in copy removed although the restore failed")
	}
}

// delete --key gives the key the image's value back; without a pulled-in
// copy there is nothing to do and the image isn't read.
func TestDeleteStructuredConfigKey_RevertsToTheImage(t *testing.T) {
	coretest.SpectraConfigTestFixture(t, "alpha", "alpha-123", "")
	image := fixture(t, "spectra-image-4.0.2.yml")
	img := stubImage(t, map[string]string{"config/spectra.yml": image})

	changed, err := DeleteStructuredConfigKey("alpha", "spectra", "nmriumwrapper", "")
	if err != nil || changed || len(img.reads) != 0 {
		t.Errorf("no copy: changed=%v err=%v reads=%v", changed, err, img.reads)
	}

	if _, err := SetStructuredConfigValue("alpha", "spectra", "nmriumwrapper.url", "https://nmrium.nmrxiv.org/v1.1.0/", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := SetStructuredConfigValue("alpha", "spectra", "chemspectra.url", "http://x/", ""); err != nil {
		t.Fatal(err)
	}
	changed, err = DeleteStructuredConfigKey("alpha", "spectra", "nmriumwrapper", "")
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	got := pulledIn(t, "alpha-123", "config/spectra.yml")
	if !strings.Contains(got, "production:\n  :nmriumwrapper:\n    :url: /nmrium/v1.2.0/") || !strings.Contains(got, ":url: http://x/") {
		t.Errorf("after delete --key:\n%s", got)
	}
	if recs := core.Conf.GetStringSlice(recordKey("alpha", "spectra")); strings.Join(recs, "|") != "chemspectra.url=http://x/" {
		t.Errorf("records = %q", recs)
	}
}

// .env: set keeps comments and unknown lines; values keep their text.
func TestStructuredEnv_KeepsLinesAndText(t *testing.T) {
	coretest.SpectraConfigTestFixture(t, "alpha", "alpha-123", "")
	stubImage(t, nil)
	writePulled(t, "alpha-123", ".env", "# keys\nSECRET_KEY_BASE='abc'\nnot a variable\n")
	if _, err := SetStructuredConfigValue("alpha", "env", "SMTP_PORT", float64(587), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := SetStructuredConfigValue("alpha", "env", "SENDER", `a "b" $c`, ""); err != nil {
		t.Fatal(err)
	}
	got := pulledIn(t, "alpha-123", ".env")
	want := "# keys\nSECRET_KEY_BASE='abc'\nnot a variable\nSMTP_PORT='587'\nSENDER='a \"b\" $c'\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	cfg, err := GetStructuredConfig("alpha", "env")
	if err != nil || cfg["SENDER"] != `a "b" $c` || cfg["SMTP_PORT"] != "587" {
		t.Errorf("view = %v, %v", cfg, err)
	}
}

// Every file chemOrc keeps but does not offer is refused by each way of
// editing, and a copy an instance has stays where it is.
func TestDroppedFiles_AreRefused(t *testing.T) {
	coretest.SpectraConfigTestFixture(t, "alpha", "alpha-123", "")
	img := stubImage(t, nil)
	dropped := 0
	for _, f := range configFiles {
		if f.Editable() {
			continue
		}
		dropped++
		t.Run(f.Name, func(t *testing.T) {
			writePulled(t, "alpha-123", f.Name, "production:\n  :a: 1\n")
			errs := map[string]error{
				"check":  CheckEditable(f.Name),
				"read":   func() error { _, err := GetInstanceConfig("alpha", f.Name); return err }(),
				"base":   func() error { _, _, err := GetConfigBase("alpha", f.Name); return err }(),
				"write":  WriteInstanceConfig("alpha", f.Name, "x"),
				"delete": DeleteInstanceConfig("alpha", f.Name),
			}
			if f.Kind != "" {
				_, errs["get kind"] = GetStructuredConfig("alpha", f.Kind)
				_, errs["set kind"] = SetStructuredConfigValue("alpha", f.Kind, "a", "2", "")
				_, errs["delete key"] = DeleteStructuredConfigKey("alpha", f.Kind, "a", "")
				if _, ok := ConfigKindForFilename(f.Name); ok {
					t.Error("ConfigKindForFilename offers the kind")
				}
			}
			for what, err := range errs {
				if !errors.Is(err, ErrNotEditable) {
					t.Errorf("%s: err = %v, want ErrNotEditable", what, err)
				} else if !strings.Contains(err.Error(), "system maintain files") {
					t.Errorf("%s: the message doesn't say where to edit it: %v", what, err)
				}
			}
			if got := pulledIn(t, "alpha-123", f.Name); got != "production:\n  :a: 1\n" {
				t.Errorf("the copy changed:\n%s", got)
			}
		})
	}
	if dropped == 0 {
		t.Fatal("no file is left out of the editable set")
	}
	if len(img.restores) != 0 {
		t.Errorf("the app volume was touched: %+v", img.restores)
	}
}

// The editable files are those of the services with an ELN config file, and
// .env: a new row of ServiceElnLinks with a file shows up here.
func TestEditableSetIsTheServiceFilesAndEnv(t *testing.T) {
	want := append(ServiceElnLinkFiles(), ".env")
	got := AllowedConfigNames()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("editable = %v, want %v", got, want)
	}
	for _, name := range want {
		if _, err := editableByName(name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A pulled-in copy of a file that is no longer editable is still rebuilt
// from the image and the recorded keys on an upgrade.
func TestRebuildStillCoversDroppedFiles(t *testing.T) {
	coretest.SpectraConfigTestFixture(t, "alpha", "alpha-123", "")
	stubImage(t, map[string]string{"config/radar.yml": "production:\n  :url: null\n  :client_id: null\n"})
	writePulled(t, "alpha-123", "config/radar.yml", "production:\n  :url: null\n  :client_id: old\n")
	core.Conf.Set(recordKey("alpha", "radar"), []string{"client_id=abc"})
	rebuilt, err := RebuildPulledInConfigs("alpha", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(rebuilt) != 1 || rebuilt[0] != "config/radar.yml" {
		t.Errorf("rebuilt = %v", rebuilt)
	}
	if got := pulledIn(t, "alpha-123", "config/radar.yml"); !strings.Contains(got, ":client_id: abc") {
		t.Errorf("not rebuilt:\n%s", got)
	}
}

// Every editable YAML file can be set from the image's file and keeps the
// rest of it.
func TestItem14Files_SetKeepsTheRest(t *testing.T) {
	cases := []struct{ kind, image, key, value, want string }{
		{"ketcher_service", "production:\n  :url: http://ketchersvc:4000/render\n", "url", "http://k:4000/render", "  :url: http://k:4000/render\n"},
		{"indigo_service", "production:\n  :url: http://indigo:80\n", "url", "http://i:80", "  :url: http://i:80\n"},
		{"sds_text_service", "production:\n  :url: http://pdftext:5000\n", "url", "http://p:5000", "  :url: http://p:5000\n"},
	}
	for _, c := range cases {
		t.Run(c.kind, func(t *testing.T) {
			coretest.SpectraConfigTestFixture(t, "alpha", "alpha-123", "")
			f, ok := fileByKind(c.kind)
			if !ok {
				t.Fatalf("kind %s not wired in", c.kind)
			}
			stubImage(t, map[string]string{f.Name: c.image})
			if _, err := SetStructuredConfigValue("alpha", c.kind, c.key, c.value, ""); err != nil {
				t.Fatal(err)
			}
			if got := pulledIn(t, "alpha-123", f.Name); !strings.Contains(got, c.want) {
				t.Errorf("got:\n%s\nwant it to contain:\n%s", got, c.want)
			}
		})
	}
}

// The last record of a key that is deleted takes the keys it leaves empty
// out of chem_orc.yml, but not the instance.
func TestDeleteLastRecordRemovesEmptyParents(t *testing.T) {
	coretest.SpectraConfigTestFixture(t, "alpha", "alpha-123", "")
	stubImage(t, map[string]string{"config/spectra.yml": fixture(t, "spectra-image-4.0.2.yml")})
	if _, err := SetStructuredConfigValue("alpha", "spectra", "chemspectra.url", "http://x/", ""); err != nil {
		t.Fatal(err)
	}
	if !core.Conf.IsSet(recordKey("alpha", "spectra")) {
		t.Fatal("the set was not recorded")
	}
	if _, err := DeleteStructuredConfigKey("alpha", "spectra", "chemspectra.url", ""); err != nil {
		t.Fatal(err)
	}
	if core.Conf.IsSet(core.JoinKey(core.InstancesWord, "alpha", "config")) {
		t.Errorf("an empty config section is left: %v", core.Conf.Get(core.JoinKey(core.InstancesWord, "alpha", "config")))
	}
	if !core.Conf.IsSet(core.JoinKey(core.InstancesWord, "alpha", "name")) {
		t.Error("the instance went with it")
	}
}

// A set that can't be recorded leaves neither the copy nor the record.
func TestSetStructuredConfig_NotRecordedLeavesNothing(t *testing.T) {
	coretest.SpectraConfigTestFixture(t, "alpha", "alpha-123", "")
	stubImage(t, map[string]string{"config/spectra.yml": fixture(t, "spectra-image-4.0.2.yml")})
	core.Conf.SetConfigFile(filepath.Join(core.WorkDir, "missing-folder", core.DefaultConfigFilepath))

	if _, err := SetStructuredConfigValue("alpha", "spectra", "chemspectra.url", "http://spectra.example.org:4000/", ""); err == nil {
		t.Fatal("expected the failed write to be an error")
	}
	if _, err := os.Stat(core.WorkPath(core.InstancesWord, "alpha-123", core.PullinFolder, "config/spectra.yml")); err == nil {
		t.Error("the copy was left behind")
	}
	if recs := core.Conf.GetStringSlice(recordKey("alpha", "spectra")); len(recs) != 0 {
		t.Errorf("a record stayed in memory: %q", recs)
	}
}

// A pulled-in copy holds passwords and keys: only its owner may read it, a
// new file and an old one the host user made readable by all alike.
func TestWritePulledInKeepsTheFileOwnerOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no file modes")
	}
	coretest.SpectraConfigTestFixture(t, "alpha", "alpha-123", "")
	for _, name := range []string{".env", "config/database.yml"} {
		if err := writePulledIn("alpha", name, "A=1\n"); err != nil {
			t.Fatal(err)
		}
		p := core.WorkPath(core.InstancesWord, "alpha-123", core.PullinFolder, name)
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("a new %s: mode %v, want 0600", name, info.Mode().Perm())
		}
		if err := os.Chmod(p, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := writePulledIn("alpha", name, "A=2\n"); err != nil {
			t.Fatal(err)
		}
		if info, err = os.Stat(p); err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("a rewritten %s: mode %v, want 0600", name, info.Mode().Perm())
		}
	}
}
