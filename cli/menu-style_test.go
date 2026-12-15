package cli

import (
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	prompt "charm.land/huh/v2"
	"github.com/Chemotion/chemOrc/core"
	"github.com/spf13/cobra"
)

// Every command that does something has a category, and only those do: the
// menus (the commands with subcommands) are catMenu and are not listed.
func TestEveryItemHasACategory(t *testing.T) {
	seen := map[string]bool{}
	walkTree(rootCmd, func(path string, c *cobra.Command) {
		seen[path] = true
		cat, listed := commandCategories[path]
		isMenu := len(subcommandsOf(c)) > 0 && path != "gui" // `gui` starts the dashboard
		switch {
		case isMenu && listed:
			t.Errorf("the menu %q is listed with a category (%d); only commands that do something are", path, cat)
		case !isMenu && !listed:
			t.Errorf("the command %q has no category in commandCategories", path)
		case !isMenu && (cat < catDiagnostic || cat > catAttention):
			t.Errorf("the command %q has the invalid category %d", path, cat)
		}
	})
	for path := range commandCategories {
		if !seen[path] {
			t.Errorf("commandCategories lists %q, which is not in the command tree", path)
		}
	}
}

// The colours are the user's: blue, green, yellow, red.
func TestCategoryColors(t *testing.T) {
	for cat, want := range map[category]string{
		catDiagnostic: core.MenuColorDiagnostic, catUpgrade: core.MenuColorUpgrade,
		catChanges: core.MenuColorChanges, catAttention: core.MenuColorAttention, catMenu: "",
	} {
		if got := categoryColor(cat, false); got != want {
			t.Errorf("categoryColor(%d) = %q, want %q", cat, got, want)
		}
	}
	for _, c := range []struct {
		path string
		want category
	}{
		{"instance check status", catDiagnostic}, {"instance backup snapshot", catChanges},
		{"instance backup prune", catAttention}, {"system maintain update", catUpgrade},
		{"instance", catMenu},
	} {
		if got := itemCategory(menuItem{c.path, strings.Fields(c.path)}); got != c.want {
			t.Errorf("itemCategory(%q) = %d, want %d", c.path, got, c.want)
		}
	}
}

// `upgrade` is green, and red for an instance below ELN 4 (the state wins).
func TestUpgradeIsRedBelowELN4(t *testing.T) {
	upgrade := menuItem{"upgrade", []string{"instance", "upgrade"}}

	elnGuardSetup(t, "complat/chemotion:eln-4.0.2")
	if got := itemCategory(upgrade); got != catUpgrade {
		t.Errorf("upgrade on an ELN 4 instance has category %d, want %d (green)", got, catUpgrade)
	}
	core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "image"), "complat/chemotion:eln-3.1.5")
	if got := itemCategory(upgrade); got != catAttention {
		t.Errorf("upgrade on an ELN 3.1.5 instance has category %d, want %d (red)", got, catAttention)
	}
	if categoryColor(itemCategory(upgrade), false) != core.MenuColorAttention {
		t.Error("upgrade below ELN 4 is not shown in the attention colour")
	}
	// other items keep their own category
	if got := itemCategory(menuItem{"status", []string{"instance", "check", "status"}}); got != catDiagnostic {
		t.Errorf("status changed category to %d below ELN 4", got)
	}
}

// A label is shown in its colour; a menu's label is left alone.
func TestMenuLabelIsColoured(t *testing.T) {
	defer func(f func() bool) { core.NoColorTerminal = f }(core.NoColorTerminal)
	core.NoColorTerminal = func() bool { return false }
	plain := menuLabel(menuItem{"check", []string{"instance", "check"}})
	if plain != "check" {
		t.Errorf("a menu label should be plain, got %q", plain)
	}
	coloured := menuLabel(menuItem{"status", []string{"instance", "check", "status"}})
	if !strings.Contains(coloured, "status") || !strings.Contains(coloured, "\x1b[") {
		t.Errorf("a diagnostic label should carry colour codes, got %q", coloured)
	}
}

