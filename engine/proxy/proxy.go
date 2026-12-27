package proxy

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/config"
)

// ErrShibbolethAirgapped: the Apache+Shibboleth proxy image is built on
// this host, and the build installs its packages with apt-get, which an
// air-gapped host can't reach.
var ErrShibbolethAirgapped = errors.New("chemOrc's own Apache with Shibboleth needs its proxy image, which chemOrc builds on this host by downloading Debian packages; that is not possible while air-gapped. Use your institution's Apache for Shibboleth instead")

// ConfigureProxy sets the reverse proxy up as want says; what the wanted
// type can't use is left out, and IdpEntityID is read from the metadata.
//   - DashboardPort (Traefik only): 0 keeps the one it has, else takes the
//     next free one.
//   - Shibboleth and what belongs to it (Apache only): ShibbolethKeyBits 0
//     keeps the stored size, else core.ShibbolethSPKeyBits; an empty
//     ShibbolethContact names nobody.
//
// certificate, only with core.SSLCustom, replaces the user's certificate in
// proxy/ssl; nil keeps the one there.
func ConfigureProxy(want ProxySettings, certificate *CustomCertificate) (err error) {
	done := core.ActionStart("proxy configure", "")
	defer func() { done(err, recover()) }()
	want.Shibboleth = want.Shibboleth && want.Type == "apache"
	if want.Shibboleth && core.Airgapped() {
		return ErrShibbolethAirgapped
	}
	// only reads the settings, so a dry run refuses what a real run refuses
	before, hadProxy := ReadProxySettings()
	if hadProxy {
		if err := CheckTypeSwitch(before.Type, want.Type); err != nil {
			return err
		}
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would configure the %s reverse proxy (http=%d https=%d ssl=%s shibboleth=%t) - no files written, nothing started.", want.Type, want.HTTPPort, want.HTTPSPort, want.SSL, want.Shibboleth)
		return nil
	}
	want.SSL = strings.ToLower(strings.TrimSpace(want.SSL))
	if want.SSL == "" {
		want.SSL = core.SSLNone
	}
	if !slices.Contains(core.ProxySSLTypes, want.SSL) {
		return fmt.Errorf("invalid sslType: %s. Must be one of: %s", want.SSL, strings.Join(core.ProxySSLTypes, ", "))
	}
	if want.Type != "nginx" && want.Type != "traefik" && want.Type != "apache" {
		return fmt.Errorf("unsupported proxy type: %s", want.Type)
	}
	if certificate != nil {
		if want.SSL != core.SSLCustom {
			return core.ToError("a certificate of your own needs the SSL type %s, not %s", core.SSLCustom, want.SSL)
		}
		if _, err := CheckCustomCertificate(*certificate); err != nil {
			return err
		}
	}
	if want.SSL == core.SSLLetsEncrypt {
		if err := CheckLetsEncrypt(want.SSLEmail); err != nil {
			return err
		}
	}
	settings := ProxySettings{
		Type: want.Type, HTTPPort: want.HTTPPort, HTTPSPort: want.HTTPSPort,
		SSL: want.SSL, SSLEmail: letsEncryptEmail(want.SSL, want.SSLEmail),
		Shibboleth: want.Shibboleth,
	}
	if want.Type == "traefik" {
		if settings.DashboardPort, err = dashboardPortFor(want.DashboardPort, want.HTTPPort, want.HTTPSPort, want.SSL); err != nil {
			return err
		}
	}
	if settings.Shibboleth {
		if settings.ShibbolethContact = strings.TrimSpace(want.ShibbolethContact); settings.ShibbolethContact != "" {
			if err := ValidateShibbolethContact(settings.ShibbolethContact); err != nil {
				return err
			}
		}
		if settings.IdpMetadata, err = shibbolethMetadataSource(want.IdpMetadata); err != nil {
			return err
		}
		settings.IdpEntityID = shibbolethIdpEntityID(settings.IdpMetadata)
		if settings.ShibbolethKeyBits, err = shibbolethKeyBits(want.ShibbolethKeyBits); err != nil {
			return err
		}
	}
	if err := checkAdminNetworks(); err != nil {
		return err
	}
	if hadProxy {
		noteRunning(before)
	}
	// a failure from here on leaves the proxy's folder as it was
	folder := snapshotProxyFolder(core.ProxyCompanion.Dir())
	signIn := core.ReadShibbolethSettings()
	written := false
	defer func() {
		if err != nil && !written {
			folder.restore()
			putSignInBack(signIn)
			// the instances' files follow the proxy as it was
			syncProxyRouting()
		}
	}()
	if certificate != nil {
		if err := installCustomCertificate(core.ProxyCompanion.Dir(), *certificate); err != nil {
			return err
		}
	}
	if err := leaveOwnApache(); err != nil {
		return err
	}
	if err := writeProxyFiles(settings); err != nil {
		return err
	}
	if settings.Type == "traefik" && settings.SSL == core.SSLLetsEncrypt && hadProxy && before.Type != settings.Type {
		carryCertificatesToTraefik(core.ProxyCompanion.Dir())
	}
	logProxyCryptoDecisions(settings)
	warnProxyHostConflicts()
	warnProxySettings(settings)
	connectRunningInstances()
	if settings.Shibboleth {
		// Compose builds a `build:` service once and reuses that image
		// on every later `up`, so without this the image would keep the
		// Debian packages of its first build forever. --pull fetches
		// the current base image, --no-cache reruns apt-get.
		proxyDir := core.ProxyCompanion.Dir()
		core.LogInfo("Building the Apache+Shibboleth proxy image (fetches the current %s and Debian's updates)...", core.ImageShibbolethBase)
		if err := core.CallVirtualizerDir(proxyDir, []string{"compose", "build", "--pull", "--no-cache", "apache"}); err != nil {
			return fmt.Errorf("failed to build the Apache+Shibboleth proxy image in %s: %w", proxyDir, err)
		}
	}
	written = true // the files stand; only the instances' addresses may fail now
	errRefresh := refreshPublicURLs()
	warnEnvPublicURLConflicts()
	pruneProxyNetworks()
	return errRefresh
}

