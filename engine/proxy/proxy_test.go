package proxy

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/compose"
)

func TestConfigureProxyCertbotAndCustom(t *testing.T) {
	stubDockerForProxyTest(t)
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

	// Configure mock instance
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "name"), "inst1-name")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "port"), 4000)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "accessAddress"), "https://eln.example.org")

	// Create instance directory
	instDir := core.WorkPath(core.InstancesWord, "inst1-name")
	writeProxyTestCompose(t, instDir)

	// 1. Test Nginx with Certbot
	err := ConfigureProxy(ProxySettings{Type: "nginx", HTTPPort: 80, HTTPSPort: 443, SSL: "letsencrypt", SSLEmail: "admin@eln.example.org"}, nil)
	if err != nil {
		t.Fatalf("ConfigureProxy certbot failed: %v", err)
	}

	proxyDir := "proxy"
	nginxConf := filepath.Join(proxyDir, "nginx.conf")
	composeFile := filepath.Join(proxyDir, core.ComposeFilename)
	placeholderCert := filepath.Join(proxyDir, "certbot", "served", "eln.example.org", "fullchain.pem")

	if _, err := os.Stat(nginxConf); os.IsNotExist(err) {
		t.Errorf("nginx.conf does not exist")
	}
	if _, err := os.Stat(placeholderCert); os.IsNotExist(err) {
		t.Errorf("certbot placeholder cert does not exist")
	}

	nginxConfBytes, _ := os.ReadFile(nginxConf)
	nginxConfStr := string(nginxConfBytes)
	if !strings.Contains(nginxConfStr, "/etc/chemorc-certs/eln.example.org/fullchain.pem") {
		t.Errorf("nginx.conf should point to the host's served certificate, got: %s", nginxConfStr)
	}

	composeBytes, _ := os.ReadFile(composeFile)
	composeStr := string(composeBytes)
	if !strings.Contains(composeStr, "certbot:") || !strings.Contains(composeStr, "admin@eln.example.org") {
		t.Errorf("compose.yml should have certbot service with email admin@eln.example.org")
	}
	if !strings.Contains(composeStr, "net.chemotion.orc.component=certbot") {
		t.Errorf("expected the certbot container to carry the net.chemotion.orc.component=certbot label, got: %s", composeStr)
	}
	if !strings.Contains(composeStr, "net.chemotion.orc.managed=true") {
		t.Errorf("expected the certbot container to carry the net.chemotion.orc.managed=true marker label, got: %s", composeStr)
	}

	// 2. Test Traefik with Certbot
	err = ConfigureProxy(ProxySettings{Type: "traefik", HTTPPort: 80, HTTPSPort: 443, SSL: "letsencrypt", SSLEmail: "admin@eln.example.org"}, nil)
	if err != nil {
		t.Fatalf("ConfigureProxy traefik certbot failed: %v", err)
	}

	composeBytesTraefik, _ := os.ReadFile(composeFile)
	composeStrTraefik := string(composeBytesTraefik)
	if !strings.Contains(composeStrTraefik, "--certificatesresolvers.myresolver.acme.tlschallenge=true") {
		t.Errorf("traefik compose should have acme challenge configuration")
	}

	if !strings.Contains(readProxyTestOrc(t, instDir), "traefik.http.routers.inst1.tls.certresolver=myresolver") {
		t.Errorf("compose.orc.yml should configure TLS certresolver")
	}

	// 3. Test Apache with Certbot
	forgetProxySettings(t) // a switch of the type goes through removing the proxy
	err = ConfigureProxy(ProxySettings{Type: "apache", HTTPPort: 80, HTTPSPort: 443, SSL: "letsencrypt", SSLEmail: "admin@eln.example.org"}, nil)
	if err != nil {
		t.Fatalf("ConfigureProxy apache certbot failed: %v", err)
	}

	httpdConfBytes, _ := os.ReadFile(filepath.Join(proxyDir, "httpd.conf"))
	httpdConfStr := string(httpdConfBytes)
	if !strings.Contains(httpdConfStr, "/etc/chemorc-certs/eln.example.org/fullchain.pem") {
		t.Errorf("httpd.conf should point to the host's served certificate, got: %s", httpdConfStr)
	}

	composeBytesApache, _ := os.ReadFile(composeFile)
	composeStrApache := string(composeBytesApache)
	if !strings.Contains(composeStrApache, "certbot:") || !strings.Contains(composeStrApache, "admin@eln.example.org") {
		t.Errorf("compose.yml should have certbot service with email admin@eln.example.org, got: %s", composeStrApache)
	}
	if !strings.Contains(composeStrApache, "containers/"+proxyContainerName("apache")+"/kill?signal=USR1") {
		t.Errorf("expected the certbot loop to target the apache container by its per-work-folder name with USR1, got: %s", composeStrApache)
	}
}

