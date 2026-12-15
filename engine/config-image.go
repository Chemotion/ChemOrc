package engine

import (
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/config"
)

// The config package edits the ELN's config files but can't run Docker
// itself (it ranks below compose): these two give it the eln image's own
// files and write them back into the app volume.
func init() {
	config.ImageFileReader = readElnImageFile
	config.AppFileRestorer = restoreElnAppFile
}

// imageFiles remembers the files read from an image in this process: an
// image tag's files don't change, and each read starts a container.
var imageFiles sync.Map // image + "\x00" + name -> imageFile

type imageFile struct {
	content string
	found   bool
}

// instanceElnImage is the eln image an instance runs: compose.yml's, or the
// pin in compose.orc.yml when it has one.
func instanceElnImage(givenName string) (string, error) {
	name, err := core.InternalName(givenName)
	if err != nil {
		return "", err
	}
	dir := core.WorkDir.Join(core.InstancesWord, name)
	image := ""
	for _, f := range []string{core.ComposeFilename, core.OrcComposeFilename} {
		content, err := os.ReadFile(dir.Join(f).String())
		if err != nil {
			continue
		}
		if img, err := elnImageOf(content); err == nil && img != "" {
			image = img
		}
	}
	if image == "" {
		return "", core.ToError("found no %s image in the compose files of %s", core.PrimaryService, givenName)
	}
	return image, nil
}

// readElnImageFile prints a file of the instance's eln image in a throwaway
// container without the instance's volumes (they would show the app
// volume's copy, not the image's), with no network.
func readElnImageFile(givenName, name string) (string, bool, error) {
	image, err := instanceElnImage(givenName)
	if err != nil {
		return "", false, err
	}
	cacheKey := image + "\x00" + name
	if f, ok := imageFiles.Load(cacheKey); ok {
		return f.(imageFile).content, f.(imageFile).found, nil
	}
	timed := core.TimeStep(givenName, "read a file of the eln image")
	out, err := core.ExecCommand(nil, core.Virtualizer, "run", "--rm", "--network", "none",
		"--entrypoint", "/bin/sh", image, "-c", config.ImageFileScript(), "sh", config.AppPath(name))
	timed(err)
	if err != nil {
		return "", false, err
	}
	content, found, err := config.ParseImageFileOutput(string(out))
	if err != nil {
		return "", false, core.ToError("could not read %s from %s: %w", name, image, err)
	}
	imageFiles.Store(cacheKey, imageFile{content: content, found: found})
	core.LogDecision(givenName, "config image file").Str("file", name).Str("image", image).
		Bool("found", found).Msg("Read the eln image's own config file")
	return content, found, nil
}

// restoreElnAppFile writes content over a file of the instance's app volume
// (the copy the ELN reads, which a pulled-in file replaced at a start), or
// removes it when found is false, in a one-off eln container.
func restoreElnAppFile(givenName, name, content string, found bool) error {
	internal := core.InternalNameOrEmpty(givenName)
	if internal == "" {
		return core.ToError("invalid instance name")
	}
	dir := core.WorkDir.Join(core.InstancesWord, internal).String()
	script := `mkdir -p "$(dirname "$1")" && cat > "$1"`
	var stdin *strings.Reader
	if found {
		stdin = strings.NewReader(content)
	} else {
		script = `rm -f "$1"`
		stdin = strings.NewReader("")
	}
	argv := compose.ElnOneOffArgv([]string{"-T", "--entrypoint", "/bin/sh"}, "-c", script, "sh", filepath.ToSlash(config.AppPath(name)))
	timed := core.TimeStep(givenName, "restore a config file in the app volume")
	_, err := core.ExecCommandDir(dir, stdin, core.Virtualizer, argv...)
	timed(err)
	return err
}
