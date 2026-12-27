package cli

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/proxy"
	"github.com/spf13/cobra"
)

var proxyAdvancedRootCmd = &cobra.Command{
	Use:         core.ProxyCompanion.Name,
	Annotations: traits(readOnly),
	Args:        cobra.NoArgs,
	Short:       "Manage reverse proxy (Nginx / Traefik / Apache)",
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runMenu(cmd, proxyMenuItems(cmd), "Select reverse proxy action:")
	},
}

// proxyMenuItems builds the proxy menu. Until a proxy is configured the menu
// only offers to set one up (one proxy at a time: nginx, Traefik or Apache); status, start, stop and reconfigure appear once one is.
func proxyMenuItems(cmd *cobra.Command) []menuItem {
	base := commandPathArgs(cmd)
	setup := func(label string, extra ...string) menuItem {
		return menuItem{label: label, args: append(append(append([]string{}, base...), "configure"), extra...)}
	}
	if !proxy.ProxyConfigured() {
		core.ZLog.Debug().Msg("Proxy menu: no proxy configured, offering the set-up choices only")
		items := []menuItem{
			setup("set up the reverse proxy with nginx", "--type", "nginx"),
			setup("set up the reverse proxy with Traefik", "--type", "traefik"),
			setup("set up the reverse proxy with Apache (choose it for the Shibboleth sign-in)", "--type", "apache"),
		}
		return items
	}
	return labeledSubItems(cmd,
		[2]string{"status", "status - check proxy running status"},
		[2]string{"start", "start - start proxy service"},
		[2]string{"stop", "stop - stop proxy service"},
		[2]string{"configure", "configure - set up reverse proxy parameters"},
		[2]string{"remove", "remove - take the reverse proxy away; each instance gets its own address back"},
	)
}

var proxyStatusCmd = &cobra.Command{
	Use:         "status",
	Annotations: traits(readOnly),
	Args:        cobra.NoArgs,
	Short:       "Check proxy running status",
	RunE: func(_ *cobra.Command, _ []string) error {
		status, err := proxy.ProxyStatus()
		if err != nil {
			return toError("failed to check proxy status: %w", err)
		}
		core.ZBoth.Info().Msgf("Proxy Service Status: %s", status)
		if proxyType, errType := proxy.DetectProxyType(); errType == nil && proxyType == "traefik" {
			announceToolAddresses("Traefik's dashboard", fmt.Sprintf("http://127.0.0.1:%d/dashboard/", proxy.TraefikDashboardPort()), core.TraefikDashboardBasePath+"/")
			core.ZBoth.Info().Msgf("Containers of your own: join the network %s and carry the labels traefik.enable=true, %s and traefik.docker.network=%s.", proxy.SharedNetworkName(), proxy.RouteLabel(), proxy.SharedNetworkName())
			if others, err := proxy.OtherContainers(); err == nil && len(others) > 0 {
				core.ZBoth.Info().Msgf("Other containers that use it: %s.", strings.Join(others, ", "))
			}
		}
		return nil
	},
}

var proxyStartCmd = &cobra.Command{
	Use:   "start",
	Args:  cobra.NoArgs,
	Short: "Start proxy service",
	RunE: func(_ *cobra.Command, _ []string) error {
		if err := proxy.StartProxy(); err != nil {
			return toError("failed to start proxy service: %w", err)
		}
		core.ShowDone("Proxy service started successfully!", "start the proxy service")
		return nil
	},
}

var proxyStopCmd = &cobra.Command{
	Use:   "stop",
	Args:  cobra.NoArgs,
	Short: "Stop proxy service",
	RunE: func(cmd *cobra.Command, _ []string) error {
		if err := confirmOtherContainers(cmd, "stops"); err != nil {
			return err
		}
		if err := proxy.StopProxy(); err != nil {
			return toError("failed to stop proxy service: %w", err)
		}
		core.ShowDone("Proxy service stopped successfully!", "stop the proxy service")
		return nil
	},
}

var validProxyTypes = []string{"nginx", "traefik", "apache"}

// allowedProxyTypes are the types a proxy of type from may change to; the
// check is the one that refuses the others.
func allowedProxyTypes(from string) []string {
	return slices.DeleteFunc(slices.Clone(validProxyTypes), func(to string) bool {
		return proxy.CheckTypeSwitch(from, to) != nil
	})
}

