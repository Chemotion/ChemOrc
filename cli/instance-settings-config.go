package cli

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/spf13/cobra"
)

var configInstanceCmd = &cobra.Command{
	Use:         "config",
	Annotations: traits(readOnly),
	Short:       "Manage configuration files for an instance",
	Args:        cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runMenu(cmd, subItems(cmd, "list", "view", "set", "test-mail", "delete"), "Choose a config operation:")
	},
}

var configListCmd = &cobra.Command{
	Use:         "list",
	Annotations: traits(readOnly),
	Short:       "List the ELN config files chemOrc edits and whether the instance has its own copy",
	Long: "List the ELN config files chemOrc edits. A file the instance has a copy of (in shared/pullin) " +
		"replaces the eln image's own file at every start; the others are the image's. " +
		"Each file is edited key by key with `config set --key --value`, except " + core.WelcomeMessageFile + ", the text on the ELN's start page, which is one text.",
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		instanceName, err := targetInstance(cmd)
		if err != nil {
			return err
		}
		configs, err := config.ListInstanceConfigs(instanceName)
		if err != nil {
			return toError("failed to list configuration files for instance %s: %w", instanceName, err)
		}
		core.ZBoth.Info().Msgf("Configuration files for instance %s:", instanceName)
		for _, c := range configs {
			status := "the image's own file"
			if c.Exists {
				status = "the instance's copy (replaces the image's file)"
			}
			if c.Name == core.WelcomeMessageFile {
				status = "no text of its own"
				if c.Exists {
					status = "the instance has a text"
				}
				consolef("  - %s: %s; edited as a whole\n", c.Name, status)
				continue
			}
			consolef("  - %s: %s; edited key by key\n", c.Name, status)
		}
		return nil
	},
}

var configViewCmd = &cobra.Command{
	Use:         "view [filename]",
	Annotations: traits(readOnly),
	Short:       "View an ELN config file: the settings the ELN reads",
	Long: "View an ELN config file: the settings the ELN reads from it (shared with production laid over it). " +
		"With --sections the two sections are shown apart, and a shared key that production overrides is marked. " +
		"For " + core.WelcomeMessageFile + " it shows the text.",
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		instanceName, err := targetInstance(cmd)
		if err != nil {
			return err
		}
		filename := ""
		if len(args) > 0 {
			filename = args[0]
		} else if quietMode() {
			return toError("a filename must be provided in quiet mode")
		} else {
			if filename, err = prompter.Select("Choose a file to view:", config.AllowedConfigNames()); err != nil {
				return err
			}
		}

		if err := config.CheckEditable(filename); err != nil {
			return toError("%w", err)
		}
		if filename == core.WelcomeMessageFile {
			return viewWelcomeMessage(cmd, instanceName)
		}
		kind, ok := config.ConfigKindForFilename(filename)
		if !ok {
			return toError("%s is not a file the config commands edit", filename)
		}
		if flagVal(cmd, "sections") == "true" {
			return viewSections(instanceName, kind, filename)
		}
		cfg, err := config.GetStructuredConfig(instanceName, kind)
		if err != nil {
			return toError("failed to read structured config %s: %w", filename, err)
		}
		if len(cfg) == 0 {
			core.ZBoth.Warn().Msgf("File %s is empty or does not exist.", filename)
			return nil
		}
		consolef("--- Settings the ELN reads from %s ---\n", filename)
		for _, line := range flattenStructuredConfig(cfg) {
			consoleln(core.SafeForTerminal(line))
		}
		consolef("---------------------\n")
		return nil
	},
}

// viewSections prints a file's shared and production sections apart, each
// with a heading, in the lines `config view` shows; a shared key production
// has its own value for is marked.
func viewSections(instanceName, kind, filename string) error {
	secs, err := config.GetConfigSections(instanceName, kind)
	if err != nil {
		return toError("failed to read the sections of %s: %w", filename, err)
	}
	if len(secs.Shared) == 0 && len(secs.Production) == 0 {
		core.ZBoth.Warn().Msgf("File %s is empty or does not exist.", filename)
		return nil
	}
	production := map[string]bool{}
	for key := range flattenStructuredPairs(secs.Production) {
		production[key] = true
	}
	consolef("--- %s: shared (every environment) ---\n", filename)
	printSection(secs.Shared, production)
	consolef("--- %s: production (only what the ELN runs as) ---\n", filename)
	printSection(secs.Production, nil)
	consolef("---------------------\n")
	return nil
}

