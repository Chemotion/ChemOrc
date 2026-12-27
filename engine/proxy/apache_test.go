package proxy

import (
	"encoding/json"
	"errors"
	"go.yaml.in/yaml/v3"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/config"
)

func TestConfigureProxyApache(t *testing.T) {
	stubNetworkDocker(t, nil)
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

	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "name"), "inst1-name")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "port"), 4000)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "accessAddress"), "http://eln.example.org:4000")
	// A localhost instance has no host name the proxy could route by: it
	// gets no entry (two of them gave nginx duplicate server_name blocks).
	core.Conf.Set(core.JoinKey(core.InstancesWord, "local", "name"), "local-name")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "local", "port"), 4100)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "local", "accessAddress"), "http://localhost:4100")
	instDir := core.WorkPath(core.InstancesWord, "inst1-name")
	_ = core.MkdirAllDefault(instDir)

	if err := ConfigureProxy(ProxySettings{Type: "apache", HTTPPort: 80, HTTPSPort: 443, SSL: "self-signed"}, nil); err != nil {
		t.Fatalf("ConfigureProxy failed: %v", err)
	}

	proxyDir := "proxy"
	httpdConf := filepath.Join(proxyDir, "httpd.conf")
	composeFile := filepath.Join(proxyDir, core.ComposeFilename)
	certFile := filepath.Join(proxyDir, "ssl", "cert.pem")
	keyFile := filepath.Join(proxyDir, "ssl", "key.pem")

	if _, err := os.Stat(httpdConf); os.IsNotExist(err) {
		t.Errorf("httpd.conf does not exist")
	}
	// The ELN must learn the browser used HTTPS, or it redirects to
	// http://host:<https port>/.
	if b, _ := os.ReadFile(httpdConf); !strings.Contains(string(b), `RequestHeader set X-Forwarded-Proto "https"`) {
		t.Errorf("the HTTPS vhost doesn't send X-Forwarded-Proto https")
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

	composeBytes, _ := os.ReadFile(composeFile)
	composeStr := string(composeBytes)
	if !strings.Contains(composeStr, "image: "+core.ImageHttpd) {
		t.Errorf("Expected pinned httpd image definition in compose.yml, got: %s", composeStr)
	}
	if strings.Contains(composeStr, "\n  goaccess:\n") {
		t.Errorf("GoAccess was not enabled — did not expect it in the proxy's own compose.yml")
	}
	if !strings.Contains(composeStr, "net.chemotion.orc.component=proxy") || !strings.Contains(composeStr, "net.chemotion.orc.managed=true") {
		t.Errorf("expected apache container to carry both labels, got: %s", composeStr)
	}

	httpdConfBytes, _ := os.ReadFile(httpdConf)
	httpdConfStr := string(httpdConfBytes)
	if !strings.Contains(httpdConfStr, "SSLCertificateFile /etc/apache2/ssl/cert.pem") {
		t.Errorf("expected SSL cert directive in httpd.conf, got: %s", httpdConfStr)
	}
	if !strings.Contains(httpdConfStr, "ProxyPass \"http://inst1-name-eln:4000/\" disablereuse=On") {
		t.Errorf("expected ProxyPass to inst1's eln on its proxy network in httpd.conf, got: %s", httpdConfStr)
	}
	if strings.Contains(httpdConfStr, "ServerName localhost") || strings.Contains(httpdConfStr, "local-name") {
		t.Errorf("expected no entry for the localhost instance, got: %s", httpdConfStr)
	}
	// ELN 4 serves NMRium from its own origin: frames from 'self' only.
	if !strings.Contains(httpdConfStr, "Header set Content-Security-Policy \""+core.ProxyContentSecurityPolicy+"\"\n") || strings.Contains(httpdConfStr, "nmrxiv") {
		t.Errorf("expected the CSP with frame-src 'self' only, got: %s", httpdConfStr)
	}
	// Regression guard: the non-Shibboleth httpd:alpine image does need
	// unixd/log_config as loadable modules (unlike the Debian Shibboleth
	// image - see TestConfigureProxyApacheShibboleth), so the shibboleth=true
	// exclusion added for that image must not affect this one.
	if !strings.Contains(httpdConfStr, "modules/mod_unixd.so") || !strings.Contains(httpdConfStr, "modules/mod_log_config.so") {
		t.Errorf("expected unixd/log_config to still be loaded as modules for the non-Shibboleth httpd:alpine image, got: %s", httpdConfStr)
	}
}

