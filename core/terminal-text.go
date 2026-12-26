package core

import (
	"bytes"
	"io"
	"strings"
	"unicode"
)

// maxTerminalCode is the longest code a TerminalTextWriter waits for the end of.
const maxTerminalCode = 256

// TerminalText is text that was written for a terminal, for a page: without
// colours and other codes, and without what a browser shows as an error
// character. Line ends and tabs stay.
func TerminalText(text string) string {
	return string(terminalText([]byte(text)))
}

// SafeForTerminal is text from a file others may have written, for a terminal:
// nothing in it can colour, move or rewrite what is shown.
func SafeForTerminal(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, TerminalText(text))
}

// terminalText looks at bytes: a character may be cut in two between writes.
func terminalText(text []byte) []byte {
	text = terminalCodes.ReplaceAll(text, nil)
	kept := text[:0:0]
	for _, b := range text {
		if (b >= ' ' && b != 0x7f) || b == '\n' || b == '\r' || b == '\t' {
			kept = append(kept, b)
		}
	}
	return kept
}

// TerminalTextWriter passes on what is written to it as TerminalText. A code
// that a write ends in the middle of waits for the next one, at most to the end
// of its line.
type TerminalTextWriter struct {
	W    io.Writer
	rest []byte
}

func (t *TerminalTextWriter) Write(p []byte) (int, error) {
	t.rest = append(t.rest, p...)
	ready := len(t.rest)
	if at := bytes.LastIndexByte(t.rest, 0x1b); at >= 0 && unfinished(t.rest[at:]) {
		ready = at
		// the ESC may be the one that ends a title: ESC ] text ESC \
		if start := bytes.LastIndex(t.rest[:at], []byte("\x1b]")); start >= 0 && unfinished(t.rest[start:]) {
			ready = start
		}
	}
	if err := t.pass(ready); err != nil {
		return 0, err
	}
	return len(p), nil
}

// unfinished says whether text, which begins with an ESC, may be the first
// part of a code.
func unfinished(text []byte) bool {
	return len(text) < maxTerminalCode && !bytes.ContainsRune(text, '\n') && terminalCodes.Find(text) == nil
}

func (t *TerminalTextWriter) pass(n int) error {
	text := terminalText(t.rest[:n])
	t.rest = append([]byte(nil), t.rest[n:]...)
	if len(text) == 0 {
		return nil
	}
	_, err := t.W.Write(text)
	return err
}
