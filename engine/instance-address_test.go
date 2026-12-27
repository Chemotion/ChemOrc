package engine

import (
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/proxy"
	"github.com/spf13/viper"
)

// overridePublicURL is the PUBLIC_URL of the eln service in the instance's
// compose.orc.yml.
func overridePublicURL(t *testing.T, internal string) string {
	t.Helper()
	raw, err := os.ReadFile(core.WorkPath(core.InstancesWord, internal, core.OrcComposeFilename))
	if err != nil {
		t.Fatalf("read override: %v", err)
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "- PUBLIC_URL="); ok {
			return v
		}
	}
	t.Fatalf("no PUBLIC_URL in the override:\n%s", raw)
	return ""
}

func addressOnDisk(onDisk *viper.Viper, given string) string {
	return onDisk.GetString(core.JoinKey(core.InstancesWord, given, "accessAddress"))
}

// The new address goes to chem_orc.yml and to the override's PUBLIC_URL; the
// other instance stays as it was.
func TestConfigRoundTrip_InstanceSetAddress(t *testing.T) {
	coretest.StubDockerOK(t)
	configRoundTrip(t, func() error {
		instanceFolder(t, "alpha-a1b2c3")
		_, _, err := InstanceSetAddress("alpha", "https://eln.example.org")
		return err
	}, func(t *testing.T, onDisk *viper.Viper) {
		if got := addressOnDisk(onDisk, "alpha"); got != "https://eln.example.org" {
			t.Errorf("accessAddress on disk = %q", got)
		}
		if got := overridePublicURL(t, "alpha-a1b2c3"); got != "https://eln.example.org" {
			t.Errorf("PUBLIC_URL = %q", got)
		}
		if got := addressOnDisk(onDisk, "beta"); got != "https://eln.example.org" {
			t.Errorf("beta's address changed to %q", got)
		}
	}, assertBaselineInstancesIntact)
}

// A localhost address carries the instance's port, as `instance new` gives
// it: a bare localhost gets it, a different one is refused.
func TestInstanceSetAddressLocalhostCarriesPort(t *testing.T) {
	coretest.StubDockerOK(t)
	configRoundTrip(t, func() error {
		instanceFolder(t, "beta-d4e5f6")
		_, _, err := InstanceSetAddress("beta", "http://localhost")
		return err
	}, func(t *testing.T, onDisk *viper.Viper) {
		if got := addressOnDisk(onDisk, "beta"); got != "http://localhost:4100" {
			t.Errorf("accessAddress on disk = %q, want http://localhost:4100", got)
		}
		if got := overridePublicURL(t, "beta-d4e5f6"); got != "http://localhost:4100" {
			t.Errorf("PUBLIC_URL = %q", got)
		}
	})

	coretest.ConfigBaselineFixture(t)
	instanceFolder(t, "alpha-a1b2c3")
	if _, _, err := InstanceSetAddress("alpha", "http://localhost:4999"); err == nil {
		t.Error("a localhost port other than the instance's was accepted")
	}
	if got := core.Conf.GetString(core.JoinKey(core.InstancesWord, "alpha", "accessAddress")); got != "http://localhost:4000" {
		t.Errorf("a refused address changed the config to %q", got)
	}
}

// An invalid address is refused and nothing is written.
func TestInstanceSetAddressInvalid(t *testing.T) {
	coretest.StubDockerOK(t)
	coretest.ConfigBaselineFixture(t)
	instanceFolder(t, "alpha-a1b2c3")
	for _, bad := range []string{"eln.example.org", "ftp://eln.example.org", "http://", "http://host:99999", ""} {
		if _, _, err := InstanceSetAddress("alpha", bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	if got := core.Conf.GetString(core.JoinKey(core.InstancesWord, "alpha", "accessAddress")); got != "http://localhost:4000" {
		t.Errorf("config changed to %q", got)
	}
	if exists, _ := core.PathExists(core.JoinPath(core.WorkDir, core.InstancesWord, "alpha-a1b2c3", core.OrcComposeFilename)); exists {
		t.Error("an override was written for an invalid address")
	}
}

// A dry run changes neither file.
func TestInstanceSetAddressDryRun(t *testing.T) {
	coretest.StubDockerOK(t)
	cfgPath := coretest.ConfigBaselineFixture(t)
	instanceFolder(t, "alpha-a1b2c3")
	before, _ := os.ReadFile(cfgPath)
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	t.Cleanup(func() { core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), false) })
	if _, _, err := InstanceSetAddress("alpha", "https://eln.example.org"); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(cfgPath)
	if string(before) != string(after) {
		t.Error("a dry run changed chem_orc.yml")
	}
	if exists, _ := core.PathExists(core.JoinPath(core.WorkDir, core.InstancesWord, "alpha-a1b2c3", core.OrcComposeFilename)); exists {
		t.Error("a dry run wrote the override")
	}
}

