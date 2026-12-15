package proxy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/chigopher/pathlib"
)

func TestConfigureProxyNginx(t *testing.T) {
	stubNetworkDocker(t, nil)
	tempDir := t.TempDir()
	origPwd, _ := os.Getwd()
	_ = os.Chdir(tempDir)
	defer func() {
		_ = os.Chdir(origPwd)
	}()

	// Mock global state
	origWorkDir := core.WorkDir
	origConf := core.Conf
	core.WorkDir = *pathlib.NewPath(".")
	core.Conf = core.NewSafeViper()
	defer func() {
		core.WorkDir = origWorkDir
		core.Conf = origConf
	}()

	// Configure mock instance
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "name"), "inst1-name")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "port"), 4000)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "accessAddress"), "http://eln.example.org:4000")
	// A localhost instance has no host name the proxy could route by: it
	// gets no entry (two of them gave nginx duplicate server_name blocks).
	core.Conf.Set(core.JoinKey(core.InstancesWord, "local", "name"), "local-name")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "local", "port"), 4100)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "local", "accessAddress"), "http://localhost:4100")

	// Create instance directory
	instDir := core.WorkDir.Join(core.InstancesWord, "inst1-name")
	_ = instDir.MkdirAll()

	// Configure Nginx with SSL
	err := ConfigureProxy("nginx", 80, 443, "self-signed", "", false, "", 0)
	if err != nil {
		t.Fatalf("ConfigureProxy failed: %v", err)
	}

	// Verify Nginx configuration files exist
	proxyDir := "proxy"
	nginxConf := filepath.Join(proxyDir, "nginx.conf")
	composeFile := filepath.Join(proxyDir, core.ComposeFilename)
	certFile := filepath.Join(proxyDir, "ssl", "cert.pem")
	keyFile := filepath.Join(proxyDir, "ssl", "key.pem")

	if _, err := os.Stat(nginxConf); os.IsNotExist(err) {
		t.Errorf("nginx.conf does not exist")
	}
	if _, err := os.Stat(composeFile); os.IsNotExist(err) {
		t.Errorf("compose.yml does not exist")
	}
	if _, err := os.Stat(certFile); os.IsNotExist(err) {
		t.Errorf("cert.pem does not exist")
	}
	if _, err := os.Stat(keyFile); os.IsNotExist(err) {
		t.Errorf("key.pem does not exist")
	}

	// Read and verify compose.yml content
	composeBytes, _ := os.ReadFile(composeFile)
	composeStr := string(composeBytes)
	if !strings.Contains(composeStr, "image: "+core.ImageNginx) {
		t.Errorf("Expected Nginx image definition in compose.yml")
	}
	if strings.Contains(composeStr, "\n  goaccess:\n") {
		t.Errorf("GoAccess was not enabled — did not expect it in the proxy's own compose.yml")
	}
	if !strings.Contains(composeStr, "./logs:/var/log/nginx\n") {
		t.Errorf("Expected the ./logs:/var/log/nginx mount, got: %s", composeStr)
	}
	if !strings.Contains(composeStr, "net.chemotion.orc.component=proxy") {
		t.Errorf("Expected nginx container to carry the net.chemotion.orc.component=proxy label, got: %s", composeStr)
	}
	if !strings.Contains(composeStr, "net.chemotion.orc.managed=true") {
		t.Errorf("Expected nginx container to carry the net.chemotion.orc.managed=true marker label, got: %s", composeStr)
	}

	// Read and verify nginx.conf content
	nginxConfBytes, _ := os.ReadFile(nginxConf)
	nginxConfStr := string(nginxConfBytes)
	// nginx's 1m default refuses every upload above 1 MiB.
	if !strings.Contains(nginxConfStr, "client_max_body_size "+core.ProxyMaxBodySize+";") {
		t.Errorf("nginx.conf doesn't raise the request body limit")
	}
	if !strings.Contains(nginxConfStr, "listen 443 ssl;") {
		t.Errorf("Expected listen 443 ssl in nginx.conf")
	}
	if !strings.Contains(nginxConfStr, "set $eln http://inst1-name-eln:4000;\n        proxy_pass $eln;") {
		t.Errorf("Expected proxy_pass to inst1's eln on its proxy network in nginx.conf, got: %s", nginxConfStr)
	}
	if strings.Contains(nginxConfStr, "server_name localhost") || strings.Contains(nginxConfStr, "local-name") {
		t.Errorf("expected no entry for the localhost instance, got: %s", nginxConfStr)
	}
	// ELN 4 serves NMRium from its own origin: frames from 'self' only.
	if !strings.Contains(nginxConfStr, "add_header Content-Security-Policy \""+core.ProxyContentSecurityPolicy+"\" ;") ||
		!strings.Contains(nginxConfStr, "frame-src 'self' ;") || strings.Contains(nginxConfStr, "nmrxiv") {
		t.Errorf("expected the CSP with frame-src 'self' only, got: %s", nginxConfStr)
	}
}

