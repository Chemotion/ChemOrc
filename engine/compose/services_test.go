package compose

import (
	"errors"
	"io"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"go.yaml.in/yaml/v3"
)

func TestSplitAndOverrideYaml(t *testing.T) {
	// Setup test directories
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

	instName := "testyaml"
	core.Conf.Set(core.JoinKey(core.InstancesWord, instName, "name"), "testyaml-123")
	core.Conf.Set(core.JoinKey(core.InstancesWord, instName, "accessAddress"), "http://localhost:4000")

	instDir := core.WorkPath(core.InstancesWord, "testyaml-123")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatalf("failed to create temp instDir: %v", err)
	}

	// 1. Write mock compose.yml
	mockCompose := []byte(`version: '3.9'
services:
  db:
    image: postgres:15
    volumes:
      - db_data:/var/lib/postgresql/data
  eln:
    image: complat/chemotion:eln-4.0.2
    volumes:
      - eln_data:/chemotion/app
volumes:
  db_data:
  eln_data:
`)
	if err := core.WriteFileDefault(core.JoinPath(instDir, core.ComposeFilename), mockCompose); err != nil {
		t.Fatalf("failed to write compose.yml: %v", err)
	}

	// 2. Test WriteOverrideCompose (new instance setup)
	details := map[string]string{
		"name":          "testyaml-123",
		"accessAddress": "http://localhost:4000",
	}
	if err := WriteOverrideCompose(instName, details); err != nil {
		t.Fatalf("WriteOverrideCompose failed: %v", err)
	}

	overridePath := core.JoinPath(instDir, core.OrcComposeFilename)
	if exists, _ := core.PathExists(overridePath); !exists {
		t.Fatalf("Expected %s to exist", core.OrcComposeFilename)
	}

	// Read override content and check structure
	doc, err := core.ReadYamlNode(overridePath)
	if err != nil {
		t.Fatalf("failed to read override: %v", err)
	}
	root := doc.Content[0]

	// Verify include block is deleted or does not exist
	includeNode := core.FindMapValue(root, "include")
	if includeNode != nil {
		t.Errorf("Expected include section to be absent from override compose")
	}

	// 3. Test Preserving tag !override null and deleting legacy include
	// Write manual edits including a legacy include block to compose.orc.yml
	editedOverride := []byte(`name: testyaml-123
include:
  - compose.db.yml
services:
  eln: !override null
`)
	if err := core.WriteFileDefault(overridePath, editedOverride); err != nil {
		t.Fatalf("failed to write edited override: %v", err)
	}

	// Re-run WriteOverrideCompose (simulating upgrade or config rewrite)
	if err := WriteOverrideCompose(instName, details); err != nil {
		t.Fatalf("WriteOverrideCompose on edited file failed: %v", err)
	}

	// Read again and confirm edits are preserved and include block is removed
	doc, err = core.ReadYamlNode(overridePath)
	if err != nil {
		t.Fatalf("failed to read override after write: %v", err)
	}
	root = doc.Content[0]

	// Check include block (should be deleted)
	includeNode = core.FindMapValue(root, "include")
	if includeNode != nil {
		t.Errorf("include section was not removed: %v", includeNode)
	}

	// Check services block
	servicesNode := core.FindMapValue(root, "services")
	if servicesNode == nil {
		t.Fatalf("missing services mapping node")
	}
	elnVal := core.FindMapValue(servicesNode, "eln")
	if elnVal == nil {
		t.Fatalf("missing eln service node")
	}
	if elnVal.Tag != "!override" || elnVal.Value != "null" {
		t.Errorf("Expected !override null to be preserved for eln service, got tag=%q value=%q", elnVal.Tag, elnVal.Value)
	}
}

