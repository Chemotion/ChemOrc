package compose

import (
	"bytes"
	"sort"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"gopkg.in/yaml.v3"
)

// FolderNames are the names of the given kind (TiedVolumeName,
// TiedContainerName) the instances of this work folder claim (merged over
// their compose files), each with the instance that claims it. A folder
// whose files can't be read is skipped.
func FolderNames(kind string) map[string]string {
	used := map[string]string{}
	instances, err := core.GetInstances()
	if err != nil {
		return used
	}
	names := make([]string, 0, len(instances))
	for given := range instances {
		names = append(names, given)
	}
	sort.Strings(names)
	for _, given := range names {
		claims, err := instanceClaims(core.WorkDir.Join(core.InstancesWord, instances[given].Name).String())
		if err != nil {
			continue
		}
		for _, c := range claims {
			if c.kind == kind {
				if _, taken := used[c.value]; !taken {
					used[c.value] = given
				}
			}
		}
	}
	return used
}

// Detached is a name DetachSharedNames took out of a copied admin file: what
// kind (TiedVolumeName, TiedContainerName), where (volumes.<key> or
// services.<service>), the name, and the instance using it.
type Detached struct {
	Kind, Where, Name, UsedBy string
}

// DetachSharedNames takes out of a copied admin file (compose.override.yml
// of a NEW instance) every name an existing instance uses and that two
// instances can't share: a top-level volume's `name:` (two databases on one
// volume) and a service's `container_name` (Docker refuses a second
// container of that name, even beside a stopped one, so the new instance
// could not even be created). They are commented out.
// The key keeps a comment line with what was taken out and when to put it
// back; everything else stays. Content without such a name comes back
// unchanged.
func DetachSharedNames(content []byte, volumesInUse, containersInUse map[string]string) ([]byte, []Detached, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(content, &doc); err != nil {
		return nil, nil, core.ToError("cannot read the admin's compose file: %w", err)
	}
	if len(doc.Content) == 0 || (len(volumesInUse) == 0 && len(containersInUse) == 0) {
		return content, nil, nil
	}
	var detached []Detached
	// take drops item's `field` when its value is in inUse, and comments key
	take := func(kind, where, field string, key, item *yaml.Node, inUse map[string]string) {
		if item.Kind != yaml.MappingNode {
			return
		}
		for j := 0; j+1 < len(item.Content); j += 2 {
			if item.Content[j].Value != field {
				continue
			}
			name := item.Content[j+1].Value
			owner, shared := inUse[name]
			if !shared {
				return
			}
			item.Content = append(item.Content[:j], item.Content[j+2:]...)
			if len(item.Content) == 0 {
				item.Style = yaml.FlowStyle
			}
			key.HeadComment = strings.TrimSpace(key.HeadComment + "\n" + core.ToSprintf("# chemOrc took out `%s: %s` (%s's) so this instance can have its own; put it back only once %q is gone", field, name, owner, owner))
			detached = append(detached, Detached{Kind: kind, Where: where, Name: name, UsedBy: owner})
			return
		}
	}
	if volumes := core.FindMapValue(doc.Content[0], "volumes"); volumes != nil && volumes.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(volumes.Content); i += 2 {
			take(TiedVolumeName, "volumes."+volumes.Content[i].Value, "name", volumes.Content[i], volumes.Content[i+1], volumesInUse)
		}
	}
	if services := core.FindMapValue(doc.Content[0], "services"); services != nil && services.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(services.Content); i += 2 {
			take(TiedContainerName, "services."+services.Content[i].Value, "container_name", services.Content[i], services.Content[i+1], containersInUse)
		}
	}
	if len(detached) == 0 {
		return content, nil, nil
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return nil, nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, nil, err
	}
	return buf.Bytes(), detached, nil
}
