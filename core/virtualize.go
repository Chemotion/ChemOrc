package core

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	vercompare "github.com/hashicorp/go-version"
)

// versionProbes are the virtualizer's version queries (and those for the
// engine's platform, EnginePlatform, and its mode, EngineKind). ExecCommandDir runs them even under --dry-run:
// they change nothing, and the startup checks must read the real version,
// not the dry run's placeholder output. Nothing else gets through.
var (
	engineVersionArgs = []string{"--version"}
	// engineServerVersionArgs asks the daemon for the Engine's version;
	// `--version` is the client's, which can differ.
	engineServerVersionArgs = []string{"version", "--format", "{{.Server.Version}}"}
	composeVersionArgs      = []string{"compose", "version", "--short"}
	versionProbes           = [][]string{engineVersionArgs, engineServerVersionArgs, composeVersionArgs, enginePlatformArgs, engineKindArgs}
)

// DryRunQueries are Docker queries that run in a dry run too: the exact
// leading arguments of read-only commands whose answer a dry run shows
// (image cleanup lists the images it would offer). A command runs for real
// only when its arguments start with one of them and are all of the
// shape's kind: the IDs that follow are arguments, never a subcommand.
var DryRunQueries [][]string

// IsDryRunQuery reports whether name args starts with one of DryRunQueries
// and is read-only.
func IsDryRunQuery(name string, args []string) bool {
	if name == SchtasksBinary { // listing tasks changes nothing
		return len(args) > 0 && args[0] == "/Query"
	}
	if name != Virtualizer || !isReadOnly(CommandOp(name, args)) {
		return false
	}
	for _, shape := range DryRunQueries {
		if len(args) >= len(shape) && slices.Equal(args[:len(shape)], shape) {
			return true
		}
	}
	return false
}

// isVersionProbe reports whether name args is one of versionProbes, exactly.
func isVersionProbe(name string, args []string) bool {
	if name != Virtualizer {
		return false
	}
	for _, probe := range versionProbes {
		if slices.Equal(args, probe) {
			return true
		}
	}
	return false
}

// ConfirmVirtualizer confirms that the virtualizer is installed, that its
// Engine is at least the minimum version, and a compatible one. The Engine's
// version comes from the daemon; when the daemon can't be asked (not
// running), the client's version stands in for it. It returns an error
// saying what is wrong; it never exits.
func ConfirmVirtualizer(minimum string) error {
	ver, err := ExecCommand(nil, Virtualizer, engineVersionArgs...)
	if err != nil {
		if ExitCodeOf(err) == 1 && runtime.GOOS == "linux" {
			return ToError("cannot use %s: it is not running in your WSL environment (hint: turn on the WSL integration setting in %s Desktop): %w", Virtualizer, Virtualizer, err)
		} else if ExitCodeOf(err) == 127 { // 127 is software not found
			return ToError("%s is necessary to run %s using %s, and it was not found: %w", Virtualizer, NameProject, NameCLI, err)
		}
		return ToError("could not run `%s --version`: %w", Virtualizer, err)
	}
	version, errConvert := vercompare.NewVersion(strings.TrimPrefix(strings.Split(string(ver), ",")[0], "Docker version "))
	if errConvert != nil {
		return ToError("failed to understand the output of `%s --version`: cannot read a version in %q: %w", Virtualizer, strings.TrimSpace(string(ver)), errConvert)
	}
	if out, errServer := ExecCommand(nil, Virtualizer, engineServerVersionArgs...); errServer != nil {
		if hostOS == "linux" && strings.Contains(strings.ToLower(string(out)+errServer.Error()), "permission denied") {
			ZBoth.Warn().Msgf("Your account may not use Docker. Add it to the group `docker`, then log out and in again: %s", DockerPostinstallURL)
		}
		LogDebug("Could not ask the Docker daemon for the Engine's version (is it running?), so the client's version %s stands in for it: %v", version.String(), errServer)
	} else if server, errParse := vercompare.NewVersion(strings.TrimSpace(string(out))); errParse != nil {
		LogDebug("Could not read the Engine's version in %q, so the client's version %s stands in for it", strings.TrimSpace(string(out)), version.String())
	} else {
		version = server
	}
	required, errRequired := vercompare.NewVersion(minimum)
	if errRequired != nil {
		return ToError("cannot read the minimum Docker Engine version %q: %w", minimum, errRequired)
	}
	if version.Core().LessThan(required) {
		return ToError("Docker Engine %s is too old: %s needs %s or newer, which keeps the ports of instances behind a proxy (published on 127.0.0.1 only) closed to other hosts; please update Docker", version.Core(), NameCLI, minimum)
	}
	if blocked, _ := vercompare.NewVersion("29.4.2"); version.Equal(blocked) {
		return ToError("cannot use %s: %s is known to break the msconvert image; please use a different version", Virtualizer, version.String())
	}
	LogDebug("Running version %s of %s", version.String(), Virtualizer)
	foundEngineVersion = version.String()
	return nil
}

