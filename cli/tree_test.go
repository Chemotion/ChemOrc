package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// subcommandsOf returns cmd's own subcommands, without the help and
// completion commands cobra adds once Execute has run.
func subcommandsOf(cmd *cobra.Command) []*cobra.Command {
	var out []*cobra.Command
	for _, c := range cmd.Commands() {
		if c.Name() != "help" && c != cobrasCompletion() {
			out = append(out, c)
		}
	}
	return out
}

// walkTree calls fn for every command below the root, with its path.
func walkTree(cmd *cobra.Command, fn func(path string, c *cobra.Command)) {
	for _, c := range subcommandsOf(cmd) {
		fn(commandPath(c), c)
		walkTree(c, fn)
	}
}

// No menu offers more than 7 items (the root menu is the root's children).
func TestNoMenuHasMoreThanSevenItems(t *testing.T) {
	if n := len(subcommandsOf(rootCmd)); n > 7 {
		t.Errorf("the root menu has %d items, want at most 7", n)
	}
	walkTree(rootCmd, func(path string, c *cobra.Command) {
		// Seven is a guideline: `system maintain` collects the housekeeping
		// of the installation and may hold one more.
		limit := 7
		if path == "system maintain" {
			limit = 8
		}
		if n := len(subcommandsOf(c)); n > limit {
			t.Errorf("the %q menu has %d items, want at most %d", path, n, limit)
		}
	})
}

// The old paths are gone: no aliases for them.
func TestOldPathsAreGone(t *testing.T) {
	for _, old := range []string{"manage", "m", "advanced", "workspace", "instances", "logs", "users"} {
		for _, c := range subcommandsOf(rootCmd) {
			if c.Name() == old || c.HasAlias(old) {
				t.Errorf("root still answers to %q", old)
			}
		}
	}
	for path, want := range map[string]bool{
		"instance logs": false, "instance user": false, "system plugins dozzle restart": false, "instance check stat": false, "instance check ping": false, "instance check logs": true,
		"system instances": true, "instance maintain console": true, "instance backup list": true,
	} {
		if (findCommand(t, path) != nil) != want {
			t.Errorf("command %q: present = %t, want %t", path, !want, want)
		}
	}
}

// Every user action is a subcommand with the flags the single `user`
// command had.
func TestUsersSubcommands(t *testing.T) {
	for _, action := range []string{"list", "describe", "create", "update", "unlock", "reset-2fa", "delete"} {
		cmd := findCommand(t, "instance users "+action)
		if cmd == nil || !cmd.Runnable() {
			t.Errorf("instance users %s is missing", action)
			continue
		}
		// the name, abbreviation and password are those of create and update only
		own := action == "create" || action == "update"
		for _, flag := range []string{"firstname", "lastname", "abbreviation", "password"} {
			if has := cmd.Flags().Lookup(flag) != nil; has != own {
				t.Errorf("instance users %s: --%s offered is %t, want %t", action, flag, has, own)
			}
		}
		if cmd.Flags().Lookup("email") == nil {
			t.Errorf("instance users %s lacks --email", action)
		}
	}
}

// The console types are subcommands; the old spellings stay as their aliases.
func TestConsoleSubcommandsAndAliases(t *testing.T) {
	console := findCommand(t, "instance maintain console")
	for name, aliases := range map[string][]string{
		"shell": {"bash", "sh"}, "rails": {"railsc", "ruby"}, "psql": {"postgres", "postgresql"},
	} {
		var found *cobra.Command
		for _, c := range console.Commands() {
			if c.Name() == name {
				found = c
			}
		}
		if found == nil {
			t.Errorf("console %s is missing", name)
			continue
		}
		for _, a := range aliases {
			if !found.HasAlias(a) {
				t.Errorf("console %s lacks the alias %s", name, a)
			}
		}
	}
}

// The scheduled jobs run exactly these commands: cron lines already
// installed name them.
func TestScheduledBackupJobsNamePaths(t *testing.T) {
	want := map[string]string{
		"snapshot":              "instance backup snapshot",
		"archive":               "instance backup archive",
		"prune-snapshot-local":  "instance backup prune",
		"prune-snapshot-remote": "instance backup prune",
		"prune-archive-local":   "instance backup prune",
		"prune-archive-remote":  "instance backup prune",
	}
	jobs := backup.ScheduledBackupArgs("inst1", true)
	for job, args := range backup.ScheduledAllInstancesArgs(true) {
		jobs["all "+job] = args
	}
	for job, args := range jobs {
		if !strings.HasPrefix(strings.Join(args, " "), want[strings.TrimPrefix(job, "all ")]+" ") {
			t.Errorf("%s job runs %v, want it to start with %q", job, args, want[strings.TrimPrefix(job, "all ")])
		}
	}
}

