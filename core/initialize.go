package core

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/rs/zerolog"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"
)

// ConfigJSONSchema defines the validation schema for chemOrc's configuration
// file (chem_orc.yml). Embedded directly from schema.json in this same
// package directory — independent of main.go's DefaultConfigsFS (which is
// nil under this package's own tests) so schema validation works
// unconditionally, in tests and real builds alike, with no test fixture
// needed. When editing the schema, edit schema.json, not this file.
//
//go:embed schema.json
var ConfigJSONSchema string

// PendingMigration is set by InitConf when the work folder is chemCLI 0.2's
// ("0.2_to_3.0": chem_cli.yml, no chem_orc.yml), or "" when none is needed.
// InitConf does not prompt or migrate itself: the CLI checks this, confirms with
// the user, and runs the takeover (takeover.TakeOverChemCLI). This keeps prompting
// out of core.
var PendingMigration string

// quietArgs records whether -q/--quiet was on the command line. InitLog reads
// it straight from os.Args, so it holds before the flags are bound to Conf
// (InitConf runs first and can already fail).
var quietArgs bool

// QuietRun reports whether this run is quiet: -q on the command line or
// cli_state.quiet. Quiet runs print nothing; everything goes to the log.
func QuietRun() bool {
	return quietArgs || Conf.GetBool(JoinKey(StateWord, "quiet"))
}

// completionWords are the first words of a command line that the shell runs
// for Tab (cobra's two hidden commands), or that prints a shell's script.
var completionWords = []string{"__complete", "__completeNoDesc", "completion"}

// CompletionRun reports whether this run answers the shell's completion. Such
// a run happens on a key press, unseen: it reads chem_orc.yml if there is
// one and writes, logs, asks and starts nothing.
func CompletionRun() bool {
	return len(os.Args) > 1 && slices.Contains(completionWords, os.Args[1])
}

// initCompletionConf reads chem_orc.yml for a completion run, as far as it
// can be read; without it there is less to suggest.
func initCompletionConf() {
	Conf.SetConfigFile(DefaultConfigFilepath)
	if !ExistingFile(Conf.ConfigFileUsed()) || Conf.ReadInConfig() != nil {
		return
	}
	if CurrentInstance == "" {
		_ = Conf.UnmarshalKey(JoinKey(StateWord, SelectorWord), &CurrentInstance)
	}
}

// quietDebugArgs reports whether the arguments ask for quiet or debug mode,
// as --quiet, --debug or a bundle of short flags (-q, -dq); what follows a
// bare "--" is not a flag.
func quietDebugArgs(args []string) (quiet, debug bool) {
	for _, arg := range args {
		if arg == "--" {
			break
		}
		quiet = quiet || arg == "--quiet" || bundleHas(arg, 'q')
		debug = debug || arg == "--debug" || bundleHas(arg, 'd')
	}
	return quiet, debug
}

// InitLog initializes logging.
func InitLog() {
	if CompletionRun() {
		quietArgs = true
		logMu.Lock()
		logFile, logQuiet, logIface = io.Discard, true, invokedIface()
		buildLoggers()
		logMu.Unlock()
		return
	}
	quiet, debug := quietDebugArgs(os.Args[1:])
	quietArgs = quiet
	// --debug writes debug and trace lines too; trace is dropped when the
	// log rotates.
	if zerolog.SetGlobalLevel(zerolog.InfoLevel); debug {
		if !quiet {
			fmt.Printf("%s started in debug mode! ", NameCLI)
		}
		zerolog.SetGlobalLevel(zerolog.TraceLevel)
		if !quiet {
			fmt.Println("Logger set to Trace level!")
		}
	}
	if helpOrVersionArgs(os.Args[1:]) {
		// Help and version are answered from the binary alone: they leave no
		// trace, and must not create the log in whatever folder they run in.
		logMu.Lock()
		logFile, logQuiet, logIface = io.Discard, quiet, invokedIface()
		buildLoggers()
		logMu.Unlock()
		return
	}
	logFolderCreated, _ := ensureLogFolder(WorkPath(LogFolder))
	if file, err := openRotatingLog(LogPath(LogFilename), LogMaxBytes, LogKeepRotated, warnLogTrouble); err == nil {
		logMu.Lock()
		split := splitLogWriter{main: file}
		if warn, errWarn := openRotatingLog(LogPath(LogWarnFilename), LogWarnMaxBytes, LogWarnKeepRotated, warnLogTrouble); errWarn == nil {
			split.warn = warn
		}
		logFile, logQuiet, logIface = plainLogWriter{split}, quiet, invokedIface()
		buildLoggers()
		logMu.Unlock()
		logFolderMade = logFolderCreated
		// the command line and the run's facts follow in LogRunHeader
	} else {
		fmt.Printf("Failed to write the log file. The application cannot start. Error details:\n%s\n", err)
	}
}

