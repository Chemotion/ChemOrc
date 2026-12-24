package backup

import (
	"bufio"
	"io"
	"regexp"
	"strconv"

	"github.com/Chemotion/chemOrc/core"
)

// pg_dump since 17.6, 16.10, 15.14, 14.19 and 13.22 (August 2025,
// CVE-2025-8714) brackets a plain dump with `\restrict <key>` and
// `\unrestrict <key>`, which stop a hostile dump from running psql
// meta-commands. An older psql rejects them as invalid commands, and with
// ON_ERROR_STOP the whole restore then fails (the ELN
// images' pg_dump 16.15 against the 3.1.5 db image's psql 16.9).
// psqlRestrictSince maps a major version to its first minor that knows them.
var psqlRestrictSince = map[int]int{13: 22, 14: 19, 15: 14, 16: 10, 17: 6}

var psqlVersionPattern = regexp.MustCompile(`\(PostgreSQL\) (\d+)(?:\.(\d+))?`)

// psqlKnowsRestrict reports whether the psql that printed versionOutput
// (`psql --version`) understands \restrict; false when it can't tell.
func psqlKnowsRestrict(versionOutput string) bool {
	m := psqlVersionPattern.FindStringSubmatch(versionOutput)
	if m == nil {
		return false
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2]) // "" (a bare "18") → 0
	if major > 17 {
		return true
	}
	since, known := psqlRestrictSince[major]
	return known && minor >= since
}

var restrictLinePattern = regexp.MustCompile(`^\\(un)?restrict [A-Za-z0-9]+\r?\n?$`)

// dropRestrictLines streams r without its `\restrict <key>` and
// `\unrestrict <key>` lines, for a psql that doesn't know them; every other
// line passes unchanged, however long. Close the returned reader when done:
// that also stops the copying goroutine if the reader wasn't read to the end,
// and returns only once the goroutine has stopped reading r, so the caller
// may close r afterwards.
func dropRestrictLines(r io.Reader) io.ReadCloser {
	pr, pw := io.Pipe()
	done := make(chan struct{})
	core.Go(func() {
		defer close(done)
		br := bufio.NewReaderSize(r, 1<<16)
		for {
			line, err := br.ReadBytes('\n')
			if len(line) > 0 && !restrictLinePattern.Match(line) {
				if _, werr := pw.Write(line); werr != nil {
					return // the reader was closed
				}
			}
			if err == io.EOF {
				_ = pw.Close()
				return
			}
			if err != nil {
				_ = pw.CloseWithError(err)
				return
			}
		}
	})
	return &restrictFilter{PipeReader: pr, done: done}
}

// restrictFilter is dropRestrictLines' reader: Close waits for the copying
// goroutine, which may still be reading the source (a gzip reader the caller
// closes next) when psql stops early.
type restrictFilter struct {
	*io.PipeReader
	done chan struct{}
}

func (f *restrictFilter) Close() error {
	err := f.PipeReader.Close()
	<-f.done
	return err
}
