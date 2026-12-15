package backup

import (
	"io"
	"strings"
	"testing"
	"time"
)

func TestPsqlKnowsRestrict(t *testing.T) {
	for out, want := range map[string]bool{
		"psql (PostgreSQL) 16.9 (Debian 16.9-1.pgdg120+1)":   false, // the 3.1.5 db image
		"psql (PostgreSQL) 16.10":                            true,
		"psql (PostgreSQL) 16.15 (Debian 16.15-1.pgdg13+2)":  true, // the 4.0.1 db image
		"psql (PostgreSQL) 17.5":                             false,
		"psql (PostgreSQL) 17.6":                             true,
		"psql (PostgreSQL) 15.14":                            true,
		"psql (PostgreSQL) 14.18":                            false,
		"psql (PostgreSQL) 13.22":                            true,
		"psql (PostgreSQL) 12.22":                            false,
		"psql (PostgreSQL) 18.1":                             true,
		"psql (PostgreSQL) 18beta1":                          true,
		"OCI runtime exec failed: exec: \"psql\": not found": false,
		"": false,
	} {
		if got := psqlKnowsRestrict(out); got != want {
			t.Errorf("psqlKnowsRestrict(%q) = %v, want %v", out, got, want)
		}
	}
}

// Only the exact \restrict/\unrestrict lines go; everything else, including
// a line far longer than the read buffer and text that merely mentions
// \restrict, passes unchanged.
func TestDropRestrictLines(t *testing.T) {
	long := strings.Repeat("x", 200_000)
	in := "--\n-- PostgreSQL database dump\n--\n\n\\restrict Ab3dEf9\n\nSET x = 1;\n" +
		"COPY t (a) FROM stdin;\n" + long + "\n\\.\n" +
		"COMMENT ON TABLE t IS '\\restrict not a command';\n" +
		"\\unrestrict Ab3dEf9\n\n-- PostgreSQL database dump complete\n"
	want := strings.Replace(strings.Replace(in, "\\restrict Ab3dEf9\n", "", 1), "\\unrestrict Ab3dEf9\n", "", 1)
	r := dropRestrictLines(strings.NewReader(in))
	defer r.Close()
	got, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("filtered dump differs (len %d, want %d)", len(got), len(want))
	}
}

// Closing the reader early (psql failed part-way) must not leave the copying
// goroutine blocked; the Close itself would hang otherwise in -race runs.
func TestDropRestrictLinesCloseEarly(t *testing.T) {
	r := dropRestrictLines(strings.NewReader(strings.Repeat("line\n", 100_000)))
	buf := make([]byte, 10)
	if _, err := r.Read(buf); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
}

// blockingSource returns one line, then blocks its next Read until release
// is closed, telling entered when that Read starts.
type blockingSource struct {
	reads   int
	entered chan struct{}
	release chan struct{}
}

func (b *blockingSource) Read(p []byte) (int, error) {
	b.reads++
	if b.reads == 1 {
		return copy(p, "line\n"), nil
	}
	close(b.entered)
	<-b.release
	return 0, io.EOF
}

// TestDropRestrictLinesCloseWaitsForReader: Close returns only once the
// copying goroutine has stopped reading the source. The restore closes its
// gzip reader right after the filtered reader; the race detector flagged
// the goroutine still reading it then.
func TestDropRestrictLinesCloseWaitsForReader(t *testing.T) {
	src := &blockingSource{entered: make(chan struct{}), release: make(chan struct{})}
	r := dropRestrictLines(src)
	if _, err := r.Read(make([]byte, 10)); err != nil {
		t.Fatal(err)
	}
	<-src.entered // the goroutine is now inside a Read of the source
	closed := make(chan struct{})
	go func() {
		_ = r.Close()
		close(closed)
	}()
	select {
	case <-closed:
		t.Error("Close returned while the goroutine was still reading the source")
	case <-time.After(50 * time.Millisecond):
	}
	close(src.release)
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not return after the source read ended")
	}
}