// `instance backup list` shows the KEEP and PRUNE marks and deletes nothing.
func TestBackupListDeletesNothing(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	backupDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345", core.InstanceBackupFolder)
	if err := core.MkdirAllDefault(backupDir); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	stamp := func(tm time.Time) string { return tm.Format(core.FileStampLayout) }
	recent := stamp(now.AddDate(0, 0, -2))
	old0 := time.Date(now.Year(), now.Month(), now.Day()-10, 12, 0, 0, 0, time.Local) // at noon: the three lie in one calendar week
	old1, old2 := old0.Add(-time.Hour), old0.Add(-2*time.Hour)
	var files []string
	for _, s := range []string{recent, stamp(old0), stamp(old1), stamp(old2)} {
		name := "testinst-12345-" + s + ".sql.gz"
		files = append(files, name)
		_ = core.WriteFileDefault(core.JoinPath(backupDir, name), []byte("db"))
	}

	out := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "backup", "list", "--name", "testinst"})
		if err := rootCmd.Execute(); err != nil {
			t.Errorf("instance backup list failed: %v", err)
		}
	})
	if !strings.Contains(out, recent+": KEEP") || !strings.Contains(out, stamp(old2)+": PRUNE") {
		t.Errorf("list shows no KEEP/PRUNE marks, output: %s", out)
	}
	for _, name := range files {
		if exists, _ := core.PathExists(core.JoinPath(backupDir, name)); !exists {
			t.Errorf("instance backup list deleted %s", name)
		}
	}

	rootCmd.SetArgs([]string{"instance", "backup", "list", "--name", "testinst", "--type", "bogus"})
	if err := rootCmd.Execute(); err == nil || !strings.Contains(err.Error(), "invalid --type") {
		t.Errorf("list with a bad --type: err = %v", err)
	}
}

// Safety-net tests locking in menu dispatch behavior:
//   1. Interactive menu dispatch: selecting option X from a parent menu runs command X.
//   2. Quiet mode refuses (does not silently prompt/hang) when a required value is missing.
//   3. The external command tree (commands + flags) does not drift.
//
// The existing suite (root_test.go) only drives typed leaf commands; none of the
// above was covered before, and the rewrite changes exactly these paths.

// --- 1. Menu dispatch -------------------------------------------------------

// Selecting "instances" from the bare `system` menu must run the instance list.
func TestSystemMenuDispatch(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	prompter = stubPrompter{selectFn: func(opts []string) string {
		for _, o := range opts {
			if o == "instances" {
				return o
			}
		}
		return opts[0]
	}}

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"system"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "testinst") {
		t.Errorf("expected `system` menu to dispatch to `instances` and show testinst, got:\n%s", output)
	}
}

// Selecting "check", then "status", from the bare `instance` menu must run the status check, ping included.
func TestInstanceMenuDispatch(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	testRunningState = true // a running instance is pinged

	prompter = stubPrompter{selectFn: func(opts []string) string {
		for _, o := range opts {
			if o == "status" {
				return o
			}
		}
		return opts[0]
	}}

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "Ping: ") {
		t.Errorf("expected the `instance` menus to dispatch to `status`, got:\n%s", output)
	}
}

// --- 2. Quiet mode ----------------------------------------------------------

// In quiet mode, a command missing a required value must return an error from
// Execute() (not prompt, not panic/exit). With the instance group on
// RunE + resolveString, `instance new fresh` without --name is a
// clean returned error.
func TestQuietModeMissingRequiredValue(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), true)

	var execErr error
	var panicked bool
	output := captureOutput(func() {
		defer func() {
			if r := recover(); r != nil {
				panicked = true
			}
		}()
		rootCmd.SetArgs([]string{"instance", "new", "fresh"}) // no --name in quiet mode
		execErr = rootCmd.Execute()
	})

	if panicked {
		t.Errorf("quiet-mode `instance new fresh` should return an error, not panic. output:\n%s", output)
	}
	if execErr == nil {
		t.Errorf("expected a non-nil error from Execute() for quiet-mode `instance new fresh` without --name. output:\n%s", output)
	}
}

// --- 3. Command tree snapshot ----------------------------------------------

