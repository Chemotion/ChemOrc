package compose

import (
	"net/url"

	"github.com/Chemotion/chemOrc/core"
	"go.yaml.in/yaml/v3"
)

// serviceEntries is what the entries of the services in compose.orc.yml are
// written from.
type serviceEntries struct {
	// the instance's given and internal name, and the project's name the
	// labels carry
	givenName, internalName, project string
	// root is the top of compose.orc.yml and services its services;
	// compServices are compose.yml's.
	root, compServices, services *yaml.Node
	route                        *core.ProxyRoute // nil when no proxy routes the instance
	accessAddress                string
	environment                  []string // of eln and worker
	converterSecret              string   // the one to keep; "" for a new one
}

// write writes the entry of every service of compose.yml that is on, in
// compose.yml's order.
func (e serviceEntries) write() {
	if e.compServices == nil || e.compServices.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i < len(e.compServices.Content); i += 2 {
		service := e.compServices.Content[i].Value
		if service == core.ServiceDBUpgrade {
			// the one-off that migrates the database carries the labels
			// too, and nothing else of an entry
			e.set(service, "labels", core.ToYamlNode(e.projectLabels()))
			continue
		}
		if isNullOverride(core.FindMapValue(e.services, service)) {
			continue
		}
		e.writeLabels(service)
		// the first start after an upgrade migrates the database and
		// compiles the assets: a failing check must not count meanwhile
		if preparesItsStart(service) {
			core.SetPathValue(e.root, []string{"services", service, "healthcheck", "start_period"}, core.ToYamlNode(core.ELNStartPeriod))
		}
		if service == core.PrimaryService {
			e.writeProxyNetwork()
			e.writePortBinding()
		}
		e.writeDependsOn(service)
		e.writeOwnSettings(service)
	}
}

// set sets a key of a service's entry.
func (e serviceEntries) set(service, key string, value *yaml.Node) {
	core.SetPathValue(e.root, []string{"services", service, key}, value)
}

// projectLabels are the labels of every service: the project, chemOrc's
// marker and the installation.
func (e serviceEntries) projectLabels() []string {
	return append([]string{core.ToSprintf("%s=%s", core.LabelProject, e.project), core.ManagedLabel}, core.InstallationLabels()...)
}

// writeLabels writes a service's labels: eln's also carry the proxy's
// routing and the web tool's link to the ELN.
func (e serviceEntries) writeLabels(service string) {
	labels := e.projectLabels()
	if service == core.PrimaryService {
		if e.route != nil {
			labels = append(labels, e.route.Labels...)
		}
		if link := dozzleURLLabel(core.InstancePublicURL(e.givenName, e.accessAddress)); link != "" {
			labels = append(labels, link)
		}
	}
	e.set(service, "labels", core.ToYamlNode(labels))
}

// writeProxyNetwork joins eln to its network with the proxy while the proxy
// routes it, under the name nginx and Apache target (compose.yml's networks
// are merged with this one), and takes eln's networks out otherwise.
func (e serviceEntries) writeProxyNetwork() {
	if e.route == nil {
		core.DeleteMapKey(core.FindMapValue(e.services, core.PrimaryService), "networks")
		return
	}
	aliases := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	core.SetMapValue(aliases, "aliases", core.ToYamlNode([]string{e.route.Alias}))
	networks := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	core.SetMapValue(networks, core.ProxyNetworkKey, aliases)
	e.set(core.PrimaryService, "networks", networks)
}

// writePortBinding publishes eln's port on loopback only while a proxy or a
// local Apache serves the instance (see loopbackPorts), and as compose.yml
// says otherwise.
func (e serviceEntries) writePortBinding() {
	core.DeleteMapKey(core.FindMapValue(e.services, core.PrimaryService), "ports")
	behind := ""
	switch {
	case e.route != nil:
		behind = "the proxy routes the instance"
	case core.BehindLocalApache(e.accessAddress):
		behind = "an Apache on this machine serves the instance"
	}
	if behind == "" {
		core.LogDecision(e.givenName, "port binding").Str("choice", core.ComposeFilename).Str("reason", "no proxy routes the instance").
			Msgf("The port of %s is published as %s says: no proxy routes it", e.givenName, core.ComposeFilename)
		return
	}
	ports, errPorts := loopbackPorts(core.FindMapValue(core.FindMapValue(e.compServices, core.PrimaryService), "ports"))
	switch {
	case errPorts != nil:
		core.LogWarn(errPorts, "The port of %s stays published on all interfaces, not on 127.0.0.1 only behind the proxy; write %s in %s as e.g. `4100:4000`", e.givenName, core.JoinKey("services", core.PrimaryService, "ports"), core.ComposeFilename)
	case ports != nil:
		e.set(core.PrimaryService, "ports", ports)
		core.LogDecision(e.givenName, "port binding").Str("choice", "loopback").Str("reason", behind).
			Strs("ports", yamlScalars(ports)).Msgf("Publishing the port of %s on %s only: %s", e.givenName, core.LoopbackAddress, behind)
	}
}

