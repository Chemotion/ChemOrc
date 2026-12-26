package takeover

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// The takeover completes the addresses chemOrc would complete on input, and
// leaves and names those it would refuse.
func TestTakeOverChemCLIServiceAddresses(t *testing.T) {
	files := map[string][2]string{ // before, after
		"indigo_service.yml":   {"production:\n  # ours\n  :indigo_service_url: \"https://i.example.org\"\n", "production:\n  # ours\n  :indigo_service_url: \"https://i.example.org/\"\n"},
		"ketcher_service.yml":  {"production:\n  :url: https://k.example.org/render\n", "production:\n  :url: https://k.example.org/render/\n"},
		"sds_text_service.yml": {"shared:\n  :url: ''\n", "shared:\n  :url: ''\n"},
		"spectra.yml":          {"production:\n  :chemspectra:\n    :url: https://s.example.org/\n", "production:\n  :chemspectra:\n    :url: https://s.example.org/\n"},
		"converter.yml":        {"production:\n  :url: c.example.org\n  :secret_key: hidden\n", "production:\n  :url: c.example.org\n  :secret_key: hidden\n"},
	}
	setup := func(t *testing.T) (dir, folder string) {
		dir = takeoverFolder(t)
		stubChemCLIDocker(t)
		folder = filepath.Join(dir, core.InstancesWord, fixtureMain, "shared", "pullin", "config")
		for name, content := range files {
			if err := os.WriteFile(filepath.Join(folder, name), []byte(content[0]), 0o640); err != nil {
				t.Fatal(err)
			}
		}
		return dir, folder
	}
	t.Run("done", func(t *testing.T) {
		dir, folder := setup(t)
		before := coretest.SnapshotTree(t, dir)
		p, err := PreviewChemCLITakeover()
		if err != nil {
			t.Fatal(err)
		}
		sameTree(t, before, coretest.SnapshotTree(t, dir))
		for _, in := range p.Instances {
			want := 0
			if in.Name == fixtureMain {
				want = 1
			}
			if len(in.RefusedAddresses) != want || want == 1 && !strings.HasPrefix(in.RefusedAddresses[0], "config/converter.yml: the address of converter must be a full web address") {
				t.Errorf("%s: %q", in.GivenName, in.RefusedAddresses)
			}
		}
		if _, err := TakeOverChemCLI(p); err != nil {
			t.Fatal(err)
		}
		for name, content := range files {
			got, err := os.ReadFile(filepath.Join(folder, name))
			if err != nil || string(got) != content[1] {
				t.Errorf("%s: %v\n%s", name, err, got)
			}
		}
	})
	t.Run("undone", func(t *testing.T) {
		dir, _ := setup(t)
		orig := takeoverFault
		t.Cleanup(func() { takeoverFault = orig })
		takeoverFault = func(step string) error {
			if step == takeoverStepRetire {
				return core.ToError("made up")
			}
			return nil
		}
		before := coretest.SnapshotTree(t, dir)
		if _, err := takeOverFixture(t); err == nil {
			t.Fatal("did not fail")
		}
		sameTree(t, before, coretest.SnapshotTree(t, dir))
	})
}
