package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// recordPulls stubs the host as an arm64 engine whose pulls give arm64
// images, and returns the platforms the pulls asked for.
func recordPulls(t *testing.T) *[]string {
	t.Helper()
	parcelTestStubDockerSaveLoad(t)
	var pulls []string
	inner := core.ExecCommandDir
	t.Cleanup(func() { core.ExecCommandDir = inner })
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		if out, ok := coretest.AnswerPlatform(args, core.PlatformLinuxArm64, nil); ok {
			return out, nil
		}
		return inner(dir, stdin, name, args...)
	}
	callInner := core.CallVirtualizer
	t.Cleanup(func() { core.CallVirtualizer = callInner })
	core.CallVirtualizer = func(args []string) error {
		if len(args) >= 3 && args[0] == "pull" && args[1] == "--platform" {
			pulls = append(pulls, args[2])
			return nil
		}
		return callInner(args)
	}
	return &pulls
}

// --platform picks the platform the parcel's images are pulled for, in
// `parcel export` (a compose file) and `parcel image` (one image); one the
// tool does not build parcels for is refused before anything is pulled.
func TestParcelPlatformFlag(t *testing.T) {
	compose := filepath.Join(t.TempDir(), "compose.yml")
	if err := os.WriteFile(compose, []byte("services:\n  eln:\n    image: eln-image:4.0.0\n    ports:\n      - \"4000:4000\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string][]string{
		"export": {"export", "--use", compose},
		"image":  {"image", "complat/chemotion:spectra-4.0.1"},
	} {
		t.Run(name, func(t *testing.T) {
			defer testSetup(t)()
			pulls := recordPulls(t)
			run := func(platform string) error {
				_, err := runEncCLI(t, append(append([]string{"--quiet", "system", "maintain", "parcel"}, args...), "--platform", platform, "--out", filepath.Join(t.TempDir(), "p.tar"))...)
				return err
			}
			if err := run("linux/s390x"); err == nil || !strings.Contains(err.Error(), "linux/s390x") {
				t.Errorf("an unsupported platform: %v", err)
			}
			if len(*pulls) != 0 {
				t.Errorf("pulled %v for an unsupported platform", *pulls)
			}
			if err := run(core.PlatformLinuxArm64); err != nil {
				t.Fatal(err)
			}
			if len(*pulls) == 0 {
				t.Fatal("nothing was pulled")
			}
			for _, platform := range *pulls {
				if platform != core.PlatformLinuxArm64 {
					t.Errorf("pulled for %s, want %s", platform, core.PlatformLinuxArm64)
				}
			}
		})
	}
}
