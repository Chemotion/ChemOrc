package engine

import (
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

func TestServiceSourcesText(t *testing.T) {
	here, away, off := ServiceSource{"a", core.ServiceHere}, ServiceSource{"b", core.ServiceElsewhere}, ServiceSource{"c", core.ServiceOff}
	for want, services := range map[string][]ServiceSource{
		"0 of 0 on":                        nil,
		"1 of 2 on":                        {here, off},
		"2 of 3 on, 1 from another server": {here, away, off},
	} {
		if got := ServiceSourcesText(services); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
