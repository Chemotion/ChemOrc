package core

import (
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------
// GetInstanceNameFromDir
// ---------------------------------------------------------------------

func TestGetInstanceNameFromDir(t *testing.T) {
	sep := string(filepath.Separator)

	tests := []struct {
		name     string
		dir      string
		expected string
	}{
		{"empty dir", "", ""},
		{
			"standard instances path",
			sep + "home" + sep + "user" + sep + "chemorc" + sep + InstancesWord + sep + "myinst-123",
			"myinst-123",
		},
		{
			"instances path with trailing subdir",
			sep + "home" + sep + "user" + sep + "chemorc" + sep + InstancesWord + sep + "myinst-123" + sep + "config",
			"myinst-123",
		},
		{"proxy basename, no instances segment", sep + "home" + sep + "user" + sep + "proxy", "proxy"},
		{"dozzle basename, no instances segment", sep + "home" + sep + "user" + sep + "dozzle", "dozzle"},
		{"unrelated basename, no instances segment", sep + "home" + sep + "user" + sep + "somethingelse", ""},
		{
			"instances is the last segment (no name follows)",
			sep + "home" + sep + "user" + sep + InstancesWord,
			"",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := GetInstanceNameFromDir(tc.dir)
			if got != tc.expected {
				t.Errorf("GetInstanceNameFromDir(%q) = %q, want %q", tc.dir, got, tc.expected)
			}
		})
	}
}

func TestGetInstanceNameFromDir_RelativePathResolved(t *testing.T) {
	// A relative path should be resolved to absolute via filepath.Abs before
	// parsing, so it must still find the InstancesWord segment relative to
	// the current working directory (which won't literally contain
	// "instances", but exercises the abs-resolution branch without error).
	got := GetInstanceNameFromDir(".")
	if got != "" {
		t.Errorf("expected empty result for a relative dir with no instances segment or matching basename, got %q", got)
	}
}

// ---------------------------------------------------------------------
// CallVirtualizerDir - compose -f auto-injection logic (real function, DryRun mode)
// ---------------------------------------------------------------------

func virtualizeExtraTestSetup(t *testing.T) {
	t.Helper()
	coreTestFixture(t)
	Conf.Set(JoinKey(StateWord, "dry-run"), true)
}

// virtualizeExtraTestCaptureWriter is a minimal io.Writer that accumulates
// everything written to it, used to capture the message CallVirtualizerDir
// sends to a registered instance output writer.
type virtualizeExtraTestCaptureWriter struct {
	buf strings.Builder
}

func (w *virtualizeExtraTestCaptureWriter) Write(p []byte) (int, error) {
	return w.buf.Write(p)
}

// A compose command in an instance folder names the instance's files (a
// dry run, which writes none of them, too; the admin's file only if it
// exists).
func TestCallVirtualizerDir_ComposeNamesTheFiles(t *testing.T) {
	virtualizeExtraTestSetup(t)

	dir := t.TempDir()
	capture := &virtualizeExtraTestCaptureWriter{}
	instName := "namedFilesInst-1"
	InstanceOutputWriters.Store(instName, capture)
	defer InstanceOutputWriters.Delete(instName)

	instDir := filepath.Join(dir, InstancesWord, instName)
	if err := os.MkdirAll(instDir, 0o755); err != nil {
		t.Fatalf("failed to create instance dir: %v", err)
	}

	ok := CallVirtualizerDir(instDir, []string{"compose", "up", "-d"}) == nil
	if !ok {
		t.Fatalf("expected CallVirtualizerDir to succeed in dry-run mode")
	}

	got := capture.buf.String()
	if want := "compose -f " + ComposeFilename + " -f " + OrcComposeFilename + " up -d"; !strings.Contains(got, want) {
		t.Errorf("expected %q in captured output, got %q", want, got)
	}
}

