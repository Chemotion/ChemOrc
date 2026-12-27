package cli

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestNonNilValidator is a regression test for a real freeze: advanced
// uninstall, manage reset, and instance remove all pass a nil validator to
// prompter.String for their typed-confirmation prompts. huh's Input field
// calls the validator unconditionally on submit with no nil-check, so a nil
// func value there panics inside bubbletea's event loop and leaves the
// terminal stuck (no output, requires Ctrl+C) instead of returning an error.
// nonNilValidator must turn a nil validator into a harmless no-op, and must
// leave a real validator untouched.
func TestNonNilValidator(t *testing.T) {
	got := nonNilValidator(nil)
	if got == nil {
		t.Fatal("nonNilValidator(nil) returned nil; huh will call it directly and panic")
	}
	if err := got("anything"); err != nil {
		t.Errorf("no-op validator should never reject input, got %v", err)
	}

	sentinel := func(string) error { return toError("rejected") }
	got = nonNilValidator(sentinel)
	if err := got("x"); err == nil || err.Error() != "rejected" {
		t.Errorf("expected the real validator to be preserved, got %v", err)
	}
}

// TestPortValidate covers the malformed-input cases and the actual
// port-in-use check (found for the dozzle/proxy `configure` prompts).
func TestPortValidate(t *testing.T) {
	for _, bad := range []string{"", "abc", "0", "-1", "70000", "8080 "} {
		if err := portValidate(bad); err == nil {
			t.Errorf("portValidate(%q) = nil; want an error", bad)
		}
	}

	// Occupy an ephemeral port, then assert portValidate correctly rejects it.
	ln, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatalf("could not bind an ephemeral port for the test: %v", err)
	}
	defer ln.Close()
	busyPort := ln.Addr().(*net.TCPAddr).Port

	if err := portValidate(toSprintf("%d", busyPort)); err == nil {
		t.Errorf("portValidate(%d) = nil; want an error since the port is in use", busyPort)
	}

	// Release it and confirm a free port on the same number now validates fine.
	ln.Close()
	if err := portValidate(toSprintf("%d", busyPort)); err != nil {
		t.Errorf("portValidate(%d) after closing the listener = %v; want nil", busyPort, err)
	}
}

// Backup and parcel paths are passed as argv, never through a shell, so a
// valid path with spaces must be accepted (textValidate would reject it),
// and an empty answer must say it's empty, not "does not exist".
func TestFileValidate(t *testing.T) {
	withSpace := filepath.Join(t.TempDir(), "my backups", "backup 1.sql.gz")
	if err := os.MkdirAll(filepath.Dir(withSpace), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(withSpace, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := fileValidate(withSpace); err != nil {
		t.Errorf("existing path with spaces rejected: %v", err)
	}
	if err := fileValidate(""); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Errorf("empty input: err = %v, want an 'empty' error", err)
	}
	if err := fileValidate(withSpace + ".missing"); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("missing file: err = %v, want 'does not exist'", err)
	}
}

// The commits of a patch are asked for in one answer, separated by spaces;
// a password may hold spaces too.
func TestShaListValidateTakesSpaceSeparatedShas(t *testing.T) {
	a, b := strings.Repeat("a", 40), strings.Repeat("0123456789", 4)
	for _, ok := range []string{a, a + " " + b, "  " + a + "  " + b + " "} {
		if err := shaListValidate(ok); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "   ", "abc", a + " 989d489", a + "x"} {
		if shaListValidate(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if err := passwordValidate("two words and more"); err != nil {
		t.Errorf("a password with spaces refused: %v", err)
	}
}

// Paths of files to write may be anywhere, on Windows too.
func TestNewPathValidate(t *testing.T) {
	for _, ok := range []string{`C:\Users\me\my copy (1).txt`, "/mnt/usb stick/copy.txt", "copy"} {
		if err := newPathValidate(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "  ", "a\nb"} {
		if newPathValidate(bad) == nil {
			t.Errorf("%q was taken", bad)
		}
	}
}

// Without a terminal (cron, scripts, a dashboard under nohup or systemd) the
// spinner can't start; the action must still run. Failing at once
// with "could not open TTY" without running the ping would make `chemOrc -q on`
// report a timeout for an instance that had come up.
func TestRunWithSpinnerRunsActionWithoutTerminal(t *testing.T) {
	orig := stdioIsTerminal
	t.Cleanup(func() { stdioIsTerminal = orig })
	stdioIsTerminal = func() bool { return false }

	ran := false
	err := runWithSpinner(" Pinging instance called x.", func(context.Context) error {
		ran = true
		return nil
	}, t.Context())
	if err != nil || !ran {
		t.Fatalf("action ran=%v err=%v, want it run without error", ran, err)
	}
}