var proxyConfigureCmd = &cobra.Command{
	Use:   "configure",
	Args:  cobra.NoArgs,
	Short: "Set up reverse proxy parameters",
	Long: `Set up the reverse proxy: its type, its ports, and where its certificates come
from. Once it is set up, what you don't give stays as it is. The Shibboleth sign-in needs Apache and
has commands of its own (` + "`system plugins sign-in shibboleth`" + `).`,
	RunE: func(cmd *cobra.Command, _ []string) error {
		wasRunning := false
		if status, err := proxy.ProxyStatus(); err == nil {
			wasRunning = status == "Running"
		}
		oldContent := proxy.ProxyComposeContent()

		// What isn't given stays as it was configured.
		stored, configured := proxy.ReadProxySettings()

		proxyType := flagVal(cmd, "type")
		if !flagChanged(cmd, "type") {
			if configured {
				proxyType = stored.Type
			}
			if quietMode() && proxyType == "" {
				return toError("--type is required in quiet mode (one of: %s)", strings.Join(validProxyTypes, ", "))
			}
			if !quietMode() {
				choice, err := prompter.Select("Choose reverse proxy type:", currentFirst(allowedProxyTypes(stored.Type), proxyType))
				if err != nil {
					return err
				}
				proxyType = choice
			}
		}
		if core.ElementInSlice(proxyType, &validProxyTypes) == -1 {
			return toError("--type must be one of: %s", strings.Join(validProxyTypes, ", "))
		}
		if stored.Shibboleth && proxyType != "apache" {
			core.ZBoth.Warn().Msgf("Only Apache can do Shibboleth, so the Shibboleth sign-in ends with %s. Switch its button off in each ELN: `%s %s sign-in --%s`.", proxyType, core.CommandForCLI, strings.Join(shibbolethPath, " "), flagOff)
		}

		ownPorts := proxy.OwnPorts()
		httpPort, _ := cmd.Flags().GetInt("http-port")
		if flagChanged(cmd, "http-port") && (httpPort < 1 || httpPort > core.MaxPort) {
			return toError("--http-port %d: a port is a number between 1 and %d", httpPort, core.MaxPort)
		}
		if configured && !flagChanged(cmd, "http-port") {
			httpPort = stored.HTTPPort
		}
		if !flagChanged(cmd, "http-port") && !quietMode() {
			httpPortStr, err := prompter.String(fmt.Sprintf("Enter HTTP port (default %d):", httpPort), proxyPortValidate(ownPorts), strconv.Itoa(httpPort))
			if err != nil {
				return err
			}
			if p, convErr := strconv.Atoi(httpPortStr); convErr == nil && p > 0 {
				httpPort = p
			}
		}
		if httpPort <= 0 {
			httpPort = core.ProxyDefaultHTTPPort
		}

		httpsPort, _ := cmd.Flags().GetInt("https-port")
		if flagChanged(cmd, "https-port") && (httpsPort < 1 || httpsPort > core.MaxPort) {
			return toError("--https-port %d: a port is a number between 1 and %d", httpsPort, core.MaxPort)
		}
		if configured && stored.HTTPSPort > 0 && !flagChanged(cmd, "https-port") {
			httpsPort = stored.HTTPSPort
		}
		if !flagChanged(cmd, "https-port") && !quietMode() {
			httpsPortStr, err := prompter.String(fmt.Sprintf("Enter HTTPS port (default %d):", httpsPort), proxyPortValidate(ownPorts), strconv.Itoa(httpsPort))
			if err != nil {
				return err
			}
			if p, convErr := strconv.Atoi(httpsPortStr); convErr == nil && p > 0 {
				httpsPort = p
			}
		}
		if httpsPort <= 0 {
			httpsPort = core.ProxyDefaultHTTPSPort
		}

		sslType := flagVal(cmd, "ssl-type")
		if configured && !flagChanged(cmd, "ssl-type") {
			sslType = stored.SSL
		}
		// a certificate given is meant to be used
		certificateGiven := flagChanged(cmd, flagSSLCert) || flagChanged(cmd, flagSSLKey) || flagChanged(cmd, flagSSLChain)
		if certificateGiven && !flagChanged(cmd, "ssl-type") {
			sslType = core.SSLCustom
		}
		if !certificateGiven && !flagChanged(cmd, "ssl-type") && !quietMode() {
			choices := []string{
				core.SSLNone + " - HTTP only",
				core.SSLSelfSigned + " - Automatically generated self-signed certificate",
			}
			// Air-gapped: not offered at all, Let's Encrypt is on the internet.
			if !core.Airgapped() {
				choices = append(choices, core.SSLLetsEncrypt+" - Let's Encrypt certificate, renewed automatically")
			}
			sslChoice, err := prompter.Select("Choose SSL configuration type:", currentFirst(append(choices, core.SSLCustom+" - User provided certificate/key"), sslType))
			if err != nil {
				return err
			}
			sslType, _, _ = strings.Cut(sslChoice, " - ")
		}
		if sslType == "" {
			sslType = core.SSLNone
		}
		if core.ElementInSlice(sslType, &core.ProxySSLTypes) == -1 {
			return toError("--ssl-type must be one of: %s", strings.Join(core.ProxySSLTypes, ", "))
		}

		// Traefik's dashboard: --dashboard-port, else the one it has (or a free
		// one), asked for when interactive.
		dashboardPort := 0
		if proxyType == "traefik" {
			dashboardPort, _ = cmd.Flags().GetInt("dashboard-port")
			if flagChanged(cmd, "dashboard-port") && dashboardPort <= 0 {
				return toError("--dashboard-port must be a number between 1 and %d", core.MaxPort)
			}
			if !flagChanged(cmd, "dashboard-port") && !quietMode() {
				suggested := proxy.TraefikDashboardPort()
				if !configured || stored.Type != "traefik" || stored.DashboardPort == 0 {
					if free, err := proxy.FreeDashboardPort(httpPort, httpsPort); err == nil {
						suggested = free
					}
				}
				answer, err := prompter.String(fmt.Sprintf("Enter Traefik dashboard port (default %d):", suggested), proxyPortValidate(ownPorts), strconv.Itoa(suggested))
				if err != nil {
					return err
				}
				if p, convErr := strconv.Atoi(answer); convErr == nil && p > 0 {
					dashboardPort = p
				}
			}
		}

		for flag, needs := range map[string]string{"dashboard-port": "--type traefik", "ssl-email": "--ssl-type " + core.SSLLetsEncrypt} {
			if flagChanged(cmd, flag) && (flag == "dashboard-port" && proxyType != "traefik" || flag == "ssl-email" && sslType != core.SSLLetsEncrypt) {
				return toError("--%s needs %s", flag, needs)
			}
		}

		// Before anything is written: ports that are in use or a tool's.
		if err := proxy.CheckPorts(proxyType, httpPort, httpsPort, dashboardPort, sslType); err != nil {
			return toError("%w", err)
		}

		sslEmail := flagVal(cmd, "ssl-email")
		if sslType == core.SSLLetsEncrypt {
			if core.Airgapped() {
				return proxy.ErrLetsEncryptAirgapped
			}
			if !flagChanged(cmd, "ssl-email") {
				sslEmail = stored.SSLEmail
			}
			if !flagChanged(cmd, "ssl-email") && quietMode() && sslEmail == "" {
				return toError("--ssl-email is required in quiet mode with --ssl-type=%s", core.SSLLetsEncrypt)
			}
			if !flagChanged(cmd, "ssl-email") && !quietMode() {
				consoleln(proxy.LetsEncryptHostHelp)
				consoleln(proxy.LetsEncryptEmailHelp)
				v, err := prompter.String("Enter your email address for Let's Encrypt:", proxy.ValidateLetsEncryptEmail, sslEmail)
				if err != nil {
					return err
				}
				sslEmail = v
			}
			if err := proxy.CheckLetsEncrypt(sslEmail); err != nil {
				return err
			}
		}

		if certificateGiven && sslType != core.SSLCustom {
			return toError("--%s, --%s and --%s need --ssl-type %s", flagSSLCert, flagSSLKey, flagSSLChain, core.SSLCustom)
		}
		var certificate *proxy.CustomCertificate
		if sslType == core.SSLCustom {
			var err error
			if certificate, err = customCertificate(cmd, certificateGiven); err != nil {
				return err
			}
		}

		// Shibboleth has commands of its own: here it stays as it is.
		shibboleth := proxyType == "apache" && stored.Shibboleth && !core.Airgapped()

		want := proxy.ProxySettings{
			Type: proxyType, HTTPPort: httpPort, HTTPSPort: httpsPort, DashboardPort: dashboardPort,
			SSL: sslType, SSLEmail: sslEmail,
			Shibboleth: shibboleth, IdpMetadata: stored.IdpMetadata, ShibbolethKeyBits: stored.ShibbolethKeyBits, ShibbolethContact: stored.ShibbolethContact,
		}
		if err := proxy.ConfigureProxy(want, certificate); err != nil {
			return toError("failed to configure reverse proxy: %w", err)
		}
		core.ShowDone("Successfully configured %s reverse proxy! Use start to run it.", "", proxyType)
		// PUBLIC_URL is a container environment variable: a running
		// instance only sees the proxy's address once recreated.
		if proxied := proxy.ProxiedInstances(); len(proxied) > 0 && !core.DryRun() {
			core.ZBoth.Info().Msgf("The public address (PUBLIC_URL) of %s now is the proxy's; restart running ones (`%s restart -i <name>`) to apply it.", strings.Join(proxied, ", "), core.NameCLI)
		}
		// A running proxy takes the new configuration only when its container is
		// made again, so a restart is offered.
		// A Shibboleth configure always rebuilds the image (with the latest
		// Debian updates), which only a recreated container runs; a new certificate is read at
		// the start.
		changed := !bytes.Equal(oldContent, proxy.ProxyComposeContent()) || shibboleth || certificate != nil
		if wasRunning && changed && !core.DryRun() {
			restart, err := resolveConfirm("The proxy is running and its configuration changed — restart it now to apply the changes?", true)
			if err != nil {
				return err
			}
			if restart {
				if err := proxy.RestartProxy(); err != nil {
					return toError("failed to restart proxy service: %w", err)
				}
				core.ShowDone("Proxy service restarted successfully!", "restart the proxy service")
			}
		}
		return offerInstanceRestart(stored.Type, proxyType)
	},
}

