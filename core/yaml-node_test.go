package core

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"go.yaml.in/yaml/v3"
)

// A mapping built by hand with a key and no value is not a panic.
func TestMapHelpersTolerateOddContent(t *testing.T) {
	m := &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{{Kind: yaml.ScalarNode, Value: "a"}}}
	if FindMapValue(m, "a") != nil {
		t.Error("a key without a value has no value")
	}
	DeleteMapKey(m, "a")
	SetMapValue(m, "b", &yaml.Node{Kind: yaml.ScalarNode, Value: "1"})
}

// A file holding secrets is its owner's from the first byte: it is not
// written with another mode and restricted afterwards.
func TestWritePrivateYamlNode(t *testing.T) {
	doc := NewEmptyYamlDoc()
	SetMapValue(doc.Content[0], "key", ToYamlNode("value"))
	dir := t.TempDir()
	for name, before := range map[string]os.FileMode{"new.yml": 0, "readable.yml": 0o644} {
		path := filepath.Join(dir, name)
		if before != 0 {
			if err := os.WriteFile(path, []byte("old: 1\n"), before); err != nil {
				t.Fatal(err)
			}
		}
		if err := WritePrivateYamlNode(path, doc); err != nil {
			t.Fatal(err)
		}
		content, err := os.ReadFile(path)
		if err != nil || string(content) != "key: value\n" {
			t.Errorf("%s = %q, %v", name, content, err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != PrivateFileMode {
			t.Errorf("%s has mode %v", name, info.Mode().Perm())
		}
		if _, err := os.Lstat(path + PartialSuffix); !os.IsNotExist(err) {
			t.Errorf("%s: the partial file stayed", name)
		}
	}
}
