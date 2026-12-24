package history

import (
	"os"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// Turning the history on or off that can't be recorded changes nothing.
func TestHistorySwitchThatCannotBeRecordedStays(t *testing.T) {
	for _, on := range []bool{false, true} {
		historyFixture(t)
		if on {
			if err := HistoryEnable("cli"); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(core.Conf.ConfigFileUsed(), []byte("a: [\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		var err error
		if on {
			err = HistoryDisable(false)
		} else {
			err = HistoryEnable("cli")
		}
		if err == nil || HistoryEnabled() != on {
			t.Errorf("was on: %v; error %v, on now: %v", on, err, HistoryEnabled())
		}
	}
}
