package proxy

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

func TestConfigureProxyTraefik(t *testing.T) {
	tempDir := t.TempDir()
	t.Chdir(tempDir)

	// Mock global state
	origWorkDir := core.WorkDir
	origConf := core.Conf
	core.WorkDir = "."
	core.Conf = core.NewSafeViper()
	defer func() {
		core.WorkDir = origWorkDir
		core.Conf = origConf
	}()

	// The instance's network with the proxy is made through the fake
	// (TestProxyNetworkPerInstance checks it).
	fake := stubNetworkDocker(t, nil)

	// Configure mock instance
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "name"), "inst1-name")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "port"), 4000)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "accessAddress"), "http://chemotion1.example.org")

	// Create instance directory
	instDir := core.WorkPath(core.InstancesWord, "inst1-name")
	writeProxyTestCompose(t, instDir)

	// Configure Traefik
	err := ConfigureProxy(ProxySettings{Type: "traefik", HTTPPort: 80, HTTPSPort: 443, SSL: "self-signed"}, nil)
	if err != nil {
		t.Fatalf("ConfigureProxy failed: %v", err)
	}

	proxyDir := "proxy"
	composeFile := filepath.Join(proxyDir, core.ComposeFilename)
	if _, err := os.Stat(composeFile); os.IsNotExist(err) {
		t.Errorf("compose.yml does not exist")
	}

	// inst1's network with the proxy, and the one containers of your own use
	if creates := fake.ran("network create"); len(creates) != 2 || !strings.HasSuffix(creates[0], " "+proxyNetworkName("inst1-name")) || !strings.HasSuffix(creates[1], " "+SharedNetworkName()) {
		t.Errorf("expected inst1's network with the proxy and the shared one to be created, got: %q", creates)
	}

	composeBytesTraefik, _ := os.ReadFile(composeFile)
	if !strings.Contains(string(composeBytesTraefik), "net.chemotion.orc.component=proxy") {
		t.Errorf("expected the traefik container to carry the net.chemotion.orc.component=proxy label, got: %s", string(composeBytesTraefik))
	}
	if !strings.Contains(string(composeBytesTraefik), "net.chemotion.orc.managed=true") {
		t.Errorf("expected the traefik container to carry the net.chemotion.orc.managed=true marker label, got: %s", string(composeBytesTraefik))
	}

	// The routing is in the instance's compose.orc.yml
	orc := readProxyTestOrc(t, instDir)
	if !strings.Contains(orc, "traefik.http.routers.inst1.rule=Host(`chemotion1.example.org`)") {
		t.Errorf("Expected Host rule for chemotion1.example.org in compose.orc.yml, got: %s", orc)
	}
	if !strings.Contains(orc, "traefik.http.routers.inst1.entrypoints=websecure") {
		t.Errorf("Expected websecure entrypoint in compose.orc.yml")
	}
}

// TestConfigureProxyTraefikCustomSSL covers the "custom" SSL path for
// Traefik specifically: it writes proxy/traefik_dynamic/dynamic.yml
// (GenerateTraefikDynamicConf) naming the user's certificate.
func TestConfigureProxyTraefikCustomSSL(t *testing.T) {
	tempDir := t.TempDir()
	t.Chdir(tempDir)

	origWorkDir := core.WorkDir
	origConf := core.Conf
	core.WorkDir = "."
	core.Conf = core.NewSafeViper()
	defer func() {
		core.WorkDir = origWorkDir
		core.Conf = origConf
	}()

	origExecCommand := core.ExecCommand
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) { return nil, nil }
	defer func() { core.ExecCommand = origExecCommand }()

	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "name"), "inst1-name")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "port"), 4000)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "accessAddress"), "http://chemotion1.example.org")
	instDir := core.WorkPath(core.InstancesWord, "inst1-name")
	_ = core.MkdirAllDefault(instDir)

	if err := ConfigureProxy(ProxySettings{Type: "traefik", HTTPPort: 80, HTTPSPort: 443, SSL: "custom"}, nil); err != nil {
		t.Fatalf("ConfigureProxy with custom SSL failed: %v", err)
	}

	dynamicPath := filepath.Join("proxy", "traefik_dynamic", "dynamic.yml")
	dynamicBytes, err := os.ReadFile(dynamicPath)
	if err != nil {
		t.Fatalf("expected a generated dynamic.yml: %v", err)
	}
	dynamicStr := string(dynamicBytes)
	if !strings.Contains(dynamicStr, "certFile: /ssl/cert.pem") || !strings.Contains(dynamicStr, "keyFile: /ssl/key.pem") {
		t.Errorf("expected TLS cert/key paths in dynamic.yml, got: %s", dynamicStr)
	}

	composeBytes, _ := os.ReadFile(filepath.Join("proxy", core.ComposeFilename))
	composeStr := string(composeBytes)
	if !strings.Contains(composeStr, "--providers.file.directory=/etc/traefik") {
		t.Errorf("expected the file provider to be enabled for custom SSL, got: %s", composeStr)
	}
	if !strings.Contains(composeStr, "./traefik_dynamic:/etc/traefik:ro") {
		t.Errorf("expected traefik_dynamic to be mounted, got: %s", composeStr)
	}

	if _, err := os.Stat(filepath.Join("proxy", "ssl", "cert.pem")); os.IsNotExist(err) {
		t.Errorf("expected a self-signed fallback cert to be generated")
	}
}