func TestConfigureProxyApacheShibboleth(t *testing.T) {
	stubNetworkDocker(t, nil)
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

	// generateShibbolethDockerfile/generateShibbolethSupervisorConf now read
	// from the embedded payload/proxy/apache-shib/* files (see
	// readEmbeddedProxyFile) instead of returning Go string literals directly
	// — DefaultConfigsFS is nil by default in this package's own tests (main's
	// init() never runs under `go test`), so it needs a fake FS here.
	origDefaultConfigsFS := config.DefaultConfigsFS
	config.DefaultConfigsFS = fstest.MapFS{
		"payload/proxy/apache-shib/Dockerfile": &fstest.MapFile{
			Data: []byte("ARG BASE_IMAGE\nFROM ${BASE_IMAGE}\nRUN apt-get install -y libapache2-mod-shib\n"),
		},
		"payload/proxy/apache-shib/supervisord.conf": &fstest.MapFile{
			Data: []byte("[program:apache2]\ncommand=/usr/sbin/apache2ctl -D FOREGROUND\n[program:shibd]\ncommand=/usr/sbin/shibd -F\n"),
		},
	}
	defer func() { config.DefaultConfigsFS = origDefaultConfigsFS }()
	stubIdpMetadata(t, testIdpMetadata("https://idp.example.org/idp/shibboleth"))

	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "name"), "inst1-name")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "port"), 4000)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "accessAddress"), "http://chemotion1.example.org")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "shibboleth_app_id"), "chemotion")
	instDir := core.WorkPath(core.InstancesWord, "inst1-name")
	_ = core.MkdirAllDefault(instDir)

	// Enabling Shibboleth without IdP metadata must fail clearly.
	if err := ConfigureProxy(ProxySettings{Type: "apache", HTTPPort: 80, HTTPSPort: 443, SSL: "none", Shibboleth: true}, nil); err == nil {
		t.Error("expected an error when Shibboleth is enabled without IdP metadata")
	}

	// Every configure rebuilds the image, pulling the base and rerunning
	// apt-get, so Debian's security updates arrive.
	origCallVirtualizerDir := core.CallVirtualizerDir
	var dockerCalls [][]string
	core.CallVirtualizerDir = func(dir string, args []string) error {
		dockerCalls = append(dockerCalls, args)
		return nil
	}
	defer func() { core.CallVirtualizerDir = origCallVirtualizerDir }()

	if err := ConfigureProxy(ProxySettings{Type: "apache", HTTPPort: 80, HTTPSPort: 443, SSL: "none", Shibboleth: true, IdpMetadata: "https://idp.example.org/metadata"}, nil); err != nil {
		t.Fatalf("ConfigureProxy with Shibboleth failed: %v", err)
	}
	if len(dockerCalls) != 1 || strings.Join(dockerCalls[0], " ") != "compose build --pull --no-cache apache" {
		t.Errorf("expected one `compose build --pull --no-cache apache`, got %v", dockerCalls)
	}

	proxyDir := "proxy"
	composeBytes, _ := os.ReadFile(filepath.Join(proxyDir, core.ComposeFilename))
	composeStr := string(composeBytes)
	if !strings.Contains(composeStr, "    build:\n      context: ./apache-shib\n      args:\n        BASE_IMAGE: "+core.ImageShibbolethBase+"\n") {
		t.Errorf("expected the apache service to build the Shibboleth image on %s, got: %s", core.ImageShibbolethBase, composeStr)
	}

	// Air-gapped, the build's apt-get can't run: refuse before writing anything.
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)
	_ = os.RemoveAll(proxyDir)
	dockerCalls = nil
	if err := ConfigureProxy(ProxySettings{Type: "apache", HTTPPort: 80, HTTPSPort: 443, SSL: "none", Shibboleth: true, IdpMetadata: "https://idp.example.org/metadata"}, nil); !errors.Is(err, ErrShibbolethAirgapped) {
		t.Errorf("expected ErrShibbolethAirgapped while air-gapped, got %v", err)
	}
	if _, err := os.Stat(proxyDir); !os.IsNotExist(err) || len(dockerCalls) != 0 {
		t.Errorf("an air-gapped Shibboleth configure must write and build nothing (stat: %v, docker: %v)", err, dockerCalls)
	}
	if err := ConfigureProxy(ProxySettings{Type: "apache", HTTPPort: 80, HTTPSPort: 443, SSL: "none"}, nil); err != nil {
		t.Errorf("plain Apache must still configure while air-gapped: %v", err)
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), false)
	if err := ConfigureProxy(ProxySettings{Type: "apache", HTTPPort: 80, HTTPSPort: 443, SSL: "none", Shibboleth: true, IdpMetadata: "https://idp.example.org/metadata"}, nil); err != nil {
		t.Fatalf("ConfigureProxy with Shibboleth failed: %v", err)
	}
	composeBytes, _ = os.ReadFile(filepath.Join(proxyDir, core.ComposeFilename))
	composeStr = string(composeBytes)
	if !strings.Contains(composeStr, "./shibboleth2.xml:/etc/shibboleth/shibboleth2.xml:ro") {
		t.Errorf("expected shibboleth2.xml to be mounted, got: %s", composeStr)
	}

	dockerfile, err := os.ReadFile(filepath.Join(proxyDir, "apache-shib", "Dockerfile"))
	if err != nil {
		t.Fatalf("expected a generated Dockerfile: %v", err)
	}
	if !strings.Contains(string(dockerfile), "libapache2-mod-shib") {
		t.Errorf("expected libapache2-mod-shib in the generated Dockerfile, got: %s", string(dockerfile))
	}

	supervisord, err := os.ReadFile(filepath.Join(proxyDir, "apache-shib", "supervisord.conf"))
	if err != nil {
		t.Fatalf("expected a generated supervisord.conf: %v", err)
	}
	if !strings.Contains(string(supervisord), "apache2ctl") || !strings.Contains(string(supervisord), "shibd") {
		t.Errorf("expected both apache2 and shibd programs in supervisord.conf, got: %s", string(supervisord))
	}

	httpdConfBytes, _ := os.ReadFile(filepath.Join(proxyDir, "httpd.conf"))
	httpdConfStr := string(httpdConfBytes)
	if !strings.Contains(httpdConfStr, "<Location /Shibboleth.sso/>") {
		t.Errorf("expected a Shibboleth.sso Location block, got: %s", httpdConfStr)
	}
	if !strings.Contains(httpdConfStr, "ShibRequestSetting applicationId chemotion") {
		t.Errorf("expected the per-instance applicationId chemotion, got: %s", httpdConfStr)
	}
	// Apache merges <Location> sections in file order: the handler's
	// `ProxyPass !` must come after "/", or /Shibboleth.sso/ goes to the ELN
	// (every handler URL would answer 503).
	// The ELN reads the user's attributes as headers at its callback.
	if !strings.Contains(httpdConfStr, "<Location "+core.ElnShibbolethCallbackPath+">\n        AuthType shibboleth\n        ShibRequestSetting requireSession true\n        ShibRequestSetting applicationId chemotion\n        ShibUseHeaders On\n") {
		t.Errorf("expected the ELN's callback to require a session and get headers, got: %s", httpdConfStr)
	}
	if strings.Index(httpdConfStr, "<Location /Shibboleth.sso/>") < strings.Index(httpdConfStr, `<Location "/">`) {
		t.Errorf("the Shibboleth.sso Location must follow the \"/\" one, got: %s", httpdConfStr)
	}

	// Regression coverage for a real, container-verified startup failure:
	// Debian's libapache2-mod-shib package registers its module struct under
	// the literal name "mod_shib" (confirmed against its own
	// /etc/apache2/mods-available/shib.load), not the "shib_module"
	// convention every other module here follows - LoadModule-ing the wrong
	// name fails with "undefined symbol: shib_module" on real container
	// startup. Also, Debian's apache2 binary compiles unixd and log_config
	// in statically (confirmed via a real `apache2 -l`) rather than shipping
	// them as loadable modules/*.so files, so LoadModule-ing either one here
	// fails with "built-in and can't be loaded" - both must be omitted for
	// this image, even though the non-Shibboleth httpd:alpine path still
	// needs them (that image doesn't compile them in).
	if !strings.Contains(httpdConfStr, "LoadModule authn_core_module modules/mod_authn_core.so") {
		t.Errorf("AuthType needs mod_authn_core (apache2 refused to start without it), got: %s", httpdConfStr)
	}
	if !strings.Contains(httpdConfStr, "LoadModule mod_shib modules/mod_shib.so") {
		t.Errorf("expected `LoadModule mod_shib modules/mod_shib.so` (Debian's real module name), got: %s", httpdConfStr)
	}
	if strings.Contains(httpdConfStr, "shib_module") {
		t.Errorf("must not LoadModule the httpd-convention name \"shib_module\" - Debian's mod_shib.so does not export that symbol, got: %s", httpdConfStr)
	}
	if strings.Contains(httpdConfStr, "modules/mod_unixd.so") || strings.Contains(httpdConfStr, "modules/mod_log_config.so") {
		t.Errorf("must not LoadModule unixd/log_config for the Shibboleth (Debian) image - both are compiled in statically and have no modules/*.so file, got: %s", httpdConfStr)
	}

	shibConfBytes, _ := os.ReadFile(filepath.Join(proxyDir, "shibboleth2.xml"))
	shibConfStr := string(shibConfBytes)
	if !strings.Contains(shibConfStr, `<Host name="chemotion1.example.org">`) {
		t.Errorf("expected a RequestMapper Host entry for chemotion1.example.org, got: %s", shibConfStr)
	}
	if !strings.Contains(shibConfStr, `applicationId="chemotion"`) {
		t.Errorf("expected applicationId=chemotion in the RequestMapper, got: %s", shibConfStr)
	}
	if !strings.Contains(shibConfStr, `<ApplicationOverride id="chemotion"`) {
		t.Errorf("expected an ApplicationOverride block for chemotion, got: %s", shibConfStr)
	}
	if !strings.Contains(shibConfStr, "https://idp.example.org/metadata") {
		t.Errorf("expected the supplied IdP metadata URL in shibboleth2.xml, got: %s", shibConfStr)
	}
	// The handlers, the default IdP,
	// attribute rules and the ProtocolProvider (shibd: "no ProtocolProvider").
	for _, want := range []string{
		`<SSO entityID="https://idp.example.org/idp/shibboleth">SAML2</SSO>`,
		`redirectLimit="exact"`,
		`cookieProps="http"`, // no SSL configured
		`<Handler type="MetadataGenerator" Location="/Metadata"`,
		`<Handler type="Status" Location="/Status" acl="127.0.0.1 ::1"/>`,
		`<Handler type="Session" Location="/Session"`,
		`<AttributeExtractor type="XML" validate="true" reloadChanges="false" path="attribute-map.xml"/>`,
		`<ProtocolProvider type="XML" validate="true" reloadChanges="false" path="protocols.xml"/>`,
	} {
		if !strings.Contains(shibConfStr, want) {
			t.Errorf("shibboleth2.xml lacks %s:\n%s", want, shibConfStr)
		}
	}
	if settings, _ := ReadProxySettings(); settings.IdpEntityID != "https://idp.example.org/idp/shibboleth" {
		t.Errorf("stored IdpEntityID = %q; want the metadata's IdP", settings.IdpEntityID)
	}

	if _, err := os.Stat(filepath.Join(proxyDir, "sp-cert.pem")); err != nil {
		t.Errorf("expected a placeholder SP cert to be generated: %v", err)
	}
	if _, err := os.Stat(filepath.Join(proxyDir, "sp-key.pem")); err != nil {
		t.Errorf("expected a placeholder SP key to be generated: %v", err)
	}

	// Disabling Shibboleth afterward must clean up the generated artifacts.
	if err := ConfigureProxy(ProxySettings{Type: "apache", HTTPPort: 80, HTTPSPort: 443, SSL: "none"}, nil); err != nil {
		t.Fatalf("ConfigureProxy disabling Shibboleth failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(proxyDir, "apache-shib")); !os.IsNotExist(err) {
		t.Errorf("expected proxy/apache-shib to be removed once Shibboleth is disabled")
	}
	if _, err := os.Stat(filepath.Join(proxyDir, "shibboleth2.xml")); !os.IsNotExist(err) {
		t.Errorf("expected shibboleth2.xml to be removed once Shibboleth is disabled")
	}
}

