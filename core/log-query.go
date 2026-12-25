package core

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog"
)

// LogFilter picks lines out of chem_orc.log and its family (OpenLogParts).
// An empty field matches everything.
type LogFilter struct {
	// Run is a run id (the first part of a reference "<run>/<op>").
	Run string
	// Op matches the line's `op` or `parent_op`; "<run>/<op>", as quoted in
	// an error message, also sets Run.
	Op       string
	Instance string
	// MinLevel is the lowest level shown; LevelSet false shows every level.
	MinLevel zerolog.Level
	LevelSet bool
	// Since drops older lines; the zero time keeps all.
	Since time.Time
}

// LogEntry is one line of the log. Raw is the line as written, without its
// newline; Fields holds every member of the JSON object.
type LogEntry struct {
	Time    time.Time
	Level   string
	Message string
	Fields  map[string]any
	Raw     []byte
}

// ParseLogLevel reads a level name ("warn", "error", ...) for LogFilter.
func ParseLogLevel(name string) (zerolog.Level, error) {
	level, err := zerolog.ParseLevel(strings.ToLower(strings.TrimSpace(name)))
	if err != nil || level == zerolog.NoLevel || level == zerolog.Disabled {
		return 0, ToError("unknown level %q: use trace, debug, info, warn or error", name)
	}
	return level, nil
}

var sinceDays = regexp.MustCompile(`^(\d+)d$`)

// ParseLogSince reads --since: a duration back from now ("90m", "2h", "3d"),
// an RFC 3339 time, or a local "2006-01-02 15:04[:05]" or "2006-01-02".
func ParseLogSince(value string, now time.Time) (time.Time, error) {
	value = strings.TrimSpace(value)
	if m := sinceDays.FindStringSubmatch(value); m != nil {
		days, errDays := strconv.Atoi(m[1])
		if errDays != nil || days > 36500 {
			return time.Time{}, ToError("%q is too many days", value)
		}
		return now.AddDate(0, 0, -days), nil
	}
	if d, err := time.ParseDuration(value); err == nil && d >= 0 {
		return now.Add(-d), nil
	}
	if t, err := time.Parse(time.RFC3339, value); err == nil {
		return t, nil
	}
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, value, now.Location()); err == nil {
			return t, nil
		}
	}
	return time.Time{}, ToError("cannot read %q as a time: use a duration such as 90m, 2h or 3d, or a time such as 2026-12-08 14:30", value)
}

// ParseLogLine reads one log line. A line that isn't a JSON object (a
// hand-edited file, a torn write) comes back with ok false.
func ParseLogLine(line []byte) (LogEntry, bool) {
	line = bytes.TrimRight(line, "\r\n")
	if len(line) == 0 || line[0] != '{' {
		return LogEntry{}, false
	}
	var fields map[string]any
	if err := json.Unmarshal(line, &fields); err != nil {
		return LogEntry{}, false
	}
	entry := LogEntry{Fields: fields, Raw: line}
	entry.Level, _ = fields[zerolog.LevelFieldName].(string)
	entry.Message, _ = fields[zerolog.MessageFieldName].(string)
	if text, ok := fields[zerolog.TimestampFieldName].(string); ok {
		entry.Time, _ = time.Parse(time.RFC3339, text)
	}
	return entry, true
}

// Matches reports whether the entry passes the filter. A line without a
// level or a time is kept by the level and time filters (it can't be judged).
func (f LogFilter) Matches(e LogEntry) bool {
	run, op := f.Run, f.Op
	if before, after, found := strings.Cut(op, "/"); found {
		if run == "" {
			run = before
		}
		op = after
	}
	if run != "" && field(e, "run") != run {
		return false
	}
	if op != "" && field(e, "op") != op && field(e, "parent_op") != op {
		return false
	}
	if f.Instance != "" && field(e, "instance") != f.Instance {
		return false
	}
	if f.LevelSet {
		if level, err := zerolog.ParseLevel(e.Level); err == nil && e.Level != "" && level < f.MinLevel {
			return false
		}
	}
	if !f.Since.IsZero() && !e.Time.IsZero() && e.Time.Before(f.Since) {
		return false
	}
	return true
}

func field(e LogEntry, name string) string {
	value, _ := e.Fields[name].(string)
	return value
}

