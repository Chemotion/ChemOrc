package cli

import (
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/chigopher/pathlib"
)

// TestAirgapFlagPersistsAcrossInvocations proves --airgap works exactly as
// asked: passing it once (even on the very first ever invocation, before
// chem_orc.yml exists) marks the installation air-gapped for every later
// invocation, with or without the flag — unlike --quiet/--debug, which only
// apply to the invocation that passed them.
func TestAirgapFlagPersistsAcrossInvocations(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	if core.Airgapped() {
		t.Fatalf("setup: expected a fresh configuration to not be air-gapped")
	}

	_ = captureOutput(func() {
		rootCmd.SetArgs([]string{"--airgap", "--quiet", "system", "instances"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("`--airgap instance list` returned error: %v", err)
		}
	})
	if !core.Airgapped() {
		t.Fatalf("expected the installation to be air-gapped immediately after passing --airgap")
	}

	// Simulate a genuinely separate later invocation: reset every flag back
	// to its registered default (as testSetup's teardown does between tests,
	// and as a fresh process would start with) and re-point Conf at a brand
	// new Viper instance that only knows what's on disk — nothing carried
	// over in memory from the first Execute() call above.
	resetCommandFlagsRecursively(rootCmd)
	configPath := core.Conf.ConfigFileUsed()
	core.Conf = core.NewSafeViper()
	core.Conf.SetConfigFile(configPath)

	_ = captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "system", "instances"}) // no --airgap this time
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("`instance list` (no --airgap) returned error: %v", err)
		}
	})
	if !core.Airgapped() {
		t.Errorf("expected air-gapped state to persist to a later invocation that never passes --airgap")
	}
}

// TestAirgapFlagFalseDoesNotEnableAirgap guards against an inversion that was
// live in the first cut of this feature: pflag marks a flag Changed for
// `--airgap=false` exactly as much as for a bare `--airgap`, so persisting a
// hardcoded true meant `--airgap=false` switched air-gap mode ON.
func TestAirgapFlagFalseDoesNotEnableAirgap(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	_ = captureOutput(func() {
		rootCmd.SetArgs([]string{"--airgap=false", "--quiet", "system", "instances"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("`--airgap=false instance list` returned error: %v", err)
		}
	})
	if core.Airgapped() {
		t.Errorf("--airgap=false must not switch air-gap mode on")
	}
	onDisk, err := core.ReadYAML(core.Conf.ConfigFileUsed())
	if err != nil {
		t.Fatalf("failed to read the configuration file: %v", err)
	}
	if onDisk.GetBool(core.JoinKey(core.StateWord, "airgap")) {
		t.Errorf("--airgap=false must not persist an air-gapped mark to disk")
	}
}

// TestAirgapFlagFalseClearsAirgap proves --airgap=false is the escape hatch
// for an installation marked air-gapped by mistake — without it, the only way
// back would be hand-editing chem_orc.yml.
func TestAirgapFlagFalseClearsAirgap(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	_ = captureOutput(func() {
		rootCmd.SetArgs([]string{"--airgap", "--quiet", "system", "instances"})
		_ = rootCmd.Execute()
	})
	if !core.Airgapped() {
		t.Fatalf("setup: expected --airgap to mark the installation air-gapped")
	}

	resetCommandFlagsRecursively(rootCmd)
	_ = captureOutput(func() {
		rootCmd.SetArgs([]string{"--airgap=false", "--quiet", "system", "instances"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("`--airgap=false instance list` returned error: %v", err)
		}
	})
	if core.Airgapped() {
		t.Errorf("expected --airgap=false to clear the air-gap mark again")
	}
	// Assert against the file, not just the in-memory Conf: Conf still held
	// airgap=true from the first Execute() above, so an in-memory-only check
	// would keep passing even if the write silently failed.
	onDisk, err := core.ReadYAML(core.Conf.ConfigFileUsed())
	if err != nil {
		t.Fatalf("failed to read the configuration file: %v", err)
	}
	if onDisk.GetBool(core.JoinKey(core.StateWord, "airgap")) {
		t.Errorf("expected --airgap=false to clear cli_state.airgap on disk too")
	}
}

// TestAirgappedAdvancedUpdateRefusesCleanly proves `system maintain update` refuses
// with a normal returned error on an air-gapped installation, rather than
// falling through to engine.SelfUpdate's download and dying there on a logFatal.
// Quiet mode is the dangerous case and the one tested: GetLatestVersion reports
// the current version when air-gapped, which turns the confirmation into
// "already up to date. Overwrite existing executable?" — whose default is yes,
// so quiet mode proceeds without ever asking a human.
func TestAirgappedAdvancedUpdateRefusesCleanly(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	origDownloadFile := core.DownloadFile
	defer func() { core.DownloadFile = origDownloadFile }()
	core.DownloadFile = func(fileURL, downloadLocation string) (pathlib.Path, error) {
		t.Errorf("air-gapped `system maintain update` must not attempt a download, but it requested %s", fileURL)
		return pathlib.Path{}, nil
	}

	_ = captureOutput(func() {
		rootCmd.SetArgs([]string{"--airgap", "--quiet", "system", "maintain", "update"})
		err := rootCmd.Execute()
		if err == nil {
			t.Errorf("expected `system maintain update` to refuse on an air-gapped installation")
		}
	})
}

// TestAirgappedAdvancedUpdateDisableAutocheckStillWorks proves the refusal
// above is placed after the --disable-autocheck branch: that branch only
// writes local configuration and must keep working offline.
func TestAirgappedAdvancedUpdateDisableAutocheckStillWorks(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	_ = captureOutput(func() {
		rootCmd.SetArgs([]string{"--airgap", "--quiet", "system", "maintain", "update", "--disable-autocheck"})
		if err := rootCmd.Execute(); err != nil {
			t.Errorf("`system maintain update --disable-autocheck` must keep working when air-gapped, got: %v", err)
		}
	})
}

// TestAirgapFlagAbsentLeavesInstallationOnline proves that never passing
// --airgap leaves an installation online (the default), across invocations.
func TestAirgapFlagAbsentLeavesInstallationOnline(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	_ = captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "system", "instances"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("`instance list` returned error: %v", err)
		}
	})
	if core.Airgapped() {
		t.Errorf("expected the installation to remain online when --airgap is never passed")
	}
}

