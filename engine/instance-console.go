package engine

import "github.com/Chemotion/chemOrc/core"

// DropIntoConsole execs and drops the user into an interactive shell/rails/psql session.
func DropIntoConsole(givenName string, consoleName string) {
	status, properName := core.InstanceStatus(givenName), consoleName
	switch consoleName {
	case "shell":
		properName = "shell"
	case "railsc":
		properName = "Rails console"
	case "psql":
		properName = "postgreSQL console"
	}
	if core.ElementInSlice(status, &[]string{core.StatusCreated, core.StatusExited}) == -1 {
		core.LogInfo("Entering %s for instance `%s`.", properName, givenName)
		instanceDir := core.WorkDir.Join(core.InstancesWord, core.GetInternalName(givenName)).String()
		if err := core.CallVirtualizerDir(instanceDir, []string{"compose", "exec", core.PrimaryService, "chemotion", consoleName}); err == nil {
			core.LogDebug("Successfully closed %s for `%s`.", properName, givenName)
		} else {
			core.LogWarn(err, "%s ended with an error.", properName)
		}
	} else {
		core.LogWarn(core.ToError("the instance is %s", status), "Cannot start a %s for `%s`", properName, givenName)
	}
}
