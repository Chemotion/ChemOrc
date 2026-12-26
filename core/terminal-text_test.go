package core

import (
	"strings"
	"testing"
)

const colouredLog = "worker | \x1b[90m12:00\x1b[0m \x1b[38;2;255;255;255mJob é\x1b[0m done\r\n\x1b]0;a title\x07next\x1b]0;b\x1b\\ line\t1\x08\x00\n"
const plainLog = "worker | 12:00 Job é done\r\nnext line\t1\n"

func TestTerminalText(t *testing.T) {
	if got := TerminalText(colouredLog); got != plainLog {
		t.Errorf("got %q", got)
	}
}

// A code cut in two by the stream is removed all the same, wherever it is cut.
func TestTerminalTextWriterAcrossWrites(t *testing.T) {
	for cut := 0; cut <= len(colouredLog); cut++ {
		var out strings.Builder
		w := &TerminalTextWriter{W: &out}
		for _, part := range []string{colouredLog[:cut], colouredLog[cut:]} {
			if n, err := w.Write([]byte(part)); err != nil || n != len(part) {
				t.Fatalf("cut at %d: %d, %v", cut, n, err)
			}
		}
		if out.String() != plainLog {
			t.Fatalf("cut at %d: %q", cut, out.String())
		}
	}
}

// Every byte on its own, and an ESC that begins no code: nothing is held back for good.
func TestTerminalTextWriterBytewise(t *testing.T) {
	var out strings.Builder
	w := &TerminalTextWriter{W: &out}
	for i := range len(colouredLog) {
		_, _ = w.Write([]byte{colouredLog[i]})
	}
	if out.String() != plainLog {
		t.Errorf("bytewise: %q", out.String())
	}
	out.Reset()
	_, _ = w.Write([]byte("a\x1b[" + strings.Repeat("1", maxTerminalCode)))
	if !strings.HasPrefix(out.String(), "a[111") {
		t.Errorf("an endless code is held back: %q", out.String())
	}
	out.Reset()
	_, _ = w.Write([]byte(strings.Repeat("x", maxTerminalCode) + "\nb\x1b[3"))
	_, _ = w.Write([]byte("\n{\"status\":\"success\"}\n"))
	if !strings.HasSuffix(out.String(), "\nb[3\n{\"status\":\"success\"}\n") {
		t.Errorf("a line waits behind a broken code: %q", out.String())
	}
}

func TestSafeForTerminal(t *testing.T) {
	in := "a\x1b[31mb\x1b]0;x\x07\u009bc\rd\te\r\nä\x7f"
	if got := SafeForTerminal(in); got != "abcd\te\nä" {
		t.Errorf("got %q", got)
	}
}
