package compose

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/rs/zerolog"
	"go.yaml.in/yaml/v3"
)

// Per-link networks: with instances.<name>.networks set to
// per-link, compose.orc.yml gives every link of core.ServiceLinks its
// own network and each service only the networks of its links, replacing
// compose.yml's shared network with `networks: !override`. Shared (the
// default) writes nothing about networks but eln's proxy network.

// activeLinks are the links of the table whose network an instance needs:
// the callee is on (a network for the internet only needs a member that is
// on) and at least one caller is.
func activeLinks(on func(string) bool) []core.ServiceLink {
	var links []core.ServiceLink
	for _, link := range core.ServiceLinks {
		if link.Callee != "" && !on(link.Callee) {
			continue
		}
		if slices.ContainsFunc(link.Callers, on) {
			links = append(links, link)
		}
	}
	return links
}

// serviceImage is the image service runs: compose.orc.yml's (a pin) over
// compose.yml's; "" when neither says.
func serviceImage(compServices, orcServices *yaml.Node, service string) string {
	for _, services := range []*yaml.Node{orcServices, compServices} {
		if entry := core.FindMapValue(services, service); entry != nil && entry.Kind == yaml.MappingNode {
			if image := core.FindMapValue(entry, "image"); image != nil && image.Value != "" {
				return image.Value
			}
		}
	}
	return ""
}

// ELNImage is the image the instance's eln container is made from: a pin in
// compose.orc.yml comes before compose.yml. "" when that can't be told.
func ELNImage(givenName string) string {
	compServices, orcServices, err := instanceServiceFiles(givenName)
	if err != nil {
		core.LogDebugErr(err, "Could not read the image of %s in the compose files of %s", core.PrimaryService, givenName)
		return ""
	}
	return serviceImage(compServices, orcServices, core.PrimaryService)
}

// runsELNImage says whether service, not eln itself, runs eln's image (the
// worker, or any other service made from it): such a service joins every
// link network eln joins, needed by today's calls or not, since code in
// that image may call any service eln can. Only
// the networks of core.ServiceLinks: external networks eln is on (the
// proxy's, or one the admin adds in compose.override.yml) stay eln's alone.
func runsELNImage(compServices, orcServices *yaml.Node, service string) bool {
	eln := serviceImage(compServices, orcServices, core.PrimaryService)
	return service != core.PrimaryService && eln != "" && serviceImage(compServices, orcServices, service) == eln
}

// linkReason says why service is on a link, for the decision line.
func linkReason(link core.ServiceLink, service string) string {
	switch {
	case link.Callee == "":
		return link.Key + ": the internet"
	case link.Callee == service:
		return link.Key + ": called by " + strings.Join(link.Callers, ", ")
	}
	return link.Key + ": calls " + link.Callee
}

