package api

import (
	"os"
	"regexp"
	"slices"
	"testing"
)

// The dashboard does not block its screen for the requests the gate lets
// through: its list must be the server's.
func TestDashboardGateExemptionsAreTheServers(t *testing.T) {
	src, err := os.ReadFile("../frontend/src/lib/util/gate-exempt-paths.js")
	if err != nil {
		t.Fatal(err)
	}
	list := func(name string) []string {
		m := regexp.MustCompile(`(?s)export const ` + name + ` = \[(.*?)\];`).FindSubmatch(src)
		if m == nil {
			t.Fatalf("%s not found", name)
		}
		var out []string
		for _, q := range regexp.MustCompile(`"([^"]+)"`).FindAllSubmatch(m[1], -1) {
			out = append(out, "/api"+string(q[1]))
		}
		slices.Sort(out)
		return out
	}
	sorted := func(in []string) []string { out := slices.Clone(in); slices.Sort(out); return out }
	if got, want := list("GATE_EXEMPT_PATHS"), sorted(gateExemptPaths); !slices.Equal(got, want) {
		t.Errorf("exempt paths: dashboard %v, server %v", got, want)
	}
	if got, want := list("GATE_EXEMPT_PREFIXES"), sorted(gateExemptPrefixes); !slices.Equal(got, want) {
		t.Errorf("exempt prefixes: dashboard %v, server %v", got, want)
	}
}
