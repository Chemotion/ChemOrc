package compose

import (
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/config"
)

// The image's sds_text_service.yml (4.x): the ELN posts to pdftext.
const imageSdsFile = "shared:\n  :url: 'http://pdftext:8080'\n  :timeout: 30\n"

const sdsFile = "config/sds_text_service.yml"

var imageServiceFiles = map[string]string{
	sdsFile:                      imageSdsFile,
	"config/spectra.yml":         "shared:\n  :chemspectra:\n    :url: http://spectra:4000/\n  :nmriumwrapper:\n    :url: /nmrium/default/\n",
	"config/ketcher_service.yml": "production:\n    :url: 'http://ketchersvc:4000/render'\n",
}

// elnLinkInstance makes an instance with every optional service, the eln
// image holding the sds file, and the container side stubbed. restores
// counts what went into the app volume.
func elnLinkInstance(t *testing.T) (instName, internal string) {
	t.Helper()
	instName, internal = "linkinst", "linkinst-123"
	coretest.SpectraConfigTestFixture(t, instName, internal, "")
	core.CurrentInstance = instName
	instDir := core.WorkPath(core.InstancesWord, internal)
	compose := `services:
  db:
    image: postgres:15
  eln:
    image: complat/chemotion:eln-4.0.2
  ketchersvc:
    image: complat/chemotion:ketchersvc-4.0.2
  spectra:
    image: complat/chemotion:spectra-4.0.2
  msconvert:
    image: complat/chemotion:msconvert-4.0.2
  pdftext:
    image: complat/chemotion:pdftext-4.0.2
`
	if err := core.WriteFileDefault(core.JoinPath(instDir, core.ComposeFilename), []byte(compose)); err != nil {
		t.Fatal(err)
	}
	stubComposeRm(t, nil)
	origRead, origRestore := config.ImageFileReader, config.AppFileRestorer
	t.Cleanup(func() { config.ImageFileReader, config.AppFileRestorer = origRead, origRestore })
	config.ImageFileReader = func(_, name string) (string, bool, error) {
		content, found := imageServiceFiles[name]
		return content, found, nil
	}
	config.AppFileRestorer = func(string, string, string, bool) error { return nil }
	return instName, internal
}

// pullinSds is the pulled-in sds file ("" when there is none).
func pullinSds(internal string) string {
	return pullin(internal, sdsFile)
}

func pullin(internal, file string) string {
	b, err := os.ReadFile(core.WorkPath(core.InstancesWord, internal, core.PullinFolder, file))
	if err != nil {
		return ""
	}
	return string(b)
}

// pdftext off writes the table's off value into the ELN's file; on gives the
// image's value back; the file is the one the table names.
func TestPdftextOffWritesTheOffValueAndOnGivesTheImagesBack(t *testing.T) {
	instName, internal := elnLinkInstance(t)

	res, err := ToggleService(instName, "pdftext", false)
	if err != nil {
		t.Fatal(err)
	}
	if res.ElnFile != sdsFile || !res.ElnFileChanged {
		t.Errorf("result: %+v", res)
	}
	off := pullinSds(internal)
	if !strings.Contains(off, ":url: ''") || !strings.Contains(off, ":timeout: 30") {
		t.Errorf("the off file should have an empty :url: and keep the rest:\n%s", off)
	}

	res, err = ToggleService(instName, "pdftext", true)
	if err != nil {
		t.Fatal(err)
	}
	if !res.ElnFileChanged {
		t.Errorf("result: %+v", res)
	}
	on := pullinSds(internal)
	if !strings.Contains(on, "http://pdftext:8080") || strings.Contains(on, ":url: ''") {
		t.Errorf("the image's value should be back:\n%s", on)
	}
	models, _ := core.ServiceModels(instName)
	if !models["pdftext"].Enabled {
		t.Errorf("pdftext should be on in the model: %+v", models)
	}
}

// Turning it on without ever having turned it off (no pulled-in copy) has
// nothing to restore.
func TestPdftextOnWithoutACopyChangesNoFile(t *testing.T) {
	instName, internal := elnLinkInstance(t)
	res, err := ToggleService(instName, "pdftext", true)
	if err != nil {
		t.Fatal(err)
	}
	if res.ElnFileChanged || pullinSds(internal) != "" {
		t.Errorf("nothing to restore: %+v", res)
	}
}

// Without an address the ELN does not try a service that is off: no value is
// written, and the image's comes back.
func TestOtherServicesOffHaveNoAddress(t *testing.T) {
	instName, internal := elnLinkInstance(t)
	for svc, c := range map[string]struct{ file, off, on string }{
		"ketchersvc": {"config/ketcher_service.yml", ":url: ~", "http://ketchersvc:4000/render"},
		"spectra":    {"config/spectra.yml", ":url: ~", "http://spectra:4000/"},
	} {
		for _, enable := range []bool{false, true} {
			res, err := ToggleService(instName, svc, enable)
			if err != nil {
				t.Fatal(err)
			}
			if res.ElnFile != c.file || !res.ElnFileChanged {
				t.Errorf("%s (enable %v): %+v", svc, enable, res)
			}
			want := map[bool]string{false: c.off, true: c.on}[enable]
			if got := pullin(internal, c.file); !strings.Contains(got, want) {
				t.Errorf("%s (enable %v): no %q in\n%s", svc, enable, want, got)
			}
		}
	}
}

