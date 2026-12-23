package cli

import (
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// --watch draws on the screen for ever; in quiet mode, which prints nothing,
// it would hang without a word, so it is refused.
func TestInfoWatchIsRefusedInQuietMode(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), true)
	if err := infoAdvancedRootCmd.Flags().Set("watch", "true"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = infoAdvancedRootCmd.Flags().Set("watch", "false") })
	err := infoAdvancedRootCmd.RunE(infoAdvancedRootCmd, nil)
	if err == nil || !strings.Contains(err.Error(), "quiet") {
		t.Fatalf("want a refusal naming quiet mode, got %v", err)
	}
}
