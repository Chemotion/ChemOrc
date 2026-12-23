package cli

import (
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/Chemotion/chemOrc/api"
	"github.com/Chemotion/chemOrc/core"
)

// With no update waiting, nothing is started.
func TestHandOverWithoutUpdateStartsNothing(t *testing.T) {
	orig := startReplacement
	t.Cleanup(func() { startReplacement = orig })
	startReplacement = func(string, []string, []string) error {
		t.Error("a program was started though no update asked for it")
		return nil
	}
	if err := HandOverToNewProgram(os.Args[1:]); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

// A failure to start the new program is reported, not swallowed.
func TestHandOverReportsAFailedStart(t *testing.T) {
	orig := startReplacement
	t.Cleanup(func() { startReplacement = orig })
	api.RequestRestartForTest("/opt/chemOrc")
	startReplacement = func(program string, args, env []string) error {
		if program != "/opt/chemOrc" || !slices.Equal(args, []string{"gui", "--port", "24366"}) {
			t.Errorf("started %q with %v", program, args)
		}
		return errors.New("no such file")
	}
	if err := HandOverToNewProgram([]string{"gui", "--port", "24366"}); err == nil {
		t.Error("a failed start was not reported")
	}
}

// The new program takes over the open page's session, and does not open
// another browser window.
func TestApplyHandoverAdoptsTheSession(t *testing.T) {
	t.Setenv(core.GUISessionEnv, "")
	if applyHandover() {
		t.Error("a normal start was taken for a hand-over")
	}
	t.Setenv(core.GUISessionEnv, "0123abcd")
	t.Setenv(core.GUITokenEnv, "ab-cd-ef-gh")
	t.Cleanup(func() { api.APIToken = "" })
	api.APIToken = ""
	if !applyHandover() {
		t.Error("the hand-over was not noticed")
	}
	if api.APIToken != "ab-cd-ef-gh" {
		t.Errorf("the generated token was not taken over: %q", api.APIToken)
	}
	if _, set := os.LookupEnv(core.GUITokenEnv); set {
		t.Error("the token stays in the environment")
	}
	if _, set := os.LookupEnv(core.GUISessionEnv); set {
		t.Error("the session stays in the environment of the program and of what it starts")
	}
}
