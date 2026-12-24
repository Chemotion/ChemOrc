package cli

import (
	"strings"
	"testing"
)

// The `system` commands that act on an instance read -i, and don't say it has
// no effect on them.
func TestSelectedInstanceUsedBySystemCommands(t *testing.T) {
	t.Cleanup(testSetup(t))
	t.Cleanup(func() { resetCommandFlagsRecursively(rootCmd) })
	if err := rootCmd.PersistentFlags().Set("selected-instance", "testinst"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		"system check addresses", "system maintain parcel request", "system maintain parcel upgrade",
		"system plugins sign-in oidc show", "system plugins sign-in oidc set", "system plugins sign-in oidc test", "system plugins sign-in oidc disable",
		"system plugins sign-in shibboleth register", "system plugins sign-in shibboleth sign-in",
		"system plugins sign-in shibboleth app-id", "system plugins sign-in shibboleth check",
	} {
		cmd := findCommand(t, path)
		output := captureOutput(func() {
			if err := systemCmd.PersistentPreRunE(cmd, nil); err != nil {
				t.Errorf("%s: %v", path, err)
			}
		})
		if strings.Contains(output, "has no effect") {
			t.Errorf("%s: -i is called ineffective:\n%s", path, output)
		}
	}
}
