package cli

import (
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/compose"
)

// The interactive run tells about a known-bad image replaced and offers
// to restart a running instance; quiet mode says and does nothing.
func TestAnnounceKnownBadImages(t *testing.T) {
	for _, tc := range []struct {
		name        string
		quiet       bool
		running     bool
		answer      bool
		wantApplied bool
		wantAsked   bool
		wantRestart bool
	}{
		{"running, yes", false, true, true, true, true, true},
		{"running, no", false, true, false, true, true, false},
		{"stopped", false, false, true, true, false, false},
		{"quiet", true, true, true, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			teardown := testSetup(t)
			defer teardown()
			addressTestInstance(t)
			core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), tc.quiet)
			testRunningState = tc.running
			restarted := stubRestartInstance(t)
			asked := false
			prompter = restartPrompter{answer: tc.answer, asked: &asked}
			applied := false
			orig := applyKnownBadImages
			t.Cleanup(func() { applyKnownBadImages = orig })
			applyKnownBadImages = func() []engine.KnownBadImages {
				applied = true
				return []engine.KnownBadImages{{Instance: "testinst", Changes: []compose.ImageChange{{
					ImageChoice: compose.ImageChoice{Service: "ketchersvc", Default: "k:2", Image: "k:1", Why: compose.ImageKnownBad, Reason: "renders blank"},
					Current:     "k:2",
				}}}}
			}
			var err error
			captureOutput(func() { err = announceKnownBadImages() })
			if err != nil {
				t.Fatal(err)
			}
			if applied != tc.wantApplied || asked != tc.wantAsked || (len(*restarted) == 1) != tc.wantRestart {
				t.Errorf("applied %v asked %v restarted %v", applied, asked, *restarted)
			}
		})
	}
}
