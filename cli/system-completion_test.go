package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// completionFolder is a work folder with the real program and two instances,
// and a PATH whose docker only notes that it was called. It returns the
// folder and its environment.
func completionFolder(t *testing.T) (folder string, env []string) {
	t.Helper()
	if testing.Short() {
		t.Skip("builds the program")
	}
	root := t.TempDir()
	folder = filepath.Join(root, "work")
	home, bin := filepath.Join(root, "home"), filepath.Join(root, "bin")
	for _, dir := range []string{folder, home, bin} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command("go", "build", "-o", filepath.Join(folder, "chemOrc"), "../main.go").CombinedOutput(); err != nil {
		t.Fatalf("could not build: %v\n%s", err, out)
	}
	write := func(path, content string, mode os.FileMode) {
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(bin, "docker"), "#!/bin/sh\ntouch '"+filepath.Join(root, "docker-called")+"'\n", 0755)
	write(filepath.Join(folder, "chem_orc.yml"), `version: "3.0"
cli_state:
  selected: main
instances:
  main:
    name: main-1
  second:
    name: second-2
`, 0600)
	write(filepath.Join(folder, "instances/main-1/compose.yml"), "services:\n  eln: {}\n  converter: {}\n", 0644)
	write(filepath.Join(folder, "instances/second-2/compose.yml"), "services:\n  eln: {}\n  ketchersvc: {}\n", 0644)
	env = []string{"PATH=" + bin + ":/usr/bin:/bin", "HOME=" + home, "SHELL=/bin/bash", "TERM=dumb"}
	return folder, env
}

