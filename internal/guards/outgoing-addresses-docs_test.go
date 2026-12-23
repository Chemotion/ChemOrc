package guards

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// docs/computer/outgoing-addresses.md names every address of the table, and the
// guides that talk about firewalls and air-gapping lead to it.
func TestOutgoingAddressesPageNamesEveryHost(t *testing.T) {
	root := filepath.Join("..", "..")
	read := func(name string) string {
		raw, err := os.ReadFile(filepath.Join(root, "docs", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	page := read("computer/outgoing-addresses.md")
	for _, a := range core.OutgoingAddresses {
		if !strings.Contains(page, "`"+a.Host+"`") {
			t.Errorf("docs/computer/outgoing-addresses.md does not name %s", a.Host)
		}
	}
	for _, name := range []string{"index.md", "computer/maintenance.md", "computer/isolated-installations.md"} {
		if !strings.Contains(read(name), "outgoing-addresses.md") {
			t.Errorf("docs/%s does not link to outgoing-addresses.md", name)
		}
	}
}
