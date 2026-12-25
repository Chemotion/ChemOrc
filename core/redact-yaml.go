package core

import (
	"encoding/base64"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

// yamlRedaction redacts a parsed YAML document in two passes: the first
// marks every node that holds a secret, following aliases to where their
// content is defined, the second replaces what was marked.
type yamlRedaction struct {
	// secret are the nodes reached below a secret name
	secret map[*yaml.Node]bool
	// seen keeps an anchor that contains itself from being followed forever
	seen map[yamlVisit]bool
}

type yamlVisit struct {
	node   *yaml.Node
	secret bool
}

func redactYAMLDocument(doc *yaml.Node) {
	r := yamlRedaction{secret: map[*yaml.Node]bool{}, seen: map[yamlVisit]bool{}}
	r.mark(doc, false)
	r.replace(doc)
}

// mark notes which nodes below node are secret; secret says node is one.
func (r yamlRedaction) mark(node *yaml.Node, secret bool) {
	if node == nil || r.seen[yamlVisit{node, secret}] {
		return
	}
	r.seen[yamlVisit{node, secret}] = true
	if secret {
		r.secret[node] = true
	}
	switch node.Kind {
	case yaml.AliasNode:
		r.mark(node.Alias, secret)
	case yaml.MappingNode:
		for i := 0; i+1 < len(node.Content); i += 2 {
			key := node.Content[i]
			// a plain key is a name; one that is a collection may hold
			// values of its own
			r.mark(key, secret && key.Kind != yaml.ScalarNode)
			r.mark(node.Content[i+1], secret || namesSecret(key, map[*yaml.Node]bool{}))
		}
	default:
		for _, child := range node.Content {
			r.mark(child, secret)
		}
	}
}

// namesSecret reports whether a key, or anything inside one that is a
// collection, is the name of a secret.
func namesSecret(key *yaml.Node, seen map[*yaml.Node]bool) bool {
	if key == nil || seen[key] {
		return false
	}
	seen[key] = true
	switch key.Kind {
	case yaml.ScalarNode:
		return IsSecretName(scalarText(key))
	case yaml.AliasNode:
		return namesSecret(key.Alias, seen)
	}
	for _, child := range key.Content {
		if namesSecret(child, seen) {
			return true
		}
	}
	return false
}

// scalarText is what a scalar says: a !!binary one decoded.
func scalarText(node *yaml.Node) string {
	if node.ShortTag() != "!!binary" {
		return node.Value
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(node.Value), ""))
	if err != nil {
		return node.Value
	}
	return string(decoded)
}

// replace redacts the marked scalars, RedactText's finds in the others, and
// every comment. It doesn't follow aliases: what they point to is in the
// document itself.
func (r yamlRedaction) replace(node *yaml.Node) {
	node.HeadComment = redactComment(node.HeadComment)
	node.LineComment = redactComment(node.LineComment)
	node.FootComment = redactComment(node.FootComment)
	if node.Kind == yaml.ScalarNode {
		text := scalarText(node)
		switch {
		case r.secret[node]:
			if node.Value != "" {
				node.Value, node.Style, node.Tag = Redacted, 0, "!!str"
			}
		case secretSetting.MatchString(text) && IsSecretName(secretSetting.FindStringSubmatch(text)[2]):
			// "NAME=value", as a recorded setting is kept: the value may have
			// spaces, so all of it goes
			node.Value, node.Style, node.Tag = secretSetting.FindStringSubmatch(text)[1]+Redacted, 0, "!!str"
		case RedactText(text) != text:
			// a binary value that holds a secret goes whole
			redacted := Redacted
			if node.ShortTag() != "!!binary" {
				redacted = RedactText(text)
			}
			node.Value, node.Style, node.Tag = redacted, 0, "!!str"
		}
		return
	}
	for _, child := range node.Content {
		r.replace(child)
	}
}

// secretSetting is a scalar that sets a name: an optional section, the name,
// "=" and a value.
var secretSetting = regexp.MustCompile(`^((?:[a-z]+:)?([A-Za-z0-9_.-]+)=)[^\n]`)

// commentSetting is a commented-out line that sets a name: the comment marks
// and indentation, a list dash, the name (quoted or not) and the value.
var commentSetting = regexp.MustCompile(`^([ \t]*#+([ \t]*(?:-[ \t]+)?))(["']?([A-Za-z0-9_.-]+)["']?[ \t]*[:=])([ \t]*)(.*)$`)

// commentText splits a comment line into its indentation after the mark and
// its text.
var commentText = regexp.MustCompile(`^[ \t]*#+([ \t]*)(.*)$`)

// redactComment redacts a comment line by line: what RedactText finds, the
// value of a line that sets a secret name (the whole rest of the line), and
// the lines indented below such a line that has no value of its own (a
// commented-out section or block).
func redactComment(comment string) string {
	if comment == "" {
		return ""
	}
	lines := strings.Split(comment, "\n")
	below := -1 // the indentation of the secret name whose section this is
	for i, line := range lines {
		if parts := commentText.FindStringSubmatch(line); below >= 0 && parts != nil && parts[2] != "" {
			if len(parts[1]) > below {
				lines[i] = line[:len(line)-len(parts[2])] + Redacted
				continue
			}
			below = -1
		}
		m := commentSetting.FindStringSubmatch(line)
		if m == nil || !IsSecretName(m[4]) {
			lines[i] = RedactText(line)
			continue
		}
		switch value := strings.TrimSpace(m[6]); {
		case value == "" || strings.HasPrefix(value, "|") || strings.HasPrefix(value, ">"):
			below = len(m[2])
		case value != Redacted:
			lines[i] = m[1] + m[3] + m[5] + Redacted
		}
	}
	return strings.Join(lines, "\n")
}
