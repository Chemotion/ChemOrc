package dozzle

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/config"
)

// dozzleLogTestSetup puts the work folder in a temp dir and returns its
// absolute path.
func dozzleLogTestSetup(t *testing.T) string {
	t.Helper()
	coretest.WithTestHome(t)
	dir := t.TempDir()
	origWorkDir, origConf, origFS := core.WorkDir, core.Conf, config.DefaultConfigsFS
	core.WorkDir = dir
	core.Conf = core.NewSafeViper()
	config.DefaultConfigsFS = fstest.MapFS{
		"payload/compose/dozzle.yml": &fstest.MapFile{Data: []byte(dozzleComposeTestTemplate)},
	}
	t.Cleanup(func() {
		core.WorkDir, core.Conf, config.DefaultConfigsFS = origWorkDir, origConf, origFS
	})
	return dir
}

// The Dozzle compose project also runs a busybox container that tails
// chemOrc's log file (read-only), with chemOrc's managed labels, so the log
// shows in Dozzle beside the services' logs. Golden: the whole file.
func TestConfigureDozzleWritesTheLogContainer(t *testing.T) {
	dir := dozzleLogTestSetup(t)
	user := ""
	if uid := os.Getuid(); uid >= 0 {
		user = fmt.Sprintf("    user: \"%d:%d\"\n", uid, os.Getgid())
	}

	if err := ConfigureDozzle(8090, true); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "dozzle", core.ComposeFilename))
	if err != nil {
		t.Fatal(err)
	}
	want := `services:
  dozzle:
    image: ` + core.ImageDozzle + `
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
  chemorc-log:
    image: ` + core.ImageBusybox + `
    container_name: chemorc-log
    restart: always
    init: true
` + user + `    network_mode: none
    read_only: true
    cap_drop: [ALL]
    command: ["tail", "-n", "200", "-F", "/chemorc/chem_orc.log"]
    volumes:
      - type: bind
        source: '` + filepath.Join(dir, core.LogFolder) + `'
        target: /chemorc
        read_only: true
    labels:
      - net.chemotion.orc.component=dozzle-log
      - net.chemotion.orc.managed=true
`
	if string(got) != want {
		t.Errorf("compose file:\n%s\nwant:\n%s", got, want)
	}
	// the log folder is mounted, not the file or the work folder: tail -F then follows the
	// name across a rotation (a single-file mount stays on the old inode)
	if strings.Contains(string(got), "target: /chemorc/chem_orc.log") {
		t.Error("the log file is mounted by itself")
	}
}

func TestConfigureDozzleLogContainerKeepsItsFileAndTheInstallationLabel(t *testing.T) {
	dir := dozzleLogTestSetup(t)
	logFile := filepath.Join(dir, core.LogFolder, core.LogFilename)
	_ = os.MkdirAll(filepath.Dir(logFile), core.LogFolderMode)
	if err := os.WriteFile(logFile, []byte("a log line\n"), 0600); err != nil {
		t.Fatal(err)
	}
	seed, id, _ := core.NewInstallationKey()
	if err := core.SetInstallation(seed, nil); err != nil {
		t.Fatal(err)
	}

	if err := ConfigureDozzle(8090, false); err != nil { // --scope-all
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(logFile); string(data) != "a log line\n" {
		t.Errorf("the log file was changed: %q", data)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "dozzle", core.ComposeFilename))
	got := string(raw)
	label := core.InstallationLabel + "=" + id
	logPart := got[strings.Index(got, "  chemorc-log:"):]
	for _, want := range []string{
		"    image: " + core.ImageBusybox + "\n",
		"    container_name: chemorc-log-" + id[:core.InstallationProxyIDChars] + "\n",
		"        read_only: true\n",
		"    network_mode: none\n",
		"    cap_drop: [ALL]\n",
		"    init: true\n", // tail as process 1 ignores SIGTERM: every stop would wait the full timeout
		"      - net.chemotion.orc.component=dozzle-log\n      - net.chemotion.orc.managed=true\n      - " + label + "\n",
	} {
		if !strings.Contains(logPart, want) {
			t.Errorf("the log container lacks %q:\n%s", want, logPart)
		}
	}
	// the Dozzle image line keeps Dozzle's pin, the log's keeps busybox's
	if !strings.Contains(got, "    image: "+core.ImageDozzle+"\n") || strings.Count(got, "image: ") != 2 {
		t.Errorf("images:\n%s", got)
	}
	if !strings.HasSuffix(got, "networks:\n  default:\n    labels:\n      - "+label+"\n") {
		t.Errorf("the network lacks the installation label:\n%s", got)
	}
}

// Uninstall, cleanup and the image record find the log container through the
// companion registry: its component label and its image.
func TestDozzleCompanionCoversTheLogContainer(t *testing.T) {
	c := core.DozzleCompanion
	var found bool
	for _, component := range c.Components() {
		found = found || component == core.DozzleLogComponent
	}
	if !found {
		t.Errorf("components %v lack %s", c.Components(), core.DozzleLogComponent)
	}
	var kept bool
	for _, image := range c.Images {
		kept = kept || image == core.ImageBusybox
	}
	if !kept {
		t.Errorf("images %v lack %s", c.Images, core.ImageBusybox)
	}
}

func TestConfigureDozzleDryRunCreatesNoLogFile(t *testing.T) {
	dir := dozzleLogTestSetup(t)
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	if err := ConfigureDozzle(8090, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "dozzle")); err == nil {
		t.Error("a dry run wrote Dozzle's folder")
	}
}