// folderList names every file below folder with its size and time.
func folderList(t *testing.T, folder string) (list []string) {
	t.Helper()
	err := filepath.Walk(folder, func(path string, info os.FileInfo, err error) error {
		if err == nil {
			list = append(list, path+" "+info.ModTime().String())
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// Tab reaches the program on every key press: it answers from the files that
// are there, and leaves no file, calls no Docker and prints nothing else.
func TestTabAnswersAndLeavesNoTrace(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for docker is a shell script")
	}
	folder, env := completionFolder(t)
	const noFiles, withFiles = ":4", ":0"
	cases := []struct{ line, want string }{
		{"swi", "switch " + noFiles},
		{"switch |", "main second " + noFiles},
		{"on |", noFiles},
		{"-i |", "main second " + noFiles},
		{"instance backup list --name |", "main second " + noFiles},
		{"instance backup list --name=|", "main second " + noFiles},
		{"instance backup list --type |", "snapshot archive " + noFiles},
		{"instance new fresh --name |", noFiles},
		{"instance new fresh --use |", "embedded " + withFiles},
		{"instance settings services disable |", "converter eln " + noFiles},
		{"instance settings services disable --name second |", "eln ketchersvc " + noFiles},
		{"-i second instance settings services disable |", "eln ketchersvc " + noFiles},
		{"instance maintain files out |", noFiles},
		{"instance maintain files out /a |", withFiles},
		{"instance settings backups archives set --storage-logins-file |", withFiles},
		{"system plugins proxy configure --ssl-type |", "none self-signed letsencrypt custom " + noFiles},
		{"system completion enable |", "bash zsh fish powershell " + noFiles},
		{"-d --dry-run --airgap system maintain parcel load |", withFiles},
	}
	run := func(t *testing.T, line string) string {
		t.Helper()
		words := strings.Fields(line)
		for i, w := range words {
			words[i] = strings.TrimSuffix(w, "|")
		}
		cmd := exec.Command("./chemOrc", append([]string{"__completeNoDesc"}, words...)...)
		cmd.Dir, cmd.Env = folder, env
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		return strings.Join(strings.Fields(string(out)), " ")
	}
	before := folderList(t, filepath.Dir(folder))
	for _, c := range cases {
		if got := run(t, c.line); got != c.want {
			t.Errorf("%q gives %q, want %q", c.line, got, c.want)
		}
	}
	for _, shell := range core.CompletionShells {
		cmd := exec.Command("./chemOrc", "completion", shell)
		cmd.Dir, cmd.Env = folder, env
		if out, err := cmd.Output(); err != nil || !strings.Contains(string(out), "__complete") {
			t.Errorf("completion %s: %v", shell, err)
		}
	}
	if after := folderList(t, filepath.Dir(folder)); !slices.Equal(before, after) {
		t.Errorf("files changed:\nbefore %v\nafter  %v", before, after)
	}

	// a folder that chemOrc refuses to start in still completes commands
	if err := os.WriteFile(filepath.Join(folder, "chem_orc.yml"), []byte("version: [broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := run(t, "swi"); got != "switch "+noFiles {
		t.Errorf("with a broken chem_orc.yml: %q", got)
	}
	if got := run(t, "switch |"); got != noFiles {
		t.Errorf("instances of a broken chem_orc.yml: %q", got)
	}
}

// The whole way in real shells: switched on, a new shell completes
// ./chemOrc and the plain name; switched off, its files are gone and the
// user's own start-up file is as it was.
func TestCompletionInRealShells(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a Unix shell")
	}
	folder, env := completionFolder(t)
	home := strings.TrimPrefix(env[1], "HOME=")
	bashRC := ".bashrc"
	if runtime.GOOS == "darwin" {
		bashRC = ".bash_profile"
	}
	// what bash does for Tab, with its own words and the function that is
	// registered for the command
	const bashTab = `
tab() {
  COMP_LINE="$1"; COMP_POINT=${#COMP_LINE}; COMP_TYPE=9; COMP_KEY=9
  read -r -a COMP_WORDS <<<"${COMP_LINE//=/ = }"
  case "$COMP_LINE" in *[[:space:]=]) COMP_WORDS+=("") ;; esac
  COMP_CWORD=$((${#COMP_WORDS[@]} - 1)); COMPREPLY=()
  "$(complete -p chemOrc | sed 's/.*-F \([^ ]*\) .*/\1/')"
  echo "[$1]" ${COMPREPLY[@]%% *}
}
tab "./chemOrc swi"
tab "./chemOrc switch "
tab "./chemOrc instance backup list --name="
tab "$PWD/chemOrc switch s"
`
	// zsh draws its answers: press the keys in a terminal of its own
	const zshTab = `
zmodload zsh/zpty
zpty z "TERM=dumb zsh -i"
zpty -w z "PROMPT='> '"
zpty -w -n z $'./chemOrc switch s\t\C-a\C-k'
zpty -w z "print -r -- END"
zpty -w -n z $'./chemOrc instance settings services disable conv\t\C-a\C-k'
zpty -w z "print -r -- DONE"
out=""
while zpty -r z line "*"$'\n'; do out+="$line"; [[ "$line" == *$'\r'DONE* || "$line" == DONE* ]] && break; done
print -r -- "$out"
`
	for _, c := range []struct {
		shell, rc string
		run       []string
		want      []string
	}{
		{core.ShellBash, bashRC, []string{"bash", "--norc", "--noprofile", "-c", `. "$HOME/` + bashRC + `"` + "\n" + bashTab},
			[]string{"[./chemOrc swi] switch", "[./chemOrc switch ] main second", "--name=] main second", "switch s] second"}},
		{core.ShellBash, bashRC, []string{"bash", "--norc", "--noprofile", "-c", `if [ -r /usr/share/bash-completion/bash_completion ]; then . /usr/share/bash-completion/bash_completion; fi` + "\n" + `. "$HOME/` + bashRC + `"` + "\n" + bashTab},
			[]string{"[./chemOrc swi] switch", "[./chemOrc switch ] main second", "--name=] main second", "switch s] second"}},
		{core.ShellZsh, ".zshrc", []string{"zsh", "-f", "-c", zshTab}, []string{"switch second", "disable converter"}},
	} {
		t.Run(c.shell, func(t *testing.T) {
			if _, err := exec.LookPath(c.shell); err != nil {
				t.Skipf("%s is not installed", c.shell)
			}
			const own = "# my own line\nMINE=1\n"
			rc := filepath.Join(home, c.rc)
			if err := os.WriteFile(rc, []byte(own), 0644); err != nil {
				t.Fatal(err)
			}
			run := func(args ...string) string {
				cmd := exec.Command(args[0], args[1:]...)
				cmd.Dir, cmd.Env = folder, env
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("%s: %v\n%s", args[0], err, out)
				}
				return string(out)
			}
			if out := run("./chemOrc", "system", "completion", "enable", c.shell); !strings.Contains(out, rc) {
				t.Errorf("the start-up file is not named: %s", out)
			}
			out := run(c.run...)
			for _, want := range c.want {
				if !strings.Contains(out, want) {
					t.Errorf("%q is missing in:\n%s", want, out)
				}
			}
			run("./chemOrc", "system", "completion", "disable")
			if got, _ := os.ReadFile(rc); string(got) != own {
				t.Errorf("the start-up file holds %q", got)
			}
			if _, err := os.Stat(filepath.Join(home, ".config", core.CompletionFolder)); err == nil {
				t.Error("the script's folder is still there")
			}
		})
	}
	if core.ExistingFile(filepath.Join(filepath.Dir(folder), "docker-called")) {
		t.Error("docker was called")
	}
}

// Every flag whose help speaks of a file or folder to give lets the shell
// complete files, and every command named in the suggestions exists.
func TestCompletionKnowsEveryFileFlag(t *testing.T) {
	isFile := regexp.MustCompile(`(?i)\b(file|folder|path)\b`)
	notAFile := map[string]string{
		"remote-dir":       "a folder of the other machine",
		"remote-cli":       "a program of the other machine",
		"archive-location": "a bucket or server",
		"location":         "a bucket or server",
		"key":              "a key inside a file",
		"key-id":           "an id",
		"value":            "a value inside a file",
		"section":          "a part of a file",
		"format":           "a fixed choice",
		"platform":         "a fixed choice",
	}
	paths := map[string]bool{}
	walkTree(rootCmd, func(path string, c *cobra.Command) {
		paths[path] = true
		c.LocalFlags().VisitAll(func(f *pflag.Flag) {
			if f.Value.Type() == "bool" || notAFile[f.Name] != "" || !isFile.MatchString(f.Usage) {
				return
			}
			if _, directive := flagSuggestion(path, f.Name)(c); directive != cobra.ShellCompDirectiveDefault {
				t.Errorf("`%s --%s` takes a file (%s), but Tab does not complete files: add it to fileFlags, or here with the reason", path, f.Name, f.Usage)
			}
		})
	})
	for path := range argSuggestions {
		if !paths[path] {
			t.Errorf("argSuggestions names %q, which is no command", path)
		}
	}
	for _, path := range newInstanceCommands {
		if !paths[path] {
			t.Errorf("newInstanceCommands names %q, which is no command", path)
		}
	}
}

// Uninstalling offers to take completion away, only where it is on.
func TestUninstallOffersCompletionOff(t *testing.T) {
	defer testSetup(t)()
	asked := 0
	prompter = stubPrompter{confirmFn: func() bool { asked++; return true }}
	if err := offerCompletionOff(); err != nil || asked != 0 {
		t.Errorf("asked %d times although it is off (%v)", asked, err)
	}
	if _, err := engine.EnableCompletion(core.ShellZsh, "script"); err != nil {
		t.Fatal(err)
	}
	if err := offerCompletionOff(); err != nil || asked != 1 {
		t.Errorf("asked %d times (%v)", asked, err)
	}
	if on := engine.CompletionEnabled(); len(on) != 0 {
		t.Errorf("still on for %v", on)
	}
}

// A shell without completion is refused with the ones there are; without a
// name in quiet mode, and a login shell chemOrc does not know, it asks for one.
func TestCompletionNamesTheShells(t *testing.T) {
	defer testSetup(t)()
	t.Setenv("SHELL", "/bin/tcsh")
	for _, args := range [][]string{{"system", "completion", "enable", "tcsh"}, {"system", "completion", "disable", "tcsh"}, {"system", "completion", "enable", "-q"}} {
		rootCmd.SetArgs(args)
		err := Execute()
		if err == nil || !strings.Contains(err.Error(), "bash, zsh, fish, powershell") {
			t.Errorf("%v: %v", args, err)
		}
		resetCommandFlagsRecursively(rootCmd)
	}
}