// putSignInBack undoes leaveOwnApache, if it changed anything.
func putSignInBack(before core.ShibbolethSettings) {
	if !before.Own() || core.ReadShibbolethSettings().Own() {
		return
	}
	if err := SaveShibbolethSettings(before); err != nil {
		core.LogWarn(err, "The browsers reach your own Apache, but %s could not be told so again", core.DefaultConfigFilepath)
		return
	}
	if err := WriteOwnApacheFiles(); err != nil {
		core.LogWarn(err, "Could not write the files for your Apache again")
	}
}

// writeProxyFiles writes the proxy's files for settings and the current
// instances: its compose file (which also records settings, see
// proxySettingsKey), the web server's configuration, the routed instances'
// networks with the proxy, and their routing in their compose.orc.yml
// (syncProxyRouting).
// Certificates are only generated when missing, so running it again for
// unchanged instances rewrites the same content (RefreshProxy relies on that).
func writeProxyFiles(settings ProxySettings) error {
	proxyDir := core.ProxyCompanion.Dir()
	if err := os.MkdirAll(proxyDir, 0755); err != nil {
		return err
	}
	restart := retireRenamedProxy(proxyDir)
	logsDir := filepath.Join(proxyDir, core.ProxyLogFolder)
	if err := os.MkdirAll(logsDir, 0755); err != nil {
		return err
	}
	var err error
	switch settings.Type {
	case "nginx":
		err = writeNginxFiles(proxyDir, settings)
	case "traefik":
		err = writeTraefikFiles(proxyDir, settings)
	case "apache":
		err = writeApacheFiles(proxyDir, settings)
	default:
		err = fmt.Errorf("unsupported proxy type: %s", settings.Type)
	}
	if err != nil {
		return err
	}

	// The networks the proxy's compose file names must exist before its
	// `up`; each routed instance's compose.orc.yml joins its eln to its own
	// (and carries Traefik's labels for Traefik).
	ensureProxyNetworks()
	syncProxyRouting()
	syncStatePages()
	if restart {
		if err := core.CallVirtualizerDir(proxyDir, []string{"compose", "up", "-d", "--remove-orphans"}); err != nil {
			core.LogWarn(err, "Could not start the reverse proxy under its new name %s; run `%s system plugins proxy start`", ProxyProjectName(), core.NameCLI)
		} else {
			core.LogInfo("Started the reverse proxy under its new name %s.", ProxyProjectName())
		}
	}
	return nil
}

