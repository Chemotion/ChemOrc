package cli

import (
	"errors"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/proxy"
	"github.com/Chemotion/chemOrc/engine/signin"
	"github.com/spf13/cobra"
)

// flagForce lets Traefik stop or go while containers that are not chemOrc's
// use it; quiet mode can't ask.
const flagForce = "force"

// otherContainersWord is what the user types to let Traefik stop or go while
// other containers use it.
const otherContainersWord = "traefik"

var proxyRemoveCmd = &cobra.Command{
	Use:   "remove",
	Args:  cobra.NoArgs,
	Short: "Take the reverse proxy away; each instance gets its own address back",
	Long: `Stop the reverse proxy and take it away: its folder is moved aside (proxy.removed-<YYYYMMDD-HHMMSS>, with its
certificates and logs), and each instance gets its own address back once it is restarted. This is
also the way from one type of proxy to another, except from nginx: remove it, then set up the new one.
While the proxy runs the Shibboleth sign-in, take Shibboleth off first.`,
	RunE: func(cmd *cobra.Command, _ []string) error {
		if !proxy.ProxyConfigured() {
			return toError("no reverse proxy is set up")
		}
		if settings, _ := proxy.ReadProxySettings(); settings.Shibboleth {
			return toError("%w", proxy.ErrProxyShibboleth)
		}
		// the ELN's Shibboleth address must not be reachable without a proxy
		// that guards it
		if shown := signin.ShownButtons(); len(shown) > 0 {
			return toError("the ELN of %s shows the Shibboleth button, or may show it when it starts again (a stopped instance set up for Shibboleth, or one that doesn't answer). Switch it off first: `%s %s sign-in --%s -i <name>`", strings.Join(shown, ", "), core.CommandForCLI, strings.Join(shibbolethPath, " "), flagOff)
		}
		sure, err := confirmAction("Take the reverse proxy away? Instances with a web address of their own can't be reached by it until you set up a proxy again", true, "")
		if err != nil || !sure {
			return err
		}
		if err := confirmOtherContainers(cmd, "is removed"); err != nil {
			return err
		}
		restart, err := proxy.RemoveProxy()
		if err != nil {
			return toError("could not take the reverse proxy away: %w", err)
		}
		core.ShowDone("The reverse proxy is gone; its folder is kept aside, with its certificates.", "remove the reverse proxy")
		if len(restart) > 0 && !core.DryRun() {
			core.ZBoth.Info().Msgf("%s keep(s) the proxy's address until restarted.", strings.Join(restart, ", "))
		}
		return offerRestartOf(restart)
	},
}

// confirmOtherContainers lets Traefik stop or go (action: "stops", "is
// removed") while containers that are not chemOrc's use it only when the
// user says so: by typing otherContainersWord, or with --force (the only way
// in quiet mode).
func confirmOtherContainers(cmd *cobra.Command, action string) error {
	err := proxy.CheckOtherContainers(action, flagOn(cmd, flagForce))
	others, ok := errors.AsType[*proxy.OtherContainersError](err)
	if !ok {
		return err
	}
	if quietMode() {
		return toError("%w. Add --%s to go on anyway", err, flagForce)
	}
	core.ZBoth.Warn().Msgf("Other containers use the reverse proxy (Traefik): %s. They can't be reached through it once it %s.", strings.Join(others.Names, ", "), action)
	typed, errAsk := prompter.String(toSprintf("Type %q to go on anyway", otherContainersWord), nil)
	if errAsk != nil {
		return errAsk
	}
	if strings.TrimSpace(typed) != otherContainersWord {
		return toError("not confirmed; nothing was changed")
	}
	core.LogDecision("", "proxy and other containers").Str("choice", "go on").Strs("containers", others.Names).
		Str("reason", "confirmed by typing").Msgf("Going on although other containers use Traefik: %s.", strings.Join(others.Names, ", "))
	return nil
}

func init() {
	proxyRemoveCmd.Flags().Bool(flagForce, false, "Remove Traefik also while containers that are not chemOrc's use it (required for that in quiet mode)")
}
