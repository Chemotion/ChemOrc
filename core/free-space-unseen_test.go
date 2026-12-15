package core

import (
	"bytes"
	"strings"
	"testing"

	"github.com/rs/zerolog"
)

// Where Docker's storage can't be looked at (Docker Desktop, a remote
// engine) the preflight can't measure anything: it says so once, plainly,
// with the estimate, to the log and the interface, instead of skipping
// silently; and it lets the step go on.
func TestRequireImageSpaceWarnsWhenTheStorageCannotBeSeen(t *testing.T) {
	origRoot, origLog, origNotify, origLevel := dockerRootDir, ZLog, NotifyUI, zerolog.GlobalLevel()
	t.Cleanup(func() {
		dockerRootDir, ZLog, NotifyUI = origRoot, origLog, origNotify
		zerolog.SetGlobalLevel(origLevel)
	})
	dockerRootDir = func() string { return "" }
	var buf bytes.Buffer
	var notified []string
	zerolog.SetGlobalLevel(zerolog.TraceLevel)
	ZLog = zerolog.New(&buf)
	NotifyUI = func(level, message string) { notified = append(notified, level+"|"+message) }

	if err := RequireImageSpace("alpha", "pulling 3 image(s)", 5_500_000_000); err != nil {
		t.Fatalf("an unmeasurable storage must not refuse the step: %v", err)
	}
	want := "chemOrc can't measure the free space of Docker's storage on this system; make sure there is enough free disk space (about 5.5 GB for this step) before going on."
	if n := strings.Count(buf.String(), want); n != 1 {
		t.Errorf("the warning appears %d times, want once:\n%s", n, buf.String())
	}
	if !strings.Contains(buf.String(), `"level":"warn"`) {
		t.Errorf("not at warn level:\n%s", buf.String())
	}
	if len(notified) != 1 || !strings.Contains(notified[0], want) {
		t.Errorf("the interface was told %v", notified)
	}

	// nothing to download, nothing to say
	buf.Reset()
	notified = nil
	if err := RequireImageSpace("alpha", "nothing", 0); err != nil || buf.Len() != 0 || len(notified) != 0 {
		t.Errorf("no estimate: %v %q %v", err, buf.String(), notified)
	}
}