// writeDependsOn overrides a service's depends_on when compose.yml's names a
// service that is off. Docker Compose MERGES (unions) sequence fields like
// depends_on across files by default, so writing a plain filtered list here
// would just be re-unioned with the base file's list and have no effect:
// disabling `spectra` removes the service, but `eln`/`worker` still list it
// in their base depends_on, and compose refuses to start with a dangling
// reference ("service eln depends on undefined service spectra"). The
// `!override` tag forces full replacement instead of merge. It applies to
// every service with a depends_on, not just eln/worker (`spectra` itself
// depends on `msconvert`). When nothing is dropped, an override left by an
// earlier run is removed.
func (e serviceEntries) writeDependsOn(service string) {
	base := core.FindMapValue(e.compServices, service)
	if base == nil || base.Kind != yaml.MappingNode {
		return
	}
	disabled := func(name string) bool { return isNullOverride(core.FindMapValue(e.services, name)) }
	if replaced := filterDependsOn(core.FindMapValue(base, "depends_on"), disabled); replaced != nil {
		replaced.Tag = "!override"
		e.set(service, "depends_on", replaced)
		return
	}
	own := core.FindMapValue(e.services, service)
	if deps := core.FindMapValue(own, "depends_on"); deps != nil && deps.Tag == "!override" {
		core.DeleteMapKey(own, "depends_on")
	}
}

// filterDependsOn is a depends_on without the services that are disabled, in
// either of its forms, the list and the map (service: {condition: ...}); nil
// when none of them is dropped.
func filterDependsOn(depends *yaml.Node, disabled func(string) bool) *yaml.Node {
	changed := false
	switch {
	case depends != nil && depends.Kind == yaml.SequenceNode:
		var kept []string
		for _, dep := range depends.Content {
			if disabled(dep.Value) {
				changed = true
				continue
			}
			kept = append(kept, dep.Value)
		}
		if changed {
			return core.ToYamlNode(kept)
		}
	case depends != nil && depends.Kind == yaml.MappingNode:
		kept := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		for i := 0; i+1 < len(depends.Content); i += 2 {
			if disabled(depends.Content[i].Value) {
				changed = true
				continue
			}
			kept.Content = append(kept.Content, depends.Content[i], depends.Content[i+1])
		}
		if changed {
			return kept
		}
	}
	return nil
}

// writeOwnSettings writes what only some services get: the environment and
// volumes of the ELN's two, and the converter's secret and hosts.
func (e serviceEntries) writeOwnSettings(service string) {
	switch service {
	case core.PrimaryService, core.ServiceWorker:
		e.set(service, "environment", core.ToYamlNode(e.environment))
		volumes := []string{"./shared/log:/chemotion/app/log"}
		// eln's /backup is the instance's snapshot folder, where the
		// snapshot sets live (its backup folder, or the one chosen for
		// it): it replaces the release's ./shared/backup (Compose merges
		// volumes by target).
		if service == core.PrimaryService {
			volumes = append(volumes, core.BackupMountSourceOf(e.internalName)+":"+core.BackupMountTarget)
		}
		e.set(service, "volumes", core.ToYamlNode(volumes))
	case "converter":
		secret := e.converterSecret
		if secret == "" {
			secret = core.GetNewPassword()
		}
		e.set(service, "environment", core.ToYamlNode([]string{"SECRET_KEY=" + secret}))
		e.set(service, "extra_hosts", core.ToYamlNode([]string{core.ConverterVocabularyHost + ":" + core.LoopbackAddress}))
	}
}

// yamlScalars are the values of a sequence of scalars.
func yamlScalars(node *yaml.Node) []string {
	var values []string
	for _, item := range node.Content {
		values = append(values, item.Value)
	}
	return values
}

// loopbackPorts is the eln port list for compose.orc.yml while the proxy
// routes the instance: compose.yml's mappings (base) bound to 127.0.0.1,
// tagged `!override` so it replaces that list instead of adding to it. The
// proxy reaches eln over their shared network; chemOrc's ping and an SSH
// tunnel to the instance use 127.0.0.1, so they keep working. A mapping
// that names an address already keeps it; the admin's compose.override.yml
// is merged after this, so a port bound there stands. Compose needs an IP
// here, not "localhost". nil when compose.yml publishes nothing; an error
// for an entry that isn't a short mapping with a fixed host port.
func loopbackPorts(base *yaml.Node) (*yaml.Node, error) {
	if base == nil || base.Kind != yaml.SequenceNode || len(base.Content) == 0 {
		return nil, nil
	}
	var mappings []string
	for _, entry := range base.Content {
		if entry.Kind != yaml.ScalarNode {
			return nil, core.ToError("an entry of %s is not in the short form `[address:]host-port:container-port`", core.JoinKey("services", core.PrimaryService, "ports"))
		}
		prefix, hostPort, suffix, err := core.SplitPortMapping(entry.Value)
		if err != nil {
			return nil, err
		}
		switch prefix {
		case "", "0.0.0.0:", "[::]:":
			prefix = core.LoopbackAddress + ":"
		}
		mappings = append(mappings, prefix+hostPort+suffix)
	}
	node := core.ToYamlNode(mappings)
	for _, item := range node.Content {
		item.Tag, item.Style = "!!str", yaml.DoubleQuotedStyle
	}
	node.Tag = "!override"
	return node, nil
}

// dozzleURLLabel returns the label that gives Dozzle a link to the ELN's
// web page, "" unless publicURL is an absolute http or https address.
func dozzleURLLabel(publicURL string) string {
	u, err := url.Parse(publicURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return core.LabelDozzleURL + "=" + publicURL
}
