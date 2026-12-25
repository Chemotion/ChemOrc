package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Chemotion/chemOrc/api"
	"github.com/Chemotion/chemOrc/core"
	"github.com/spf13/cobra"
	yaml "go.yaml.in/yaml/v3"
)

// clientOnlyCommands only talk to a remote installation (over SSH), so they
// need none of their own: the start-up makes no identity key for them, asks
// no telemetry or image question and doesn't look for Docker.
var clientOnlyCommands = map[string]bool{
	"gui connect": true,
}

var connectGuiCmd = &cobra.Command{
	Use: "connect <server>",
	// client side; talks to a remote dashboard
	Annotations: traits(readOnly),
	Short:       "Establish an SSH port-forwarding connection to a headless GUI server",
	Long: `Establish an SSH port-forwarding connection to a headless GUI server and open the dashboard in your browser.
The tunnel sends keep-alive messages, so a dead link is found within about 30 seconds. When the tunnel is
lost (the network changed, the link died) it says "Connection lost; reconnecting…" and tries again with
growing pauses (1 second, doubling, at most 30 seconds) on the same local port, so the browser's session
goes on, and says "Reconnected." when it is back. A reconnection never asks for a password: it needs a key
or agent login. Ctrl-C ends the connection; the headless server keeps running.`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if flagChanged(cmd, "port") {
			return toError("--port is for the server's side; give --local-port for this machine or --remote-gui-port for the server's")
		}
		host, err := resolveConnectServer(args)
		if err != nil {
			return err
		}
		clientServerHost = host

		clientSSHUser, err = resolveOptionalStringFlag(cmd, "ssh-user", "Enter the SSH user for the remote host (blank = default):", clientSSHUser)
		if err != nil {
			return err
		}
		clientSSHPort, err = resolveOptionalStringFlag(cmd, "ssh-port", "Enter the SSH port for the remote host:", clientSSHPort)
		if err != nil {
			return err
		}
		if err := checkSSHTarget(clientServerHost, clientSSHUser, clientSSHPort); err != nil {
			return err
		}
		if flagChanged(cmd, "token") {
			clientSSHToken = flagVal(cmd, "token")
		} else if !quietMode() {
			if clientSSHToken, err = hiddenInput("Enter a one-time connection token (blank = auto-resolve via SSH):"); err != nil {
				return err
			}
		}
		connectRemoteGuiPort, err = resolveOptionalIntFlag(cmd, "remote-gui-port", connectRemoteGuiPort, "Enter the GUI server's port on the remote host (blank = auto-resolve via SSH):", 0)
		if err != nil {
			return err
		}

		sshHostAlias := clientServerHost

		// Resolve port and token (from CLI flags or from remote chem_orc.yml config file via SSH)
		var remoteGuiPort int
		var apiToken string

		if connectRemoteGuiPort != 0 && clientSSHToken != "" {
			remoteGuiPort = connectRemoteGuiPort
			apiToken = clientSSHToken
		} else {
			// Fixed, portable command: `gui headless` writes its session into
			// the shared ~/.chemorc_state file's gui_state section (same YAML
			// shape as chem_orc.yml's gui_state block). No process discovery
			// (the old pgrep/pwdx approach matched
			// any process containing "headless" and was Linux-only); fall back
			// to chem_orc.yml in the SSH login directory for older servers.
			cmdStr := `cat "$HOME/` + core.GUIStateFilename + `" 2>/dev/null || cat chem_orc.yml`
			core.ZBoth.Info().Msg("Resolving remote headless session info via SSH...")
			sshCmd := sshTunnelCommand("ssh", append(sshArgs(sshHostAlias, clientSSHUser, clientSSHPort), cmdStr)...)
			sshCmd.Stdin = os.Stdin
			said := keepErrorText(sshCmd)
			outBytes, errOut := sshCmd.Output()
			errOut = said.explain(errOut)
			if errOut != nil {
				return toError("failed to read chem_orc.yml from remote server via SSH (ensure headless is running and SSH access is configured): %w", errOut)
			}

			var configYml struct {
				GUIState struct {
					Port  int    `yaml:"port"`
					Token string `yaml:"token"`
				} `yaml:"gui_state"`
			}
			if errYaml := yaml.Unmarshal(outBytes, &configYml); errYaml != nil {
				return toError("failed to parse remote chem_orc.yml: %w", errYaml)
			}

			if configYml.GUIState.Port == 0 || configYml.GUIState.Token == "" {
				return toError("remote chem_orc.yml does not contain active GUI session info; is the headless server running?")
			}

			remoteGuiPort, apiToken = configYml.GUIState.Port, configYml.GUIState.Token
			// what was given counts
			if connectRemoteGuiPort != 0 {
				remoteGuiPort = connectRemoteGuiPort
			}
			if clientSSHToken != "" {
				apiToken = clientSSHToken
			}
		}

		// Local port defaults to the remote GUI port (the resolved value the
		// user already knows the session runs on) rather than a fixed port.
		clientLocalPort, err = resolveOptionalIntFlag(cmd, "local-port", clientLocalPort, "Enter the local port to run the client GUI proxy on:", remoteGuiPort)
		if err != nil {
			return err
		}

		// Check if local port is in use and fall back to a free one if so —
		// always, not just when left at some particular literal value.
		localAddr := fmt.Sprintf("127.0.0.1:%d", clientLocalPort)
		localListener, errListener := net.Listen("tcp", localAddr)
		if errListener != nil {
			core.ZBoth.Warn().Msgf("Port %d is already in use. Attempting to allocate a free port dynamically...", clientLocalPort)
			localListener, errListener = net.Listen("tcp", "127.0.0.1:0")
			if errListener == nil {
				clientLocalPort = localListener.Addr().(*net.TCPAddr).Port
				localAddr = fmt.Sprintf("127.0.0.1:%d", clientLocalPort)
			}
			if errListener != nil {
				return toError("failed to start local listener on %s: %w", localAddr, errListener)
			}
		}
		// Close listener immediately so standard ssh subcommand can bind to it
		localListener.Close()

		// Establish SSH port forwarding tunnel using standard OS ssh command.
		// One forward: the dashboard's server also serves the remote host's
		// Dozzle and Traefik dashboard (api/tool-proxy.go).
		core.ZBoth.Info().Msgf("Establishing SSH tunnel on %s...", guiConnectAddress(clientLocalPort))
		tunnelArgs := sshTunnelArgs(sshHostAlias, clientSSHUser, clientSSHPort, clientLocalPort, remoteGuiPort)
		// before the tunnel starts: a signal must never leave it behind
		sigChan := make(chan os.Signal, 1)
		signal.Notify(sigChan, core.EndingSignals()...)
		defer signal.Stop(sigChan)
		tunnel, errStart := startSSHTunnel(tunnelArgs, true)
		if errStart != nil {
			return toError("failed to start SSH tunnel process: %w", errStart)
		}
		defer tunnel.Kill()

		select {
		case <-tunnel.ended:
			return toError("SSH tunnel process exited immediately: %w; check your SSH configuration, host reachability, and credentials", tunnel.result)
		case <-sigChan:
			return nil
		case <-time.After(1 * time.Second):
			// Process is still running after 1 second, proceed to open browser
		}

		// clientDone is closed (once) by any background monitor that detects the
		// session is over; the main flow below selects on it instead of the
		// monitors calling os.Exit (which would skip deferred cleanups).
		clientDone := make(chan struct{})
		var clientDoneOnce sync.Once
		endClient := func() { clientDoneOnce.Do(func() { close(clientDone) }) }

		// The background goroutines must not outlive this RunE: every exit path
		// ends the session (clientDone) and waits for them, so none logs or
		// reads global state after the command has returned.
		// Registered before the tunnel kill below, so it runs after it.
		var background sync.WaitGroup
		defer func() {
			endClient()
			background.Wait()
		}()

		// Keep the tunnel up: when the link dies or the network changes, bring
		// it back on the same local port, so the browser's session goes on.
		var reconnecting atomic.Bool
		background.Go(func() {
			superviseTunnel(clientDone, tunnel, redialTunnel(tunnelArgs, clientLocalPort, core.GUIReconnectLimit, clientDone), &reconnecting, sleepUnlessDone,
				func() { core.ZBoth.Warn().Msg("Connection lost; reconnecting…") },
				func() { core.ZBoth.Info().Msg("Reconnected.") })
		})

		// The health check runs beside this command: it gets its own copy of
		// the port, as the flag's variable can be written again meanwhile.
		localPort := clientLocalPort

		// Watch the remote dashboard through the tunnel.
		var connectErr error // written before clientDone closes
		background.Go(func() {
			probe := func() (int, error) {
				resp, errResp := authedRequest("GET", guiConnectAddress(localPort)+"/api/instances", apiToken, core.GUIProbeTimeout)
				if errResp != nil {
					return 0, errResp
				}
				_ = resp.Body.Close()
				return resp.StatusCode, nil
			}
			err := watchRemoteGUI(clientDone, probe, 2*time.Second, core.GUIConnectLimit, deadLinkTolerance(&reconnecting))
			clientDoneOnce.Do(func() { connectErr = err; close(clientDone) })
		})

		core.InfoWithSecret(fmt.Sprintf("Opening browser to %s...", guiConnectURL(clientLocalPort, apiToken)), apiToken)
		background.Go(func() {
			openConnectedBrowser(clientDone, localPort, apiToken)
		})

		// The tunnel ends on any exit path: the supervisor kills it when
		// clientDone closes; goroutines only signal clientDone.

		select {
		case <-sigChan:
			// The client leaving ends only the tunnel: the headless server
			// serves other clients too and stops only on its own signal or an
			// explicit shutdown from the dashboard.
			core.ZLog.Debug().Msg("Client left; the headless remote server is left running")
		case <-clientDone:
			// tunnel died or remote server went away; nothing to shut down remotely
			if connectErr != nil {
				return connectErr
			}
		}

		core.ZBoth.Info().Msg("SSH tunnel client shutting down gracefully...")
		return nil
	},
}

