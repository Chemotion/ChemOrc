//go:build !windows

package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	composepkg "github.com/Chemotion/chemOrc/engine/compose"
)

// TestWriteOverrideComposeVolumeInspectLogLevel: for a new instance none of
// its volumes exist yet, so `docker volume inspect` failing with "no such
// volume" is the expected answer and must not log a warning (it logged four
// on every instance new). Any other failure still warns. A fake `docker` on
// PATH answers; no real Docker is involved.
func TestWriteOverrideComposeVolumeInspectLogLevel(t *testing.T) {
	for _, tc := range []struct {
		name, stderr string
		wantWarn     bool
	}{
		{"missing volume", "Error response from daemon: get fresh-123_chemotion_app: no such volume", false},
		{"daemon down", "Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			coretest.CoreTestFixture(t)
			bin := t.TempDir()
			fake := "#!/bin/sh\necho \"" + tc.stderr + "\" >&2\nexit 1\n"
			if err := os.WriteFile(filepath.Join(bin, core.Virtualizer), []byte(fake), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			buf, _ := coretest.CaptureLog(t)

			core.Conf.Set(core.JoinKey(core.InstancesWord, "fresh", "name"), "fresh-123")
			core.Conf.Set(core.JoinKey(core.InstancesWord, "fresh", "accessAddress"), "http://localhost:4000")
			instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "fresh-123")
			if err := core.MkdirAllDefault(instDir); err != nil {
				t.Fatal(err)
			}
			compose := "services:\n  eln:\n    image: complat/chemotion:eln-4.0.2\n" +
				"volumes:\n  chemotion_app:\n    name: chemotion_app\n  chemotion_data:\n    name: chemotion_data\n"
			if err := os.WriteFile(core.JoinPath(instDir, core.ComposeFilename), []byte(compose), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := composepkg.WriteOverrideCompose("fresh", map[string]string{"name": "fresh-123", "accessAddress": "http://localhost:4000"}); err != nil {
				t.Fatalf("WriteOverrideCompose: %v", err)
			}

			var warns, debugs int
			for _, line := range coretest.LogLines(t, buf) {
				text := core.ToSprintf("%v", line)
				if !strings.Contains(text, "volume") {
					continue
				}
				switch line["level"] {
				case "warn":
					warns++
				case "debug":
					debugs++
				}
			}
			if tc.wantWarn && warns != 2 {
				t.Errorf("got %d volume warning(s), want one per volume (2):\n%s", warns, buf)
			}
			if !tc.wantWarn && (warns != 0 || debugs == 0) {
				t.Errorf("got %d volume warning(s) and %d debug line(s), want none and some:\n%s", warns, debugs, buf)
			}
			raw, _ := os.ReadFile(core.JoinPath(instDir, core.OrcComposeFilename))
			if !strings.Contains(string(raw), "net.chemotion.orc.project=fresh-123") {
				t.Errorf("the volumes lack chemOrc's label:\n%s", raw)
			}
		})
	}
}
