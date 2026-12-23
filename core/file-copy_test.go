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

// A copy that cannot be read leaves no file at the destination, and one that
// works replaces it whole.
func TestCopyFileLeavesNoPartialFile(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "dest")
	if err := CopyFile(filepath.Join(dir, "missing"), dest); err == nil {
		t.Fatal("copying a missing file should fail")
	}
	if _, err := os.Stat(dest); err == nil {
		t.Fatal("a failed copy left a destination file")
	}
	src := filepath.Join(dir, "src")
	if err := os.WriteFile(src, []byte("data"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := CopyFile(src, dest); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dest); string(b) != "data" {
		t.Fatalf("copied %q", b)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".copy-*")); len(left) != 0 {
		t.Fatalf("temporary files left: %v", left)
	}
}
