package cli

import (
	"runtime"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/spf13/cobra"
)

// Going into a submenu and back, over and over, shows each menu again from a
// loop: the call stack is as deep the tenth time as the first.
func TestMenuBackDoesNotGrowTheStack(t *testing.T) {
	defer testSetup(t)()
	parent := &cobra.Command{Use: "menutestparent"}
	child := &cobra.Command{Use: "menutestchild"}
	leaf := &cobra.Command{Use: "menutestleaf", RunE: func(*cobra.Command, []string) error { return nil }}
	parent.RunE = func(cmd *cobra.Command, _ []string) error {
		return runMenu(cmd, subItems(cmd, "menutestchild"), "parent")
	}
	child.RunE = func(cmd *cobra.Command, _ []string) error {
		return runMenu(cmd, subItems(cmd, "menutestleaf"), "child")
	}
	child.AddCommand(leaf)
	parent.AddCommand(child)
	rootCmd.AddCommand(parent)
	t.Cleanup(func() { rootCmd.RemoveCommand(parent) })

	var depths []int
	rounds := 0
	prompter = stubPrompter{selectFn: func(options []string) string {
		for _, o := range options {
			if o == "menutestchild" {
				if rounds == 10 {
					return core.ColoredExit
				}
				return o
			}
		}
		// the child's menu: record the stack, then go back
		pcs := make([]uintptr, 2000)
		depths = append(depths, runtime.Callers(0, pcs))
		rounds++
		return "back"
	}}
	if err := runCLI(t, "menutestparent"); err != nil {
		t.Fatal(err)
	}
	if len(depths) != 10 {
		t.Fatalf("the child's menu was shown %d times, want 10", len(depths))
	}
	if depths[9] > depths[0] {
		t.Errorf("the stack grew from %d to %d frames over 10 rounds", depths[0], depths[9])
	}
}