func TestConfigureAndListServices(t *testing.T) {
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

	instName := "testsvcs"
	origCurrentInstance := core.CurrentInstance
	core.CurrentInstance = instName
	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	if err := core.WriteConfig(true); err != nil {
		t.Fatalf("failed to write initial config: %v", err)
	}
	core.Conf.Set(core.JoinKey(core.InstancesWord, instName, "name"), "testsvcs-123")
	core.Conf.Set(core.JoinKey(core.InstancesWord, instName, "accessAddress"), "http://localhost:4000")
	if err := core.WriteConfig(false); err != nil {
		t.Fatalf("failed to write updated config: %v", err)
	}
	defer func() {
		core.CurrentInstance = origCurrentInstance
	}()

	instDir := core.WorkPath(core.InstancesWord, "testsvcs-123")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatalf("failed to create temp instDir: %v", err)
	}

	mockCompose := []byte(`version: '3.9'
services:
  db:
    image: postgres:15
  eln:
    image: complat/chemotion:eln-4.0.2
  ketchersvc:
    image: complat/chemotion:ketchersvc-4.0.2
  spectra:
    image: complat/chemotion:spectra-4.0.2
  msconvert:
    image: complat/chemotion:msconvert-4.0.2
`)
	if err := core.WriteFileDefault(core.JoinPath(instDir, core.ComposeFilename), mockCompose); err != nil {
		t.Fatalf("failed to write compose.yml: %v", err)
	}

	// List services initially (should default to enabled, hiding msconvert)
	svcs, err := ListInstanceServices(instName)
	if err != nil {
		t.Fatalf("ListInstanceServices failed: %v", err)
	}
	if len(svcs) != 4 {
		t.Errorf("Expected 4 services (msconvert hidden), got %d", len(svcs))
	}
	for _, s := range svcs {
		if s.Name == "msconvert" {
			t.Errorf("msconvert should be hidden and excluded from ListInstanceServices")
		}
		if !s.Enabled {
			t.Errorf("Service %s should be enabled by default", s.Name)
		}
	}

	var removed []string
	stubComposeRm(t, &removed)

	// Disable ketchersvc: its container is stopped and removed
	if err := ConfigureService(instName, "ketchersvc", false); err != nil {
		t.Fatalf("ConfigureService disable failed: %v", err)
	}

	// Verify status after disabling
	svcs, err = ListInstanceServices(instName)
	if err != nil {
		t.Fatalf("ListInstanceServices failed: %v", err)
	}
	foundKetcher := false
	for _, s := range svcs {
		if s.Name == "ketchersvc" {
			foundKetcher = true
			if s.Enabled {
				t.Errorf("Expected ketchersvc to be disabled")
			}
		} else {
			if !s.Enabled {
				t.Errorf("Expected service %s to remain enabled", s.Name)
			}
		}
	}
	if !foundKetcher {
		t.Errorf("ketchersvc not found in service list")
	}

	if !reflect.DeepEqual(removed, []string{"compose -f compose.yml rm -s -f ketchersvc"}) {
		t.Errorf("containers removed on disable: %q", removed)
	}
	// Turning it off again removes nothing more
	if err := ConfigureService(instName, "ketchersvc", false); err != nil {
		t.Fatal(err)
	}
	// Re-enable ketchersvc
	if err := ConfigureService(instName, "ketchersvc", true); err != nil {
		t.Fatalf("ConfigureService enable failed: %v", err)
	}
	if len(removed) != 1 {
		t.Errorf("containers removed: %q", removed)
	}

	// Verify status after re-enabling
	svcs, err = ListInstanceServices(instName)
	if err != nil {
		t.Fatalf("ListInstanceServices failed: %v", err)
	}
	for _, s := range svcs {
		if s.Name == "ketchersvc" && !s.Enabled {
			t.Errorf("Expected ketchersvc to be re-enabled")
		}
	}

	// Disable spectra (should also disable msconvert under the hood)
	if err := ConfigureService(instName, "spectra", false); err != nil {
		t.Fatalf("ConfigureService spectra disable failed: %v", err)
	}
	models, _ := core.ServiceModels(instName)
	if models["spectra"].Enabled || models["msconvert"].Enabled {
		t.Errorf("spectra and msconvert should be off in the model: %+v", models)
	}
	if removed[len(removed)-1] != "compose -f compose.yml rm -s -f spectra msconvert" {
		t.Errorf("containers removed: %q", removed)
	}

	// Re-enable spectra
	if err := ConfigureService(instName, "spectra", true); err != nil {
		t.Fatalf("ConfigureService spectra enable failed: %v", err)
	}
	models, _ = core.ServiceModels(instName)
	if !models["spectra"].Enabled || !models["msconvert"].Enabled {
		t.Errorf("spectra and msconvert should be on in the model: %+v", models)
	}
	if err := core.ValidateConfig(core.Conf.ConfigFileUsed()); err != nil {
		t.Errorf("schema: %v", err)
	}

	// Try disabling core services (eln, worker or db) - should fail
	if err := ConfigureService(instName, "eln", false); err == nil {
		t.Errorf("Expected error when trying to disable eln, got nil")
	}
	if err := ConfigureService(instName, "worker", false); err == nil {
		t.Errorf("Expected error when trying to disable worker, got nil")
	}
	if err := ConfigureService(instName, "db", false); err == nil {
		t.Errorf("Expected error when trying to disable db, got nil")
	}
}

