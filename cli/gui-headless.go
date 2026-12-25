package cli

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/Chemotion/chemOrc/api"
	"github.com/Chemotion/chemOrc/core"
	"github.com/rs/zerolog"
	"github.com/spf13/cobra"
)

var headlessGuiCmd = &cobra.Command{
	Use:         "headless",
	Annotations: traits(selfLocking),
	Short:       "Start GUI server headlessly and print connection instructions to the terminal",
	Args:        cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		host := guiBindHost(cmd)
		port, _ := cmd.Flags().GetInt("port")
		if err := checkGUIPort(port); err != nil {
			return err
		}
		if err := applyServerToken(cmd); err != nil {
			return err
		}
		applyHandover()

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

		// 2. The user who runs this server, for the connect command
		sshUser := headlessSSHUser()

		// 3. The SSH port clients reach this host on
		sshPortVal := sshdPort("/etc/ssh/sshd_config", os.ReadFile, filepath.Glob)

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

		// Redefine zerolog's exit handler to panic rather than call os.Exit
		zerolog.FatalExitFunc = func() {
			panic("fatal logger call in engine package")
		}

		// what the clients need is shown once the server is listening
		announce := func() {
			core.ZBoth.Info().Msg("Headless GUI server started successfully!")
			core.ZBoth.Info().Msg("=== Headless Connection Instructions ===")
			core.ZBoth.Info().Msg("Run the following command on your local client machine to establish the tunnel:")
			core.InfoWithSecret("  "+connectCmd, token)
			core.ZBoth.Info().Msg("Use whatever name or SSH alias reaches this machine from the client in place of the host name above.")
			core.ZBoth.Info().Msg("========================================")
		}
		if err := api.StartHeadless(host, port, announce); err != nil {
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

// watchShutdownSignals calls shutdown on core.EndingSignals. The returned stop
// unregisters the signal channel and ends the watching goroutine (waiting for
// it); call it once the server has stopped.
func watchShutdownSignals(shutdown func()) (stop func()) {
	sigChan := make(chan os.Signal, 1)
	signalNotify(sigChan, core.EndingSignals()...)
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

// currentUserName is the name of the user running chemOrc, from the
// environment or else from the system; tests replace it.
var currentUserName = func() string {
	if name := os.Getenv("USER"); name != "" {
		return name
	}
	if u, err := user.Current(); err == nil {
		return u.Username
	}
	return ""
}

// headlessSSHUser is the user name for the connect command: the user running
// the server, or a placeholder to fill in when it can't be told. It is never
// guessed (root would be an account nobody should connect as).
func headlessSSHUser() string {
	if name := currentUserName(); name != "" {
		return name
	}
	core.ZLog.Debug().Msg("Could not tell the user running this server; the connect command shows a placeholder")
	return "<USER>"
}

// sshdPort is the port clients reach this host's SSH server on: the first
// Port of the configuration file, with the files its Include lines name
// read in place, and with no look at what follows a Match line (those
// settings apply to some connections only). 22 when none is set.
func sshdPort(path string, read func(string) ([]byte, error), glob func(string) ([]string, error)) int {
	if port, _ := sshdPortIn(path, read, glob, 0); port > 0 {
		return port
	}
	return 22
}

// sshdPortIn is sshdPort for one file: its port (0 when none), and whether a
// Match line ended what counts.
func sshdPortIn(path string, read func(string) ([]byte, error), glob func(string) ([]string, error), depth int) (port int, matched bool) {
	if depth > core.SSHDMaxIncludeDepth {
		return 0, false
	}
	content, err := read(path)
	if err != nil {
		return 0, false
	}
	for line := range strings.SplitSeq(string(content), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		switch strings.ToLower(fields[0]) {
		case "match":
			return 0, true
		case "port":
			if len(fields) >= 2 {
				if p, errParse := strconv.Atoi(fields[1]); errParse == nil && p > 0 && p <= core.MaxPort {
					return p, false
				}
			}
		case "include":
			for _, pattern := range fields[1:] {
				if !filepath.IsAbs(pattern) {
					pattern = filepath.Join(filepath.Dir(path), pattern)
				}
				files, _ := glob(pattern)
				slices.Sort(files)
				for _, file := range files {
					p, m := sshdPortIn(file, read, glob, depth+1)
					if p > 0 || m {
						return p, m
					}
				}
			}
		}
	}
	return 0, false
}
