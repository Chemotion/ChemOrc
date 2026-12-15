package cli

import (
	"context"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"syscall"

	"github.com/Chemotion/chemOrc/api"
	"github.com/Chemotion/chemOrc/core"
	"github.com/rs/zerolog"
	"github.com/spf13/cobra"
)

var headlessGuiCmd = &cobra.Command{
	Use:   "headless",
	Short: "Start GUI server headlessly and print connection instructions to the terminal",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		host, _ := cmd.Flags().GetString("host")
		port, _ := cmd.Flags().GetInt("port")
		if err := applyServerToken(cmd); err != nil {
			return err
		}

		// Acquire GUI lock file to prevent concurrent execution
		// Through AcquireConfigLock, so this process's own WriteConfig calls
		// know it holds the lock.
		if errLock := core.AcquireConfigLock(); errLock != nil {
			return toError("cannot start GUI server: %w", errLock)
		}
		defer core.ReleaseConfigLock()
		if err := refreshConfig(cmd.Root()); err != nil {
			return err
		}

		// 1. This host's name for the connect command. Not an interface
		// address: behind a jump host or on an IPv6-only host the first
		// address is an internal one the client cannot reach.
		serverName := headlessHostName()

		// 2. Resolve current OS username
		sshUser := os.Getenv("USER")
		if sshUser == "" {
			sshUser = "root"
		}

		// 3. Get active SSH port (check from sshd_config or default to 22)
		sshPortVal := 22
		if sshdBytes, errRead := os.ReadFile("/etc/ssh/sshd_config"); errRead == nil {
			lines := strings.Split(string(sshdBytes), "\n")
			for _, line := range lines {
				line = strings.TrimSpace(line)
				if strings.HasPrefix(strings.ToLower(line), "port ") {
					fields := strings.Fields(line)
					if len(fields) >= 2 {
						if p, errParse := strconv.Atoi(fields[1]); errParse == nil {
							sshPortVal = p
							break
						}
					}
				}
			}
		}

		// Generate token
		token, errToken := api.GenerateToken()
		if errToken != nil {
			return errToken
		}

		// Remove stale session state left by a previous run (e.g. SIGKILL)
		if errClear := core.ClearGUIState(); errClear != nil {
			core.ZBoth.Warn().Err(errClear).Msg("Failed to remove stale gui_state from config file")
		}
		core.RemoveGUIStateFile()

		// Check if config file exists
		configExists := core.ExistingFile(core.Conf.ConfigFileUsed())

		if configExists {
			// Write port and token to chem_orc.yml
			core.Conf.Set("gui_state.port", port)
			core.Conf.Set("gui_state.token", token)
			if errSave := core.WriteConfig(false); errSave != nil {
				core.ZBoth.Error().Err(errSave).Msg("Failed to write gui_state config to chem_orc.yml")
			}
		}

		// Well-known state file so `gui connect` resolves the session with a
		// fixed path over SSH (no process discovery)
		if errState := core.WriteGUIStateFile(port, token); errState != nil {
			core.ZBoth.Warn().Err(errState).Msg("Failed to write GUI state file; `gui connect` will fall back to reading chem_orc.yml")
		}

		// Clean up session state on exit — via the locked engine helpers, not a
		// raw read/modify/write that races concurrent config writes
		cleanup := func() {
			core.ZBoth.Info().Msg("Cleaning up GUI session state...")
			if configExists {
				if errClear := core.ClearGUIState(); errClear != nil {
					core.ZBoth.Error().Err(errClear).Msg("Failed to clean gui_state from config file")
				}
			}
			core.RemoveGUIStateFile()
		}
		defer cleanup()

		// Capture signals: a graceful server shutdown makes api.Start return,
		// so RunE returns and the deferred cleanup/lock release run normally.
		defer watchShutdownSignals(api.Shutdown)()

		// 4. Construct local client connection command line
		var connectCmd string
		if configExists {
			connectCmd = fmt.Sprintf("./%s gui connect %s --ssh-user %s --ssh-port %d",
				core.NameCLI, serverName, sshUser, sshPortVal)
		} else {
			connectCmd = fmt.Sprintf("./%s gui connect %s --ssh-user %s --ssh-port %d --token %s --remote-gui-port %d",
				core.NameCLI, serverName, sshUser, sshPortVal, token, port)
		}

		core.ZBoth.Info().Msg("Headless GUI server started successfully!")
		core.ZBoth.Info().Msg("=== Headless Connection Instructions ===")
		core.ZBoth.Info().Msg("Run the following command on your local client machine to establish the tunnel:")
		core.InfoWithSecret("  "+connectCmd, token)
		core.ZBoth.Info().Msg("Use whatever name or SSH alias reaches this machine from the client in place of the host name above.")
		core.ZBoth.Info().Msg("========================================")

		// Redefine zerolog's exit handler to panic rather than call os.Exit
		zerolog.FatalExitFunc = func() {
			panic("fatal logger call in engine package")
		}

		if err := api.StartHeadless(host, port); err != nil {
			return toError("GUI server failed to start: %w", err)
		}
		return nil
	},
}

// lookupCanonicalName asks DNS for a host's canonical name, for no longer
// than core.DNSLookupTimeout: the name is only a hint, and a host without a
// reachable DNS server would otherwise keep the dashboard from starting for
// the resolver's whole timeout. Tests replace it.
var lookupCanonicalName = func(host string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), core.DNSLookupTimeout)
	defer cancel()
	return net.DefaultResolver.LookupCNAME(ctx, host)
}

// osHostname is os.Hostname; tests replace it.
var osHostname = os.Hostname

// headlessHostName is this host's name for `gui connect`: the fully
// qualified one when the resolver knows it, else the plain host name, else a
// placeholder.
func headlessHostName() string {
	name, err := osHostname()
	if err != nil || name == "" {
		core.ZLog.Debug().Err(err).Msg("Could not read this host's name; the connect command shows a placeholder")
		return "<SERVER_NAME>"
	}
	if cname, errCname := lookupCanonicalName(name); errCname == nil {
		if fq := strings.TrimSuffix(cname, "."); fq != "" {
			core.ZLog.Debug().Msgf("Connect hint names this host %s (host name %s)", fq, name)
			return fq
		}
	}
	core.ZLog.Debug().Msgf("Connect hint names this host %s (not resolvable to a fully qualified name)", name)
	return name
}

// watchShutdownSignals calls shutdown on SIGINT or SIGTERM. The returned stop
// unregisters the signal channel and ends the watching goroutine (waiting for
// it); call it once the server has stopped.
func watchShutdownSignals(shutdown func()) (stop func()) {
	sigChan := make(chan os.Signal, 1)
	signalNotify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	done := make(chan struct{})
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		select {
		case <-sigChan:
			shutdown()
		case <-done:
		}
	}()
	return func() {
		signalStop(sigChan)
		close(done)
		<-ended
	}
}