// offerInstanceRestart says which running instances need a restart because
// the proxy is new or of another type, and offers it; quiet mode names the command.
func offerInstanceRestart(oldType, newType string) error {
	if core.DryRun() {
		return nil
	}
	names := proxy.InstancesToRestart(oldType)
	if len(names) == 0 {
		return nil
	}
	core.ZBoth.Info().Msgf("The proxy (%s) can't reach %s until restarted.", newType, strings.Join(names, ", "))
	return offerRestartOf(names)
}

// offerRestartOf offers to restart the running instances names, which take
// a change of the proxy only when their containers are made again; quiet
// mode names the command. One that fails doesn't keep the others from it. With
// no names, or in a dry run, it does nothing.
func offerRestartOf(names []string) error {
	if len(names) == 0 || core.DryRun() {
		return nil
	}
	if quietMode() {
		core.ZBoth.Info().Msgf("Restart each with `%s restart -i <name>`.", core.NameCLI)
		return nil
	}
	restart, err := prompter.Confirm("Restart "+strings.Join(names, ", ")+" now?", true)
	if err != nil || !restart {
		return err
	}
	var errs []error
	for _, name := range names {
		if err := restartInstance(name); err != nil {
			errs = append(errs, toError("could not restart %s: %w", name, err))
		}
	}
	return errors.Join(errs...)
}