// ConfirmCompose checks that Docker Compose (the `docker compose` plugin) is
// at least minimum: the compose override chemOrc writes uses the !reset and
// !override tags, which older ones don't read. `--short` prints e.g. 2.29.1,
// v2.24.0 or 2.29.1-desktop.1; a pre-release or build suffix is ignored.
func ConfirmCompose(minimum string) error {
	out, err := ExecCommand(nil, Virtualizer, composeVersionArgs...)
	if err != nil {
		return ToError("Docker Compose %s or newer is needed, and `%s compose version` failed (is the compose plugin installed?): %w", minimum, Virtualizer, err)
	}
	found := strings.TrimSpace(string(out))
	version, errParse := vercompare.NewVersion(strings.TrimPrefix(found, "v"))
	if errParse != nil {
		return ToError("Docker Compose %s or newer is needed, and the version %q from `%s compose version --short` cannot be read: %w", minimum, found, Virtualizer, errParse)
	}
	required, errRequired := vercompare.NewVersion(minimum)
	if errRequired != nil {
		return ToError("cannot read the minimum Docker Compose version %q: %w", minimum, errRequired)
	}
	if version.Core().LessThan(required) {
		return ToError("Docker Compose %s is too old: %s needs %s or newer; please update Docker", version.Core(), NameCLI, minimum)
	}
	LogDebug("Running version %s of Docker Compose", found)
	foundComposeVersion = found
	return nil
}

// ModifyContainer modify file system in container. command is split on
// whitespace into separate argv elements (e.g. "rm -rf") - CallVirtualizerDir
// execs argv directly, with no shell to do that splitting itself, so a
// multi-word command passed as one string would make Docker try to
// exec a binary literally named e.g. "rm -rf" (space included) and fail with
// "executable file not found in $PATH".
func ModifyContainer(givenName, command, source, target string) error {
	folderPath, err := filepath.Abs(WorkPath(InstancesWord, GetInternalName(givenName)))
	if err != nil {
		folderPath = WorkPath(InstancesWord, GetInternalName(givenName))
	}
	argv := HelperRun("-v", folderPath+":/mountedFolder", ImageBusybox)
	argv = append(argv, strings.Fields(command)...)
	if target != "" {
		argv = append(argv, "/mountedFolder/"+source, "/mountedFolder/"+target)
	} else {
		argv = append(argv, "/mountedFolder/"+source)
	}
	LogDebug("Executing `%s` in the container of %s", strings.Join(argv, " "), givenName)
	return CallVirtualizerDir(folderPath, argv)
}

// composeGlobalFlagsWithValue are the `docker compose` options before the
// subcommand that take a separate value, so airgapPullPolicy can find the
// subcommand in e.g. `compose -f a.yml -f b.yml up -d`.
var composeGlobalFlagsWithValue = map[string]bool{
	"-f": true, "--file": true, "-p": true, "--project-name": true,
	"--project-directory": true, "--env-file": true, "--profile": true,
	"--ansi": true, "--progress": true, "--parallel": true,
}

// imagePresent reports whether an image is in the local Docker cache. Set in
// init(): ExecCommandDir's initializer calls airgapPullPolicy, which calls
// this, which calls ExecCommand - a cycle Go refuses in variable
// initializers.
var imagePresent func(image string) bool

func init() {
	imagePresent = func(image string) bool {
		_, err := ExecCommand(nil, Virtualizer, "image", "inspect", "--format", "{{.Id}}", image)
		return err == nil
	}
}

