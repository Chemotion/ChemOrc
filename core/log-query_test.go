package core

import (
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
)

func logLine(ts, level, msg string, extra string) string {
	if extra != "" {
		extra = "," + extra
	}
	return `{"level":"` + level + `","time":"` + ts + `","message":"` + msg + `"` + extra + "}\n"
}

// queryFixture lays out a log: an old compressed file, a plain one, the live
// file, and a warn file reaching back further than all of them.
func queryFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	orig := WorkDir
	t.Cleanup(func() { WorkDir = orig })
	WorkDir = dir
	dir = filepath.Join(dir, LogFolder)
	if err := os.MkdirAll(dir, LogFolderMode); err != nil {
		t.Fatal(err)
	}
	gz := func(name, text string) {
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		zw := gzip.NewWriter(f)
		_, _ = zw.Write([]byte(text))
		_ = zw.Close()
		_ = f.Close()
	}
	plain := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gz(LogFilename+".1.gz", logLine("2026-12-01T10:00:00Z", "info", "old info", `"run":"r1","op":"aa11","instance":"main"`)+
		logLine("2026-12-01T10:00:05Z", "warn", "old warn", `"run":"r1","op":"aa11","instance":"main"`))
	plain(LogFilename, logLine("2026-12-05T10:00:00Z", "info", "new info", `"run":"r2","op":"bb22","parent_op":"cc33","instance":"other"`)+
		"not json at all\n"+
		logLine("2026-12-05T10:00:01Z", "error", "new error", `"run":"r2","op":"bb22","error":"boom"`)+
		logLine("2026-12-05T10:00:02Z", "debug", "new debug", `"run":"r2"`))
	plain(LogWarnFilename, logLine("2026-11-20T10:00:00Z", "error", "ancient error", `"run":"r0"`)+
		logLine("2026-12-05T10:00:01Z", "error", "new error", `"run":"r2","op":"bb22","error":"boom"`))
	return dir
}

func queryMessages(t *testing.T, f LogFilter) string {
	t.Helper()
	var got []string
	if err := ReadLog(f, func(e LogEntry) error { got = append(got, e.Message); return nil }); err != nil {
		t.Fatal(err)
	}
	return strings.Join(got, "|")
}

func TestReadLogMergesTheFamilyOldestFirstWithoutDuplicates(t *testing.T) {
	queryFixture(t)
	// the warn file's "new error" is in the live file too: shown once; its
	// "ancient error" predates the full log and comes first
	want := "ancient error|old info|old warn|new info|new error|new debug"
	if got := queryMessages(t, LogFilter{}); got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
}

func TestReadLogFilters(t *testing.T) {
	queryFixture(t)
	warn := LogFilter{MinLevel: zerolog.WarnLevel, LevelSet: true}
	cases := []struct {
		name string
		f    LogFilter
		want string
	}{
		{"run", LogFilter{Run: "r1"}, "old info|old warn"},
		{"op", LogFilter{Op: "bb22"}, "new info|new error"},
		{"op by its parent", LogFilter{Op: "cc33"}, "new info"},
		{"reference form", LogFilter{Op: "r2/bb22"}, "new info|new error"},
		{"reference of another run", LogFilter{Run: "r1", Op: "r2/bb22"}, ""},
		{"instance", LogFilter{Instance: "main"}, "old info|old warn"},
		{"level", warn, "ancient error|old warn|new error"},
		{"since", LogFilter{Since: time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)}, "new info|new error|new debug"},
		{"nothing", LogFilter{Run: "nobody"}, ""},
	}
	for _, c := range cases {
		if got := queryMessages(t, c.f); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestLastLogEntriesKeepsTheNewest(t *testing.T) {
	queryFixture(t)
	entries, truncated, err := LastLogEntries(LogFilter{}, 2)
	if err != nil || !truncated || len(entries) != 2 || entries[1].Message != "new debug" || entries[0].Message != "new error" {
		t.Errorf("entries %v truncated %v err %v", entries, truncated, err)
	}
}

func TestReadLogWithoutAnyLogIsEmpty(t *testing.T) {
	orig := WorkDir
	t.Cleanup(func() { WorkDir = orig })
	WorkDir = t.TempDir()
	if got := queryMessages(t, LogFilter{}); got != "" {
		t.Errorf("got %q", got)
	}
}

func TestParseLogSince(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	for in, want := range map[string]time.Time{
		"90m":                  now.Add(-90 * time.Minute),
		"2h":                   now.Add(-2 * time.Hour),
		"3d":                   now.AddDate(0, 0, -3),
		"2026-12-01T10:00:00Z": time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
		"2026-12-01 10:30":     time.Date(2026, 12, 1, 10, 30, 0, 0, time.UTC),
		"2026-12-01":           time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
	} {
		if got, err := ParseLogSince(in, now); err != nil || !got.Equal(want) {
			t.Errorf("%q = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "yesterday", "-2h", "12"} {
		if _, err := ParseLogSince(bad, now); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestParseLogLevelAndFormat(t *testing.T) {
	if level, err := ParseLogLevel("WARN"); err != nil || level != zerolog.WarnLevel {
		t.Errorf("warn: %v %v", level, err)
	}
	if _, err := ParseLogLevel("loud"); err == nil {
		t.Error("loud accepted")
	}
	entry, ok := ParseLogLine([]byte(logLine("2026-12-05T10:00:01Z", "error", "it failed", `"run":"r2","op":"bb22","error":"boom now","duration_ms":12`)))
	if !ok {
		t.Fatal("line not parsed")
	}
	got := FormatLogEntry(entry)
	for _, want := range []string{"ERR it failed", "duration_ms=12", `error="boom now"`, "op=bb22", "run=r2"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q lacks %q", got, want)
		}
	}
	if _, ok := ParseLogLine([]byte("plain text\n")); ok {
		t.Error("a non-JSON line was parsed")
	}
}

func TestParseLogSinceRefusesAbsurdDays(t *testing.T) {
	for _, v := range []string{"99999999999999999999d", "400000d"} {
		if _, err := ParseLogSince(v, time.Now()); err == nil {
			t.Errorf("%q accepted", v)
		}
	}
}

// An empty or damaged oldest file of the full log hides no warning.
func TestReadLogPassesOverAPartWithoutLines(t *testing.T) {
	dir := queryFixture(t)
	if err := os.WriteFile(filepath.Join(dir, LogFilename+".1.gz"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var got []string
	if err := ReadLog(LogFilter{}, func(e LogEntry) error { got = append(got, e.Message); return nil }); err != nil {
		t.Logf("the damaged part: %v", err)
	}
	if text := strings.Join(got, "|"); !strings.HasPrefix(text, "ancient error") || !strings.Contains(text, "new error") {
		t.Errorf("got %s", text)
	}
}
