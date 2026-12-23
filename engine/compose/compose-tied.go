package compose

import (
	"bytes"
	"regexp"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"go.yaml.in/yaml/v3"
)

// Entries of a compose file that tie it to one instance: copied into another
// instance's file, they would make both claim the same thing on the host.
const (
	TiedTraefikRouter  = "Traefik router"
	TiedTraefikService = "Traefik service"
	TiedTraefikTCP     = "Traefik TCP router or service"
	TiedHostPort       = "host port"
	TiedContainerName  = "container_name"
	TiedVolumeName     = "volume name"
	TiedNetworkName    = "network name"
)

// traefikTiedPrefixes are the label keys of Traefik's routing (a router or
// service of that name exists once per Traefik), with what they are.
var traefikTiedPrefixes = []struct{ prefix, what string }{
	{"traefik.http.routers.", TiedTraefikRouter},
	{"traefik.http.services.", TiedTraefikService},
	{"traefik.tcp.", TiedTraefikTCP},
}

// tiedEntry is one tied entry of a compose document: what it is, where (a
// dotted path), the node its comment goes on, and its value.
type tiedEntry struct {
	what, path, value string
	node              *yaml.Node
}

// TiedEntry is one entry LabelTiedEntries labelled: what it is, its path in
// the file (services.eln.ports), and its line in the labelled file.
type TiedEntry struct {
	What string
	Path string
	Line int
}

// tiedComment matches a label an earlier copy wrote, so a copy of a copy
// carries only the newest one.
var tiedComment = regexp.MustCompile(`\s*#\s*tied to "[^"]*": same [^#]*`)

// tiedEntries lists the tied entries of a compose document (its top node),
// in the order they appear in it: Traefik router and service labels, host
// ports, container_name, and an explicit name of a volume, or of a network
// that is not external.
func tiedEntries(root *yaml.Node) []tiedEntry {
	var found []tiedEntry
	if root == nil || root.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(root.Content); i += 2 {
		key, value := root.Content[i].Value, root.Content[i+1]
		if value.Kind != yaml.MappingNode {
			continue
		}
		for j := 0; j+1 < len(value.Content); j += 2 {
			name, item := value.Content[j].Value, value.Content[j+1]
			switch key {
			case "services":
				found = append(found, serviceTiedEntries(name, item)...)
			case "volumes", "networks":
				n := core.FindMapValue(item, "name")
				if n == nil || n.Kind != yaml.ScalarNode || n.Value == "" {
					continue
				}
				what := TiedVolumeName
				if key == "networks" {
					if external := core.FindMapValue(item, "external"); external != nil && external.Value == "true" {
						continue
					}
					what = TiedNetworkName
				}
				found = append(found, tiedEntry{what: what, path: key + "." + name + ".name", value: n.Value, node: n})
			}
		}
	}
	return found
}

// serviceTiedEntries are the tied entries of one service, in file order.
func serviceTiedEntries(service string, node *yaml.Node) []tiedEntry {
	var found []tiedEntry
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	base := "services." + service
	for i := 0; i+1 < len(node.Content); i += 2 {
		key, value := node.Content[i].Value, node.Content[i+1]
		switch key {
		case "container_name":
			if value.Kind == yaml.ScalarNode && value.Value != "" {
				found = append(found, tiedEntry{what: TiedContainerName, path: base + ".container_name", value: value.Value, node: value})
			}
		case "ports":
			if value.Kind != yaml.SequenceNode {
				continue
			}
			for _, port := range value.Content {
				if published, target := hostPortOf(port); published != "" {
					found = append(found, tiedEntry{what: TiedHostPort, path: base + ".ports", value: published, node: target})
				}
			}
		case "labels":
			for _, label := range labelsOf(value) {
				for _, p := range traefikTiedPrefixes {
					if strings.HasPrefix(label.key, p.prefix) {
						found = append(found, tiedEntry{what: p.what, path: base + ".labels." + label.key, value: label.value, node: label.node})
						break
					}
				}
			}
		}
	}
	return found
}