// airgapPullPolicy is the one place that stops Docker from pulling on an
// air-gapped installation (Airgapped()); both exec seams for the virtualizer
// (CallVirtualizerDir, ExecCommandDir) pass every argv through it. Docker
// pulls a missing image on its own for `run` and `compose up`, which
// --airgap alone never stopped (a snapshot pulled busybox from Docker Hub).
// When air-gapped:
//   - `run` gets `--pull never`; if it runs a helper image (HelperImages)
//     that isn't on this host, it fails here with a message naming the image
//     and the parcel that carries it, instead of Docker's "No such image".
//   - `compose up` gets `--pull never` (needs a Compose with `up --pull`): it fails
//     on a missing image rather than reaching the network.
//   - `pull`, `image pull` and `compose pull` are refused.
//
// `compose run` is left as is: it runs services whose images `compose up`
// already needed. Without air-gap, args are returned unchanged.
func airgapPullPolicy(args []string) ([]string, error) {
	if !Airgapped() || len(args) == 0 {
		return args, nil
	}
	const refuse = "this installation is marked air-gapped (cli_state.airgap); refusing to pull images (`%s %s`) - load them from a parcel (`system maintain parcel import`/`upgrade`) instead"
	withPullNever := func(at int) []string {
		out := append([]string{}, args[:at+1]...)
		out = append(out, "--pull", "never")
		return append(out, args[at+1:]...)
	}
	switch args[0] {
	case "pull":
		return nil, ToError(refuse, Virtualizer, strings.Join(args, " "))
	case "image":
		if len(args) > 1 && args[1] == "pull" {
			return nil, ToError(refuse, Virtualizer, strings.Join(args, " "))
		}
	case "run":
		for _, arg := range args[1:] {
			if ElementInSlice(arg, &HelperImages) == -1 {
				continue
			}
			if !imagePresent(arg) {
				return nil, ToError("this installation is marked air-gapped (cli_state.airgap) and the helper image %s is not on this host, so chemOrc won't pull it; load it from a parcel made by `system maintain parcel export` (parcels carry the helper images; `system maintain parcel import`/`upgrade` load them) or `%s load` it by hand", arg, Virtualizer)
			}
			break
		}
		return withPullNever(0), nil
	case "compose":
		for i := 1; i < len(args); i++ {
			if composeGlobalFlagsWithValue[args[i]] {
				i++
				continue
			}
			if strings.HasPrefix(args[i], "-") {
				continue
			}
			switch args[i] {
			case "pull":
				return nil, ToError(refuse, Virtualizer, strings.Join(args, " "))
			case "up":
				return withPullNever(i), nil
			}
			break // the first non-option is the subcommand
		}
	}
	return args, nil
}

// VirtualizerOutputWriter, if set, receives a copy of stdout/stderr from CallVirtualizerDir
var VirtualizerOutputWriter io.Writer = nil

// InstanceOutputWriters registry maps instance internal names (and the companions) to their active HTTP response writers
var InstanceOutputWriters sync.Map

