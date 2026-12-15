package api

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/rs/zerolog"
)

// A engine fatal recovered by the API keeps its cause, so the API can
// errors.Is/As it instead of matching text.
func TestRunRecoveredKeepsTheFatalCause(t *testing.T) {
	origLog, origNotify := core.ZLog, core.NotifyUI
	t.Cleanup(func() { core.ZLog, core.NotifyUI = origLog, origNotify })
	core.ZLog, core.NotifyUI = zerolog.Nop(), nil

	err := runRecovered(func() error {
		core.Fatal(core.ErrOpsLocked, "Another operation is running")
		return nil
	})
	if !errors.Is(err, core.ErrOpsLocked) {
		t.Errorf("errors.Is lost the cause: %v", err)
	}

	err = runRecovered(func() error { panic("a bug") })
	if err == nil || err.Error() != "a bug" {
		t.Errorf("a plain panic came back as %v", err)
	}
}

// An instance called like a companion (a takeover may bring one) is still
// an instance: its operations lock and stream under its internal name, not
// the companion's. A companion's name that is no instance is the
// companion's.
func TestStreamTargetPrefersAnInstance(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "dozzle", "name"), "dozzle-1a2b3c4d")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "main", "name"), "main-5e6f7a8b")
	for name, want := range map[string]string{
		"dozzle": "dozzle-1a2b3c4d",
		"main":   "main-5e6f7a8b",
		"proxy":  core.ProxyCompanion.Name,
	} {
		if got := streamTarget(name); got != want {
			t.Errorf("streamTarget(%q) = %q, want %q", name, got, want)
		}
	}
}

// The final line of a stream is valid JSON whatever the message holds.
func TestWriteStreamResultIsValidJSON(t *testing.T) {
	var out strings.Builder
	writeStreamResult(&flushingWriter{writer: &out}, errors.New("bad \x1b[31m escape \x00 and \"quotes\"\n"), "")
	var got struct{ Status, Message string }
	if err := json.Unmarshal([]byte(strings.TrimSpace(out.String())), &got); err != nil || got.Status != "error" || !strings.Contains(got.Message, "escape") {
		t.Errorf("%q: %v %+v", out.String(), err, got)
	}
}