// runMenu hands a prompter that can show styled choices the coloured labels
// (with the plain labels as the values) and dispatches on the value.
type styledStub struct {
	stubPrompter
	got []styledOption
}

func (s *styledStub) SelectStyled(_ string, options []styledOption) (string, error) {
	s.got = options
	return core.ColoredExit, nil
}

func TestRunMenuOffersStyledChoices(t *testing.T) {
	defer func(f func() bool) { core.NoColorTerminal = f }(core.NoColorTerminal)
	core.NoColorTerminal = func() bool { return false }
	t.Cleanup(testSetup(t))
	stub := &styledStub{}
	prompter = stub
	_ = runMenu(rootCmd, []menuItem{
		{"status", []string{"instance", "check", "status"}},
		{"prune", []string{"instance", "backup", "prune"}},
		{"check", []string{"instance", "check"}},
	}, "")
	if len(stub.got) != 4 { // three items and exit
		t.Fatalf("got %d choices, want 4: %+v", len(stub.got), stub.got)
	}
	for i, want := range []string{"status", "prune", "check"} {
		if stub.got[i].value != want {
			t.Errorf("choice %d has value %q, want %q", i, stub.got[i].value, want)
		}
	}
	if stub.got[0].display == "status" || stub.got[1].display == "prune" || stub.got[0].display == stub.got[1].display {
		t.Errorf("the diagnostic and attention items should be shown in different colours: %q, %q", stub.got[0].display, stub.got[1].display)
	}
	if stub.got[2].display != "check" {
		t.Errorf("a menu should be shown plain, got %q", stub.got[2].display)
	}
}

// colourTerminal makes the colour detection report a terminal with colour
// (or without) for the test.
func colourTerminal(t *testing.T, colour bool) {
	t.Helper()
	orig := core.NoColorTerminal
	core.NoColorTerminal = func() bool { return !colour }
	t.Cleanup(func() { core.NoColorTerminal = orig })
}

// unexportedBool reads a private bool field (huh keeps its accessible flag private).
func unexportedBool(t *testing.T, v any, field string) bool {
	t.Helper()
	f := reflect.ValueOf(v).Elem().FieldByName(field)
	if !f.IsValid() {
		t.Fatalf("%T has no field %q (huh changed?)", v, field)
	}
	return f.Bool()
}

// In accessible mode every item of a menu carries the marker of its category.
func TestAccessibleMarkers(t *testing.T) {
	colourTerminal(t, false) // no colour codes: the label is just marker + text
	t.Cleanup(testSetup(t))
	core.Conf.Set(core.JoinKey(core.StateWord, "accessible"), true)

	for _, c := range []struct {
		item   menuItem
		marker string
	}{
		{menuItem{"status", []string{"instance", "check", "status"}}, "--"},
		{menuItem{"update", []string{"system", "maintain", "update"}}, "++"},
		{menuItem{"snapshot", []string{"instance", "backup", "snapshot"}}, "??"},
		{menuItem{"prune", []string{"instance", "backup", "prune"}}, "!!"},
	} {
		if got, want := menuLabel(c.item), c.marker+" "+c.item.label; got != want {
			t.Errorf("accessible label = %q, want %q", got, want)
		}
	}
	if got := menuLabel(menuItem{"check", []string{"instance", "check"}}); got != "check" {
		t.Errorf("a menu has no marker, got %q", got)
	}

	// not accessible: no marker
	core.Conf.Set(core.JoinKey(core.StateWord, "accessible"), false)
	colourTerminal(t, true)
	if got := menuLabel(menuItem{"prune", []string{"instance", "backup", "prune"}}); strings.Contains(got, "!!") {
		t.Errorf("a marker without accessible mode: %q", got)
	}
}

