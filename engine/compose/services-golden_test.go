package compose

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/cryptotest"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/rs/zerolog"
	"github.com/spf13/viper"
)

// What WriteOverrideCompose writes, logs, asks Docker and leaves on disk for
// many settings, alone and combined: one file per case in
// testdata/override/, written anew with -update-golden.
//
// The instance is "g" (folder g-1) with testdata/override/compose.yml unless
// the case brings its own (that file is a copy kept still, so that a new
// release's compose.yml leaves the golden files alone); new secrets come
// from a seeded random source.

// orcCase is one setting of the instance and of the call.
type orcCase struct {
	name string
	// compose is compose.yml, "" for testdata/override/compose.yml;
	// noCompose leaves it out.
	compose   string
	noCompose bool
	// orc is the compose.orc.yml found (none when ""), admin the admin's
	// compose.override.yml.
	orc, admin string
	// details of the call; nil for the name and the access address.
	details map[string]string
	// set changes the configuration and the folder before the call.
	set []func(t *testing.T, dir string)
	// then changes them again and calls once more: the golden file holds
	// the second call.
	then []func(t *testing.T, dir string)
	// route is what chemOrc's proxy says, routeErr its failure; noRouter
	// leaves core.ProxyRouteFor unset.
	route    *core.ProxyRoute
	routeErr error
	noRouter bool
	// onRoute runs while the proxy is asked.
	onRoute func()
	// volumes answers `volume inspect` by volume name; any other volume
	// does not exist. An answer starting with "Error" comes with a failure.
	volumes map[string]string
}

func withService(service string, m core.ServiceModel) func(*testing.T, string) {
	return func(*testing.T, string) { core.SetServiceModel("g", service, m) }
}

func off(services ...string) func(*testing.T, string) {
	return func(*testing.T, string) {
		for _, s := range services {
			core.SetServiceModel("g", s, core.ServiceModel{Enabled: false})
		}
	}
}

func on(services ...string) func(*testing.T, string) {
	return func(*testing.T, string) {
		for _, s := range services {
			core.SetServiceModel("g", s, core.ServiceModel{Enabled: true})
		}
	}
}

func conf(key string, value any) func(*testing.T, string) {
	return func(*testing.T, string) { core.Conf.Set(key, value) }
}

func perLink(*testing.T, string) { core.SetInstanceNetworks("g", core.NetworksPerLink) }
func shared(*testing.T, string)  { core.SetInstanceNetworks("g", core.NetworksShared) }
func minimal(*testing.T, string) { core.SetInstancePrivileges("g", core.PrivilegesMinimal) }
func standard(*testing.T, string) {
	core.SetInstancePrivileges("g", core.PrivilegesStandard)
}
func dryRun(*testing.T, string) { core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true) }

func installation(t *testing.T, _ string) {
	t.Helper()
	seed := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, core.SignatureSeedBytes))
	if err := core.SetInstallation(core.InstallationKey{Alg: core.InstallationKeyAlg, Seed: seed}, nil); err != nil {
		t.Fatal(err)
	}
}

var (
	publicAddress = conf(core.JoinKey(core.InstancesWord, "g", "accessAddress"), "https://eln.example.org")
	noProxy       = conf(core.JoinKey(core.InstancesWord, "g", core.NoProxyKey), true)
)

// proxyServes writes the proxy's compose file with the public scheme and
// port it serves.
func proxyServes(scheme, port string) func(*testing.T, string) {
	return func(t *testing.T, _ string) {
		t.Helper()
		writeFixture(t, core.ProxyCompanion.ComposePath(), core.ProxyPublicKey+":\n  scheme: "+scheme+"\n  port: "+port+"\n")
	}
}

func ownApache(elsewhere bool) func(*testing.T, string) {
	return func(*testing.T, string) {
		core.SetShibbolethSettings(core.ShibbolethSettings{Apache: core.ShibbolethApacheOwn, Elsewhere: elsewhere})
	}
}

func chosenFolder(kind string) func(*testing.T, string) {
	return func(*testing.T, string) { core.Conf.Set(core.BackupFolderKey("g", kind), "/mnt/backups/"+kind) }
}

func writeFixture(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// mode sets the mode of a file of the instance folder.
func mode(name string, m os.FileMode) func(*testing.T, string) {
	return func(t *testing.T, dir string) {
		t.Helper()
		if err := os.Chmod(filepath.Join(dir, name), m); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(filepath.Join(dir, name), 0o700) })
	}
}

