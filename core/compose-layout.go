package core

import (
	"errors"
	vercompare "github.com/hashicorp/go-version"
	"os"
	"path/filepath"
	"strings"
)

// An instance's Docker Compose project is InstanceComposeFiles, merged in
// that order. The instance folder's .env names them (COMPOSE_FILE), so a
// hand-typed `docker compose ps` in the folder sees what chemOrc's own
// calls see: chemOrc never passes -f for an instance, and keeps a
// COMPOSE_FILE of its own environment away from Docker (ComposeEnv).

// ComposeFileList is the COMPOSE_FILE value of an instance folder.
func ComposeFileList() string {
	return strings.Join(InstanceComposeFiles, ComposePathSeparator)
}

// composeEnvLines are the lines EnsureComposeLayout keeps in an instance's .env.
func composeEnvLines() []string {
	return []string{
		ComposeFileEnv + "=" + ComposeFileList(),
		ComposePathSeparatorEnv + "=" + ComposePathSeparator,
	}
}

// EnsureComposeLayout makes every file of an instance folder's COMPOSE_FILE
// exist, but compose.yml and compose.orc.yml (their writers make those):
//   - .env with COMPOSE_FILE and COMPOSE_PATH_SEPARATOR; other lines of an
//     existing .env (the admin's interpolation variables) stay;
//   - the admin's compose.override.yml, once: never written again.
//
// The admin's file and a new .env are readable by their owner only: the
// admin may put secrets in them. It returns the files it created and whether it changed .env. A
// dry run changes nothing.
func EnsureComposeLayout(dir string) (created []string, envChanged bool, err error) {
	if DryRun() {
		LogInfo("[DRY-RUN] would make sure %s has %s and %s", dir, InstanceEnvFilename, AdminComposeFilename)
		return nil, false, nil
	}
	for _, file := range []struct {
		name, content string
		mode          os.FileMode
	}{
		{AdminComposeFilename, AdminComposeContent, PrivateFileMode},
	} {
		path := filepath.Join(dir, file.name)
		f, errOpen := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, file.mode)
		if errors.Is(errOpen, os.ErrExist) {
			continue
		}
		if errOpen != nil {
			return created, false, errOpen
		}
		created = append(created, path)
		_, errWrite := f.WriteString(file.content)
		if errClose := f.Close(); errWrite == nil {
			errWrite = errClose
		}
		if errWrite != nil {
			return created, false, errWrite
		}
	}
	envChanged, err = ensureComposeEnv(filepath.Join(dir, InstanceEnvFilename))
	return created, envChanged, err
}

// ensureComposeEnv writes the compose lines into the .env at path, keeping
// its other lines; it reports whether the file changed. Its compose lines
// are read as Compose reads them (EnvLine) and left once, as chemOrc writes
// them: a COMPOSE_FILE that named other files is set back, with a warning.
func ensureComposeEnv(path string) (bool, error) {
	mode := PrivateFileMode
	var kept []string
	content, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return true, os.WriteFile(path, []byte(strings.Join(composeEnvLines(), "\n")+"\n"), mode)
	}
	if err != nil {
		return false, err
	}
	if info, errStat := os.Stat(path); errStat == nil {
		mode = info.Mode().Perm()
	}
	files, separator, named := "", ComposePathSeparator, false
	if text := strings.TrimRight(string(content), "\n"); text != "" {
		for line := range strings.SplitSeq(text, "\n") {
			switch key, value, _ := EnvLine(line); key {
			case ComposeFileEnv:
				files, named = value, true
			case ComposePathSeparatorEnv:
				separator = value
			default:
				kept = append(kept, line)
			}
		}
	}
	if named && strings.Join(strings.Split(files, separator), ComposePathSeparator) != ComposeFileList() {
		LogWarn(nil, "%s: %s was %q; %s set it back to %q. %s names an instance's compose files itself; put your own changes in %s", path, ComposeFileEnv, files, NameCLI, ComposeFileList(), NameCLI, AdminComposeFilename)
	}
	want := strings.Join(append(kept, composeEnvLines()...), "\n") + "\n"
	if want == string(content) {
		return false, nil
	}
	return true, os.WriteFile(path, []byte(want), mode)
}

// EnvLine reads one line of a .env file as Compose does: an optional
// `export`, spaces around `=`, a value in single or double quotes, or an
// unquoted one up to a ` #` comment. ok is false for a comment, a blank
// line or one without `=`.
func EnvLine(line string) (key, value string, ok bool) {
	l := strings.TrimSpace(line)
	if l == "" || strings.HasPrefix(l, "#") {
		return "", "", false
	}
	if rest, found := strings.CutPrefix(l, "export"); found && rest != "" && (rest[0] == ' ' || rest[0] == '\t') {
		l = strings.TrimSpace(rest)
	}
	k, v, found := strings.Cut(l, "=")
	if !found {
		return "", "", false
	}
	key, v = strings.TrimSpace(k), strings.TrimSpace(v)
	if len(v) > 0 && (v[0] == '"' || v[0] == '\'') {
		if end := strings.IndexByte(v[1:], v[0]); end >= 0 {
			return key, v[1 : end+1], true
		}
	}
	if i := strings.Index(v, " #"); i >= 0 {
		v = strings.TrimSpace(v[:i])
	}
	return key, v, true
}

