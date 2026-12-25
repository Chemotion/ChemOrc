package proxy

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/rs/zerolog"
	"go.yaml.in/yaml/v3"
)

// Every instance the proxy routes has a network of its own, shared only
// with the proxy container: its eln joins it (compose.orc.yml, see
// proxyRouteFor), the proxy joins all of them (proxyNetworksBlock), and so
// instances can't reach each other through the proxy's network. nginx and
// Apache reach eln on it at elnProxyAlias:ElnContainerPort, Traefik by the
// label traefik.docker.network. chemOrc creates the networks outside
// Compose (external in both projects): neither the instance's `compose
// down` nor the proxy's may take away a network the other still uses.
// They stay while the proxy is stopped, so the instances can still start,
// and go when no routed instance needs them any more (pruneProxyNetworks).

func init() { core.ProxyRouteFor = proxyRouteFor }

// proxyNetworkName names the network of the instance in the folder
// internalName with this work folder's proxy.
func proxyNetworkName(internalName string) string {
	return ProxyProjectName() + "-" + internalName
}

// elnProxyAlias is the name of the instance's eln on its proxy network,
// which nginx and Apache target. It differs between instances, since the
// proxy is on all their networks at once (on each, "eln" alone would be
// ambiguous to the proxy), and is a valid host name: no underscore.
func elnProxyAlias(internalName string) string {
	return strings.ReplaceAll(internalName, "_", "-") + "-eln"
}

// proxyRouteFor is core.ProxyRouteFor: the routing of the instance
// givenName when a proxy is configured and routes it (see
// proxiedInstances), else nil; an error when the admin's file tags its
// networks (adminNetworksTagged), which would drop the proxy network. It
// makes sure the network exists (not under --dry-run), so the instance's
// next `compose up` finds it even before the proxy is refreshed.
func proxyRouteFor(givenName string) (*core.ProxyRoute, error) {
	settings, ok := ReadProxySettings()
	if !ok || !proxyRoutes(givenName) {
		return nil, nil
	}
	inst, err := core.GetInstance(givenName)
	if err != nil {
		return nil, nil
	}
	if err := adminNetworksTagged(core.WorkPath(core.InstancesWord, inst.Name)); err != nil {
		return nil, err
	}
	route := &core.ProxyRoute{NetworkName: proxyNetworkName(inst.Name), Alias: elnProxyAlias(inst.Name)}
	if settings.Type == "traefik" {
		route.Labels = traefikLabels(givenName, core.GetHost(inst.AccessAddress), settings.SSL, route.NetworkName)
	}
	if !core.DryRun() {
		if err := ensureProxyNetwork(route.NetworkName); err != nil {
			core.LogWarn(err, "Could not create the network %s of %s with the proxy", route.NetworkName, givenName)
		}
	}
	return route, nil
}

// proxyNetworkLabels mark a network as one of this work folder's proxy,
// and as this installation's (a network made before keeps its labels).
func proxyNetworkLabels() []string {
	return append([]string{core.ComponentLabel + "=" + core.ProxyCompanion.Component, "net.chemotion.orc.managed=true", traefikProxyLabel + "=" + ProxyProjectName()}, core.InstallationLabels()...)
}

// ensureProxyNetwork creates the network name unless it exists.
func ensureProxyNetwork(name string) error {
	if _, err := core.ExecCommand(nil, core.Virtualizer, "network", "inspect", "--format", "{{len .Containers}}", name); err == nil {
		return nil
	}
	args := []string{"network", "create"}
	for _, label := range proxyNetworkLabels() {
		args = append(args, "--label", label)
	}
	if _, err := core.ExecCommand(nil, core.Virtualizer, append(args, name)...); err != nil {
		return err
	}
	core.LogDecision("", "proxy network").Str("choice", "create").Str("network", name).
		Str("reason", "an instance the proxy routes needs it, and it did not exist").Msgf("Created the proxy network %s", name)
	return nil
}

// routedNetworks lists, by instance folder, the instances the proxy routes,
// with their network names, in instance-name order.
func routedNetworks() (folders, names []string) {
	instances, err := core.GetInstances()
	if err != nil {
		return nil, nil
	}
	for _, inst := range proxiedInstances(instances) {
		folders = append(folders, inst.Instance.Name)
		names = append(names, proxyNetworkName(inst.Instance.Name))
	}
	return folders, names
}

// ensureProxyNetworks makes sure every routed instance's network exists:
// the proxy's `compose up` refuses a missing external network.
func ensureProxyNetworks() {
	_, names := routedNetworks()
	if settings, ok := ReadProxySettings(); ok && settings.Type == "traefik" {
		names = append(names, SharedNetworkName())
	}
	for _, name := range names {
		if err := ensureProxyNetwork(name); err != nil {
			core.LogWarn(err, "Could not create the proxy network %s", name)
		}
	}
}

