package core

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
)

func readLog(t *testing.T, path string) string {
	t.Helper()
	// a rotated file is compressed: name it with or without .gz
	if _, err := os.Stat(path); err != nil && !strings.HasSuffix(path, LogGzipSuffix) {
		path += LogGzipSuffix
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	if strings.HasSuffix(path, LogGzipSuffix) {
		zr, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("%s is not gzip: %v", path, err)
		}
		if data, err = io.ReadAll(zr); err != nil {
			t.Fatalf("decompressing %s: %v", path, err)
		}
	}
	return string(data)
}

func openTestLog(t *testing.T, path string, maxBytes int64, keep int) *rotatingLogWriter {
	t.Helper()
	w, err := openRotatingLog(path, maxBytes, keep, nil)
	if err != nil {
		t.Fatalf("openRotatingLog: %v", err)
	}
	t.Cleanup(func() { _ = w.Close() })
	return w
}

func TestRotatingLogShiftsNamesAndKeepsTheCount(t *testing.T) {
	path := filepath.Join(t.TempDir(), LogFilename)
	w := openTestLog(t, path, 100, 3)
	// each line is 60 bytes: one per file
	line := func(n int) []byte { return []byte(fmt.Sprintf("%-59s\n", "line "+strconv.Itoa(n))) }
	for n := 1; n <= 6; n++ {
		w.Write(line(n))
	}
	if got := readLog(t, path); got != string(line(6)) {
		t.Errorf("current file = %q, want line 6", got)
	}
	for n, want := range map[int]int{1: 5, 2: 4, 3: 3} {
		if got := readLog(t, fmt.Sprintf("%s.%d", path, n)); got != string(line(want)) {
			t.Errorf(".%d = %q, want line %d", n, got, want)
		}
	}
	for _, name := range []string{path + ".4", path + ".4.gz", path + ".1"} {
		if _, err := os.Stat(name); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s exists (err %v): past the keep count of 3, or not compressed", name, err)
		}
	}
}

func TestRotatingLogDropsTraceLinesFromTheRotatedFileOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), LogFilename)
	w := openTestLog(t, path, 400, LogKeepRotated)
	logger := zerolog.New(w).Level(zerolog.TraceLevel)
	logger.Trace().Msg("poll")
	logger.Debug().Msg("prompt")
	logger.Info().Str("action", "on").Msg("start")
	logger.Trace().Msg("poll again")
	logger.Warn().Msg("careful")
	logger.Error().Msg("failed")
	before := readLog(t, path)
	logger.Info().Msg(strings.Repeat("x", 300)) // crosses the limit

	rotated := readLog(t, path+".1")
	if strings.Contains(rotated, `"level":"trace"`) {
		t.Errorf("trace lines kept in .1:\n%s", rotated)
	}
	var want strings.Builder
	for _, l := range strings.SplitAfter(before, "\n") {
		if !strings.Contains(l, `"level":"trace"`) {
			want.WriteString(l)
		}
	}
	if rotated != want.String() {
		t.Errorf(".1 changed other lines:\ngot  %q\nwant %q", rotated, want.String())
	}
	if !strings.Contains(readLog(t, path), strings.Repeat("x", 300)) {
		t.Error("the line that crossed the limit is not in the new file")
	}
}

func TestRotatingLogIsOwnerOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no Unix permissions on Windows")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, LogFilename)
	openTestLog(t, path, LogMaxBytes, LogKeepRotated)
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("new log mode = %v, want 0600", info.Mode().Perm())
	}
	old := filepath.Join(dir, "old", LogFilename)
	_ = os.MkdirAll(filepath.Dir(old), 0o755)
	if err := os.WriteFile(old, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	openTestLog(t, old, LogMaxBytes, LogKeepRotated)
	if info, _ := os.Stat(old); info.Mode().Perm() != 0o600 {
		t.Errorf("existing 0644 log mode = %v, want tightened to 0600", info.Mode().Perm())
	}
}

