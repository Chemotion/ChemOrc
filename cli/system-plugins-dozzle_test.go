package cli

import (
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/dozzle"
)

func TestDozzleCLI(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	prompter = stubPrompter{
		selectFn: func(opts []string) string {
			// Before Dozzle is configured, only the setup option (plus "back") is
			// offered — pick whichever configure/setup option is actually present.
			for _, o := range opts {
				if o == "setup Dozzle - a docker logs monitoring tool" || o == "configure - set up Dozzle parameters" {
					return o
				}
			}
			return opts[0]
		},
		stringFn:  func() string { return "8080" },
		confirmFn: func() bool { return true },
	}

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "plugins", "dozzle"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "Successfully configured Dozzle!") {
		t.Errorf("dozzle configure command failed. Output was:\n%s", output)
	}

	// Re-running now that Dozzle is configured should print the status directly
	// (not offer it as a menu choice) and offer only the actions that make
	// sense for that status — in the test environment `docker compose ps`
	// reports nothing running, so its status reads "Stopped": only
	// "start" and "configure" should be offered, not "stop"/"restart"/"status".
	// Capture the first call's options, then answer with the exit sentinel so
	// runMenu returns errUserExit immediately instead of cascading into any
	// further prompt (returning something runMenu can't match to a menu item
	// would fall through to dispatching with nil args, which re-enters the
	// top-level interactive menu and loops forever).
	var offeredOpts []string
	prompter = stubPrompter{
		selectFn: func(opts []string) string {
			if offeredOpts == nil {
				offeredOpts = opts
			}
			return core.ColoredExit
		},
	}
	output = captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "plugins", "dozzle"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "Dozzle Service Status: Stopped") {
		t.Errorf("expected the status to be printed directly, output was:\n%s", output)
	}
	if !slices.Contains(offeredOpts, "start - start Dozzle service") ||
		!slices.Contains(offeredOpts, "configure - set up Dozzle parameters") {
		t.Errorf("expected start+configure to be offered while stopped, got: %v", offeredOpts)
	}
	if slices.Contains(offeredOpts, "status - check Dozzle running status") {
		t.Errorf("status should no longer be a menu choice (it's printed directly), got: %v", offeredOpts)
	}
	if slices.Contains(offeredOpts, "stop - stop Dozzle service") || slices.Contains(offeredOpts, "restart - restart Dozzle service") {
		t.Errorf("stop/restart should not be offered while stopped, got: %v", offeredOpts)
	}
}

// TestDozzleConfigureOffersRestartOnlyWhenRunningAndChanged covers the
// restart-after-configure behavior: only offer it when Dozzle is currently
// running AND the configure actually changed something — not on a fresh
// configure (nothing was running yet), and not when re-running configure
// with the exact same values (nothing changed).
func TestDozzleConfigureOffersRestartOnlyWhenRunningAndChanged(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	origExecCommand := core.ExecCommand
	defer func() { core.ExecCommand = origExecCommand }()
	dozzleRunning := false
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		argsStr := strings.Join(args, " ")
		if strings.Contains(argsStr, "compose") && strings.Contains(argsStr, "ps") {
			if dozzleRunning {
				return []byte("Up 5 minutes"), nil
			}
			return []byte(""), nil
		}
		return origExecCommand(stdin, name, args...)
	}

	restartConfirmAsked := false
	prompter = stubPrompter{
		confirmFn: func() bool {
			restartConfirmAsked = true
			return true
		},
	}

	// 1. First-time configure: Dozzle was never running, so no restart offer
	// should happen even though the configuration is brand new.
	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "plugins", "dozzle", "configure", "--port=8080", "--scope-all", "--pull=false"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("initial configure failed: %v", err)
		}
	})
	if restartConfirmAsked {
		t.Error("should not have offered a restart: Dozzle was not running yet")
	}
	if strings.Contains(output, "restarted successfully") {
		t.Errorf("should not have restarted, output was:\n%s", output)
	}

	// 2. Now simulate Dozzle running, then re-configure with the SAME values:
	// nothing actually changed, so still no restart offer.
	dozzleRunning = true
	restartConfirmAsked = false
	output = captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "plugins", "dozzle", "configure", "--port=8080", "--scope-all", "--pull=false"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("unchanged re-configure failed: %v", err)
		}
	})
	if restartConfirmAsked {
		t.Error("should not have offered a restart: configuration did not change")
	}
	if strings.Contains(output, "restarted successfully") {
		t.Errorf("should not have restarted (unchanged config), output was:\n%s", output)
	}

	// 3. Still running, but this time actually change the port: a restart
	// should be offered, and (confirmFn answering yes) actually performed.
	restartConfirmAsked = false
	output = captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "plugins", "dozzle", "configure", "--port=9090", "--scope-all", "--pull=false"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("changed re-configure failed: %v", err)
		}
	})
	if !restartConfirmAsked {
		t.Error("should have offered a restart: Dozzle is running and its config changed")
	}
	if !strings.Contains(output, "restarted successfully") {
		t.Errorf("expected a restart to have happened, output was:\n%s", output)
	}
}