// ProxyRoute is how chemOrc's proxy routes an instance, written into its
// compose.orc.yml: the eln service joins the instance's own network with
// the proxy (key ProxyNetworkKey, declared at the top level as the
// external network NetworkName) under the name Alias, which nginx and
// Apache target; Labels are Traefik's routing labels on eln (none for
// nginx and Apache). eln's published port is bound to 127.0.0.1 then
// (compose.loopbackPorts): the proxy doesn't need it, nobody else should.
type ProxyRoute struct {
	Labels      []string
	NetworkName string
	Alias       string
}

// ProxyRouteFor is the proxy routing of the instance givenName: nil when
// chemOrc's proxy doesn't route it, and an error when it can't (the
// admin's file is in the way). It also makes sure the network exists.
// engine/proxy sets it; while it is nil nothing is routed.
var ProxyRouteFor func(givenName string) (*ProxyRoute, error)

// ComposeEnv is the environment for a Docker command: chemOrc's own, but
// without COMPOSE_FILE and COMPOSE_PATH_SEPARATOR, which would override the
// instance folder's .env (Compose prefers the environment to .env).
func ComposeEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		if key == ComposeFileEnv || key == ComposePathSeparatorEnv {
			continue
		}
		env = append(env, kv)
	}
	return env
}

// composeFlagsWithValue are docker compose's flags before the subcommand that
// take a value as the next word.
var composeFlagsWithValue = map[string]bool{
	"-p": true, "--project-name": true, "--project-directory": true, "--env-file": true,
	"--profile": true, "--ansi": true, "--progress": true, "--parallel": true,
}

// InstanceComposeArgs is args, a docker command run in dir, with the
// instance's compose files when it is a `compose` command in an instance
// folder: -f for each of InstanceComposeFiles, in order, compose.override.yml
// only if it exists. chemOrc never relies on COMPOSE_FILE in the folder's
// .env (EnsureComposeLayout keeps that for a hand-typed `docker compose`).
// A command that names its own files (-f, --file) is left as it is. It
// refuses when compose.yml is missing, or compose.orc.yml (whose writer,
// `on`, makes it again); a dry run, which writes neither, is not refused.
func InstanceComposeArgs(dir string, args []string) ([]string, error) {
	if len(args) == 0 || args[0] != "compose" || !instanceFolder(dir) {
		return args, nil
	}
	// Only compose's own flags, before the subcommand, can name files: `rm
	// -s -f` is the subcommand's -f (force).
	for i := 1; i < len(args); i++ {
		arg := args[i]
		if arg == "-f" || arg == "--file" || strings.HasPrefix(arg, "--file=") {
			return args, nil
		}
		if !strings.HasPrefix(arg, "-") {
			break // the subcommand
		}
		if composeFlagsWithValue[arg] {
			i++ // its value
		}
	}
	out := []string{args[0]}
	for _, file := range InstanceComposeFiles {
		if _, err := os.Stat(filepath.Join(dir, file)); err != nil {
			switch {
			case file == AdminComposeFilename:
				continue
			case DryRun(): // it would have been written
			case file == OrcComposeFilename:
				return nil, ToError("%s is missing; run `%s on -i %s`", OrcComposeFilename, CommandForCLI, givenNameOfFolder(dir))
			default:
				return nil, ToError("%s of %s is missing (in %s): %s can't manage the instance without it", file, givenNameOfFolder(dir), dir, NameCLI)
			}
		}
		out = append(out, "-f", file)
	}
	return append(out, args[1:]...), nil
}

// instanceFolder reports whether dir is a folder in instances/.
func instanceFolder(dir string) bool {
	if dir == "" {
		return false
	}
	abs, err := filepath.Abs(dir)
	return err == nil && filepath.Base(filepath.Dir(abs)) == InstancesWord
}

// givenNameOfFolder is the given name of the instance whose folder is dir,
// else the folder's name.
func givenNameOfFolder(dir string) string {
	folder := filepath.Base(dir)
	if instances, err := GetInstances(); err == nil {
		for givenName, inst := range instances {
			if inst.Name == folder {
				return givenName
			}
		}
	}
	return folder
}

// SupportedComposeURL returns the compose file of the supported ELN version
// on the same major.minor line as version (4.0.x → 4.0.2), for operations
// that must recreate an instance from a backup taken on an older patch
// release (rollback). The compose file is ComposeEmbedded when that version
// is the built-in one (LatestForThisCLIRelease) and embedded says the
// binary carries its file, so the recreate needs no network; else the
// version's pinned URL. Any other line, and anything below
// MinimumELNVersion, is not supported.
func SupportedComposeURL(version string, embedded bool) (supported, url string, err error) {
	want, errParse := vercompare.NewVersion(version)
	if errParse != nil {
		return "", "", ToError("unreadable ELN version %q", version)
	}
	if ELNBelowMinimum(version) {
		return "", "", ToError("ELN %s is no longer supported: %s works with ELN %s and newer only", version, NameCLI, MinimumELNVersion)
	}
	for _, candidate := range OrderVersions {
		have, _ := vercompare.NewVersion(candidate)
		if have.Segments()[0] == want.Segments()[0] && have.Segments()[1] == want.Segments()[1] && !have.LessThan(want) {
			if embedded && candidate == LatestForThisCLIRelease {
				return candidate, ComposeEmbedded, nil
			}
			return candidate, ElnComposeURLs[candidate], nil
		}
	}
	if err := RefuseNewerELN(version); err != nil {
		return "", "", err
	}
	return "", "", ToError("ELN %s is no longer supported (supported: %s)", version, strings.Join(OrderVersions, ", "))
}
