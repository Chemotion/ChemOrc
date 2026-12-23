package core

import (
	"slices"
	"strings"
	"testing"
)

// Every service of payload/compose.yml is in a link or has no network; the
// table names no service compose.yml lacks.
func TestServiceLinksCoverThePayload(t *testing.T) {
	services := payloadServices(t)
	linked := map[string]bool{}
	for _, link := range ServiceLinks {
		for _, member := range LinkMembers(link) {
			linked[member] = true
		}
	}
	for name := range services {
		if !linked[name] && !slices.Contains(NoNetworkServices, name) {
			t.Errorf("payload/compose.yml has the service %s, which is in no link of ServiceLinks and not in NoNetworkServices: find who calls it (docs/development/compose-and-services.md, \"Per-link networks\") and add its link", name)
		}
	}
	for name := range linked {
		if _, ok := services[name]; !ok {
			t.Errorf("ServiceLinks names %s, which payload/compose.yml doesn't have", name)
		}
	}
	for _, name := range NoNetworkServices {
		if linked[name] {
			t.Errorf("%s is in NoNetworkServices and in a link", name)
		}
	}
}

// The table matches the measured call graph: each caller reaches each callee it
// needs, and nothing else; only the networks of services that need the
// internet are not internal.
func TestServiceLinksMatchTheCallGraph(t *testing.T) {
	want := map[string][]string{
		"eln":            {"db", "ketchersvc", "indigo_service", "spectra", "converter", "pdftext"},
		"worker":         {"db", "ketchersvc", "indigo_service", "spectra", "converter", "pdftext"},
		"spectra":        {"msconvert"},
		"db":             nil,
		"ketchersvc":     nil,
		"indigo_service": nil,
		"converter":      nil,
		"pdftext":        nil,
		"msconvert":      nil,
	}
	got := map[string][]string{}
	keys := map[string]bool{}
	for _, link := range ServiceLinks {
		if keys[link.Key] {
			t.Errorf("the key %s is used twice", link.Key)
		}
		keys[link.Key] = true
		if link.Callee == "" {
			if !strings.HasPrefix(link.Key, EgressNetworkPrefix) || link.Internal {
				t.Errorf("%s: a network without a callee is for the internet: key %s…, not internal", link.Key, EgressNetworkPrefix)
			}
			continue
		}
		if !strings.HasPrefix(link.Key, LinkNetworkPrefix) {
			t.Errorf("%s: a link's key starts with %s", link.Key, LinkNetworkPrefix)
		}
		for _, caller := range link.Callers {
			got[caller] = append(got[caller], link.Callee)
		}
	}
	for caller, callees := range want {
		g, w := slices.Clone(got[caller]), slices.Clone(callees)
		slices.Sort(g)
		slices.Sort(w)
		if !slices.Equal(g, w) {
			t.Errorf("%s calls %v, want %v", caller, g, w)
		}
	}
	egress := map[string]bool{}
	for _, link := range ServiceLinks {
		if !link.Internal {
			for _, m := range LinkMembers(link) {
				egress[m] = true
			}
		}
	}
	for _, s := range []string{"eln", "worker", "spectra", "converter"} {
		if !egress[s] {
			t.Errorf("%s needs the internet but is on internal networks only", s)
		}
	}
	for _, s := range []string{"db", "ketchersvc", "indigo_service", "pdftext", "msconvert"} {
		if egress[s] {
			t.Errorf("%s needs no internet but is on a network that isn't internal", s)
		}
	}
}

// The setting: shared unless the instance says per-link; anything else is
// shared too (the schema refuses it on load).
func TestInstanceNetworks(t *testing.T) {
	orig := Conf
	t.Cleanup(func() { Conf = orig })
	Conf = NewSafeViper()
	if got := InstanceNetworks("a"); got != NetworksShared {
		t.Errorf("unset: %q", got)
	}
	SetInstanceNetworks("a", NetworksPerLink)
	if got := InstanceNetworks("a"); got != NetworksPerLink {
		t.Errorf("per-link: %q", got)
	}
	if inst, err := GetInstance("a"); err != nil || inst.Networks != NetworksPerLink {
		t.Errorf("Instance.Networks = %q, %v", inst.Networks, err)
	}
	Conf.Set(JoinKey(InstancesWord, "a", "networks"), "bogus")
	if got := InstanceNetworks("a"); got != NetworksShared {
		t.Errorf("bogus: %q", got)
	}
	if !ValidNetworksMode(NetworksShared) || !ValidNetworksMode(NetworksPerLink) || ValidNetworksMode("") {
		t.Error("ValidNetworksMode")
	}
}

// The worker is on every network eln is on, needed by today's calls or not:
// it runs the same image, and a job may call any service eln can.
func TestServiceLinksWorkerJoinsEveryLinkOfEln(t *testing.T) {
	for _, link := range ServiceLinks {
		if slices.Contains(link.Callers, PrimaryService) && !slices.Contains(link.Callers, ServiceWorker) {
			t.Errorf("%s: eln is a caller, the worker isn't", link.Key)
		}
	}
}
