package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/spf13/cobra"
)

var (
	menuCommandStart = regexp.MustCompile(`(?m)^(?:var \w+|\t\w+) += &cobra\.Command\{$`)
	menuUse          = regexp.MustCompile(`Use: +"([a-z-]+)`)
	menuPlainItems   = regexp.MustCompile(`[^d]subItems\(cmd, ([^)]*)\)`)
	menuLabelled     = regexp.MustCompile(`\[2\]string\{"([a-z-]+)", "`)
	menuQuoted       = regexp.MustCompile(`"([a-z-]+)"`)
)

// Every entry of a menu is a subcommand of the menu's command: one that
// isn't would end in an error once chosen.
func TestMenuEntriesAreCommands(t *testing.T) {
	byName := map[string][]*cobra.Command{}
	var walk func(*cobra.Command)
	walk = func(c *cobra.Command) {
		byName[c.Name()] = append(byName[c.Name()], c)
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(rootCmd)
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, block := range menuCommandStart.Split(string(src), -1)[1:] {
			block, _, _ = strings.Cut(block, "\n}\n")
			use := menuUse.FindStringSubmatch(block)
			if use == nil {
				continue
			}
			var names []string
			for _, m := range menuPlainItems.FindAllStringSubmatch(block, -1) {
				for _, q := range menuQuoted.FindAllStringSubmatch(m[1], -1) {
					names = append(names, q[1])
				}
			}
			for _, m := range menuLabelled.FindAllStringSubmatch(block, -1) {
				names = append(names, m[1])
			}
			if len(names) == 0 {
				continue
			}
			checked++
			if !slices.ContainsFunc(byName[use[1]], func(c *cobra.Command) bool {
				return !slices.ContainsFunc(names, func(n string) bool {
					return !slices.ContainsFunc(c.Commands(), func(sub *cobra.Command) bool { return sub.Name() == n || sub.HasAlias(n) })
				})
			}) {
				t.Errorf("%s: the menu of `%s` has an entry that is no subcommand of it: %v", file, use[1], names)
			}
		}
	}
	if checked < 8 {
		t.Errorf("only %d menus were found", checked)
	}
}

func TestCompletionOfTheBackupSchedule(t *testing.T) {
	const path = "instance backup schedule"
	offered := func(flag string) []string {
		list, _ := flagSuggestion(path, flag)(backupsScheduleCmd)
		return list
	}
	for _, place := range core.BackupPlaces {
		if got := offered(pruneFlag(place)); !slices.Equal(got, periodWords) {
			t.Errorf("--%s offers %v", pruneFlag(place), got)
		}
	}
	if got := offered(flagPlace); !slices.Equal(got, core.BackupPlaces) {
		t.Errorf("--%s offers %v", flagPlace, got)
	}
}

func TestGUIPort(t *testing.T) {
	for port, ok := range map[int]bool{0: false, -1: false, 65536: false, 1: true, 4100: true} {
		if err := checkGUIPort(port); (err == nil) != ok {
			t.Errorf("%d: %v", port, err)
		}
	}
}