// TestApacheShibDockerfileServesGeneratedConfig guards against a real,
// container-verified startup bug regressing: the real (not mocked)
// payload/proxy/apache-shib/Dockerfile must set up /usr/local/apache2 so
// Debian's apache2 can actually read chemOrc's generated httpd.conf and
// resolve its LoadModule paths, and supervisord.conf must tell apache2
// to load that file explicitly (Debian's apache2 otherwise defaults to
// /etc/apache2/apache2.conf, silently ignoring the mounted config entirely -
// this was the root cause of the original bug: the container started fine
// and served Debian's own stock default site instead of any of chemOrc's
// generated virtual hosts).
func TestApacheShibDockerfileServesGeneratedConfig(t *testing.T) {
	dockerfile, err := os.ReadFile(filepath.Join("..", "..", "payload", "proxy", "apache-shib", "Dockerfile"))
	if err != nil {
		t.Fatalf("failed to read the real Dockerfile: %v", err)
	}
	dockerfileStr := string(dockerfile)
	if !strings.Contains(dockerfileStr, "ARG BASE_IMAGE\nFROM ${BASE_IMAGE}\n") || !strings.Contains(dockerfileStr, "apt-get upgrade -y") {
		t.Errorf("expected the Dockerfile to take its base image from the compose build args (ImageShibbolethBase) and upgrade its packages, got:\n%s", dockerfileStr)
	}
	if !strings.Contains(dockerfileStr, "/usr/local/apache2/modules") {
		t.Errorf("expected the Dockerfile to make Debian's real apache modules reachable at /usr/local/apache2/modules (the path chemOrc's generated LoadModule directives use), got:\n%s", dockerfileStr)
	}
	if !strings.Contains(dockerfileStr, "/usr/local/apache2/conf/mime.types") {
		t.Errorf("expected the Dockerfile to provide /usr/local/apache2/conf/mime.types (chemOrc's generated TypesConfig directive points there), got:\n%s", dockerfileStr)
	}

	supervisord, err := os.ReadFile(filepath.Join("..", "..", "payload", "proxy", "apache-shib", "supervisord.conf"))
	if err != nil {
		t.Fatalf("failed to read the real supervisord.conf: %v", err)
	}
	supervisordStr := string(supervisord)
	if !strings.Contains(supervisordStr, "-f /usr/local/apache2/conf/httpd.conf") {
		t.Errorf("expected apache2 to be told to load chemOrc's generated config explicitly via -f (Debian's apache2 otherwise silently loads its own default config at /etc/apache2/apache2.conf and serves the stock default site), got:\n%s", supervisordStr)
	}
}

