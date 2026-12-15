package compose

import (
	"errors"
	"io"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/rs/zerolog"
	"gopkg.in/yaml.v3"
)

// ClashTraefikHost is the kind of a clash of two Traefik Host rules; the
// other kinds are the Tied* ones.
const ClashTraefikHost = "Traefik Host rule"

// Clash is something an instance's compose files claim on the host that
// another instance of the work folder claims too: a Traefik Host rule, a
// host port, a container_name, or the name of a volume or of a network
// that is not external.
type Clash struct {
	Kind  string
	Value string
	// where this instance claims it: a file of its folder and its line
	File string
	Line int
	// the other instance, and where it claims it
	Other     string
	OtherFile string
	OtherLine int
	Fix       string
}

// Refuses reports whether the clash stops the instance from starting: a
// named volume two instances share, which two databases would write to.
func (c Clash) Refuses() bool { return c.Kind == TiedVolumeName }

// claim is one thing an instance's merged compose files claim on the host.
type claim struct {
	kind, value, file, where string
	line                     int
	hostIP                   string // a host port's bind address, "" for all
}

// serviceClaims is what one service claims, merged over the files.
type serviceClaims struct {
	containerName *claim
	labels        map[string]claim // by label key
	labelOrder    []string
	ports         []claim
}

// namedClaims is a top-level volume or network, merged over the files.
type namedClaims struct {
	name     *claim
	external bool
}

// instanceClaims reads what the compose files in dir claim, merged as
// Compose merges them (InstanceComposeFiles in order): a later file's
// container_name, label and name win; ports are added to unless tagged
// !override (replaced) or !reset (cleared); a service tagged !reset is gone.
func instanceClaims(dir string) ([]claim, error) {
	services := map[string]*serviceClaims{}
	var serviceOrder []string
	volumes, networks := map[string]*namedClaims{}, map[string]*namedClaims{}
	var volumeOrder, networkOrder []string
	for _, file := range core.InstanceComposeFiles {
		path := filepath.Join(dir, file)
		if !core.ExistingFile(path) {
			continue
		}
		doc, err := core.ReadYamlNode(path)
		if err != nil {
			if errors.Is(err, io.EOF) {
				continue
			}
			return nil, core.ToError("cannot read %s: %w", path, err)
		}
		if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
			continue
		}
		root := doc.Content[0]
		if s := core.FindMapValue(root, "services"); s != nil && s.Kind == yaml.MappingNode {
			for i := 0; i+1 < len(s.Content); i += 2 {
				name, node := s.Content[i].Value, s.Content[i+1]
				if node.Tag == "!reset" || node.Tag == "!override" && node.Kind != yaml.MappingNode {
					delete(services, name)
					continue
				}
				sc := services[name]
				if sc == nil || node.Tag == "!override" {
					if sc == nil {
						serviceOrder = append(serviceOrder, name)
					}
					sc = &serviceClaims{labels: map[string]claim{}}
					services[name] = sc
				}
				mergeService(sc, name, file, node)
			}
		}
		for _, top := range []struct {
			key   string
			into  map[string]*namedClaims
			order *[]string
			kind  string
		}{{"volumes", volumes, &volumeOrder, TiedVolumeName}, {"networks", networks, &networkOrder, TiedNetworkName}} {
			m := core.FindMapValue(root, top.key)
			if m == nil || m.Kind != yaml.MappingNode {
				continue
			}
			for i := 0; i+1 < len(m.Content); i += 2 {
				key, node := m.Content[i].Value, m.Content[i+1]
				nc := top.into[key]
				if nc == nil {
					nc = &namedClaims{}
					top.into[key] = nc
					*top.order = append(*top.order, key)
				}
				if n := core.FindMapValue(node, "name"); n != nil && n.Kind == yaml.ScalarNode && n.Value != "" {
					nc.name = &claim{kind: top.kind, value: n.Value, file: file, line: n.Line, where: top.key + "." + key}
				}
				if e := core.FindMapValue(node, "external"); e != nil {
					nc.external = e.Value == "true"
				}
			}
		}
	}

	var claims []claim
	for _, name := range serviceOrder {
		sc := services[name]
		if sc == nil {
			continue
		}
		if sc.containerName != nil {
			claims = append(claims, *sc.containerName)
		}
		claims = append(claims, sc.ports...)
		for _, key := range sc.labelOrder {
			l, ok := sc.labels[key]
			if !ok || !routerRule.MatchString(key) {
				continue
			}
			for _, host := range traefikHosts(l.value) {
				c := l
				c.kind, c.value = ClashTraefikHost, host
				claims = append(claims, c)
			}
		}
	}
	for _, key := range volumeOrder {
		if nc := volumes[key]; nc.name != nil {
			claims = append(claims, *nc.name)
		}
	}
	for _, key := range networkOrder {
		if nc := networks[key]; nc.name != nil && !nc.external {
			claims = append(claims, *nc.name)
		}
	}
	return claims, nil
}

