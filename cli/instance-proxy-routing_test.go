package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/proxy"
)

func TestFreshNoProxyKeepsTheInstanceOut(t *testing.T) {
	defer testSetup(t)()
	stubFreshStart(t)
	if _, err := runEncCLI(t, append([]string{"--quiet"}, freshArgs(t, "--no-proxy", "--no-start")...)...); err != nil {
		t.Fatal(err)
	}
	if !core.InstanceNoProxy("extra") {
		t.Error("--no-proxy did not keep the instance out")
	}
}

// routingPrompter answers the proxy question and records the questions.
type routingPrompter struct {
	stubPrompter
	asked  []string
	routed bool
}

func (p *routingPrompter) Confirm(msg string, def bool) (bool, error) {
	p.asked = append(p.asked, msg)
	if strings.Contains(msg, "reverse proxy") {
		return p.routed, nil
	}
	if strings.Contains(msg, "port and the optional services") || strings.Contains(msg, "admin account") {
		return false, nil
	}
	return true, nil
}

// The guided creation asks about the proxy only when one is set up and the
// address has a public host name.
func TestFreshAsksAboutTheProxyOnlyWhenItCouldRoute(t *testing.T) {
	defer testSetup(t)()
	stubFreshStart(t)
	stubAdminSetUp(t, nil)
	orig := prompter
	t.Cleanup(func() { prompter = orig })
	p := &routingPrompter{}
	prompter = p
	args := []string{"instance", "new", "fresh", "--name", "extra", "--address", "https://extra.example.org", "--use", freshCompose(t)}
	if _, err := runEncCLI(t, args...); err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(p.asked, func(m string) bool { return strings.Contains(m, "reverse proxy") }) {
		t.Errorf("asked without a proxy: %v", p.asked)
	}

	origLookup := core.LookupHost
	core.LookupHost = func(string) ([]string, error) { return []string{"192.0.2.1"}, nil }
	t.Cleanup(func() { core.LookupHost = origLookup })
	if err := proxy.ConfigureProxy(proxy.ProxySettings{Type: "nginx", HTTPPort: 80, HTTPSPort: 443, SSL: "none"}, nil); err != nil {
		t.Fatal(err)
	}
	p.asked = nil
	args[4] = "second"
	if _, err := runEncCLI(t, args...); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(p.asked, func(m string) bool { return strings.Contains(m, "reverse proxy (nginx)") }) || !core.InstanceNoProxy("second") {
		t.Errorf("asked %v; kept out: %v", p.asked, core.InstanceNoProxy("second"))
	}
}

func TestSettingsAddressChangesTheRouting(t *testing.T) {
	defer testSetup(t)()
	var calls []bool
	orig := setProxyRouting
	t.Cleanup(func() { setProxyRouting = orig })
	setProxyRouting = func(name string, routed bool) (string, error) {
		calls = append(calls, routed)
		return orig(name, routed)
	}
	if _, err := runEncCLI(t, "--quiet", "instance", "settings", "address", "--no-route"); err != nil {
		t.Fatal(err)
	}
	if !core.InstanceNoProxy(core.CurrentInstance) {
		t.Error("--no-route did not keep the instance out")
	}
	if _, err := runEncCLI(t, "--quiet", "instance", "settings", "address", "--route"); err != nil {
		t.Fatal(err)
	}
	if core.InstanceNoProxy(core.CurrentInstance) {
		t.Error("--route did not route it again")
	}
	if _, err := runEncCLI(t, "--quiet", "instance", "settings", "address"); err == nil {
		t.Error("quiet mode without a choice was accepted")
	}
	if _, err := runEncCLI(t, "--quiet", "instance", "settings", "address", "--route", "--no-route"); err == nil {
		t.Error("both choices were accepted")
	}
	if !slices.Equal(calls, []bool{false, true}) {
		t.Errorf("calls: %v", calls)
	}
}

// --no-proxy counts by its value, and either value answers the question.
func TestFreshNoProxyFollowsItsValue(t *testing.T) {
	for flag, wantOut := range map[string]bool{"--no-proxy": true, "--no-proxy=true": true, "--no-proxy=false": false} {
		t.Run(flag, func(t *testing.T) {
			defer testSetup(t)()
			stubFreshStart(t)
			origLookup, orig := core.LookupHost, prompter
			t.Cleanup(func() { core.LookupHost, prompter = origLookup, orig })
			core.LookupHost = func(string) ([]string, error) { return []string{"192.0.2.1"}, nil }
			if err := proxy.ConfigureProxy(proxy.ProxySettings{Type: "nginx", HTTPPort: 80, HTTPSPort: 443, SSL: "none"}, nil); err != nil {
				t.Fatal(err)
			}
			p := &routingPrompter{routed: wantOut} // asked, it would give the other result
			prompter = p
			if _, err := runEncCLI(t, "instance", "new", "fresh", "--name", "extra", "--address", "https://extra.example.org", "--use", freshCompose(t), "--no-start", flag); err != nil {
				t.Fatal(err)
			}
			if got := core.InstanceNoProxy("extra"); got != wantOut {
				t.Errorf("kept out: %v, want %v", got, wantOut)
			}
			if slices.ContainsFunc(p.asked, func(m string) bool { return strings.Contains(m, "reverse proxy") }) {
				t.Errorf("asked although the flag answers: %v", p.asked)
			}
		})
	}
}

// --route and --no-route count by their value: --route=false is --no-route.
func TestSettingsAddressRoutingFollowsTheValue(t *testing.T) {
	for flag, wantRouted := range map[string]bool{
		"--route": true, "--route=true": true, "--route=false": false,
		"--no-route": false, "--no-route=true": false, "--no-route=false": true,
	} {
		t.Run(flag, func(t *testing.T) {
			defer testSetup(t)()
			var calls []bool
			orig := setProxyRouting
			t.Cleanup(func() { setProxyRouting = orig })
			setProxyRouting = func(name string, routed bool) (string, error) {
				calls = append(calls, routed)
				return "", nil
			}
			if _, err := runEncCLI(t, "--quiet", "instance", "settings", "address", flag); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(calls, []bool{wantRouted}) {
				t.Errorf("routed %v, want %v", calls, wantRouted)
			}
		})
	}
}