func TestCallVirtualizerDir_ComposeAlreadyHasF_NoInjection(t *testing.T) {
	virtualizeExtraTestSetup(t)

	dir := t.TempDir()
	instName := "explicitFInst-1"

	instDir := filepath.Join(dir, InstancesWord, instName)
	if err := os.MkdirAll(instDir, 0o755); err != nil {
		t.Fatalf("failed to create instance dir: %v", err)
	}

	capture := &virtualizeExtraTestCaptureWriter{}
	InstanceOutputWriters.Store(instName, capture)
	defer InstanceOutputWriters.Delete(instName)

	ok := CallVirtualizerDir(instDir, []string{"compose", "-f", "custom.yml", "up", "-d"}) == nil
	if !ok {
		t.Fatalf("expected CallVirtualizerDir to succeed in dry-run mode")
	}

	got := capture.buf.String()
	if !strings.Contains(got, "compose -f custom.yml up -d") {
		t.Errorf("expected args to remain unmodified when -f already present, got %q", got)
	}
	if strings.Contains(got, OrcComposeFilename) {
		t.Errorf("did not expect the instance's files when -f is already present, got %q", got)
	}
}

func TestCallVirtualizerDir_NonComposeCommand_NoInjection(t *testing.T) {
	virtualizeExtraTestSetup(t)

	dir := t.TempDir()
	instName := "nonComposeInst-1"

	instDir := filepath.Join(dir, InstancesWord, instName)
	if err := os.MkdirAll(instDir, 0o755); err != nil {
		t.Fatalf("failed to create instance dir: %v", err)
	}

	capture := &virtualizeExtraTestCaptureWriter{}
	InstanceOutputWriters.Store(instName, capture)
	defer InstanceOutputWriters.Delete(instName)

	ok := CallVirtualizerDir(instDir, []string{"ps", "-a"}) == nil
	if !ok {
		t.Fatalf("expected CallVirtualizerDir to succeed in dry-run mode")
	}

	got := capture.buf.String()
	if !strings.Contains(got, "ps -a") {
		t.Errorf("expected unmodified non-compose args, got %q", got)
	}
	if strings.Contains(got, "-f") {
		t.Errorf("did not expect -f injection for a non-compose command, got %q", got)
	}
}

// ---------------------------------------------------------------------
// ConfirmVirtualizer
// ---------------------------------------------------------------------

func TestConfirmVirtualizer_FoundAndVersionOK(t *testing.T) {
	origExecCommand := ExecCommand
	defer func() { ExecCommand = origExecCommand }()

	ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		return []byte("Docker version 25.0.0, build abc123\n"), nil
	}

	// A version well above minimum and not the blocked 29.4.2 is accepted.
	if err := ConfirmVirtualizer("20.10.10"); err != nil {
		t.Errorf("ConfirmVirtualizer failed for a valid version: %v", err)
	}
}

func TestConfirmVirtualizer_VersionTooLow(t *testing.T) {
	origExecCommand := ExecCommand
	defer func() { ExecCommand = origExecCommand }()

	ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		return []byte("Docker version 19.0.0, build abc123\n"), nil
	}

	if err := ConfirmVirtualizer("20.10.10"); err == nil {
		t.Errorf("expected ConfirmVirtualizer to return an error when installed version is below the minimum")
	}
}

func TestConfirmVirtualizer_BlockedVersion(t *testing.T) {
	origExecCommand := ExecCommand
	defer func() { ExecCommand = origExecCommand }()

	ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		return []byte("Docker version 29.4.2, build abc123\n"), nil
	}

	if err := ConfirmVirtualizer("20.10.10"); err == nil {
		t.Errorf("expected ConfirmVirtualizer to return an error for the known-blocked version 29.4.2")
	}
}

func TestConfirmVirtualizer_NotFound(t *testing.T) {
	origExecCommand := ExecCommand
	defer func() { ExecCommand = origExecCommand }()

	ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		return nil, ToError("exit status 127")
	}

	if err := ConfirmVirtualizer("20.10.10"); err == nil {
		t.Errorf("expected ConfirmVirtualizer to return an error when the virtualizer executable is not found")
	}
}

func TestConfirmVirtualizer_UnparsableVersionOutput(t *testing.T) {
	origExecCommand := ExecCommand
	defer func() { ExecCommand = origExecCommand }()

	ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		return []byte("garbage output that is not a version string"), nil
	}

	if err := ConfirmVirtualizer("20.10.10"); err == nil {
		t.Errorf("expected ConfirmVirtualizer to return an error when version output cannot be parsed")
	}
}

