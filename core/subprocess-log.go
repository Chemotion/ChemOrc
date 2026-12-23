package core

import (
	"bytes"
	"strings"
	"sync"
)

// subprocessLogWriter turns a subprocess's output into log entries, one per
// line, so quiet mode can keep it off the terminal (`-q`
// prints nothing) without losing it, and chem_orc.log stays one JSON entry
// per line. Partial lines are held until their newline or Close.
type subprocessLogWriter struct {
	mu     sync.Mutex
	source string // e.g. "docker compose up"
	stream string // "stdout" or "stderr"
	buf    bytes.Buffer
}

func newSubprocessLogWriter(source, stream string) *subprocessLogWriter {
	return &subprocessLogWriter{source: source, stream: stream}
}

func (w *subprocessLogWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf.Write(p)
	for {
		line, err := w.buf.ReadBytes('\n')
		if err != nil { // no newline yet: keep the partial line
			w.buf.Reset()
			w.buf.Write(line)
			break
		}
		w.emit(line)
	}
	return len(p), nil
}

// Close logs a last line that had no newline.
func (w *subprocessLogWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.buf.Len() > 0 {
		w.emit(w.buf.Bytes())
		w.buf.Reset()
	}
	return nil
}

// subprocessLogMu serialises emit across all subprocessLogWriters: exec
// copies a command's stdout and stderr in two goroutines, each into its own
// writer, and ZLog's writer is not guaranteed to take concurrent writes
// (a bytes.Buffer in tests lost lines that way).
var subprocessLogMu sync.Mutex

func (w *subprocessLogWriter) emit(line []byte) {
	text := string(bytes.TrimRight(line, "\r\n"))
	if text == "" {
		return
	}
	subprocessLogMu.Lock()
	defer subprocessLogMu.Unlock()
	// what a command prints can hold secrets (resolved environment
	// values, a URL with its password)
	ZLog.Info().Str("subprocess", w.source).Str("stream", w.stream).Msg(RedactSecrets(text))
}

// HeadAndTailLines returns the non-empty lines of out when there are at most
// head+tail of them; else the first head and the last tail lines with
// "... N lines ..." between, so an error keeps both where a trace starts
// and where it ends.
func HeadAndTailLines(out []byte, head, tail int) string {
	var lines []string
	for l := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		if l = strings.TrimRight(l, "\r"); strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) <= head+tail {
		return strings.Join(lines, "\n")
	}
	omitted := len(lines) - head - tail
	kept := append(append(append([]string{}, lines[:head]...), ToSprintf("\u2026 %d lines \u2026", omitted)), lines[len(lines)-tail:]...)
	return strings.Join(kept, "\n")
}

// OutputExcerpt is the part of a failed command's output an error carries:
// its first OpErrorHeadLines and last OpErrorTailLines lines.
func OutputExcerpt(out []byte) string {
	return HeadAndTailLines(out, OpErrorHeadLines, OpErrorTailLines)
}

// LastLines returns at most n trailing non-empty lines of out, so an error
// can carry the command's own explanation (psql's error messages).
func LastLines(out []byte, n int) string {
	var lines []string
	for l := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		if l = strings.TrimRight(l, "\r"); strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