// mergeService adds one file's definition of a service to its claims.
func mergeService(sc *serviceClaims, service, file string, node *yaml.Node) {
	if node.Kind != yaml.MappingNode {
		return
	}
	base := "services." + service
	if n := core.FindMapValue(node, "container_name"); n != nil && n.Kind == yaml.ScalarNode && n.Value != "" {
		sc.containerName = &claim{kind: TiedContainerName, value: n.Value, file: file, line: n.Line, where: base + ".container_name"}
	}
	if ports := core.FindMapValue(node, "ports"); ports != nil {
		if ports.Tag == "!override" || ports.Tag == "!reset" {
			sc.ports = nil
		}
		if ports.Kind == yaml.SequenceNode {
			for _, p := range ports.Content {
				published, at := hostPortOf(p)
				if published == "" {
					continue
				}
				hostIP, port := "", published
				if i := strings.LastIndex(published, ":"); i >= 0 {
					hostIP, port = published[:i], published[i+1:]
				}
				sc.ports = append(sc.ports, claim{kind: TiedHostPort, value: port, hostIP: hostIP, file: file, line: at.Line, where: base + ".ports"})
			}
		}
	}
	if labels := core.FindMapValue(node, "labels"); labels != nil {
		if labels.Tag == "!override" || labels.Tag == "!reset" {
			sc.labels, sc.labelOrder = map[string]claim{}, nil
		}
		for _, l := range labelsOf(labels) {
			if _, seen := sc.labels[l.key]; !seen {
				sc.labelOrder = append(sc.labelOrder, l.key)
			}
			sc.labels[l.key] = claim{value: l.value, file: file, line: l.node.Line, where: base + ".labels." + l.key}
		}
	}
}

// routerRule matches the label key of a Traefik HTTP router's rule.
var routerRule = regexp.MustCompile(`^traefik\.http\.routers\.[^.]+\.rule$`)

// hostMatcher finds the Host(…) matchers of a Traefik rule, and hostName
// the names in one (Traefik v2 allowed several).
var (
	hostMatcher = regexp.MustCompile(`(?i)\bHost\(([^)]*)\)`)
	hostName    = regexp.MustCompile("[`\"']([^`\"']+)[`\"']")
)

// traefikHosts are the host names of a router rule's Host matchers, in
// lower case.
func traefikHosts(rule string) []string {
	var hosts []string
	for _, m := range hostMatcher.FindAllStringSubmatch(rule, -1) {
		for _, h := range hostName.FindAllStringSubmatch(m[1], -1) {
			hosts = append(hosts, strings.ToLower(h[1]))
		}
	}
	return hosts
}

// sameClaim reports whether two claims of one kind clash: equal values;
// for host ports also the same address, or either bound to all of them.
func sameClaim(a, b claim) bool {
	if a.kind != b.kind {
		return false
	}
	if a.kind != TiedHostPort {
		return a.value == b.value
	}
	if a.value != b.value {
		return false
	}
	all := func(ip string) bool { return ip == "" || ip == "0.0.0.0" || ip == "[::]" || ip == "::" }
	return a.hostIP == b.hostIP || all(a.hostIP) || all(b.hostIP)
}

