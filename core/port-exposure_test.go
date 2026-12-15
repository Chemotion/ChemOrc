package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSplitPortMapping(t *testing.T) {
	for _, tc := range []struct{ in, prefix, port, suffix string }{
		{"4000:4000", "", "4000", ":4000"},
		{" 4100:4000 ", "", "4100", ":4000"},
		{"127.0.0.1:4100:4000", "127.0.0.1:", "4100", ":4000"},
		{"0.0.0.0:80:4000/tcp", "0.0.0.0:", "80", ":4000/tcp"},
		{"[::1]:4100:4000", "[::1]:", "4100", ":4000"},
	} {
		prefix, port, suffix, err := SplitPortMapping(tc.in)
		if err != nil || prefix != tc.prefix || port != tc.port || suffix != tc.suffix {
			t.Errorf("SplitPortMapping(%q) = %q, %q, %q, %v; want %q, %q, %q", tc.in, prefix, port, suffix, err, tc.prefix, tc.port, tc.suffix)
		}
	}
	for _, bad := range []string{"4000", "127.0.0.1::4000", "${PORT}:4000", "70000:4000", "", "map[target:4000]"} {
		if _, _, _, err := SplitPortMapping(bad); err == nil {
			t.Errorf("SplitPortMapping(%q): want an error", bad)
		}
	}
}

// ChangeExposedPort (instance new, port changes) must not replace the text
// "4000:" anywhere in the mapping; it sets the host port and keeps the
// bind address, the container port and the rest of the file.
func TestChangeExposedPortKeepsBindAddressAndComments(t *testing.T) {
	file := filepath.Join(t.TempDir(), "compose.yml")
	body := "services:\n  eln:\n    # published on loopback only\n    ports:\n      - \"127.0.0.1:4000:4000\"\n    image: x\n"
	if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ChangeExposedPort(file, "4100"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(file)
	if !strings.Contains(string(got), `"127.0.0.1:4100:4000"`) || !strings.Contains(string(got), "# published on loopback only") {
		t.Errorf("unexpected result:\n%s", got)
	}
	if err := CarryOverExposure(file, "", "4200"); err != nil {
		t.Fatal(err)
	}
	if prefix, port, set, err := PublishedExposure(file); err != nil || !set || prefix != "" || port != "4200" {
		t.Errorf("after CarryOverExposure: %q %q %v %v", prefix, port, set, err)
	}
}
