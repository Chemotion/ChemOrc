package engine

import (
	"os"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// An address or routing change that compose.orc.yml or chem_orc.yml can't
// take leaves both files and the settings as they were.
func TestInstanceAddressChangesAreAllOrNothing(t *testing.T) {
	for name, change := range map[string]func() error{
		"address": func() error {
			_, _, err := InstanceSetAddress("alpha", "https://other.example.org")
			return err
		},
		"routing": func() error {
			_, err := InstanceSetProxyRouting("alpha", false)
			return err
		},
	} {
		for _, broken := range []string{core.OrcComposeFilename, core.DefaultConfigFilepath} {
			t.Run(name+", "+broken+" can't be written", func(t *testing.T) {
				coretest.StubDockerOK(t)
				cfgPath := coretest.ConfigBaselineFixture(t)
				instanceFolder(t, "alpha-a1b2c3")
				orc := core.WorkPath(core.InstancesWord, "alpha-a1b2c3", core.OrcComposeFilename)
				address := core.Conf.GetString("instances.alpha.accessAddress")
				config, err := os.ReadFile(cfgPath)
				if err != nil {
					t.Fatal(err)
				}
				orcBefore := []byte("services: {}\n")
				if broken == core.OrcComposeFilename {
					orcBefore = []byte("services: [\n")
				} else {
					config = []byte("a: [\n")
				}
				for path, content := range map[string][]byte{cfgPath: config, orc: orcBefore} {
					if err := os.WriteFile(path, content, 0o600); err != nil {
						t.Fatal(err)
					}
				}

				// a second name of chem_orc.yml tells whether it was written anew
				kept := cfgPath + ".kept"
				if err := os.Link(cfgPath, kept); err != nil {
					t.Fatal(err)
				}

				if err := change(); err == nil {
					t.Fatal("no error")
				}
				if got := core.Conf.GetString("instances.alpha.accessAddress"); got != address || core.Conf.IsSet("instances.alpha."+core.NoProxyKey) {
					t.Errorf("the settings are not as before: address %q", got)
				}
				for path, content := range map[string][]byte{cfgPath: config, orc: orcBefore} {
					if got, _ := os.ReadFile(path); string(got) != string(content) {
						t.Errorf("%s is not as before:\n%s", path, got)
					}
				}
				was, errWas := os.Stat(kept)
				is, errIs := os.Stat(cfgPath)
				if errWas != nil || errIs != nil || !os.SameFile(was, is) {
					t.Error("chem_orc.yml was written for a change that failed")
				}
			})
		}
	}
}