func TestRotatingLogRotatesAtOpenWhenAlreadyOverTheLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), LogFilename)
	if err := os.WriteFile(path, []byte(strings.Repeat("y", 200)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := openTestLog(t, path, 100, 3)
	w.Write([]byte("fresh\n"))
	if got := readLog(t, path); got != "fresh\n" {
		t.Errorf("current file = %q, want only the new line", got)
	}
	if !strings.HasPrefix(readLog(t, path+".1"), "yyy") {
		t.Error("the oversized file was not rotated to .1")
	}
}

func TestRotatingLogFollowsARotationByAnotherWriter(t *testing.T) {
	path := filepath.Join(t.TempDir(), LogFilename)
	gui := openTestLog(t, path, 100, 3) // e.g. the long-running GUI server
	cli := openTestLog(t, path, 100, 3) // a CLI run, separate fd
	gui.Write([]byte("gui 1\n"))
	cli.Write([]byte(strings.Repeat("c", 98) + "\n")) // cli rotates
	gui.Write([]byte("gui 2\n"))
	if got := readLog(t, path); !strings.Contains(got, "gui 2") {
		t.Errorf("gui kept writing to the rotated file; current = %q", got)
	}
	if got := readLog(t, path+".1"); strings.Contains(got, "gui 2") {
		t.Errorf("gui 2 landed in .1: %q", got)
	}
}

func TestRotatingLogKeepsWritingWhenRenameFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), LogFilename)
	orig := renameFile
	t.Cleanup(func() { renameFile = orig })
	renameFile = func(_, _ string) error { return errors.New("the process cannot access the file") }
	var warnings int
	w, err := openRotatingLog(path, 50, 3, func(error) { warnings++ })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	for n := range 5 {
		if _, err := w.Write([]byte(fmt.Sprintf("%-29d\n", n))); err != nil {
			t.Fatalf("write reported an error: %v", err)
		}
	}
	if got := strings.Count(readLog(t, path), "\n"); got != 5 {
		t.Errorf("%d lines in the log, want all 5 kept", got)
	}
	if warnings != 1 {
		t.Errorf("%d warnings, want exactly one per process", warnings)
	}

	// the next start retries
	renameFile = orig
	w2 := openTestLog(t, path, 50, 3)
	w2.Write([]byte("after\n"))
	if got := readLog(t, path); got != "after\n" {
		t.Errorf("rotation not retried at the next start; current = %q", got)
	}
}

// A rotation that failed once is tried again in the same process after a
// while, not given up for good.
func TestRotatingLogRetriesAfterARenameFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), LogFilename)
	origRename, origNow := renameFile, logNow
	t.Cleanup(func() { renameFile, logNow = origRename, origNow })
	now := time.Now()
	logNow = func() time.Time { return now }
	renameFile = func(_, _ string) error { return errors.New("the process cannot access the file") }
	w := openTestLog(t, path, 50, 3)
	for n := range 3 {
		w.Write([]byte(fmt.Sprintf("%-29d\n", n)))
	}
	renameFile = origRename
	w.Write([]byte(fmt.Sprintf("%-29d\n", 3)))
	if _, err := os.Stat(path + ".1.gz"); err == nil {
		t.Fatal("rotated again before the retry time")
	}
	now = now.Add(LogRotateRetry + time.Second)
	w.Write([]byte(fmt.Sprintf("%-29d\n", 4)))
	if _, err := os.Stat(path + ".1.gz"); err != nil {
		t.Errorf("no rotation after the retry time: %v", err)
	}
}

// TestRotatingLogHelperProcess is run as a separate process by
// TestRotatingLogTwoProcesses; it does nothing in a normal test run.
func TestRotatingLogHelperProcess(t *testing.T) {
	path := os.Getenv("CHEMORC_TEST_LOG_PATH")
	if path == "" {
		t.Skip("helper process only")
	}
	w, err := openRotatingLog(path, 2000, 50, nil)
	if err != nil {
		t.Fatal(err)
	}
	name := os.Getenv("CHEMORC_TEST_LOG_NAME")
	for n := range 200 {
		w.Write([]byte(fmt.Sprintf("%s %03d %s\n", name, n, strings.Repeat("-", 40))))
	}
}

