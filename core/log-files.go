package core

import (
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/rs/zerolog"
)

// chem_orc.log has a family of files: the log itself, its rotated files
// (chem_orc.log.1.gz newest … .<LogKeepRotated>.gz; a file that could not be
// compressed stays as chem_orc.log.1) and, beside it, the warn file
// chem_orc.warn.log with its own rotated files (see log-writer.go). Everything
// that reads the log — the support bundle, `instance check log-dump`,
// `system check log`, the dashboard's log view, uninstall — goes through the
// functions here, so a change to the layout is one change.

// splitLogWriter is the file side of the loggers: every line goes to
// chem_orc.log, and warn, error (and the rarer fatal/panic) lines also to
// the warn file, which keeps them much longer than the full log keeps
// everything (LogWarnFilename).
type splitLogWriter struct {
	main io.Writer
	warn io.Writer // nil: no warn file
}

func (s splitLogWriter) Write(p []byte) (int, error) { return s.main.Write(p) }

func (s splitLogWriter) WriteLevel(level zerolog.Level, p []byte) (int, error) {
	n, err := s.main.Write(p)
	if s.warn != nil && (level == zerolog.WarnLevel || level == zerolog.ErrorLevel || level == zerolog.FatalLevel || level == zerolog.PanicLevel) {
		_, _ = s.warn.Write(p) // best effort, as the log itself
	}
	return n, err
}

// logFamilyNames are the file names of one log, newest first: the file, then
// each rotated one, compressed before plain.
func logFamilyNames(base string, keep int) []string {
	names := []string{base}
	for n := 1; n <= keep; n++ {
		names = append(names, fmt.Sprintf("%s.%d%s", base, n, LogGzipSuffix), fmt.Sprintf("%s.%d", base, n))
	}
	return names
}

// LogPath is the path of a file of the log family (a name from LogFileNames,
// LogLockFilename) in the log folder of the work folder.
func LogPath(name string) string { return WorkPath(LogFolder, name) }

// ensureLogFolder creates the log folder (mode LogFolderMode, also tightened
// when it exists) and reports whether it was not there before.
//
// A log folder that is a link is refused: the log would go wherever it
// leads. When the mode can't be set the folder is still there and usable; the
// error wraps ErrLogFolderMode for the caller to report.
func ensureLogFolder(dir string) (created bool, err error) {
	info, statErr := os.Lstat(dir)
	if statErr != nil {
		created = true
	} else if info.Mode()&os.ModeSymlink != 0 {
		return false, ToError("the log folder %s is a link; refusing to write the log through it", dir)
	}
	if err = os.MkdirAll(dir, LogFolderMode); err != nil {
		return false, err
	}
	if errMode := chmodLogFolder(dir, LogFolderMode); errMode != nil { // an existing folder keeps its old mode
		return created, ToError("%w: %s: %w", ErrLogFolderMode, dir, errMode)
	}
	return created, nil
}

// ErrLogFolderMode: the log folder is there, but its mode could not be set.
var ErrLogFolderMode = errors.New("the log folder's mode could not be set to private")

// chmodLogFolder is os.Chmod; a variable so tests can make it fail.
var chmodLogFolder = os.Chmod

// LogFileNames are every file name the log can have in the work folder
// (chem_orc.log and the warn file, each with its rotated files, compressed or
// not), for those that delete or list them.
func LogFileNames() []string {
	return append(logFamilyNames(LogFilename, LogKeepRotated), logFamilyNames(LogWarnFilename, LogWarnKeepRotated)...)
}

// LogPart is one file of the log, opened by OpenLogParts; Info is its state
// when it was opened.
type LogPart struct {
	Name string
	File *os.File
	Info os.FileInfo
	// Warn is true for the warn file and its rotated files.
	Warn bool
}

// Compressed reports whether the part is gzip-compressed.
func (p LogPart) Compressed() bool { return strings.HasSuffix(p.Name, LogGzipSuffix) }

// Reader reads the part as text: decompressed if it is, and for a plain file
// only up to the size it had when opened, so a later append or rotation can't
// tear the copy.
func (p LogPart) Reader() (io.Reader, error) {
	if p.Compressed() {
		return gzip.NewReader(p.File)
	}
	return io.LimitReader(p.File, p.Info.Size()), nil
}

// OpenLogParts opens the log's files in the log folder, oldest first (each
// family from its oldest rotated file to the live one; the full log, then the
// warn file). It holds chem_orc.log.lock while it opens them, so no process
// is rotating (renaming, compressing .1) at that moment; once open, each file
// stays as it was. Nothing is logged under the lock: this process's own log
// writer waits for it too. The caller closes the files.
func OpenLogParts() []LogPart {
	if lock, err := OpenLockFile(LogPath(LogLockFilename), os.O_CREATE|os.O_RDWR); err == nil {
		defer lock.Close()
		if LockFileBlocking(lock) == nil {
			defer func() { _ = UnlockFile(lock) }()
		}
	}
	var parts []LogPart
	for _, family := range []struct {
		base string
		keep int
		warn bool
	}{{LogFilename, LogKeepRotated, false}, {LogWarnFilename, LogWarnKeepRotated, true}} {
		names := logFamilyNames(family.base, family.keep)
		for _, name := range slices.Backward(names) {
			file, err := os.Open(LogPath(name))
			if err != nil {
				continue
			}
			info, err := file.Stat()
			if err != nil || info.IsDir() {
				file.Close()
				continue
			}
			parts = append(parts, LogPart{Name: name, File: file, Info: info, Warn: family.warn})
		}
	}
	return parts
}
