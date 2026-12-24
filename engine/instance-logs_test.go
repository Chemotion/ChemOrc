package engine

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// --- shared fixture helpers (prefixed logTest to avoid collisions with
// sibling _test.go files being added concurrently to this package) ---

// logTestFixture wires up WorkDir/Conf for a single instance called
// givenName -> internalName, restoring globals via t.Cleanup.
func logTestFixture(t *testing.T, givenName, internalName string) {
	t.Helper()
	coretest.CoreTestFixture(t)
	core.Conf.Set(core.JoinKey(core.InstancesWord, givenName, "name"), internalName)
}

// logTestStubExecCommand installs an ExecCommand stub dispatching on argv[0]
// ("ps" for the container listing used by GetServices, "logs" for actual log
// fetches keyed by the trailing container name arg) and restores the
// original on cleanup.
func logTestStubExecCommand(t *testing.T, psListing string, logsByContainer map[string]string) {
	t.Helper()
	origExecCommand := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = origExecCommand })
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		if len(args) == 0 {
			return nil, core.ToError("no args")
		}
		switch args[0] {
		case "ps":
			return []byte(psListing), nil
		case "logs":
			containerName := args[len(args)-1]
			if content, ok := logsByContainer[containerName]; ok {
				return []byte(content), nil
			}
			return []byte(""), nil
		default:
			return nil, core.ToError("unexpected command: %v", args)
		}
	}
}

// logTestCaptureStdout runs f while redirecting os.Stdout to a pipe and
// returns everything written to it.
func logTestCaptureStdout(t *testing.T, f func()) string {
	t.Helper()
	origStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("failed to create pipe: %v", err)
	}
	os.Stdout = w
	defer func() { os.Stdout = origStdout }()

	f()

	_ = w.Close()
	var buf bytes.Buffer
	_, _ = io.Copy(&buf, r)
	os.Stdout = origStdout
	return buf.String()
}

func TestLogArgs(t *testing.T) {
	tests := []struct {
		name string
		opts LogOptions
		want []string
	}{
		{
			name: "all zero values produce no flags",
			opts: LogOptions{},
			want: nil,
		},
		{
			name: "tail all is treated as unset",
			opts: LogOptions{Tail: "all"},
			want: nil,
		},
		{
			name: "tail number sets --tail",
			opts: LogOptions{Tail: "50"},
			want: []string{"--tail", "50"},
		},
		{
			name: "since sets --since",
			opts: LogOptions{Since: "2h"},
			want: []string{"--since", "2h"},
		},
		{
			name: "until sets --until",
			opts: LogOptions{Until: "2026-07-13T10:00:00"},
			want: []string{"--until", "2026-07-13T10:00:00"},
		},
		{
			name: "timestamps sets --timestamps flag",
			opts: LogOptions{Timestamps: true},
			want: []string{"--timestamps"},
		},
		{
			name: "all options combined preserve order tail/since/until/timestamps",
			opts: LogOptions{Tail: "100", Since: "1h", Until: "30m", Timestamps: true},
			want: []string{"--tail", "100", "--since", "1h", "--until", "30m", "--timestamps"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.opts.logArgs()
			if len(got) != len(tc.want) {
				t.Fatalf("logArgs() = %v, want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Errorf("logArgs()[%d] = %q, want %q", i, got[i], tc.want[i])
				}
			}
		})
	}
}

func TestGetServiceLogsOpts_InvalidInstanceName(t *testing.T) {
	coretest.CoreTestFixture(t)

	var err error
	if didFatal(func() { _, err = GetServiceLogsOpts("no-such-instance", "web", LogOptions{}) }) {
		t.Fatal("GetServiceLogsOpts of an unknown instance is fatal: it must be an error")
	}
	if err == nil {
		t.Errorf("expected GetServiceLogsOpts to fail for an unknown instance")
	}
}

func TestGetServiceLogsOpts_ServiceNotFound(t *testing.T) {
	logTestFixture(t, "inst1", "inst1-123")
	logTestStubExecCommand(t, "db\tdb1\n", nil)

	res, err := GetServiceLogsOpts("inst1", "web", LogOptions{})
	if err == nil {
		t.Fatalf("expected an error for a missing service, got result %q", res)
	}
	if err.Error() != "service not found" {
		t.Errorf("expected error %q, got %q", "service not found", err.Error())
	}
	if res != "" {
		t.Errorf("expected empty result on error, got %q", res)
	}
}