// TestProxyNamesArePerInstallation: the proxy's compose project, containers
// and instance networks carry the start of the installation's id, so two
// chemOrc work folders on one host don't share (and fight over) one proxy,
// and moving the work folder keeps the names. Without a key the name is the
// prefix alone.
func TestProxyNamesArePerInstallation(t *testing.T) {
	origWorkDir := core.WorkDir
	origConf := core.Conf
	defer func() {
		core.WorkDir = origWorkDir
		core.Conf = origConf
	}()
	core.Conf = core.NewSafeViper()

	core.WorkDir = t.TempDir()
	if got := ProxyProjectName(); got != core.ProxyProjectPrefix {
		t.Errorf("without a key ProxyProjectName() = %q, want %s", got, core.ProxyProjectPrefix)
	}
	seed, id, _ := core.NewInstallationKey()
	if err := core.SetInstallation(seed, nil); err != nil {
		t.Fatal(err)
	}
	first := ProxyProjectName()
	if first != core.ProxyProjectPrefix+"-"+id[:8] {
		t.Errorf("ProxyProjectName() = %q, want %s-%s", first, core.ProxyProjectPrefix, id[:8])
	}
	core.WorkDir = t.TempDir() // the folder moved
	if ProxyProjectName() != first {
		t.Errorf("moving the work folder renamed the proxy to %q", ProxyProjectName())
	}
	other, _, _ := core.NewInstallationKey()
	if err := core.SetInstallation(other, nil); err != nil {
		t.Fatal(err)
	}
	if ProxyProjectName() == first {
		t.Errorf("two installations got the same proxy project name %q", first)
	}

	project := ProxyProjectName()
	for name, compose := range map[string]string{
		"nginx":   generateNginxCompose(80, 443, "letsencrypt", ""),
		"apache":  GenerateApacheCompose(80, 443, "letsencrypt", "", false, ""),
		"traefik": GenerateTraefikCompose(core.TraefikDashboardDefaultPort, 80, 443, "none", ""),
	} {
		if !strings.HasPrefix(compose, "name: "+project+"\n") {
			t.Errorf("%s compose should start with the per-work-folder project name, got:\n%s", name, compose)
		}
		if !strings.Contains(compose, "container_name: "+project+"-"+name+"\n") {
			t.Errorf("%s container should be named %s-%s, got:\n%s", name, project, name, compose)
		}
		if strings.Contains(compose, "container_name: proxy-") {
			t.Errorf("%s compose still uses a generic proxy-* container name:\n%s", name, compose)
		}
	}

	traefik := GenerateTraefikCompose(core.TraefikDashboardDefaultPort, 80, 443, "none", "")
	if network := proxyNetworkName("inst1-x"); network != project+"-inst1-x" {
		t.Errorf("an instance's proxy network = %q, want it named after the work folder's proxy", network)
	}
	constraint := "--providers.docker.constraints=Label(`" + traefikProxyLabel + "`,`" + project + "`)"
	if !strings.Contains(traefik, constraint) {
		t.Errorf("Traefik should only route this work folder's instances (%s), got:\n%s", constraint, traefik)
	}
	if labels := traefikLabels("inst1", "eln.example.org", "none", project+"-inst1-x"); !slices.Contains(labels, traefikProxyLabel+"="+project) {
		t.Errorf("the routing should carry %s=%s, got:\n%s", traefikProxyLabel, project, labels)
	}
}