// TestConfigureService_DependsOnOverride is a regression test: disabling an optional service (removed via `!reset null`)
// left dangling depends_on references to it in other services, making the
// WHOLE compose project invalid ("service eln depends on undefined service
// spectra") — breaking every docker compose command for the instance, not
// just the disabled service. Docker Compose MERGES (unions) sequence fields
// like depends_on across files by default, so a plain filtered depends_on
// list in the override has no effect unless tagged `!override` to force full
// replacement. Mirrors the real dependency graph from payload/compose.yml:
// eln and worker depend on spectra; spectra itself depends on msconvert.
func TestConfigureService_DependsOnOverride(t *testing.T) {
	tempDir := t.TempDir()
	t.Chdir(tempDir)

	origWorkDir := core.WorkDir
	origConf := core.Conf
	origCurrentInstance := core.CurrentInstance
	core.WorkDir = "."
	core.Conf = core.NewSafeViper()
	defer func() {
		core.WorkDir = origWorkDir
		core.Conf = origConf
		core.CurrentInstance = origCurrentInstance
	}()

	instName := "depinst"
	core.CurrentInstance = instName
	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	if err := core.WriteConfig(true); err != nil {
		t.Fatalf("failed to write initial config: %v", err)
	}
	core.Conf.Set(core.JoinKey(core.InstancesWord, instName, "name"), "depinst-123")
	core.Conf.Set(core.JoinKey(core.InstancesWord, instName, "accessAddress"), "http://localhost:4000")
	if err := core.WriteConfig(false); err != nil {
		t.Fatalf("failed to write updated config: %v", err)
	}

	instDir := core.WorkPath(core.InstancesWord, "depinst-123")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatalf("failed to create temp instDir: %v", err)
	}

	// Mirrors the real graph: eln/worker depend on spectra; spectra depends on msconvert.
	mockCompose := []byte(`version: '3.9'
services:
  db:
    image: postgres:15
  eln:
    image: complat/chemotion:eln-4.0.2
    depends_on:
      - db
      - spectra
  worker:
    image: complat/chemotion:eln-4.0.2
    depends_on:
      - db
      - eln
      - spectra
  spectra:
    image: complat/chemotion:spectra-4.0.2
    depends_on:
      - msconvert
  msconvert:
    image: complat/chemotion:msconvert-4.0.2
`)
	if err := core.WriteFileDefault(core.JoinPath(instDir, core.ComposeFilename), mockCompose); err != nil {
		t.Fatalf("failed to write compose.yml: %v", err)
	}

	stubComposeRm(t, nil)
	// Disable spectra: eln and worker's merged depends_on must no longer
	// reference it, and must be tagged !override so compose actually
	// replaces (rather than unions) the base file's list.
	if err := ConfigureService(instName, "spectra", false); err != nil {
		t.Fatalf("ConfigureService spectra disable failed: %v", err)
	}
	overridePath := core.JoinPath(instDir, core.OrcComposeFilename)
	content, err := os.ReadFile(overridePath)
	if err != nil {
		t.Fatalf("failed to read compose.orc.yml: %v", err)
	}
	out := string(content)

	assertOverriddenDeps := func(svc string, mustNotContain string) {
		doc, err := core.ReadYamlNode(overridePath)
		if err != nil {
			t.Fatalf("failed to parse override yaml: %v", err)
		}
		svcNode := core.FindMapValue(core.FindMapValue(doc.Content[0], "services"), svc)
		if svcNode == nil {
			t.Fatalf("service %s missing from override", svc)
		}
		depsNode := core.FindMapValue(svcNode, "depends_on")
		if depsNode == nil {
			t.Fatalf("depends_on missing for %s in override", svc)
		}
		if depsNode.Tag != "!override" {
			t.Errorf("expected %s.depends_on to be tagged !override so compose replaces (not merges) it, got tag %q\nfull override:\n%s", svc, depsNode.Tag, out)
		}
		for _, dep := range depsNode.Content {
			if dep.Value == mustNotContain {
				t.Errorf("expected %s.depends_on to exclude %q, got it present\nfull override:\n%s", svc, mustNotContain, out)
			}
		}
	}
	assertOverriddenDeps("eln", "spectra")
	assertOverriddenDeps("worker", "spectra")

	// Re-enable spectra, then disable msconvert instead: spectra's OWN
	// depends_on must now be overridden to exclude msconvert.
	if err := ConfigureService(instName, "spectra", true); err != nil {
		t.Fatalf("ConfigureService spectra re-enable failed: %v", err)
	}
	if err := ConfigureService(instName, "msconvert", false); err != nil {
		t.Fatalf("ConfigureService msconvert disable failed: %v", err)
	}
	assertOverriddenDeps("spectra", "msconvert")
}