// proxyPortValidate is the check of a proxy port's question: portValidateOwn,
// and not the port of a web tool or an instance (as proxy.CheckPorts).
func proxyPortValidate(own []int) func(string) error {
	return func(input string) error {
		if port, err := strconv.Atoi(strings.TrimSpace(input)); err == nil {
			if owner := proxy.PortOwner(port); owner != "" {
				return toError("port %d belongs to %s; choose another port", port, owner)
			}
		}
		return portValidateOwn(own)(input)
	}
}

// currentFirst puts the choice that starts with current (the one configured)
// in front, where a menu's cursor is.
func currentFirst(choices []string, current string) []string {
	ordered := slices.Clone(choices)
	if current != "" {
		if i := slices.IndexFunc(ordered, func(c string) bool { return strings.HasPrefix(c, current) }); i > 0 {
			ordered = slices.Insert(slices.Delete(ordered, i, i+1), 0, choices[i])
		}
	}
	return ordered
}

func init() {
	proxyConfigureCmd.Flags().String("type", "", "Reverse proxy type: nginx, traefik, or apache")
	proxyConfigureCmd.Flags().Int("http-port", core.ProxyDefaultHTTPPort, "HTTP port")
	proxyConfigureCmd.Flags().Int("https-port", core.ProxyDefaultHTTPSPort, "HTTPS port")
	proxyConfigureCmd.Flags().Int("dashboard-port", 0, "Port of Traefik's dashboard on this machine only (only used with --type=traefik; default: the one it has, else the first free one from "+strconv.Itoa(core.TraefikDashboardDefaultPort)+")")
	proxyConfigureCmd.Flags().String("ssl-type", "none", "SSL configuration: "+strings.Join(core.ProxySSLTypes, ", "))
	proxyConfigureCmd.Flags().String("ssl-email", "", "Your email address for Let's Encrypt, which writes to it about your certificates (required with --ssl-type=letsencrypt)")
	proxyConfigureCmd.Flags().String(flagSSLCert, "", "File with your own certificate (PEM), for --ssl-type custom; chemOrc checks it and keeps a copy")
	proxyConfigureCmd.Flags().String(flagSSLKey, "", "File with the certificate's private key, without a password (not needed when the key is in the certificate's file)")
	proxyConfigureCmd.Flags().String(flagSSLChain, "", "File with the intermediate certificates (not needed when they are in the certificate's file)")

	proxyStopCmd.Flags().Bool(flagForce, false, "Stop Traefik also while containers that are not chemOrc's use it (required for that in quiet mode)")
	proxyAdvancedRootCmd.AddCommand(proxyStatusCmd)
	proxyAdvancedRootCmd.AddCommand(proxyStartCmd)
	proxyAdvancedRootCmd.AddCommand(proxyStopCmd)
	proxyAdvancedRootCmd.AddCommand(proxyConfigureCmd)
	proxyAdvancedRootCmd.AddCommand(proxyRemoveCmd)
}
