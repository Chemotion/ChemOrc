package engine

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// completionTestHome points every place of shell files at a temp folder.
func completionTestHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("ZDOTDIR", "")
	t.Setenv("SUDO_USER", "")
	orig := shellProgram
	shellProgram = func(string, ...string) (string, error) { return "", errors.New("not installed") }
	t.Cleanup(func() { shellProgram = orig })
	return home
}

func readOrEmpty(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(raw)
}

// What was in a start-up file is there again, byte for byte, after
// completion was switched on (twice) and off.
func TestCompletionLeavesTheStartupFileAsItWas(t *testing.T) {
	for name, before := range map[string]string{
		"lines":          "# mine\nexport A=1\n",
		"windows lines":  "# mine\r\nexport A=1\r\n",
		"blank at end":   "export A=1\n\n\n",
		"a similar line": "# chemOrc completion\n",
	} {
		t.Run(name, func(t *testing.T) {
			home := completionTestHome(t)
			profile := filepath.Join(home, ".zshrc")
			if err := os.WriteFile(profile, []byte(before), 0600); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if _, err := EnableCompletion(core.ShellZsh, "script"); err != nil {
					t.Fatal(err)
				}
			}
			on := readOrEmpty(t, profile)
			if !strings.HasPrefix(on, before) || strings.Count(on, core.CompletionBlockBegin) != 1 {
				t.Fatalf("switched on twice, the file holds:\n%s", on)
			}
			if got := CompletionEnabled(); !slices.Equal(got, []string{core.ShellZsh}) {
				t.Errorf("CompletionEnabled = %v", got)
			}
			if _, err := DisableCompletion(core.ShellZsh); err != nil {
				t.Fatal(err)
			}
			if got := readOrEmpty(t, profile); got != before {
				t.Errorf("switched off, the file holds %q, want %q", got, before)
			}
			if info, err := os.Stat(profile); err == nil && runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
				t.Errorf("the file's permissions became %v", info.Mode().Perm())
			}
			if _, err := os.Stat(filepath.Join(home, ".config", core.CompletionFolder)); err == nil {
				t.Error("the folder of the script is still there")
			}
			if got := CompletionEnabled(); len(got) != 0 {
				t.Errorf("CompletionEnabled = %v after switching off", got)
			}
		})
	}
}

// Lines added after the block stay, and a last line without its end is kept
// apart from the block.
func TestCompletionKeepsWhatCameLater(t *testing.T) {
	home := completionTestHome(t)
	profile := filepath.Join(home, ".zshrc")
	_ = os.WriteFile(profile, []byte("export A=1"), 0644)
	if _, err := EnableCompletion(core.ShellZsh, "script"); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(profile, []byte(readOrEmpty(t, profile)+"export B=2\n"), 0644)
	if _, err := DisableCompletion(core.ShellZsh); err != nil {
		t.Fatal(err)
	}
	if got := readOrEmpty(t, profile); got != "export A=1\nexport B=2\n" {
		t.Errorf("the file holds %q", got)
	}
}

// Without a start-up file one is made, and goes again.
func TestCompletionRemovesTheStartupFileItMade(t *testing.T) {
	completionTestHome(t)
	files, err := EnableCompletion(core.ShellBash, "script")
	if err != nil || len(files) != 2 {
		t.Fatalf("files %v, error %v", files, err)
	}
	if _, err := DisableCompletion(core.ShellBash); err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if core.ExistingFile(f) {
			t.Errorf("%s is still there", f)
		}
	}
	if files, err := DisableCompletion(core.ShellBash); err != nil || len(files) != 0 {
		t.Errorf("switching off again: %v, %v", files, err)
	}
}

// A start-up file that is a link (a folder of dot files) stays one.
func TestCompletionWritesThroughALink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need a privilege there")
	}
	home := completionTestHome(t)
	real := filepath.Join(home, "dotfiles", "zshrc")
	_ = os.MkdirAll(filepath.Dir(real), 0755)
	_ = os.WriteFile(real, []byte("mine\n"), 0644)
	link := filepath.Join(home, ".zshrc")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if _, err := EnableCompletion(core.ShellZsh, "script"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link is gone: %v", err)
	}
	if !strings.Contains(readOrEmpty(t, real), core.CompletionBlockBegin) {
		t.Error("the file behind the link was not changed")
	}
}

