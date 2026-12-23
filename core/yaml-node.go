package core

import (
	"bytes"
	"os"

	"go.yaml.in/yaml/v3"
)

// ReadYamlNode parses a YAML file into a yaml.Node AST tree
func ReadYamlNode(filepath string) (*yaml.Node, error) {
	f, err := os.Open(filepath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var doc yaml.Node
	dec := yaml.NewDecoder(f)
	err = dec.Decode(&doc)
	if err != nil {
		return nil, err
	}
	return &doc, nil
}

// WriteYamlNode serializes a yaml.Node AST tree back to a file, which is
// replaced whole and keeps its mode.
func WriteYamlNode(path string, doc *yaml.Node) error {
	content, err := encodeYamlNode(doc)
	if err != nil {
		return err
	}
	mode := os.FileMode(0644)
	if old, err := os.Stat(path); err == nil {
		mode = old.Mode().Perm()
	}
	return WriteFileAtomic(path, content, mode)
}

// WritePrivateYamlNode is WriteYamlNode for a file that holds secrets: it
// is its owner's only (PrivateFileMode) from its first byte.
func WritePrivateYamlNode(path string, doc *yaml.Node) error {
	content, err := encodeYamlNode(doc)
	if err != nil {
		return err
	}
	return WriteFileAtomic(path, content, PrivateFileMode)
}

// encodeYamlNode is the text of a document as chemOrc writes it.
func encodeYamlNode(doc *yaml.Node) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// NewEmptyYamlDoc creates an empty mapping document
func NewEmptyYamlDoc() *yaml.Node {
	mapNode := &yaml.Node{
		Kind: yaml.MappingNode,
		Tag:  "!!map",
	}
	docNode := &yaml.Node{
		Kind:    yaml.DocumentNode,
		Content: []*yaml.Node{mapNode},
	}
	return docNode
}

// FindMapValue searches a MappingNode for a specific key
func FindMapValue(node *yaml.Node, key string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 { // a pair at a time: an odd tail is no pair
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}

// SetMapValue assigns or appends a key-value node pair inside a MappingNode
func SetMapValue(node *yaml.Node, key string, valNode *yaml.Node) {
	if node == nil || node.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(node.Content); i += 2 { // a pair at a time: an odd tail is no pair
		if node.Content[i].Value == key {
			node.Content[i+1] = valNode
			return
		}
	}
	keyNode := &yaml.Node{
		Kind:  yaml.ScalarNode,
		Tag:   "!!str",
		Value: key,
	}
	node.Content = append(node.Content, keyNode, valNode)
}

// SetPathValue sets a value node at a nested path path inside a mapping node
func SetPathValue(node *yaml.Node, path []string, valNode *yaml.Node) {
	curr := node
	for i, key := range path {
		if i == len(path)-1 {
			SetMapValue(curr, key, valNode)
			return
		}
		next := FindMapValue(curr, key)
		if next == nil || next.Kind != yaml.MappingNode {
			next = &yaml.Node{
				Kind: yaml.MappingNode,
				Tag:  "!!map",
			}
			SetMapValue(curr, key, next)
		}
		curr = next
	}
}

// ToYamlNode helper converts basic Go values to their yaml.Node representation
func ToYamlNode(val any) *yaml.Node {
	var node yaml.Node
	err := node.Encode(val)
	if err != nil {
		return nil
	}
	if node.Kind == yaml.DocumentNode && len(node.Content) > 0 {
		return node.Content[0]
	}
	return &node
}

// DeleteMapKey deletes a key-value node pair inside a MappingNode
func DeleteMapKey(node *yaml.Node, key string) {
	if node == nil || node.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(node.Content); i += 2 { // a pair at a time: an odd tail is no pair
		if node.Content[i].Value == key {
			node.Content = append(node.Content[:i], node.Content[i+2:]...)
			return
		}
	}
}

// EvaluateYamlExpression re-serializes a YAML document at a pinned 2-space
// indent, without otherwise altering its content — used to normalize output
// from writers that don't expose an indent option, such as Viper (which
// indents by 4).
func EvaluateYamlExpression(inputYaml string) (string, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(inputYaml), &doc); err != nil {
		return "", err
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return "", err
	}
	if err := enc.Close(); err != nil {
		return "", err
	}
	return buf.String(), nil
}