// ---------------------------------------------------------------------
// ModifyContainer
// ---------------------------------------------------------------------

func TestModifyContainer_SuccessWithTarget(t *testing.T) {
	coreTestFixture(t)
	origCallVirtualizerDir := CallVirtualizerDir
	defer func() { CallVirtualizerDir = origCallVirtualizerDir }()

	Conf.Set(JoinKey(InstancesWord, "inst1", "name"), "inst1-123")

	var capturedArgs []string
	var capturedDir string
	CallVirtualizerDir = func(dir string, args []string) error {
		capturedDir = dir
		capturedArgs = args
		return nil
	}

	ok := ModifyContainer("inst1", "cp", "source.txt", "target.txt") == nil
	if !ok {
		t.Fatalf("expected ModifyContainer to report success")
	}

	expectedFolder := WorkPath(InstancesWord, "inst1-123")
	if !strings.Contains(capturedDir, "inst1-123") {
		t.Errorf("expected dir to reference the internal instance folder, got %q (expected roughly %q)", capturedDir, expectedFolder)
	}

	joined := strings.Join(capturedArgs, " ")
	if !strings.Contains(joined, "cp /mountedFolder/source.txt /mountedFolder/target.txt") {
		t.Errorf("expected argv to include source and target mounted paths, got %q", joined)
	}
	if !strings.Contains(joined, "busybox") {
		t.Errorf("expected argv to run busybox, got %q", joined)
	}
}

func TestModifyContainer_SuccessWithoutTarget(t *testing.T) {
	coreTestFixture(t)
	origCallVirtualizerDir := CallVirtualizerDir
	defer func() { CallVirtualizerDir = origCallVirtualizerDir }()

	Conf.Set(JoinKey(InstancesWord, "inst1", "name"), "inst1-123")

	var capturedArgs []string
	CallVirtualizerDir = func(dir string, args []string) error {
		capturedArgs = args
		return nil
	}

	ok := ModifyContainer("inst1", "rm", "toDelete.txt", "") == nil
	if !ok {
		t.Fatalf("expected ModifyContainer to report success")
	}

	joined := strings.Join(capturedArgs, " ")
	if !strings.Contains(joined, "rm /mountedFolder/toDelete.txt") {
		t.Errorf("expected argv for no-target case, got %q", joined)
	}
	if strings.Contains(joined, "/mountedFolder/ ") || strings.HasSuffix(joined, "/mountedFolder/") {
		t.Errorf("did not expect a dangling empty target path, got %q", joined)
	}
}

func TestModifyContainer_PropagatesFailure(t *testing.T) {
	coreTestFixture(t)
	origCallVirtualizerDir := CallVirtualizerDir
	defer func() { CallVirtualizerDir = origCallVirtualizerDir }()

	Conf.Set(JoinKey(InstancesWord, "inst1", "name"), "inst1-123")

	CallVirtualizerDir = func(dir string, args []string) error {
		return errStubFailed
	}

	ok := ModifyContainer("inst1", "cp", "source.txt", "target.txt") == nil
	if ok {
		t.Errorf("expected ModifyContainer to propagate a false result from CallVirtualizerDir")
	}
}

// TestModifyContainer_MultiWordCommandSplitsIntoSeparateArgv is the
// regression guard: InstanceRemove calls
// ModifyContainer(name, "rm -rf", "shared", "") to delete the shared/
// services folders, but CallVirtualizerDir execs argv directly (no shell),
// so a command string containing a space would be passed as ONE argv
// element - Docker would then try to exec a binary literally named "rm -rf"
// (space included) inside busybox and fail with "executable file not
// found in $PATH". ModifyContainer splits command on whitespace.
func TestModifyContainer_MultiWordCommandSplitsIntoSeparateArgv(t *testing.T) {
	coreTestFixture(t)
	origCallVirtualizerDir := CallVirtualizerDir
	defer func() { CallVirtualizerDir = origCallVirtualizerDir }()

	Conf.Set(JoinKey(InstancesWord, "inst1", "name"), "inst1-123")

	var capturedArgs []string
	CallVirtualizerDir = func(dir string, args []string) error {
		capturedArgs = args
		return nil
	}

	ok := ModifyContainer("inst1", "rm -rf", "shared", "") == nil
	if !ok {
		t.Fatalf("expected ModifyContainer to report success")
	}

	foundRm, foundFlag := false, false
	for _, a := range capturedArgs {
		if a == "rm -rf" {
			t.Fatalf("expected \"rm -rf\" to be split into separate argv elements, got it as one: %v", capturedArgs)
		}
		if a == "rm" {
			foundRm = true
		}
		if a == "-rf" {
			foundFlag = true
		}
	}
	if !foundRm || !foundFlag {
		t.Errorf("expected argv to contain \"rm\" and \"-rf\" as separate elements, got: %v", capturedArgs)
	}
}

