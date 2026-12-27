package cli

import (
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
)

// advancedCleanupExtraTestFixture mirrors TestAdvancedCleanupCLI's
// (root_test.go) ExecCommandDir override so `docker ps -a --filter ...`
// reports stale resources to clean up.
func advancedCleanupExtraTestFixture(t *testing.T) {
	t.Helper()
	origExecCommandDir := core.ExecCommandDir
	t.Cleanup(func() { core.ExecCommandDir = origExecCommandDir })
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		command := strings.Join(args, " ")
		if strings.Contains(command, "ps -a") && strings.Contains(command, "--filter") {
			return []byte("c2\tstaleinst-eln\tstaleinst-123\t" + core.InstallationID() + "\n" + "c9\tother-eln\tother-9\tsomeoneelse\n"), nil
		}
		return origExecCommandDir(dir, stdin, name, args...)
	}
}

// TestAdvancedCleanupDecline covers the decline branch (cli/system-maintain-cleanup.go);
// TestAdvancedCleanupCLI in root_test.go relies on the default stub confirm,
// which returns true.
func TestAdvancedCleanupDecline(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	advancedCleanupExtraTestFixture(t)

	prompter = stubPrompter{confirmFn: func() bool { return false }}

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "maintain", "cleanup"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("system maintain cleanup failed: %v", err)
		}
	})
	if !strings.Contains(output, "Cleanup cancelled. Stale resources left untouched") {
		t.Errorf("expected the cleanup-cancelled message, got: %s", output)
	}
	// another installation's resource is named apart, never offered
	if !strings.Contains(output, "not this installation's") || !strings.Contains(output, "Installation: someoneelse") || !strings.Contains(output, "Found 2 stale Docker resource") {
		t.Errorf("expected the foreign resource listed apart from the 2 stale ones, got: %s", output)
	}
	if strings.Contains(output, "cleanup completed successfully") {
		t.Errorf("did not expect the resources to actually be removed, got: %s", output)
	}
}

// TestAdvancedCleanupQuietMode: quiet `system maintain cleanup` must not
// answer its own confirmation with "no" and exit 0 - a script asking for a
// cleanup would get success while nothing happened. Without --force it fails
// with a reason; with --force it removes. (Stale volumes can hold a removed
// instance's data, so quiet mode never removes without --force.)
func TestAdvancedCleanupQuietMode(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	advancedCleanupExtraTestFixture(t)

	var err error
	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "system", "maintain", "cleanup"})
		err = rootCmd.Execute()
	})
	if err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("quiet cleanup without --force must fail and name --force, got %v", err)
	}
	if strings.Contains(output, "cleanup completed successfully") {
		t.Errorf("quiet cleanup without --force removed resources: %s", output)
	}

	output = captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "system", "maintain", "cleanup", "--force"})
		err = rootCmd.Execute()
	})
	if err != nil {
		t.Fatalf("quiet cleanup --force: %v", err)
	}
	if !strings.Contains(output, "cleanup completed successfully") {
		t.Errorf("quiet cleanup --force did not remove the resources: %s", output)
	}
}

// cleanupRun is what one `system maintain cleanup` did: what it listed,
// asked and removed, in order, in events.
type cleanupRun struct {
	events []string
	output string
	err    error
}

// ran tells whether an event with this prefix happened.
func (r cleanupRun) ran(prefix string) bool {
	return slices.ContainsFunc(r.events, func(e string) bool { return strings.HasPrefix(e, prefix) })
}

// cleanupCase is one run of the command against a fake Docker.
type cleanupCase struct {
	prune bool // the answer to the prune question
	// images is what each listing of the images answers, in turn (the last
	// one repeats); picks the answer to the images' final question
	images     []engine.ImageCleanup
	imageError error
	listError  string // a docker command that fails
	picks      bool
}

