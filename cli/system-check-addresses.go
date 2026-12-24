package cli

import (
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/spf13/cobra"
)

// addressGroupTitles say who contacts the addresses of a group.
var addressGroupTitles = map[string]string{
	core.AddressWhoELN:     "The ELN's containers (eln and worker) contact:",
	core.AddressWhoSpectra: "The spectra service contacts:",
	core.AddressWhoBrowser: "A user's browser contacts, from the ELN's pages:",
	core.AddressWhoChemOrc: "chemOrc contacts, on this machine:",
	core.AddressWhoDocker:  "Docker contacts, on this machine:",
}

// printAddresses prints the table grouped by who contacts. With a test's
// results (Status set) it prints one line per address with the result.
func printAddresses(rows []engine.AddressRow) {
	last := ""
	for _, r := range rows {
		if r.Who != last {
			if last != "" {
				consoleln()
			}
			consoleln(addressGroupTitles[r.Who])
			last = r.Who
		}
		if r.Status != "" {
			from := ""
			if r.From != "" {
				from = " (from " + r.From + ")"
			}
			consolef("  [%-11s] %s: %s%s\n", strings.ToUpper(r.Status), r.Target(), r.Text, from)
			continue
		}
		consolef("  %s: %s\n", r.Target(), r.For)
		consolef("      without it: %s\n", r.Without)
		if r.When != "" {
			consolef("      %s\n", r.When)
		}
		if r.Off != "" {
			consolef("      not contacted here: %s\n", r.Off)
		}
	}
}

var addressesCheckCmd = &cobra.Command{
	Use:         "addresses",
	Annotations: traits(readOnly, usesInstance),
	Args:        cobra.NoArgs,
	Short:       "List the internet addresses the ELN, its services, browsers and chemOrc contact",
	Long: `List every internet address that the ELN, its services, the users' browsers, chemOrc and Docker
contact, with what each is for and what does not work without it. A site with a strict firewall
allows these. Addresses that an administrator sets up (a mail server, an archive, an identity provider,
data collectors) are not in the list.

With --test, each address is tried once with a plain GET: the ELN's from inside its container, the
spectra service's from its own, chemOrc's and Docker's from this machine (the proxy variables
apply). A browser's address can't be tried from here. Any HTTP answer, also 401, 403 or 404, counts
as reachable. An air-gapped installation refuses the test and contacts nothing.`,
	RunE: func(cmd *cobra.Command, _ []string) error {
		test, _ := cmd.Flags().GetBool("test")
		if !test {
			printAddresses(engine.OutgoingAddresses())
			return nil
		}
		name, err := targetInstance(cmd)
		if err != nil {
			return err
		}
		rows, err := engine.TestOutgoingAddresses(name)
		if err != nil {
			return toError("could not test the addresses: %w", err)
		}
		printAddresses(rows)
		consoleln()
		if core.DryRun() {
			consoleln("[DRY-RUN] Nothing was contacted.")
		} else {
			consoleln(engine.AddressSummary(rows) + ".")
		}
		return nil
	},
}

func init() {
	addressesCheckCmd.Flags().Bool("test", false, "Try each address once and say which can be reached")
	addressesCheckCmd.Flags().StringP("name", "n", "", "Instance to test from (default: the selected one)")
}