// The "out of date" failure must carry the version comparison's error; it
// must not pass the outer `err`, which is nil on that path, or the message
// loses which version was found and which is required.
func TestConfirmVirtualizer_VersionTooLowSaysWhy(t *testing.T) {
	origExecCommand := ExecCommand
	defer func() { ExecCommand = origExecCommand }()
	ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		return []byte("Docker version 19.0.0, build abc123\n"), nil
	}
	err := ConfirmVirtualizer("20.10.10")
	if err == nil || !strings.Contains(err.Error(), "20.10.10") || !strings.Contains(err.Error(), "19.0.0") {
		t.Errorf("failure = %v, want it to name the found (19.0.0) and required (20.10.10) versions", err)
	}
}

// airgapPullFixture marks the installation air-gapped and stubs the local
// image check: present says whether helper images are "on this host".
func airgapPullFixture(t *testing.T, airgapped, present bool) {
	t.Helper()
	coreTestFixture(t)
	Conf.Set(JoinKey(StateWord, "airgap"), airgapped)
	origPresent := imagePresent
	t.Cleanup(func() { imagePresent = origPresent })
	imagePresent = func(string) bool { return present }
}

func TestAirgapPullPolicyRewritesImplicitPulls(t *testing.T) {
	airgapPullFixture(t, true, true)
	for _, tc := range []struct{ in, want string }{
		{"run --rm -v /i:/mountedFolder " + ImageBusybox + " rm -rf /mountedFolder/shared",
			"run --pull never --rm -v /i:/mountedFolder " + ImageBusybox + " rm -rf /mountedFolder/shared"},
		{"run --rm -v /r:/repo -e RESTIC_PASSWORD=x " + ImageRestic + " -r /repo snapshots",
			"run --pull never --rm -v /r:/repo -e RESTIC_PASSWORD=x " + ImageRestic + " -r /repo snapshots"},
		{"compose up --no-start", "compose up --pull never --no-start"},
		{"compose -f compose.yml -f compose.orc.yml up -d", "compose -f compose.yml -f compose.orc.yml up --pull never -d"},
		{"compose up -d db", "compose up --pull never -d db"},
		// unchanged: no implicit pull, or images `up` already needed
		{"compose run --rm --no-deps eln chemotion backup", "compose run --rm --no-deps eln chemotion backup"},
		{"compose down --timeout 120", "compose down --timeout 120"},
		{"save -o x.tar " + ImageBusybox, "save -o x.tar " + ImageBusybox},
		{"load -i x.tar", "load -i x.tar"},
		{"image inspect " + ImageBusybox, "image inspect " + ImageBusybox},
	} {
		got, err := airgapPullPolicy(strings.Fields(tc.in))
		if err != nil {
			t.Errorf("%q: unexpected error %v", tc.in, err)
			continue
		}
		if strings.Join(got, " ") != tc.want {
			t.Errorf("%q:\n got %q\nwant %q", tc.in, strings.Join(got, " "), tc.want)
		}
	}
}

func TestAirgapPullPolicyRefusesExplicitPulls(t *testing.T) {
	airgapPullFixture(t, true, true)
	for _, in := range []string{"pull " + ImageBusybox, "image pull " + ImageRestic, "compose pull", "compose -f x.yml pull"} {
		if _, err := airgapPullPolicy(strings.Fields(in)); err == nil || !strings.Contains(err.Error(), "air-gapped") {
			t.Errorf("%q: expected an air-gap refusal, got %v", in, err)
		}
	}
}

