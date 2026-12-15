package cli

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// Every flag that takes a secret as its value is kept out of the logged
// command line. A flag that names a file holding one is no secret.
func TestSecretFlagsAreNotLogged(t *testing.T) {
	secretName := regexp.MustCompile(`password|passwd|secret|token`)
	var walk func(cmd *cobra.Command)
	walk = func(cmd *cobra.Command) {
		check := func(f *pflag.Flag) {
			if secretName.MatchString(f.Name) && !strings.HasSuffix(f.Name, "-file") && f.Name != "secrets" /* a path too */ && f.Value.Type() != "bool" &&
				!slices.Contains(core.SecretFlags, f.Name) {
				t.Errorf("--%s of `%s` would be logged with its value; add it to core.SecretFlags", f.Name, cmd.CommandPath())
			}
		}
		cmd.LocalFlags().VisitAll(check)
		cmd.PersistentFlags().VisitAll(check)
		for _, c := range cmd.Commands() {
			walk(c)
		}
	}
	walk(rootCmd)
}
