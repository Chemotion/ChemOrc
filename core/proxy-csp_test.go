package core

import (
	"strings"
	"testing"
)

// The proxy's Content-Security-Policy is enforced on top of the ELN's own
// (a browser applies both), so it must not take away what the ELN's pages
// need: structures and reaction schemes shown as <img> from data: URLs (and
// blob:), the ELN's own requests, and NMRium in a frame from the ELN itself.
func TestProxyContentSecurityPolicyKeepsWhatTheELNNeeds(t *testing.T) {
	directives := map[string][]string{}
	for part := range strings.SplitSeq(ProxyContentSecurityPolicy, ";") {
		fields := strings.Fields(part)
		if len(fields) > 0 {
			directives[fields[0]] = fields[1:]
		}
	}
	want := map[string][]string{
		"img-src":     {"'self'", "data:", "blob:", "https:"},
		"connect-src": {"'self'"},
		"frame-src":   {"'self'"},
	}
	for name, sources := range want {
		for _, s := range sources {
			found := false
			for _, have := range directives[name] {
				found = found || have == s
			}
			if !found {
				t.Errorf("%s lacks %s: %q", name, s, ProxyContentSecurityPolicy)
			}
		}
	}
}