// A proxy configured under a name derived from the work folder's
// path is stopped under that name when its files are written again, and
// started under the new one if it ran: the new project would otherwise
// find the ports taken.
func TestRenamedProxyIsRecreatedUnderItsNewName(t *testing.T) {
	for _, running := range []bool{true, false} {
		coretest.CoreTestFixture(t)
		stubDockerForProxyTest(t)
		core.ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
			if running && slices.Contains(args, "ps") {
				return []byte("Up 2 minutes\n"), nil
			}
			return nil, nil
		}
		var calls []string
		origCall := core.CallVirtualizerDir
		t.Cleanup(func() { core.CallVirtualizerDir = origCall })
		core.CallVirtualizerDir = func(dir string, args []string) error {
			calls = append(calls, strings.Join(args, " "))
			return nil
		}
		if err := ConfigureProxy(ProxySettings{Type: "nginx", HTTPPort: 80, HTTPSPort: 443, SSL: "none"}, nil); err != nil {
			t.Fatal(err)
		}
		if len(calls) != 0 {
			t.Fatalf("an unchanged name stopped or started the proxy: %v", calls)
		}
		seed, _, _ := core.NewInstallationKey()
		if err := core.SetInstallation(seed, nil); err != nil {
			t.Fatal(err)
		}
		if err := ConfigureProxy(ProxySettings{Type: "nginx", HTTPPort: 80, HTTPSPort: 443, SSL: "none"}, nil); err != nil {
			t.Fatal(err)
		}
		want := []string{"compose down"}
		if running {
			want = append(want, "compose up -d --remove-orphans")
		}
		if !slices.Equal(calls, want) {
			t.Errorf("running=%v: calls %v, want %v", running, calls, want)
		}
		compose, _ := os.ReadFile(core.WorkPath("proxy", core.ComposeFilename))
		if !strings.HasPrefix(string(compose), "name: "+ProxyProjectName()+"\n") {
			t.Errorf("the compose file names another project:\n%s", compose)
		}
	}
}

// Every proxy container, the proxy's default network and the networks it
// shares with the instances carry the installation's label.
func TestProxyCarriesInstallationLabel(t *testing.T) {
	origWorkDir, origConf := core.WorkDir, core.Conf
	t.Cleanup(func() { core.WorkDir, core.Conf = origWorkDir, origConf })
	core.WorkDir = t.TempDir()
	core.Conf = core.NewSafeViper()
	seed, id, _ := core.NewInstallationKey()
	if err := core.SetInstallation(seed, nil); err != nil {
		t.Fatal(err)
	}
	label := core.InstallationLabel + "=" + id
	// a host with a name: certbot runs then
	core.Conf.Set(core.JoinKey(core.InstancesWord, "web", "name"), "web-123")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "web", "accessAddress"), "https://eln.example.org")
	for name, compose := range map[string]string{
		"nginx":   generateNginxCompose(80, 443, "letsencrypt", "admin@example.org"),
		"apache":  GenerateApacheCompose(80, 443, "letsencrypt", "admin@example.org", false, ""),
		"traefik": GenerateTraefikCompose(core.TraefikDashboardDefaultPort, 80, 443, "none", ""),
	} {
		minimum := 2 // the proxy and certbot, or Traefik and its state pages
		services := strings.Count(compose, "\n    labels:\n      - net.chemotion.orc.component=")
		if got := strings.Count(compose, "      - net.chemotion.orc.managed=true\n      - "+label+"\n"); got != services || services < minimum {
			t.Errorf("%s: %d of %d services carry %s:\n%s", name, got, services, label, compose)
		}
		if !strings.Contains(compose, "networks:\n  default:\n    labels:\n      - "+label+"\n") {
			t.Errorf("%s: the default network lacks %s:\n%s", name, label, compose)
		}
	}
	if !slices.Contains(proxyNetworkLabels(), label) {
		t.Errorf("the instance networks' labels %v lack %s", proxyNetworkLabels(), label)
	}
}