// TestApacheShibImageReloadsOnUSR1: the certbot container sends USR1 to the
// proxy's container after a renewal. supervisord ignores it, so the image's
// first process has to hand it to Apache itself, or the old certificate is
// served until it has ended.
func TestApacheShibImageReloadsOnUSR1(t *testing.T) {
	dir := filepath.Join("..", "..", "payload", "proxy", "apache-shib")
	dockerfile, err := os.ReadFile(filepath.Join(dir, "Dockerfile"))
	if err != nil {
		t.Fatal(err)
	}
	_, cmd, found := strings.Cut(string(dockerfile), "\nCMD ")
	var args []string
	if !found || json.Unmarshal([]byte(cmd), &args) != nil || len(args) != 3 {
		t.Fatalf("expected a CMD of the form [shell, -c, script], got: %s", cmd)
	}
	for _, want := range []string{"trap 'supervisorctl signal USR1 apache2' USR1", "trap 'kill -TERM $child' TERM"} {
		if !strings.Contains(args[2], want) {
			t.Errorf("the start script lacks %q: %s", want, args[2])
		}
	}
	supervisord, err := os.ReadFile(filepath.Join(dir, "supervisord.conf"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(supervisord), "\ncommand=/usr/sbin/apache2 -f ") {
		t.Errorf("supervisord must start apache2 itself, not through apache2ctl, which would take the signal: %s", supervisord)
	}
}

// stubIdpMetadata serves metadata for every IdP metadata source.
func stubIdpMetadata(t *testing.T, metadata string) {
	t.Helper()
	orig := openIdpMetadata
	openIdpMetadata = func(string) (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(metadata)), nil }
	t.Cleanup(func() { openIdpMetadata = orig })
}