// A file that can't be edited safely is left alone, with the reason.
func TestCompletionRefusesWhatItCannotEdit(t *testing.T) {
	for name, content := range map[string]string{
		"block without its end": "a\n" + core.CompletionBlockBegin + "\nb\n",
		"UTF-16":                "\xff\xfea\x00\n\x00",
	} {
		t.Run(name, func(t *testing.T) {
			home := completionTestHome(t)
			profile := filepath.Join(home, ".zshrc")
			_ = os.WriteFile(profile, []byte(content), 0644)
			if _, err := EnableCompletion(core.ShellZsh, "script"); err == nil || !strings.Contains(err.Error(), profile) {
				t.Errorf("error %v, want one that names the file", err)
			}
			if got := readOrEmpty(t, profile); got != content {
				t.Errorf("the file was changed to %q", got)
			}
		})
	}
	t.Run("sudo", func(t *testing.T) {
		home := completionTestHome(t)
		t.Setenv("SUDO_USER", "someone")
		if _, err := EnableCompletion(core.ShellZsh, "script"); err == nil {
			t.Error("accepted under sudo")
		}
		if core.ExistingFile(filepath.Join(home, ".zshrc")) {
			t.Error("wrote a start-up file")
		}
	})
}

// fish finds its script by itself: no start-up file is touched.
func TestCompletionForFishIsOneFile(t *testing.T) {
	home := completionTestHome(t)
	files, err := EnableCompletion(core.ShellFish, "script")
	want := filepath.Join(home, ".config", "fish", "conf.d", "chemOrc.fish")
	if err != nil || !slices.Equal(files, []string{want}) {
		t.Fatalf("files %v, error %v", files, err)
	}
	if _, err := DisableCompletion(core.ShellFish); err != nil || core.ExistingFile(want) {
		t.Errorf("the script is still there (%v)", err)
	}
	if _, err := os.Stat(filepath.Dir(want)); err != nil {
		t.Error("fish's own folder was removed")
	}
}

// Both PowerShells of a Windows machine get the block in their own profile.
func TestCompletionForPowerShell(t *testing.T) {
	home := completionTestHome(t)
	if _, err := EnableCompletion(core.ShellPowerShell, "script"); err == nil {
		t.Error("no error without a PowerShell")
	}
	profiles := map[string]string{"pwsh": filepath.Join(home, "new", "profile.ps1"), "powershell": filepath.Join(home, "old", "profile.ps1")}
	shellProgram = func(name string, args ...string) (string, error) {
		if args[len(args)-1] == "Get-ExecutionPolicy" {
			return "Restricted", nil
		}
		return profiles[name], nil
	}
	if PowerShellRunsProfiles() {
		t.Error("a restricted policy was not noticed")
	}
	if _, err := EnableCompletion(core.ShellPowerShell, "script"); err != nil {
		t.Fatal(err)
	}
	for _, p := range profiles {
		if !strings.Contains(readOrEmpty(t, p), "completion.ps1") {
			t.Errorf("%s does not load the script", p)
		}
	}
	if got := CompletionEnabled(); !slices.Equal(got, []string{core.ShellPowerShell}) {
		t.Errorf("CompletionEnabled = %v", got)
	}
	if _, err := DisableCompletion(core.ShellPowerShell); err != nil {
		t.Fatal(err)
	}
	for _, p := range profiles {
		if core.ExistingFile(p) {
			t.Errorf("%s is still there", p)
		}
	}
}

func TestCompletionShellIsTheLoginShell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("always PowerShell there")
	}
	for value, want := range map[string]string{"/usr/bin/zsh": "zsh", "/bin/bash": "bash", "/opt/fish": "fish", "/usr/bin/pwsh": "powershell", "/bin/tcsh": "", "": ""} {
		t.Setenv("SHELL", value)
		if got := CompletionShell(); got != want {
			t.Errorf("SHELL=%s: %q, want %q", value, got, want)
		}
	}
}

// A private start-up file stays private after chemOrc edits it, and the
// edit leaves no temporary file beside it.
func TestCompletionKeepsThePermissionsOfTheStartupFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no permission bits there")
	}
	home := completionTestHome(t)
	profile := filepath.Join(home, ".zshrc")
	if err := os.WriteFile(profile, []byte("export A=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := EnableCompletion(core.ShellZsh, "script"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(profile); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the start-up file after the edit: %v, %v", info, err)
	}
	if left, _ := filepath.Glob(filepath.Join(home, ".chemorc-*")); len(left) != 0 {
		t.Errorf("temporary files left: %v", left)
	}
}
