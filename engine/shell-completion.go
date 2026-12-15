package engine

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"gopkg.in/yaml.v3"
)

// Completion with Tab lives in the user's own shell, not in an installation:
// one script in the user's configuration folder and, for the shells that
// don't look there by themselves, one marked block in the shell's start-up
// file that loads it. The script holds nothing of an installation (it asks
// the chemOrc that is being typed), so every installation of the user shares it.

// completionHome is where one shell keeps its completion.
type completionHome struct {
	script  string // the generated script
	profile string // the start-up file that loads it, "" when the shell finds the script itself
}

// shellProgram runs a PowerShell to ask for its settings; tests replace it.
var shellProgram = func(name string, args ...string) (string, error) {
	path, err := exec.LookPath(name)
	if err != nil {
		return "", err
	}
	out, err := exec.Command(path, args...).Output()
	return strings.TrimSpace(string(out)), err
}

// CompletionShell is the shell to set completion up for when none is named:
// PowerShell on Windows, elsewhere the user's login shell ("" when that is none
// of core.CompletionShells).
func CompletionShell() string {
	if runtime.GOOS == "windows" {
		return core.ShellPowerShell
	}
	name := filepath.Base(os.Getenv("SHELL"))
	if name == "pwsh" {
		return core.ShellPowerShell
	}
	if slices.Contains(core.CompletionShells, name) {
		return name
	}
	return ""
}

