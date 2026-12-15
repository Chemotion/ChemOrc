package dozzle

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/chigopher/pathlib"
)

// dozzleComposeTestTemplate mirrors payload/compose/dozzle.yml's shape for
// tests, which don't run through main.go's init() (so DefaultConfigsFS is nil
// unless a test sets it explicitly, same convention as instance-new_test.go).
const dozzleComposeTestTemplate = `services:
  dozzle:
    image: amir20/dozzle:latest
    restart: always
    ports:
      - "127.0.0.1:8090:8080"
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock:ro
    labels:
      - net.chemotion.orc.component=dozzle
      - net.chemotion.orc.managed=true
    environment:
      - DOZZLE_BASE=/dozzle
      - DOZZLE_FILTER=label=net.chemotion.orc.managed=true
`

func TestConfigureDozzle(t *testing.T) {
	tempDir := t.TempDir()
	origPwd, _ := os.Getwd()
	_ = os.Chdir(tempDir)
	defer func() {
		_ = os.Chdir(origPwd)
	}()

	// Mock global state
	origWorkDir := core.WorkDir
	origConf := core.Conf
	origDefaultConfigsFS := config.DefaultConfigsFS
	core.WorkDir = *pathlib.NewPath(".")
	core.Conf = core.NewSafeViper()
	config.DefaultConfigsFS = fstest.MapFS{
		"payload/compose/dozzle.yml": &fstest.MapFile{Data: []byte(dozzleComposeTestTemplate)},
	}
	defer func() {
		core.WorkDir = origWorkDir
		core.Conf = origConf
		config.DefaultConfigsFS = origDefaultConfigsFS
	}()

	// Case 1: Configure Dozzle with scoping
	err := ConfigureDozzle(8080, true)
	if err != nil {
		t.Fatalf("ConfigureDozzle failed: %v", err)
	}

	dozzleDir := "dozzle"
	composeFile := filepath.Join(dozzleDir, core.ComposeFilename)
	if _, err := os.Stat(composeFile); os.IsNotExist(err) {
		t.Fatalf("compose.yml does not exist")
	}

	composeBytes, _ := os.ReadFile(composeFile)
	composeStr := string(composeBytes)
	if !strings.Contains(composeStr, "DOZZLE_FILTER=label=net.chemotion.orc.managed=true") {
		t.Errorf("Expected DOZZLE_FILTER environment variable in compose.yml")
	}
	if !strings.Contains(composeStr, "net.chemotion.orc.component=dozzle") {
		t.Errorf("Expected the dozzle container to carry the net.chemotion.orc.component=dozzle label, got: %s", composeStr)
	}
	// The template above still says :latest; ConfigureDozzle must rewrite
	// the image line to the pinned ImageDozzle constant.
	if !strings.Contains(composeStr, "    image: "+core.ImageDozzle+"\n") || strings.Contains(composeStr, ":latest") {
		t.Errorf("Expected the image line to be rewritten to %s, got: %s", core.ImageDozzle, composeStr)
	}
	if !strings.Contains(composeStr, "net.chemotion.orc.managed=true") {
		t.Errorf("Expected the dozzle container to carry the net.chemotion.orc.managed=true marker label, got: %s", composeStr)
	}

	// Case 2: Configure Dozzle without scoping
	err = ConfigureDozzle(8081, false)
	if err != nil {
		t.Fatalf("ConfigureDozzle failed: %v", err)
	}

	composeBytes, _ = os.ReadFile(composeFile)
	composeStr = string(composeBytes)
	if strings.Contains(composeStr, "DOZZLE_FILTER") {
		t.Errorf("Did not expect DOZZLE_FILTER environment variable in compose.yml")
	}
	if !strings.Contains(composeStr, "      - DOZZLE_BASE="+core.DozzleBasePath+"\n") {
		t.Errorf("Expected DOZZLE_BASE to survive --scope-all (the dashboard proxies Dozzle under it), got: %s", composeStr)
	}
	if !strings.Contains(composeStr, "net.chemotion.orc.component=dozzle") {
		t.Errorf("Expected the component=dozzle label to survive stripping the scope environment block, got: %s", composeStr)
	}
	if !strings.Contains(composeStr, `- "127.0.0.1:8081:8080"`) {
		t.Errorf("Expected port mapping to be 127.0.0.1:8081:8080, got: %s", composeStr)
	}
	if strings.Contains(composeStr, core.InstallationLabel) {
		t.Errorf("no installation key yet, but a label: %s", composeStr)
	}

	// Case 3: the container and its network carry the installation's label
	seed, id, _ := core.NewInstallationKey()
	if err := core.SetInstallation(seed, nil); err != nil {
		t.Fatal(err)
	}
	if err := ConfigureDozzle(8081, true); err != nil {
		t.Fatalf("ConfigureDozzle failed: %v", err)
	}
	composeBytes, _ = os.ReadFile(composeFile)
	label := core.InstallationLabel + "=" + id
	if want := "      - net.chemotion.orc.managed=true\n      - " + label + "\n"; !strings.Contains(string(composeBytes), want) {
		t.Errorf("the container lacks %s:\n%s", label, composeBytes)
	}
	if want := "networks:\n  default:\n    labels:\n      - " + label + "\n"; !strings.HasSuffix(string(composeBytes), want) {
		t.Errorf("the network lacks %s:\n%s", label, composeBytes)
	}
	// its own compose project per installation: two installations on one
	// host each run their Dozzle (the second must not replace the first's)
	if want := "name: " + core.ToolProjectPrefix + "dozzle-" + id[:core.InstallationProxyIDChars] + "\n"; !strings.HasPrefix(string(composeBytes), want) {
		t.Errorf("the project isn't named %q:\n%s", want, composeBytes)
	}
}