// bundleHas reports whether arg is a bundle of short flags (one dash) in
// which flag is one: not a letter of a value, as in -iquick.
// logFolderMade tells the run header that this run created the log folder.
var logFolderMade bool

func bundleHas(arg string, flag rune) bool {
	if len(arg) < 2 || arg[0] != '-' || arg[1] == '-' {
		return false
	}
	for _, c := range arg[1:] {
		if c == flag {
			return true
		}
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') || strings.ContainsRune(ValueShorthands, c) {
			return false
		}
	}
	return false
}

// bundleAsksHelpOrVersion reports whether arg is a bundle of short flags
// (one dash, letters only) in which h or v is read as a flag: parsing stops
// at a letter that takes a value, as the rest is that value.
func bundleAsksHelpOrVersion(arg string) bool {
	if len(arg) < 3 || arg[0] != '-' || arg[1] == '-' {
		return false
	}
	for _, c := range arg[1:] {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			return false
		}
	}
	for _, c := range arg[1:] {
		if c == 'h' || c == 'v' {
			return true
		}
		if strings.ContainsRune(ValueShorthands, c) {
			return false
		}
	}
	return false
}

// valueFollows reports whether the flag arg takes its value from the next
// argument: --selected-instance, or a short flag (alone or last in a bundle)
// that takes one.
func valueFollows(arg string) bool {
	if arg == "--"+SelectedInstanceFlag {
		return true
	}
	if len(arg) < 2 || arg[0] != '-' || arg[1] == '-' {
		return false
	}
	for i, c := range arg[1:] {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			return false
		}
		if strings.ContainsRune(ValueShorthands, c) {
			return i == len(arg)-2
		}
	}
	return false
}

// helpOrVersionArgs reports whether the command line only asks for help or
// the version: -h or --help or --version or -v (also inside a bundle such as
// -qh) anywhere before a "--", or "help" as the first word.
func helpOrVersionArgs(args []string) bool {
	first := true
	skip := false
	for _, arg := range args {
		if skip { // the value of the flag before, whatever it reads
			skip = false
			continue
		}
		switch arg {
		case "--":
			return false
		case "-h", "--help", "--version", "-v":
			return true
		}
		if bundleAsksHelpOrVersion(arg) {
			return true
		}
		if strings.HasPrefix(arg, "-") {
			skip = valueFollows(arg)
			continue
		}
		if first && arg == "help" {
			return true
		}
		first = false
	}
	return false
}

// InitConf loads the values from the configuration file.
func InitConf() {
	if CompletionRun() {
		initCompletionConf()
		return
	}
	LogDebug("Start: initialize configuration")
	LogDebug("Attempting to read configuration file")
	PendingMigration = ""
	// chemCLI 0.1 folders are not migrated here: refuse one before anything
	// else so that it is never taken for a fresh install; chemCLI 0.2.33
	// converts it. chemCLI 0.2's own procedure copies chemotion-cli.yml to
	// chem_cli.yml and only then says it's "safe to remove" the old file, so a
	// converted folder often keeps it: a leftover next to chem_cli.yml or
	// chem_orc.yml is ignored.
	if ExistingFile(WorkPath(ChemCLI01ConfigFilename)) {
		if !ExistingFile(WorkPath(DefaultConfigFilepath)) && !ExistingFile(WorkPath(ChemCLI02ConfigFilename)) {
			LogFatal(ToError("%s found", ChemCLI01ConfigFilename), "%s", ChemCLI01Refusal)
			return
		}
		LogDebug("Ignoring %s, a leftover of chemCLI 0.1: this folder was converted", ChemCLI01ConfigFilename)
	}
	Conf.SetConfigFile(DefaultConfigFilepath)
	configFileFound := ExistingFile(Conf.ConfigFileUsed())
	if !configFileFound {
		if ExistingFile(ChemCLI02ConfigFilename) {
			LogInfo("A configuration file for chemCLI (chem_cli.yml) was found, but no configuration file for chemOrc (chem_orc.yml) exists.")
			// Flag the takeover; the CLI confirms and runs it (takeover.TakeOverChemCLI).
			PendingMigration = "0.2_to_3.0"
		}
		LogDebug("End: initialize configuration; Config found?: false")
		return
	}

	if err := Conf.ReadInConfig(); err != nil {
		LogFatal(err, "Could not read the configuration file: %s. Please make sure the file is readable.", Conf.ConfigFileUsed())
		return
	}

	if Conf.GetString("version") == "3.0" {
		if err := ValidateConfig(Conf.ConfigFileUsed()); err != nil {
			LogFatal(err, "Configuration file '%s' did not pass schema validation. Please check for errors.", Conf.ConfigFileUsed())
			return
		}
	}

	switch Conf.GetString("version") {
	case ChemCLI01ConfigVersion:
		LogFatal(ToError("%s has version %s", Conf.ConfigFileUsed(), ChemCLI01ConfigVersion), "%s", ChemCLI01Refusal)
		return
	case "2.0", "2.1", "2.2", "2.3":
		LogFatal(ToError("it has version %s; version 2.x configurations must be named chem_cli.yml to be migrated", Conf.GetString("version")), "Cannot use the configuration file %s", Conf.ConfigFileUsed())
	case "3.0":
		if Conf.IsSet(JoinKey(StateWord, SelectorWord)) {
			if CurrentInstance == "" {
				if errUnmarshal := Conf.UnmarshalKey(JoinKey(StateWord, SelectorWord), &CurrentInstance); errUnmarshal != nil {
					LogFatal(errUnmarshal, "Unable to parse the '%s' settings in the configuration file: %s.", JoinKey(StateWord, SelectorWord), Conf.ConfigFileUsed())
				} else if CurrentInstance == "" {
					// no instance selected yet: a first run that recorded only
					// --airgap, or every instance removed
				} else if errIV := InstanceValidate(CurrentInstance); errIV != nil {
					// an instance removed by hand, or a selection an older
					// build saved from a mistyped -i: carry on with nothing
					// selected rather than stop every command
					LogWarn(errIV, "The selected instance '%s' in %s is not an instance (any more); nothing is selected. Choose one with `%s switch`.", CurrentInstance, Conf.ConfigFileUsed(), CommandForCLI)
					CurrentInstance = ""
				}
			}
		}
		if !Conf.IsSet(JoinKey(StateWord, "version")) {
			LogFatal(ToError("the required setting %s is missing", JoinKey(StateWord, "version")), "Cannot use the configuration file %s", Conf.ConfigFileUsed())
		}
	default:
		LogFatal(ToError("its version %q is not supported; please check that you are running the latest version of %s", Conf.GetString("version"), NameCLI), "Cannot use the configuration file %s", Conf.ConfigFileUsed())
	}

	LogDebug("End: initialize configuration; Config found?: %t", configFileFound)
}

