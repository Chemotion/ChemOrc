package engine

import (
	"github.com/Chemotion/chemOrc/core"
	color "github.com/mitchellh/colorstring"
)

// InstanceSwitch updates active configuration settings to switch selected instance.
func InstanceSwitch(givenName string) {
	done := core.ActionStart("instance switch", givenName)
	defer func() { done(nil, recover()) }()
	core.Conf.Set(core.JoinKey(core.StateWord, core.SelectorWord), givenName)
	if err := core.WriteConfig(false); err == nil {
		core.SetCurrentInstance(givenName)
		core.LogDone("Instance being managed switched to %s.", "switch the instance being managed to %s", color.Color(core.ToSprintf("[green]%s", core.CurrentInstance)))
	} else {
		core.LogFatal(err, "Failed to update the selected instance.")
	}
}