func TestDozzleURL(t *testing.T) {
	tempDir := t.TempDir()
	origPwd, _ := os.Getwd()
	_ = os.Chdir(tempDir)
	defer func() {
		_ = os.Chdir(origPwd)
	}()

	origWorkDir := core.WorkDir
	origConf := core.Conf
	origDefaultConfigsFS := config.DefaultConfigsFS
	core.WorkDir = *pathlib.NewPath(".")
	core.Conf = core.NewSafeViper()
	config.DefaultConfigsFS = fstest.MapFS{
		"payload/compose/dozzle.yml": &fstest.MapFile{Data: []byte(dozzleComposeTestTemplate)},
	}
	defer func() {
		core.WorkDir = origWorkDir
		core.Conf = origConf
		config.DefaultConfigsFS = origDefaultConfigsFS
	}()

	if _, err := Tool.URL(); err == nil {
		t.Error("expected an error before Dozzle is configured, got nil")
	}

	if err := ConfigureDozzle(9090, true); err != nil {
		t.Fatalf("ConfigureDozzle failed: %v", err)
	}
	url, err := Tool.URL()
	if err != nil {
		t.Fatalf("URL failed after configuring: %v", err)
	}
	if url != "http://127.0.0.1:9090/dozzle/" {
		t.Errorf("expected http://127.0.0.1:9090/dozzle/, got %s", url)
	}
}

// TestDozzlePayloadPinMatchesConstant keeps the checked-in
// payload/compose/dozzle.yml honest: its image line must carry the same
// pinned tag as ImageDozzle (ConfigureDozzle rewrites it anyway, but the
// file should not advertise a different version to someone reading it).
func TestDozzlePayloadPinMatchesConstant(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "payload", "compose", "dozzle.yml"))
	if err != nil {
		t.Fatalf("reading payload/compose/dozzle.yml: %v", err)
	}
	if !strings.Contains(string(b), "    image: "+core.ImageDozzle+"\n") {
		t.Errorf("payload/compose/dozzle.yml does not pin %s; got:\n%s", core.ImageDozzle, b)
	}
}

