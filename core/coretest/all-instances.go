package coretest

import (
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// OfferAllInstancesUpkeep turns core.AllInstancesUpkeep on for t.
func OfferAllInstancesUpkeep(t *testing.T) {
	t.Helper()
	was := core.AllInstancesUpkeep
	core.AllInstancesUpkeep = true
	t.Cleanup(func() { core.AllInstancesUpkeep = was })
}
