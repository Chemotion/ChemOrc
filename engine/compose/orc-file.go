package compose

import (
	"errors"
	"io/fs"
	"os"
	"regexp"

	"github.com/Chemotion/chemOrc/core"
	"go.yaml.in/yaml/v3"
)

// The files and folders of the host that writing compose.orc.yml touches.
// Under --dry-run nothing of them is written; Docker is only asked about
// the volumes, through the exec seam.

// ensureSharedLogFolder makes the instance's shared/log folder, which
// compose.orc.yml mounts, writable for the containers. A failure is not
// reported.
func ensureSharedLogFolder(internalName string) {
	logDir := core.WorkPath(core.InstancesWord, internalName, "shared", "log")
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] WriteOverrideCompose would create %s", logDir)
	} else if err := os.MkdirAll(logDir, core.SharedLogDirMode); err == nil {
		_ = os.Chmod(logDir, core.SharedLogDirMode)
	}
}

// orcFile is compose.orc.yml of an instance while it is written, with the
// compose.yml beside it.
type orcFile struct {
	path string
	// doc is the document of compose.orc.yml and root its top mapping.
	doc, root *yaml.Node
	// compRoot is the top of compose.yml and compServices its services.
	compRoot, compServices *yaml.Node
}

// readOrcFile reads compose.yml and compose.orc.yml of an instance and makes
// sure its folder has the other files its COMPOSE_FILE names. It changes
// nothing when compose.orc.yml can't be used (readOrcDocument).
func readOrcFile(givenName, internalName string) (orcFile, error) {
	var file orcFile
	compDoc, err := core.ReadYamlNode(core.WorkPath(core.InstancesWord, internalName, core.ComposeFilename))
	if err != nil {
		return file, err
	}
	file.compRoot = compDoc.Content[0]
	file.compServices = core.FindMapValue(file.compRoot, "services")
	file.path = core.WorkPath(core.InstancesWord, internalName, core.OrcComposeFilename)
	if file.doc, err = readOrcDocument(givenName, file.path); err != nil {
		return file, err
	}
	file.root = file.doc.Content[0]
	// The other files the folder's COMPOSE_FILE names; the admin's own
	// compose.override.yml is made once and never touched again.
	if _, _, err := core.EnsureComposeLayout(core.WorkPath(core.InstancesWord, internalName)); err != nil {
		return file, core.ToError("cannot prepare the compose files of %s: %w", givenName, err)
	}
	return file, nil
}

// checkOrcFile is nil when the compose.orc.yml of the instance can be
// written again (readOrcDocument). For what changes something else first.
func checkOrcFile(givenName, internalName string) error {
	_, err := readOrcDocument(givenName, core.WorkPath(core.InstancesWord, internalName, core.OrcComposeFilename))
	return err
}

// readOrcDocument reads the compose.orc.yml at path; an empty document when
// there is none. A file that is there but can't be used (not readable, not
// YAML, empty, or no mapping of keys) is an error: it holds the instance's
// keys, which a new file would not have, so it is never replaced. Neither
// the error nor the log tells anything of its content.
func readOrcDocument(givenName, path string) (*yaml.Node, error) {
	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return core.NewEmptyYamlDoc(), nil
	}
	var doc yaml.Node
	reason := ""
	if err != nil {
		reason = "it can't be opened: " + err.Error()
	} else if errYaml := yaml.Unmarshal(content, &doc); errYaml != nil {
		// the parser's words can quote the file: only the line is told
		reason = "it is not valid YAML"
		if line := yamlErrorLine.FindString(errYaml.Error()); line != "" {
			reason += " (" + line + ")"
		}
	} else {
		switch {
		case len(doc.Content) == 0:
			reason = "it is empty"
		case doc.Content[0].Kind == yaml.ScalarNode && doc.Content[0].Value == "null":
			reason = "it holds only null"
		case doc.Content[0].Kind != yaml.MappingNode:
			reason = "it is not a mapping of keys"
		}
	}
	if reason == "" {
		return &doc, nil
	}
	core.LogDecision(givenName, "override file").Str("choice", "refused").Str("file", path).Str("reason", reason).
		Msgf("%s of %s is not written again: %s", core.OrcComposeFilename, givenName, reason)
	return nil, core.ToError("%s can't be used: %s. It holds the keys of %s, so nothing was changed. Put the file back from a snapshot of %s (its %s file holds it), or correct it by hand",
		path, reason, givenName, givenName, core.SnapshotComposeSuffix)
}

// yamlErrorLine is where a parser's error says the trouble is.
var yamlErrorLine = regexp.MustCompile(`line [0-9]+`)

// save writes compose.orc.yml, readable by its owner only: it holds the
// instance's SECRET_KEY_BASE and OTP_SECRET_KEY. It is written beside the
// old file and renamed over it.
func (f orcFile) save() error {
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] WriteOverrideCompose would write %s", f.path)
		return nil
	}
	return core.WritePrivateYamlNode(f.path, f.doc)
}