// compose.orc.yml holds chemOrc's proxy routing of an instance: the eln
// service's routing labels (Traefik's; none for nginx and Apache) and its
// membership, under the alias the proxy targets, of the instance's own
// network with the proxy, declared at the top level as external. Without
// routing they go again; the admin's file is never touched.
func TestOrcCarriesProxyRouting(t *testing.T) {
	coretest.CoreTestFixture(t)
	origExec := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = origExec })
	core.ExecCommand = func(io.Reader, string, ...string) ([]byte, error) { return nil, nil }
	core.Conf.Set(core.JoinKey(core.InstancesWord, "web", "name"), "web-123")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "web", "accessAddress"), "https://eln.example.org")
	dir := core.WorkPath(core.InstancesWord, "web-123")
	if err := core.MkdirAllDefault(dir); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(core.JoinPath(dir, core.ComposeFilename), []byte("services:\n  eln:\n    image: complat/chemotion:eln-4.0.2\n    networks:\n      - chemotion\n  db:\n    image: postgres\nnetworks:\n  chemotion:\n")); err != nil {
		t.Fatal(err)
	}
	admin := "services:\n  eln:\n    labels:\n      - mine=1\n"
	if err := os.WriteFile(core.JoinPath(dir, core.AdminComposeFilename), []byte(admin), 0o600); err != nil {
		t.Fatal(err)
	}
	route := &core.ProxyRoute{Labels: []string{"traefik.enable=true", "traefik.http.routers.web.rule=Host(`eln.example.org`)"}, NetworkName: "chemorc-proxy-1-web-123", Alias: "web-123-eln"}
	origRoute := core.ProxyRouteFor
	t.Cleanup(func() { core.ProxyRouteFor = origRoute })
	core.ProxyRouteFor = func(givenName string) (*core.ProxyRoute, error) {
		if givenName != "web" {
			t.Errorf("route asked for %q", givenName)
		}
		return route, nil
	}
	details := map[string]string{"name": "web-123", "accessAddress": "https://eln.example.org"}
	orc := func() *yaml.Node {
		t.Helper()
		doc, err := core.ReadYamlNode(core.JoinPath(dir, core.OrcComposeFilename))
		if err != nil {
			t.Fatal(err)
		}
		return doc.Content[0]
	}
	strs := func(n *yaml.Node) (out []string) {
		if n != nil {
			_ = n.Decode(&out)
		}
		return
	}
	at := func(root *yaml.Node, path ...string) *yaml.Node {
		for _, key := range path {
			root = core.FindMapValue(root, key)
		}
		return root
	}

	if err := WriteOverrideCompose("web", details); err != nil {
		t.Fatal(err)
	}
	root := orc()
	labels := strs(at(root, "services", "eln", "labels"))
	if want := append(append([]string{"net.chemotion.orc.project=web-123", "net.chemotion.orc.managed=true"}, route.Labels...), "dev.dozzle.url=https://eln.example.org"); !reflect.DeepEqual(labels, want) {
		t.Errorf("eln's labels = %q; want %q", labels, want)
	}
	elnNetworks := at(root, "services", "eln", "networks")
	if elnNetworks == nil || elnNetworks.Kind != yaml.MappingNode || len(elnNetworks.Content) != 2 {
		t.Fatalf("eln's networks = %v, want only %s", elnNetworks, core.ProxyNetworkKey)
	}
	if got := strs(at(elnNetworks, core.ProxyNetworkKey, "aliases")); !reflect.DeepEqual(got, []string{route.Alias}) {
		t.Errorf("eln's aliases on the proxy network = %q, want %q", got, route.Alias)
	}
	if got := strs(at(root, "services", "db", "labels")); len(got) != 2 {
		t.Errorf("db's labels = %q", got)
	}
	network := at(root, "networks", core.ProxyNetworkKey)
	if at(network, "name") == nil || at(network, "name").Value != route.NetworkName || at(network, "external") == nil || at(network, "external").Value != "true" {
		t.Errorf("the proxy network: %v", network)
	}

	route = nil // the proxy no longer routes it
	if err := WriteOverrideCompose("web", details); err != nil {
		t.Fatal(err)
	}
	root = orc()
	if labels := strs(at(root, "services", "eln", "labels")); len(labels) != 3 {
		t.Errorf("eln's labels = %q", labels)
	}
	if at(root, "services", "eln", "networks") != nil || at(root, "networks", core.ProxyNetworkKey) != nil || at(root, "networks", "chemotion") == nil {
		t.Error("the proxy network stayed")
	}
	if content, _ := os.ReadFile(core.JoinPath(dir, core.AdminComposeFilename)); string(content) != admin {
		t.Errorf("the admin's file changed:\n%s", content)
	}
}

// While the proxy routes an instance, compose.orc.yml replaces the eln
// ports of compose.yml (`!override`) with the same mappings bound to
// 127.0.0.1: the proxy reaches eln over its network, chemOrc's ping and an
// SSH tunnel over loopback, nobody else needs the port. A mapping that
// already names an address keeps it. Without routing the replacement goes,
// and compose.yml publishes on all interfaces again. compose.yml itself,
// and the admin's file (merged last, so its own bound ports stand), are
// not touched.
func TestOrcBindsProxiedPortToLoopback(t *testing.T) {
	coretest.CoreTestFixture(t)
	origExec := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = origExec })
	core.ExecCommand = func(io.Reader, string, ...string) ([]byte, error) { return nil, nil }
	core.Conf.Set(core.JoinKey(core.InstancesWord, "web", "name"), "web-123")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "web", "accessAddress"), "https://eln.example.org")
	dir := core.WorkPath(core.InstancesWord, "web-123")
	if err := core.MkdirAllDefault(dir); err != nil {
		t.Fatal(err)
	}
	upstream := "services:\n  eln:\n    image: complat/chemotion:eln-4.0.2\n    ports:\n      - 4100:4000\n      - \"0.0.0.0:4101:4001/udp\"\n      - \"10.0.0.5:4102:4002\"\n  db:\n    image: postgres\n"
	if err := core.WriteFileDefault(core.JoinPath(dir, core.ComposeFilename), []byte(upstream)); err != nil {
		t.Fatal(err)
	}
	admin := "services:\n  eln:\n    ports:\n      - \"192.0.2.1:4100:4000\"\n"
	if err := os.WriteFile(core.JoinPath(dir, core.AdminComposeFilename), []byte(admin), 0o600); err != nil {
		t.Fatal(err)
	}
	route := &core.ProxyRoute{NetworkName: "chemorc-proxy-1-web-123", Alias: "web-123-eln"}
	origRoute := core.ProxyRouteFor
	t.Cleanup(func() { core.ProxyRouteFor = origRoute })
	core.ProxyRouteFor = func(string) (*core.ProxyRoute, error) { return route, nil }
	details := map[string]string{"name": "web-123", "accessAddress": "https://eln.example.org"}
	ports := func() *yaml.Node {
		t.Helper()
		doc, err := core.ReadYamlNode(core.JoinPath(dir, core.OrcComposeFilename))
		if err != nil {
			t.Fatal(err)
		}
		return core.FindMapValue(core.FindMapValue(core.FindMapValue(doc.Content[0], "services"), "eln"), "ports")
	}

	if err := WriteOverrideCompose("web", details); err != nil {
		t.Fatal(err)
	}
	got := ports()
	var mappings []string
	if got != nil {
		_ = got.Decode(&mappings)
	}
	if want := []string{"127.0.0.1:4100:4000", "127.0.0.1:4101:4001/udp", "10.0.0.5:4102:4002"}; got == nil || got.Tag != "!override" || !reflect.DeepEqual(mappings, want) {
		t.Errorf("eln's ports = %v %q, want !override %q", got, mappings, want)
	}

	route = nil
	if err := WriteOverrideCompose("web", details); err != nil {
		t.Fatal(err)
	}
	if got := ports(); got != nil {
		t.Errorf("an unrouted instance stays on loopback: %v", got)
	}
	if content, _ := os.ReadFile(core.JoinPath(dir, core.AdminComposeFilename)); string(content) != admin {
		t.Errorf("the admin's file changed:\n%s", content)
	}
	if content, _ := os.ReadFile(core.JoinPath(dir, core.ComposeFilename)); string(content) != upstream {
		t.Errorf("compose.yml changed:\n%s", content)
	}
}