// watchRemoteGUI asks the remote dashboard (probe: the HTTP status, or why
// there was none) at every interval until done closes. It returns nil when
// the connection was up and has ended, and why when it never came up: the
// token is refused, or there is no proper answer within limit.
func watchRemoteGUI(done <-chan struct{}, probe func() (int, error), interval, limit time.Duration, tolerate func(silent time.Duration) bool) error {
	t := time.NewTicker(interval)
	defer t.Stop()
	established := false
	started := time.Now()
	var failingSince time.Time // when the answers stopped, once the connection was up
	for {
		select {
		case <-done:
			return nil
		case <-t.C:
		}
		status, err := probe()
		if err == nil {
			failingSince = time.Time{}
		}
		switch {
		case err == nil && status == http.StatusOK:
			established = true
		case established && err != nil:
			// the tunnel may be coming back (tolerate): a dead link takes a
			// while to be found, and the reconnection a while more
			if failingSince.IsZero() {
				failingSince = time.Now()
			}
			if tolerate != nil && tolerate(time.Since(failingSince)) {
				continue
			}
			core.ZBoth.Warn().Msg("Failed to ping remote GUI server. Exiting client...")
			return nil
		case established:
			core.ZBoth.Warn().Msg("Remote headless server has shut down. Exiting client...")
			return nil
		case err == nil && (status == http.StatusUnauthorized || status == http.StatusForbidden):
			return toError("the remote dashboard refused the token: it is wrong, or of an earlier session. Leave --token and --remote-gui-port out to use the running session's own")
		case time.Since(started) > limit && err != nil:
			return toError("no connection to the remote dashboard within %s: %w", limit, err)
		case time.Since(started) > limit:
			return toError("the remote dashboard did not answer properly within %s (HTTP status %d)", limit, status)
		}
	}
}