func testIdpMetadata(entityIDs ...string) string {
	var sb strings.Builder
	sb.WriteString(`<md:EntitiesDescriptor xmlns:md="urn:oasis:names:tc:SAML:2.0:metadata">`)
	// An SP in the same aggregate is not an IdP.
	sb.WriteString(`<md:EntityDescriptor entityID="https://sp.example.org/shibboleth"><md:SPSSODescriptor/></md:EntityDescriptor>`)
	for _, id := range entityIDs {
		sb.WriteString(`<md:EntityDescriptor entityID="` + id + `"><md:IDPSSODescriptor/></md:EntityDescriptor>`)
	}
	sb.WriteString(`</md:EntitiesDescriptor>`)
	return sb.String()
}

func TestShibbolethIdpEntityID(t *testing.T) {
	stubIdpMetadata(t, testIdpMetadata("https://idp.a/shibboleth"))
	if got := shibbolethIdpEntityID("x"); got != "https://idp.a/shibboleth" {
		t.Errorf("one IdP: got %q", got)
	}
	stubIdpMetadata(t, testIdpMetadata("https://idp.a/shibboleth", "https://idp.b/shibboleth"))
	if got := shibbolethIdpEntityID("x"); got != "" {
		t.Errorf("a federation (two IdPs) has no default IdP, got %q", got)
	}
	stubIdpMetadata(t, "<not xml")
	if got := shibbolethIdpEntityID("x"); got != "" {
		t.Errorf("unparseable metadata: got %q", got)
	}
}

