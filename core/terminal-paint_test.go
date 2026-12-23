package core

import (
	"strings"
	"testing"
)

func TestPaint(t *testing.T) {
	old := NoColorTerminal
	defer func() { NoColorTerminal = old }()

	NoColorTerminal = func() bool { return true }
	if got := Paint("hello", TextRed, TextBold); got != "hello" {
		t.Errorf("without colour Paint = %q, want the plain text", got)
	}

	NoColorTerminal = func() bool { return false }
	got := Paint("hello", TextGreen, TextDim)
	if !strings.Contains(got, "\x1b[") || !strings.Contains(got, "hello") {
		t.Errorf("with colour Paint = %q, want escape codes around the text", got)
	}
	if got := Paint("", TextRed); got != "" {
		t.Errorf("Paint of nothing = %q", got)
	}
	if got := Paint("x"); got != "x" {
		t.Errorf("Paint without styles = %q", got)
	}
}
