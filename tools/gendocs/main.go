// Command gendocs regenerates the Cobra command-reference Markdown files under
// docs/cli/ from the actual registered command tree (github.com/spf13/cobra/doc).
//
// Run from the repository root:
//
//	go run ./tools/gendocs
//
// It does not start the GUI server, touch Docker, or require a configuration
// file/instance to be present — it only walks the command tree that cli's
// init() functions register (Use/Short/Long/flags), then writes one Markdown
// file per command into docs/cli/. Safe to re-run at any time; it fully
// overwrites its output directory's contents each run.
package main

import (
	"fmt"
	"os"

	"github.com/Chemotion/chemOrc/cli"
)

func main() {
	const outDir = "docs/cli"
	if err := cli.GenerateMarkdownDocs(outDir); err != nil {
		fmt.Fprintf(os.Stderr, "gendocs: failed to generate command reference: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("gendocs: wrote command reference Markdown to %s/\n", outDir)
}