// Behind chemOrc's proxy the PUBLIC_URL is the proxy's public address, and
// the proxy's own files follow the new host name.
func TestInstanceSetAddressBehindProxy(t *testing.T) {
	coretest.StubDockerOK(t)
	coretest.ConfigBaselineFixture(t)
	instanceFolder(t, "alpha-a1b2c3")
	origLookup := core.LookupHost
	core.LookupHost = func(string) ([]string, error) { return []string{"192.0.2.1"}, nil }
	t.Cleanup(func() { core.LookupHost = origLookup })
	if err := proxy.ConfigureProxy(proxy.ProxySettings{Type: "nginx", HTTPPort: 80, HTTPSPort: 443, SSL: "letsencrypt", SSLEmail: "admin@example.org"}, nil); err != nil {
		t.Fatalf("ConfigureProxy: %v", err)
	}
	_, publicURL, err := InstanceSetAddress("alpha", "http://eln.example.org:4000")
	if err != nil {
		t.Fatal(err)
	}
	if publicURL != "https://eln.example.org" {
		t.Errorf("public URL = %q", publicURL)
	}
	if got := overridePublicURL(t, "alpha-a1b2c3"); got != "https://eln.example.org" {
		t.Errorf("PUBLIC_URL = %q, want the proxy's", got)
	}
	if got := core.Conf.GetString(core.JoinKey(core.InstancesWord, "alpha", "accessAddress")); got != "http://eln.example.org:4000" {
		t.Errorf("accessAddress = %q: the instance's own address is kept", got)
	}
	nginx, err := os.ReadFile(core.WorkPath("proxy", "nginx.conf"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(nginx), "eln.example.org") {
		t.Errorf("the proxy refresh did not pick up the new host:\n%s", nginx)
	}
}

// A plain http:// address on another host gets the HTTPS warning, once;
// https:// and the local machine don't.
func TestInstanceSetAddressWarnsAboutPlainHTTP(t *testing.T) {
	for address, warned := range map[string]bool{
		"http://eln.example.org":  true,
		"https://eln.example.org": false,
		"http://localhost":        false,
		"http://127.0.0.1:4000":   false,
	} {
		t.Run(address, func(t *testing.T) {
			coretest.StubDockerOK(t)
			_, notified := coretest.CaptureLog(t)
			configRoundTrip(t, func() error {
				instanceFolder(t, "alpha-a1b2c3")
				_, _, err := InstanceSetAddress("alpha", address)
				return err
			}, func(t *testing.T, _ *viper.Viper) {
				count := 0
				for _, line := range *notified {
					if strings.Contains(line, core.PlainHTTPWarning) {
						count++
					}
				}
				if want := map[bool]int{true: 1, false: 0}[warned]; count != want {
					t.Errorf("warned %d times; want %d: %q", count, want, *notified)
				}
			})
		})
	}
}

// A compose.orc.yml that can't be used is left alone, and the address the
// instance had stays on record.
func TestInstanceSetAddressKeepsAllOnAnUnusableOrcFile(t *testing.T) {
	coretest.StubDockerOK(t)
	coretest.ConfigBaselineFixture(t)
	instanceFolder(t, "alpha-a1b2c3")
	orc := core.WorkPath(core.InstancesWord, "alpha-a1b2c3", core.OrcComposeFilename)
	if err := os.WriteFile(orc, []byte("null\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	config, err := os.ReadFile(core.Conf.ConfigFileUsed())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := InstanceSetAddress("alpha", "https://eln.example.org"); err == nil || !strings.Contains(err.Error(), "nothing was changed") {
		t.Fatalf("err = %v", err)
	}
	if got := core.Conf.GetString(core.JoinKey(core.InstancesWord, "alpha", "accessAddress")); got != "http://localhost:4000" {
		t.Errorf("accessAddress = %q", got)
	}
	if after, _ := os.ReadFile(orc); string(after) != "null\n" {
		t.Errorf("the file changed:\n%s", after)
	}
	after, err := os.ReadFile(core.Conf.ConfigFileUsed())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(after), "eln.example.org") != strings.Contains(string(config), "eln.example.org") {
		t.Errorf("the new address is on record:\n%s", after)
	}
}