func TestRotatingLogTwoProcesses(t *testing.T) {
	path := filepath.Join(t.TempDir(), LogFilename)
	var cmds []*exec.Cmd
	for _, name := range []string{"alpha", "beta"} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestRotatingLogHelperProcess$", "-test.count=1")
		cmd.Env = append(os.Environ(), "CHEMORC_TEST_LOG_PATH="+path, "CHEMORC_TEST_LOG_NAME="+name)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		cmds = append(cmds, cmd)
	}
	for _, cmd := range cmds {
		if err := cmd.Wait(); err != nil {
			t.Fatalf("helper process failed: %v", err)
		}
	}
	var all strings.Builder
	files, _ := filepath.Glob(path + "*")
	for _, f := range files {
		if strings.HasSuffix(f, ".lock") {
			continue
		}
		all.WriteString(readLog(t, f))
	}
	for _, name := range []string{"alpha", "beta"} {
		for n := range 200 {
			if line := fmt.Sprintf("%s %03d ", name, n); !strings.Contains(all.String(), line) {
				t.Errorf("line %q lost", line)
			}
		}
	}
	for _, f := range files {
		if info, _ := os.Stat(f); !strings.HasSuffix(f, ".lock") && info.Size() > 2000+100 {
			t.Errorf("%s is %d bytes, over the limit", f, info.Size())
		}
	}
}

func TestRotatingLogDoesNotRecreateADeletedLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), LogFilename)
	w := openTestLog(t, path, 100, 3)
	w.Write([]byte("before uninstall\n"))
	if err := os.Remove(path); err != nil {
		t.Skipf("cannot delete an open file here: %v", err)
	}
	w.Write([]byte("after uninstall\n"))
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the deleted log was created again (err %v)", err)
	}
}

// Writers that start together on a log over the limit rotate it once: the one
// that comes second finds the fresh file and leaves it.
func TestRotatingLogConcurrentStartRotatesOnce(t *testing.T) {
	for round := range 20 {
		path := filepath.Join(t.TempDir(), LogFilename)
		if err := os.WriteFile(path, []byte(strings.Repeat("y", 200)+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		start := make(chan struct{})
		done := make(chan *rotatingLogWriter, 8)
		for range 8 {
			go func() {
				<-start
				w, err := openRotatingLog(path, 100, 5, nil)
				if err != nil {
					t.Error(err)
				}
				done <- w
			}()
		}
		close(start)
		for range 8 {
			if w := <-done; w != nil {
				_ = w.Close()
			}
		}
		for _, name := range []string{path + ".2", path + ".2" + LogGzipSuffix} {
			if _, err := os.Stat(name); err == nil {
				t.Fatalf("round %d: %s exists: the log was rotated more than once", round, filepath.Base(name))
			}
		}
	}
}

// A file that could not be reopened after a rotation is not kept as the
// writer's file: it is closed.
func TestRotatingLogDropsTheFileWhenReopenFails(t *testing.T) {
	if os.Geteuid() == 0 || runtime.GOOS == "windows" {
		t.Skip("needs a directory the user can't write to")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, LogFilename)
	w := openTestLog(t, path, 100, 3)
	w.Write([]byte(strings.Repeat("a", 90) + "\n"))
	orig := renameFile
	t.Cleanup(func() { renameFile = orig; _ = os.Chmod(dir, 0o700) })
	renameFile = func(from, to string) error {
		err := orig(from, to)
		if from == path {
			// the new file can't be created once the old one is moved
			_ = os.Chmod(dir, 0o500)
		}
		return err
	}
	w.Write([]byte(strings.Repeat("b", 90) + "\n")) // rotates, then can't create the new file
	if w.file != nil {
		t.Error("the writer still holds the closed file after a failed reopen")
	}
}

// A log folder whose mode can't be set does not stop a writer that has no
// one to warn.
func TestRotatingLogWithoutWarnSurvivesAFolderMode(t *testing.T) {
	orig := chmodLogFolder
	t.Cleanup(func() { chmodLogFolder = orig })
	chmodLogFolder = func(string, os.FileMode) error { return os.ErrPermission }
	w, err := openRotatingLog(filepath.Join(t.TempDir(), "logs", "x.log"), 100, 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
}
