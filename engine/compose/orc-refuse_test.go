package compose

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// brokenOrcs are compose.orc.yml files that can't be used, with a secret in
// those that have content.
var brokenOrcs = map[string]string{
	"not yaml":       "services:\n  eln:\n    environment: [\"SECRET_KEY_BASE=hunter2\"\n",
	"unknown anchor": "services:\n  eln: *hunter2\n",
	"a list":         "- SECRET_KEY_BASE=hunter2\n",
	"a text":         "SECRET_KEY_BASE=hunter2\n",
	"only null":      "null\n",
	"a reset":        "!reset null\n",
	"no bytes":       "",
	"only comments":  "# hunter2\n",
}

// An existing compose.orc.yml that can't be used is never replaced: the
// instance's keys are in it. A caller that hands the keys over is refused too.
func TestOrcFileThatCannotBeUsedIsNeverReplaced(t *testing.T) {
	for name, content := range brokenOrcs {
		t.Run(name, func(t *testing.T) {
			dir := networksInstance(t, "", nil)
			path := filepath.Join(dir, core.OrcComposeFilename)
			writeFixture(t, path, content)
			buf, shown := coretest.CaptureLog(t)
			err := WriteOverrideCompose("net", map[string]string{"name": "net-1",
				"secret_key_base": "skb", "otp_secret_key": "otp", "converter_secret": "conv"})
			if err == nil {
				t.Fatal("no error")
			}
			for _, want := range []string{path, "keys", "nothing was changed", core.SnapshotComposeSuffix, "by hand"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the error lacks %q: %v", want, err)
				}
			}
			if said := err.Error() + buf.String() + strings.Join(*shown, "\n"); strings.Contains(said, "hunter2") {
				t.Errorf("content of the file is told:\n%s", said)
			}
			if !strings.Contains(buf.String(), `"choice":"refused"`) {
				t.Errorf("no decision line: %s", buf)
			}
			if after, errRead := os.ReadFile(path); errRead != nil || string(after) != content {
				t.Errorf("the file changed (%v):\n%s", errRead, after)
			}
			for _, made := range []string{core.AdminComposeFilename, core.InstanceEnvFilename} {
				if _, errStat := os.Stat(filepath.Join(dir, made)); errStat == nil {
					t.Errorf("%s was made though nothing else should change", made)
				}
			}
		})
	}
}

// Turning a service off with such a file stops and removes nothing.
func TestToggleServiceRefusesBeforeItActs(t *testing.T) {
	dir := networksInstance(t, "", nil)
	path := filepath.Join(dir, core.OrcComposeFilename)
	writeFixture(t, path, brokenOrcs["not yaml"])
	var calls []string
	stubComposeRm(t, &calls)
	if err := ConfigureService("net", "converter", false); err == nil || !strings.Contains(err.Error(), "nothing was changed") {
		t.Fatalf("err = %v", err)
	}
	if len(calls) != 0 {
		t.Errorf("docker was called: %q", calls)
	}
	if core.Conf.IsSet(core.ServiceModelKey("net", "converter")) {
		t.Error("the service model was changed")
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(after, []byte(brokenOrcs["not yaml"])) {
		t.Errorf("the file changed:\n%s", after)
	}
}

// Changing a service's image with such a file takes no snapshot, pulls
// nothing and records nothing.
func TestChangeServiceVersionRefusesAnUnusableOrcFile(t *testing.T) {
	dir := networksInstance(t, "", nil)
	writeFixture(t, filepath.Join(dir, core.OrcComposeFilename), "null\n")
	origExec, origSnapshot := core.ExecCommand, SnapshotBeforeELN
	t.Cleanup(func() { core.ExecCommand, SnapshotBeforeELN = origExec, origSnapshot })
	core.ExecCommand = func(io.Reader, string, ...string) ([]byte, error) {
		t.Error("docker was asked")
		return nil, coretest.ErrStubFailed
	}
	SnapshotBeforeELN = func(string) (string, error) {
		t.Error("a snapshot was taken")
		return "stamp", nil
	}
	var calls []string
	stubComposeRm(t, &calls)
	_, err := applyServiceImage("net", []string{core.PrimaryService, core.ServiceWorker},
		map[string]core.ServiceModel{}, map[string]core.ServiceModel{core.PrimaryService: {Enabled: true, Image: "x"}}, ServiceChangeResult{To: "x"})
	if err == nil || !strings.Contains(err.Error(), "nothing was changed") {
		t.Fatalf("err = %v", err)
	}
	if len(calls) != 0 || core.Conf.IsSet(core.ServiceModelKey("net", core.PrimaryService)) {
		t.Errorf("calls %q, or the model was recorded", calls)
	}
}