// connectRunningInstances joins each routed instance's running eln to its
// network with the proxy, under its alias, unless it is on it already.
// compose.orc.yml does this at the instance's next start; until then the
// proxy (now targeting the network) would not reach an instance that was
// running before it was routed, or before this chemOrc. Its port stays
// published as it was until that restart.
func connectRunningInstances() {
	folders, names := routedNetworks()
	for i, folder := range folders {
		filters := []string{"--filter", "label=com.docker.compose.project=" + folder, "--filter", "label=com.docker.compose.service=" + core.PrimaryService}
		out, err := core.ExecCommand(nil, core.Virtualizer, append([]string{"ps", "-q"}, filters...)...)
		if err != nil {
			continue
		}
		on, _ := core.ExecCommand(nil, core.Virtualizer, append(append([]string{"ps", "-q"}, filters...), "--filter", "network="+names[i])...)
		for id := range strings.FieldsSeq(string(out)) {
			if slices.Contains(strings.Fields(string(on)), id) {
				continue
			}
			if _, err := core.ExecCommand(nil, core.Virtualizer, "network", "connect", "--alias", elnProxyAlias(folder), names[i], id); err == nil {
				core.LogInstance("", zerolog.InfoLevel).Str("decision", "proxy network").Str("choice", "connect").Str("network", names[i]).Str("folder", folder).
					Str("reason", "the instance runs but is not on its network with the proxy").
					Msgf("Connected the running instance %s to its network with the proxy; restart it to publish its port on %s only.", folder, core.LoopbackAddress)
			}
		}
	}
}

// pruneProxyNetworks removes this work folder's proxy networks that no
// routed instance uses any more. A network something is still
// attached to (an instance not restarted since, or the running proxy
// before its next `up`) stays until a later refresh finds it free.
func pruneProxyNetworks() {
	if core.InstallationID() == "" {
		return // the names of this work folder can't be told from another's
	}
	out, err := core.ExecCommand(nil, core.Virtualizer, "network", "ls", "--filter", "label="+core.ComponentLabel+"="+core.ProxyCompanion.Component, "--format", "{{.Name}}")
	if err != nil {
		return
	}
	// Without a proxy nothing is routed. The network other containers use
	// Traefik on always stays: containers stopped now still name it, and
	// Docker counts only running ones as attached (uninstall removes it).
	keep := []string{SharedNetworkName()}
	if ProxyConfigured() {
		_, routed := routedNetworks()
		keep = append(keep, routed...)
	}
	for name := range strings.FieldsSeq(string(out)) {
		ours := strings.HasPrefix(name, ProxyProjectName()+"-")
		if !ours || slices.Contains(keep, name) {
			continue
		}
		attached, err := core.ExecCommand(nil, core.Virtualizer, "network", "inspect", "--format", "{{len .Containers}}", name)
		if err != nil || strings.TrimSpace(string(attached)) != "0" {
			core.LogDecision("", "proxy network").Str("choice", "keep").Str("network", name).
				Str("reason", "no routed instance uses it, but containers are still attached").
				Msgf("Kept the proxy network %s until a later refresh: containers are still attached", name)
			continue
		}
		if _, err := core.ExecCommand(nil, core.Virtualizer, "network", "rm", name); err == nil {
			core.LogInstance("", zerolog.InfoLevel).Str("decision", "proxy network").Str("choice", "remove").Str("network", name).
				Str("reason", "no routed instance uses it and nothing is attached").
				Msgf("Removed the proxy network %s, which no instance uses any more.", name)
		}
	}
}

// LeftProxyNetwork removes the network with the proxy that the instance
// givenName was on until this start, when no proxy routes it any more: while
// it still ran with it, the network could not go. One that is routed keeps it.
func LeftProxyNetwork(givenName string) {
	if core.DryRun() {
		return
	}
	if instances, err := core.GetInstances(); err != nil || (ProxyConfigured() && slices.ContainsFunc(proxiedInstances(instances), func(inst namedInstance) bool { return inst.Name == givenName })) {
		return
	}
	pruneProxyNetworks()
}

// networkKey is the key of an instance's network in the proxy's compose
// file: its folder, unless that is a key the file has already (the default
// network's, the shared one's), which would make a duplicate key.
func networkKey(folder string) string {
	if folder == "default" || folder == sharedNetworkKey {
		return "instance-" + folder
	}
	return folder
}