func (c cleanupCase) run(t *testing.T, args ...string) (r cleanupRun) {
	t.Helper()
	advancedCleanupExtraTestFixture(t)
	origExec, origList, origRemove := core.ExecCommandDir, listCandidates, removeImages
	t.Cleanup(func() { core.ExecCommandDir, listCandidates, removeImages = origExec, origList, origRemove })
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		command := strings.Join(args, " ")
		if c.listError != "" && strings.Contains(command, c.listError) {
			return nil, errors.New("docker does not answer")
		}
		if strings.HasPrefix(command, "rm ") || strings.HasPrefix(command, "volume rm") || strings.HasPrefix(command, "network rm") {
			r.events = append(r.events, "docker "+command)
			return nil, nil
		}
		return origExec(dir, stdin, name, args...)
	}
	listed := 0
	listCandidates = func() (engine.ImageCleanup, error) {
		r.events = append(r.events, "list images")
		if c.imageError != nil {
			return engine.ImageCleanup{}, c.imageError
		}
		if len(c.images) == 0 {
			return engine.ImageCleanup{}, nil
		}
		listed++
		return c.images[min(listed, len(c.images))-1], nil
	}
	removeImages = func(ids []string) ([]engine.RemovedImage, int64, error) {
		r.events = append(r.events, "remove images "+strings.Join(ids, ","))
		return nil, 0, nil
	}
	prompter = stubPrompter{confirmFn: func() bool {
		// the images' final question comes after their pick
		if len(r.events) > 0 && strings.HasPrefix(r.events[len(r.events)-1], "pick ") {
			r.events = append(r.events, "confirm images")
			return c.picks
		}
		r.events = append(r.events, "confirm prune")
		return c.prune
	}, multiFn: func(options []string, selected []bool) (picked []int) {
		r.events = append(r.events, "pick "+strings.Join(options, "; "))
		for i, on := range selected {
			if on {
				picked = append(picked, i)
			}
		}
		return picked
	}}
	r.output = captureOutput(func() {
		rootCmd.SetArgs(append([]string{"system", "maintain", "cleanup"}, args...))
		r.err = rootCmd.Execute()
	})
	return r
}

func trackedImages(names ...string) (listing engine.ImageCleanup) {
	for _, name := range names {
		listing.Tracked = append(listing.Tracked, engine.ImageCandidate{ID: "sha256:" + name, Refs: []string{"ptrxyz/chemotion:" + name}, Tracked: true, Reason: "nothing references it"})
	}
	return listing
}

// One step scans the stale resources and the images and lists both before
// the first question; each is then removed after its own.
func TestCleanupListsResourcesAndImagesTogether(t *testing.T) {
	for _, answers := range []struct{ prune, picks bool }{{true, true}, {true, false}, {false, true}, {false, false}} {
		t.Run(toSprintf("prune=%t,images=%t", answers.prune, answers.picks), func(t *testing.T) {
			teardown := testSetup(t)
			defer teardown()
			r := cleanupCase{prune: answers.prune, picks: answers.picks, images: []engine.ImageCleanup{trackedImages("eln-old")}}.run(t)
			if r.err != nil {
				t.Fatal(r.err)
			}
			if first := slices.Index(r.events, "confirm prune"); first < 0 || !slices.Contains(r.events[:first], "list images") {
				t.Errorf("the images are not scanned before the first question: %v", r.events)
			}
			if !strings.Contains(r.output, "Found 2 stale Docker resource") || !strings.Contains(r.output, "ptrxyz/chemotion:eln-old") {
				t.Errorf("both lists: %s", r.output)
			}
			if r.ran("docker rm") != answers.prune {
				t.Errorf("pruned: %v", r.events)
			}
			if r.ran("remove images") != answers.picks {
				t.Errorf("images removed: %v", r.events)
			}
		})
	}
}

// Images only a stale container held are offered after the prune.
func TestCleanupOffersImagesFreedByThePrune(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	r := cleanupCase{prune: true, picks: true, images: []engine.ImageCleanup{trackedImages("eln-old"), trackedImages("eln-old", "eln-held")}}.run(t)
	if r.err != nil {
		t.Fatal(r.err)
	}
	if !r.ran("remove images sha256:eln-old,sha256:eln-held") || !strings.Contains(r.output, "eln-held") {
		t.Errorf("%v\n%s", r.events, r.output)
	}
}