// applyNetworks writes the networks of the services into compose.orc.yml
// (root, its services orcServices) for the instance's setting: per-link
// networks, or none of them (shared). It runs after the services were
// turned on and off (a service that is `!reset null` is off) and after
// eln's proxy network was set (route), which per-link keeps.
func applyNetworks(givenName, project, instanceDir string, root, compServices, orcServices *yaml.Node, route *core.ProxyRoute) {
	mode := core.InstanceNetworks(givenName)
	networks := core.FindMapValue(root, "networks")
	// Drop the link networks of an earlier write; per-link adds them again.
	if networks != nil && networks.Kind == yaml.MappingNode {
		var stale []string
		for i := 0; i+1 < len(networks.Content); i += 2 {
			if key := networks.Content[i].Value; strings.HasPrefix(key, core.LinkNetworkPrefix) || strings.HasPrefix(key, core.EgressNetworkPrefix) {
				stale = append(stale, key)
			}
		}
		for _, key := range stale {
			core.DeleteMapKey(networks, key)
		}
	}
	if compServices == nil || compServices.Kind != yaml.MappingNode {
		return
	}
	on := func(service string) bool {
		return core.FindMapValue(compServices, service) != nil && !isNullOverride(core.FindMapValue(orcServices, service))
	}

	if mode != core.NetworksPerLink {
		for i := 0; i < len(compServices.Content); i += 2 {
			service := compServices.Content[i].Value
			entry := core.FindMapValue(orcServices, service)
			if entry == nil || entry.Kind != yaml.MappingNode {
				continue
			}
			if service != core.PrimaryService {
				core.DeleteMapKey(entry, "networks")
			}
			if slices.Contains(core.NoNetworkServices, service) {
				core.DeleteMapKey(entry, "network_mode")
				if len(entry.Content) == 0 {
					core.DeleteMapKey(orcServices, service)
				}
			}
		}
		core.LogDecision(givenName, "networks").Str("choice", core.NetworksShared).Str("reason", "the default; per-link is opt-in").
			Msgf("The services of %s share the network of %s", givenName, core.ComposeFilename)
		return
	}

	links := activeLinks(on)
	labels := append([]string{core.ToSprintf("net.chemotion.orc.project=%s", project), "net.chemotion.orc.managed=true"}, core.InstallationLabels()...)
	for _, link := range links {
		network := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		if link.Internal {
			core.SetMapValue(network, "internal", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"})
		}
		core.SetMapValue(network, "labels", core.ToYamlNode(labels))
		core.SetPathValue(root, []string{"networks", link.Key}, network)
	}

	for i := 0; i < len(compServices.Content); i += 2 {
		service := compServices.Content[i].Value
		if !on(service) {
			continue
		}
		decision := core.LogDecision(givenName, "networks").Str("service", service).Str("choice", core.NetworksPerLink)
		if slices.Contains(core.NoNetworkServices, service) {
			core.SetPathValue(root, []string{"services", service, "network_mode"}, core.ToYamlNode("none"))
			core.SetPathValue(root, []string{"services", service, "networks"}, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!reset", Value: "null"})
			decision.Strs("networks", []string{}).Str("reason", "it calls no service and needs no internet").
				Msgf("%s of %s gets no network", service, givenName)
			continue
		}
		joined := &yaml.Node{Kind: yaml.MappingNode, Tag: "!override"}
		var keys, reasons []string
		if service == core.PrimaryService && route != nil {
			aliases := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			core.SetMapValue(aliases, "aliases", core.ToYamlNode([]string{route.Alias}))
			core.SetMapValue(joined, core.ProxyNetworkKey, aliases)
			keys, reasons = append(keys, core.ProxyNetworkKey), append(reasons, core.ProxyNetworkKey+": the proxy routes it")
		}
		elnImage := runsELNImage(compServices, orcServices, service)
		for _, link := range links {
			members := core.LinkMembers(link)
			switch {
			case slices.Contains(members, service):
				keys, reasons = append(keys, link.Key), append(reasons, linkReason(link, service))
			case elnImage && slices.Contains(members, core.PrimaryService):
				keys, reasons = append(keys, link.Key), append(reasons, link.Key+": runs eln's image, so is on every network of eln")
			default:
				continue
			}
			core.SetMapValue(joined, link.Key, &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"})
		}
		if len(keys) == 0 {
			core.DeleteMapKey(core.FindMapValue(orcServices, service), "networks")
			core.LogInstance(givenName, zerolog.WarnLevel).Str("decision", "networks").Str("service", service).Str("choice", core.ComposeFilename).
				Str("reason", "not in chemOrc's link table").
				Msgf("%s of %s is in no link chemOrc knows: it keeps the networks %s gives it, and reaches no other service in per-link mode", service, givenName, core.ComposeFilename)
			continue
		}
		core.SetPathValue(root, []string{"services", service, "networks"}, joined)
		decision.Strs("networks", keys).Str("reason", strings.Join(reasons, "; ")).
			Msgf("%s of %s joins %s", service, givenName, strings.Join(keys, ", "))
	}

	clash, extra := adminNetworkEntries(instanceDir)
	for _, entry := range clash {
		core.LogWarn(nil, "%s of %s: %s; per-link networks don't work while it is there", core.AdminComposeFilename, givenName, entry)
	}
	for _, entry := range extra {
		core.LogInstance(givenName, zerolog.InfoLevel).Str("decision", "networks").Str("choice", "admin addition").Str("file", core.AdminComposeFilename).
			Msgf("%s of %s: %s", core.AdminComposeFilename, givenName, entry)
	}
}

// writeNetworks declares the networks of compose.orc.yml (root): compose.yml's
// with the labels of the project project, the proxy's while it routes the
// instance (route), and what applyNetworks gives for the instance's setting.
func writeNetworks(givenName, project, instanceDir string, root, compServicesNode, servicesNode *yaml.Node, route *core.ProxyRoute) {
	core.SetPathValue(root, []string{"networks", "chemotion"}, &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"})
	core.SetPathValue(root, []string{"networks", "chemotion", "labels"}, core.ToYamlNode(append([]string{core.ToSprintf("%s=%s", core.LabelProject, project), core.LabelManaged + "=true"}, core.InstallationLabels()...)))
	if route != nil {
		proxyNetwork := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		core.SetMapValue(proxyNetwork, "name", core.ToYamlNode(route.NetworkName))
		core.SetMapValue(proxyNetwork, "external", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"})
		core.SetPathValue(root, []string{"networks", core.ProxyNetworkKey}, proxyNetwork)
	} else {
		core.DeleteMapKey(core.FindMapValue(root, "networks"), core.ProxyNetworkKey)
	}
	// Per-link networks (opt-in) or compose.yml's shared one.
	applyNetworks(givenName, project, instanceDir, root, compServicesNode, servicesNode, route)
}

// adminNetworkEntries reads what the admin's compose.override.yml in the
// instance folder dir does to per-link networks. It is merged after
// compose.orc.yml, so:
//   - clash: a tagged (!override, !reset) top-level `networks` or a
//     service's `networks` replaces or removes chemOrc's networks, and a
//     service's `network_mode` can't be combined with networks: Compose
//     refuses the project or the service loses its links;
//   - extra: a service's plain `networks` adds to its links (for example
//     compose.yml's shared network again): it works, but that service is
//     not isolated as the table says.
//
// Both are empty when the file can't be read (Compose will say why).
func adminNetworkEntries(dir string) (clash, extra []string) {
	doc, err := core.ReadYamlNode(filepath.Join(dir, core.AdminComposeFilename))
	if err != nil || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, nil
	}
	root := doc.Content[0]
	tagged := func(n *yaml.Node) bool { return n != nil && n.Tag != "" && !strings.HasPrefix(n.Tag, "!!") }
	if top := core.FindMapValue(root, "networks"); tagged(top) {
		clash = append(clash, core.ToSprintf("`networks: %s` would remove the link networks chemOrc declares", top.Tag))
	}
	services := core.FindMapValue(root, "services")
	if services == nil || services.Kind != yaml.MappingNode {
		return clash, extra
	}
	for i := 0; i+1 < len(services.Content); i += 2 {
		name, service := services.Content[i].Value, services.Content[i+1]
		if service.Kind != yaml.MappingNode {
			continue
		}
		nets := core.FindMapValue(service, "networks")
		switch {
		case tagged(nets):
			clash = append(clash, core.ToSprintf("`services.%s.networks: %s` replaces the links chemOrc gives %s", name, nets.Tag, name))
		case nets != nil && !(nets.Kind == yaml.ScalarNode && nets.Value == "null"):
			extra = append(extra, core.ToSprintf("services.%s.networks adds networks to the links chemOrc gives %s", name, name))
		}
		if mode := core.FindMapValue(service, "network_mode"); mode != nil {
			clash = append(clash, core.ToSprintf("`services.%s.network_mode: %s` can't be combined with the links chemOrc gives %s", name, mode.Value, name))
		}
	}
	return clash, extra
}

// SetNetworks switches the networks of an instance to mode (shared or
// per-link): it writes the setting to chem_orc.yml and generates
// compose.orc.yml from it. Per-link is refused while the admin's
// compose.override.yml clashes with it (adminNetworkEntries). changed is
// false when the instance had mode already. The containers take the
// change when they are created again (a restart; the caller offers it).
func SetNetworks(givenName, mode string) (changed bool, err error) {
	done := core.ActionStart("networks "+mode, givenName)
	defer func() { done(err, recover()) }()
	defer core.HoldInterrupt("change of the networks of " + givenName)(&err)
	if !core.ValidNetworksMode(mode) {
		return false, core.ToError("networks are %s or %s, not %q", core.NetworksShared, core.NetworksPerLink, mode)
	}
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return false, core.ToError("invalid instance name")
	}
	inst, err := core.GetInstance(givenName)
	if err != nil {
		return false, err
	}
	instanceDir := core.WorkPath(core.InstancesWord, name)
	before := core.InstanceNetworks(givenName)
	decision := core.LogDecision(givenName, "networks switch").Str("from", before).Str("choice", mode)
	if before == mode {
		decision.Str("reason", "unchanged").Msgf("The networks of %s are %s already", givenName, mode)
		return false, nil
	}
	if mode == core.NetworksPerLink {
		clash, extra := adminNetworkEntries(instanceDir)
		if len(clash) > 0 {
			return false, core.ToError("%s of %s is in the way of per-link networks: %s; take that away and try again", core.AdminComposeFilename, givenName, strings.Join(clash, "; "))
		}
		for _, entry := range extra {
			core.LogWarn(nil, "%s of %s: %s; that service is not isolated as chemOrc's link table says", core.AdminComposeFilename, givenName, entry)
		}
	}
	orcPath := filepath.Join(instanceDir, core.OrcComposeFilename)
	err = core.UpdateConfig(func(c *core.ConfigChange) error {
		if err := c.Set(core.NetworksKey(givenName), mode); err != nil {
			return err
		}
		if err := c.KeepFile(orcPath); err != nil {
			return err
		}
		return WriteOverrideCompose(givenName, map[string]string{"name": name, "accessAddress": inst.AccessAddress})
	})
	if err != nil {
		return false, err
	}
	if core.DryRun() {
		core.SetInstanceNetworks(givenName, before) // nothing was written: nothing stays recorded
	}
	decision.Str("reason", "asked for").Msgf("The networks of %s are now %s", givenName, mode)
	return true, nil
}

// NetworksFromOrc is the networks setting a compose.orc.yml (content)
// stands for: per-link when it declares a link network, else shared. For
// a new instance made from a snapshot or another instance.
func NetworksFromOrc(content []byte) string {
	var doc yaml.Node
	if err := yaml.Unmarshal(content, &doc); err != nil || len(doc.Content) == 0 {
		return core.NetworksShared
	}
	networks := core.FindMapValue(doc.Content[0], "networks")
	for i := 0; networks != nil && networks.Kind == yaml.MappingNode && i+1 < len(networks.Content); i += 2 {
		if key := networks.Content[i].Value; strings.HasPrefix(key, core.LinkNetworkPrefix) || strings.HasPrefix(key, core.EgressNetworkPrefix) {
			return core.NetworksPerLink
		}
	}
	return core.NetworksShared
}

// PruneStaleNetworks removes the networks of the instance's Compose project
// that its compose files no longer use after its networks changed: link
// networks of the other mode or of a service turned off, and compose.yml's
// shared network in per-link mode. Call it after `compose up -d`, when the
// containers have left them; Docker refuses a network still in use (kept,
// a debug line). Each one left behind would hold one of Docker's address
// pools. Never under --dry-run.
func PruneStaleNetworks(givenName string) {
	name := core.InternalNameOrEmpty(givenName)
	if name == "" || core.DryRun() {
		return
	}
	compServices, orcServices, err := instanceServiceFiles(givenName)
	if err != nil {
		core.LogDebugErr(err, "No look for stale networks of %s", givenName)
		return
	}
	models, _ := core.ServiceModels(givenName)
	perLink := core.InstanceNetworks(givenName) == core.NetworksPerLink
	wanted := map[string]bool{}
	if perLink {
		on := func(service string) bool {
			enabled, _ := serviceEnabled(models, orcServices, service)
			return core.FindMapValue(compServices, service) != nil && enabled
		}
		for _, link := range activeLinks(on) {
			wanted[link.Key] = true
		}
	}
	networks, err := projectNetworks(name)
	if err != nil {
		core.LogWarn(err, "Could not list the networks of %s; networks it no longer uses may be left behind (`%s system maintain cleanup` lists them)", givenName, core.CommandForCLI)
		return
	}
	for _, n := range networks {
		network, key := n[0], n[1]
		linkKey := strings.HasPrefix(key, core.LinkNetworkPrefix) || strings.HasPrefix(key, core.EgressNetworkPrefix)
		// default: Compose's network for a service without networks. In
		// per-link mode no service uses it (dbupgrade has network_mode:
		// none). In shared mode the release's dbupgrade does: it has exited,
		// so Docker would let the network go, and the next `up` (a snapshot
		// starting db) fails with "network … not found".
		if !(linkKey && !wanted[key]) && !(perLink && (key == "chemotion" || key == "default")) {
			continue
		}
		event := core.LogDecision(givenName, "stale network").Str("network", network)
		if _, errRm := core.ExecCommand(nil, core.Virtualizer, "network", "rm", network); errRm != nil {
			event.Str("choice", "kept").Err(errRm).Msgf("The network %s of %s is no longer used by its files but could not be removed (still in use?)", network, givenName)
			continue
		}
		event.Str("choice", "removed").Msgf("Removed the network %s of %s: its files no longer use it", network, givenName)
	}
}

// networkLsFormat is each network's name and its key in the compose file.
// In `docker network ls --format`, .Labels is one comma-joined string:
// `index .Labels "…"` fails the template, `.Label "…"` gives one label.
const networkLsFormat = `{{.Name}}|{{.Label "com.docker.compose.network"}}`

// projectNetworks lists the networks of the Compose project (the instance
// folder's name) as {name, key in the compose file}.
func projectNetworks(project string) ([][2]string, error) {
	out, err := core.ExecCommand(nil, core.Virtualizer, "network", "ls", "--filter", "label=com.docker.compose.project="+project, "--format", networkLsFormat)
	if err != nil {
		return nil, err
	}
	var networks [][2]string
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		if network, key, _ := strings.Cut(strings.TrimSpace(line), "|"); network != "" {
			networks = append(networks, [2]string{network, key})
		}
	}
	return networks, nil
}

// RemoveProjectNetworks removes every network of the Compose project
// (the instance folder's name), after its `compose down`: that only
// removes the networks the current files declare, not the link networks
// of the other networks mode (or compose.yml's shared one). A network
// Docker refuses (still in use) is named in a warning. Never under
// --dry-run.
func RemoveProjectNetworks(project string) {
	if project == "" || core.DryRun() {
		return
	}
	networks, err := projectNetworks(project)
	if err != nil {
		core.LogWarn(err, "Could not list the networks of %s; `%s system maintain cleanup` lists what is left", project, core.CommandForCLI)
		return
	}
	for _, n := range networks {
		if _, errRm := core.ExecCommand(nil, core.Virtualizer, "network", "rm", n[0]); errRm != nil {
			core.LogWarn(errRm, "Could not remove the network %s of %s; remove it with `docker network rm %s`", n[0], project, n[0])
			continue
		}
		core.LogInfo("Removed the network %s of %s.", n[0], project)
	}
}