// Accessible mode uses the Okabe-Ito palette.
func TestAccessiblePalette(t *testing.T) {
	for cat, want := range map[category]string{
		catDiagnostic: "#0072B2", catUpgrade: "#009E73", catChanges: "#E69F00", catAttention: "#D55E00",
	} {
		if got := categoryColor(cat, true); got != want {
			t.Errorf("accessible colour of %d = %q, want %q", cat, got, want)
		}
		if categoryColor(cat, true) == categoryColor(cat, false) {
			t.Errorf("category %d has the same colour in both palettes", cat)
		}
	}
	colourTerminal(t, true)
	got := styleText("prune", catAttention, true)
	if !strings.Contains(got, "!! prune") && !strings.Contains(got, "!!") {
		t.Errorf("accessible, coloured text lacks its marker: %q", got)
	}
	if !strings.Contains(got, "\x1b[") {
		t.Errorf("accessible text on a colour terminal should be coloured: %q", got)
	}
}

// --accessible is stored in chem_orc.yml, stays on, and --accessible=false
// stores false.
func TestAccessibleFlagPersists(t *testing.T) {
	colourTerminal(t, true)
	teardown := testSetup(t)
	defer teardown()

	if core.Accessible() {
		t.Fatal("setup: a fresh configuration is not accessible")
	}
	onDisk := func() (value, set bool) {
		conf, err := core.ReadYAML(core.Conf.ConfigFileUsed())
		if err != nil {
			t.Fatalf("reading the configuration file: %v", err)
		}
		key := core.JoinKey(core.StateWord, "accessible")
		return conf.GetBool(key), conf.IsSet(key)
	}
	run := func(args ...string) {
		t.Helper()
		resetCommandFlagsRecursively(rootCmd)
		_ = captureOutput(func() {
			rootCmd.SetArgs(append(args, "--quiet", "system", "instances"))
			if err := rootCmd.Execute(); err != nil {
				t.Fatalf("%v: %v", args, err)
			}
		})
	}

	run("--accessible")
	if v, set := onDisk(); !set || !v {
		t.Errorf("--accessible was not stored (value %t, set %t)", v, set)
	}
	run() // a later run without the flag: still on
	if !core.Accessible() {
		t.Error("accessible mode did not stay on")
	}
	run("--accessible=false")
	if v, set := onDisk(); !set || v {
		t.Errorf("--accessible=false did not store false (value %t, set %t)", v, set)
	}
	if core.Accessible() {
		t.Error("accessible mode is still on after --accessible=false")
	}
}

// A terminal without colour turns accessible mode on for that run, and the
// automatic mode is never stored.
func TestAccessibleAutoIsNotStored(t *testing.T) {
	colourTerminal(t, false)
	teardown := testSetup(t)
	defer teardown()

	if !core.AccessibleRun() {
		t.Error("a terminal without colour should give an accessible run")
	}
	if core.Accessible() {
		t.Error("the automatic mode must not read as the stored setting")
	}
	resetCommandFlagsRecursively(rootCmd)
	_ = captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "system", "instances"})
		_ = rootCmd.Execute()
	})
	conf, err := core.ReadYAML(core.Conf.ConfigFileUsed())
	if err != nil {
		t.Fatal(err)
	}
	if conf.IsSet(core.JoinKey(core.StateWord, "accessible")) {
		t.Error("the automatic accessible mode was written to chem_orc.yml")
	}
	colourTerminal(t, true)
	if core.AccessibleRun() {
		t.Error("a colour terminal and no stored setting should not be accessible")
	}
}

// The colour detection: NO_COLOR, TERM=dumb, or a profile without colour.
func TestNoColorDetection(t *testing.T) {
	t.Setenv(core.EnvNoColor, "")
	t.Setenv(core.EnvTerm, "xterm-256color")
	// stdout is not a terminal under `go test`, which alone counts as no colour
	if !core.NoColorTerminal() {
		t.Error("stdout is not a terminal, but no-colour was not reported")
	}
	t.Setenv(core.EnvNoColor, "1")
	if !core.NoColorTerminal() {
		t.Error("NO_COLOR set: want no colour")
	}
	t.Setenv(core.EnvNoColor, "")
	t.Setenv(core.EnvTerm, core.TermDumb)
	if !core.NoColorTerminal() {
		t.Error("TERM=dumb: want no colour")
	}
}