func TestAirgapPullPolicyNamesMissingHelperAndParcel(t *testing.T) {
	airgapPullFixture(t, true, false)
	_, err := airgapPullPolicy([]string{"run", "--rm", "-v", "/i:/m", ImageBusybox, "sh"})
	if err == nil {
		t.Fatal("expected a refusal for a helper image missing on an air-gapped host")
	}
	for _, want := range []string{ImageBusybox, "system maintain parcel export", "system maintain parcel import"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error should mention %q: %v", want, err)
		}
	}
}

func TestAirgapPullPolicyOffLeavesArgsAlone(t *testing.T) {
	airgapPullFixture(t, false, false)
	for _, in := range []string{"run --rm " + ImageBusybox + " true", "compose up -d", "compose pull", "pull " + ImageRestic} {
		got, err := airgapPullPolicy(strings.Fields(in))
		if err != nil || !reflect.DeepEqual(got, strings.Fields(in)) {
			t.Errorf("%q: got %q, %v; want it unchanged", in, got, err)
		}
	}
}

// Both virtualizer exec seams apply the policy. Dry-run stays on so a
// policy that failed to refuse could never reach a real docker.
func TestAirgapPullPolicyAppliedByBothExecSeams(t *testing.T) {
	airgapPullFixture(t, true, false)
	Conf.Set(JoinKey(StateWord, "dry-run"), true)

	if CallVirtualizerDir(WorkDir, []string{"run", "--rm", ImageBusybox, "true"}) == nil {
		t.Error("CallVirtualizerDir ran a missing helper image on an air-gapped host")
	}
	if _, err := ExecCommandDir("", nil, Virtualizer, "run", "--rm", ImageRestic, "-r", "/repo", "snapshots"); err == nil || !strings.Contains(err.Error(), ImageRestic) {
		t.Errorf("ExecCommandDir: expected a refusal naming %s, got %v", ImageRestic, err)
	}
	if CallVirtualizerDir(WorkDir, []string{"compose", "up", "-d"}) != nil {
		t.Error("compose up should go ahead (with --pull never)")
	}
	if CallVirtualizerDir(WorkDir, []string{"compose", "pull"}) == nil {
		t.Error("compose pull should be refused on an air-gapped host")
	}
}

// The override uses !reset/!override, which Docker Compose reads from 2.24.0
// on: an older one must be refused with a clear error.
func TestConfirmCompose(t *testing.T) {
	origExecCommand := ExecCommand
	t.Cleanup(func() { ExecCommand = origExecCommand })
	for _, c := range []struct {
		out     string
		fail    bool
		wantErr string // part of the error, "" when it must pass
	}{
		{out: "2.24.0\n"},
		{out: "v2.24.0\n"},
		{out: "2.29.1-desktop.1\n"},
		{out: "2.24.0-desktop.1\n"},
		{out: "v2.40.3"},
		{out: "2.23.3\n", wantErr: "2.23.3"},
		{out: "v2.20.2-desktop.1\n", wantErr: "2.20.2"},
		{out: "1.29.2\n", wantErr: "1.29.2"},
		{out: "not a version\n", wantErr: "not a version"},
		{out: "docker: 'compose' is not a docker command.", fail: true, wantErr: "docker compose"},
	} {
		var gotArgs []string
		ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
			gotArgs = append([]string{name}, args...)
			if c.fail {
				return []byte(c.out), errStubFailed
			}
			return []byte(c.out), nil
		}
		err := ConfirmCompose(MinimumCompose)
		if strings.Join(gotArgs, " ") != Virtualizer+" compose version --short" {
			t.Errorf("%q: ran %v", c.out, gotArgs)
		}
		switch {
		case c.wantErr == "" && err != nil:
			t.Errorf("%q: refused: %v", c.out, err)
		case c.wantErr != "" && err == nil:
			t.Errorf("%q: accepted, want it refused", c.out)
		case c.wantErr != "" && (!strings.Contains(err.Error(), c.wantErr) || !strings.Contains(err.Error(), MinimumCompose)):
			t.Errorf("%q: error %q, want it to name %q and the minimum %s", c.out, err, c.wantErr, MinimumCompose)
		}
	}
}

