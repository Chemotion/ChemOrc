package cli

import (
	"archive/zip"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// bundleMembers lists the member names of a support bundle.
func bundleMembers(t *testing.T, path string) []string {
	t.Helper()
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	return names
}

// --with-pii adds the ELN's own log files to the bundle and says so in the
// name; without it they stay out, so a bundle made for sharing holds no user
// data by default.
func TestSupportBundleWithPII(t *testing.T) {
	for _, withPII := range []bool{false, true} {
		name := map[bool]string{false: "default", true: "with-pii"}[withPII]
		t.Run(name, func(t *testing.T) {
			defer testSetup(t)()
			logDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345", "shared", "log")
			if err := core.MkdirAllDefault(logDir); err != nil {
				t.Fatal(err)
			}
			if err := core.WriteFileDefault(core.JoinPath(logDir, "production.log"), []byte("user anna@example.org signed in\n")); err != nil {
				t.Fatal(err)
			}
			args := []string{"system", "maintain", "support-bundle"}
			if withPII {
				args = append(args, "--with-pii")
			}
			if _, err := runEncCLI(t, args...); err != nil {
				t.Fatal(err)
			}
			bundles, _ := filepath.Glob(core.SupportBundlePrefix + "*" + core.SupportBundleSuffix)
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
