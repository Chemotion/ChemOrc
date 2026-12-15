package core

import "testing"

// The built-in release resolves to the embedded compose file when the
// binary carries it, to its pinned URL when it doesn't; another supported
// release always to its pinned URL.
func TestSupportedComposeURL(t *testing.T) {
	origOrder, origURLs := OrderVersions, ElnComposeURLs
	t.Cleanup(func() { OrderVersions, ElnComposeURLs = origOrder, origURLs })
	OrderVersions = []string{LatestForThisCLIRelease, "4.1.3"}
	ElnComposeURLs = map[string]string{
		LatestForThisCLIRelease: "https://example.org/builtin.yml",
		"4.1.3":                 "https://example.org/4.1.3.yml",
	}
	for _, tc := range []struct {
		version       string
		embedded      bool
		wantSupported string
		wantURL       string
	}{
		{"4.0.1", true, LatestForThisCLIRelease, ComposeEmbedded},
		{"4.0.1", false, LatestForThisCLIRelease, "https://example.org/builtin.yml"},
		{"4.1.0", true, "4.1.3", "https://example.org/4.1.3.yml"},
		{"4.1.0", false, "4.1.3", "https://example.org/4.1.3.yml"},
	} {
		supported, url, err := SupportedComposeURL(tc.version, tc.embedded)
		if err != nil || supported != tc.wantSupported || url != tc.wantURL {
			t.Errorf("SupportedComposeURL(%s, %v) = %s, %s, %v; want %s, %s", tc.version, tc.embedded, supported, url, err, tc.wantSupported, tc.wantURL)
		}
	}
	for _, version := range []string{"3.1.5", "4.2.0", "junk"} {
		if _, _, err := SupportedComposeURL(version, true); err == nil {
			t.Errorf("SupportedComposeURL(%s) supported", version)
		}
	}
}
