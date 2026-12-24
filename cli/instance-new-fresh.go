package cli

import (
	"slices"
	"strconv"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/proxy"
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
			addr, err := promptAddress("Please enter the web-address (e.g. https://eln.example.org or http://eln.example.org:4100)")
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

// startNewInstance turns a new instance on once its images are there.
var startNewInstance = engine.InstanceStart

// freshExtras gathers what `instance new fresh` lets one choose beyond the
// name, address and compose file: the host port, the optional services and
// whether to turn the instance on when it is made. Flags answer first; with
// none given the questions are asked together, behind one yes/no, and
// quiet mode takes the defaults (a free port, every service, start).
// It puts the port into details["accessAddress"], sets DetailServiceModel and returns
// whether to start.
func freshExtras(cmd *cobra.Command, details map[string]string) (start bool, err error) {
	start = !flagOn(cmd, "no-start")
	port, services := 0, []string(nil)
	if flagChanged(cmd, "port") {
		port, _ = cmd.Flags().GetInt("port")
	}
	if flagChanged(cmd, "skip-service") {
		services, _ = cmd.Flags().GetStringSlice("skip-service")
	}
	if !quietMode() && !flagChanged(cmd, "port") && !flagChanged(cmd, "skip-service") {
		want, err := prompter.Confirm("Choose the port and the optional services yourself", false)
		if err != nil {
			return false, err
		}
		if want {
			if port, err = promptNewInstancePort(); err != nil {
				return false, err
			}
			if services, err = promptSkippedServices(); err != nil {
				return false, err
			}
		}
	}
	if !quietMode() && !flagChanged(cmd, "no-start") {
		if start, err = prompter.Confirm("Start the instance when its images are downloaded", true); err != nil {
			return false, err
		}
	}
	if flagChanged(cmd, "port") {
		if port < 1 || port > int(core.MaxPort) {
			return false, toError("--port must be between 1 and %d", core.MaxPort)
		}
	}
	if port > 0 {
		details["accessAddress"] = core.AddressWithPort(details["accessAddress"], port)
	}
	noProxy, err := freshNoProxy(cmd, details["accessAddress"])
	if err != nil {
		return false, err
	}
	if noProxy {
		details[engine.DetailNoProxy] = "true"
	}
	if details[engine.DetailServiceModel], err = engine.ServiceModelWithout(services); err != nil {
		return false, toError("cannot leave out the services: %w", err)
	}
	return start, nil
}

// freshNoProxy says whether the new instance is kept out of the reverse
// proxy: --no-proxy (its value), else asked (default no) when a proxy is set up and the
// address has a public host name, the only case the proxy routes.
func freshNoProxy(cmd *cobra.Command, address string) (bool, error) {
	if flagChanged(cmd, flagNoProxy) {
		return flagOn(cmd, flagNoProxy), nil
	}
	settings, ok := proxy.ReadProxySettings()
	if quietMode() || !ok || !core.IsPublicHost(core.GetHost(address)) {
		return false, nil
	}
	routed, err := prompter.Confirm("Reach the instance through the reverse proxy ("+settings.Type+")? No: at its own port", true)
	return !routed, err
}

// promptNewInstancePort asks for the host port; empty means a free one.
func promptNewInstancePort() (int, error) {
	text, err := prompter.String("Host port for the instance (leave empty to pick a free one)", func(v string) error {
		if v == "" {
			return nil
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > int(core.MaxPort) {
			return toError("a port is a number from 1 to %d", core.MaxPort)
		}
		return engine.CheckNewInstancePort(uint64(n))
	})
	if err != nil || text == "" {
		return 0, err
	}
	return strconv.Atoi(text)
}

// promptSkippedServices lists the optional services, all ticked, and returns
// the ones the user unticks: they are left out and their images not downloaded.
func promptSkippedServices() ([]string, error) {
	optional := engine.OptionalServices()
	labels := make([]string, len(optional))
	ticked := make([]bool, len(optional))
	for i, s := range optional {
		labels[i], ticked[i] = s.Name+": "+s.Purpose, true
	}
	kept, err := prompter.MultiSelect("Optional services to install (the others can be switched on later)", labels, ticked)
	if err != nil {
		return nil, err
	}
	var skipped []string
	for i, s := range optional {
		if !slices.Contains(kept, i) {
			skipped = append(skipped, s.Name)
		}
	}
	return skipped, nil
}

// command to install a new instance of Chemotion
var newInstanceRootCmd = &cobra.Command{
	Use:         "fresh",
	Annotations: traits(namesNewInstance),
	Args:        cobra.NoArgs,
	Short:       "Create a new instance of " + core.NameProject,
	RunE: func(cmd *cobra.Command, _ []string) error {
		details := make(map[string]string)
		create, err := processInstanceCreateCmd(cmd, details)
		if err != nil {
			return err
		}
		if !create {
			return nil
		}
		start, err := freshExtras(cmd, details)
		if err != nil {
			return err
		}
		admin, err := freshAdmin(cmd, start)
		if err != nil {
			return err
		}
		if err := engine.InstanceCreate(details); err != nil {
			return toError("failed to create instance: %w", err)
		}
		if start {
			if err := startNewInstance(details["givenName"]); err != nil {
				return err
			}
			core.ShowDone("Successfully created and started a new instance. It can be found at: %s", "", details["accessAddress"])
			setUpGivenAdmin(details["givenName"], admin)
			return nil
		}
		core.ShowDone("Successfully created a new instance. Once switched on, it can be found at: %s", "", details["accessAddress"])
		return nil
	},
}

func init() {
	newInstanceRootCmd.Flags().StringP("name", "n", "must.be.given", "Name for the new instance")
	newInstanceRootCmd.Flags().String("use", core.ComposeEmbedded, composeUseHelp("create the instance with"))
	newInstanceRootCmd.Flags().Int("port", 0, "Host port for the instance (default: a free one is picked)")
	newInstanceRootCmd.Flags().StringSlice("skip-service", nil, "Optional service to leave out, with its images not downloaded; it can be switched on later (repeat or comma-separate)")
	newInstanceRootCmd.Flags().Bool("no-start", false, "Create the instance without turning it on once its images are downloaded")
	newInstanceRootCmd.Flags().String("address", core.AddressDefault, "Web-address (or hostname) for accessing the instance")
	newInstanceRootCmd.Flags().Bool(flagNoProxy, false, "Keep the instance out of the reverse proxy: it is reached at its own port, also with a public host name (change it later with `instance settings address --route`)")
	addAdminFlags(newInstanceRootCmd)
}