// A compose.yml whose eln ports can't be read as short mappings (long
// syntax) gets no replacement: chemOrc can't tell what to bind, and says so.
func TestOrcLeavesUnreadablePortsAlone(t *testing.T) {
	coretest.CoreTestFixture(t)
	origExec := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = origExec })
	core.ExecCommand = func(io.Reader, string, ...string) ([]byte, error) { return nil, nil }
	core.Conf.Set(core.JoinKey(core.InstancesWord, "web", "name"), "web-123")
	dir := core.WorkPath(core.InstancesWord, "web-123")
	if err := core.MkdirAllDefault(dir); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(core.JoinPath(dir, core.ComposeFilename), []byte("services:\n  eln:\n    image: x\n    ports:\n      - target: 4000\n        published: 4100\n")); err != nil {
		t.Fatal(err)
	}
	origRoute := core.ProxyRouteFor
	t.Cleanup(func() { core.ProxyRouteFor = origRoute })
	core.ProxyRouteFor = func(string) (*core.ProxyRoute, error) {
		return &core.ProxyRoute{NetworkName: "n", Alias: "a"}, nil
	}
	buf, _ := coretest.CaptureLog(t)
	if err := WriteOverrideCompose("web", map[string]string{"name": "web-123", "accessAddress": "https://eln.example.org"}); err != nil {
		t.Fatal(err)
	}
	doc, err := core.ReadYamlNode(core.JoinPath(dir, core.OrcComposeFilename))
	if err != nil {
		t.Fatal(err)
	}
	if ports := core.FindMapValue(core.FindMapValue(core.FindMapValue(doc.Content[0], "services"), "eln"), "ports"); ports != nil {
		t.Errorf("ports = %v", ports)
	}
	warned := false
	for _, line := range coretest.LogLines(t, buf) {
		if msg, _ := line["message"].(string); line["level"] == "warn" && strings.Contains(msg, "127.0.0.1") {
			warned = true
		}
	}
	if !warned {
		t.Error("no warning that the port stays on all interfaces")
	}
}

