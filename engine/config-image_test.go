package engine

import (
	"io"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// The image's own file is read in a plain `docker run` of the eln image
// (no instance volumes, which would show the app volume's copy), with the
// pin from compose.orc.yml when there is one; the result is remembered.
func TestReadElnImageFile(t *testing.T) {
	coretest.SpectraConfigTestFixture(t, "alpha", "alpha-123", "")
	dir := core.JoinPath(core.WorkDir, core.InstancesWord, "alpha-123")
	if err := core.WriteFileDefault(core.JoinPath(dir, core.ComposeFilename), []byte("services:\n  eln:\n    image: complat/chemotion:eln-4.0.2\n")); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(core.JoinPath(dir, core.OrcComposeFilename), []byte("services:\n  eln:\n    image: complat/chemotion:eln-4.0.3\n")); err != nil {
		t.Fatal(err)
	}
	var calls []string
	orig := core.ExecCommandDir
	t.Cleanup(func() { core.ExecCommandDir = orig; imageFiles.Clear() })
	core.ExecCommandDir = func(_ string, _ io.Reader, name string, args ...string) ([]byte, error) {
		calls = append(calls, name+" "+strings.Join(args, " "))
		return []byte("Unable to find image locally\n" + core.ConfigImageMarker + "found\nshared:\n  a: 1\n"), nil
	}
	content, found, err := readElnImageFile("alpha", "config/spectra.yml")
	if err != nil || !found || content != "shared:\n  a: 1\n" {
		t.Fatalf("read = %q %v %v", content, found, err)
	}
	if len(calls) != 1 {
		t.Fatalf("calls = %q", calls)
	}
	want := core.Virtualizer + " run --rm --network none --entrypoint /bin/sh complat/chemotion:eln-4.0.3 -c "
	if !strings.HasPrefix(calls[0], want) || !strings.HasSuffix(calls[0], " sh /chemotion/app/config/spectra.yml") {
		t.Errorf("argv = %s", calls[0])
	}
	if _, _, err := readElnImageFile("alpha", "config/spectra.yml"); err != nil || len(calls) != 1 {
		t.Errorf("second read ran docker again: %q %v", calls, err)
	}
}

// The restore writes the file into the app volume in a one-off eln
// container, the content on stdin; a file the image lacks is removed.
func TestRestoreElnAppFile(t *testing.T) {
	coretest.SpectraConfigTestFixture(t, "alpha", "alpha-123", "")
	var argv []string
	var stdin string
	orig := core.ExecCommandDir
	t.Cleanup(func() { core.ExecCommandDir = orig })
	core.ExecCommandDir = func(_ string, in io.Reader, _ string, args ...string) ([]byte, error) {
		argv = args
		b, _ := io.ReadAll(in)
		stdin = string(b)
		return nil, nil
	}
	if err := restoreElnAppFile("alpha", "config/spectra.yml", "shared: {}\n", true); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(argv, " ")
	if !strings.HasPrefix(joined, "compose run --rm --no-deps") || !strings.Contains(joined, "-T --entrypoint /bin/sh eln -c") ||
		!strings.Contains(joined, `cat > "$1" sh /chemotion/app/config/spectra.yml`) || stdin != "shared: {}\n" {
		t.Errorf("argv = %s, stdin = %q", joined, stdin)
	}
	if err := restoreElnAppFile("alpha", "config/scifinder_n.yml", "", false); err != nil {
		t.Fatal(err)
	}
	if joined = strings.Join(argv, " "); !strings.Contains(joined, `rm -f "$1" sh /chemotion/app/config/scifinder_n.yml`) {
		t.Errorf("argv = %s", joined)
	}
}