// TestShibbolethMetadataSource: compose resolves a relative mount against
// proxy/, so a metadata file becomes absolute; a missing one is refused.
func TestShibbolethMetadataSource(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile("idp.xml", []byte("<x/>"), 0644); err != nil {
		t.Fatal(err)
	}
	got, err := shibbolethMetadataSource("idp.xml")
	if want, _ := filepath.Abs("idp.xml"); err != nil || got != want {
		t.Errorf("relative file: got %q, %v; want %q", got, err, want)
	}
	if _, err := shibbolethMetadataSource("missing.xml"); err == nil {
		t.Error("a missing metadata file was accepted")
	}
	if _, err := shibbolethMetadataSource("."); err == nil {
		t.Error("a folder was accepted as the metadata file")
	}
	if got, err := shibbolethMetadataSource(" https://idp.example.org/md "); err != nil || got != "https://idp.example.org/md" {
		t.Errorf("URL: got %q, %v", got, err)
	}
}

// Apache passes the browser's Host on to the ELN (ProxyPreserveHost On), as
// nginx's `proxy_set_header Host $host` does: the ELN builds its links and
// its Shibboleth sign-in's callback from it. Every vhost that proxies has
// it, with and without Shibboleth, next to X-Forwarded-Proto; mod_proxy
// adds X-Forwarded-For, -Host and -Server by itself (ProxyAddHeaders is on
// by default), so the config must not turn that off.
func TestApacheConfPreservesHost(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "a", "name"), "a-123")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "a", "accessAddress"), "https://a.example.org")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "b", "name"), "b-123")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "b", "accessAddress"), "https://b.example.org")
	for _, shibboleth := range []bool{false, true} {
		for _, ssl := range []string{"none", "self-signed"} {
			conf := GenerateApacheConf(ssl, 443, shibboleth)
			if n := strings.Count(conf, "    ProxyPreserveHost On\n"); n != 2 {
				t.Errorf("shibboleth=%t ssl=%s: %d ProxyPreserveHost On, want one per proxied vhost (2):\n%s", shibboleth, ssl, n, conf)
			}
			if n := strings.Count(conf, "RequestHeader set X-Forwarded-Proto"); n != 2 {
				t.Errorf("shibboleth=%t ssl=%s: %d X-Forwarded-Proto, want 2", shibboleth, ssl, n)
			}
			if strings.Contains(conf, "ProxyAddHeaders Off") {
				t.Errorf("shibboleth=%t ssl=%s: X-Forwarded-For/-Host are turned off", shibboleth, ssl)
			}
		}
	}
}

