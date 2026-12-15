package proxy

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

func TestReadIdpMetadataFile(t *testing.T) {
	dir := t.TempDir()
	small := filepath.Join(dir, "small.xml")
	if err := os.WriteFile(small, []byte("<x/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadIdpMetadataFile(small); err != nil || string(got) != "<x/>" {
		t.Errorf("small file: %q, %v", got, err)
	}
	big := filepath.Join(dir, "big.xml")
	if err := os.WriteFile(big, []byte(strings.Repeat("x", core.IdpMetadataMaxBytes+1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadIdpMetadataFile(big); !errors.Is(err, ErrIdpTooLarge) || !errors.Is(err, ErrIdpMetadata) {
		t.Errorf("large file: %v", err)
	}
	if _, err := ReadIdpMetadataFile(filepath.Join(dir, "none.xml")); !errors.Is(err, ErrIdpMetadata) {
		t.Errorf("missing file: %v", err)
	}
}