// The payload's port mapping and DozzleDefaultPort (what the CLI and the
// dashboard offer) must agree.
func TestDozzlePayloadPortMatchesDefault(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "payload", "compose", "dozzle.yml"))
	if err != nil {
		t.Fatalf("reading payload/compose/dozzle.yml: %v", err)
	}
	if want := fmt.Sprintf(`"127.0.0.1:%d:8080"`, core.DozzleDefaultPort); !strings.Contains(string(b), want) {
		t.Errorf("payload/compose/dozzle.yml does not map %s; got:\n%s", want, b)
	}
}

// The payload serves Dozzle under the path the dashboard proxies it at.
func TestDozzlePayloadBasePath(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "payload", "compose", "dozzle.yml"))
	if err != nil {
		t.Fatalf("reading payload/compose/dozzle.yml: %v", err)
	}
	if !strings.Contains(string(b), "      - DOZZLE_BASE="+core.DozzleBasePath+"\n") {
		t.Errorf("payload/compose/dozzle.yml does not set DOZZLE_BASE=%s; got:\n%s", core.DozzleBasePath, b)
	}
}

// ConfigureDozzle sets DOZZLE_BASE from the constant, whatever the template says.
func TestConfigureDozzleSetsTheBasePath(t *testing.T) {
	dir := dozzleLogTestSetup(t)
	config.DefaultConfigsFS = fstest.MapFS{
		"payload/compose/dozzle.yml": &fstest.MapFile{Data: []byte(strings.Replace(dozzleComposeTestTemplate, "DOZZLE_BASE=/dozzle", "DOZZLE_BASE=/elsewhere", 1))},
	}
	if err := ConfigureDozzle(8090, true); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "dozzle", core.ComposeFilename))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "      - DOZZLE_BASE="+core.DozzleBasePath+"\n") {
		t.Errorf("DOZZLE_BASE not set to %s:\n%s", core.DozzleBasePath, got)
	}
}

// Dozzle comes up ready to use: no setup wizard, nothing it could do to a
// container, and no calls to the outside. Each is written out, also where it
// is Dozzle's default, so that an update of the image can't change it.
func TestDozzlePayloadPreset(t *testing.T) {
	template, err := os.ReadFile(filepath.Join("..", "..", "payload", "compose", "dozzle.yml"))
	if err != nil {
		t.Fatalf("reading payload/compose/dozzle.yml: %v", err)
	}
	dir := dozzleLogTestSetup(t)
	config.DefaultConfigsFS = fstest.MapFS{"payload/compose/dozzle.yml": &fstest.MapFile{Data: template}}
	for _, scoped := range []bool{true, false} {
		if err := ConfigureDozzle(core.DozzleDefaultPort, scoped); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(dir, "dozzle", core.ComposeFilename))
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			"DOZZLE_DISABLE_SETUP_WIZARD=true",
			"DOZZLE_AUTH_PROVIDER=none",
			"DOZZLE_ENABLE_SHELL=false",
			"DOZZLE_ENABLE_ACTIONS=false",
			"DOZZLE_ENABLE_MCP=false",
			"DOZZLE_NO_ANALYTICS=true",
			"DOZZLE_RELEASE_CHECK_MODE=manual",
			"DOZZLE_IMAGE_CHECK_MODE=off",
		} {
			if !strings.Contains(string(got), "      - "+want+"\n") {
				t.Errorf("scoped=%t: %s is not set:\n%s", scoped, want, got)
			}
		}
	}
}

// Dozzle's port sits next to the dashboard's, below the ranges the systems
// take for outgoing connections (Linux from 32768, Windows from 49152).
func TestDozzleDefaultPortIsOutOfTheWay(t *testing.T) {
	if last := core.DozzleDefaultPort + core.ToolPortTries - 1; last >= 32768 {
		t.Errorf("the ports tried for Dozzle reach %d, into the range for outgoing connections", last)
	}
	if core.DozzleDefaultPort != core.DashboardPort+1 {
		t.Errorf("DozzleDefaultPort = %d, want the port after the dashboard's %d", core.DozzleDefaultPort, core.DashboardPort)
	}
}
