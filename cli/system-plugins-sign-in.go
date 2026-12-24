package cli

import (
	"github.com/spf13/cobra"
)

// systemSignInCmd groups the ways users sign in to an ELN beyond a password
// of the ELN's own. The ways need different things in front of the ELN.
var systemSignInCmd = &cobra.Command{
	Use:         "sign-in",
	Annotations: traits(readOnly),
	Args:        cobra.NoArgs,
	Short:       "Set up how users sign in to the ELN with an account elsewhere: OpenID Connect or Shibboleth",
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runMenu(cmd, labeledSubItems(cmd,
			[2]string{"oidc", "oidc - sign in with OpenID Connect"},
			[2]string{"shibboleth", "shibboleth - sign in with Shibboleth (SAML); needs Apache"}), "Choose a way to sign in:")
	},
}

func init() {
	systemSignInCmd.AddCommand(oidcCmd, shibbolethCmd)
}