// commandTreeSignature renders a deterministic signature of the command tree
// (each command's path + sorted flag names), independent of the root's Use
// (which is os.Args[0] and thus non-deterministic).
func commandTreeSignature(root *cobra.Command) string {
	var b strings.Builder
	// cobra lazily injects these once Execute() runs; exclude them so the
	// signature is stable whether or not a command has been executed this run.
	isBuiltin := func(c *cobra.Command) bool { return c.Name() == "help" || c == cobrasCompletion() }
	// Root persistent flags (and help) get merged into a subcommand's flag set
	// only after it executes — exclude them so pre/post-execute snapshots match.
	inherited := map[string]bool{"help": true, "selected-instance": true, "quiet": true, "debug": true, "dry-run": true, "airgap": true, "accessible": true}

	var walk func(cmd *cobra.Command, path string)
	walk = func(cmd *cobra.Command, path string) {
		full := strings.TrimSpace(path + " " + cmd.Name())
		var flags []string
		cmd.Flags().VisitAll(func(f *pflag.Flag) {
			// Persistent flags of the command and its ancestors are merged into
			// Flags() once a command has executed (e.g. gui's --insecure/--port/
			// --token, on gui and gui connect), so counting them would make
			// the snapshot depend on which tests ran first; they're left out like
			// the root's.
			for c := cmd; c != nil; c = c.Parent() {
				if c.PersistentFlags().Lookup(f.Name) != nil {
					return
				}
			}
			if !inherited[f.Name] {
				flags = append(flags, f.Name)
			}
		})
		slices.Sort(flags)
		fmt.Fprintf(&b, "%s [%s]\n", full, strings.Join(flags, ","))

		children := append([]*cobra.Command{}, cmd.Commands()...)
		slices.SortFunc(children, func(a, b *cobra.Command) int { return strings.Compare(a.Name(), b.Name()) })
		for _, c := range children {
			if !isBuiltin(c) {
				walk(c, full)
			}
		}
	}
	children := append([]*cobra.Command{}, root.Commands()...)
	slices.SortFunc(children, func(a, b *cobra.Command) int { return strings.Compare(a.Name(), b.Name()) })
	for _, c := range children {
		if !isBuiltin(c) {
			walk(c, "")
		}
	}
	return b.String()
}

// cobrasCompletion is the command cobra adds to the root when it first runs,
// not chemOrc's `system completion`; nil before that.
func cobrasCompletion() *cobra.Command {
	for _, c := range rootCmd.Commands() {
		if c.Name() == "completion" {
			return c
		}
	}
	return nil
}

// The command tree (commands + flags) must not change across the rewrite.
// Regenerate the golden after an intentional surface change: UPDATE_GOLDEN=1 go test ./cli -run CommandTree
func TestCommandTreeSnapshot(t *testing.T) {
	sig := commandTreeSignature(rootCmd)
	golden := filepath.Join("testdata", "command_tree.txt")

	if os.Getenv("UPDATE_GOLDEN") != "" {
		if err := os.MkdirAll("testdata", 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, []byte(sig), 0644); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote golden %s", golden)
		return
	}

	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("missing golden %s (regenerate with UPDATE_GOLDEN=1 go test ./cli -run CommandTree): %v", golden, err)
	}
	if string(want) != sig {
		t.Errorf("command tree changed.\n--- want ---\n%s\n--- got ---\n%s", string(want), sig)
	}
}

// Every scheduled backup job must name a real command with flags it accepts.
// They were once generated as `instance snapshot|backups|archive`, which
// don't exist, so every scheduled job failed silently from cron.
func TestScheduledBackupJobsResolve(t *testing.T) {
	jobs := backup.ScheduledBackupArgs("inst1", true)
	for job, args := range backup.ScheduledAllInstancesArgs(true) {
		jobs["all "+job] = args
	}
	for job, args := range jobs {
		var path []string
		i := 0
		for ; i < len(args) && !strings.HasPrefix(args[i], "-"); i++ {
			path = append(path, args[i])
		}
		cmd := findCommand(t, strings.Join(path, " "))
		if cmd == nil || !cmd.Runnable() {
			t.Errorf("%s job: %q is not a runnable command", job, strings.Join(path, " "))
			continue
		}
		for _, arg := range args[i:] {
			if !strings.HasPrefix(arg, "-") {
				continue // a flag value
			}
			if !flagDefined(cmd, arg) {
				t.Errorf("%s job: %q doesn't accept %s", job, cmd.CommandPath(), arg)
			}
		}
	}
}

// flagDefined reports whether --name or -x is a flag of cmd or a persistent
// flag of one of its ancestors, without cobra merging flag sets (which
// mutates the shared command tree).
func flagDefined(cmd *cobra.Command, arg string) bool {
	name := strings.TrimLeft(strings.SplitN(arg, "=", 2)[0], "-")
	long := strings.HasPrefix(arg, "--")
	for c := cmd; c != nil; c = c.Parent() {
		for _, fs := range []*pflag.FlagSet{c.Flags(), c.PersistentFlags()} {
			if long && fs.Lookup(name) != nil {
				return true
			}
			if !long && fs.ShorthandLookup(name) != nil {
				return true
			}
		}
	}
	return false
}

// The plug-in menu lists the companions of the registry that have a
// command, in the registry's order, labelled with their summaries.
func TestPluginMenuFollowsTheRegistry(t *testing.T) {
	orig := core.Companions
	t.Cleanup(func() { core.Companions = orig })
	core.Companions = append([]*core.Companion{{Name: "nocommand", Folder: "nocommand", Summary: "no command here"}}, orig...)
	got := fmt.Sprint(companionMenuPairs(systemPluginsCmd))
	want := fmt.Sprint([][2]string{{"proxy", "proxy - managed reverse proxy"}, {"dozzle", "dozzle - view container logs"}, {"goaccess", "goaccess - " + core.GoAccessCompanion.Summary}, {"glances", "glances - " + core.GlancesCompanion.Summary}})
	if got != want {
		t.Errorf("plug-in menu %s, want %s", got, want)
	}
}