// A half of the scan that fails is reported; the other half still runs.
func TestCleanupOneHalfOfTheScanFails(t *testing.T) {
	t.Run("images", func(t *testing.T) {
		teardown := testSetup(t)
		defer teardown()
		r := cleanupCase{prune: true, imageError: errors.New("no image list")}.run(t)
		if r.err == nil || !strings.Contains(r.err.Error(), "no image list") {
			t.Errorf("error: %v", r.err)
		}
		if !r.ran("docker rm") || !strings.Contains(r.output, "cleanup completed successfully") {
			t.Errorf("the resources were not pruned: %v", r.events)
		}
		if strings.Contains(r.output, "No unused Chemotion images") {
			t.Errorf("a failed listing is not an empty one: %s", r.output)
		}
	})
	t.Run("resources", func(t *testing.T) {
		teardown := testSetup(t)
		defer teardown()
		r := cleanupCase{picks: true, listError: "volume ls", images: []engine.ImageCleanup{trackedImages("eln-old")}}.run(t)
		if r.err == nil || !strings.Contains(r.err.Error(), "docker does not answer") {
			t.Errorf("error: %v", r.err)
		}
		if r.ran("confirm prune") || r.ran("docker ") || strings.Contains(r.output, "No stale containers") {
			t.Errorf("a failed scan offers no prune: %v\n%s", r.events, r.output)
		}
		if !r.ran("remove images sha256:eln-old") {
			t.Errorf("the images were not offered: %v", r.events)
		}
	})
}

// --force answers the prune question only; quiet mode lists no images.
func TestCleanupForceNeverRemovesImages(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	r := cleanupCase{images: []engine.ImageCleanup{trackedImages("eln-old")}}.run(t, "--quiet", "--force")
	if r.err != nil {
		t.Fatal(r.err)
	}
	if !r.ran("docker rm") || r.ran("list images") || r.ran("remove images") || r.ran("confirm") {
		t.Errorf("%v", r.events)
	}
}

// Removing a retired instance frees the images only it used: they are
// offered then, without asking again about those already offered.
func TestCleanupOffersImagesFreedByRetiredInstances(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	retire(t)
	orig := removeRetired
	t.Cleanup(func() { removeRetired = orig })
	removeRetired = func(string, bool, bool) (string, error) { return "", nil }
	r := cleanupCase{prune: false, picks: false, images: []engine.ImageCleanup{trackedImages("eln-old"), trackedImages("eln-old", "eln-retired")}}.run(t)
	if r.err != nil {
		t.Fatal(r.err)
	}
	var picks []string
	for _, e := range r.events {
		if strings.HasPrefix(e, "pick ") && strings.Contains(e, "chemotion") {
			picks = append(picks, e)
		}
	}
	if len(picks) != 2 || strings.Contains(picks[0], "eln-retired") || !strings.Contains(picks[1], "eln-retired") || strings.Contains(picks[1], "eln-old") {
		t.Errorf("picks: %q (events %v)", picks, r.events)
	}
}

func TestAdvancedCleanupCLI(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	origExecCommandDir := core.ExecCommandDir
	defer func() { core.ExecCommandDir = origExecCommandDir }()

	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		command := strings.Join(args, " ")
		if strings.Contains(command, "ps -a") && strings.Contains(command, "--filter") {
			return []byte("c2\tstaleinst-eln\tstaleinst-123\t" + core.InstallationID() + "\n"), nil // this installation's
		}
		return origExecCommandDir(dir, stdin, name, args...)
	}

	// Capture execution of CLI command
	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "maintain", "cleanup"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "Found 2 stale Docker resource") || !strings.Contains(output, "Stale resources cleanup completed successfully") {
		t.Errorf("cleanup command failed. Output was:\n%s", output)
	}
}