// Turning a service off says what stops working, once as a line the interface
// shows and in the result; the warning text is the table's, per service.
func TestTurningAServiceOffSaysWhatStops(t *testing.T) {
	for _, svc := range []string{"ketchersvc", "spectra", "pdftext"} {
		t.Run(svc, func(t *testing.T) {
			instName, _ := elnLinkInstance(t)
			buf, notified := coretest.CaptureLog(t)
			res, err := ToggleService(instName, svc, false)
			if err != nil {
				t.Fatal(err)
			}
			want := svc + " is off: " + core.ServiceStops(svc)
			if len(res.Warnings) != 1 || res.Warnings[0] != want {
				t.Errorf("warnings: %q, want %q", res.Warnings, want)
			}
			shown := false
			for _, n := range *notified {
				shown = shown || strings.HasSuffix(n, "|"+want)
			}
			if !shown {
				t.Errorf("the interface was not told %q: %q", want, *notified)
			}
			decided := false
			for _, line := range coretest.LogLines(t, buf) {
				if line["decision"] == "service off" && line["service"] == svc && line["stops"] == core.ServiceStops(svc) {
					decided = true
				}
			}
			if !decided {
				t.Errorf("no decision line for %s:\n%s", svc, buf.String())
			}

			// On again, or off again while it is off: no warning
			_, notifiedOn := coretest.CaptureLog(t)
			if res, err = ToggleService(instName, svc, true); err != nil || len(res.Warnings) != 0 {
				t.Errorf("on: %+v, %v", res, err)
			}
			if res, err = ToggleService(instName, svc, true); err != nil {
				t.Fatal(err)
			}
			for _, n := range *notifiedOn {
				if strings.Contains(n, " is off: ") {
					t.Errorf("turning on warned: %s", n)
				}
			}
		})
	}
}

// --dry-run writes nothing: no pulled-in file, no model.
func TestDryRunWritesNoElnFile(t *testing.T) {
	instName, internal := elnLinkInstance(t)
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	t.Cleanup(func() { core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), false) })
	if _, err := ToggleService(instName, "pdftext", false); err != nil {
		t.Fatal(err)
	}
	if got := pullinSds(internal); got != "" {
		t.Errorf("a dry run wrote the file:\n%s", got)
	}
}

// A file that can't be written stops everything else: pdftext stays on.
func TestUnreadableImageFileLeavesTheServiceOn(t *testing.T) {
	instName, _ := elnLinkInstance(t)
	config.ImageFileReader = func(string, string) (string, bool, error) { return "", false, os.ErrPermission }
	if _, err := ToggleService(instName, "pdftext", false); err == nil {
		t.Fatal("expected an error")
	}
	models, _ := core.ServiceModels(instName)
	if m, ok := models["pdftext"]; ok && !m.Enabled {
		t.Errorf("pdftext went off though its file couldn't be written: %+v", m)
	}
}

// A module that brings its own row works with no code: the table drives it.
func TestANewRowDrivesANewService(t *testing.T) {
	orig := core.ServiceElnLinks
	t.Cleanup(func() { core.ServiceElnLinks = orig })
	core.ServiceElnLinks = append(append([]core.ServiceElnLink{}, orig...), core.ServiceElnLink{
		Service: "newmodule", File: "config/ketcher_service.yml", Key: "url", OffValue: "http://off:1",
		Stops: "the new module's feature stops working"})
	instName, internal := elnLinkInstance(t)
	compose := core.WorkPath(core.InstancesWord, internal, core.ComposeFilename)
	b, _ := os.ReadFile(compose)
	if err := core.WriteFileDefault(compose, append(b, []byte("  newmodule:\n    image: example.org/newmodule:1\n")...)); err != nil {
		t.Fatal(err)
	}
	config.ImageFileReader = func(_, name string) (string, bool, error) {
		if name == "config/ketcher_service.yml" {
			return "production:\n  :url: http://new:4000\n", true, nil
		}
		return "", false, nil
	}
	res, err := ToggleService(instName, "newmodule", false)
	if err != nil {
		t.Fatal(err)
	}
	if res.ElnFile != "config/ketcher_service.yml" || len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "the new module's feature stops working") {
		t.Errorf("result: %+v", res)
	}
	b, _ = os.ReadFile(core.WorkPath(core.InstancesWord, internal, core.PullinFolder, "config/ketcher_service.yml"))
	if !strings.Contains(string(b), ":url: http://off:1") {
		t.Errorf("the row's off value was not written:\n%s", b)
	}
}

// msconvert has no switch of its own: the list says which service it goes
// with, and the others say nothing.
func TestListServiceDetailsSaysWhatAServiceGoesWith(t *testing.T) {
	instName, _ := elnLinkInstance(t)
	details, err := ListServiceDetails(instName)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, d := range details {
		got[d.Name] = d.GoesWith
	}
	if got["msconvert"] != "spectra" || got["spectra"] != "" || got["pdftext"] != "" {
		t.Errorf("goes_with = %v", got)
	}
}

// A toggle that can't write chem_orc.yml leaves the service as it was: the
// model and the ELN's file.
func TestToggleServiceRollsBackWhenTheConfigCannotBeWritten(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("a read-only folder stops nobody who is root")
	}
	instName, internal := elnLinkInstance(t)
	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	if err := core.WriteConfig(true); err != nil {
		t.Fatal(err)
	}
	if _, err := ToggleService(instName, "pdftext", true); err != nil {
		t.Fatal(err)
	}
	before, _ := core.ServiceModels(instName)
	work := core.WorkDir
	if err := os.Chmod(work, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(work, 0o755) })

	if _, err := ToggleService(instName, "pdftext", false); err == nil {
		t.Fatal("expected the failed write to be an error")
	}
	after, _ := core.ServiceModels(instName)
	if after["pdftext"].Enabled != before["pdftext"].Enabled {
		t.Errorf("pdftext stayed switched in memory: %+v", after["pdftext"])
	}
	if strings.Contains(pullinSds(internal), ":url: ''") {
		t.Errorf("the ELN's file keeps the off value:\n%s", pullinSds(internal))
	}
}
