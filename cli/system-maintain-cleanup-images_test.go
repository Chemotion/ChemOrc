package cli

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
)

// imageListing is a host with one image of this installation, no longer
// used, and one Chemotion image it didn't use.
func imageListing() engine.ImageCleanup {
	return engine.ImageCleanup{
		Tracked:   []engine.ImageCandidate{{ID: "sha256:ours", Refs: []string{"ptrxyz/chemotion:eln-3.1.2"}, Size: 2 << 30, Tracked: true, Reason: "this installation used it"}},
		Untracked: []engine.ImageCandidate{{ID: "sha256:theirs", Refs: []string{"complat/chemotion:eln-3.1.5"}, Size: 1 << 30, Reason: "a Chemotion image"}},
	}
}

// stubImageCleanup lists imageListing and records what is removed.
func stubImageCleanup(t *testing.T) (removedIDs *[]string, listed *int) {
	t.Helper()
	var ids []string
	n := 0
	listCandidates = func() (engine.ImageCleanup, error) { n++; return imageListing(), nil }
	removeImages = func(in []string) ([]engine.RemovedImage, int64, error) {
		ids = append(ids, in...)
		out := make([]engine.RemovedImage, len(in))
		for i, id := range in {
			out[i] = engine.RemovedImage{ID: id, Name: id, Size: 1}
		}
		return out, int64(len(in)), nil
	}
	return &ids, &n
}

// writeTestConfig makes chem_orc.yml exist (the record and the one-off need it).
func writeTestConfig(t *testing.T) {
	t.Helper()
	if err := os.WriteFile(core.Conf.ConfigFileUsed(), []byte("version: 3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Interactive cleanup: this installation's images are selected, the others
// not; picking one of the others warns before the final yes; the IDs picked
// are what is removed.
func TestCleanupImagesInteractive(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	removed, _ := stubImageCleanup(t)

	var shownSelected []bool
	prompter = stubPrompter{multiFn: func(options []string, selected []bool) []int {
		shownSelected = selected
		return []int{0, 1}
	}}
	output := captureOutput(func() {
		if _, err := chooseAndRemoveImages(imageListing().Tracked, imageListing().Untracked, false, func(ids []string) ([]engine.RemovedImage, int64, error) {
			return removeImages(ids)
		}); err != nil {
			t.Fatal(err)
		}
	})
	if !slices.Equal(shownSelected, []bool{true, false}) {
		t.Errorf("selected at the start %v, want this installation's only", shownSelected)
	}
	if !strings.Contains(output, "1 of these were not used by this installation") {
		t.Errorf("no warning for the untracked image: %s", output)
	}
	if !slices.Equal(*removed, []string{"sha256:ours", "sha256:theirs"}) {
		t.Errorf("removed %v", *removed)
	}
	if !strings.Contains(output, "This installation's images, no longer used") || !strings.Contains(output, "Chemotion images this installation didn't use") {
		t.Errorf("groups not listed: %s", output)
	}

	// Declined at the final question: nothing removed.
	*removed = nil
	prompter = stubPrompter{confirmFn: func() bool { return false }}
	if _, err := chooseAndRemoveImages(imageListing().Tracked, imageListing().Untracked, false, removeImages); err != nil {
		t.Fatal(err)
	}
	if len(*removed) != 0 {
		t.Errorf("removed %v after a no", *removed)
	}
}

// `system maintain cleanup` lists and offers images after the other
// resources; quiet mode lists none and removes none; a dry run lists them
// and removes none.
func TestCleanupCommandImages(t *testing.T) {
	// One run per mode, each in a fresh setup (flags and the stored modes
	// carry over between runs of one process).
	run := func(t *testing.T, multi func([]string, []bool) []int, args ...string) (output string, removed []string, listed int) {
		teardown := testSetup(t)
		defer teardown()
		advancedCleanupExtraTestFixture(t)
		removedIDs, listedN := stubImageCleanup(t)
		prompter = stubPrompter{multiFn: multi}
		output = captureOutput(func() {
			rootCmd.SetArgs(append([]string{"system", "maintain", "cleanup"}, args...))
			if err := rootCmd.Execute(); err != nil {
				t.Fatalf("cleanup %v: %v", args, err)
			}
		})
		return output, *removedIDs, *listedN
	}
	t.Run("interactive", func(t *testing.T) {
		output, removed, _ := run(t, nil)
		if !slices.Equal(removed, []string{"sha256:ours"}) {
			t.Errorf("removed %v, want this installation's image only (the default selection)", removed)
		}
		if !strings.Contains(output, "ptrxyz/chemotion:eln-3.1.2") {
			t.Errorf("the image isn't listed: %s", output)
		}
	})
	t.Run("quiet", func(t *testing.T) {
		_, removed, listed := run(t, nil, "--quiet", "--force")
		if listed != 0 || len(removed) != 0 {
			t.Errorf("quiet mode listed %d times and removed %v", listed, removed)
		}
	})
	t.Run("dry run", func(t *testing.T) {
		asked := false
		output, removed, _ := run(t, func([]string, []bool) []int { asked = true; return []int{0} }, "--dry-run")
		if asked || len(removed) != 0 {
			t.Errorf("a dry run asked=%t, removed %v", asked, removed)
		}
		if !strings.Contains(output, "ptrxyz/chemotion:eln-3.1.2") || !strings.Contains(output, "Dry run: no image is removed") {
			t.Errorf("a dry run doesn't list: %s", output)
		}
	})
}

// The one-off: asked once; a "no" is remembered and never asked again;
// nothing to offer settles it too; never in quiet mode, nor without a
// terminal (a script's `instance backup list </dev/null` must not
// print the question).
func TestImageOneOff(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	_, listed := stubImageCleanup(t)
	writeTestConfig(t)
	origTerminal := stdioIsTerminal
	t.Cleanup(func() { stdioIsTerminal = origTerminal })

	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), true)
	if err := offerImageOneOff(nil); err != nil || *listed != 0 {
		t.Fatalf("quiet mode: listed %d, err %v", *listed, err)
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), false)

	stdioIsTerminal = func() bool { return false }
	if err := offerImageOneOff(nil); err != nil || *listed != 0 {
		t.Fatalf("no terminal: listed %d, err %v", *listed, err)
	}
	stdioIsTerminal = func() bool { return true }

	asked := 0
	prompter = stubPrompter{confirmFn: func() bool { asked++; return false }}
	output := captureOutput(func() {
		if err := offerImageOneOff(nil); err != nil {
			t.Fatal(err)
		}
	})
	if asked != 1 || !strings.Contains(output, "asked once") {
		t.Errorf("asked %d times: %s", asked, output)
	}
	if record, _ := core.ReadImageRecord(); record.OneOff != core.ImageOneOffDeclined {
		t.Errorf("the no isn't remembered: %q", record.OneOff)
	}
	if err := offerImageOneOff(nil); err != nil || asked != 1 {
		t.Errorf("asked again (%d), err %v", asked, err)
	}

	// A host with nothing to offer settles it without asking.
	_ = os.Remove(core.ImageRecordPath())
	listCandidates = func() (engine.ImageCleanup, error) { return engine.ImageCleanup{}, nil }
	if err := offerImageOneOff(nil); err != nil || asked != 1 {
		t.Errorf("asked with nothing to offer (%d), err %v", asked, err)
	}
	if record, _ := core.ReadImageRecord(); record.OneOff != core.ImageOneOffNone {
		t.Errorf("nothing to offer isn't remembered: %q", record.OneOff)
	}
}