// Every service, the network and every new volume chemOrc declares carry the
// installation's label; a volume that exists keeps the labels it was made
// with (Docker can't change them, and Compose would offer to recreate it).
func TestOrcCarriesInstallationLabel(t *testing.T) {
	coretest.CoreTestFixture(t)
	seed, id, _ := core.NewInstallationKey()
	if err := core.SetInstallation(seed, nil); err != nil {
		t.Fatal(err)
	}
	label := core.InstallationLabel + "=" + id
	origExec := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = origExec })
	core.ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
		if len(args) > 2 && args[0] == "volume" && args[1] == "inspect" {
			switch args[2] {
			case "lab-1_chemotion_data": // made before the installation label
				return []byte("|\n"), nil
			case "lab-1_chemotion_app": // made with an earlier id
				return []byte("|0ld1d\n"), nil
			case "lab-1_chemotion_files": // made with the managed marker
				return []byte("|0ld1d|true\n"), nil
			}
			return []byte("Error: no such volume"), coretest.ErrStubFailed
		}
		return nil, nil
	}
	core.Conf.Set(core.JoinKey(core.InstancesWord, "lab", "name"), "lab-1")
	dir := core.WorkPath(core.InstancesWord, "lab-1")
	if err := core.MkdirAllDefault(dir); err != nil {
		t.Fatal(err)
	}
	compose := "services:\n  eln:\n    image: complat/chemotion:eln-4.0.2\n  db:\n    image: postgres\n" +
		"volumes:\n  chemotion_data:\n    name: chemotion_data\n  chemotion_app:\n    name: chemotion_app\n  chemotion_db:\n    name: chemotion_db\n  chemotion_files:\n    name: chemotion_files\n"
	if err := core.WriteFileDefault(core.JoinPath(dir, core.ComposeFilename), []byte(compose)); err != nil {
		t.Fatal(err)
	}
	if err := WriteOverrideCompose("lab", map[string]string{"name": "lab-1", "accessAddress": "http://localhost:4000"}); err != nil {
		t.Fatal(err)
	}
	doc, err := core.ReadYamlNode(core.JoinPath(dir, core.OrcComposeFilename))
	if err != nil {
		t.Fatal(err)
	}
	labelsAt := func(path ...string) (out []string) {
		n := doc.Content[0]
		for _, key := range path {
			n = core.FindMapValue(n, key)
		}
		if n != nil {
			_ = n.Decode(&out)
		}
		return out
	}
	for _, path := range [][]string{{"services", "eln", "labels"}, {"services", "db", "labels"}, {"networks", "chemotion", "labels"}, {"volumes", "chemotion_db", "labels"}} {
		if got := labelsAt(path...); !strings.Contains(strings.Join(got, " "), label) {
			t.Errorf("%s = %q, lacks %s", strings.Join(path, "."), got, label)
		}
	}
	if got := labelsAt("volumes", "chemotion_data", "labels"); !reflect.DeepEqual(got, []string{"net.chemotion.orc.project=lab-1"}) {
		t.Errorf("an existing volume without the label got %q", got)
	}
	if got := labelsAt("volumes", "chemotion_app", "labels"); !reflect.DeepEqual(got, []string{"net.chemotion.orc.project=lab-1", core.InstallationLabel + "=0ld1d"}) {
		t.Errorf("an existing volume with an earlier id got %q", got)
	}
	if got := labelsAt("volumes", "chemotion_files", "labels"); !reflect.DeepEqual(got, []string{"net.chemotion.orc.project=lab-1", core.LabelManaged + "=true", core.InstallationLabel + "=0ld1d"}) {
		t.Errorf("an existing volume with the managed marker got %q", got)
	}
	// a new volume is marked as chemOrc's
	if got := labelsAt("volumes", "chemotion_db", "labels"); !reflect.DeepEqual(got, []string{"net.chemotion.orc.project=lab-1", core.LabelManaged + "=true", label}) {
		t.Errorf("a new volume got %q", got)
	}
}

// stubComposeRm stubs core.CallVirtualizerDir and records each call's
// argv (without the -f flags chemOrc adds) in calls, when given.
func stubComposeRm(t *testing.T, calls *[]string) {
	t.Helper()
	orig := core.CallVirtualizerDir
	t.Cleanup(func() { core.CallVirtualizerDir = orig })
	core.CallVirtualizerDir = func(dir string, args []string) error {
		if calls != nil {
			*calls = append(*calls, strings.Join(args, " "))
		}
		return nil
	}
}

// A volume that doesn't exist yet (every new instance) is the expected answer
// of `volume inspect`: no warning for it. An engine that can't be asked
// warns once per volume, since the volume then gets chemOrc's label by guess.
func TestNewInstanceVolumesWarnOnlyWhenTheEngineCannotBeAsked(t *testing.T) {
	setup := func(answer string) (warns []string) {
		coretest.CoreTestFixture(t)
		buf, _ := coretest.CaptureLog(t)
		origExec := core.ExecCommand
		t.Cleanup(func() { core.ExecCommand = origExec })
		core.ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
			if len(args) > 2 && args[0] == "volume" && args[1] == "inspect" {
				return []byte(answer), coretest.ErrStubFailed
			}
			return nil, nil
		}
		core.Conf.Set(core.JoinKey(core.InstancesWord, "lab", "name"), "lab-1")
		dir := core.WorkPath(core.InstancesWord, "lab-1")
		if err := core.MkdirAllDefault(dir); err != nil {
			t.Fatal(err)
		}
		compose := "services:\n  eln:\n    image: complat/chemotion:eln-4.0.2\n  db:\n    image: postgres\n" +
			"volumes:\n  chemotion_data:\n    name: chemotion_data\n  chemotion_app:\n    name: chemotion_app\n  chemotion_db:\n    name: chemotion_db\n"
		if err := core.WriteFileDefault(core.JoinPath(dir, core.ComposeFilename), []byte(compose)); err != nil {
			t.Fatal(err)
		}
		if err := WriteOverrideCompose("lab", map[string]string{"name": "lab-1", "accessAddress": "http://localhost:4000"}); err != nil {
			t.Fatal(err)
		}
		for _, line := range coretest.LogLines(t, buf) {
			if line["level"] == "warn" {
				msg, _ := line["message"].(string)
				if strings.Contains(msg, "volume") {
					warns = append(warns, msg)
				}
			}
		}
		return warns
	}
	if warns := setup("Error response from daemon: get lab-1_chemotion_app: no such volume"); len(warns) != 0 {
		t.Errorf("warnings for volumes that don't exist yet: %q", warns)
	}
	if warns := setup("Cannot connect to the Docker daemon"); len(warns) != 3 {
		t.Errorf("a real failure must warn once per volume (3), got %q", warns)
	}
}

