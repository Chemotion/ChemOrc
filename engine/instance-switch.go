package engine

import (
	"github.com/Chemotion/chemOrc/core"
)

// InstanceSwitch updates active configuration settings to switch selected instance.
func InstanceSwitch(givenName string) {
	done := core.ActionStart("instance switch", givenName)
	defer func() { done(nil, recover()) }()
	core.Conf.Set(core.JoinKey(core.StateWord, core.SelectorWord), givenName)
	if err := core.WriteConfig(false); err == nil {
		core.SetCurrentInstance(givenName)
		core.LogDone("Instance being managed switched to %s.", "switch the instance being managed to %s", core.Paint(core.CurrentInstance, core.TextGreen))
	} else {
		core.LogFatal(err, "Failed to update the selected instance.")
	}
}

// ForgetSelectedInstance clears the selection when it is givenName, an
// instance that no longer exists: the next command would otherwise fail on
// an instance that is not defined. Another selection is left alone.
func ForgetSelectedInstance(givenName string) {
	selectorKey := core.JoinKey(core.StateWord, core.SelectorWord)
	if givenName == "" || core.Conf.GetString(selectorKey) != givenName {
		return
	}
	if core.DryRun() {
		return
	}
	core.Conf.Set(selectorKey, "")
	if err := core.WriteConfig(false); err != nil {
		core.LogWarn(err, "Could not clear the selection of the removed instance %s", givenName)
		return
	}
	if core.CurrentInstance == givenName {
		core.SetCurrentInstance("")
	}
}
