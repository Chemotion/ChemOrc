package cli

import (
	"bytes"
	"strconv"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/webtool"
	"github.com/spf13/cobra"
)

// What the plugins that are web tools (engine/webtool) share: their command
// with status, start and stop, and the questions of their configure.

// webToolCmd is the command of one web tool, with its status, start and
// stop and with configure, whose settings are the tool's own.
func webToolCmd(t *webtool.Tool, short, setup string, configure *cobra.Command) *cobra.Command {
	root := &cobra.Command{
		Use:         t.Companion.Name,
		Annotations: traits(readOnly),
		Args:        cobra.NoArgs,
		Short:       short,
		RunE: func(cmd *cobra.Command, _ []string) error {
			question := "Select " + t.Title + " action:"
			if !t.Configured() {
				return runMenu(cmd, labeledSubItems(cmd, [2]string{"configure", setup}), question)
			}

			// Show the status directly instead of offering it as a menu choice — the
			// user only needs to pick one of it once they can already see it, and it
			// also lets the menu offer only the actions that make sense right now
			// (start when stopped; stop when running), mirroring how the
			// root menu already does this for on/off/restart.
			status, err := t.Status()
			if err != nil {
				return toError("failed to check %s status: %w", t.Title, err)
			}
			core.ZBoth.Info().Msgf("%s Service Status: %s", t.Title, status)

			start := [2]string{"start", "start - start " + t.Title + " service"}
			stop := [2]string{"stop", "stop - stop " + t.Title + " service"}
			change := [2]string{"configure", "configure - set up " + t.Title + " parameters"}
			switch status {
			case "Running":
				return runMenu(cmd, labeledSubItems(cmd, stop, change), question)
			case "Stopped":
				return runMenu(cmd, labeledSubItems(cmd, start, change), question)
			}
			// Status came back neither cleanly "Running" nor "Stopped" (e.g.
			// "Unknown" after a docker error) — offer everything rather than
			// guess wrong and hide the action the user actually needs.
			return runMenu(cmd, labeledSubItems(cmd, start, stop, change), question)
		},
	}
	root.AddCommand(&cobra.Command{
		Use:         "status",
		Annotations: traits(readOnly),
		Args:        cobra.NoArgs,
		Short:       "Check " + t.Title + " running status",
		RunE: func(_ *cobra.Command, _ []string) error {
			status, err := t.Status()
			if err != nil {
				return toError("failed to check %s status: %w", t.Title, err)
			}
			core.ZBoth.Info().Msgf("%s Service Status: %s", t.Title, status)
			announceWebTool(t)
			return nil
		},
	}, &cobra.Command{
		Use:   "start",
		Args:  cobra.NoArgs,
		Short: "Start " + t.Title + " service",
		RunE: func(_ *cobra.Command, _ []string) error {
			if err := t.Start(); err != nil {
				return toError("failed to start %s service: %w", t.Title, err)
			}
			core.ShowDone(t.Title+" service started successfully!", "start the "+t.Title+" service")
			openWebTool(t)
			return nil
		},
	}, &cobra.Command{
		Use:   "stop",
		Args:  cobra.NoArgs,
		Short: "Stop " + t.Title + " service",
		RunE: func(_ *cobra.Command, _ []string) error {
			if err := t.Stop(); err != nil {
				return toError("failed to stop %s service: %w", t.Title, err)
			}
			core.ShowDone(t.Title+" service stopped successfully!", "stop the "+t.Title+" service")
			return nil
		},
	}, configure)
	return root
}

// announceWebTool says where a configured tool answers.
func announceWebTool(t *webtool.Tool) {
	if !t.Configured() {
		return
	}
	if t.DashboardOnly {
		announceToolInDashboard(t.Title, t.BasePath+"/")
	} else if url, err := t.URL(); err == nil {
		announceToolAddresses(t.Title, url, t.BasePath+"/")
	}
}

// announceToolAddresses says where a web tool chemOrc runs answers: at
// direct, a loopback address of this machine, and at path on the address
// of chemOrc's dashboard, which serves it behind its sign-in (locally, on
// a headless server and through `gui connect` alike).
func announceToolAddresses(name, direct, path string) {
	core.ZBoth.Info().Msgf("%s on this machine: %s", name, direct)
	announceToolInDashboard(name, path)
}

func announceToolInDashboard(name, path string) {
	core.ZBoth.Info().Msgf("%s in the dashboard: %s on the dashboard's address (`%s gui`, or `%s gui connect <server>` from another machine)", name, path, core.CommandForCLI, core.CommandForCLI)
}

