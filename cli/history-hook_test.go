package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/history"
)

// historyLog returns the subjects (newest first) and trailers of the
// history repository in the current folder, read with a plain git call on
// its explicit --git-dir/--work-tree.
func historyLog(t *testing.T) (subjects []string, bodies string) {
	t.Helper()
	gitDir := filepath.Join(core.HistoryDirName, core.HistoryGitDirName)
	if _, err := os.Stat(gitDir); err != nil {
		return nil, ""
	}
	run := func(format string) string {
		cmd := exec.Command("git", "--git-dir="+gitDir, "--work-tree=.", "log", "--format="+format)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
		out, err := cmd.Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	if s := run("%s"); s != "" {
		subjects = strings.Split(s, "\n")
	}
	return subjects, run("%b")
}

// historyCLISetup is testSetup with git present and a hostile global git
// configuration (signing with a failing program, a decoy GIT_DIR).
func historyCLISetup(t *testing.T) func() {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed; skipping a test of the history of chemOrc's files")
	}
	teardown := testSetup(t)
	hostile := t.TempDir()
	globalConfig := filepath.Join(hostile, "gitconfig")
	_ = os.WriteFile(globalConfig, []byte("[commit]\n\tgpgsign = true\n[gpg]\n\tprogram = /bin/false\n"), 0644)
	t.Setenv("GIT_CONFIG_GLOBAL", globalConfig)
	t.Setenv("GIT_DIR", filepath.Join(hostile, "decoy.git"))
	_ = os.MkdirAll(filepath.Join(core.InstancesWord, "testinst-12345"), 0755)
	_ = os.WriteFile(filepath.Join(core.InstancesWord, "testinst-12345", core.ComposeFilename), []byte("services: {}\n"), 0644)
	return teardown
}

func runCLI(t *testing.T, args ...string) error {
	t.Helper()
	var err error
	captureOutput(func() {
		rootCmd.SetArgs(args)
		err = Execute()
	})
	return err
}

// After `instance maintain remove`, an interactive run offers to prune the history
// (which still holds the removed instance's keys); a quiet one doesn't.
func TestHistoryPruneOfferedAfterInstanceRemove(t *testing.T) {
	for _, quiet := range []bool{false, true} {
		t.Run(map[bool]string{false: "interactive", true: "quiet"}[quiet], func(t *testing.T) {
			defer historyCLISetup(t)()
			for _, name := range []string{"otherinst", "thirdinst"} {
				core.Conf.Set(core.JoinKey(core.InstancesWord, name, "name"), name+"-56789")
				core.Conf.Set(core.JoinKey(core.InstancesWord, name, "port"), 4001)
				_ = os.MkdirAll(filepath.Join(core.InstancesWord, name+"-56789"), 0755)
				_ = os.WriteFile(filepath.Join(core.InstancesWord, name+"-56789", core.OrcComposeFilename), []byte("OTP_SECRET_KEY: k\n"), 0600)
			}
			_ = core.Conf.WriteConfig()
			if err := runCLI(t, "system", "history", "enable"); err != nil {
				t.Fatal(err)
			}
			asked := false
			prompter = stubPrompter{confirmFn: func() bool { asked = true; return true }}
			args := []string{"instance", "maintain", "remove", "--name", "otherinst", "--force"}
			if quiet {
				args = append([]string{"--quiet"}, args...)
				// enable's WriteConfig pinned quiet=false in this process's
				// Conf (one command per process outside tests).
				core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), true)
			}
			if err := runCLI(t, args...); err != nil {
				t.Fatal(err)
			}
			subjects, _ := historyLog(t)
			if quiet {
				if asked || len(subjects) != 2 || !strings.HasPrefix(subjects[0], "instance maintain remove") {
					t.Errorf("quiet: want no question and [remove, enabled], got asked=%t %q", asked, subjects)
				}
				return
			}
			if !asked || len(subjects) != 1 || subjects[0] != core.HistoryMsgPruned {
				t.Errorf("interactive: want the offer taken and one pruned entry, got asked=%t %q", asked, subjects)
			}
		})
	}
}

func TestHistoryHookCLI(t *testing.T) {
	defer historyCLISetup(t)()

	// Off by default: an action leaves no repository behind.
	if err := runCLI(t, "instance", "settings", "config", "set", "config/spectra.yml", "--key", "chemspectra.url", "--value", "http://one.local"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(core.HistoryDirName); !os.IsNotExist(err) {
		t.Fatalf("history is off, yet %s exists", core.HistoryDirName)
	}

	if err := runCLI(t, "system", "history", "enable"); err != nil {
		t.Fatal(err)
	}
	if subjects, _ := historyLog(t); len(subjects) != 1 || subjects[0] != core.HistoryMsgEnabled {
		t.Fatalf("after enable: %q", subjects)
	}

	// A hand edit, then an action: two commits, the hand edit first.
	_ = os.WriteFile(filepath.Join(core.InstancesWord, "testinst-12345", core.ComposeFilename), []byte("services: {hand: 1}\n"), 0644)
	if err := runCLI(t, "instance", "settings", "config", "set", "config/spectra.yml", "--key", "chemspectra.url", "--value", "http://two.local"); err != nil {
		t.Fatal(err)
	}
	subjects, bodies := historyLog(t)
	if len(subjects) != 3 || subjects[1] != core.HistoryMsgOutside || !strings.HasPrefix(subjects[0], "instance settings config set testinst: ") {
		t.Fatalf("want [action, outside, enabled], got %q", subjects)
	}
	if !strings.Contains(bodies, "Chemorc-Iface: cli") || !strings.Contains(bodies, "Chemorc-Run: "+core.RunID()) {
		t.Errorf("trailers missing: %s", bodies)
	}

	// A read-only command records nothing, not even a hand edit.
	_ = os.WriteFile(filepath.Join(core.InstancesWord, "testinst-12345", core.ComposeFilename), []byte("services: {hand: 2}\n"), 0644)
	if err := runCLI(t, "system", "instances"); err != nil {
		t.Fatal(err)
	}
	if subjects, _ := historyLog(t); len(subjects) != 3 {
		t.Errorf("a read-only command recorded something: %q", subjects)
	}

	// list prints the records and is read-only.
	out := captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "history", "list"})
		if err := Execute(); err != nil {
			t.Error(err)
		}
	})
	if !strings.Contains(out, core.HistoryMsgOutside) || !strings.Contains(out, "instance settings config set testinst") {
		t.Errorf("list output:\n%s", out)
	}
	if subjects, _ := historyLog(t); len(subjects) != 3 {
		t.Errorf("list recorded something: %q", subjects)
	}

	// A dry run records nothing.
	if err := runCLI(t, "--dry-run", "instance", "settings", "config", "set", "config/spectra.yml", "--key", "chemspectra.url", "--value", "http://three.local"); err != nil {
		t.Fatal(err)
	}
	if subjects, _ := historyLog(t); len(subjects) != 3 {
		t.Errorf("a dry run recorded something: %q", subjects)
	}
}

// `system history enable` without a usable git says what is needed, plainly.
func TestHistoryEnableWithoutGitSaysSo(t *testing.T) {
	defer testSetup(t)()
	defer history.StubLookup(func(string) (string, error) { return "", exec.ErrNotFound })()
	err := runCLI(t, "system", "history", "enable")
	if err == nil || err.Error() != core.HistoryGitMissingMsg {
		t.Errorf("want %q, got %v", core.HistoryGitMissingMsg, err)
	}
}
