package engine

import (
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

func TestForgetSelectedInstance(t *testing.T) {
	coretest.ConfigBaselineFixture(t)
	selectorKey := core.JoinKey(core.StateWord, core.SelectorWord)
	selected := core.Conf.GetString(selectorKey)
	if selected == "" {
		t.Fatal("the baseline selects no instance")
	}
	ForgetSelectedInstance("other")
	if core.Conf.GetString(selectorKey) != selected {
		t.Fatal("another instance's removal cleared the selection")
	}
	ForgetSelectedInstance(selected)
	if got := core.Conf.GetString(selectorKey); got != "" {
		t.Fatalf("the selection of a removed instance stayed: %q", got)
	}
}