func folderAt(name string) func(*testing.T, string) {
	return func(t *testing.T, dir string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(dir, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
}

// richOrc is a compose.orc.yml with everything an earlier write, an older
// chemOrc or a hand could have left.
const richOrc = `# written by hand
name: old-name
include:
  - compose.db.yml
x-mine: kept
services:
  executor:
    image: old:executor
  eln:
    environment:
      - SECRET_KEY_BASE=kept-secret=with-equals
      - OTP_SECRET_KEY=kept-otp
      - PUBLIC_URL=https://kept.example.org
      - NOVALUE
    labels:
      - stale=1
    ports: !override
      - "127.0.0.1:9:9"
    networks:
      chemorc-proxy:
        aliases:
          - old
    image: old:eln
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]
    depends_on: !override
      - db
    mem_limit: 2g
  worker:
    depends_on: !override
      - db
  converter:
    environment:
      - SECRET_KEY=kept-converter
  db:
    image: old:db
    environment:
      - MINE=1
    cap_add: [CHOWN]
  dbupgrade:
    image: old:dbupgrade
  pdftext: !reset null
  indigo_service: !override null
  ketchersvc:
    network_mode: none
    networks:
      link-old: {}
    depends_on:
      - eln
networks:
  chemorc-proxy:
    name: old-proxy
    external: true
  link-old:
    internal: true
  egress-old: {}
  mine: {}
volumes:
  chemotion_app:
    name: stale
    driver: local
  gone:
    name: g-1_gone
`

const portsCompose = `services:
  eln:
    image: complat/chemotion:eln-4.0.2
    ports:
      - 4100:4000
      - "0.0.0.0:4101:4001/udp"
      - "[::]:4103:4003"
      - "10.0.0.5:4102:4002"
  db:
    image: postgres
`

const volumesCompose = `services:
  db:
    image: postgres
    networks:
      - chemotion
  other:
    image: mine
    depends_on:
      db:
        condition: service_healthy
volumes:
  named:
    name: chemotion_named
  unnamed: {}
  empty:
  spectra:
  scalar: x
  prefixed:
    name: g-1_prefixed
`

const imagesPins = `schema: 1
releases:
  "4.0.2":
    services:
      dbupgrade:
        image: complat/chemotion:dbupgrade-4.0.1
      db:
        image: complat/chemotion:db-4.0.1
      eln:
        image: complat/chemotion:eln-4.0.2
        alternatives: [{image: c:eln-pin}]
      worker:
        image: complat/chemotion:eln-4.0.2
        alternatives: [{image: c:eln-pin}]
      spectra:
        image: complat/chemotion:spectra-4.0.1
        alternatives: [{image: c:spectra-pin}]
      ketchersvc:
        image: complat/chemotion:ketchersvc-4.0.1
        known_bad: [{image: complat/chemotion:ketchersvc-4.0.1, replacement: c:ketchersvc-good, reason: renders blank}]
`

const knownBadData = `schema: 1
releases:
  "4.0.2":
    services:
      dbupgrade:
        image: complat/chemotion:dbupgrade-4.0.1
        known_bad: [{image: complat/chemotion:dbupgrade-4.0.1, replacement: c:dbupgrade-good, reason: skips maintenance}]
      eln:
        image: complat/chemotion:eln-4.0.2
`

func matrix(content string) func(*testing.T, string) {
	return func(t *testing.T, _ string) { setTestMatrix(t, content) }
}

func orcCases() []orcCase {
	route := &core.ProxyRoute{Labels: []string{"traefik.enable=true", "traefik.http.routers.g.rule=Host(`eln.example.org`)"}, NetworkName: "chemorc-proxy-g-1", Alias: "g-1-eln"}
	bare := &core.ProxyRoute{NetworkName: "chemorc-proxy-g-1", Alias: "g-1-eln"}
	type set = []func(*testing.T, string)
	address := func(a string) map[string]string { return map[string]string{"name": "g-1", "accessAddress": a} }
	secrets := map[string]string{"name": "g-1", "accessAddress": "http://localhost:4000",
		"secret_key_base": "given-secret", "otp_secret_key": "given-otp", "converter_secret": "given-converter"}
	volumes := map[string]string{
		"g-1_chemotion_app":     "|\n",
		"g-1_chemotion_data":    "g-1|abc123|true\n",
		"g-1_chemotion_db":      "|abc123\n",
		"g-1_chemotion_spectra": "Error: Cannot connect to the Docker daemon",
	}
	return []orcCase{
		{name: "default"},
		{name: "given-secrets", details: secrets},
		{name: "rewrite-unchanged", then: set{}},
		{name: "existing", orc: richOrc},
		{name: "existing-over-details", orc: richOrc, details: secrets},
		{name: "existing-address-kept", orc: richOrc, details: map[string]string{"name": "g-1"}},
		{name: "existing-empty", orc: "# nothing\n"},
		{name: "existing-no-bytes", set: set{func(t *testing.T, dir string) {
			t.Helper()
			writeFixture(t, filepath.Join(dir, core.OrcComposeFilename), "")
		}}},
		{name: "existing-empty-mapping", orc: "{}\n"},
		{name: "existing-list", orc: "- services\n"},
		{name: "existing-unreadable", orc: "services: [\n"},
		{name: "existing-unreadable-given-secrets", orc: "services: [\n", details: secrets},
		{name: "existing-scalar", orc: "null\n"},
		{name: "existing-services-list", orc: "services:\n  - eln\n"},
		{name: "existing-mode", orc: richOrc, set: set{mode(core.OrcComposeFilename, 0o644)}},
		{name: "details-without-name", details: map[string]string{}},
		{name: "admin-file", admin: "services:\n  eln:\n    labels:\n      - mine=1\n"},

		{name: "address-from-config", details: map[string]string{"name": "g-1"}, set: set{publicAddress}},
		{name: "address-public", details: address("https://eln.example.org")},
		{name: "address-not-a-url", details: address("localhost")},
		{name: "public-behind-proxy", details: address("http://eln.example.org:4000"), set: set{proxyServes("https", "443")}},
		{name: "public-behind-proxy-port", details: address("http://eln.example.org:4000"), set: set{proxyServes("http", "8080")}},
		{name: "public-behind-proxy-no-proxy", details: address("http://eln.example.org:4000"), set: set{proxyServes("https", "443"), noProxy}},
		{name: "localhost-behind-proxy", set: set{proxyServes("https", "443")}},

		{name: "route", route: route, details: address("https://eln.example.org")},
		{name: "route-without-labels", route: bare},
		{name: "route-error", route: nil, routeErr: errors.New("proxy is broken")},
		{name: "route-no-router", noRouter: true},
		{name: "route-gone", route: nil, orc: richOrc},
		{name: "route-replaces-existing", route: route, orc: richOrc},
		{name: "apache-own", details: address("https://eln.example.org"), set: set{ownApache(false)}},
		{name: "apache-elsewhere", details: address("https://eln.example.org"), set: set{ownApache(true)}},
		{name: "apache-own-localhost", set: set{ownApache(false)}},
		{name: "apache-own-and-route", route: route, details: address("https://eln.example.org"), set: set{ownApache(false)}},
		{name: "ports-forms-route", compose: portsCompose, route: bare},
		{name: "ports-forms-no-route", compose: portsCompose},
		{name: "ports-long-route", compose: "services:\n  eln:\n    image: x\n    ports:\n      - target: 4000\n        published: 4100\n", route: bare},
		{name: "ports-unreadable-route", compose: "services:\n  eln:\n    image: x\n    ports:\n      - \"4000\"\n", route: bare},
		{name: "ports-none-route", compose: "services:\n  eln:\n    image: x\n", route: bare},

		{name: "off-spectra", set: set{off("spectra", "msconvert")}},
		{name: "off-msconvert", set: set{off("msconvert")}},
		{name: "off-converter", set: set{off("converter")}},
		{name: "off-all-optional", set: set{off("spectra", "msconvert", "converter", "ketchersvc", "pdftext", "indigo_service")}},
		{name: "off-core", set: set{off("eln", "worker", "db", "dbupgrade")}},
		{name: "off-kept-without-model", orc: "services:\n  spectra: !reset null\n  eln: !override null\n  worker: !reset null\n"},
		{name: "on-again", set: set{off("spectra", "msconvert", "converter")}, then: set{on("spectra", "msconvert", "converter")}},
		{name: "off-converter-existing-secret", orc: richOrc, set: set{off("converter")}},
		{name: "off-existing", orc: richOrc, set: set{on("pdftext", "indigo_service"), off("spectra", "msconvert", "ketchersvc")}},
		{name: "off-route", route: route, set: set{off("spectra", "msconvert")}},
		{name: "models-unreadable", orc: richOrc, set: set{off("converter")}, onRoute: func() {
			if core.Conf.IsSet(core.JoinKey(core.InstancesWord, "g", "services")) {
				core.Conf.Set(core.JoinKey(core.InstancesWord, "g", "services"), "broken")
			}
		}},

		{name: "minimal", set: set{minimal}},
		{name: "minimal-off", set: set{minimal, off("spectra", "msconvert", "converter")}},
		{name: "minimal-route", route: route, set: set{minimal}},
		{name: "minimal-per-link", set: set{minimal, perLink}},
		{name: "minimal-unchanged", set: set{minimal}, then: set{}},
		{name: "minimal-to-standard", set: set{minimal}, then: set{standard}},
		{name: "standard-recorded", set: set{standard}, orc: richOrc},

		{name: "per-link", set: set{perLink}},
		{name: "per-link-route", route: route, set: set{perLink}},
		{name: "per-link-off", set: set{perLink, off("spectra", "msconvert", "ketchersvc")}},
		{name: "per-link-existing", orc: richOrc, set: set{perLink}},
		{name: "per-link-unknown-service", compose: volumesCompose, set: set{perLink}},
		{name: "per-link-admin-clash", set: set{perLink}, admin: "networks: !override {}\nservices:\n  eln:\n    networks: !reset []\n  db:\n    networks:\n      - chemotion\n  worker:\n    network_mode: host\n"},
		{name: "per-link-installation", set: set{perLink, installation}},
		{name: "per-link-to-shared", route: route, set: set{perLink}, then: set{shared}},
		{name: "shared-recorded", orc: richOrc, set: set{shared}},

		{name: "folder-snapshot", set: set{chosenFolder(core.BackupKindSnapshot)}},
		{name: "folder-archive", set: set{chosenFolder(core.BackupKindArchive)}},
		{name: "folder-both-off-worker-route", route: route, set: set{chosenFolder(core.BackupKindSnapshot), chosenFolder(core.BackupKindArchive)}},

		{name: "pins", set: set{matrix(imagesPins), withService("eln", core.ServiceModel{Enabled: true, Image: "c:eln-pin"}), withService("worker", core.ServiceModel{Enabled: true, Image: "c:eln-pin"}), withService("spectra", core.ServiceModel{Enabled: true, Image: "c:spectra-pin"})}},
		{name: "pins-off", set: set{matrix(imagesPins), withService("spectra", core.ServiceModel{Enabled: false, Image: "c:spectra-pin"})}},
		{name: "pins-refused-unsupported", set: set{matrix(imagesPins), withService("eln", core.ServiceModel{Enabled: true, Image: "c:eln-pin"}), withService("converter", core.ServiceModel{Enabled: true, Image: "c:mine", Unsupported: true})}},
		{name: "pins-removed", set: set{matrix(imagesPins), withService("spectra", core.ServiceModel{Enabled: true, Image: "c:spectra-pin"})}, then: set{on("spectra")}},
		{name: "pins-per-link-minimal", set: set{matrix(imagesPins), perLink, minimal, withService("eln", core.ServiceModel{Enabled: true, Image: "c:eln-pin"}), withService("worker", core.ServiceModel{Enabled: true, Image: "c:eln-pin"})}},
		{name: "known-bad-data", set: set{matrix(knownBadData)}},
		{name: "known-bad-data-gone", set: set{matrix(knownBadData)}, then: set{matrix(imagesPins)}},

		{name: "installation", set: set{installation}},
		{name: "installation-volumes-exist", set: set{installation}, volumes: volumes},
		{name: "volumes-exist", volumes: volumes},
		{name: "volumes-forms", compose: volumesCompose},
		{name: "volumes-forms-installation-minimal-off", compose: volumesCompose, set: set{installation, minimal, off("other")}},

		{name: "compose-depends-off", compose: "services:\n  eln:\n    image: x\n    depends_on: [spectra]\n  worker:\n    image: x\n    depends_on:\n      spectra:\n        condition: service_started\n  spectra:\n    image: y\n  scalar:\n", set: set{off("spectra", "worker")}},
		{name: "compose-depends-all-off", compose: "services:\n  eln:\n    image: x\n    depends_on: [spectra]\n  worker:\n    image: x\n    depends_on:\n      spectra:\n        condition: service_started\n  spectra:\n    image: y\n", set: set{off("spectra")}},
		{name: "compose-no-services", compose: "volumes:\n  a:\n    name: a\n", orc: richOrc, set: set{minimal, perLink}},
		{name: "compose-services-list", compose: "services:\n  - eln\n", orc: richOrc},

		{name: "dry-run", set: set{dryRun}},
		{name: "dry-run-existing", orc: richOrc, set: set{dryRun, minimal, perLink}, volumes: volumes},

		{name: "error-no-compose", noCompose: true, orc: richOrc},
		{name: "error-compose-invalid", compose: "services: [\n", orc: richOrc},
		{name: "error-compose-empty", compose: "\n", orc: richOrc},
		{name: "error-layout", orc: richOrc, set: set{folderAt(core.InstanceEnvFilename)}},
		{name: "error-orc-is-a-folder", set: set{folderAt(core.OrcComposeFilename)}},
		{name: "error-not-writable", orc: richOrc, then: set{mode("", 0o500)}},
	}
}

func allSettings() (all string) {
	core.Conf.WithReadLock(func(v *viper.Viper) { all = fmt.Sprintf("%v", v.AllSettings()) })
	return all
}

// runOrcCase calls WriteOverrideCompose as tc says and returns what there
// is to see of it.
func runOrcCase(t *testing.T, tc orcCase, payload string) []byte {
	t.Helper()
	coretest.CoreTestFixture(t)
	t.Chdir(core.WorkDir)
	core.WorkDir = "."
	cryptotest.SetGlobalRandom(t, 1)
	setTestMatrix(t, "schema: 1\nreleases:\n  \"4.0.2\":\n    services:\n      eln:\n        image: complat/chemotion:eln-4.0.2\n")

	var docker []string
	origExec, origDir, origVirt, origVirtDir := core.ExecCommand, core.ExecCommandDir, core.CallVirtualizer, core.CallVirtualizerDir
	t.Cleanup(func() {
		core.ExecCommand, core.ExecCommandDir, core.CallVirtualizer, core.CallVirtualizerDir = origExec, origDir, origVirt, origVirtDir
	})
	core.ExecCommand = func(_ io.Reader, name string, args ...string) ([]byte, error) {
		docker = append(docker, name+" "+strings.Join(args, " "))
		if len(args) > 2 && args[0] == "volume" && args[1] == "inspect" {
			answer, ok := tc.volumes[args[2]]
			if !ok {
				answer = "Error: No such volume"
			}
			if strings.HasPrefix(answer, "Error") {
				return []byte(answer), coretest.ErrStubFailed
			}
			return []byte(answer), nil
		}
		t.Errorf("unexpected command: %s %v", name, args)
		return nil, coretest.ErrStubFailed
	}
	core.ExecCommandDir = func(_ string, _ io.Reader, name string, args ...string) ([]byte, error) {
		t.Errorf("unexpected command: %s %v", name, args)
		return nil, coretest.ErrStubFailed
	}
	core.CallVirtualizer = func(args []string) error {
		t.Errorf("unexpected docker call: %v", args)
		return coretest.ErrStubFailed
	}
	core.CallVirtualizerDir = func(_ string, args []string) error {
		t.Errorf("unexpected docker call: %v", args)
		return coretest.ErrStubFailed
	}
	origRoute := core.ProxyRouteFor
	t.Cleanup(func() { core.ProxyRouteFor = origRoute })
	core.ProxyRouteFor = func(givenName string) (*core.ProxyRoute, error) {
		if givenName != "g" {
			t.Errorf("route asked for %q", givenName)
		}
		if tc.onRoute != nil {
			tc.onRoute()
		}
		return tc.route, tc.routeErr
	}
	if tc.noRouter {
		core.ProxyRouteFor = nil
	}

	core.Conf.Set(core.JoinKey(core.InstancesWord, "g", "name"), "g-1")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "g", "accessAddress"), "http://localhost:4000")
	dir := core.WorkPath(core.InstancesWord, "g-1")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if !tc.noCompose {
		compose := tc.compose
		if compose == "" {
			compose = payload
		}
		writeFixture(t, filepath.Join(dir, core.ComposeFilename), compose)
	}
	if tc.orc != "" {
		writeFixture(t, filepath.Join(dir, core.OrcComposeFilename), tc.orc)
	}
	if tc.admin != "" {
		writeFixture(t, filepath.Join(dir, core.AdminComposeFilename), tc.admin)
	}
	for _, f := range tc.set {
		f(t, dir)
	}
	details := tc.details
	if details == nil {
		details = map[string]string{"name": "g-1", "accessAddress": "http://localhost:4000"}
	}
	given := fmt.Sprintf("%q", details)
	if tc.then != nil {
		if err := WriteOverrideCompose("g", details); err != nil {
			t.Fatal(err)
		}
		for _, f := range tc.then {
			f(t, dir)
		}
		docker = nil
	}

	orcPath := filepath.Join(dir, core.OrcComposeFilename)
	before, _ := os.ReadFile(orcPath)
	config := allSettings()
	logged, notified := coretest.CaptureLog(t)
	err := WriteOverrideCompose("g", details)
	if now := fmt.Sprintf("%q", details); now != given {
		t.Errorf("details changed: %s", now)
	}
	// onRoute is the only thing that changes the configuration.
	if now := allSettings(); tc.onRoute == nil && now != config {
		t.Errorf("the configuration changed:\n%s\n%s", config, now)
	}

	var out bytes.Buffer
	section := func(name string) { fmt.Fprintf(&out, "=== %s\n", name) }
	section("error")
	if err != nil {
		fmt.Fprintln(&out, err.Error())
		if after, _ := os.ReadFile(orcPath); !bytes.Equal(before, after) {
			t.Errorf("a failed call changed %s:\n%s", core.OrcComposeFilename, after)
		}
	}
	section("files")
	for _, name := range []string{core.OrcComposeFilename, core.AdminComposeFilename, core.InstanceEnvFilename, "shared/log"} {
		info, errStat := os.Stat(filepath.Join(dir, name))
		switch {
		case errors.Is(errStat, fs.ErrNotExist):
			fmt.Fprintf(&out, "%s: none\n", name)
		case errStat != nil:
			t.Fatal(errStat)
		default:
			fmt.Fprintf(&out, "%s: %v\n", name, info.Mode())
		}
	}
	if tc.admin != "" {
		if content, _ := os.ReadFile(filepath.Join(dir, core.AdminComposeFilename)); string(content) != tc.admin {
			t.Errorf("the admin's file changed:\n%s", content)
		}
	}
	section("commands")
	for _, call := range docker {
		fmt.Fprintln(&out, call)
	}
	section("log")
	for _, line := range coretest.LogLines(t, logged) {
		delete(line, zerolog.TimestampFieldName)
		text, errJSON := json.Marshal(line)
		if errJSON != nil {
			t.Fatal(errJSON)
		}
		fmt.Fprintln(&out, string(text))
	}
	section("shown")
	for _, line := range *notified {
		fmt.Fprintln(&out, line)
	}
	section(core.OrcComposeFilename)
	after, _ := os.ReadFile(orcPath)
	out.Write(after)
	return out.Bytes()
}

func TestOrcFilePerSetting(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the golden files hold Unix paths and file modes")
	}
	payload, err := os.ReadFile("testdata/override/compose.yml")
	if err != nil {
		t.Fatal(err)
	}
	cases := orcCases()
	var names []string
	for _, tc := range cases {
		if slices.Contains(names, tc.name) {
			t.Fatalf("two cases are named %s", tc.name)
		}
		names = append(names, tc.name)
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "error-not-writable" && os.Geteuid() == 0 {
				t.Skip("root writes into any folder")
			}
			var got []byte
			t.Run("call", func(t *testing.T) { got = runOrcCase(t, tc, string(payload)) })
			checkGolden(t, "override/"+tc.name+".golden", got)
		})
	}
	// no golden file without its case
	files, err := filepath.Glob("testdata/override/*.golden")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if name := strings.TrimSuffix(filepath.Base(f), ".golden"); !slices.Contains(names, name) {
			t.Errorf("%s has no case", f)
		}
	}
}