// After an upgrade or a service version change: one line about the images
// no longer used; nothing in quiet mode.
func TestNoteStaleImages(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	staleImagesNote = func() string { return "2 image(s) (3 GiB) are no longer used" }
	output := captureOutput(noteStaleImages)
	if strings.Count(output, "are no longer used") != 1 {
		t.Errorf("note: %q", output)
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), true)
	if output := captureOutput(noteStaleImages); strings.Contains(output, "no longer used") {
		t.Errorf("quiet mode printed %q", output)
	}
}

// Unasked suggestions to remove stale resources wait until an instance is up:
// no one-off offer (and it is not settled, so it comes later), no note.
func TestStaleOffersWaitForARunningInstance(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	_, listed := stubImageCleanup(t)
	writeTestConfig(t)
	origTerminal := stdioIsTerminal
	t.Cleanup(func() { stdioIsTerminal = origTerminal })
	stdioIsTerminal = func() bool { return true }
	anyInstanceUp = func() bool { return false }
	staleImagesNote = func() string { return "2 image(s) (3 GiB) are no longer used" }

	asked := 0
	prompter = stubPrompter{confirmFn: func() bool { asked++; return false }}
	if err := offerImageOneOff(nil); err != nil || asked != 0 || *listed != 0 {
		t.Errorf("one-off with nothing up: asked %d, listed %d, err %v", asked, *listed, err)
	}
	if record, _ := core.ReadImageRecord(); record.OneOff != "" {
		t.Errorf("the one-off was settled without being offered: %q", record.OneOff)
	}
	if output := captureOutput(noteStaleImages); strings.Contains(output, "no longer used") {
		t.Errorf("note shown with nothing up: %q", output)
	}

	anyInstanceUp = func() bool { return true }
	if output := captureOutput(noteStaleImages); !strings.Contains(output, "no longer used") {
		t.Errorf("note missing with an instance up: %q", output)
	}
}
