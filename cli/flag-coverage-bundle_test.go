package cli

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// bundleMembers lists the member names of a support bundle.
func bundleMembers(t *testing.T, path string) []string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return names
		}
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, h.Name)
	}
}

// --with-pii adds the ELN's own log files to the bundle and says so in the
// name; without it they stay out, so a bundle made for sharing holds no user
// data by default.
func TestSupportBundleWithPII(t *testing.T) {
	for _, withPII := range []bool{false, true} {
		name := map[bool]string{false: "default", true: "with-pii"}[withPII]
		t.Run(name, func(t *testing.T) {
			defer testSetup(t)()
			logDir := core.WorkDir.Join(core.InstancesWord, "testinst-12345", "shared", "log")
			if err := logDir.MkdirAll(); err != nil {
				t.Fatal(err)
			}
			if err := logDir.Join("production.log").WriteFile([]byte("user anna@example.org signed in\n")); err != nil {
				t.Fatal(err)
			}
			args := []string{"system", "maintain", "support-bundle"}
			if withPII {
				args = append(args, "--with-pii")
			}
			if _, err := runEncCLI(t, args...); err != nil {
				t.Fatal(err)
			}
			bundles, _ := filepath.Glob(core.SupportBundlePrefix + "*.tar.gz")
			if len(bundles) != 1 {
				t.Fatalf("bundles written: %v", bundles)
			}
			if got := strings.Contains(bundles[0], core.SupportBundlePIIInfix); got != withPII {
				t.Errorf("bundle %s: marked with-pii = %v, want %v", bundles[0], got, withPII)
			}
			hasLog := false
			for _, member := range bundleMembers(t, bundles[0]) {
				if strings.Contains(member, "eln-logs/production.log") {
					hasLog = true
				}
			}
			if hasLog != withPII {
				t.Errorf("the ELN's log is in the bundle = %v, want %v", hasLog, withPII)
			}
		})
	}
}