func TestGetServiceLogsOpts_SingleServiceSuccess(t *testing.T) {
	logTestFixture(t, "inst1", "inst1-123")
	logTestStubExecCommand(t, "web\tweb1\ndb\tdb1\n", map[string]string{
		"web1": "web log line 1\nweb log line 2\n",
	})

	res, err := GetServiceLogsOpts("inst1", "web", LogOptions{Tail: "50"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res != "web log line 1\nweb log line 2\n" {
		t.Errorf("unexpected log content: %q", res)
	}
}

func TestGetServiceLogsOpts_AllServices(t *testing.T) {
	logTestFixture(t, "inst1", "inst1-123")
	logTestStubExecCommand(t, "web\tweb1\ndb\tdb1\n", map[string]string{
		"web1": "web content",
		"db1":  "db content",
	})

	res, err := GetServiceLogsOpts("inst1", "all", LogOptions{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(res, "=== Service: web ===") || !strings.Contains(res, "web content") {
		t.Errorf("expected web section in aggregated output, got %q", res)
	}
	if !strings.Contains(res, "=== Service: db ===") || !strings.Contains(res, "db content") {
		t.Errorf("expected db section in aggregated output, got %q", res)
	}
}

func TestFollowServiceLogs_ServiceNotFound(t *testing.T) {
	logTestFixture(t, "inst1", "inst1-123")
	logTestStubExecCommand(t, "db\tdb1\n", nil)

	err := FollowServiceLogs(t.Context(), "inst1", "web", LogOptions{}, io.Discard)
	if err == nil {
		t.Fatalf("expected an error for a missing service")
	}
	if err.Error() != "service not found" {
		t.Errorf("expected error %q, got %q", "service not found", err.Error())
	}
}

func TestFollowServiceLogs_InvalidInstanceName(t *testing.T) {
	coretest.CoreTestFixture(t)

	var err error
	if didFatal(func() {
		err = FollowServiceLogs(t.Context(), "no-such-instance", "web", LogOptions{}, io.Discard)
	}) {
		t.Fatal("FollowServiceLogs of an unknown instance is fatal: it must be an error")
	}
	if err == nil {
		t.Errorf("expected FollowServiceLogs to fail for an unknown instance")
	}
}

func TestInstanceLog_PrintsLogsToStdout(t *testing.T) {
	logTestFixture(t, "inst1", "inst1-123")
	logTestStubExecCommand(t, "web\tweb1\n", map[string]string{
		"web1": "hello from web\n",
	})

	logOf := []string{"web"}
	out := logTestCaptureStdout(t, func() {
		if err := InstanceLog("inst1", nil, &logOf, false); err != nil {
			t.Error(err)
		}
	})

	if !strings.Contains(out, "hello from web") {
		t.Errorf("expected InstanceLog to print stubbed log content, got %q", out)
	}
}

func TestDumpInstanceLogs(t *testing.T) {
	logTestFixture(t, "inst1", "inst1-123")
	logTestStubExecCommand(t, "web\tweb1\ndb\tdb1\n", map[string]string{
		"web1": "web container log content",
		"db1":  "db container log content",
	})

	// Populate the exposed shared/log host directory with a file that should
	// be picked up and included in the dump under "eln/".
	logDir := core.JoinPath(core.WorkDir, core.InstancesWord, "inst1-123", "shared", "log")
	if err := core.MkdirAllDefault(logDir); err != nil {
		t.Fatalf("failed to create shared log dir: %v", err)
	}
	if err := core.WriteFileDefault(core.JoinPath(logDir, "app.log"), []byte("shared eln log content")); err != nil {
		t.Fatalf("failed to write shared log file: %v", err)
	}

	destFile := core.WorkPath("dump.tar.gz")
	if err := DumpInstanceLogs("inst1", destFile); err != nil {
		t.Fatalf("DumpInstanceLogs failed: %v", err)
	}

	f, err := os.Open(destFile)
	if err != nil {
		t.Fatalf("failed to open dump archive: %v", err)
	}
	defer f.Close()

	gr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("failed to open gzip reader: %v", err)
	}
	defer gr.Close()

	tr := tar.NewReader(gr)
	contents := map[string]string{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("failed reading tar entry: %v", err)
		}
		var buf bytes.Buffer
		if _, err := io.Copy(&buf, tr); err != nil {
			t.Fatalf("failed reading tar entry content for %s: %v", hdr.Name, err)
		}
		contents[hdr.Name] = buf.String()
	}

	wantEntries := map[string]string{
		"containers/web.container.log": "web container log content",
		"containers/db.container.log":  "db container log content",
		"eln/app.log":                  "shared eln log content",
	}
	for name, want := range wantEntries {
		got, ok := contents[name]
		if !ok {
			t.Errorf("expected tar entry %q to be present; got entries: %v", name, keysOfLogTestMap(contents))
			continue
		}
		if got != want {
			t.Errorf("tar entry %q content = %q, want %q", name, got, want)
		}
	}
	if len(contents) != len(wantEntries) {
		t.Errorf("expected exactly %d tar entries, got %d: %v", len(wantEntries), len(contents), keysOfLogTestMap(contents))
	}
}

// Issue #57: the dump carries chemOrc's own log and its rotated files, the
// dump file is 0600 (the log may name other instances), and the log is left
// as it was.
func TestDumpInstanceLogsIncludesChemOrcLog(t *testing.T) {
	logTestFixture(t, "inst1", "inst1-123")
	logTestStubExecCommand(t, "web\tweb1\n", nil)
	logs := map[string]string{
		core.LogFilename:                "current line\n",
		core.LogFilename + ".1":         "rotated one\n",
		core.LogFilename + ".2.gz":      "rotated two, as it lies on disk\n",
		core.LogWarnFilename:            "warn line\n",
		core.LogFilename + ".31":        "past the keep count\n",
		core.LogLockFilename:            "",
		core.LogFilename + ".1.tmp":     "half-filtered\n",
		core.LogFilename + ".unrelated": "no\n",
	}
	_ = os.MkdirAll(core.WorkPath(core.LogFolder), core.LogFolderMode)
	for name, content := range logs {
		if err := os.WriteFile(core.LogPath(name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	destFile := core.WorkPath("dump.tar.gz")
	if err := DumpInstanceLogs("inst1", destFile); err != nil {
		t.Fatalf("DumpInstanceLogs failed: %v", err)
	}
	contents := logTestReadDump(t, destFile)
	for _, name := range []string{core.LogFilename, core.LogFilename + ".1", core.LogFilename + ".2.gz", core.LogWarnFilename} {
		if got := contents["chemorc/"+name]; got != logs[name] {
			t.Errorf("tar entry chemorc/%s = %q, want %q (entries %v)", name, got, logs[name], keysOfLogTestMap(contents))
		}
	}
	for _, name := range []string{core.LogFilename + ".31", core.LogLockFilename, core.LogFilename + ".1.tmp", core.LogFilename + ".unrelated"} {
		if _, ok := contents["chemorc/"+name]; ok {
			t.Errorf("tar entry chemorc/%s should not be in the dump", name)
		}
	}
	if data, _ := os.ReadFile(core.LogPath(core.LogFilename)); string(data) != logs[core.LogFilename] {
		t.Errorf("chem_orc.log changed by the dump: %q", data)
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(destFile); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("dump file mode = %v (%v), want 0600", info.Mode().Perm(), err)
		}
	}
}

// The dump reads chem_orc.log under chem_orc.log.lock, so it never copies a
// file another process is rotating.
func TestDumpInstanceLogsWaitsForLogLock(t *testing.T) {
	logTestFixture(t, "inst1", "inst1-123")
	logTestStubExecCommand(t, "web\tweb1\n", nil)
	_ = os.MkdirAll(core.WorkPath(core.LogFolder), core.LogFolderMode)
	if err := os.WriteFile(core.LogPath(core.LogFilename), []byte("before\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	lock, err := os.OpenFile(core.LogPath(core.LogLockFilename), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := core.LockFileBlocking(lock); err != nil {
		t.Fatal(err)
	}
	destFile := core.WorkPath("dump.tar.gz")
	done := make(chan error, 1)
	go func() { done <- DumpInstanceLogs("inst1", destFile) }()
	select {
	case err := <-done:
		_ = core.UnlockFile(lock)
		t.Fatalf("dump finished while chem_orc.log.lock was held (err %v)", err)
	case <-time.After(300 * time.Millisecond):
	}
	// a write that completes while the lock is held is in the dump
	if f, err := os.OpenFile(core.LogPath(core.LogFilename), os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		_, _ = f.WriteString("after\n")
		f.Close()
	}
	_ = core.UnlockFile(lock)
	if err := <-done; err != nil {
		t.Fatalf("DumpInstanceLogs failed: %v", err)
	}
	if got := logTestReadDump(t, destFile)["chemorc/"+core.LogFilename]; got != "before\nafter\n" {
		t.Errorf("chem_orc.log in dump = %q, want both lines", got)
	}
}

func logTestReadDump(t *testing.T, path string) map[string]string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gr)
	contents := map[string]string{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		_, _ = io.Copy(&buf, tr)
		contents[hdr.Name] = buf.String()
	}
	return contents
}

func keysOfLogTestMap(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

// A container is found by its labels, not by the name Compose usually gives
// it; only a service with no container falls back to that name.
func TestLogContainer(t *testing.T) {
	logTestFixture(t, "inst1", "inst1-123")
	logTestStubExecCommand(t, "web\tabc123\n", nil)
	if got := logContainer("inst1", "web"); got != "abc123" {
		t.Errorf("a labelled container: %q", got)
	}
	if got := logContainer("inst1", "db"); got != "inst1-123-db-1" {
		t.Errorf("no container: %q", got)
	}
}
