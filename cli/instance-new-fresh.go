package cli

import (
	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/spf13/cobra"
)

// processInstanceCreateCmd gathers the details for creating (or restoring into) a
// new instance: flags when provided, interactive prompts otherwise, an error when a
// required value is missing in quiet mode. Returns create=false (no error) if the
// user declines the guided install confirmation.
func processInstanceCreateCmd(cmd *cobra.Command, details map[string]string) (create bool, err error) {
	details["accessAddress"] = core.AddressDefault
	details["use"] = core.ComposeEmbedded

	// Name (required).
	if flagChanged(cmd, "name") {
		details["givenName"] = flagVal(cmd, "name")
		if err := newInstanceValidate(details["givenName"]); err != nil {
			return false, toError("cannot create instance named %q: %w", details["givenName"], err)
		}
	} else if quietMode() {
		return false, toError("instance name must be provided via --name in quiet mode")
	} else {
		// Guided flow: confirm the potentially large/long install first.
		cont, err := prompter.Confirm("Installation process may download containers (of multiple GBs) and can take some time. Continue", true)
		if err != nil {
			return false, err
		}
		if !cont {
			return false, nil
		}
		name, err := prompter.String("Please enter the name of the instance you want to create", newInstanceValidate)
		if err != nil {
			return false, err
		}
		details["givenName"] = name
	}

	// Address (optional).
	if flagChanged(cmd, "address") {
		details["accessAddress"] = flagVal(cmd, "address")
		if err := addressValidate(details["accessAddress"]); err != nil {
			return false, toError("cannot accept the address %q: %w", details["accessAddress"], err)
		}
	} else if !quietMode() {
		wantAddr, err := prompter.Confirm("Will this instance have its own web-address?", true)
		if err != nil {
			return false, err
		}
		if wantAddr {
			addr, err := prompter.String("Please enter the web-address (e.g. https://eln.example.org or http://eln.example.org:4100)", addressValidate)
			if err != nil {
				return false, err
			}
			details["accessAddress"] = addr
		}
	}

	// Compose file to use (optional). A backup that carries its own
	// compose files (engine.DetailComposeArchive) brings its ELN release:
	// no question then, only --use replaces it.
	if flagChanged(cmd, "use") {
		details["use"] = flagVal(cmd, "use")
		details[engine.DetailUseExplicit] = "true"
	} else if !quietMode() && details[engine.DetailComposeArchive] == "" {
		u, err := pickComposeToUse(engine.ComposeForNew, "", "install")
		if err != nil {
			return false, err
		}
		details["use"] = u
		details[engine.DetailUseExplicit] = "true"
	}

	// Internal name = givenName + suffix (explicit or random).
	if flagChanged(cmd, "suffix") {
		suffix := flagVal(cmd, "suffix")
		if err := core.NamePartValidate(suffix); err != nil {
			return false, toError("invalid --suffix: %w", err)
		}
		if recLen := len(core.GetNewUniqueID()); len(suffix) != recLen {
			core.ZBoth.Warn().Msgf("It is recommended that the length of the suffix is %d.", recLen)
		}
		details["name"] = toSprintf("%s-%s", details["givenName"], suffix)
	} else {
		details["name"] = toSprintf("%s-%s", details["givenName"], core.GetNewUniqueID())
	}
	return true, nil
}

// command to install a new instance of Chemotion
var newInstanceRootCmd = &cobra.Command{
	Use:   "fresh",
	Args:  cobra.NoArgs,
	Short: "Create a new instance of " + core.NameProject,
	RunE: func(cmd *cobra.Command, _ []string) error {
		details := make(map[string]string)
		create, err := processInstanceCreateCmd(cmd, details)
		if err != nil {
			return err
		}
		if !create {
			return nil
		}
		if err := engine.InstanceCreate(details); err != nil {
			return toError("failed to create instance: %w", err)
		}
		core.ShowDone("Successfully created a new instance. Once switched on, it can be found at: %s", "", details["accessAddress"])
		return nil
	},
}

func init() {
	newInstanceRootCmd.Flags().StringP("name", "n", "must.be.given", "Name for the new instance")
	newInstanceRootCmd.Flags().String("use", core.ComposeEmbedded, composeUseHelp("create the instance with"))
	newInstanceRootCmd.Flags().String("address", core.AddressDefault, "Web-address (or hostname) for accessing the instance")
}
