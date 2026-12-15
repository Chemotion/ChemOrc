package proxy

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// stubLookupHost answers DNS lookups from known, never the network.
func stubLookupHost(t *testing.T, known ...string) {
	t.Helper()
	orig := core.LookupHost
	core.LookupHost = func(host string) ([]string, error) {
		if slices.Contains(known, host) {
			return []string{"192.0.2.1"}, nil
		}
		return nil, errors.New("no such host")
	}
	t.Cleanup(func() { core.LookupHost = orig })
}

// setAddresses makes chem_orc.yml hold one instance per name → address.
func setAddresses(t *testing.T, addresses map[string]string) {
	t.Helper()
	emptyProxyConf(t)
	for name, addr := range addresses {
		core.Conf.Set(core.JoinKey(core.InstancesWord, name, "name"), name+"-x")
		core.Conf.Set(core.JoinKey(core.InstancesWord, name, "port"), 4000)
		core.Conf.Set(core.JoinKey(core.InstancesWord, name, "accessAddress"), addr)
	}
}

func TestValidateLetsEncryptEmail(t *testing.T) {
	for _, good := range []string{"admin@example.org", " it+eln@chem.example.org ", "a_b.c@x-y.example.org"} {
		if err := ValidateLetsEncryptEmail(good); err != nil {
			t.Errorf("%q: %v", good, err)
		}
	}
	for _, bad := range []string{"", "  ", "admin", "admin@localhost", "a b@example.org", "a@example.org; reboot", "a'@example.org", "$(id)@example.org", "-x@example.org"} {
		if err := ValidateLetsEncryptEmail(bad); err == nil || !strings.Contains(err.Error(), "not sent to the Chemotion team") {
			t.Errorf("%q: got %v, want a refusal that says whose address is meant", bad, err)
		}
	}
	if got := sanitizeEmail(" it+eln@chem.example.org "); got != "it+eln@chem.example.org" {
		t.Errorf("a valid address was changed to %q", got)
	}
}

func TestCheckLetsEncrypt(t *testing.T) {
	const email = "admin@example.org"
	emptyProxyConf(t)
	if err := CheckLetsEncrypt(email); err != nil {
		t.Errorf("before the first instance: %v", err)
	}
	setAddresses(t, map[string]string{"one": "http://localhost:4000", "two": "http://10.0.0.5:4100", "three": "http://eln:4200"})
	err := CheckLetsEncrypt(email)
	if err == nil {
		t.Fatal("no instance has a public host name, but it was accepted")
	}
	for _, want := range []string{"one", "localhost", "10.0.0.5", "is an IP address", "eln, which is a short name", "FQDN", "instance settings address"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal lacks %q: %v", want, err)
		}
	}
	setAddresses(t, map[string]string{"one": "http://localhost:4000", "two": "https://eln.example.org"})
	if err := CheckLetsEncrypt(email); err != nil {
		t.Errorf("one instance has a public host name: %v", err)
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)
	if err := CheckLetsEncrypt(email); !errors.Is(err, ErrLetsEncryptAirgapped) {
		t.Errorf("air-gapped: got %v", err)
	}
}

// A host without a public name is routed with a self-signed certificate,
// never asked for; one DNS doesn't know is asked for, with a warning.
func TestLetsEncryptWarnings(t *testing.T) {
	stubLookupHost(t, "eln.example.org")
	setAddresses(t, map[string]string{"good": "https://eln.example.org", "late": "https://new.example.org", "short": "http://eln:4000"})
	instances, _ := core.GetInstances()
	if got := strings.Join(letsEncryptHosts(instances), " "); got != "eln.example.org new.example.org" {
		t.Errorf("requested for %q", got)
	}
	for _, label := range traefikLabels("short", "eln", "letsencrypt", "net") {
		if strings.Contains(label, "certresolver") {
			t.Error("Traefik would request a certificate for a short name")
		}
	}
	got := ProxyWarnings(ProxySettings{Type: "nginx", SSL: "letsencrypt", HTTPPort: 8080, HTTPSPort: 443})
	if len(got) != 3 || !strings.Contains(got[0], "port 80") || !strings.Contains(got[1], "new.example.org was not found in DNS") || !strings.Contains(got[2], "short gets no") {
		t.Errorf("warnings: %q", got)
	}
	got = ProxyWarnings(ProxySettings{Type: "traefik", SSL: "letsencrypt", HTTPPort: 8080, HTTPSPort: 8443})
	if len(got) != 3 || !strings.Contains(got[0], "port 443") {
		t.Errorf("Traefik warnings: %q", got)
	}
	if got := ProxyWarnings(ProxySettings{Type: "nginx", SSL: "none", HTTPPort: 8080}); len(got) != 0 {
		t.Errorf("warnings without HTTPS: %q", got)
	}
}
