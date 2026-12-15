package engine

import (
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/config"
)

// A matrix that lists a running image as known bad: compose.orc.yml gets
// the replacement once, and the change is reported that once.
func TestApplyKnownBadImages(t *testing.T) {
	coretest.CoreTestFixture(t)
	buf, _ := coretest.CaptureLog(t)
	origFS := config.DefaultConfigsFS
	t.Cleanup(func() { config.DefaultConfigsFS = origFS })
	matrix := "schema: 1\nreleases:\n  \"4.0.2\":\n    services:\n      eln:\n        image: c:eln-4.0.2\n      ketchersvc:\n        image: c:ketchersvc-4.0.2\n" +
		"        known_bad: [{image: c:ketchersvc-4.0.2, replacement: c:ketchersvc-4.0.1, reason: renders blank}]\n"
	config.DefaultConfigsFS = fstest.MapFS{core.MatrixPayloadPath: &fstest.MapFile{Data: []byte(matrix)}}

	for _, name := range []string{"a", "b"} {
		core.Conf.Set(core.JoinKey(core.InstancesWord, name, "name"), name+"-1")
		dir := core.WorkDir.Join(core.InstancesWord, name+"-1").String()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dir+"/"+core.ComposeFilename, []byte("services:\n  eln:\n    image: c:eln-4.0.2\n  ketchersvc:\n    image: c:ketchersvc-4.0.2\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dir+"/"+core.OrcComposeFilename, []byte("services: {}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	core.SetServiceModel("b", "ketchersvc", core.ServiceModel{Enabled: false})

	applied := ApplyKnownBadImages()
	if len(applied) != 1 || applied[0].Instance != "a" || len(applied[0].Changes) != 1 {
		t.Fatalf("applied %+v", applied)
	}
	c := applied[0].Changes[0]
	if c.Service != "ketchersvc" || c.Current != "c:ketchersvc-4.0.2" || c.Image != "c:ketchersvc-4.0.1" || c.Why != compose.ImageKnownBad || c.Reason != "renders blank" {
		t.Errorf("change %+v", c)
	}
	orc, _ := os.ReadFile(core.WorkDir.Join(core.InstancesWord, "a-1", core.OrcComposeFilename).String())
	if !strings.Contains(string(orc), "c:ketchersvc-4.0.1") {
		t.Errorf("compose.orc.yml:\n%s", orc)
	}
	if !strings.Contains(buf.String(), `"choice":"known bad"`) {
		t.Errorf("no decision line")
	}
	if again := ApplyKnownBadImages(); len(again) != 0 {
		t.Errorf("told twice: %+v", again)
	}
}
