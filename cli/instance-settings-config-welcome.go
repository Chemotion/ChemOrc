package cli

import (
	"path/filepath"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/spf13/cobra"
)

// The welcome message is edited as a whole, and the ELN reads it each time it
// shows it: `config view`, `set` and `delete` hand over to these.

// flagMessageFile names the file `config set` takes the welcome message from.
const flagMessageFile = "file"

// refuseKeyFlags refuses the flags of the files edited key by key.
func refuseKeyFlags(cmd *cobra.Command) error {
	for _, flag := range []string{"key", "value", "section", "sections"} {
		if flagChanged(cmd, flag) {
			return toError("--%s is for the files edited key by key; %s is edited as a whole", flag, core.WelcomeMessageFile)
		}
	}
	return nil
}

func viewWelcomeMessage(cmd *cobra.Command, instanceName string) error {
	if err := refuseKeyFlags(cmd); err != nil {
		return err
	}
	text, _, err := config.GetConfigBase(instanceName, core.WelcomeMessageFile)
	if err != nil {
		return toError("failed to read the welcome message: %w", err)
	}
	if strings.TrimSpace(text) == "" {
		core.ZBoth.Info().Msgf("Instance %s has no welcome message.", instanceName)
		return nil
	}
	consolef("--- Welcome message of %s ---\n%s\n---------------------\n", instanceName, core.SafeForTerminal(strings.TrimRight(text, "\n")))
	return nil
}

// setWelcomeMessage saves the text of --file, or the one the user writes in
// the system's editor.
func setWelcomeMessage(cmd *cobra.Command, instanceName string) error {
	if err := refuseKeyFlags(cmd); err != nil {
		return err
	}
	var text string
	switch {
	case flagChanged(cmd, flagMessageFile):
		content, err := core.ReadGivenFile(flagVal(cmd, flagMessageFile))
		if err != nil {
			return toError("cannot read the file given with --%s: %w", flagMessageFile, err)
		}
		text = string(content)
	case quietMode():
		return toError("quiet mode needs --%s, the file with the welcome message", flagMessageFile)
	case core.DryRun():
		core.ZBoth.Info().Msgf("[DRY-RUN] Would open the welcome message of %s in the editor and save it.", instanceName)
		return nil
	default:
		before, _, err := config.GetConfigBase(instanceName, core.WelcomeMessageFile)
		if err != nil {
			return toError("failed to read the welcome message: %w", err)
		}
		core.ZBoth.Info().Msg(core.WelcomeMessageNote)
		if text, err = editInEditor(before, filepath.Ext(core.WelcomeMessageFile)); err != nil {
			return toError("failed to edit the welcome message: %w", err)
		}
		if text == before {
			core.ZBoth.Info().Msg("Nothing was changed in the welcome message.")
			return nil
		}
	}
	if err := config.WriteInstanceConfig(instanceName, core.WelcomeMessageFile, text); err != nil {
		return toError("failed to set the welcome message: %w", err)
	}
	core.ShowDone("The welcome message of %s is saved. %s", "save the welcome message of %s. %s", instanceName, core.WelcomeMessageNote)
	return nil
}

func deleteWelcomeMessage(cmd *cobra.Command, instanceName string) error {
	if err := refuseKeyFlags(cmd); err != nil {
		return err
	}
	if !quietMode() {
		ok, err := prompter.Confirm(toSprintf("Remove the welcome message of %s?", instanceName), false)
		if err != nil {
			return err
		}
		if !ok {
			core.ZBoth.Info().Msg("Operation cancelled.")
			return nil
		}
	}
	if err := config.DeleteInstanceConfig(instanceName, core.WelcomeMessageFile); err != nil {
		return toError("failed to remove the welcome message: %w", err)
	}
	core.ShowDone("The welcome message of %s is removed.", "remove the welcome message of %s", instanceName)
	return nil
}