// GetInstanceNameFromDir parses the internal instance name from a working directory path
func GetInstanceNameFromDir(dir string) string {
	if dir == "" {
		return ""
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	parts := strings.Split(abs, string(filepath.Separator))
	for i := 0; i < len(parts)-1; i++ {
		if parts[i] == InstancesWord {
			return parts[i+1]
		}
	}
	if c := CompanionInFolder(filepath.Base(abs)); c != nil {
		return c.Name
	}
	return ""
}

// changesComposeContainers says whether argv is a compose command that
// creates, starts, stops, removes or pulls containers: under test these
// must go through a stub.
func changesComposeContainers(args []string) bool {
	i := slices.Index(args, "compose")
	if i < 0 {
		return false
	}
	for _, a := range args[i+1:] {
		switch a {
		case "up", "down", "rm", "create", "run", "start", "stop", "restart", "kill", "pause", "unpause", "pull":
			return true
		}
	}
	return false
}

// CallVirtualizerDir calls virtualizer (docker/podman) inside a specific
// working directory. It returns nil on success (and under dry-run), the
// air-gap refusal if the command may not run, or the command's *OpError
// (exit code, last lines of output) if it failed. Either failure has already
// been logged as a warning: callers wrap it into their own error (%w) rather
// than logging it again.
var CallVirtualizerDir = func(dir string, args []string) error {
	instName := GetInstanceNameFromDir(dir)
	var instWriter io.Writer = nil
	if instName != "" {
		if val, ok := InstanceOutputWriters.Load(instName); ok {
			instWriter, _ = val.(io.Writer)
		} else if givenName, _, found := strings.CutLast(instName, "-"); found {
			if val, ok := InstanceOutputWriters.Load(givenName); ok {
				instWriter, _ = val.(io.Writer)
			}
		}
	}
	if instWriter == nil {
		instWriter = VirtualizerOutputWriter
	}

	args, errFiles := InstanceComposeArgs(dir, args)
	if errFiles != nil {
		LogWarn(errFiles, "Refused to run a %s command", Virtualizer)
		if instWriter != nil {
			_, _ = instWriter.Write([]byte(ToSprintf("Error: %s\n", errFiles.Error())))
		}
		return errFiles
	}
	args, errPolicy := airgapPullPolicy(args)
	if errPolicy != nil {
		LogWarn(errPolicy, "Refused to run a %s command", Virtualizer)
		if instWriter != nil {
			_, _ = instWriter.Write([]byte(ToSprintf("Error: %s\n", errPolicy.Error())))
		}
		return errPolicy
	}

	if DryRun() {
		LogInfo("[DRY-RUN] CallVirtualizerDir would run: %s in dir %s", RedactSecrets(Virtualizer+" "+strings.Join(args, " ")), dir)
		if instWriter != nil {
			msg := ToSprintf("[DRY-RUN] Starting: %s in dir %s\n", RedactSecrets(Virtualizer+" "+strings.Join(args, " ")), dir)
			_, _ = instWriter.Write([]byte(msg))
		}
		return nil
	}
	if strings.Contains(strings.Join(args, " "), ImageBusybox) {
		LogDebug("%s will now start the execution in dir `%s` with command `%s` directly.", NameProject, dir, RedactSecrets(Virtualizer+" "+strings.Join(args, " ")))
	} else {
		LogInfo("%s will now start the execution in dir `%s` with command `%s` directly.", NameProject, dir, RedactSecrets(Virtualizer+" "+strings.Join(args, " ")))
	}
	if instWriter != nil {
		msg := ToSprintf("Starting: %s in dir %s\n", RedactSecrets(Virtualizer+" "+strings.Join(args, " ")), dir)
		_, _ = instWriter.Write([]byte(msg))
	}
	commandExec := exec.Command(Virtualizer, args...)
	var watch *pullWatch
	if isPull(args) {
		ctx, w, end := startPullWatch(CommandOp(Virtualizer, args))
		defer end()
		commandExec, watch = pullCommand(ctx, args), w
	}
	commandExec.Env = ComposeEnv() // chemOrc names the compose files itself (InstanceComposeArgs)

	var stdin io.Reader = os.Stdin
	var stdoutWriter io.Writer = os.Stdout
	var stderrWriter io.Writer = os.Stderr
	if Conf.GetBool(JoinKey(StateWord, "quiet")) {
		// Quiet mode prints nothing: the command's output goes to
		// chem_orc.log, a line per entry, and it gets no terminal input.
		source := CommandOp(Virtualizer, args)
		outLog, errLog := newSubprocessLogWriter(source, "stdout"), newSubprocessLogWriter(source, "stderr")
		defer outLog.Close()
		defer errLog.Close()
		stdin, stdoutWriter, stderrWriter = nil, outLog, errLog
	}
	if instWriter != nil {
		stdoutWriter = io.MultiWriter(stdoutWriter, instWriter)
		stderrWriter = io.MultiWriter(stderrWriter, instWriter)
	}
	// the end of the output goes into the error if the command fails
	tail := &outputTail{}
	stdoutWriter, stderrWriter = io.MultiWriter(stdoutWriter, tail, &progressLines{}), io.MultiWriter(stderrWriter, tail, &progressLines{})
	commandExec.Stdin, commandExec.Stdout, commandExec.Stderr = stdin, stdoutWriter, stderrWriter
	commandExec.Dir = dir
	output := func() []byte { return terminalText(tail.Bytes()) }
	finish := func() {}
	if instWriter == nil && drawsProgress(args) {
		drawn := io.MultiWriter(os.Stdout, tail)
		if watch != nil {
			drawn = io.MultiWriter(drawn, watch)
		}
		if done, ok := onTerminal(commandExec, drawn, true); ok {
			finish = done
			output = func() []byte { return plainTerminalOutput(tail.Bytes()) }
		}
	} else if watch != nil {
		commandExec.Stdout, commandExec.Stderr = io.MultiWriter(stdoutWriter, watch), io.MultiWriter(stderrWriter, watch)
		if args[0] != "compose" { // compose says how far it is without a terminal too
			lines := &plainPullLines{to: stdoutWriter, seen: map[string]bool{}}
			if done, ok := onTerminal(commandExec, io.MultiWriter(watch, lines), false); ok {
				finish = done
				commandExec.Env = append(commandExec.Env, "DOCKER_CLI_HINTS=false")
			}
		}
	}
	err := RunProcess(commandExec)
	finish()
	if watch != nil && watch.wasCancelled() {
		LogInfo("The download was cancelled.")
		return ErrPullCancelled
	}
	if err == nil {
		return nil
	}
	op := CommandOp(Virtualizer, args)
	opErr := NewCommandError(op, instName, append([]string{Virtualizer}, args...), output(), err)
	LogWarn(opErr, "A %s command failed", Virtualizer)
	if instWriter != nil {
		msg := ToSprintf("Error: %s\n", opErr.Error())
		_, _ = instWriter.Write([]byte(msg))
	}
	return opErr
}

// outputTail keeps the start (OutputHeadBytes) and the end (OutputTailBytes)
// of a command's output, for the OpError if it fails: the error of a trace is
// usually at its top.
type outputTail struct {
	mu      sync.Mutex
	head    []byte
	tail    []byte
	dropped bool
}

func (t *outputTail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := len(p)
	if room := OutputHeadBytes - len(t.head); room > 0 {
		take := min(room, len(p))
		t.head = append(t.head, p[:take]...)
		p = p[take:]
	}
	t.tail = append(t.tail, p...)
	if extra := len(t.tail) - OutputTailBytes; extra > 0 {
		t.tail = append(t.tail[:0], t.tail[extra:]...)
		t.dropped = true
	}
	return n, nil
}

// Bytes is the output, or its start and end with a line between them when
// the middle was dropped.
func (t *outputTail) Bytes() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := append([]byte(nil), t.head...)
	if t.dropped {
		out = append(out, "\n\u2026 output omitted \u2026\n"...)
	}
	return append(out, t.tail...)
}