// openWebTool logs a clickable "open in browser" message and launches
// the default browser, mirroring how `gui`/`gui connect` open the dashboard.
// A tool that only the dashboard serves gets its address there.
func openWebTool(t *webtool.Tool) {
	if core.DryRun() {
		return // nothing runs, so there is nothing to open
	}
	if t.DashboardOnly {
		announceWebTool(t)
		return
	}
	url, err := t.URL()
	if err != nil {
		return
	}
	core.ZBoth.Info().Msgf("Click here to open in browser: %s", url)
	openBrowser(url)
}

// webToolFlags adds the flags every tool's configure has.
func webToolFlags(configure *cobra.Command, t *webtool.Tool) {
	configure.Flags().Int("port", t.DefaultPort, t.Title+" port (on this machine only)")
	configure.Flags().Bool("pull", false, "Pull the pinned "+t.Title+" image now")
}

// webToolPort is the port to configure: --port, else the one asked for.
// The current one is the suggestion, or the default.
func webToolPort(cmd *cobra.Command, t *webtool.Tool) (int, error) {
	port, _ := cmd.Flags().GetInt("port")
	if flagChanged(cmd, "port") {
		return port, t.CheckPort(port)
	}
	if current := t.Port(); current > 0 {
		port = current
	} else if free, err := t.FreePort(); err == nil {
		port = free
	}
	if quietMode() {
		return port, t.CheckPort(port)
	}
	answer, err := prompter.String("Enter "+t.Title+" port (default "+strconv.Itoa(port)+"):", toolPortValidate(t), strconv.Itoa(port))
	if err != nil {
		return 0, err
	}
	if p, errConv := strconv.Atoi(answer); errConv == nil && p > 0 {
		port = p
	}
	return port, nil
}

// toolPortValidate is the port question's check of a tool: a number
// webtool.CheckPort allows.
func toolPortValidate(t *webtool.Tool) func(string) error {
	return func(input string) error {
		if err := textValidate(input); err != nil {
			return err
		}
		port, err := strconv.Atoi(strings.TrimSpace(input))
		if err != nil {
			return toError("port must be a number between 1 and %d", core.MaxPort)
		}
		return t.CheckPort(port)
	}
}

// configureWebTool runs the part of a tool's configure that is the same for
// all: write (which stores the settings), the offer to pull its image, and
// the offer to restart a running one whose settings or image changed.
func configureWebTool(cmd *cobra.Command, t *webtool.Tool, write func() error) error {
	status, errStatus := t.Status()
	wasRunning := errStatus == nil && status == "Running"
	oldContent, saved := t.Files(), t.Save()

	if err := write(); err != nil {
		return toError("failed to configure %s: %w", t.Title, err)
	}
	core.ShowDone("Successfully configured "+t.Title+"! Use start to run it.", "")

	image := t.Companion.Images[0]
	pull, _ := cmd.Flags().GetBool("pull")
	if !flagChanged(cmd, "pull") && !quietMode() {
		var err error
		if pull, err = prompter.Confirm("Pull the "+t.Title+" image ("+image+") now?", false); err != nil {
			return err
		}
	}
	if pull {
		core.ZBoth.Info().Msgf("Pulling %s image %s...", t.Title, image)
		if err := t.Pull(); err != nil {
			return toError("failed to pull %s image %s: %w", t.Title, image, err)
		}
		core.ShowDone(t.Title+" image pulled successfully!", "")
	}

	// A freshly-pulled image is a real reason to offer a restart even if the
	// files are unchanged — the running container won't use
	// the new image until it's recreated.
	changed := !bytes.Equal(oldContent, t.Files()) || pull
	if !wasRunning || !changed || core.DryRun() {
		return nil
	}
	// resolveConfirm returns `true` (the default) without prompting in
	// quiet mode, so a scripted `--quiet configure` of a running tool restarts
	// it to apply the change, while an interactive user gets asked first.
	restart, err := resolveConfirm(t.Title+" is running and its configuration changed — restart it now to apply the changes?", true)
	if err != nil || !restart {
		return err
	}
	if err := t.RestartKeeping(saved); err != nil {
		return toError("failed to restart %s service: %w", t.Title, err)
	}
	core.ShowDone(t.Title+" service restarted successfully!", "restart the "+t.Title+" service")
	openWebTool(t)
	return nil
}
