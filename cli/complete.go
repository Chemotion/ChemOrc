package cli

import (
	"os"
	"slices"
	"strconv"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// What Tab suggests as values. Everything here runs on a key press: it reads
// files of the installation at most, never Docker or the network.

// answerCompletion is Execute for a completion run: cobra's answer and
// nothing around it.
func answerCompletion() error {
	rootCmd.Use = core.NameCLI // the name scripts are made for
	registerCompletions()
	_, err := rootCmd.ExecuteC()
	if err != nil {
		_, _ = os.Stderr.WriteString(err.Error() + "\n")
	}
	return err
}

// suggest gives the values for what is being typed, and what the shell shall
// do besides: complete files, or not.
type suggest func(cmd *cobra.Command) ([]string, cobra.ShellCompDirective)

// values is a suggest for what get returns, without files.
func values(get func() []string) suggest {
	return func(*cobra.Command) ([]string, cobra.ShellCompDirective) {
		return get(), cobra.ShellCompDirectiveNoFileComp
	}
}

func words(list ...string) suggest { return values(func() []string { return list }) }

// files lets the shell complete files and folders.
func files(*cobra.Command) ([]string, cobra.ShellCompDirective) {
	return nil, cobra.ShellCompDirectiveDefault
}

// nothing: the value is the user's own (a name, an address, a number).
func nothing(*cobra.Command) ([]string, cobra.ShellCompDirective) {
	return nil, cobra.ShellCompDirectiveNoFileComp
}

var instanceNames = values(func() []string {
	names := core.AllInstances()
	slices.Sort(names)
	return names
})

func serviceNames(cmd *cobra.Command) ([]string, cobra.ShellCompDirective) {
	return engine.ComposeServiceNames(namedInstance(cmd)), cobra.ShellCompDirectiveNoFileComp
}

var configNames = values(config.AllowedConfigNames)

// argSuggestions are the positional values by command, in their order;
// a command that is not here takes none, or none that can be known.
var argSuggestions = map[string][]suggest{
	"switch":                                {instanceNames},
	"instance maintain files in":            {files},
	"system plugins sign-in shibboleth idp": {files},
	"instance maintain files out":           {nothing, files},
	"instance settings config view":         {configNames},
	"instance settings config set":          {configNames},
	"instance settings config delete":       {configNames},
	"instance settings services enable":     {serviceNames},
	"instance settings services disable":    {serviceNames},
	"instance settings services address":    {serviceNames, words(addressHere)},
	"instance settings services version":    {serviceNames},
	"instance settings services rollback":   {serviceNames},
	"system completion enable":              {words(core.CompletionShells...)},
	"system completion disable":             {words(core.CompletionShells...)},
	"system maintain files view":            {files},
	"system maintain files edit":            {files},
	"system maintain parcel import":         {files},
	"system maintain parcel load":           {files},
	"system maintain parcel upgrade":        {files},
}

// newInstanceCommands take the name of an instance that does not exist yet.
var newInstanceCommands = []string{"instance new fresh", "instance new from-backup", "instance new duplicate", "instance new duplicate local", "system maintain parcel import"}

// periodWords are the periodicities of a scheduled backup.
var periodWords = []string{"disabled", "hourly", "daily", "weekly", "monthly"}

// fileFlags are the flags whose value is a file or folder of this machine.
var fileFlags = []string{
	flagKeyFile, flagOutput, flagScan, flagCredentialsFile, flagStorageLoginsFile, flagStorageKeyFile, flagArchivePasswordFile, flagAdminPasswordFile, flagFolderPath,
	"db", "data", "folder", "settings", "secrets", "from", "out", "output", "request", flagSave, flagSecretFile,
	flagSSLCert, flagSSLKey, flagSSLChain, "password-file", "url-file", flagMessageFile,
}

// flagSuggestion is what Tab offers as the value of a flag of the command at
// path.
func flagSuggestion(path, flag string) suggest {
	if slices.ContainsFunc(core.BackupPlaces, func(place string) bool { return flag == pruneFlag(place) }) {
		return words(periodWords...)
	}
	switch flag {
	case flagPlace:
		return words(core.BackupPlaces...)
	case "selected-instance", "instance":
		return instanceNames
	case "name":
		if slices.Contains(newInstanceCommands, path) {
			return nothing
		}
		return instanceNames
	case "service":
		return serviceNames
	case "snapshot", "archive":
		return words(periodWords...)
	case "type":
		if path == "system plugins proxy configure" {
			return words(validProxyTypes...)
		}
		return words("snapshot", "archive")
	case "ssl-type":
		return words(core.ProxySSLTypes...)
	case flagKeyBits:
		var bits []string
		for _, b := range core.ShibbolethSPKeyBitsAllowed {
			bits = append(bits, strconv.Itoa(b))
		}
		return words(bits...)
	case "format":
		return words(core.ParcelFormats...)
	case "platform":
		return words(core.SupportedPlatforms...)
	case "level":
		return words("trace", "debug", "info", "warn", "error")
	case "section":
		return words("shared", "production")
	}
	if flag == "use" {
		return func(*cobra.Command) ([]string, cobra.ShellCompDirective) {
			return []string{core.ComposeEmbedded}, cobra.ShellCompDirectiveDefault
		}
	}
	if slices.Contains(fileFlags, flag) {
		return files
	}
	return nothing
}

// argSuggestion is what Tab offers as the positional value after n others.
func argSuggestion(path string, n int) suggest {
	if path == "instance settings patch add" {
		return files // any number of them
	}
	if list := argSuggestions[path]; n < len(list) {
		return list[n]
	}
	return nothing
}

// registerCompletions gives every command and flag of the tree its
// suggestions. Done only in a completion run.
func registerCompletions() {
	var walk func(cmd *cobra.Command)
	walk = func(cmd *cobra.Command) {
		path := commandPath(cmd)
		if !cmd.HasSubCommands() {
			cmd.ValidArgsFunction = func(c *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
				return answerWith(argSuggestion(path, len(args)), c)
			}
		}
		cmd.LocalFlags().VisitAll(func(f *pflag.Flag) {
			if f.Value.Type() == "bool" {
				return
			}
			// an error only says that the flag has its suggestions already
			_ = cmd.RegisterFlagCompletionFunc(f.Name, func(c *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
				return answerWith(flagSuggestion(path, f.Name), c)
			})
		})
		for _, sub := range cmd.Commands() {
			walk(sub)
		}
	}
	walk(rootCmd)
}

// answerWith runs a suggestion; whatever goes wrong in it means no values.
func answerWith(s suggest, cmd *cobra.Command) (list []string, directive cobra.ShellCompDirective) {
	defer func() {
		if recover() != nil {
			list, directive = nil, cobra.ShellCompDirectiveNoFileComp
		}
	}()
	return s(cmd)
}
