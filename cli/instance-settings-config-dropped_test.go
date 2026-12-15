package cli

import (
	"strings"
	"testing"
)

// The config files chemOrc keeps but does not offer are refused by view,
// set and delete, naming where to edit them.
func TestConfigRefusesTheFilesThatAreNotEditable(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	dropped := []string{
		"config/datacollectors.yml", "config/structure_editors.yml", "config/editors.yml",
		"config/inference.yml", "config/scifinder_n.yml", "config/radar.yml", "config/storage.yml",
		"config/shrine.yml", "config/profile_default.yml", "config/ui_components.yml", "config/database.yml",
	}
	for _, file := range dropped {
		for _, args := range [][]string{
			{"view", file},
			{"set", file, "--key", "a", "--value", "b"},
			{"delete", file},
			{"delete", file, "--key", "a"},
		} {
			var err error
			captureOutput(func() {
				rootCmd.SetArgs(append([]string{"instance", "settings", "config"}, args...))
				err = rootCmd.Execute()
			})
			if err == nil || !strings.Contains(err.Error(), "system maintain files") {
				t.Errorf("%v: err = %v, want a refusal naming where to edit the file", args, err)
			}
		}
	}
}