// The first --airgap on a networked installation warns and, interactively,
// asks; declining must leave the installation networked.
func TestAirgapFirstTimeDeclinedStaysNetworked(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	prompter = stubPrompter{confirmFn: func() bool { return false }}

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"--airgap", "system", "instances"})
		_ = rootCmd.Execute()
	})
	if core.Airgapped() {
		t.Error("declining the confirmation still marked the installation air-gapped")
	}
	if !strings.Contains(output, core.AirgapGuideURL) {
		t.Errorf("the warning didn't point to the air-gap guide:\n%s", output)
	}
}

// In quiet mode there's nobody to ask: it warns (to the log) and proceeds.
func TestAirgapFirstTimeQuietProceeds(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	prompter = stubPrompter{confirmFn: func() bool {
		t.Error("quiet mode must not prompt")
		return false
	}}

	_ = captureOutput(func() {
		rootCmd.SetArgs([]string{"--airgap", "--quiet", "system", "instances"})
		_ = rootCmd.Execute()
	})
	if !core.Airgapped() {
		t.Error("quiet --airgap didn't mark the installation air-gapped")
	}
}

// The deprecated --force names the replacing command as the user types it
// (the name the executable was called by), not a fixed "./" form.
func TestUpdateForceNamesTheCommandAsCalled(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	defer resetCommandFlagsRecursively(rootCmd)
	core.CommandForCLI = "/opt/tools/chemOrc"
	out := captureOutput(func() {
		rootCmd.SetArgs([]string{"--airgap", "system", "maintain", "update", "--force"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(out, "/opt/tools/chemOrc system maintain update --quiet") || strings.Contains(out, "./") {
		t.Errorf("the deprecation notice: %s", out)
	}
}