// clashFix is the suggested fix of a clash in where (a path in the file).
func clashFix(kind, where string) string {
	switch kind {
	case TiedHostPort:
		return core.ToSprintf("give %s another host port, or remove the mapping", where)
	case TiedContainerName:
		return core.ToSprintf("remove %s (Compose then names the container after the instance) or choose another name", where)
	case ClashTraefikHost:
		return core.ToSprintf("give the router in %s a host name of its own, or remove the label", where)
	case TiedVolumeName:
		return core.ToSprintf("remove `name:` from %s (Compose then names it after the instance), or remove the other instance if this one replaces it", where)
	case TiedNetworkName:
		return core.ToSprintf("remove `name:` from %s, or declare it `external: true` if both instances are meant to share it", where)
	}
	return ""
}

// InstanceClashes compares what the compose files of givenName claim on the
// host with what every other instance of the work folder claims (reading
// their files, not Docker) and lists the clashes.
func InstanceClashes(givenName string) ([]Clash, error) {
	instances, err := core.GetInstances()
	if err != nil {
		return nil, err
	}
	self, ok := instances[givenName]
	if !ok {
		return nil, core.ToError("instance %s not found", givenName)
	}
	mine, err := instanceClaims(core.WorkDir.Join(core.InstancesWord, self.Name).String())
	if err != nil {
		return nil, err
	}
	others := make([]string, 0, len(instances))
	for other := range instances {
		if other != givenName && instances[other].Name != self.Name {
			others = append(others, other)
		}
	}
	sort.Strings(others)
	var clashes []Clash
	for _, other := range others {
		theirs, err := instanceClaims(core.WorkDir.Join(core.InstancesWord, instances[other].Name).String())
		if err != nil {
			core.LogDebugErr(err, "Skipping the compose files of %s in the clash check", other)
			continue
		}
		for _, m := range mine {
			for _, o := range theirs {
				if sameClaim(m, o) {
					value := m.value
					if m.kind == TiedHostPort && m.hostIP != "" {
						value = m.hostIP + ":" + m.value
					}
					clashes = append(clashes, Clash{Kind: m.kind, Value: value, File: m.file, Line: m.line, Other: other, OtherFile: o.file, OtherLine: o.line, Fix: clashFix(m.kind, m.where)})
					break
				}
			}
		}
	}
	return clashes, nil
}

// ErrSharedVolume marks a refusal to start an instance that shares a named
// volume with another instance.
var ErrSharedVolume = errors.New("a named volume is shared with another instance")

// CheckClashes is the clash check before an instance starts (or is
// created): one warning per clash with its file, line and a fix, and the
// refusal when a named volume is shared (ErrSharedVolume); every other
// clash still lets it start. A check that can't read the files only logs.
func CheckClashes(givenName string) error {
	clashes, err := InstanceClashes(givenName)
	if err != nil {
		core.LogDebugErr(err, "Could not check %s for clashes with other instances", givenName)
		return nil
	}
	var refusals []string
	for _, c := range clashes {
		// a restore's new instance takes the port, address and labels of
		// the one it replaces, which is retired and stays off: by design,
		// not a clash (a shared volume still is)
		if r := core.InstanceRetired(c.Other); r != nil && r.ReplacedBy == givenName && !c.Refuses() {
			core.LogInstance(givenName, zerolog.DebugLevel).Str("decision", "clash").Str("choice", "replaced").Str("kind", c.Kind).
				Str("value", c.Value).Str("other_instance", c.Other).
				Msgf("%s has the same %s %s as %s, which it replaced: not a clash.", givenName, c.Kind, c.Value, c.Other)
			continue
		}
		core.LogInstance(givenName, zerolog.WarnLevel).Str("decision", "clash").Str("kind", c.Kind).Str("value", c.Value).
			Str("file", c.File).Int("line", c.Line).Str("other_instance", c.Other).Str("other_file", c.OtherFile).Int("other_line", c.OtherLine).
			Str("fix", c.Fix).Bool("refused", c.Refuses()).
			Msgf("%s %s line %d: the same %s %s as %s (its %s line %d). Fix: %s.", givenName, c.File, c.Line, c.Kind, c.Value, c.Other, c.OtherFile, c.OtherLine, c.Fix)
		if c.Refuses() {
			refusals = append(refusals, core.ToSprintf("volume %s (%s line %d) is also %s's", c.Value, c.File, c.Line, c.Other))
		}
	}
	if len(refusals) > 0 {
		return core.ToError("%w: %s; two databases would write the same data, so %s is not started", ErrSharedVolume, strings.Join(refusals, "; "), givenName)
	}
	return nil
}