// guiConnectAddress is where the tunnel's local end listens. The tunnel binds
// 127.0.0.1 only, so the address is not "localhost", which a browser may
// resolve to ::1, where another process may be listening.
func guiConnectAddress(port int) string { return fmt.Sprintf("http://127.0.0.1:%d", port) }

// guiConnectURL is the address of the dashboard with what signs in: the token
// for the user's eyes, a login code for the browser's command line.
func guiConnectURL(port int, credential string) string {
	return guiConnectAddress(port) + "/?token=" + url.QueryEscape(credential)
}

// openConnectedBrowser opens the browser with a login code of the remote
// dashboard. The tunnel may take a moment, so it asks until there is an
// answer, the session ends or GUIConnectLimit is over. A dashboard that
// gives no code gets the plain address, where it asks for the token.
func openConnectedBrowser(done <-chan struct{}, port int, token string) {
	for end := time.Now().Add(core.GUIConnectLimit); ; {
		code, answered, err := askLoginCode(guiConnectAddress(port), token)
		if err == nil {
			openBrowser(guiConnectURL(port, code))
			return
		}
		if answered || time.Now().After(end) {
			core.ZBoth.Warn().Err(err).Msg("Could not sign the browser in by itself; paste the token shown above when the dashboard asks for it.")
			openBrowser(guiConnectAddress(port) + "/")
			return
		}
		select {
		case <-done:
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// askLoginCode gets a login code from the dashboard at address; answered
// says whether there was any answer. A variable for tests.
var askLoginCode = func(address, token string) (code string, answered bool, err error) {
	resp, err := authedRequest(http.MethodPost, address+api.LoginCodePath, token, core.GUIProbeTimeout)
	if err != nil {
		return "", false, err
	}
	defer resp.Body.Close()
	var answer api.LoginCodeAnswer
	if resp.StatusCode != http.StatusOK {
		return "", true, toError("the dashboard answered %s", resp.Status)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<10)).Decode(&answer); err != nil || answer.Code == "" {
		return "", true, toError("the dashboard gave no login code")
	}
	return answer.Code, true, nil
}
