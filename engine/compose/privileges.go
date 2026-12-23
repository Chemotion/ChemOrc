package compose

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/rs/zerolog"
	"go.yaml.in/yaml/v3"
)

// Minimal privileges are chemOrc's, like everything else it sets for an
// instance: the level is recorded in chem_orc.yml (core.PrivilegesKey),
// and WriteOverrideCompose writes cap_drop, cap_add and security_opt of
// core.PrivilegeSets into each enabled service of compose.orc.yml
// (applyPrivileges). A service the orc file turns off gets nothing.
//
// The admin's compose.override.yml comes last and has the final say. Docker
// Compose merges these three keys as lists across files (compose-go,
// override/merge.go and override/uncity.go): a later file's entries are
// added to the earlier ones, cap_add and cap_drop without repeating a value,
// security_opt without repeating an identical entry. So an admin adds a
// capability with a plain `cap_add: [NET_ADMIN]`; to drop fewer, or to lift
// no-new-privileges, the key must be tagged `!override` (replace the list)
// or `!reset []` (empty it). ReadPrivileges names the admin's keys of those
// services and warns what they take away.
//
// PrivilegesState is the privileges of an instance: its level, what
// compose.orc.yml gives which service, and what the admin's
// compose.override.yml changes about it.
type PrivilegesState struct {
	// Level is core.PrivilegesMinimal or core.PrivilegesStandard.
	Level string `json:"level"`
	// Services get minimal privileges in compose.orc.yml.
	Services []string `json:"services"`
	// AdminKeys are the admin's own privilege keys (service.key) in
	// compose.override.yml for those services.
	AdminKeys []string `json:"adminKeys"`
	// Warnings name what the admin's keys take away, and what a service
	// lacks.
	Warnings []string `json:"warnings"`
}

// privilegeKeys are the keys of a service minimal privileges set.
var privilegeKeys = []string{"cap_drop", "cap_add", "security_opt"}

// privilegeSet is the row of core.PrivilegeSets chemOrc writes for
// service (not one compose.yml hardens itself).
func privilegeSet(service string) (core.PrivilegeSet, bool) {
	for _, set := range core.PrivilegeSets {
		if set.Service == service && !set.InPayload {
			return set, true
		}
	}
	return core.PrivilegeSet{}, false
}

// flowList is a sequence node of values in flow style ([A, B]).
func flowList(values ...string) *yaml.Node {
	node := core.ToYamlNode(values)
	node.Style = yaml.FlowStyle
	return node
}

// setServicePrivileges writes the keys of set into a service's mapping.
func setServicePrivileges(svc *yaml.Node, set core.PrivilegeSet) {
	core.SetMapValue(svc, "cap_drop", flowList("ALL"))
	if len(set.CapAdd) > 0 {
		core.SetMapValue(svc, "cap_add", flowList(set.CapAdd...))
	} else {
		core.DeleteMapKey(svc, "cap_add")
	}
	opt := flowList(core.PrivilegesNoNewPrivileges)
	opt.Content[0].Style = yaml.DoubleQuotedStyle
	core.SetMapValue(svc, "security_opt", opt)
}

// applyPrivileges writes level into the services of compose.orc.yml
// (servicesNode): with minimal, each service of compose.yml (compServices)
// that the orc file leaves on and that has a set gets its keys; else the
// keys go. It returns the services with minimal privileges.
func applyPrivileges(servicesNode, compServices *yaml.Node, level string) []string {
	var hardened []string
	if compServices == nil || compServices.Kind != yaml.MappingNode {
		return hardened
	}
	for i := 0; i+1 < len(compServices.Content); i += 2 {
		name := compServices.Content[i].Value
		svc := core.FindMapValue(servicesNode, name)
		if svc != nil && (svc.Tag == "!override" || svc.Tag == "!reset") && svc.Value == "null" {
			continue
		}
		if set, ok := privilegeSet(name); ok && level == core.PrivilegesMinimal {
			if svc == nil {
				svc = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
				core.SetMapValue(servicesNode, name, svc)
			}
			setServicePrivileges(svc, set)
			hardened = append(hardened, name)
			continue
		}
		if svc == nil || svc.Kind != yaml.MappingNode {
			continue
		}
		had := len(svc.Content)
		for _, key := range privilegeKeys {
			core.DeleteMapKey(svc, key)
		}
		// a service only the keys brought into the file leaves it again
		if had > 0 && len(svc.Content) == 0 {
			core.DeleteMapKey(servicesNode, name)
		}
	}
	return hardened
}