// LowercaseKeys recursively converts all map keys to lowercase for normalization.
func LowercaseKeys(val any) any {
	switch m := val.(type) {
	case map[string]any:
		res := make(map[string]any)
		for k, v := range m {
			res[strings.ToLower(k)] = LowercaseKeys(v)
		}
		return res
	case map[any]any:
		res := make(map[string]any)
		for k, v := range m {
			kStr := fmt.Sprintf("%v", k)
			res[strings.ToLower(kStr)] = LowercaseKeys(v)
		}
		return res
	case []any:
		res := make([]any, len(m))
		for i, v := range m {
			res[i] = LowercaseKeys(v)
		}
		return res
	default:
		return val
	}
}

// ValidateConfig reads and validates the configuration file against ConfigJSONSchema.
func ValidateConfig(filePath string) error {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return err
	}
	return ValidateConfigText(data)
}

// ValidateConfigText is ValidateConfig for a configuration not saved yet.
func ValidateConfigText(data []byte) error {
	var parsed map[string]any
	if err := yaml.Unmarshal(data, &parsed); err != nil {
		return ToError("invalid YAML format: %w", err)
	}

	normalized := LowercaseKeys(parsed)

	schema, err := compiledConfigSchema()
	if err != nil {
		return err
	}
	// The schema validates JSON values: round-trip the YAML through JSON so
	// numbers arrive as json.Number.
	asJSON, err := json.Marshal(normalized)
	if err != nil {
		return err
	}
	document, err := jsonschema.UnmarshalJSON(bytes.NewReader(asJSON))
	if err != nil {
		return err
	}

	if err := schema.Validate(document); err != nil {
		verr, ok := errors.AsType[*jsonschema.ValidationError](err)
		if !ok {
			return err
		}
		var errMsgs []string
		for _, unit := range verr.BasicOutput().Errors {
			if unit.Error == nil {
				continue
			}
			where := strings.ReplaceAll(strings.TrimPrefix(unit.InstanceLocation, "/"), "/", ".")
			if where == "" {
				where = "(root)"
			}
			errMsgs = append(errMsgs, where+": "+unit.Error.String())
		}
		return ToError("validation errors:\n- %s", strings.Join(errMsgs, "\n- "))
	}

	return nil
}

// compiledConfigSchema compiles ConfigJSONSchema (JSON Schema draft 7).
func compiledConfigSchema() (*jsonschema.Schema, error) {
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(ConfigJSONSchema))
	if err != nil {
		return nil, err
	}
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft7)
	// an address of its own: a bare name would be taken as a file of the
	// current folder, whose name may hold what an address can't ("%")
	const resource = "embedded:///chem_orc.schema.json"
	if err := compiler.AddResource(resource, doc); err != nil {
		return nil, err
	}
	return compiler.Compile(resource)
}
