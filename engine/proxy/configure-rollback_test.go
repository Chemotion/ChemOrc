package proxy

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/config"
)

// When a step after the files are written fails (here the image build of the
// Shibboleth proxy), the proxy's folder is as it was before.
func TestConfigureProxyAtRestoresFilesOnFailure(t *testing.T) {
	stubNetworkDocker(t, nil)
	t.Chdir(t.TempDir())
	origWorkDir, origConf := core.WorkDir, core.Conf
	core.WorkDir = "."
	core.Conf = core.NewSafeViper()
	defer func() { core.WorkDir, core.Conf = origWorkDir, origConf }()
	origFS := config.DefaultConfigsFS
	config.DefaultConfigsFS = fstest.MapFS{
		"payload/proxy/apache-shib/Dockerfile":       &fstest.MapFile{Data: []byte("FROM ${BASE_IMAGE}\n")},
		"payload/proxy/apache-shib/supervisord.conf": &fstest.MapFile{Data: []byte("[program:shibd]\n")},
	}
	defer func() { config.DefaultConfigsFS = origFS }()
	stubIdpMetadata(t, testIdpMetadata("https://idp.example.org/idp/shibboleth"))

	if err := ConfigureProxy(ProxySettings{Type: "apache", HTTPPort: 80, HTTPSPort: 443, SSL: "none"}, nil); err != nil {
		t.Fatal(err)
	}
	read := func() map[string]string {
		out := map[string]string{}
		_ = filepath.WalkDir("proxy", func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				b, _ := os.ReadFile(p)
				out[p] = string(b)
			}
			return nil
		})
		return out
	}
	before := read()

	origCall := core.CallVirtualizerDir
	core.CallVirtualizerDir = func(string, []string) error { return errors.New("build failed") }
	defer func() { core.CallVirtualizerDir = origCall }()
	if err := ConfigureProxy(ProxySettings{Type: "apache", HTTPPort: 80, HTTPSPort: 443, SSL: "none", Shibboleth: true, IdpMetadata: "https://idp.example.org/metadata"}, nil); err == nil {
		t.Fatal("the failed build should fail the configuration")
	}
	after := read()
	for p, content := range before {
		if got, ok := after[p]; !ok || got != content {
			t.Errorf("%s was not restored", p)
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok {
			t.Errorf("%s was left behind", p)
		}
	}
}