// A local IdP metadata file is mounted by its exact path, whatever the path
// holds (spaces, a colon, a #): the compose file stays valid and names it.
func TestApacheComposeMountsAnyMetadataPath(t *testing.T) {
	path := "/srv/my idp: metadata #1.xml"
	content := GenerateApacheCompose(80, 443, core.SSLSelfSigned, "", true, path)
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(content), &doc); err != nil {
		t.Fatalf("not YAML: %v\n%s", err, content)
	}
	if !strings.Contains(content, "source: '"+path+"'") || !strings.Contains(content, "target: /etc/shibboleth/idp-metadata.xml") {
		t.Errorf("the metadata file is not mounted by its path:\n%s", content)
	}
}

// TestApacheShibDaemonRunsUnprivileged: shibd runs as its own account after a
// root step has copied the key, which only root can read, to a file of that
// account, and it removes the socket a stopped container left behind, so that
// a restart finds the socket free.
func TestApacheShibDaemonRunsUnprivileged(t *testing.T) {
	supervisord, err := os.ReadFile(filepath.Join("..", "..", "payload", "proxy", "apache-shib", "supervisord.conf"))
	if err != nil {
		t.Fatal(err)
	}
	var command string
	for _, line := range strings.Split(string(supervisord), "\n") {
		if strings.HasPrefix(line, "command=") && strings.Contains(line, "/usr/sbin/shibd ") {
			command = line
		}
	}
	for _, want := range []string{" -u _shibd", " -g _shibd", " -f ", "-o _shibd", "/etc/shibboleth/sp-key.pem /run/shibboleth/sp-key.pem"} {
		if !strings.Contains(command, want) {
			t.Errorf("the shibd command lacks %q: %q", want, command)
		}
	}
}
