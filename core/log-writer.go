package core

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/rs/zerolog"
)

// rotatingLogWriter writes chem_orc.log (or chem_orc.warn.log) and rotates
// it: at the size limit the file becomes chem_orc.log.1.gz (the older ones
// shift up, up to the keep count), compressed with gzip and without its
// trace lines, so --debug's noise stays out of history. A rotated file that
// could not be compressed stays as chem_orc.log.1 and is shifted like the
// others; readers take both forms (ReadLogParts).
//
// The idea comes from ChemDesktop's engine/logging.go (same organisation); this
// is a reimplementation for chemOrc's case, where several processes append to
// the one file — a GUI server for hours, CLI commands, cron snapshots — and a
// rename by one would leave the others writing to the renamed file:
//   - every write holds chem_orc.log.lock, so no process writes while another
//     rotates (and a line can't land in a file that the trace filter is
//     replacing);
//   - before every write the path is stat'ed and compared with the open file,
//     so a long-running process follows a rotation done by another.
//
// Writing is best effort: a failed write never fails the command. One warning
// per process goes to stderr, except in quiet mode (quiet runs print nothing).
type rotatingLogWriter struct {
	mu       sync.Mutex
	path     string
	maxBytes int64
	keep     int
	file     *os.File
	lock     *os.File // chem_orc.log.lock; nil if it can't be opened
	// rotateFailed: a rename failed (Windows refuses to rename a file another
	// process holds open). Keep writing to the big file and try again once
	// LogRotateRetry has passed (a process that starts retries at once).
	rotateRetryAfter time.Time
	warned           bool
	warn             func(error)
}

// renameFile is os.Rename; a variable so tests can make it fail as Windows
// does on a file another process holds open.
var renameFile = os.Rename

// logNow is the clock of the rotation retry; a variable so tests can move it.
var logNow = time.Now

// traceMarker is how a trace line shows its level in the JSON log.
var traceMarker = []byte(fmt.Sprintf(`"%s":"%s"`, zerolog.LevelFieldName, zerolog.LevelTraceValue))

// openRotatingLog opens path for appending (creating it 0600, tightening an
// existing file to 0600) and rotates it first if it is already over the
// limit.
func openRotatingLog(path string, maxBytes int64, keep int, warn func(error)) (*rotatingLogWriter, error) {
	w := &rotatingLogWriter{path: path, maxBytes: maxBytes, keep: keep, warn: warn}
	if _, err := ensureLogFolder(filepath.Dir(path)); errors.Is(err, ErrLogFolderMode) {
		w.warnOnce(err)
	} else if err != nil {
		return nil, err
	}
	if err := w.reopen(); err != nil {
		return nil, err
	}
	if lock, err := OpenLockFile(filepath.Join(filepath.Dir(path), LogLockFilename), os.O_CREATE|os.O_RDWR); err == nil {
		w.lock = lock
	} else {
		w.warnOnce(err)
	}
	// the size is read under the lock, from the file the path names now: a
	// writer starting at the same moment may just have rotated it
	w.mu.Lock()
	unlock := w.lockOthers()
	info, err := os.Stat(path)
	if err == nil && !w.holds(info) {
		if errOpen := w.reopen(); errOpen != nil {
			w.warnOnce(errOpen)
		}
		info, err = os.Stat(path)
	}
	if err == nil && w.file != nil && info.Size() >= maxBytes {
		w.rotate()
	}
	unlock()
	w.mu.Unlock()
	return w, nil
}