// label is one label of a service: its key and value, and the node that
// holds it (the list item, or the value of the mapping).
type label struct {
	key, value string
	node       *yaml.Node
}

// labelsOf reads a service's labels in list ("key=value") or map form.
func labelsOf(node *yaml.Node) []label {
	var labels []label
	switch node.Kind {
	case yaml.SequenceNode:
		for _, item := range node.Content {
			if item.Kind == yaml.ScalarNode {
				k, v, _ := strings.Cut(item.Value, "=")
				labels = append(labels, label{strings.TrimSpace(k), v, item})
			}
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(node.Content); i += 2 {
			labels = append(labels, label{node.Content[i].Value, node.Content[i+1].Value, node.Content[i+1]})
		}
	}
	return labels
}

// hostPortOf is the host side of a ports entry that publishes a fixed host
// port ("[address:]port/protocol", e.g. "127.0.0.1:8080/tcp") and the node
// that names it; "" when the entry leaves the host port to Docker.
func hostPortOf(port *yaml.Node) (published string, node *yaml.Node) {
	switch port.Kind {
	case yaml.ScalarNode:
		prefix, hostPort, suffix, err := core.SplitPortMapping(port.Value)
		if err != nil {
			return "", nil
		}
		return prefix + hostPort + protocolOf(suffix), port
	case yaml.MappingNode:
		p := core.FindMapValue(port, "published")
		if p == nil || p.Value == "" {
			return "", nil
		}
		hostIP := ""
		if ip := core.FindMapValue(port, "host_ip"); ip != nil && ip.Value != "" {
			hostIP = ip.Value + ":"
		}
		protocol := "/tcp"
		if proto := core.FindMapValue(port, "protocol"); proto != nil && proto.Value != "" {
			protocol = "/" + strings.ToLower(proto.Value)
		}
		return hostIP + p.Value + protocol, p
	}
	return "", nil
}

// protocolOf is the protocol of a short port mapping's container side
// (":4000/udp"), "/tcp" when none is named.
func protocolOf(suffix string) string {
	if _, protocol, found := strings.Cut(suffix, "/"); found && protocol != "" {
		return "/" + strings.ToLower(protocol)
	}
	return "/tcp"
}

// LabelTiedEntries labels, for a new instance, the entries of a copied
// admin file (compose.override.yml) that are tied to the instance it came
// from (oldGivenName): each gets the comment `# tied to "<old>": same <what>`
// at the end of its line, replacing a label of an earlier copy. Nothing else
// changes: tags such as !override and !reset and the admin's comments stay.
// chemOrc writes these comments only into a file it is creating. A file with
// no tied entry is returned exactly as it is.
func LabelTiedEntries(content []byte, oldGivenName string) ([]byte, []TiedEntry, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(content, &doc); err != nil {
		return nil, nil, core.ToError("cannot read the admin's compose file: %w", err)
	}
	if len(doc.Content) == 0 {
		return content, nil, nil
	}
	found := tiedEntries(doc.Content[0])
	if len(found) == 0 {
		return content, nil, nil
	}
	for _, t := range found {
		comment := tiedComment.ReplaceAllString(t.node.LineComment, "")
		t.node.LineComment = strings.TrimSpace(comment + " " + core.ToSprintf("# tied to %q: same %s", oldGivenName, t.what))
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
	out := buf.Bytes()

	// the lines of the labels, in the order they were set (file order)
	marker := core.ToSprintf("# tied to %q: same ", oldGivenName)
	var lines []int
	for i, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, marker) {
			lines = append(lines, i+1)
		}
	}
	entries := make([]TiedEntry, len(found))
	for i, t := range found {
		entries[i] = TiedEntry{What: t.what, Path: t.path}
		if len(lines) == len(found) {
			entries[i].Line = lines[i]
		}
	}
	return out, entries, nil
}