// The one-off that migrates the database (dbupgrade) carries the labels of
// the other services: the instance, chemOrc's marker and the installation.
func TestOrcLabelsTheDBUpgradeOneOff(t *testing.T) {
	coretest.CoreTestFixture(t)
	origExec := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = origExec })
	core.ExecCommand = func(io.Reader, string, ...string) ([]byte, error) { return nil, nil }
	key, _, _ := core.NewInstallationKey()
	if err := core.SetInstallation(key, nil); err != nil {
		t.Fatal(err)
	}
	core.Conf.Set(core.JoinKey(core.InstancesWord, "web", "name"), "web-123")
	dir := core.WorkPath(core.InstancesWord, "web-123")
	if err := core.MkdirAllDefault(dir); err != nil {
		t.Fatal(err)
	}
	compose := "services:\n  dbupgrade:\n    image: c:dbupgrade-4.0.1\n  db:\n    image: c:db-4.0.1\n    depends_on:\n      dbupgrade:\n        condition: service_completed_successfully\n"
	if err := core.WriteFileDefault(core.JoinPath(dir, core.ComposeFilename), []byte(compose)); err != nil {
		t.Fatal(err)
	}
	if err := WriteOverrideCompose("web", map[string]string{"name": "web-123", "accessAddress": "http://localhost:4000"}); err != nil {
		t.Fatal(err)
	}
	doc, err := core.ReadYamlNode(core.JoinPath(dir, core.OrcComposeFilename))
	if err != nil {
		t.Fatal(err)
	}
	labels := func(service string) (out []string) {
		_ = core.FindMapValue(core.FindMapValue(core.FindMapValue(doc.Content[0], "services"), service), "labels").Decode(&out)
		return out
	}
	want := []string{"net.chemotion.orc.project=web-123", "net.chemotion.orc.managed=true", core.InstallationLabelValue()}
	if got := labels("db"); !reflect.DeepEqual(got, want) {
		t.Fatalf("db's labels = %q, want %q", got, want)
	}
	if got := labels("dbupgrade"); !reflect.DeepEqual(got, want) {
		t.Errorf("dbupgrade's labels = %q, want %q", got, want)
	}
}

func TestDozzleURLLabelIsOnTheELNOnly(t *testing.T) {
	for _, tc := range []struct{ public, want string }{
		{"https://eln.example.org", "dev.dozzle.url=https://eln.example.org"},
		{"http://localhost:4100", "dev.dozzle.url=http://localhost:4100"},
		{"", ""},
		{"eln.example.org", ""},
		{"ftp://eln.example.org", ""},
		{"https://", ""},
	} {
		if got := dozzleURLLabel(tc.public); got != tc.want {
			t.Errorf("dozzleURLLabel(%q) = %q, want %q", tc.public, got, tc.want)
		}
	}
}

func TestOverrideComposeLabelsOnlyTheELNWithDozzleURL(t *testing.T) {
	coretest.CoreTestFixture(t)
	origExec := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = origExec })
	core.ExecCommand = func(io.Reader, string, ...string) ([]byte, error) { return nil, nil }
	core.Conf.Set(core.JoinKey(core.InstancesWord, "web", "name"), "web-123")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "web", "accessAddress"), "http://localhost:4100")
	dir := core.WorkPath(core.InstancesWord, "web-123")
	if err := core.MkdirAllDefault(dir); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(core.JoinPath(dir, core.ComposeFilename), []byte("services:\n  eln:\n    image: complat/chemotion:eln-4.0.2\n  db:\n    image: postgres\n")); err != nil {
		t.Fatal(err)
	}
	origRoute := core.ProxyRouteFor
	t.Cleanup(func() { core.ProxyRouteFor = origRoute })
	core.ProxyRouteFor = func(string) (*core.ProxyRoute, error) { return nil, nil }
	labelsOf := func(svc string) []string {
		doc, err := core.ReadYamlNode(core.JoinPath(dir, core.OrcComposeFilename))
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		_ = core.FindMapValue(core.FindMapValue(core.FindMapValue(doc.Content[0], "services"), svc), "labels").Decode(&out)
		return out
	}
	has := func(labels []string, want string) bool { return slices.Contains(labels, want) }

	// an address that is not absolute http(s) leaves the label out
	if err := WriteOverrideCompose("web", map[string]string{"name": "web-123", "accessAddress": "localhost"}); err != nil {
		t.Fatal(err)
	}
	for _, l := range labelsOf("eln") {
		if strings.HasPrefix(l, core.LabelDozzleURL+"=") {
			t.Errorf("eln has %q for a relative address", l)
		}
	}

	if err := WriteOverrideCompose("web", map[string]string{"name": "web-123", "accessAddress": "http://localhost:4100"}); err != nil {
		t.Fatal(err)
	}
	if !has(labelsOf("eln"), "dev.dozzle.url=http://localhost:4100") {
		t.Errorf("eln's labels = %q", labelsOf("eln"))
	}
	for _, l := range labelsOf("db") {
		if strings.HasPrefix(l, core.LabelDozzleURL+"=") {
			t.Errorf("db has %q", l)
		}
	}

	// the label follows the address
	if err := WriteOverrideCompose("web", map[string]string{"name": "web-123", "accessAddress": "https://eln.example.org"}); err != nil {
		t.Fatal(err)
	}
	if l := labelsOf("eln"); !has(l, "dev.dozzle.url=https://eln.example.org") || has(l, "dev.dozzle.url=http://localhost:4100") {
		t.Errorf("eln's labels = %q", l)
	}
}