// TestProxyPublicURL: behind a configured proxy, an instance with a host
// name of its own is reached at the proxy's scheme and port on that host,
// and its PUBLIC_URL (which the ELN builds links, NMRium origins and
// ChemDesktop from) must say so instead of http://<host>:<instance port>.
func TestProxyPublicURL(t *testing.T) {
	coretest.CoreTestFixture(t)
	origExecCommand := core.ExecCommand
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) { return nil, nil }
	defer func() { core.ExecCommand = origExecCommand }()

	const domainAddr = "http://chemotion1.example.org:4100"
	if got := core.ProxyPublicURL(domainAddr); got != domainAddr {
		t.Errorf("without a proxy, ProxyPublicURL(%q) = %q, want it unchanged", domainAddr, got)
	}

	core.Conf.Set(core.JoinKey(core.InstancesWord, "web", "name"), "web-123")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "web", "port"), 4100)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "web", "accessAddress"), domainAddr)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "local", "name"), "local-456")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "local", "port"), 4200)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "local", "accessAddress"), "http://localhost:4200")
	for _, dir := range []string{"web-123", "local-456"} {
		instDir := core.WorkPath(core.InstancesWord, dir)
		if err := os.MkdirAll(instDir, 0755); err != nil {
			t.Fatal(err)
		}
		compose := "services:\n  eln:\n    image: complat/chemotion:eln-4.0.2\n  worker:\n    image: complat/chemotion:eln-4.0.2\n"
		if err := os.WriteFile(core.JoinPath(instDir, core.ComposeFilename), []byte(compose), 0644); err != nil {
			t.Fatal(err)
		}
	}
	publicURL := func(dir string) string {
		t.Helper()
		raw, err := os.ReadFile(core.WorkPath(core.InstancesWord, dir, core.OrcComposeFilename))
		if err != nil {
			t.Fatalf("read override: %v", err)
		}
		for line := range strings.SplitSeq(string(raw), "\n") {
			if v, ok := strings.CutPrefix(strings.TrimSpace(line), "- PUBLIC_URL="); ok {
				return v
			}
		}
		t.Fatalf("no PUBLIC_URL in the override of %s:\n%s", dir, raw)
		return ""
	}

	for _, tc := range []struct {
		proxyType, sslType   string
		httpPort, httpsPort  int
		wantWeb, wantProxied string
	}{
		{"nginx", "letsencrypt", 80, 443, "https://chemotion1.example.org", "web"},
		{"apache", "self-signed", 80, 8443, "https://chemotion1.example.org:8443", "web"},
		{"traefik", "none", 8181, 443, "http://chemotion1.example.org:8181", "web"},
		{"nginx", "none", 80, 443, "http://chemotion1.example.org", "web"},
	} {
		forgetProxySettings(t) // a switch of the type goes through removing the proxy
		if err := ConfigureProxy(ProxySettings{Type: tc.proxyType, HTTPPort: tc.httpPort, HTTPSPort: tc.httpsPort, SSL: tc.sslType, SSLEmail: "admin@example.org"}, nil); err != nil {
			t.Fatalf("%s/%s: ConfigureProxy: %v", tc.proxyType, tc.sslType, err)
		}
		if got := publicURL("web-123"); got != tc.wantWeb {
			t.Errorf("%s/%s: PUBLIC_URL = %q, want %q", tc.proxyType, tc.sslType, got, tc.wantWeb)
		}
		// localhost can't be told apart by host name: left as it is.
		if got := publicURL("local-456"); got != "http://localhost:4200" {
			t.Errorf("%s/%s: localhost instance PUBLIC_URL = %q, want it unchanged", tc.proxyType, tc.sslType, got)
		}
		if got := strings.Join(ProxiedInstances(), ","); got != tc.wantProxied {
			t.Errorf("%s/%s: ProxiedInstances() = %q, want %q", tc.proxyType, tc.sslType, got, tc.wantProxied)
		}
	}

	// Without the proxy (its compose file gone), the next start's override
	// write goes back to the access address.
	if err := os.Remove(core.WorkPath("proxy", core.ComposeFilename)); err != nil {
		t.Fatal(err)
	}
	if err := compose.WriteOverrideCompose("web", compose.OrcInput{Name: "web-123", AccessAddress: domainAddr}); err != nil {
		t.Fatal(err)
	}
	if got := publicURL("web-123"); got != domainAddr {
		t.Errorf("without a proxy PUBLIC_URL = %q, want %q", got, domainAddr)
	}
}

