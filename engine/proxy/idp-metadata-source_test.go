package proxy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// IdP metadata holds the key that signs logins: it is taken over https or
// from a file, and over plain http only from this machine itself.
func TestShibbolethMetadataSourceRefusesPlainHTTP(t *testing.T) {
	file := filepath.Join(t.TempDir(), "idp.xml")
	if err := os.WriteFile(file, []byte("<x/>"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, ok := range []string{"https://idp.example.org/metadata", "http://localhost:8080/m", "http://127.0.0.1/m", "http://[::1]:9/m", file} {
		if _, err := shibbolethMetadataSource(ok); err != nil {
			t.Errorf("%s refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"http://idp.example.org/metadata", "http://localhost.evil.org/m", "http://10.0.0.5/m"} {
		_, err := shibbolethMetadataSource(bad)
		if err == nil || !strings.Contains(err.Error(), "https") {
			t.Errorf("%s: %v", bad, err)
		}
	}
}