// httpsPortSuffix is ":<port>" for an HTTPS port other than 443, for the
// HTTP→HTTPS redirects: without it they sent visitors to port 443.
func httpsPortSuffix(httpsPort int) string {
	if httpsPort <= 0 || httpsPort == 443 {
		return ""
	}
	return fmt.Sprintf(":%d", httpsPort)
}

// RefreshProxy makes the configured proxy's files again for the instances
// there are now, so instances added, removed or given another address are
// routed without configuring the proxy again. The CLI and the dashboard
// call it after every action that may change chem_orc.yml. When something
// changed and the proxy is running, it applies the change: `compose up -d`
// (certbot's host list is in the compose file), then restarts the web
// server if its configuration changed (nginx and Apache read it at start).
// Failures are logged, not returned: the action itself has succeeded.
func RefreshProxy() {
	if core.DryRun() {
		return
	}
	if err := WriteOwnApacheFiles(); err != nil {
		core.LogWarn(err, "Could not update the Shibboleth files for your Apache")
	}
	settings, ok := ReadProxySettings()
	if !ok {
		return
	}
	// last, after the proxy's `up` has left the networks it no longer names
	defer pruneProxyNetworks()
	before := proxyFilesSnapshot()
	if err := writeProxyFiles(settings); err != nil {
		core.LogWarn(err, "Could not update the reverse proxy's configuration for the current instances")
		return
	}
	after := proxyFilesSnapshot()
	changed := false
	webChanged := false
	for path, content := range after {
		if before[path] != content {
			changed = true
			webChanged = webChanged || proxyWebServerFiles[filepath.Base(path)]
		}
	}
	for path := range before {
		if _, ok := after[path]; !ok {
			changed = true
		}
	}
	if !changed {
		return
	}
	core.LogInfo("Updated the reverse proxy's configuration for the current instances.")
	warnProxyHostConflicts()
	warnProxySettings(settings)
	warnEnvPublicURLConflicts()
	connectRunningInstances()
	if status, _ := ProxyStatus(); status != "Running" {
		return
	}
	proxyDir := core.ProxyCompanion.Dir()
	if err := core.CallVirtualizerDir(proxyDir, []string{"compose", "up", "-d", "--remove-orphans"}); err != nil {
		core.LogWarn(err, "Could not apply the reverse proxy's new configuration; run `%s system plugins proxy start`", core.NameCLI)
		return
	}
	if webChanged {
		if err := restartWebServer(proxyDir, settings); err != nil {
			core.LogWarn(err, "Could not restart the reverse proxy to apply its new configuration; run `%s system plugins proxy stop` and `start`", core.NameCLI)
			return
		}
		noteWebFilesLoaded()
		core.LogInfo("Restarted the reverse proxy to apply its new configuration.")
	}
}

// proxyWebServerFiles are the web server configuration files nginx and
// Apache read at start, pages.conf behind Traefik (which follows the
// instances' labels by itself).
var proxyWebServerFiles = map[string]bool{"nginx.conf": true, "httpd.conf": true, "pages.conf": true, "shibboleth2.xml": true, "cert.pem": true}

// proxyFilesSnapshot reads the files writeProxyFiles makes from the
// instances, by path.
func proxyFilesSnapshot() map[string]string {
	paths := []string{core.ProxyCompanion.ComposePath()}
	for file := range proxyWebServerFiles {
		paths = append(paths, core.JoinPath(core.ProxyCompanion.Dir(), file))
	}
	paths = append(paths, filepath.Join(core.ProxyCompanion.Dir(), "ssl", "cert.pem"))
	snapshot := map[string]string{}
	for _, path := range paths {
		if data, err := os.ReadFile(path); err == nil {
			snapshot[path] = string(data)
		}
	}
	return snapshot
}

// ProxyConfigured reports whether a reverse proxy has been set up (its
// compose file exists).
func ProxyConfigured() bool {
	_, err := os.Stat(core.ProxyCompanion.ComposePath())
	return err == nil
}