// readOnlyCommands are the subcommands that only look (status, inspect,
// versions): ExecCommandDir logs them at debug, every other command at info.
var readOnlyCommands = map[string]bool{
	"ps": true, "inspect": true, "version": true, "--version": true, "info": true,
	"ls": true, "images": true, "logs": true, "stats": true, "config": true,
	"top": true, "port": true, "df": true, "-l": true, // crontab -l
	"is-enabled": true, // systemctl is-enabled
}

// CommandOp names what a command does, for logs and OpError: the program and
// its subcommand, e.g. "docker compose up", "docker image inspect".
func CommandOp(name string, args []string) string {
	words := []string{name}
	for i := 0; i < len(args) && len(words) < 3; i++ {
		arg := args[i]
		if composeGlobalFlagsWithValue[arg] && len(words) > 1 && words[1] == "compose" {
			i++ // skip the flag's value
			continue
		}
		if strings.HasPrefix(arg, "-") && !(len(words) == 1 && readOnlyCommands[arg]) {
			continue
		}
		words = append(words, arg)
		if len(words) == 2 && !(arg == "compose" || arg == "image" || arg == "volume" || arg == "network" || arg == "container" || arg == "system") {
			break
		}
	}
	return strings.Join(words, " ")
}

// RunProcess runs a command that ExecCommandDir or CallVirtualizerDir has
// prepared and let through: below their dry-run, air-gap and compose-file
// checks. A test that wants those checks to run for real fakes this instead
// of the seams above it.
var RunProcess = func(cmd *exec.Cmd) error {
	if testing.Testing() && realDockerChange(cmd) {
		// A test got here past the seams: it would start, stop, remove or
		// pull real containers.
		panic(ToSprintf("a test ran `%s` for real; stub core.CallVirtualizerDir or RunProcess", strings.Join(cmd.Args, " ")))
	}
	return cmd.Run()
}

// realDockerChange says whether cmd is the real container engine (not a
// test's stand-in script in a temporary folder) running a compose command
// that changes containers.
func realDockerChange(cmd *exec.Cmd) bool {
	if filepath.Base(cmd.Path) != Virtualizer || strings.HasPrefix(cmd.Path, os.TempDir()) {
		return false
	}
	return changesComposeContainers(cmd.Args[1:])
}

// IsReadOnlyCommand reports whether name args only looks (status, inspect,
// versions, listings) and changes nothing.
func IsReadOnlyCommand(name string, args []string) bool {
	return isReadOnly(CommandOp(name, args))
}

// isReadOnly reports whether op (from CommandOp) only looks.
func isReadOnly(op string) bool {
	words := strings.Fields(op)
	return len(words) > 1 && readOnlyCommands[words[len(words)-1]]
}

// CallVirtualizer calls virtualizer (docker/podman); see CallVirtualizerDir
// for what it returns.
var CallVirtualizer = func(args []string) error {
	return CallVirtualizerDir("", args)
}