// writePrivileges gives the services of compose.orc.yml (servicesNode)
// that are left on the keys of the level chem_orc.yml records.
func writePrivileges(givenName string, compServicesNode, servicesNode *yaml.Node) {
	level := core.InstancePrivileges(givenName)
	if level == "" {
		level = core.PrivilegesStandard
	}
	// info when the keys differ from the file's before, else debug: the
	// file is written at every start
	keysBefore := privilegeSignature(servicesNode)
	hardened := applyPrivileges(servicesNode, compServicesNode, level)
	logLevel := zerolog.DebugLevel
	if privilegeSignature(servicesNode) != keysBefore {
		logLevel = zerolog.InfoLevel
	}
	decision := core.LogInstance(givenName, logLevel).Str("decision", "privileges").Str("choice", level).Str("file", core.OrcComposeFilename)
	if level == core.PrivilegesMinimal {
		decision.Strs("services", hardened).Msgf("%s: minimal privileges in %s for %s", givenName, core.OrcComposeFilename, strings.Join(hardened, ", "))
	} else {
		decision.Msgf("%s: standard privileges (the images' own): no privilege keys in %s", givenName, core.OrcComposeFilename)
	}
}

// privilegeSignature is the privilege keys of the services of an orc file
// (servicesNode) as one comparable text.
func privilegeSignature(servicesNode *yaml.Node) string {
	var sb strings.Builder
	for i := 0; servicesNode != nil && servicesNode.Kind == yaml.MappingNode && i+1 < len(servicesNode.Content); i += 2 {
		for _, key := range privilegeKeys {
			if _, v := mapKey(servicesNode.Content[i+1], key); v != nil {
				sb.WriteString(servicesNode.Content[i].Value + "." + key + "=" + strings.Join(listValues(v), ",") + ";")
			}
		}
	}
	return sb.String()
}

// PrivilegesCompose is a compose file with the minimal privileges of the
// services named, as chemOrc writes them into compose.orc.yml.
// tools/privileges checks them with it.
func PrivilegesCompose(services []string) (string, error) {
	doc := core.NewEmptyYamlDoc()
	servicesNode := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	core.SetMapValue(doc.Content[0], "services", servicesNode)
	for _, s := range services {
		set, ok := privilegeSet(s)
		if !ok {
			continue
		}
		svc := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		setServicePrivileges(svc, set)
		core.SetMapValue(servicesNode, s, svc)
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return "", err
	}
	if err := enc.Close(); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// PrivilegesFromOrc is the privileges a compose.orc.yml (content) stands
// for: minimal when a service there drops every capability, else standard.
// For a new instance made from a snapshot or another instance.
func PrivilegesFromOrc(content []byte) string {
	var doc yaml.Node
	if err := yaml.Unmarshal(content, &doc); err != nil || len(doc.Content) == 0 {
		return core.PrivilegesStandard
	}
	_, services := mapKey(doc.Content[0], "services")
	for i := 0; services != nil && services.Kind == yaml.MappingNode && i+1 < len(services.Content); i += 2 {
		if _, drop := mapKey(services.Content[i+1], "cap_drop"); slices.Contains(listValues(drop), "ALL") {
			return core.PrivilegesMinimal
		}
	}
	return core.PrivilegesStandard
}

// parseAdmin reads the admin's file as YAML: its top-level mapping, or nil
// for a file that holds none (empty, comments only).
func parseAdmin(content []byte) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(content, &doc); err != nil {
		return nil, core.ToError("%s is not valid YAML: %w", core.AdminComposeFilename, err)
	}
	if len(doc.Content) == 0 {
		return nil, nil
	}
	root := doc.Content[0]
	if root.Kind == yaml.ScalarNode && root.Tag == "!!null" {
		return nil, nil
	}
	if root.Kind != yaml.MappingNode {
		return nil, core.ToError("%s does not hold a mapping at its top", core.AdminComposeFilename)
	}
	return root, nil
}

// mapKey is the key node and value node of key in a mapping.
func mapKey(node *yaml.Node, key string) (*yaml.Node, *yaml.Node) {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil, nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i], node.Content[i+1]
		}
	}
	return nil, nil
}

func adminPath(givenName string) (string, string) {
	dir := core.WorkPath(core.InstancesWord, core.GetInternalName(givenName))
	return dir, filepath.Join(dir, core.AdminComposeFilename)
}

// listValues are the values of a sequence of scalars.
func listValues(node *yaml.Node) []string {
	var values []string
	if node == nil || node.Kind != yaml.SequenceNode {
		return values
	}
	for _, item := range node.Content {
		values = append(values, item.Value)
	}
	return values
}