// TestDozzleConfigurePullOffersRestartEvenIfComposeUnchanged covers the case
// added alongside the --pull flag: pulling a fresh image is a real reason to
// offer a restart even when the compose file's bytes are byte-identical to
// before (same port/scope) — the running container won't use the new image
// until it's recreated.
func TestDozzleConfigurePullOffersRestartEvenIfComposeUnchanged(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	origExecCommand := core.ExecCommand
	defer func() { core.ExecCommand = origExecCommand }()
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		argsStr := strings.Join(args, " ")
		if strings.Contains(argsStr, "compose") && strings.Contains(argsStr, "ps") {
			return []byte("Up 5 minutes"), nil
		}
		return origExecCommand(stdin, name, args...)
	}

	prompter = stubPrompter{confirmFn: func() bool { return true }}

	// Dozzle's status is faked above to always report "Running" — seed the
	// compose file first via a quiet configure (--pull=false so it doesn't
	// touch the restart-offer path at all), then re-configure with identical
	// port/scope values and --pull=true.
	rootCmd.SetArgs([]string{"--quiet", "system", "plugins", "dozzle", "configure", "--port=8090", "--scope-all", "--pull=false"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("seed configure failed: %v", err)
	}

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "plugins", "dozzle", "configure", "--port=8090", "--scope-all", "--pull=true"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("configure with --pull failed: %v", err)
		}
	})
	if !strings.Contains(output, "Dozzle image pulled successfully!") {
		t.Errorf("expected the image to have been pulled, output was:\n%s", output)
	}
	if !strings.Contains(output, "restarted successfully") {
		t.Errorf("expected a restart to be offered/performed after pulling despite unchanged compose content, output was:\n%s", output)
	}
}

// TestDozzleAndProxyDirectQuietInvocation covers `system plugins dozzle`/`system plugins proxy`
// in quiet mode: `./chemOrc --quiet system plugins dozzle configure --port=...
// --scope-all` must work although the menu entry itself can't be answered. As
// each menu action is a real Cobra subcommand, this must succeed with no prompts touched.
func TestDozzleAndProxyDirectQuietInvocation(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	prompter = stubPrompter{
		selectFn:  func([]string) string { t.Fatal("no prompt should fire in quiet mode"); return "" },
		stringFn:  func() string { t.Fatal("no prompt should fire in quiet mode"); return "" },
		confirmFn: func() bool { t.Fatal("no prompt should fire in quiet mode"); return false },
	}

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "system", "plugins", "dozzle", "configure", "--port=9999", "--scope-all"})
		if err := rootCmd.Execute(); err != nil {
			t.Errorf("dozzle configure --quiet failed: %v", err)
		}
	})
	if !strings.Contains(output, "Successfully configured Dozzle!") {
		t.Errorf("dozzle configure --quiet failed. Output was:\n%s", output)
	}

	status, err := dozzle.Tool.Status()
	if err != nil || status == "Not Configured" {
		t.Errorf("expected dozzle to be configured after --quiet configure, got status=%q err=%v", status, err)
	}

	output = captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "system", "plugins", "proxy", "configure", "--type=nginx"})
		if err := rootCmd.Execute(); err != nil {
			t.Errorf("proxy configure --quiet failed: %v", err)
		}
	})
	if !strings.Contains(output, "Successfully configured nginx reverse proxy!") {
		t.Errorf("proxy configure --quiet failed. Output was:\n%s", output)
	}
}
