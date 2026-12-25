package cli

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/proxy"
)

// stubOtherContainers makes names the containers that are not chemOrc's but
// use Traefik.
func stubOtherContainers(t *testing.T, names ...string) {
	t.Helper()
	orig := proxy.OtherContainers
	t.Cleanup(func() { proxy.OtherContainers = orig })
	proxy.OtherContainers = func() ([]string, error) { return names, nil }
}

// While other containers use Traefik, quiet mode stops or removes it only
// with --force, and names them.
func TestProxyStopAndRemoveWithOtherContainers(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	rootCmd.SetArgs([]string{"--quiet", "system", "plugins", "proxy", "configure", "--type", "traefik"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("configure: %v", err)
	}
	stubOtherContainers(t, "wiki-1")
	for _, sub := range []string{"stop", "remove"} {
		resetCommandFlagsRecursively(rootCmd)
		rootCmd.SetArgs([]string{"--quiet", "system", "plugins", "proxy", sub})
		err := rootCmd.Execute()
		if err == nil || !strings.Contains(err.Error(), "wiki-1") || !strings.Contains(err.Error(), "--force") {
			t.Errorf("%s without --force: %v", sub, err)
		}
		if !proxy.ProxyConfigured() {
			t.Fatalf("%s without --force took the proxy away", sub)
		}
	}
	resetCommandFlagsRecursively(rootCmd)
	rootCmd.SetArgs([]string{"--quiet", "system", "plugins", "proxy", "remove", "--force"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("remove --force: %v", err)
	}
	if proxy.ProxyConfigured() {
		t.Error("remove --force left the proxy")
	}
}

// Traefik -> nginx is refused, naming `proxy remove`; after the removal,
// nginx can be set up.
func TestProxySwitchGoesThroughRemove(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	stubOtherContainers(t)
	run := func(args ...string) error {
		resetCommandFlagsRecursively(rootCmd)
		rootCmd.SetArgs(append([]string{"--quiet", "system", "plugins", "proxy"}, args...))
		return rootCmd.Execute()
	}
	if err := run("configure", "--type", "traefik"); err != nil {
		t.Fatal(err)
	}
	if err := run("configure", "--type", "nginx"); err == nil || !strings.Contains(err.Error(), "proxy remove") {
		t.Errorf("traefik -> nginx: %v", err)
	}
	if err := run("remove"); err != nil {
		t.Fatal(err)
	}
	if err := run("configure", "--type", "nginx"); err != nil {
		t.Errorf("nginx after the removal: %v", err)
	}
	if err := run("configure", "--type", "apache"); err != nil {
		t.Errorf("nginx -> apache: %v", err)
	}
}

// The proxy that runs Shibboleth stays.
func TestProxyRemoveRefusesWithShibboleth(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	if err := os.MkdirAll(core.ProxyCompanion.Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	content := "name: x\nx-chemorc-settings:\n  type: apache\n  ssl: none\n  shibboleth: true\nservices: {}\n"
	if err := os.WriteFile(core.ProxyCompanion.ComposePath(), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	resetCommandFlagsRecursively(rootCmd)
	rootCmd.SetArgs([]string{"--quiet", "system", "plugins", "proxy", "remove"})
	if err := rootCmd.Execute(); err == nil || !strings.Contains(err.Error(), "Shibboleth") {
		t.Errorf("remove with Shibboleth: %v", err)
	}
	if !proxy.ProxyConfigured() {
		t.Error("the proxy went anyway")
	}
}

// Nothing to restart, or a dry run: nothing is asked and nothing restarts.
func TestOfferRestartOfAsksOnlyWhenThereIsSomethingToRestart(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	asked := 0
	prompter = stubPrompter{confirmFn: func() bool { asked++; return true }}
	if err := offerRestartOf(nil); err != nil || asked != 0 {
		t.Errorf("no instances: asked %d times (%v)", asked, err)
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	defer core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), false)
	if err := offerRestartOf([]string{"main"}); err != nil || asked != 0 {
		t.Errorf("dry run: asked %d times (%v)", asked, err)
	}
}

// An instance that can't be restarted doesn't keep the next ones from it.
func TestOfferRestartOfTriesEveryInstance(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	origPrompter, orig := prompter, restartInstance
	defer func() { prompter, restartInstance = origPrompter, orig }()
	prompter = stubPrompter{confirmFn: func() bool { return true }}
	var tried []string
	restartInstance = func(name string) error {
		tried = append(tried, name)
		if name == "one" {
			return errors.New("port taken")
		}
		return nil
	}
	err := offerRestartOf([]string{"one", "two"})
	if strings.Join(tried, ",") != "one,two" || err == nil || !strings.Contains(err.Error(), "one: port taken") {
		t.Errorf("tried %v, err %v", tried, err)
	}
}