// printSection prints one section's lines; a key in overridden gets a note.
func printSection(m map[string]any, overridden map[string]bool) {
	pairs := flattenStructuredPairs(m)
	var lines []string
	for key, line := range pairs {
		if overridden[key] {
			line += "  (production has its own)"
		}
		lines = append(lines, line)
	}
	slices.Sort(lines)
	for _, line := range lines {
		consoleln(core.SafeForTerminal(line))
	}
}

// flattenStructuredConfig renders a structured config's (possibly nested) map
// as a sorted list of "dotted.key: value" lines, for `instance settings config
// view`. A dot inside a key is written \. (as `config set --key` takes it);
// lists are shown as JSON, which `config set --value` takes back.
func flattenStructuredConfig(m map[string]any) []string {
	lines := []string{}
	for _, line := range flattenStructuredPairs(m) {
		lines = append(lines, line)
	}
	slices.Sort(lines)
	return lines
}

// flattenStructuredPairs is flattenStructuredConfig's lines by their dotted
// key.
func flattenStructuredPairs(m map[string]any) map[string]string {
	lines := map[string]string{}
	escape := strings.NewReplacer(`\`, `\\`, `.`, `\.`)
	var walk func(prefix string, v any)
	walk = func(prefix string, v any) {
		switch x := v.(type) {
		case map[string]any:
			if len(x) == 0 {
				if prefix != "" {
					lines[prefix] = fmt.Sprintf("%s: {}", prefix)
				}
				return
			}
			for k, vv := range x {
				key := escape.Replace(k)
				if prefix != "" {
					key = prefix + "." + key
				}
				walk(key, vv)
			}
		case []any:
			b, err := json.Marshal(x)
			if err != nil {
				lines[prefix] = fmt.Sprintf("%s: %v", prefix, x)
				return
			}
			lines[prefix] = fmt.Sprintf("%s: %s", prefix, b)
		case nil:
			lines[prefix] = fmt.Sprintf("%s: ~", prefix)
		default:
			lines[prefix] = fmt.Sprintf("%s: %v", prefix, x)
		}
	}
	walk("", m)
	return lines
}

// offerConfigRestart mirrors cli/system-plugins-dozzle.go's dozzleConfigureCmd
// restart-after-configure precedent: only offer a restart when the instance
// was running before the change AND the change actually altered the
// rendered file's content. Auto-confirmed in --quiet mode via resolveConfirm.
func offerConfigRestart(instanceName string, wasRunning, changed bool) error {
	if !wasRunning || !changed || core.DryRun() {
		return nil
	}
	restart, err := resolveConfirm(fmt.Sprintf("Instance %s is running and its configuration changed — restart it now to apply the changes?", instanceName), true)
	if err != nil {
		return err
	}
	if restart {
		return engine.InstanceRestart(instanceName)
	}
	return nil
}

var configSetCmd = &cobra.Command{
	Use:   "set [filename]",
	Short: "Set one key of an ELN config file, or the welcome message",
	Long: "Set one key of an ELN config file, starting from the instance's copy or the image's file. " +
		"For .env, without --key, chemOrc asks about the ELN's settings (accounts, e-mail and others) group by group, " +
		"explains each one and saves the answers together; a password you leave empty stays as it is. " +
		"For " + core.WelcomeMessageFile + ", the text (Markdown) on the ELN's start page, give a file with --file, or write it in the editor that opens; " +
		"a running ELN shows it at once.",
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		instanceName, err := targetInstance(cmd)
		if err != nil {
			return err
		}
		filename := ""
		if len(args) > 0 {
			filename = args[0]
		} else if quietMode() {
			return toError("a filename must be provided in quiet mode")
		} else {
			if filename, err = prompter.Select("Choose a file to edit:", config.AllowedConfigNames()); err != nil {
				return err
			}
		}

		if err := config.CheckEditable(filename); err != nil {
			return toError("%w", err)
		}
		if filename == core.WelcomeMessageFile {
			return setWelcomeMessage(cmd, instanceName)
		}
		if flagChanged(cmd, flagMessageFile) {
			return toError("--%s is for %s only; %s is edited key by key", flagMessageFile, core.WelcomeMessageFile, filename)
		}
		kind, ok := config.ConfigKindForFilename(filename)
		if !ok {
			return toError("%s is not a file the config commands edit", filename)
		}
		if flagChanged(cmd, "value") && !flagChanged(cmd, "key") {
			return toError("--value needs --key: which key gets it")
		}
		if filename == core.InstanceEnvFilename && !quietMode() && !flagChanged(cmd, "key") {
			q, err := newEnvQuestions(instanceName)
			if err != nil {
				return err
			}
			return q.run()
		}
		key, err := resolveString(cmd, "key", "Enter the config key to set (dotted, e.g. chemspectra.url):", textValidate)
		if err != nil {
			return err
		}
		var value string
		if core.IsSecretName(key) && !flagChanged(cmd, "value") && !quietMode() {
			value, err = hiddenInput("Enter the value (it is not shown):")
		} else {
			value, err = resolveString(cmd, "value", "Enter the value:", nil)
		}
		if err != nil {
			return err
		}

		if filename == core.InstanceEnvFilename {
			warnEnvKey(key, value)
		}
		wasRunning := core.InstanceStatus(instanceName) == core.StatusUp
		changed, err := config.SetStructuredConfigValue(instanceName, kind, key, value, flagVal(cmd, "section"))
		if err != nil {
			return toError("failed to set config key %s in %s: %w", key, filename, err)
		}
		core.ShowDone("Configuration key %s successfully set in %s for instance %s.", "set configuration key %s in %s for instance %s", key, filename, instanceName)
		if flagVal(cmd, "section") == "shared" {
			warnProductionWins(instanceName, kind, key, filename)
		}

		return offerConfigRestart(instanceName, wasRunning, changed)
	},
}

// warnProductionWins says when a key set in the shared section has no effect,
// because the production section, which the ELN runs as, has its own value.
func warnProductionWins(instanceName, kind, key, filename string) {
	secs, err := config.GetConfigSections(instanceName, kind)
	if err != nil {
		core.ZLog.Warn().Err(err).Str("instance", instanceName).Str("file", filename).Msg("Could not check whether production has its own value")
		return
	}
	var own []string
	for name := range flattenStructuredPairs(secs.Production) {
		if name == key || strings.HasPrefix(name, key+".") || strings.HasPrefix(key, name+".") {
			own = append(own, name)
		}
	}
	if len(own) == 0 {
		return
	}
	slices.Sort(own)
	core.ZBoth.Warn().Str("instance", instanceName).Msgf("The production section of %s has its own value for %s, and the ELN uses that one: set the key with --section production to change what the ELN reads.", filename, strings.Join(own, ", "))
}

var configDeleteCmd = &cobra.Command{
	Use:   "delete [filename]",
	Short: "Give an instance the eln image's own config file back",
	Long: "Give an instance the eln image's own config file back: chemOrc writes the image's file into the app volume " +
		"(the copy the ELN reads) and removes the instance's copy in shared/pullin. " +
		"It accepts only the names `instance settings config list` shows: config/<file>.yml (e.g. config/spectra.yml) " +
		"or .env; any other path is refused. For " + core.WelcomeMessageFile + " it removes the text from the start page, without a restart. With --key, only that key of a file edited key by key gets the value the " +
		"image's file has (or goes, when the image's file doesn't have it); the rest of the file stays.",
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		instanceName, err := targetInstance(cmd)
		if err != nil {
			return err
		}
		filename := ""
		if len(args) > 0 {
			filename = args[0]
		} else if quietMode() {
			return toError("a filename must be provided in quiet mode")
		} else {
			configs, _ := config.ListInstanceConfigs(instanceName)
			var options []string
			for _, c := range configs {
				if c.Exists {
					options = append(options, c.Name)
				}
			}
			if len(options) == 0 {
				return toError("no config files exist to delete")
			}
			if filename, err = prompter.Select("Choose a file to delete:", options); err != nil {
				return err
			}
		}

		// refuse an unknown or non-editable name before asking to confirm
		if err := config.CheckEditable(filename); err != nil {
			return toError("cannot delete %s: %w", filename, err)
		}
		if filename == core.WelcomeMessageFile {
			return deleteWelcomeMessage(cmd, instanceName)
		}

		if flagChanged(cmd, "section") && !flagChanged(cmd, "key") {
			return toError("--section goes with --key: the whole file has no sections to pick from")
		}
		if kind, ok := config.ConfigKindForFilename(filename); ok && flagChanged(cmd, "key") {
			key := flagVal(cmd, "key")

			if !quietMode() {
				ok, err := prompter.Confirm(fmt.Sprintf("Give key %s of %s the image's value back?", key, filename), false)
				if err != nil {
					return err
				}
				if !ok {
					core.ZBoth.Info().Msg("Operation cancelled.")
					return nil
				}
			}

			wasRunning := core.InstanceStatus(instanceName) == core.StatusUp
			changed, err := config.DeleteStructuredConfigKey(instanceName, kind, key, flagVal(cmd, "section"))
			if err != nil {
				return toError("failed to delete config key %s from %s: %w", key, filename, err)
			}
			core.ShowDone("Configuration key %s of %s has the image's value again for instance %s.", "give configuration key %s of %s the image's value again for instance %s", key, filename, instanceName)

			return offerConfigRestart(instanceName, wasRunning, changed)
		}

		if !quietMode() {
			ok, err := prompter.Confirm(fmt.Sprintf("Give %s the image's own %s back? Your changes to it are lost.", instanceName, filename), false)
			if err != nil {
				return err
			}
			if !ok {
				core.ZBoth.Info().Msg("Operation cancelled.")
				return nil
			}
		}

		wasRunning := core.InstanceStatus(instanceName) == core.StatusUp
		if err := config.DeleteInstanceConfig(instanceName, filename); err != nil {
			return toError("failed to restore config file %s: %w", filename, err)
		}
		core.ShowDone(toSprintf("Instance %s has the eln image's own %s again.", instanceName, filename), "")
		return offerConfigRestart(instanceName, wasRunning, true)
	},
}

// configSectionHelp is the help of --section.
const configSectionHelp = "Section of the file to change: shared (every environment) or production (only what the ELN runs as); without it chemOrc picks the one the ELN reads the key from"

func init() {
	configInstanceCmd.Flags().StringP("name", "n", "", "Name of the instance")
	configListCmd.Flags().StringP("name", "n", "", "Name of the instance")
	configViewCmd.Flags().StringP("name", "n", "", "Name of the instance")
	configViewCmd.Flags().Bool("sections", false, "Show the shared and production sections apart, marking a shared key that production overrides")
	configSetCmd.Flags().StringP("name", "n", "", "Name of the instance")
	configSetCmd.Flags().String("key", "", "Dotted config key to set, for files edited key by key (e.g. chemspectra.url; write a dot inside a key part as \\., a number picks a list entry)")
	configSetCmd.Flags().String("value", "", "Value to set --key to; text starting with [ or { is YAML (a list or a mapping)")
	configSetCmd.Flags().String("section", "", configSectionHelp)
	configSetCmd.Flags().String(flagMessageFile, "", "File with the text for "+core.WelcomeMessageFile+" (Markdown)")
	configDeleteCmd.Flags().StringP("name", "n", "", "Name of the instance")
	configDeleteCmd.Flags().String("key", "", "Dotted config key to give the image's value back, leaving the rest of the file intact (files edited key by key only)")
	configDeleteCmd.Flags().String("section", "", configSectionHelp)

	configInstanceCmd.AddCommand(configListCmd)
	configInstanceCmd.AddCommand(configViewCmd)
	configInstanceCmd.AddCommand(configSetCmd)
	configInstanceCmd.AddCommand(configDeleteCmd)

}
