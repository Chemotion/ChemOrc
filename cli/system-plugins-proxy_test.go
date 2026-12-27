package cli

import (
	"strconv"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/proxy"
)

// TestProxyConfigureOffersRestartWhenRunningAndChanged is the regression
// guard: like
// `system plugins dozzle configure` (which offers to restart a running
// Dozzle when its config changed), `system plugins proxy configure` offers a
// restart rather than leaving a running proxy's stale container up.
func TestProxyConfigureOffersRestartWhenRunningAndChanged(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	rootCmd.SetArgs([]string{"--quiet", "system", "plugins", "proxy", "configure", "--type", "nginx", "--http-port", "80", "--https-port", "443"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("initial proxy configure failed: %v", err)
	}
	resetCommandFlagsRecursively(rootCmd)

	// proxy.ProxyStatus falls back to the generic "ps"-containing shell stub,
	// which keys off testRunningState (see cliTestFakeShellOutput).
	testRunningState = true

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "system", "plugins", "proxy", "configure", "--type", "nginx", "--http-port", "81", "--https-port", "443"})
		if err := rootCmd.Execute(); err != nil {
			t.Errorf("second proxy configure failed: %v", err)
		}
	})
	if !strings.Contains(output, "Proxy service restarted successfully") {
		t.Errorf("expected the running proxy to be restarted after its config changed, got: %s", output)
	}
}

// TestProxyConfigureNoRestartOfferWhenNotRunning is the negative case for
// the fix above: no restart should ever be offered/performed when the
// proxy wasn't running in the first place.
func TestProxyConfigureNoRestartOfferWhenNotRunning(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	testRunningState = false
	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "system", "plugins", "proxy", "configure", "--type", "nginx", "--http-port", "80", "--https-port", "443"})
		if err := rootCmd.Execute(); err != nil {
			t.Errorf("proxy configure failed: %v", err)
		}
	})
	if strings.Contains(output, "restarted successfully") {
		t.Errorf("did not expect a restart offer when the proxy wasn't running, got: %s", output)
	}
}

// TestProxyConfigureSSLTypeInvalid covers --ssl-type's enum validation at
// the CLI layer.
func TestProxyConfigureSSLTypeInvalid(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	rootCmd.SetArgs([]string{"--quiet", "system", "plugins", "proxy", "configure", "--type", "nginx", "--ssl-type", "bogus"})
	if err := rootCmd.Execute(); err == nil {
		t.Errorf("expected an error for an invalid --ssl-type value")
	} else if !strings.Contains(err.Error(), "--ssl-type must be one of") {
		t.Errorf("unexpected error: %v", err)
	}
}

// TestProxyConfigureSSLTypeSelfSigned covers --ssl-type=self-signed at the
// CLI layer, through the actual cobra command wiring (proxy.ConfigureProxy is
// exercised directly in engine/proxy/nginx_test.go etc).
func TestProxyConfigureSSLTypeSelfSigned(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "system", "plugins", "proxy", "configure", "--type", "nginx", "--ssl-type", "self-signed", "--http-port", "80", "--https-port", "443"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("proxy configure --ssl-type self-signed failed: %v", err)
		}
	})
	if !strings.Contains(output, "Successfully configured nginx reverse proxy") {
		t.Errorf("expected success message, got: %s", output)
	}
	certPath := core.WorkPath("proxy", "ssl", "cert.pem")
	if !core.ExistingFile(certPath) {
		t.Errorf("expected a self-signed certificate to be generated at %s", certPath)
	}
}

// TestProxyConfigureLetsEncryptHonorsEmail covers --ssl-type=letsencrypt's
// --ssl-email interaction at the CLI layer.
func TestProxyConfigureLetsEncryptHonorsEmail(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	// A real hostname (not localhost/127.0.0.1) is needed for the
	// certificate to be requested for.
	core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "accessAddress"), "https://eln.example.org")

	origLookup := core.LookupHost
	core.LookupHost = func(string) ([]string, error) { return []string{"192.0.2.1"}, nil }
	defer func() { core.LookupHost = origLookup }()

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "system", "plugins", "proxy", "configure", "--type", "nginx", "--ssl-type", "letsencrypt", "--ssl-email", "admin@eln.example.org", "--http-port", "80", "--https-port", "443"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("proxy configure --ssl-type letsencrypt failed: %v", err)
		}
	})
	if !strings.Contains(output, "Successfully configured nginx reverse proxy") {
		t.Errorf("expected success message, got: %s", output)
	}
	composeContent := string(proxy.ProxyComposeContent())
	if !strings.Contains(composeContent, "admin@eln.example.org") {
		t.Errorf("expected --ssl-email to be honored in the generated compose file, got:\n%s", composeContent)
	}
}

// Without an address of the user's own nothing is configured: there is no
// default one to register the certificates to.
func TestProxyConfigureLetsEncryptNeedsEmail(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "accessAddress"), "https://eln.example.org")

	rootCmd.SetArgs([]string{"--quiet", "system", "plugins", "proxy", "configure", "--type", "nginx", "--ssl-type", "letsencrypt", "--http-port", "80", "--https-port", "443"})
	err := rootCmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "--ssl-email is required") {
		t.Errorf("got %v, want a refusal naming --ssl-email", err)
	}
	if len(proxy.ProxyComposeContent()) != 0 {
		t.Error("a proxy was configured")
	}
}

// TestProxyConfigureSSLTypeCustomFallsBackToSelfSigned covers
// --ssl-type=custom at the CLI layer when no user-provided cert exists yet
// (falls back to a self-signed placeholder, same as self-signed),
// through the cobra command wiring.
func TestProxyConfigureSSLTypeCustomFallsBackToSelfSigned(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "system", "plugins", "proxy", "configure", "--type", "nginx", "--ssl-type", "custom", "--http-port", "80", "--https-port", "443"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("proxy configure --ssl-type custom failed: %v", err)
		}
	})
	if !strings.Contains(output, "Successfully configured nginx reverse proxy") {
		t.Errorf("expected success message, got: %s", output)
	}
	certPath := core.WorkPath("proxy", "ssl", "cert.pem")
	if !core.ExistingFile(certPath) {
		t.Errorf("expected a fallback self-signed certificate at %s", certPath)
	}
}

// The question for a proxy port refuses an instance's port at once, as the
// check before configuring does.
func TestProxyPortValidateRefusesAnInstancePort(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	insts, err := core.GetInstances()
	if err != nil || len(insts) == 0 {
		t.Fatalf("instances: %v, %v", insts, err)
	}
	var given string
	var port int
	for g, inst := range insts {
		given, port = g, int(inst.Port)
		break
	}
	if err := proxyPortValidate(nil)(strconv.Itoa(port)); err == nil || !strings.Contains(err.Error(), "the instance "+given) {
		t.Errorf("port %d of %s: %v", port, given, err)
	}
}

func TestProxyCLI(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	selectOptCalls := 0
	getStringCalls := 0
	prompter = stubPrompter{
		selectFn: func(opts []string) string {
			selectOptCalls++
			switch selectOptCalls {
			case 1:
				return "set up the reverse proxy with nginx" // outer "system plugins proxy" menu: none configured yet
			default:
				return "none - HTTP only" // --ssl-type prompt
			}
		},
		stringFn: func() string {
			getStringCalls++
			if getStringCalls == 1 {
				return "80"
			}
			return "443"
		},
		confirmFn: func() bool { return false },
	}

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "plugins", "proxy"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "Successfully configured nginx reverse proxy!") {
		t.Errorf("proxy configure command failed. Output was:\n%s", output)
	}
}