// stubDockerForProxyTest keeps ConfigureProxy's `docker network create`
// (Traefik) off the real daemon: each test's temp folder names its own
// network, so every run left two empty networks behind until Docker ran out
// of address pools.
func stubDockerForProxyTest(t *testing.T) {
	t.Helper()
	orig := core.ExecCommand
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) { return nil, nil }
	t.Cleanup(func() { core.ExecCommand = orig })
	stubLookupHost(t) // no test asks the network's DNS
}

// TestProxyWarnsAboutEnvPublicURL: a PUBLIC_URL in the instance's own
// shared/pullin/.env that differs from the one chemOrc sets is reported at
// proxy configure and refresh, naming the value the ELN uses (the
// container's) and the fix; a matching or absent one is not.
func TestProxyWarnsAboutEnvPublicURL(t *testing.T) {
	coretest.CoreTestFixture(t)
	stubDockerForProxyTest(t)
	buf, _ := coretest.CaptureLog(t)
	for name, addr := range map[string]string{"web": "http://eln.example.org:4100", "same": "http://same.example.org:4200", "plain": "http://plain.example.org:4300"} {
		dir := name + "-123"
		core.Conf.Set(core.JoinKey(core.InstancesWord, name, "name"), dir)
		core.Conf.Set(core.JoinKey(core.InstancesWord, name, "accessAddress"), addr)
		pullin := core.WorkPath(core.InstancesWord, dir, "shared", "pullin")
		if err := core.MkdirAllDefault(pullin); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(core.WorkPath(core.InstancesWord, dir, core.ComposeFilename), []byte("services:\n  eln:\n    image: complat/chemotion:eln-4.0.2\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	envFiles := map[string]string{
		"web-123":  "# mine\nexport PUBLIC_URL='http://eln.example.org:4100'\n",
		"same-123": "PUBLIC_URL=\"https://same.example.org/\"\n",
	}
	for dir, content := range envFiles {
		if err := os.WriteFile(core.WorkPath(core.InstancesWord, dir, "shared", "pullin", ".env"), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}

	warnings := func() []string {
		var out []string
		for _, line := range coretest.LogLines(t, buf) {
			if msg, _ := line["message"].(string); line["level"] == "warn" && strings.Contains(msg, "PUBLIC_URL") {
				out = append(out, msg)
			}
		}
		buf.Reset()
		return out
	}

	if err := ConfigureProxy(ProxySettings{Type: "nginx", HTTPPort: 80, HTTPSPort: 443, SSL: "letsencrypt", SSLEmail: "admin@example.org"}, nil); err != nil {
		t.Fatalf("ConfigureProxy: %v", err)
	}
	got := warnings()
	if len(got) != 1 {
		t.Fatalf("configure: got %d PUBLIC_URL warning(s), want 1 (for web only): %q", len(got), got)
	}
	for _, want := range []string{"web", "PUBLIC_URL=http://eln.example.org:4100", "The ELN uses https://eln.example.org", "instance settings config set .env -i web"} {
		if !strings.Contains(got[0], want) {
			t.Errorf("warning %q lacks %q", got[0], want)
		}
	}

	// a refresh that changes the proxy's files warns again
	core.Conf.Set(core.JoinKey(core.InstancesWord, "plain", "accessAddress"), "http://plain2.example.org:4300")
	RefreshProxy()
	if got := warnings(); len(got) != 1 || !strings.Contains(got[0], "The .env of web") {
		t.Errorf("refresh: PUBLIC_URL warnings = %q, want one for web", got)
	}
}

// Only the proxy's own web ports may be reached from the network.
func TestProxyPublishesOnlyItsWebPortsToTheNetwork(t *testing.T) {
	stubDockerForProxyTest(t)
	origWorkDir, origConf := core.WorkDir, core.Conf
	core.WorkDir = t.TempDir()
	core.Conf = core.NewSafeViper()
	defer func() { core.WorkDir, core.Conf = origWorkDir, origConf }()

	published := regexp.MustCompile(`(?m)^      - "([0-9.:]+)"$`)
	for _, proxyType := range []string{"nginx", "traefik", "apache"} {
		forgetProxySettings(t) // a switch of the type goes through removing the proxy
		if err := ConfigureProxy(ProxySettings{Type: proxyType, HTTPPort: 80, HTTPSPort: 443, SSL: "self-signed"}, nil); err != nil {
			t.Fatalf("%s: %v", proxyType, err)
		}
		b, err := os.ReadFile(core.WorkPath("proxy", core.ComposeFilename))
		if err != nil {
			t.Fatal(err)
		}
		ports := published.FindAllStringSubmatch(string(b), -1)
		if len(ports) < 2 {
			t.Fatalf("%s: found the ports %v, want the web ports", proxyType, ports)
		}
		for _, m := range ports {
			if !strings.HasPrefix(m[1], "127.0.0.1:") && !strings.HasPrefix(m[1], "80:") && !strings.HasPrefix(m[1], "443:") {
				t.Errorf("%s: %s is open to the network", proxyType, m[1])
			}
		}
	}
}

// `compose up` leaves a running web server alone when only its files changed:
// start restarts it then, and only then.
func TestStartProxyAppliesAChangedConfiguration(t *testing.T) {
	stubNetworkDocker(t, nil)
	t.Chdir(t.TempDir())
	origWorkDir, origExec, origCompose := core.WorkDir, core.ExecCommand, core.CallVirtualizerDir
	core.WorkDir = "."
	t.Cleanup(func() {
		core.WorkDir, core.ExecCommand, core.CallVirtualizerDir = origWorkDir, origExec, origCompose
	})
	emptyProxyConf(t)
	status := ""
	core.ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
		if slices.Contains(args, "{{.Status}}") {
			return []byte(status), nil
		}
		return nil, nil
	}
	var composed []string
	core.CallVirtualizerDir = func(_ string, args []string) error {
		composed = append(composed, strings.Join(args, " "))
		return nil
	}
	start := func(want ...string) {
		t.Helper()
		composed = nil
		if err := StartProxy(); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(composed, want) {
			t.Errorf("start ran %v, want %v", composed, want)
		}
	}
	const up = "compose up -d --remove-orphans"
	if err := ConfigureProxy(ProxySettings{Type: "nginx", HTTPPort: 80, HTTPSPort: 443, SSL: "none"}, nil); err != nil {
		t.Fatal(err)
	}
	start(up)
	status = "Up 2 minutes"
	start(up)
	if err := ConfigureProxy(ProxySettings{Type: "nginx", HTTPPort: 80, HTTPSPort: 443, SSL: "self-signed"}, nil); err != nil {
		t.Fatal(err)
	}
	start(up, "compose restart nginx")
	start(up)
}
