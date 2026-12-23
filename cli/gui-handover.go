package cli

import (
	"os"

	"github.com/Chemotion/chemOrc/api"
	"github.com/Chemotion/chemOrc/core"
)

// startReplacement starts the program that takes over from this one with
// the same arguments. Where the system allows it the new program takes the
// place of this process (so the terminal stays as it is), else it is started
// next to it. Platform files set it; tests replace it.
var startReplacement = replaceProgram

// HandOverToNewProgram starts the new program in place of this one, when an
// update of chemOrc from the dashboard asked for it. main calls it once
// Execute is done: the server has stopped and every lock is released, so the
// new program finds the port and the configuration free. It does nothing
// otherwise.
func HandOverToNewProgram(args []string) error {
	program, env, ok := api.TakeRestart()
	if !ok {
		return nil
	}
	core.ZBoth.Info().Msgf("Starting the updated %s: %s", core.NameCLI, program)
	if err := startReplacement(program, args, env); err != nil {
		return toError("the dashboard could not start the updated %s (%s): %w. Start it yourself with the same command", core.NameCLI, program, err)
	}
	return nil
}

// applyHandover adopts the session of the page the replaced program served and its
// token, from the environment, and says whether this program was started by one.
func applyHandover() bool {
	session, token := os.Getenv(core.GUISessionEnv), os.Getenv(core.GUITokenEnv)
	_ = os.Unsetenv(core.GUISessionEnv)
	_ = os.Unsetenv(core.GUITokenEnv)
	if session == "" {
		return false
	}
	api.AdoptSession(session)
	if token != "" && api.APIToken == "" { // not one the operator gave again
		api.AdoptToken(token)
	}
	return true
}