func (w *rotatingLogWriter) reopen() error {
	file, err := os.OpenFile(w.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_ = file.Chmod(0o600) // an existing file keeps its old mode on open
	if w.file != nil {
		_ = w.file.Close()
	}
	w.file = file
	return nil
}

// Write appends one log line. It always reports success: logging must never
// fail the command.
func (w *rotatingLogWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	defer w.lockOthers()()
	info, err := os.Stat(w.path)
	if err == nil && !w.holds(info) {
		// rotated by another process: follow it
		if errOpen := w.reopen(); errOpen != nil {
			w.warnOnce(errOpen)
		}
		info, _ = os.Stat(w.path)
	}
	// A path that is gone was deleted on purpose (uninstall): keep writing to
	// the file held open rather than create a new log.
	if info != nil && !logNow().Before(w.rotateRetryAfter) && info.Size() > 0 && info.Size()+int64(len(p)) > w.maxBytes {
		w.rotate()
	}
	if w.file == nil {
		return len(p), nil
	}
	if _, err := w.file.Write(p); err != nil {
		w.warnOnce(err)
	}
	return len(p), nil
}

// Close closes the log and its lock file.
func (w *rotatingLogWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.lock != nil {
		_ = w.lock.Close()
		w.lock = nil
	}
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	return err
}

// holds reports whether info describes the file this writer has open.
func (w *rotatingLogWriter) holds(info fs.FileInfo) bool {
	if w.file == nil {
		return false
	}
	mine, err := w.file.Stat()
	return err == nil && os.SameFile(mine, info)
}

// rotated is the name of the n-th rotated file, uncompressed.
func (w *rotatingLogWriter) rotated(n int) string {
	return fmt.Sprintf("%s.%d", w.path, n)
}

// removeRotated removes the n-th rotated file in either form and reports
// whether there was one.
func (w *rotatingLogWriter) removeRotated(n int) bool {
	removed := false
	for _, suffix := range []string{LogGzipSuffix, ""} {
		if os.Remove(w.rotated(n)+suffix) == nil {
			removed = true
		}
	}
	return removed
}

// shiftRotated renames the n-th rotated file, in either form, to n+1.
func (w *rotatingLogWriter) shiftRotated(n int) error {
	for _, suffix := range []string{LogGzipSuffix, ""} {
		if err := renameFile(w.rotated(n)+suffix, w.rotated(n+1)+suffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// lockOthers takes chem_orc.log.lock (other processes wait) and returns
// its release. Without a lock file it carries on unlocked.
func (w *rotatingLogWriter) lockOthers() func() {
	if w.lock == nil || LockFileBlocking(w.lock) != nil {
		return func() {}
	}
	return func() { _ = UnlockFile(w.lock) }
}

// rotate shifts the files up by one and starts a new log. Called with w.mu
// and chem_orc.log.lock held, after Write has checked that the path still
// names the file this writer holds.
func (w *rotatingLogWriter) rotate() {
	// drop anything past the keep count (also files left from a larger count)
	for n := w.keep; ; n++ {
		if !w.removeRotated(n) && n > w.keep {
			break
		}
	}
	for n := w.keep - 1; n >= 1; n-- {
		if err := w.shiftRotated(n); err != nil {
			w.rotateRetryAfter = logNow().Add(LogRotateRetry)
			w.warnOnce(err)
			return
		}
	}
	// Closed first: Windows doesn't rename a file that is open here.
	_ = w.file.Close()
	w.file = nil
	if err := renameFile(w.path, w.rotated(1)); err != nil {
		w.rotateRetryAfter = logNow().Add(LogRotateRetry)
		w.warnOnce(err)
		if errOpen := w.reopen(); errOpen != nil {
			w.warnOnce(errOpen)
		}
		return
	}
	if err := w.reopen(); err != nil {
		w.warnOnce(err)
	}
	// After the rename, so lines another process still appended to the old
	// file before noticing are compressed too.
	if err := compressRotated(w.rotated(1)); err != nil {
		w.warnOnce(err)
	}
}

// compressRotated replaces path with path.gz: the same lines, gzip-compressed
// and without the trace lines; every other line is kept byte for byte. The
// plain file goes only once the compressed one is in place, so a failure
// leaves the plain file, which readers and the next rotation still handle.
func compressRotated(path string) error {
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer in.Close()
	gzPath := path + LogGzipSuffix
	tmp := gzPath + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	fail := func(err error) error {
		out.Close()
		os.Remove(tmp)
		return err
	}
	reader := bufio.NewReader(in)
	zip := gzip.NewWriter(out)
	for {
		line, errRead := reader.ReadBytes('\n')
		if len(line) > 0 && !bytes.Contains(line, traceMarker) {
			if _, err := zip.Write(line); err != nil {
				return fail(err)
			}
		}
		if errRead == io.EOF {
			break
		}
		if errRead != nil {
			return fail(errRead)
		}
	}
	if err := zip.Close(); err != nil {
		return fail(err)
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := renameFile(tmp, gzPath); err != nil {
		os.Remove(tmp)
		return err
	}
	in.Close()
	return os.Remove(path)
}

func (w *rotatingLogWriter) warnOnce(err error) {
	if w.warned || w.warn == nil {
		return
	}
	w.warned = true
	w.warn(err)
}

// warnLogTrouble is the writer's stderr warning; quiet runs print nothing.
func warnLogTrouble(err error) {
	if QuietRun() {
		return
	}
	fmt.Fprintf(os.Stderr, "%s: could not write the log file %s (logging continues where possible): %v\n", NameCLI, LogDisplayName, err)
}
