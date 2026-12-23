package core

import (
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
)

func TestRotatedFilesAreGzipAndAPlainLeftoverIsShifted(t *testing.T) {
	path := filepath.Join(t.TempDir(), LogFilename)
	// a plain rotated file, as an older build or a failed compression leaves
	if err := os.WriteFile(path+".1", []byte("legacy\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := openTestLog(t, path, 20, 3)
	w.Write([]byte(fmt.Sprintf("%-19s\n", "first")))
	w.Write([]byte(fmt.Sprintf("%-19s\n", "second")))
	if got := readLog(t, path+".1.gz"); !strings.HasPrefix(got, "first") {
		t.Errorf(".1.gz = %q", got)
	}
	if got := readLog(t, path+".2"); got != "legacy\n" {
		t.Errorf("the plain leftover moved to .2 as %q", got)
	}
	f, err := os.Open(path + ".1.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := gzip.NewReader(f); err != nil {
		t.Errorf(".1.gz is not gzip: %v", err)
	}
}

func TestACompressionThatFailsLeavesThePlainFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), LogFilename)
	if err := os.WriteFile(path, []byte("some line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path+".gz.tmp", 0o700); err != nil { // the temp file can't be created
		t.Fatal(err)
	}
	if err := compressRotated(path); err == nil {
		t.Fatal("compression into a blocked name succeeded")
	}
	if got := readLog(t, path); got != "some line\n" {
		t.Errorf("the plain file was changed: %q", got)
	}
}

func TestSplitLogWriterSendsWarningsAndAboveToTheWarnFile(t *testing.T) {
	dir := t.TempDir()
	main := openTestLog(t, filepath.Join(dir, LogFilename), 1<<20, 3)
	warn := openTestLog(t, filepath.Join(dir, LogWarnFilename), 1<<20, 3)
	logger := zerolog.New(splitLogWriter{main: main, warn: warn}).Level(zerolog.TraceLevel)
	logger.Trace().Msg("t")
	logger.Debug().Msg("d")
	logger.Info().Msg("i")
	logger.Warn().Msg("w")
	logger.Error().Msg("e")
	if got := readLog(t, filepath.Join(dir, LogFilename)); strings.Count(got, "\n") != 5 {
		t.Errorf("the log lacks lines:\n%s", got)
	}
	got := readLog(t, filepath.Join(dir, LogWarnFilename))
	if strings.Count(got, "\n") != 2 || !strings.Contains(got, `"message":"w"`) || !strings.Contains(got, `"message":"e"`) {
		t.Errorf("the warn file should hold the warn and the error line only:\n%s", got)
	}
}

func TestInitLogWritesTheWarnFile(t *testing.T) {
	path := initLogIn(t)
	ZLog.Info().Msg("routine")
	ZLog.Warn().Msg("trouble")
	warn := readLog(t, filepath.Join(filepath.Dir(path), LogWarnFilename))
	if !strings.Contains(warn, "trouble") || strings.Contains(warn, "routine") {
		t.Errorf("warn file:\n%s", warn)
	}
}

func TestOpenLogPartsFindsEveryFileOldestFirstAndReadsGzip(t *testing.T) {
	dir := t.TempDir()
	orig := WorkDir
	t.Cleanup(func() { WorkDir = orig })
	WorkDir = dir
	dir = filepath.Join(dir, LogFolder)
	if err := os.MkdirAll(dir, LogFolderMode); err != nil {
		t.Fatal(err)
	}
	writeGz := func(name, text string) {
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		zw := gzip.NewWriter(f)
		zw.Write([]byte(text))
		zw.Close()
		f.Close()
	}
	plain := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	plain(LogFilename, "live\n")
	writeGz(LogFilename+".1.gz", "one\n")
	writeGz(LogFilename+".3.gz", "three\n")
	plain(LogFilename+".2", "two plain\n")
	plain(LogWarnFilename, "warn live\n")
	writeGz(LogWarnFilename+".1.gz", "warn one\n")
	plain(LogFilename+".unrelated", "no\n")
	plain(LogFilename+".1.tmp", "no\n")
	var names, texts []string
	for _, part := range OpenLogParts() {
		r, err := part.Reader()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r)
		part.File.Close()
		names = append(names, part.Name)
		texts = append(texts, strings.TrimSpace(string(b)))
		if part.Warn != strings.HasPrefix(part.Name, "chem_orc.warn") {
			t.Errorf("%s: Warn = %v", part.Name, part.Warn)
		}
	}
	wantNames := LogFilename + ".3.gz " + LogFilename + ".2 " + LogFilename + ".1.gz " + LogFilename + " " +
		LogWarnFilename + ".1.gz " + LogWarnFilename
	if strings.Join(names, " ") != wantNames {
		t.Errorf("parts %v\nwant %s", names, wantNames)
	}
	if strings.Join(texts, "|") != "three|two plain|one|live|warn one|warn live" {
		t.Errorf("texts %q", texts)
	}
	if _, err := os.Stat(filepath.Join(dir, LogLockFilename)); err != nil {
		t.Errorf("no lock file made: %v", err)
	}
}

func TestLogFileNamesCoverBothFamilies(t *testing.T) {
	names := strings.Join(LogFileNames(), " ")
	for _, want := range []string{LogFilename, LogFilename + ".1.gz", LogFilename + ".1", fmt.Sprintf("%s.%d.gz", LogFilename, LogKeepRotated),
		LogWarnFilename, fmt.Sprintf("%s.%d.gz", LogWarnFilename, LogWarnKeepRotated)} {
		if !strings.Contains(" "+names+" ", " "+want+" ") {
			t.Errorf("LogFileNames lacks %s", want)
		}
	}
}

// A log folder that is a link is refused: the log would go wherever the link
// leads. A folder whose mode can't be tightened is reported, and still used.
func TestEnsureLogFolderRefusesALinkAndReportsTheMode(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "elsewhere")
	if err := os.Mkdir(real, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "logs")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("can't make a link here:", err)
	}
	if _, err := ensureLogFolder(link); err == nil || !strings.Contains(err.Error(), "link") {
		t.Errorf("a linked log folder: %v, want a refusal", err)
	}

	orig := chmodLogFolder
	t.Cleanup(func() { chmodLogFolder = orig })
	chmodLogFolder = func(string, os.FileMode) error { return os.ErrPermission }
	made, err := ensureLogFolder(filepath.Join(dir, "own"))
	if !made || !errors.Is(err, ErrLogFolderMode) {
		t.Errorf("a mode that can't be set: created %v, err %v, want ErrLogFolderMode", made, err)
	}
}
