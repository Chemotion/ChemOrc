package cli

import (
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/spf13/cobra"
)

// The interactive compose menu offers the selectable entries of engine's list
// in its order (built-in first); a newer ELN than this chemOrc ships is a
// line of text before the menu, never an item; the own-file item asks for
// the path or URL.
func TestPickComposeToUse(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	origPrompter := prompter
	defer func() { prompter = origPrompter }()
	core.Conf.Set(core.JoinKey(core.StateWord, "latest_eln"), "4.99.0")

	var offered []string
	pick := func(which string) stubPrompter {
		return stubPrompter{
			selectFn: func(options []string) string {
				offered = options
				for _, o := range options {
					if strings.Contains(o, which) {
						return o
					}
				}
				return options[0]
			},
			stringFn: func() string { return "/srv/my-compose.yml" },
		}
	}

	prompter = pick("built into")
	var use string
	out := captureOutput(func() {
		var err error
		if use, err = pickComposeToUse(engine.ComposeForUpgrade, core.LatestForThisCLIRelease, "upgrade to"); err != nil {
			t.Fatal(err)
		}
	})
	list := engine.ComposeSources(engine.ComposeForUpgrade, core.LatestForThisCLIRelease)
	if use != list.Default {
		t.Errorf("built-in choice gave %q, want %q", use, list.Default)
	}
	if len(offered) == 0 || !strings.Contains(offered[0], "ELN "+core.LatestForThisCLIRelease) || !strings.Contains(offered[0], "(current version)") {
		t.Errorf("first item = %v", offered)
	}
	if last := offered[len(offered)-1]; last != "A compose file of your own (path or URL)" {
		t.Errorf("last item = %q", last)
	}
	for _, o := range offered {
		if strings.Contains(o, "4.99.0") {
			t.Errorf("the newer ELN is a menu item: %q", o)
		}
	}
	if !strings.Contains(out, "ELN 4.99.0 is available") || !strings.Contains(out, "system maintain update") {
		t.Errorf("no line about the newer ELN before the menu: %q", out)
	}

	prompter = pick("of your own")
	if use, err := pickComposeToUse(engine.ComposeForNew, "", "install"); err != nil || use != "/srv/my-compose.yml" {
		t.Errorf("own file: %q, %v", use, err)
	}
}

// Every --use defaults to the built-in compose file: no download, works
// air-gapped, never the latest release's file.
func TestUseFlagsDefaultToEmbedded(t *testing.T) {
	for _, c := range []*cobra.Command{upgradeInstanceRootCmd, newInstanceRootCmd, restoreInstanceRootCmd, parcelExportCmd} {
		f := c.Flags().Lookup("use")
		if f == nil {
			t.Errorf("%s has no --use", c.CommandPath())
			continue
		}
		if f.DefValue != core.ComposeEmbedded {
			t.Errorf("%s --use defaults to %q, want %q", c.CommandPath(), f.DefValue, core.ComposeEmbedded)
		}
		if strings.Contains(f.Usage, "releases/latest") {
			t.Errorf("%s --use help names the latest release: %q", c.CommandPath(), f.Usage)
		}
	}
}
