package core

import (
	"bytes"
	"strconv"
	"strings"

	"github.com/chigopher/pathlib"
	"gopkg.in/yaml.v3"
)

// SplitPortMapping splits a short-syntax compose port mapping such as
// "4000:4000", "127.0.0.1:4100:4000" or "4100:4000/tcp" into the bind
// address prefix ("127.0.0.1:" or ""), the host port, and the rest (":4000",
// ":4000/tcp"). A mapping without a fixed, numeric host port is an error.
// Logic ported from 0.2.31's splitPortMapping.
func SplitPortMapping(mapping string) (prefix, hostPort, suffix string, err error) {
	mapping = strings.TrimSpace(mapping)
	base, protocol, hasProtocol := strings.Cut(mapping, "/")
	lastColon := strings.LastIndex(base, ":")
	if lastColon == -1 {
		return "", "", "", ToError("port mapping %q does not publish a fixed host port (expected e.g. `4100:4000`)", mapping)
	}
	hostSide, containerPort := base[:lastColon], base[lastColon+1:]
	if ip := strings.LastIndex(hostSide, ":"); ip != -1 {
		prefix, hostPort = hostSide[:ip+1], hostSide[ip+1:]
	} else {
		hostPort = hostSide
	}
	if hostPort == "" {
		return "", "", "", ToError("port mapping %q does not publish a fixed host port (expected e.g. `127.0.0.1:4100:4000`)", mapping)
	}
	if _, errConv := strconv.ParseUint(hostPort, 10, 16); errConv != nil {
		return "", "", "", ToError("port mapping %q has an invalid host port %q", mapping, hostPort)
	}
	suffix = ":" + containerPort
	if hasProtocol {
		suffix += "/" + protocol
	}
	return prefix, hostPort, suffix, nil
}

// PublishedExposure reads how the eln service of a compose file is published:
// the bind address prefix and host port of services.eln.ports[0]. set is false
// when the file has no ports entry or an empty list; an entry that isn't a short-syntax
// mapping with a fixed host port (e.g. long syntax `- target: 4000`) is an
// error, not "not set".
func PublishedExposure(filename string) (bindPrefix, hostPort string, set bool, err error) {
	doc, err := readYAMLNode(filename)
	if err != nil {
		return "", "", false, err
	}
	ports := FindMapValue(FindMapValue(FindMapValue(doc.Content[0], "services"), PrimaryService), "ports")
	if ports == nil || (ports.Kind == yaml.SequenceNode && len(ports.Content) == 0) {
		return "", "", false, nil // nothing published, nothing to carry over
	}
	if ports.Kind != yaml.SequenceNode || ports.Content[0].Kind != yaml.ScalarNode {
		return "", "", true, ToError("services.%s.ports[0] in %s is not in the short form `[address:]host-port:container-port`", PrimaryService, filename)
	}
	bindPrefix, hostPort, _, err = SplitPortMapping(ports.Content[0].Value)
	return bindPrefix, hostPort, true, err
}

// ChangeExposedPort sets the host port of the eln service's first port
// mapping (services.eln.ports[0]) in a compose file, keeping the file's own
// bind address, container port and protocol, and every other tag, comment
// and ordering in the document (custom compose tags like !override included).
func ChangeExposedPort(filename string, newPort string) error {
	return rewriteFirstPortMapping(filename, func(prefix string) (string, string) { return prefix, newPort })
}

// CarryOverExposure sets both the bind address prefix and the host port of the
// eln service's first port mapping, so that an upgraded instance stays
// published exactly as before (e.g. only on 127.0.0.1).
func CarryOverExposure(filename, bindPrefix, hostPort string) error {
	return rewriteFirstPortMapping(filename, func(string) (string, string) { return bindPrefix, hostPort })
}

func readYAMLNode(filename string) (*yaml.Node, error) {
	if !ExistingFile(filename) {
		return nil, ToError("file %s not found", filename)
	}
	content, err := pathlib.NewPath(filename).ReadFile()
	if err != nil {
		return nil, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(content, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) == 0 {
		return nil, ToError("%s is not a valid YAML document", filename)
	}
	return &doc, nil
}

// rewriteFirstPortMapping rewrites the host side of services.eln.ports[0]:
// hostSide gets the mapping's current bind address prefix and returns the
// prefix and host port to write; the container port and protocol are kept.
func rewriteFirstPortMapping(filename string, hostSide func(prefix string) (newPrefix, newPort string)) error {
	doc, err := readYAMLNode(filename)
	if err != nil {
		return err
	}
	ports := FindMapValue(FindMapValue(FindMapValue(doc.Content[0], "services"), PrimaryService), "ports")
	if ports == nil || ports.Kind != yaml.SequenceNode || len(ports.Content) == 0 || ports.Content[0].Kind != yaml.ScalarNode {
		return ToError("services.%s.ports[0] not found in %s", PrimaryService, filename)
	}
	portScalar := ports.Content[0]
	prefix, _, suffix, err := SplitPortMapping(portScalar.Value)
	if err != nil {
		return err
	}
	newPrefix, newPort := hostSide(prefix)
	portScalar.Value = newPrefix + newPort + suffix
	// A mapping like 4000:4000 parses as a plain scalar; force a string so
	// the encoder doesn't drop the quotes from e.g. "127.0.0.1:4100:4000".
	portScalar.Tag = "!!str"

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}
	return pathlib.NewPath(filename).WriteFile(buf.Bytes())
}