// The minimum is the Docker Engine's, read from the daemon
// (`docker version --format {{.Server.Version}}`), not the client's
// `docker --version`: the fixes it stands for (ports bound to loopback) are
// in the Engine, and a host's client and Engine can differ.
func TestConfirmVirtualizer_ChecksTheEngineVersion(t *testing.T) {
	origExecCommand := ExecCommand
	defer func() { ExecCommand = origExecCommand }()
	engine := "28.3.2"
	ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		if slices.Equal(args, engineServerVersionArgs) {
			return []byte(engine + "\n"), nil
		}
		return []byte("Docker version 29.0.0, build abc123\n"), nil
	}
	err := ConfirmVirtualizer(MinimumVirtualizer)
	if err == nil || !strings.Contains(err.Error(), "28.3.2") || !strings.Contains(err.Error(), MinimumVirtualizer) || !strings.Contains(err.Error(), "Engine") {
		t.Errorf("Engine 28.3.2: err = %v, want it to name the Engine, 28.3.2 and %s", err, MinimumVirtualizer)
	}
	engine = "28.3.3"
	if err := ConfirmVirtualizer(MinimumVirtualizer); err != nil {
		t.Errorf("Engine 28.3.3: %v", err)
	}
	engine = "29.4.2"
	if err := ConfirmVirtualizer(MinimumVirtualizer); err == nil {
		t.Error("Engine 29.4.2 (breaks msconvert) was accepted")
	}
}

// Without a reachable daemon the Engine's version can't be read; the
// client's version stands in for it, so an old installation is still
// refused and a current one isn't blocked by a stopped daemon.
func TestConfirmVirtualizer_FallsBackToTheClientVersion(t *testing.T) {
	origExecCommand := ExecCommand
	defer func() { ExecCommand = origExecCommand }()
	client := "Docker version 28.3.3, build abc123\n"
	ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		if slices.Equal(args, engineServerVersionArgs) {
			return []byte("Cannot connect to the Docker daemon"), ToError("exit status 1")
		}
		return []byte(client), nil
	}
	if err := ConfirmVirtualizer(MinimumVirtualizer); err != nil {
		t.Errorf("client 28.3.3, no daemon: %v", err)
	}
	client = "Docker version 27.5.1, build abc123\n"
	if err := ConfirmVirtualizer(MinimumVirtualizer); err == nil || !strings.Contains(err.Error(), "27.5.1") {
		t.Errorf("client 27.5.1, no daemon: err = %v", err)
	}
}

// An account outside the group `docker` is told how to get in; a daemon that
// is only stopped gets no such hint, and neither does another platform.
func TestConfirmVirtualizer_SaysWhatToDoWithoutPermission(t *testing.T) {
	origExecCommand, origOS := ExecCommand, hostOS
	t.Cleanup(func() { ExecCommand, hostOS = origExecCommand, origOS })
	const denied = "permission denied while trying to connect to the Docker daemon socket at unix:///var/run/docker.sock"
	for _, c := range []struct {
		name, os, answer string
		hint             bool
	}{
		{"no permission", "linux", denied, true},
		{"daemon stopped", "linux", "Cannot connect to the Docker daemon", false},
		{"another platform", "darwin", denied, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			path := initLogIn(t, "on")
			hostOS = c.os
			ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
				if slices.Equal(args, engineServerVersionArgs) {
					return []byte(c.answer), ToError("exit status 1")
				}
				return []byte("Docker version 28.3.3, build abc123\n"), nil
			}
			if err := ConfirmVirtualizer(MinimumVirtualizer); err != nil {
				t.Fatal(err)
			}
			ZLog.Info().Msg("end")
			if got := strings.Contains(strings.Join(writtenLines(t, path), "\n"), DockerPostinstallURL); got != c.hint {
				t.Errorf("hint given: %v, want %v", got, c.hint)
			}
		})
	}
}

func TestMinimumVirtualizerIs2833(t *testing.T) {
	if MinimumVirtualizer != "28.3.3" {
		t.Errorf("MinimumVirtualizer = %q, want 28.3.3 (CVE-2025-54388)", MinimumVirtualizer)
	}
}