// proxyServiceNetworks is the `networks:` of the proxy's own service: its
// default network and every routed instance's; "" without routed
// instances (the service then stays on the default network). shared adds
// the network other containers use Traefik on (SharedNetworkName).
func proxyServiceNetworks(shared bool) string {
	folders, _ := routedNetworks()
	if len(folders) == 0 && !shared {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("    networks:\n      - default\n")
	if shared {
		sb.WriteString("      - " + sharedNetworkKey + "\n")
	}
	for _, folder := range folders {
		sb.WriteString("      - " + networkKey(folder) + "\n")
	}
	return sb.String()
}

// proxyNetworksBlock is the top-level `networks:` of the proxy's compose
// file: every routed instance's network, keyed by its folder, as external
// (`name:` plus `external: true`; `external.name` is deprecated), and the
// project's default network with the installation's label. "" with neither.
// shared adds the network other containers use Traefik on, external too:
// chemOrc makes it (ensureProxyNetworks), so that the proxy's `down` never
// tries to remove it while other containers are on it.
func proxyNetworksBlock(shared bool) string {
	folders, names := routedNetworks()
	label := core.InstallationLabelValue()
	if len(folders) == 0 && label == "" && !shared {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("networks:\n")
	if label != "" {
		sb.WriteString("  default:\n    labels:\n      - " + label + "\n")
	}
	if shared {
		sb.WriteString(fmt.Sprintf("  %s:\n    name: %s\n    external: true\n", sharedNetworkKey, SharedNetworkName()))
	}
	for i, folder := range folders {
		sb.WriteString(fmt.Sprintf("  %s:\n    name: %s\n    external: true\n", networkKey(folder), names[i]))
	}
	return sb.String()
}

// syncProxyRouting rewrites the compose.orc.yml of every instance whose
// routing there is not what the configured proxy gives (an instance
// without compose.yml has none yet).
func syncProxyRouting() {
	instances, err := core.GetInstances()
	if err != nil {
		return // no instances yet
	}
	for _, inst := range sortedInstances(instances) {
		dir := core.WorkPath(core.InstancesWord, inst.Instance.Name)
		if exists, _ := core.PathExists(core.JoinPath(dir, core.ComposeFilename)); !exists {
			continue
		}
		want, _ := proxyRouteFor(inst.Name)
		if routedAs(core.JoinPath(dir, core.OrcComposeFilename), want) {
			continue
		}
		details := map[string]string{"name": inst.Instance.Name, "accessAddress": inst.AccessAddress}
		if err := compose.WriteOverrideCompose(inst.Name, details); err != nil {
			core.LogWarn(err, "Could not update the proxy routing (%s) of %s", core.OrcComposeFilename, inst.Name)
		}
	}
}

// routedAs reports whether the compose.orc.yml at path routes its eln
// service as route does (not at all for nil): the same Traefik labels,
// network and alias, and no network shared by all instances.
func routedAs(path string, route *core.ProxyRoute) bool {
	doc, err := core.ReadYamlNode(path)
	if err != nil || len(doc.Content) == 0 {
		return false
	}
	root := doc.Content[0]
	eln := core.FindMapValue(core.FindMapValue(root, "services"), core.PrimaryService)
	strs := func(n *yaml.Node) (out []string) {
		if n != nil {
			_ = n.Decode(&out)
		}
		return out
	}
	have := []string{}
	for _, label := range strs(core.FindMapValue(eln, "labels")) {
		if strings.HasPrefix(label, "traefik.") || strings.HasPrefix(label, traefikProxyLabel+"=") {
			have = append(have, label)
		}
	}
	networks := core.FindMapValue(root, "networks")
	network := core.FindMapValue(core.FindMapValue(networks, core.ProxyNetworkKey), "name")
	if route == nil {
		return len(have) == 0 && network == nil
	}
	aliases := strs(core.FindMapValue(core.FindMapValue(core.FindMapValue(eln, "networks"), core.ProxyNetworkKey), "aliases"))
	want := append([]string{}, route.Labels...)
	return slices.Equal(have, want) && network != nil && network.Value == route.NetworkName && slices.Equal(aliases, []string{route.Alias})
}

// checkAdminNetworks refuses the proxy for the instances it would route
// whose admin file tags their networks (adminNetworksTagged).
func checkAdminNetworks() error {
	instances, err := core.GetInstances()
	if err != nil {
		return nil // no instances yet
	}
	var errs []error
	for _, inst := range proxiedInstances(instances) {
		errs = append(errs, adminNetworksTagged(core.WorkPath(core.InstancesWord, inst.Instance.Name)))
	}
	return errors.Join(errs...)
}

// adminNetworksTagged says where the admin's compose.override.yml in the
// instance folder dir tags the top-level networks or eln's (!override,
// !reset). That file is merged after compose.orc.yml, so the tag would wipe
// the network chemOrc adds there for the proxy (ProxyNetworkKey): Compose
// would refuse the project, or eln would leave the proxy's network. nil
// when it doesn't, or the file can't be read (Compose will say why).
func adminNetworksTagged(dir string) error {
	path := filepath.Join(dir, core.AdminComposeFilename)
	doc, err := core.ReadYamlNode(path)
	if err != nil || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil
	}
	tagged := func(where string, parent *yaml.Node) error {
		for i := 0; parent != nil && parent.Kind == yaml.MappingNode && i+1 < len(parent.Content); i += 2 {
			key, value := parent.Content[i], parent.Content[i+1]
			if key.Value == "networks" && value.Tag != "" && !strings.HasPrefix(value.Tag, "!!") {
				return fmt.Errorf("%s, line %d: `%snetworks: %s` would remove the network %s that chemOrc adds for the proxy; take %s away (keep the networks as plain keys) and try again", path, key.Line, where, value.Tag, core.ProxyNetworkKey, value.Tag)
			}
		}
		return nil
	}
	root := doc.Content[0]
	if err := tagged("", root); err != nil {
		return err
	}
	return tagged("services."+core.PrimaryService+".", core.FindMapValue(core.FindMapValue(root, "services"), core.PrimaryService))
}