// TestTraefikRoutesToElnContainerPort: Traefik reaches eln over the proxy
// network, so the routing must target the port eln listens on inside its
// container, not the instance's host port (otherwise every instance not on
// host port 4000 is unreachable).
func TestTraefikRoutesToElnContainerPort(t *testing.T) {
	labels := strings.Join(traefikLabels("inst1", "eln.example.org", "none", "net"), "\n")
	want := fmt.Sprintf("traefik.http.services.inst1.loadbalancer.server.port=%d", core.ElnContainerPort)
	if !strings.Contains(labels, want) {
		t.Errorf("the routing should target eln's container port (%s), got:\n%s", want, labels)
	}
}

// writeProxyTestCompose makes an instance folder with a compose.yml.
func writeProxyTestCompose(t *testing.T, instDir string) {
	t.Helper()
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(core.JoinPath(instDir, core.ComposeFilename), []byte("services:\n  eln:\n    image: complat/chemotion:eln-4.0.2\n")); err != nil {
		t.Fatal(err)
	}
}

// readProxyTestOrc is the instance folder's compose.orc.yml.
func readProxyTestOrc(t *testing.T, instDir string) string {
	t.Helper()
	content, err := os.ReadFile(core.JoinPath(instDir, core.OrcComposeFilename))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

// TestTraefikComposePublishing: the dashboard (no authentication) is only
// published on the loopback address, and the https port only when SSL is on.
func TestTraefikComposePublishing(t *testing.T) {
	plain := GenerateTraefikCompose(core.TraefikDashboardDefaultPort, 8181, 443, "none", "")
	if !strings.Contains(plain, fmt.Sprintf("\"127.0.0.1:%d:%d\"", core.TraefikDashboardDefaultPort, core.TraefikInnerPort)) {
		t.Errorf("dashboard should be published on 127.0.0.1 only, got:\n%s", plain)
	}
	if strings.Contains(plain, "\"8080:8080\"") {
		t.Errorf("dashboard must not be published on all interfaces, got:\n%s", plain)
	}
	if strings.Contains(plain, "443") || strings.Contains(plain, "websecure") {
		t.Errorf("no https port or entrypoint expected with SSL off, got:\n%s", plain)
	}
	// each routed eln names its own network (traefik.docker.network)
	if strings.Contains(plain, "--providers.docker.network") {
		t.Errorf("Traefik should not route every instance over one network, got:\n%s", plain)
	}

	tls := GenerateTraefikCompose(core.TraefikDashboardDefaultPort, 80, 8443, "self-signed", "")
	if !strings.Contains(tls, "\"8443:8443\"") || !strings.Contains(tls, "--entrypoints.websecure.address=:8443") {
		t.Errorf("https port and entrypoint expected with SSL on, got:\n%s", tls)
	}
}

// The ELN's router sends the same Content-Security-Policy as the nginx and
// Apache configurations do, through a headers middleware.
func TestTraefikSendsTheContentSecurityPolicy(t *testing.T) {
	for _, ssl := range core.ProxySSLTypes {
		labels := "\n" + strings.Join(traefikLabels("inst1", "eln.example.org", ssl, "net"), "\n") + "\n"
		for _, want := range []string{
			"traefik.http.routers.inst1.middlewares=inst1-csp",
			"traefik.http.middlewares.inst1-csp.headers.customresponseheaders.Content-Security-Policy=" + core.ProxyContentSecurityPolicy,
		} {
			if !strings.Contains(labels, "\n"+want+"\n") {
				t.Errorf("Traefik %s lacks %s:%s", ssl, want, labels)
			}
		}
	}
}
