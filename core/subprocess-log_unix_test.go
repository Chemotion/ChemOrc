//go:build !windows

package core

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
)

// With -q, what a
// docker command prints goes to chem_orc.log, a JSON entry per line, and
// nothing reaches the terminal.
func TestCallVirtualizerDirQuietSendsOutputToTheLog(t *testing.T) {
	coreTestFixture(t)
	bin := t.TempDir()
	fake := "#!/bin/sh\necho \"out line 1\"\necho \"err line\" >&2\nprintf 'no newline'\n"
	if err := os.WriteFile(filepath.Join(bin, Virtualizer), []byte(fake), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	var logBuf bytes.Buffer
	origZLog, origZBoth := ZLog, ZBoth
	ZLog = zerolog.New(&logBuf)
	ZBoth = ZLog
	t.Cleanup(func() { ZLog, ZBoth = origZLog, origZBoth })

	run := func(quiet bool) string {
		t.Helper()
		Conf.Set(JoinKey(StateWord, "quiet"), quiet)
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		origOut, origErr := os.Stdout, os.Stderr
		os.Stdout, os.Stderr = w, w
		ok := CallVirtualizerDir(t.TempDir(), []string{"compose", "up", "-d"}) == nil
		os.Stdout, os.Stderr = origOut, origErr
		_ = w.Close()
		terminal, _ := io.ReadAll(r)
		if !ok {
			t.Fatalf("the fake %s failed", Virtualizer)
		}
		return string(terminal)
	}

	if terminal := run(true); terminal != "" {
		t.Errorf("quiet mode printed to the terminal: %q", terminal)
	}
	log := logBuf.String()
	for _, want := range []string{`"message":"out line 1"`, `"message":"err line"`, `"message":"no newline"`, `"stream":"stderr"`, `"subprocess":"docker compose up"`} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %s:\n%s", want, log)
		}
	}

	logBuf.Reset()
	if terminal := run(false); !strings.Contains(terminal, "out line 1") || !strings.Contains(terminal, "err line") {
		t.Errorf("without -q the output must reach the terminal, got %q", terminal)
	}
	if strings.Contains(logBuf.String(), "out line 1") {
		t.Errorf("without -q the output is not copied into the log line by line:\n%s", logBuf.String())
	}
}
