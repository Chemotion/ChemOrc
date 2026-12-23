//go:build !windows

package core

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fakeFailingDocker puts a `docker` on PATH that prints and exits 3; no real
// Docker is involved.
func fakeFailingDocker(t *testing.T) {
	t.Helper()
	bin := t.TempDir()
	fake := "#!/bin/sh\necho \"pulling eln\"\necho \"DB_PASSWORD=hunter2 no space left on device\" >&2\nexit 3\n"
	if err := os.WriteFile(filepath.Join(bin, Virtualizer), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// A failed docker command is logged as data: the command, its exit code and
// the end of its output (redacted) in the error object, not in the message.
func TestFailedDockerCommandLogsAnOpError(t *testing.T) {
	coreTestFixture(t)
	fakeFailingDocker(t)
	Conf.Set(JoinKey(StateWord, "quiet"), true)
	buf, notified := captureLog(t)

	dir := filepath.Join(t.TempDir(), InstancesWord, "stg3b-1234")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if CallVirtualizerDir(dir, []string{"compose", "-f", ComposeFilename, "up", "-d"}) == nil {
		t.Fatal("the failing fake docker reported success")
	}
	var failure map[string]any
	for _, line := range logLines(t, buf) {
		if line["level"] == "warn" {
			failure = line
		}
	}
	field, ok := failure["error"].(map[string]any)
	if !ok {
		t.Fatalf("no warn line with an error object:\n%s", buf)
	}
	if field["op"] != "docker compose up" || field["exit_code"] != float64(3) || field["instance"] != "stg3b-1234" {
		t.Errorf("error object = %v", field)
	}
	if out, _ := field["output"].(string); !strings.Contains(out, "no space left on device") || strings.Contains(out, "hunter2") {
		t.Errorf("output = %q, want the redacted end of the output", out)
	}
	if strings.Contains(ToSprintf("%v", failure["message"]), "exit status") {
		t.Errorf("the error is in the message: %v", failure["message"])
	}
	if len(*notified) == 0 || !strings.Contains((*notified)[len(*notified)-1], "exit status 3") {
		t.Errorf("the interface was not told why: %v", *notified)
	}

	_, err := ExecCommandDir(dir, nil, Virtualizer, "volume", "rm", "stg3b_data")
	if opErr, ok := errors.AsType[*OpError](err); !ok || opErr.Op != "docker volume rm" || opErr.ExitCode != 3 {
		t.Errorf("ExecCommandDir returned %#v, want an OpError", err)
	}
}

func TestCommandOpNamesTheSubcommand(t *testing.T) {
	for args, want := range map[string]string{
		"compose -f compose.yml -f compose.orc.yml up -d": "docker compose up",
		"compose --project-name x ps":                     "docker compose ps",
		"run --rm -v a:/b busybox ls":                     "docker run",
		"image inspect --format {{.Id}} busybox":          "docker image inspect",
		"--version":                                       "docker --version",
		"volume rm x":                                     "docker volume rm",
	} {
		if got := CommandOp(Virtualizer, strings.Fields(args)); got != want {
			t.Errorf("commandOp(%q) = %q, want %q", args, got, want)
		}
	}
	if !isReadOnly("docker compose ps") || !isReadOnly("docker --version") || isReadOnly("docker compose up") {
		t.Error("isReadOnly misclassifies")
	}
}

// fakeVirtualizerOnPath puts a stand-in `docker` script first on PATH (no
// real Docker is run): it logs every argv it gets to the returned file and
// answers the version probes with the given lines.
func fakeVirtualizerOnPath(t *testing.T, engine, compose string) (calls string) {
	t.Helper()
	dir := t.TempDir()
	calls = filepath.Join(dir, "calls.log")
	script := "#!/bin/sh\n" +
		"echo \"$*\" >> \"" + calls + "\"\n" +
		"case \"$*\" in\n" +
		"  --version) echo '" + engine + "' ;;\n" +
		"  'info --format {{.OperatingSystem}} {{.SecurityOptions}}') echo 'Ubuntu 24.04 [name=rootless]' ;;\n" +
		"  'compose version --short') echo '" + compose + "' ;;\n" +
		"  'version --format {{.Server.Version}}') echo '" + strings.TrimSuffix(strings.Fields(strings.TrimPrefix(engine, "Docker version "))[0], ",") + "' ;;\n" +
		"esac\n"
	if err := os.WriteFile(filepath.Join(dir, Virtualizer), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return calls
}

func readCalls(t *testing.T, calls string) []string {
	t.Helper()
	b, err := os.ReadFile(calls)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

// Under --dry-run the exec seam answers with a placeholder instead of
// running the command. The read-only engine-version probe must still run for
// real: a dry run failed on "cannot read a version in "accepting
// connections"". Anything else is still not run.
func TestDryRunRunsTheEngineVersionProbe(t *testing.T) {
	coreTestFixture(t)
	Conf.Set(JoinKey(StateWord, "dry-run"), true)
	calls := fakeVirtualizerOnPath(t, "Docker version 28.3.3, build abc123", "2.29.1")

	if err := ConfirmVirtualizer(MinimumVirtualizer); err != nil {
		t.Fatalf("ConfirmVirtualizer failed under --dry-run: %v", err)
	}
	if _, err := ExecCommand(nil, Virtualizer, "volume", "rm", "something"); err != nil {
		t.Fatal(err)
	}
	if got := readCalls(t, calls); !slices.Equal(got, []string{"--version", "version --format {{.Server.Version}}"}) {
		t.Errorf("ran %q under --dry-run, want only the version probes", got)
	}
}

// The compose version probe runs for real under --dry-run too.
func TestDryRunRunsTheComposeVersionProbe(t *testing.T) {
	coreTestFixture(t)
	Conf.Set(JoinKey(StateWord, "dry-run"), true)
	calls := fakeVirtualizerOnPath(t, "Docker version 28.3.3, build abc123", "2.29.1")

	if err := ConfirmCompose(MinimumCompose); err != nil {
		t.Fatalf("ConfirmCompose failed under --dry-run: %v", err)
	}
	if got := readCalls(t, calls); len(got) != 1 || got[0] != "compose version --short" {
		t.Errorf("ran %q under --dry-run, want only the compose version probe", got)
	}
}

// A dry run shows the real Docker mode; another `docker info` isn't run.
func TestDryRunAsksForTheDockerMode(t *testing.T) {
	coreTestFixture(t)
	Conf.Set(JoinKey(StateWord, "dry-run"), true)
	origOS := hostOS
	t.Cleanup(func() { hostOS = origOS })
	hostOS = "linux"
	calls := fakeVirtualizerOnPath(t, "Docker version 28.3.3, build abc123", "2.29.1")

	if got := EngineKind(); got != DockerRootless {
		t.Errorf("EngineKind under --dry-run = %v, want %v", got, DockerRootless)
	}
	if _, err := ExecCommand(nil, Virtualizer, "info", "--format", "{{json .}}"); err != nil {
		t.Fatal(err)
	}
	if got := readCalls(t, calls); len(got) != 1 {
		t.Errorf("ran %q under --dry-run, want only the question for the mode", got)
	}
}