// Forms and the spinner are built in huh's accessible mode when the run is.
func TestPromptsFollowAccessibleMode(t *testing.T) {
	t.Cleanup(testSetup(t))
	for _, accessible := range []bool{true, false} {
		core.Conf.Set(core.JoinKey(core.StateWord, "accessible"), accessible)
		colourTerminal(t, true)
		form := newForm(prompt.NewGroup(prompt.NewInput()))
		if got := unexportedBool(t, form, "accessible"); got != accessible {
			t.Errorf("form accessible = %t, want %t", got, accessible)
		}
		if got := unexportedBool(t, newSpinner("x"), "accessible"); got != accessible {
			t.Errorf("spinner accessible = %t, want %t", got, accessible)
		}
	}
}

// In accessible mode a menu has no default: the end of the input (Ctrl-D,
// piped answers running out) or an empty answer must never pick an entry
// (`instance new` must not go straight into "fresh").
func TestAccessibleSelectHasNoDefault(t *testing.T) {
	colourTerminal(t, false) // accessible run
	for name, tc := range map[string]struct {
		input    string
		want     string
		wantExit bool
	}{
		"input ends at once":         {input: "", wantExit: true},
		"empty answer, then the end": {input: "\n", wantExit: true},
		"a number":                   {input: "2\n", want: "b"},
	} {
		t.Run(name, func(t *testing.T) {
			answersTyped(t)
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			_, _ = w.WriteString(tc.input)
			_ = w.Close()
			origStdin := os.Stdin
			os.Stdin = r
			defer func() { os.Stdin = origStdin; _ = r.Close() }()
			var got string
			exited := false
			func() {
				defer func() {
					if rec := recover(); rec != nil {
						if e, ok := rec.(error); ok && (errors.Is(e, errUserExit) || errors.Is(e, errUserCancelled)) {
							exited = true
							return
						}
						panic(rec)
					}
				}()
				got = realSelectStyled([]styledOption{{"a", "a"}, {"b", "b"}}, "pick")
			}()
			if exited != tc.wantExit || (!tc.wantExit && got != tc.want) {
				t.Errorf("got %q, exited %v; want %q, exit %v", got, exited, tc.want, tc.wantExit)
			}
		})
	}
}

// huh v2.0.3's accessible select panics when its input ends (Ctrl-D, piped
// answers running out, no input at all); runForm turns that into a
// cancellation, like Ctrl-C (exit code ExitCodeCancelled), instead of a crash
// with a stack trace, and not into a success: what was asked was not done.
func TestAccessiblePromptEndOfInputCancels(t *testing.T) {
	colourTerminal(t, false) // accessible run
	answersTyped(t)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.WriteString("x\n") // one invalid answer, then the input ends
	_ = w.Close()
	origStdin := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = origStdin; _ = r.Close() }()

	var choice string
	err = runField(prompt.NewSelect[string]().Title("pick").Options(prompt.NewOptions("a", "b")...).Value(&choice))
	if !errors.Is(err, errUserCancelled) || ExitCode(err) != core.ExitCodeCancelled {
		t.Fatalf("runField at end of input = %v (exit code %d); want a cancellation", err, ExitCode(err))
	}
}

// answersTyped lets a test pipe its answers into the prompts as if they were
// typed at a terminal.
func answersTyped(t *testing.T) {
	t.Helper()
	orig := stdinIsTerminal
	stdinIsTerminal = func() bool { return true }
	t.Cleanup(func() { stdinIsTerminal = orig })
}

// Without a terminal nothing is asked: the prompt fails at once, before
// anything is printed, with errNoTerminal.
func TestNoQuestionWithoutATerminal(t *testing.T) {
	orig := stdinIsTerminal
	stdinIsTerminal = func() bool { return false }
	t.Cleanup(func() { stdinIsTerminal = orig })
	var choice string
	if err := runField(prompt.NewSelect[string]().Title("pick").Options(prompt.NewOptions("a", "b")...).Value(&choice)); !errors.Is(err, errNoTerminal) {
		t.Fatalf("runField without a terminal = %v; want errNoTerminal", err)
	}
}
