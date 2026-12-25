package compose

import (
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"go.yaml.in/yaml/v3"
)

// writeVolumes gives every volume of compose.yml (compRoot) its name and
// labels in compose.orc.yml (root): the volumes of the project project.
func writeVolumes(root, compRoot *yaml.Node, project string) {
	compVolumesNode := core.FindMapValue(compRoot, "volumes")
	if compVolumesNode == nil || compVolumesNode.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i < len(compVolumesNode.Content); i += 2 {
		volName := compVolumesNode.Content[i].Value
		finalName := projectVolumeName(project, volName, compVolumesNode.Content[i+1])
		core.SetPathValue(root, []string{"volumes", volName, "name"}, core.ToYamlNode(finalName))
		core.SetPathValue(root, []string{"volumes", volName, "labels"}, core.ToYamlNode(volumeLabels(finalName, project)))
	}
}

// projectVolumeName is the name of the project's volume volName, declared
// as volVal in compose.yml: its name there behind the project's.
func projectVolumeName(project, volName string, volVal *yaml.Node) string {
	n := ""
	if volVal != nil && volVal.Kind == yaml.MappingNode {
		nNode := core.FindMapValue(volVal, "name")
		if nNode != nil {
			n = nNode.Value
		}
	}
	switch {
	case n != "":
	case volName == "spectra":
		n = "chemotion_spectra"
	default:
		n = volName // as Compose names it
	}
	if strings.HasPrefix(n, project) {
		return n
	}
	return project + "_" + n
}

// volumeLabels are the labels compose.orc.yml declares for the volume
// finalName of the project, from what Docker says of it.
func volumeLabels(finalName, project string) []string {
	// A volume chemCLI 0.2 made keeps its label. A volume that doesn't
	// exist yet (every new instance) is the expected answer: the
	// query's failure is logged at debug only, and the volume gets
	// chemOrc's labels: the project, the managed marker and the
	// installation. A volume that exists keeps exactly the labels
	// it was made with (the managed marker and the installation
	// label only if it has them): Docker can't change a volume's
	// labels, and Compose offers to recreate (empty) a volume whose
	// labels differ from its file.
	labelKey := core.LabelProject
	managed := core.LabelManaged + "=true"
	installation := core.InstallationLabelValue()
	out, err := core.ExecCommand(nil, core.Virtualizer, "volume", "inspect", finalName,
		"--format", core.ToSprintf(`{{index .Labels "net.chemotion.cli.project"}}|{{index .Labels %q}}|{{index .Labels %q}}`, core.InstallationLabel, core.LabelManaged))
	switch {
	case err == nil:
		fields := strings.SplitN(strings.TrimSpace(string(out)), "|", 3)
		for len(fields) < 3 {
			fields = append(fields, "")
		}
		cliProject, madeWith, wasManaged := fields[0], fields[1], fields[2]
		if cliProject != "" {
			labelKey = "net.chemotion.cli.project"
		}
		installation = ""
		if madeWith != "" {
			installation = core.InstallationLabel + "=" + madeWith
		}
		managed = ""
		if wasManaged != "" {
			managed = core.LabelManaged + "=" + wasManaged
		}
	case !strings.Contains(strings.ToLower(string(out)), "no such volume"):
		core.LogWarn(err, "Could not look at the volume %s; it gets chemOrc's label.", finalName)
	}
	labels := []string{core.ToSprintf("%s=%s", labelKey, project)}
	if managed != "" {
		labels = append(labels, managed)
	}
	if installation != "" {
		labels = append(labels, installation)
	}
	return labels
}