// DetectProxyType reports which proxy type is currently configured ("nginx",
// "traefik" or "apache"), read from the services of the compose file, so that
// it also works for one without recorded settings. Returns an error if the
// proxy isn't configured at all, or its compose file has none of them.
func DetectProxyType() (string, error) {
	composeFile := core.ProxyCompanion.ComposePath()
	data, err := os.ReadFile(composeFile)
	if err != nil {
		return "", fmt.Errorf("proxy is not configured: %w", err)
	}
	content := string(data)
	switch {
	case strings.Contains(content, "\n  nginx:\n"):
		return "nginx", nil
	case strings.Contains(content, "\n  traefik:\n"):
		return "traefik", nil
	case strings.Contains(content, "\n  apache:\n"):
		return "apache", nil
	default:
		return "", fmt.Errorf("could not determine the configured proxy type")
	}
}

// ProxyComposeContent returns the raw bytes of the proxy's compose file, or
// nil if it hasn't been configured yet. Mirrors webtool.Tool.ComposeContent's
// role: used to detect whether a `configure` run actually changed anything,
// since the compose file itself is the only record of the last settings.
func ProxyComposeContent() []byte {
	composeFile := core.ProxyCompanion.ComposePath()
	data, err := os.ReadFile(composeFile)
	if err != nil {
		return nil
	}
	return data
}

// readEmbeddedProxyFile reads a static (parameter-free) proxy scaffolding
// file from the embedded payload/proxy/ tree (see main.go's go:embed). These
// are checked-in, valid, standalone files — a Dockerfile, a supervisord.conf,
// an attribute map — not templates: nothing here varies
// per-instance or per-config, unlike GenerateNginxConf/GenerateApacheConf/
// the *Compose generators, which genuinely need Go control flow (per-instance
// loops, SSL-type branching) and so stay as string builders. Returns "" if
// the embedded FS is unavailable, which only happens inside this package's
// own tests (see DefaultConfigsFS's doc comment) — never in a real build.
func readEmbeddedProxyFile(path string) string {
	if config.DefaultConfigsFS == nil {
		return ""
	}
	b, err := fs.ReadFile(config.DefaultConfigsFS, path)
	if err != nil {
		return ""
	}
	return string(b)
}

// ProxyProjectName names the proxy's compose project, its containers and
// the prefix of its instance networks (proxyNetworkName):
// ProxyProjectPrefix plus the first InstallationProxyIDChars characters of
// the installation's id. A fixed name ("proxy", "proxy-nginx") made two
// chemOrc work folders on one host share, and fight over, one proxy; the
// id keeps each installation's proxy its own, the same on every run and
// when the work folder moves. Without an installation key (which every run
// that may write chem_orc.yml makes) it is the prefix alone: such a run only
// looks, and nothing exists under that name.
func ProxyProjectName() string {
	if id := core.InstallationID(); len(id) >= core.InstallationProxyIDChars {
		return core.ProxyProjectPrefix + "-" + id[:core.InstallationProxyIDChars]
	}
	return core.ProxyProjectPrefix
}

// proxyContainerName is the fixed container name of one proxy service
// (nginx, apache, traefik, certbot); the certbot container signals the web
// server by this name.
func proxyContainerName(service string) string {
	return ProxyProjectName() + "-" + service
}

// proxyComposeHeader starts every generated proxy compose file: the
// per-work-folder project name, the public scheme and port, then the
// services key. sslType has been validated by ConfigureProxy.
func proxyComposeHeader(sslType string, httpPort, httpsPort int) string {
	scheme, port := "http", httpPort
	if core.ProxyHTTPS(sslType) {
		scheme, port = "https", httpsPort
	}
	return fmt.Sprintf("name: %s\n%s:\n  scheme: %s\n  port: %d\nservices:\n", ProxyProjectName(), core.ProxyPublicKey, scheme, port)
}

// managedLabelLines are the label lines every proxy service carries after
// its component label: chemOrc's marker (Dozzle's filter) and the
// installation's label.
func managedLabelLines() string {
	lines := "      - " + core.ManagedLabel + "\n"
	if label := core.InstallationLabelValue(); label != "" {
		lines += "      - " + label + "\n"
	}
	return lines
}

func sanitizeDomain(d string) string {
	var clean []rune
	for _, r := range d {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' {
			clean = append(clean, r)
		}
	}
	return string(clean)
}

func sanitizeEmail(e string) string {
	var clean []rune
	for _, r := range e {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || strings.ContainsRune("-_@+%", r) {
			clean = append(clean, r)
		}
	}
	return string(clean)
}