// TestCertificatePerHost: with several instances each host name has its own
// certificate, which its own server block reads, and every generated file
// comes out the same on every run.
func TestCertificatePerHost(t *testing.T) {
	origWorkDir := core.WorkDir
	origConf := core.Conf
	core.WorkDir = *pathlib.NewPath(t.TempDir())
	core.Conf = core.NewSafeViper()
	defer func() {
		core.WorkDir = origWorkDir
		core.Conf = origConf
	}()
	for name, addr := range map[string]string{
		"delta":   "https://b.example.org", // same host as bravo: routed and listed once
		"bravo":   "https://b.example.org",
		"charlie": "http://localhost:4300", // not a public host
		"alpha":   "https://z.example.org",
		"echo":    "https://A.example.org",
	} {
		core.Conf.Set(core.JoinKey(core.InstancesWord, name, "name"), name+"-x")
		core.Conf.Set(core.JoinKey(core.InstancesWord, name, "port"), 4000)
		core.Conf.Set(core.JoinKey(core.InstancesWord, name, "accessAddress"), addr)
	}

	instances, err := core.GetInstances()
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(letsEncryptHosts(instances), " ")
	if want := "z.example.org b.example.org a.example.org"; got != want {
		t.Errorf("letsEncryptHosts = %q, want %q (instance-name order, no repeats, no localhost)", got, want)
	}

	nginxCompose := generateNginxCompose(80, 443, "letsencrypt", "")
	if !strings.Contains(nginxCompose, "for h in z.example.org b.example.org a.example.org;") {
		t.Errorf("nginx certbot should get each host, got:\n%s", nginxCompose)
	}
	apacheCompose := GenerateApacheCompose(80, 443, "letsencrypt", "", false, "")
	if !strings.Contains(apacheCompose, "for h in z.example.org b.example.org a.example.org;") {
		t.Errorf("apache certbot should get each host, got:\n%s", apacheCompose)
	}
	nginxConf := GenerateNginxConf("letsencrypt", 80, 443)
	apacheConf := GenerateApacheConf("letsencrypt", 443, false)
	for name, conf := range map[string]string{"nginx": nginxConf, "apache": apacheConf} {
		for _, host := range []string{"_default", "z.example.org", "b.example.org", "a.example.org"} {
			if strings.Count(conf, "/etc/chemorc-certs/"+host+"/fullchain.pem") != 1 {
				t.Errorf("%s config should read the certificate of %s once, got:\n%s", name, host, conf)
			}
		}
	}

	for i := 0; i < 20; i++ {
		if GenerateNginxConf("letsencrypt", 80, 443) != nginxConf || GenerateApacheConf("letsencrypt", 443, false) != apacheConf ||
			generateNginxCompose(80, 443, "letsencrypt", "") != nginxCompose ||
			GenerateApacheCompose(80, 443, "letsencrypt", "", false, "") != apacheCompose {
			t.Fatalf("generated proxy files differ between runs with the same configuration")
		}
	}
}

// The ELN redirects to the Host it is given, so a port other than the usual
// one has to be in it.
func TestNginxHostKeepsTheProxysPort(t *testing.T) {
	origConf := core.Conf
	t.Cleanup(func() { core.Conf = origConf })
	core.Conf = core.NewSafeViper()
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "name"), "inst1-name")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "accessAddress"), "https://eln.example.org")
	for _, tc := range []struct {
		ssl         string
		http, https int
		want        string
	}{
		{"none", 80, 443, "$host;"},
		{"none", 8080, 443, "$host:8080;"},
		{"self-signed", 8080, 443, "$host;"},
		{"self-signed", 80, 8443, "$host:8443;"},
		{"letsencrypt", 80, 8443, "$host:8443;"},
	} {
		if got := GenerateNginxConf(tc.ssl, tc.http, tc.https); !strings.Contains(got, "proxy_set_header Host "+tc.want) {
			t.Errorf("%s %d/%d: want Host %s in\n%s", tc.ssl, tc.http, tc.https, tc.want, got)
		}
	}
}
