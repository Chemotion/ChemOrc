package cli

import (
	"fmt"
	"time"

	"github.com/Chemotion/chemOrc/api"
	"github.com/Chemotion/chemOrc/core"
	"github.com/rs/zerolog"
	"github.com/spf13/cobra"
)

var (
	// Client configurations
	clientServerHost     string
	clientSSHPort        string // will parse or default
	clientLocalPort      int
	clientSSHUser        string
	clientSSHToken       string
	connectRemoteGuiPort int
)

var guiRootCmd = &cobra.Command{
	Use:               "gui",
	Short:             "Manage GUI server and client tunnels for " + core.NameProject,
	Args:              cobra.NoArgs, // a mistyped subcommand (`gui conect`) must not start the server
	PersistentPreRunE: warnIfSelectedInstanceIgnored("gui"),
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

		// Redefine zerolog's exit handler to panic rather than call os.Exit
		// so that the API server's panic recovery middleware can handle it
		// without terminating the server.
		zerolog.FatalExitFunc = func() {
			panic("fatal logger call in engine package")
		}

		// Generate the token before the server (and the browser goroutine)
		// start: reading api.APIToken from the goroutine while Start() wrote it
		// was a data race.
		token, errToken := api.GenerateToken()
		if errToken != nil {
			return errToken
		}

		// Ctrl-C stops the server, and a running restore or upgrade ends in
		// order before the process does
		defer watchShutdownSignals(api.Shutdown)()

		// Run GUI locally: start server and immediately open default browser
		go func() {
			time.Sleep(500 * time.Millisecond) // Allow server a split second to bind
			core.InfoWithSecret(fmt.Sprintf("Opening local browser to %s...", guiConnectURL(port, token)), token)
			code, errCode := api.NewLoginCode()
			if errCode != nil {
				core.ZBoth.Warn().Err(errCode).Msg("Not opening a browser; open the address yourself.")
				return
			}
			openBrowser(guiConnectURL(port, code))
		}()

		if err := api.Start(host, port); err != nil {
			return toError("GUI server failed to start: %w", err)
		}
		return nil
	},
}

func init() {
	rootCmd.AddCommand(guiRootCmd)
	guiRootCmd.AddCommand(headlessGuiCmd)
	guiRootCmd.AddCommand(connectGuiCmd)

	// Register serve flags (inherited as persistent on parent command)
	guiRootCmd.PersistentFlags().StringP("host", "H", "127.0.0.1", "Host interface to bind the GUI server to")
	guiRootCmd.PersistentFlags().IntP("port", "p", core.DashboardPort, "Port to run the GUI server on")
	guiRootCmd.PersistentFlags().String("server-token", "", "explicit session token (min. 16 characters); required to bind to a non-loopback host. Other users of this machine can read it in the process list: better set the environment variable "+core.ServerTokenEnv)

	// Register client / connect flags
	connectGuiCmd.Flags().StringVar(&clientSSHPort, "ssh-port", "22", "Remote SSH port (default 22)")
	connectGuiCmd.Flags().IntVar(&clientLocalPort, "local-port", 0, "Local port to run the client GUI proxy on (defaults to the remote GUI port)")
	connectGuiCmd.Flags().StringVar(&clientSSHUser, "ssh-user", "", "Remote SSH username (optional)")
	connectGuiCmd.Flags().StringVar(&clientSSHToken, "token", "", "One-time connection token (optional, resolved via remote chem_orc.yml if empty)")
	connectGuiCmd.Flags().IntVar(&connectRemoteGuiPort, "remote-gui-port", 0, "Loopback port the GUI server is listening on on remote server (optional, resolved via remote chem_orc.yml if empty)")
}
