package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExistingFile(t *testing.T) {
	tempDir := t.TempDir()
	tempFile := filepath.Join(tempDir, "test.txt")

	if ExistingFile(tempFile) {
		t.Errorf("Expected false for non-existent file")
	}

	if err := os.WriteFile(tempFile, []byte("hello"), 0644); err != nil {
		t.Fatalf("Failed to write temp file: %v", err)
	}

	if !ExistingFile(tempFile) {
		t.Errorf("Expected true for existing file")
	}
}

func TestCopyFile(t *testing.T) {
	tempDir := t.TempDir()
	src := filepath.Join(tempDir, "src.txt")
	dst := filepath.Join(tempDir, "dst.txt")

	content := []byte("copy content")
	if err := os.WriteFile(src, content, 0644); err != nil {
		t.Fatalf("Failed to write src file: %v", err)
	}

	if err := CopyFile(src, dst); err != nil {
		t.Fatalf("CopyFile failed: %v", err)
	}

	dstContent, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("Failed to read dst file: %v", err)
	}

	if string(dstContent) != string(content) {
		t.Errorf("Expected %s, got %s", content, dstContent)
	}
}

func TestReadYAML(t *testing.T) {
	tempDir := t.TempDir()
	yamlPath := filepath.Join(tempDir, "config.yml")
	yamlContent := []byte("version: \"2.2\"\ncli_state:\n  selected: testinst\n")

	if err := os.WriteFile(yamlPath, yamlContent, 0644); err != nil {
		t.Fatalf("Failed to write config file: %v", err)
	}

	yamlFile, err := ReadYAML(yamlPath)
	if err != nil {
		t.Fatalf("ReadYAML failed: %v", err)
	}

	if ver := yamlFile.GetString("version"); ver != "2.2" {
		t.Errorf("Expected version 2.2, got %s", ver)
	}

	if sel := yamlFile.GetString("cli_state.selected"); sel != "testinst" {
		t.Errorf("Expected selected testinst, got %s", sel)
	}
}