// adminKey is the value of key in the admin's service: its own, else one
// merged in (`<<:`).
func adminKey(svc *yaml.Node, key string) *yaml.Node {
	if _, own := mapKey(svc, key); own != nil {
		return own
	}
	_, merge := mapKey(svc, "<<")
	if merge == nil {
		return nil
	}
	sources := []*yaml.Node{merge}
	if merge.Kind == yaml.SequenceNode {
		sources = merge.Content
	}
	for _, src := range sources {
		if src.Kind == yaml.AliasNode {
			src = src.Alias
		}
		if _, v := mapKey(src, key); v != nil {
			return v
		}
	}
	return nil
}

// mergedList is a list key as Compose merges it: chemOrc's (orc) with the
// admin's (admin, nil when they have none) added, unless the admin's is
// tagged !override (it replaces) or !reset (it empties), or the admin's
// whole service is !override (theirs alone).
func mergedList(orc []string, admin *yaml.Node, serviceOverride bool) []string {
	switch {
	case admin == nil && serviceOverride:
		return nil
	case admin == nil:
		return orc
	case admin.Tag == "!reset":
		return nil
	case admin.Tag == "!override" || serviceOverride:
		return listValues(admin)
	}
	out := slices.Clone(orc)
	for _, v := range listValues(admin) {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// hasCap reports whether a capability list holds value (with or without the
// CAP_ prefix Docker also accepts).
func hasCap(list []string, value string) bool {
	for _, v := range list {
		if strings.TrimPrefix(strings.ToUpper(v), "CAP_") == value {
			return true
		}
	}
	return false
}

// readPrivileges reads the PrivilegesState of the instance in instanceDir.
func readPrivileges(givenName, instanceDir string) (PrivilegesState, error) {
	st := PrivilegesState{Level: core.PrivilegesStandard, Services: []string{}, AdminKeys: []string{}, Warnings: []string{}}
	raw, err := os.ReadFile(filepath.Join(instanceDir, core.AdminComposeFilename))
	if err != nil && !os.IsNotExist(err) {
		return st, err
	}
	if level := core.InstancePrivileges(givenName); level != "" {
		st.Level = level
	}
	adminRoot, err := parseAdmin(raw)
	if err != nil {
		return st, err
	}
	_, adminServices := mapKey(adminRoot, "services")
	var orcServices *yaml.Node
	if orcDoc, errOrc := core.ReadYamlNode(filepath.Join(instanceDir, core.OrcComposeFilename)); errOrc == nil && len(orcDoc.Content) > 0 {
		_, orcServices = mapKey(orcDoc.Content[0], "services")
	}
	if st.Level == core.PrivilegesMinimal {
		for _, set := range core.PrivilegeSets {
			_, svc := mapKey(orcServices, set.Service)
			if set.InPayload || svc == nil {
				continue
			}
			orcKeys := map[string][]string{}
			for _, key := range privilegeKeys {
				_, v := mapKey(svc, key)
				orcKeys[key] = listValues(v)
			}
			if !slices.Contains(orcKeys["cap_drop"], "ALL") {
				continue
			}
			st.Services = append(st.Services, set.Service)
			_, own := mapKey(adminServices, set.Service)
			if own != nil && own.Tag == "!reset" {
				// the admin's own file takes the service out
				continue
			}
			whole := own != nil && own.Tag == "!override"
			effective := map[string][]string{}
			for _, key := range privilegeKeys {
				a := adminKey(own, key)
				if a != nil {
					st.AdminKeys = append(st.AdminKeys, set.Service+"."+key)
				}
				effective[key] = mergedList(orcKeys[key], a, whole)
			}
			st.Warnings = append(st.Warnings, privilegeWarnings(set, effective)...)
		}
		st.Warnings = append(st.Warnings, pinWarnings(givenName, st.Services)...)
	}
	return st, nil
}

// privilegeWarnings say what the merged keys of a service (effective) take
// away from its set.
func privilegeWarnings(set core.PrivilegeSet, effective map[string][]string) []string {
	var warnings []string
	if !hasCap(effective["cap_drop"], "ALL") {
		warnings = append(warnings, core.ToSprintf("%s keeps the image's capabilities: its cap_drop in %s replaces [ALL]", set.Service, core.AdminComposeFilename))
	} else {
		var lacking []string
		for _, c := range set.CapAdd {
			if !hasCap(effective["cap_add"], c) && !hasCap(effective["cap_add"], "ALL") {
				lacking = append(lacking, c)
			}
		}
		if len(lacking) > 0 {
			warnings = append(warnings, core.ToSprintf("%s drops every capability but lacks %s: %s", set.Service, strings.Join(lacking, ", "), set.Missing))
		}
	}
	if !slices.Contains(effective["security_opt"], core.PrivilegesNoNewPrivileges) {
		warnings = append(warnings, core.ToSprintf("%s may gain new privileges: its security_opt in %s replaces %q", set.Service, core.AdminComposeFilename, core.PrivilegesNoNewPrivileges))
	}
	return warnings
}

// ReadPrivileges reads the privileges of an instance: its level, the
// services compose.orc.yml gives minimal privileges, and what its
// compose.override.yml changes about them (read only).
func ReadPrivileges(givenName string) (PrivilegesState, error) {
	dir, _ := adminPath(givenName)
	return readPrivileges(givenName, dir)
}

// SetPrivileges switches an instance to level (core.PrivilegesMinimal or
// core.PrivilegesStandard): it records the level in chem_orc.yml and
// writes compose.orc.yml again (WriteOverrideCompose), which gives the
// services their keys or takes them away. compose.override.yml is not
// written. changed says whether the level or a file changed, so
// that a running instance needs a restart.
func SetPrivileges(givenName, level string) (state PrivilegesState, changed bool, err error) {
	done := core.ActionStart("privileges "+level, givenName)
	defer func() { done(err, recover()) }()
	defer core.HoldInterrupt("change of the privileges of " + givenName)(&err)
	if level != core.PrivilegesMinimal && level != core.PrivilegesStandard {
		return state, false, core.ToError("privileges are %s or %s, not %q", core.PrivilegesMinimal, core.PrivilegesStandard, level)
	}
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return state, false, core.ToError("invalid instance name")
	}
	inst, err := core.GetInstance(givenName)
	if err != nil {
		return state, false, err
	}
	dir := core.WorkPath(core.InstancesWord, name)
	orcPath, adminFile := filepath.Join(dir, core.OrcComposeFilename), filepath.Join(dir, core.AdminComposeFilename)
	orcBefore, _ := os.ReadFile(orcPath)
	adminBefore, _ := os.ReadFile(adminFile)
	before, err := readPrivileges(givenName, dir)
	if err != nil {
		return state, false, err
	}
	recorded := core.InstancePrivileges(givenName)
	core.SetInstancePrivileges(givenName, level)
	if err := WriteOverrideCompose(givenName, map[string]string{"name": name, "accessAddress": inst.AccessAddress}); err != nil {
		core.SetInstancePrivileges(givenName, recorded)
		return state, false, err
	}
	if err := core.WriteConfig(false); err != nil {
		// not recorded: the files go back to what the recorded level gives
		core.SetInstancePrivileges(givenName, recorded)
		if errBack := restoreOrcFile(orcPath, orcBefore); errBack != nil {
			core.LogWarn(errBack, "Could not put %s back after the privileges could not be recorded", core.OrcComposeFilename)
		}
		return state, false, err
	}
	if core.DryRun() {
		core.SetInstancePrivileges(givenName, recorded) // nothing was written: nothing stays recorded
	}
	orcAfter, _ := os.ReadFile(orcPath)
	adminAfter, _ := os.ReadFile(adminFile)
	changed = before.Level != level || !bytes.Equal(orcBefore, orcAfter) || !bytes.Equal(adminBefore, adminAfter)
	if state, err = readPrivileges(givenName, dir); err != nil {
		return state, false, err
	}
	decision := core.LogDecision(givenName, "privileges").Str("from", before.Level).Str("choice", level).Str("file", core.OrcComposeFilename).Strs("services", state.Services)
	if changed {
		decision.Msgf("%s: privileges %s, written into %s.", givenName, level, core.OrcComposeFilename)
	} else {
		decision.Msgf("%s: privileges are %s already.", givenName, level)
	}
	reportState(givenName, state)
	return state, changed, nil
}

// restoreOrcFile puts compose.orc.yml back as it was read (a file that did
// not exist is removed).
func restoreOrcFile(path string, content []byte) error {
	if content == nil {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	return core.WriteFileAtomic(path, content, core.PrivateFileMode)
}

// reportState names the admin's keys and what a service lacks.
func reportState(givenName string, state PrivilegesState) {
	if len(state.AdminKeys) > 0 {
		core.LogInstance(givenName, zerolog.InfoLevel).Str("decision", "privileges").Str("kind", "admin keys").Strs("keys", state.AdminKeys).
			Msgf("%s: your own %s in %s are merged over the privileges in %s (Compose adds list entries; !override replaces a list, !reset [] empties it).",
				givenName, strings.Join(state.AdminKeys, ", "), core.AdminComposeFilename, core.OrcComposeFilename)
	}
	for _, w := range state.Warnings {
		core.LogInstance(givenName, zerolog.WarnLevel).Str("decision", "privileges").Str("kind", "warning").Msgf("%s: %s", givenName, w)
	}
}
