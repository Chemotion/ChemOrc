package core

import (
	"testing"
)

// The local machine is localhost, 127.0.0.1 and ::1 (bare or in brackets),
// wherever chemOrc asks: the plain-HTTP warning and the proxy's choice of
// public hosts.
func TestLocalHosts(t *testing.T) {
	for _, host := range []string{"localhost", "LocalHost", "127.0.0.1", "::1", "[::1]"} {
		if !IsLocalHost(host) || IsPublicHost(host) {
			t.Errorf("%s: local %v, public %v", host, IsLocalHost(host), IsPublicHost(host))
		}
	}
	for _, host := range []string{"eln.example.org", "10.0.0.1", "[2001:db8::1]"} {
		if IsLocalHost(host) || !IsPublicHost(host) {
			t.Errorf("%s: local %v, public %v", host, IsLocalHost(host), IsPublicHost(host))
		}
	}
	for address, want := range map[string]string{
		"http://[::1]:4000":         "[::1]",
		"https://[2001:db8::1]/eln": "[2001:db8::1]",
		"http://eln.example.org:80": "eln.example.org",
	} {
		if got := GetHost(address); got != want {
			t.Errorf("GetHost(%s) = %q; want %q", address, got, want)
		}
	}
	for address, warn := range map[string]bool{
		"http://localhost:4000":   false,
		"http://127.0.0.1:4000":   false,
		"http://eln.example.org":  true,
		"https://eln.example.org": false,
	} {
		if got := PlainHTTPWarningFor(address) != ""; got != warn {
			t.Errorf("PlainHTTPWarningFor(%s): %v", address, got)
		}
	}
}