// configHome is the folder of the user's program settings.
func configHome() (string, error) {
	if dir := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(dir) {
		return dir, nil
	}
	if runtime.GOOS == "windows" {
		return os.UserConfigDir()
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config"), nil
}

// completionHomes are the places of shell's completion: one, or none or
// two for PowerShell (Windows has an old and a new one side by side).
func completionHomes(shell string) ([]completionHome, error) {
	if !slices.Contains(core.CompletionShells, shell) {
		return nil, core.ToError("no completion for %q; use one of: %s", shell, strings.Join(core.CompletionShells, ", "))
	}
	config, err := configHome()
	if err != nil {
		return nil, core.ToError("could not find your configuration folder: %w", err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, core.ToError("could not find your home folder: %w", err)
	}
	own := func(ext string) string {
		return filepath.Join(config, core.CompletionFolder, "completion."+ext)
	}
	switch shell {
	case core.ShellFish:
		// not fish's "completions" folder: that is read for programs in PATH only
		return []completionHome{{script: filepath.Join(config, "fish", "conf.d", core.NameCLI+".fish")}}, nil
	case core.ShellZsh:
		dir := home
		if z := os.Getenv("ZDOTDIR"); z != "" {
			dir = z
		}
		return []completionHome{{script: own("zsh"), profile: filepath.Join(dir, ".zshrc")}}, nil
	case core.ShellPowerShell:
		var homes []completionHome
		for _, program := range []string{"pwsh", "powershell"} {
			profile, err := shellProgram(program, "-NoProfile", "-NonInteractive", "-Command", "$PROFILE.CurrentUserAllHosts")
			if err == nil && filepath.IsAbs(profile) {
				homes = append(homes, completionHome{script: own("ps1"), profile: profile})
			}
		}
		return homes, nil
	}
	profile := filepath.Join(home, ".bashrc")
	if runtime.GOOS == "darwin" { // its terminals start login shells, which don't read .bashrc
		profile = filepath.Join(home, ".bash_profile")
	}
	return []completionHome{{script: own("bash"), profile: profile}}, nil
}

// completionBlock is what goes into a start-up file to load script.
func completionBlock(shell, script, eol string) string {
	lines := []string{core.CompletionBlockBegin}
	if shell == core.ShellPowerShell {
		quoted := "'" + strings.ReplaceAll(script, "'", "''") + "'"
		lines = append(lines, "if (Test-Path -LiteralPath "+quoted+") { . "+quoted+" }")
	} else {
		quoted := "'" + strings.ReplaceAll(script, "'", `'\''`) + "'"
		lines = append(lines, "if [ -r "+quoted+" ]; then . "+quoted+"; fi")
	}
	lines = append(lines, core.CompletionBlockEnd)
	return strings.Join(lines, eol) + eol
}

// withoutCompletionBlock is content without chemOrc's block; found tells
// whether there was one. A begin without its end is an error: what to cut is
// not certain then.
func withoutCompletionBlock(content string) (rest string, found bool, err error) {
	for {
		begin := strings.Index(content, core.CompletionBlockBegin)
		if begin < 0 {
			return content, found, nil
		}
		length := strings.Index(content[begin:], core.CompletionBlockEnd)
		if length < 0 {
			return content, found, core.ToError("the line %q has no %q after it", core.CompletionBlockBegin, core.CompletionBlockEnd)
		}
		end := begin + length + len(core.CompletionBlockEnd)
		if strings.HasPrefix(content[end:], "\r\n") {
			end += 2
		} else if strings.HasPrefix(content[end:], "\n") {
			end++
		}
		content, found = content[:begin]+content[end:], true
	}
}

// editProfile replaces the content of a start-up file, through a symbolic
// link, keeping its permissions; a file left empty is removed.
func editProfile(path string, edit func(content string) (string, error)) (changed bool, err error) {
	if target, errLink := filepath.EvalSymlinks(path); errLink == nil {
		path = target
	}
	mode := os.FileMode(0644)
	before, err := os.ReadFile(path)
	switch {
	case err == nil:
		if info, errStat := os.Stat(path); errStat == nil {
			mode = info.Mode().Perm()
		}
	case !errors.Is(err, os.ErrNotExist):
		return false, err
	}
	if bytes.IndexByte(before, 0) >= 0 {
		return false, core.ToError("%s is not a plain text file (perhaps saved as UTF-16): save it as UTF-8 first", path)
	}
	after, err := edit(string(before))
	if err != nil {
		return false, core.ToError("%s was left as it is: %w", path, err)
	}
	if after == string(before) {
		return false, nil
	}
	if after == "" {
		return true, os.Remove(path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return false, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".chemorc-*")
	if err != nil {
		return false, err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, errWrite := tmp.WriteString(after)
	if err := errors.Join(errWrite, tmp.Close()); err != nil {
		return false, err
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return false, err
	}
	return true, os.Rename(tmp.Name(), path)
}

// refuseSudo: under sudo the home folder is root's, or the user's with files
// that then belong to root; neither is what was meant.
func refuseSudo() error {
	if os.Getenv("SUDO_USER") != "" {
		return core.ToError("run this without sudo: it changes the shell of the user who runs it")
	}
	return nil
}

// EnableCompletion puts script where shell finds it and returns the files it
// wrote or changed; doing it again refreshes the script.
func EnableCompletion(shell, script string) ([]string, error) {
	if err := refuseSudo(); err != nil {
		return nil, err
	}
	homes, err := completionHomes(shell)
	if err != nil {
		return nil, err
	}
	if len(homes) == 0 {
		return nil, core.ToError("found no PowerShell (pwsh or powershell) in your PATH")
	}
	var files []string
	for _, h := range homes {
		if !slices.Contains(files, h.script) {
			files = append(files, h.script)
		}
		if h.profile != "" {
			files = append(files, h.profile)
		}
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would switch completion with Tab on for %s: %s", shell, strings.Join(files, ", "))
		return files, nil
	}
	for _, h := range homes {
		if err := os.MkdirAll(filepath.Dir(h.script), 0755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(h.script, []byte(script), 0644); err != nil {
			return nil, err
		}
		if h.profile == "" {
			continue
		}
		changed, err := editProfile(h.profile, func(content string) (string, error) {
			eol := "\n"
			if strings.Contains(content, "\r\n") {
				eol = "\r\n"
			}
			block := completionBlock(shell, h.script, eol)
			if strings.Contains(content, block) {
				return content, nil
			}
			rest, _, err := withoutCompletionBlock(content)
			if err != nil {
				return content, err
			}
			if rest != "" && !strings.HasSuffix(rest, "\n") {
				rest += eol
			}
			return rest + block, nil
		})
		if err != nil {
			return nil, err
		}
		core.ZLog.Debug().Str("shell", shell).Str("script", h.script).Str("profile", h.profile).Bool("profile_changed", changed).Msg("Completion set up")
	}
	return files, nil
}

// CompletionEnabled are the shells that have chemOrc's completion.
func CompletionEnabled() (shells []string) {
	for _, shell := range core.CompletionShells {
		if shell == core.ShellPowerShell && !completionScriptExists(shell) {
			continue // spares asking a PowerShell for its profile
		}
		homes, err := completionHomes(shell)
		if err != nil {
			continue
		}
		for _, h := range homes {
			content, _ := os.ReadFile(h.profile)
			if core.ExistingFile(h.script) || strings.Contains(string(content), core.CompletionBlockBegin) {
				shells = append(shells, shell)
				break
			}
		}
	}
	return shells
}

func completionScriptExists(shell string) bool {
	config, err := configHome()
	return err == nil && shell == core.ShellPowerShell && core.ExistingFile(filepath.Join(config, core.CompletionFolder, "completion.ps1"))
}

// DisableCompletion takes away what EnableCompletion put in place for shell,
// and nothing else; it returns the files it removed or changed.
func DisableCompletion(shell string) ([]string, error) {
	if err := refuseSudo(); err != nil {
		return nil, err
	}
	homes, err := completionHomes(shell)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, h := range homes {
		if h.profile != "" {
			content, err := os.ReadFile(h.profile)
			if err == nil && strings.Contains(string(content), core.CompletionBlockBegin) {
				files = append(files, h.profile)
			}
		}
		if core.ExistingFile(h.script) && !slices.Contains(files, h.script) {
			files = append(files, h.script)
		}
	}
	if len(files) == 0 {
		return nil, nil
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would switch completion with Tab off for %s: %s", shell, strings.Join(files, ", "))
		return files, nil
	}
	for _, h := range homes {
		if slices.Contains(files, h.profile) {
			if _, err := editProfile(h.profile, func(content string) (string, error) {
				rest, _, err := withoutCompletionBlock(content)
				return rest, err
			}); err != nil {
				return nil, err
			}
		}
		if err := os.Remove(h.script); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		if filepath.Base(filepath.Dir(h.script)) == core.CompletionFolder {
			_ = os.Remove(filepath.Dir(h.script)) // only when nothing else is in it
		}
	}
	core.ZLog.Debug().Str("shell", shell).Strs("files", files).Msg("Completion taken away")
	return files, nil
}

// PowerShellRunsProfiles reports whether PowerShell's execution policy lets
// it load a start-up file; true when it can't be asked.
func PowerShellRunsProfiles() bool {
	for _, program := range []string{"pwsh", "powershell"} {
		policy, err := shellProgram(program, "-NoProfile", "-NonInteractive", "-Command", "Get-ExecutionPolicy")
		if err == nil && (policy == "Restricted" || policy == "AllSigned") {
			return false
		}
	}
	return true
}

// ComposeServiceNames are the services in the compose files of an instance,
// read from the files alone (no Docker), sorted; none when they can't be read.
func ComposeServiceNames(givenName string) []string {
	inst, err := core.GetInstance(givenName)
	if err != nil || inst.Name == "" {
		return nil
	}
	folder := filepath.Join(core.WorkDir.String(), core.InstancesWord, inst.Name)
	var names []string
	for _, file := range []string{core.ComposeFilename, core.OrcComposeFilename, core.AdminComposeFilename} {
		var compose struct {
			Services map[string]yaml.Node `yaml:"services"`
		}
		if raw, err := os.ReadFile(filepath.Join(folder, file)); err == nil && yaml.Unmarshal(raw, &compose) == nil {
			names = slices.AppendSeq(names, maps.Keys(compose.Services))
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}