// ReadLog calls emit, oldest first, with every line of the log that passes
// the filter: chem_orc.log and its rotated files, compressed or not. Where
// the warn file reaches back further than the full log, its older warn and
// error lines come first. It stops at the first error emit returns. It reads
// only files; it works without a configuration, Docker or the other
// processes' locks beyond the short one OpenLogParts takes.
func ReadLog(f LogFilter, emit func(LogEntry) error) error {
	parts := OpenLogParts()
	defer func() {
		for _, part := range parts {
			part.File.Close()
		}
	}()
	// Warn lines older than the oldest line of the full log are the ones the
	// full log has already dropped; the rest are in the full log too.
	var cutoff time.Time
	haveMain := false
	for _, part := range parts {
		if part.Warn {
			continue
		}
		// a part without a readable line (empty, damaged) tells nothing
		if t, ok := firstLogTime(part); ok {
			haveMain, cutoff = true, t
			break
		}
	}
	ordered := make([]LogPart, 0, len(parts))
	for _, warn := range []bool{true, false} { // the older, warn file first
		for _, part := range parts {
			if part.Warn == warn {
				ordered = append(ordered, part)
			}
		}
	}
	for _, part := range ordered {
		if err := readLogPart(part, f, func(e LogEntry) error {
			if part.Warn && haveMain && !e.Time.Before(cutoff) {
				return nil
			}
			return emit(e)
		}); err != nil {
			return err
		}
	}
	return nil
}

// firstLogTime is the time of the first readable line of a part.
func firstLogTime(part LogPart) (time.Time, bool) {
	reader, err := part.Reader()
	if err != nil {
		return time.Time{}, false
	}
	defer func() { _, _ = part.File.Seek(0, io.SeekStart) }()
	br := bufio.NewReader(reader)
	for {
		line, err := br.ReadBytes('\n')
		if entry, ok := ParseLogLine(line); ok && !entry.Time.IsZero() {
			return entry.Time, true
		}
		if err != nil {
			return time.Time{}, false
		}
	}
}

func readLogPart(part LogPart, f LogFilter, emit func(LogEntry) error) error {
	_, _ = part.File.Seek(0, io.SeekStart)
	reader, err := part.Reader()
	if err != nil {
		return nil // an unreadable (torn) file is skipped, not fatal
	}
	br := bufio.NewReaderSize(reader, 64<<10)
	for {
		line, errRead := br.ReadBytes('\n')
		if entry, ok := ParseLogLine(line); ok && f.Matches(entry) {
			if err := emit(entry); err != nil {
				return err
			}
		}
		if errRead != nil {
			return nil // EOF, or a torn compressed tail: what was read stands
		}
	}
}

// logKeyFields are what FormatLogEntry shows after the message, in order.
var logKeyFields = []string{"instance", "action", "outcome", "duration_ms", "decision", "error", "ref", "op", "run", "iface"}

// FormatLogEntry is the readable form of a line: local time, a three-letter
// level, the message and the key fields as name=value. `--json` skips this
// and passes the raw line through.
func FormatLogEntry(e LogEntry) string {
	var b strings.Builder
	if e.Time.IsZero() {
		b.WriteString("                   ")
	} else {
		b.WriteString(e.Time.Local().Format("2006-01-02 15:04:05"))
	}
	fmt.Fprintf(&b, " %-3s %s", levelAbbreviation(e.Level), e.Message)
	for _, name := range logKeyFields {
		if value, ok := e.Fields[name]; ok {
			fmt.Fprintf(&b, "  %s=%s", name, formatLogValue(value))
		}
	}
	return b.String()
}

func levelAbbreviation(level string) string {
	switch level {
	case "trace":
		return "TRC"
	case "debug":
		return "DBG"
	case "info":
		return "INF"
	case "warn":
		return "WRN"
	case "error":
		return "ERR"
	case "fatal", "panic":
		return "FTL"
	}
	return strings.ToUpper(level)
}

func formatLogValue(value any) string {
	switch v := value.(type) {
	case string:
		if v == "" || strings.ContainsAny(v, " \t\"") {
			return strconv.Quote(v)
		}
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case map[string]any, []any:
		out, _ := json.Marshal(v)
		return string(out)
	}
	return fmt.Sprint(value)
}

// LastLogEntries is ReadLog keeping only the newest limit lines (all of them
// when limit is 0), and whether older ones were left out.
func LastLogEntries(f LogFilter, limit int) (entries []LogEntry, truncated bool, err error) {
	err = ReadLog(f, func(e LogEntry) error {
		entries = append(entries, e)
		if limit > 0 && len(entries) > limit {
			entries = entries[1:]
			truncated = true
		}
		return nil
	})
	return entries, truncated, err
}
