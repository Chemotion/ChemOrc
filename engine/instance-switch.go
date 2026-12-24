package engine

import (
	"github.com/Chemotion/chemOrc/core"
)

// InstanceSwitch updates active configuration settings to switch selected instance.
func InstanceSwitch(givenName string) (err error) {
	done := core.ActionStart("instance switch", givenName)
	defer func() { done(err, recover()) }()
	if err := core.UpdateConfig(func(c *core.ConfigChange) error {
		return c.Set(core.JoinKey(core.StateWord, core.SelectorWord), givenName)
	}); err != nil {
		return core.Failure(err, "Failed to update the selected instance.")
	}
	core.SetCurrentInstance(givenName)
	core.LogDone("Instance being managed switched to %s.", "switch the instance being managed to %s", core.Paint(core.CurrentInstance, core.TextGreen))
	return nil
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
	if err := core.UpdateConfig(func(c *core.ConfigChange) error { return c.Set(selectorKey, "") }); err != nil {
		core.LogWarn(err, "Could not clear the selection of the removed instance %s", givenName)
		return
	}
	if core.CurrentInstance == givenName {
		core.SetCurrentInstance("")
	}
}
