package proxy

import (
	"errors"
	"net/http"
	"net/http/httptest"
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

// Metadata read from a file or an address is read up to the size of one
// IdP's metadata: a larger answer (a federation's file, or a server that
// doesn't stop) is refused instead of read without end.
func TestOpenIdpMetadataIsLimited(t *testing.T) {
	big := `<EntitiesDescriptor xmlns="urn:oasis:names:tc:SAML:2.0:metadata">` + strings.Repeat("<!-- padding -->", core.IdpMetadataMaxBytes/16+16) + `</EntitiesDescriptor>`
	path := filepath.Join(t.TempDir(), "federation.xml")
	if err := os.WriteFile(path, []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(big)) }))
	defer srv.Close()
	for _, source := range []string{path, srv.URL} {
		r, err := openIdpMetadata(source)
		if err != nil {
			t.Fatal(err)
		}
		_, _, _, err = readIdpEntities(r)
		r.Close()
		if !errors.Is(err, ErrIdpTooLarge) {
			t.Errorf("%s: %v, want the size refusal", source, err)
		}
	}
}