// dependsOnFixture sets up an instance "depinst" whose compose.yml is body
// and returns the path of its override file.
func dependsOnFixture(t *testing.T, body string) (instName string, overridePath string) {
	t.Helper()
	tempDir := t.TempDir()
	t.Chdir(tempDir)
	origWorkDir, origConf, origCurrent := core.WorkDir, core.Conf, core.CurrentInstance
	t.Cleanup(func() {
		core.WorkDir, core.Conf, core.CurrentInstance = origWorkDir, origConf, origCurrent
	})
	core.WorkDir = "."
	core.Conf = core.NewSafeViper()
	instName = "depinst"
	core.CurrentInstance = instName
	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	if err := core.WriteConfig(true); err != nil {
		t.Fatal(err)
	}
	core.Conf.Set(core.JoinKey(core.InstancesWord, instName, "name"), "depinst-123")
	core.Conf.Set(core.JoinKey(core.InstancesWord, instName, "accessAddress"), "http://localhost:4000")
	if err := core.WriteConfig(false); err != nil {
		t.Fatal(err)
	}
	instDir := core.WorkPath(core.InstancesWord, "depinst-123")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(core.JoinPath(instDir, core.ComposeFilename), []byte(body)); err != nil {
		t.Fatal(err)
	}
	stubComposeRm(t, nil)
	return instName, core.JoinPath(instDir, core.OrcComposeFilename)
}

func overrideService(t *testing.T, overridePath string, svc string) *yaml.Node {
	t.Helper()
	doc, err := core.ReadYamlNode(overridePath)
	if err != nil {
		t.Fatal(err)
	}
	return core.FindMapValue(core.FindMapValue(doc.Content[0], "services"), svc)
}

// Enabling a service again leaves no depends_on replacement behind that
// would keep it out of the services depending on it.
func TestConfigureServiceReEnableClearsDependsOnOverride(t *testing.T) {
	inst, override := dependsOnFixture(t, `services:
  db:
    image: postgres:15
  eln:
    image: complat/chemotion:eln-4.0.2
    depends_on:
      - db
      - spectra
  spectra:
    image: complat/chemotion:spectra-4.0.2
`)
	if err := ConfigureService(inst, "spectra", false); err != nil {
		t.Fatal(err)
	}
	if core.FindMapValue(overrideService(t, override, "eln"), "depends_on") == nil {
		t.Fatal("disabling spectra did not override eln's depends_on")
	}
	if err := ConfigureService(inst, "spectra", true); err != nil {
		t.Fatal(err)
	}
	if deps := core.FindMapValue(overrideService(t, override, "eln"), "depends_on"); deps != nil {
		t.Errorf("a stale depends_on (tag %q) is left in the override after spectra was enabled again", deps.Tag)
	}
}

// depends_on written as a map (service: {condition: ...}) is filtered too,
// with the conditions of the others kept.
func TestConfigureServiceDependsOnMapForm(t *testing.T) {
	inst, override := dependsOnFixture(t, `services:
  db:
    image: postgres:15
  eln:
    image: complat/chemotion:eln-4.0.2
    depends_on:
      db:
        condition: service_healthy
      spectra:
        condition: service_started
  spectra:
    image: complat/chemotion:spectra-4.0.2
`)
	if err := ConfigureService(inst, "spectra", false); err != nil {
		t.Fatal(err)
	}
	deps := core.FindMapValue(overrideService(t, override, "eln"), "depends_on")
	if deps == nil {
		t.Fatal("eln's depends_on is not overridden")
	}
	if deps.Tag != "!override" || deps.Kind != yaml.MappingNode {
		t.Errorf("depends_on: tag %q kind %v, want an !override mapping", deps.Tag, deps.Kind)
	}
	if core.FindMapValue(deps, "spectra") != nil {
		t.Error("the disabled spectra is still in depends_on")
	}
	db := core.FindMapValue(deps, "db")
	if db == nil || core.FindMapValue(db, "condition") == nil || core.FindMapValue(db, "condition").Value != "service_healthy" {
		t.Error("the condition of db was not kept")
	}
}

// The containers go once compose.orc.yml takes the services out: until then
// the change can still fail.
func TestContainersAreRemovedAfterTheChangeIsWritten(t *testing.T) {
	instName, internal := elnLinkInstance(t)
	orig := core.CallVirtualizerDir
	t.Cleanup(func() { core.CallVirtualizerDir = orig })
	asked := false
	core.CallVirtualizerDir = func(_ string, args []string) error {
		if slices.Contains(args, "rm") {
			asked = true
			if orc, _ := os.ReadFile(core.WorkPath(core.InstancesWord, internal, core.OrcComposeFilename)); !strings.Contains(string(orc), "ketchersvc: !reset null") {
				t.Errorf("removed before the change was written:\n%s", orc)
			}
		}
		return errors.New("no answer")
	}
	if err := ConfigureService(instName, "ketchersvc", false); err != nil {
		t.Errorf("a container that can't be removed made the change fail: %v", err)
	}
	if !asked {
		t.Error("no container was removed")
	}
}
