package engine

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/chigopher/pathlib"
)

// copyTestAdmin is an admin file with entries tied to its instance and a
// tag that must survive the copy.
const copyTestAdmin = "services:\n  eln:\n    container_name: chemotion-main\n    ports: !override\n      - \"8080:4000\"\n    environment:\n      - MY_SETTING=1\n"

// writeTestSet writes a restorable snapshot set of internal (ELN version)
// into backups/: dump, data and, unless composeFiles is nil, a compose
// archive holding composeFiles. It returns the set's stamp.
func writeTestSet(t *testing.T, internal, version string, age time.Duration, composeFiles map[string]string) string {
	t.Helper()
	dir := core.WorkDir.Join(core.InstancesWord, internal, core.InstanceBackupFolder)
	if err := dir.MkdirAll(); err != nil {
		t.Fatal(err)
	}
	stamp := time.Now().Add(-age).Format(core.FileStampLayout)
	prefix := filepath.Join(dir.String(), internal+"-"+version+"-"+stamp)
	_ = os.WriteFile(prefix+core.SnapshotDBSuffix, coretest.FakeDumpGz(), 0600)
	_ = os.WriteFile(prefix+core.SnapshotDataSuffix, coretest.FakeTarGz("d"), 0600)
	coretest.WriteFullSetParts(t, prefix)
	if composeFiles != nil {
		src := filepath.Join(t.TempDir(), core.InstancesWord, internal)
		if err := os.MkdirAll(src, 0700); err != nil {
			t.Fatal(err)
		}
		for name, content := range composeFiles {
			if err := os.WriteFile(filepath.Join(src, name), []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := backup.WriteComposeArchive("x", src, prefix+core.SnapshotComposeSuffix); err != nil {
			t.Fatal(err)
		}
	}
	return stamp
}

// onlyPin makes version the one ELN line this release pins (url: a local
// compose file of it), as a later release that pins only 4.1 would.
func onlyPin(t *testing.T, version string) {
	t.Helper()
	origOrder, origURLs := core.OrderVersions, core.ElnComposeURLs
	t.Cleanup(func() { core.OrderVersions, core.ElnComposeURLs = origOrder, origURLs })
	pinned := core.WorkDir.Join("pinned-compose.yml").String()
	if err := os.WriteFile(pinned, []byte("services:\n  eln:\n    image: eln-test:"+version+"\n    ports:\n      - \"4000:4000\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	core.OrderVersions = []string{version}
	core.ElnComposeURLs = map[string]string{version: pinned}
}

// decisions are the log lines with a "decision" field.
func decisions(t *testing.T, lines []map[string]any) map[string][]map[string]any {
	found := map[string][]map[string]any{}
	for _, line := range lines {
		if d, ok := line["decision"].(string); ok {
			found[d] = append(found[d], line)
		}
	}
	return found
}

func readInstanceFile(t *testing.T, givenName, file string) string {
	t.Helper()
	path := core.WorkDir.Join(core.InstancesWord, core.GetInternalName(givenName), file).String()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%s of %s: %v", file, givenName, err)
	}
	if file == core.AdminComposeFilename {
		if info, _ := os.Stat(path); info.Mode().Perm() != core.PrivateFileMode {
			t.Errorf("%s of %s has mode %o, want %o", file, givenName, info.Mode().Perm(), core.PrivateFileMode)
		}
	}
	return string(content)
}

// A rollback takes the snapshot's own compose.yml, so a release that pins
// only 4.1 still rolls back a failed 4.0 → 4.1 upgrade, and copies the
// admin's file whole, its entries tied to the failed instance labelled.
func TestRollbackTakesTheSnapshotsComposeFiles(t *testing.T) {
	coretest.DuplicateTestSetup(t, "main")
	onlyPin(t, "4.1.0")
	buf, _ := coretest.CaptureLog(t)
	stamp := writeTestSet(t, "main-123", "4.0.2", time.Hour, map[string]string{
		core.ComposeFilename:      "services:\n  eln:\n    image: eln-test:4.0.2\n    ports:\n      - \"4000:4000\"\n",
		core.OrcComposeFilename:   "name: main-123\nservices: {}\n",
		core.AdminComposeFilename: copyTestAdmin,
	})

	used, err := rollbackViaReplace(t, "rb")
	if err != nil || used != stamp {
		t.Fatalf("restore = %s, %v; want %s", used, err, stamp)
	}
	if compose := readInstanceFile(t, "rb", core.ComposeFilename); !strings.Contains(compose, "eln-test:4.0.2") {
		t.Errorf("the rollback's compose.yml is not the snapshot's:\n%s", compose)
	}
	admin := readInstanceFile(t, "rb", core.AdminComposeFilename)
	for _, want := range []string{"container_name: chemotion-main # tied to \"retired-main-20261207\": same container_name", "ports: !override", "- \"8080:4000\" # tied to \"retired-main-20261207\": same host port", "- MY_SETTING=1"} {
		if !strings.Contains(admin, want) {
			t.Errorf("the copied admin file lacks %q:\n%s", want, admin)
		}
	}
	// compose.orc.yml is rebuilt for the new name
	if orc := readInstanceFile(t, "rb", core.OrcComposeFilename); !strings.Contains(orc, "name: "+core.GetInternalName("rb")) {
		t.Errorf("compose.orc.yml not rebuilt for the new instance:\n%s", orc)
	}

	d := decisions(t, coretest.LogLines(t, buf))
	if c := d[core.ComposeFilename]; len(c) != 1 || c[0]["choice"] != "snapshot" || c[0]["eln_version"] != "4.0.2" || c[0]["level"] != "info" {
		t.Errorf("compose.yml decision: %v", c)
	}
	if a := d["admin compose file"]; len(a) != 1 || a[0]["choice"] != "copied" {
		t.Errorf("admin file decision: %v", a)
	}
	if tied := d["tied entry"]; len(tied) != 2 || tied[0]["tied_to"] != "retired-main-20261207" || tied[0]["line"] == nil {
		t.Errorf("tied entries: %v", tied)
	}
}

// The new instance keeps the services the snapshot's compose.orc.yml had
// off; the others are on, all written as the service model.
func TestRollbackCarriesTheServiceModel(t *testing.T) {
	coretest.DuplicateTestSetup(t, "main")
	onlyPin(t, "4.1.0")
	writeTestSet(t, "main-123", "4.0.2", time.Hour, map[string]string{
		core.ComposeFilename:    "services:\n  eln:\n    image: eln-test:4.0.2\n    ports:\n      - \"4000:4000\"\n  spectra:\n    image: s\n  converter:\n    image: c\n",
		core.OrcComposeFilename: "name: main-123\nservices:\n  spectra: !reset null\n",
	})
	if _, err := rollbackViaReplace(t, "rb"); err != nil {
		t.Fatal(err)
	}
	models, err := core.ServiceModels("rb")
	if err != nil {
		t.Fatal(err)
	}
	if models["spectra"].Enabled || !models["converter"].Enabled || !models["eln"].Enabled {
		t.Errorf("models %+v", models)
	}
	if orc := readInstanceFile(t, "rb", core.OrcComposeFilename); !strings.Contains(orc, "spectra: !reset null") {
		t.Errorf("spectra is not off in compose.orc.yml:\n%s", orc)
	}
}

// Per-link networks carry over: the snapshot's compose.orc.yml declares
// link networks, so the new instance is per-link too (and its own
// compose.orc.yml has them); a snapshot without is shared.
func TestRollbackCarriesTheNetworks(t *testing.T) {
	coretest.DuplicateTestSetup(t, "main")
	onlyPin(t, "4.1.0")
	composeYml := "services:\n  eln:\n    image: eln-test:4.0.2\n    ports:\n      - \"4000:4000\"\n  db:\n    image: d\n"
	writeTestSet(t, "main-123", "4.0.2", time.Hour, map[string]string{
		core.ComposeFilename:    composeYml,
		core.OrcComposeFilename: "name: main-123\nservices: {}\nnetworks:\n  link-eln-worker-db:\n    internal: true\n",
	})
	if _, err := rollbackViaReplace(t, "rb"); err != nil {
		t.Fatal(err)
	}
	if got := core.InstanceNetworks("rb"); got != core.NetworksPerLink {
		t.Errorf("networks of the rollback = %q", got)
	}
	if orc := readInstanceFile(t, "rb", core.OrcComposeFilename); !strings.Contains(orc, "link-eln-worker-db:") {
		t.Errorf("no link networks in compose.orc.yml:\n%s", orc)
	}
	if got := core.Conf.GetString(core.NetworksKey("main")); got == core.NetworksPerLink {
		t.Error("the source instance was changed")
	}
}

// Minimal privileges carry over: the snapshot's compose.orc.yml has the
// keys, so the new instance is minimal too, with the keys in its own file.
func TestRollbackCarriesThePrivileges(t *testing.T) {
	coretest.DuplicateTestSetup(t, "main")
	onlyPin(t, "4.1.0")
	composeYml := "services:\n  eln:\n    image: eln-test:4.0.2\n    ports:\n      - \"4000:4000\"\n  db:\n    image: d\n"
	writeTestSet(t, "main-123", "4.0.2", time.Hour, map[string]string{
		core.ComposeFilename:    composeYml,
		core.OrcComposeFilename: "name: main-123\nservices:\n  db:\n    cap_drop: [ALL]\n",
	})
	if _, err := rollbackViaReplace(t, "rb"); err != nil {
		t.Fatal(err)
	}
	if got := core.InstancePrivileges("rb"); got != core.PrivilegesMinimal {
		t.Errorf("privileges of the rollback = %q", got)
	}
	if orc := readInstanceFile(t, "rb", core.OrcComposeFilename); !strings.Contains(orc, "no-new-privileges") {
		t.Errorf("no privilege keys in compose.orc.yml:\n%s", orc)
	}
	if got := core.InstancePrivileges("main"); got == core.PrivilegesMinimal {
		t.Error("the source instance was changed")
	}
}

// A snapshot records each service's image: compose.orc.yml, with the
// model's pins, is a member of its compose archive as it is (beside
// compose.config.yml when Docker can produce it), and reads back as the
// model.
func TestSnapshotRecordsPinnedImages(t *testing.T) {
	coretest.CoreTestFixture(t)
	origExec := core.ExecCommandDir
	t.Cleanup(func() { core.ExecCommandDir = origExec })
	core.ExecCommandDir = func(string, io.Reader, string, ...string) ([]byte, error) {
		return nil, errors.New("no docker in tests")
	}
	writeTestSet(t, "main-123", "4.0.2", time.Hour, map[string]string{
		core.ComposeFilename:    "services:\n  eln:\n    image: e:4.0.2\n  spectra:\n    image: s:1\n",
		core.OrcComposeFilename: "services:\n  spectra:\n    image: s:2\n",
	})
	matches, _ := filepath.Glob(core.WorkDir.Join(core.InstancesWord, "main-123", core.InstanceBackupFolder, "*"+core.SnapshotComposeSuffix).String())
	if len(matches) != 1 {
		t.Fatalf("archives %v", matches)
	}
	members, err := backup.ReadComposeArchive(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	models, err := compose.ServiceModelFromOrc(members[core.OrcComposeFilename])
	if err != nil || models["spectra"].Image != "s:2" {
		t.Errorf("models %+v, %v", models, err)
	}
}

// A snapshot whose compose file installs ELN 3 is refused: no way back to
// ELN 3 (security), whatever its file name says.
func TestRollbackRefusesAnELN3ComposeFile(t *testing.T) {
	coretest.DuplicateTestSetup(t, "main")
	writeTestSet(t, "main-123", "4.0.2", time.Hour, map[string]string{
		core.ComposeFilename: "services:\n  eln:\n    image: eln-test:3.1.5\n",
	})
	if _, err := rollbackViaReplace(t, "rb3"); err == nil || !strings.Contains(err.Error(), core.MinimumELNVersion) {
		t.Errorf("rollback into ELN 3 = %v, want a refusal", err)
	}
	if core.Conf.IsSet(core.JoinKey(core.InstancesWord, "rb3", "name")) {
		t.Error("the refused rollback left an instance")
	}
}

// A snapshot from before the compose files were stored: compose.yml as
// before (the supported release of its line), an empty admin file, and one
// warning saying so.
func TestRollbackOfAnOldSnapshot(t *testing.T) {
	coretest.DuplicateTestSetup(t, "main")
	onlyPin(t, "4.0.2")
	buf, _ := coretest.CaptureLog(t)
	writeTestSet(t, "main-123", "4.0.1", time.Hour, nil)

	if _, err := rollbackViaReplace(t, "rbold"); err != nil {
		t.Fatal(err)
	}
	if compose := readInstanceFile(t, "rbold", core.ComposeFilename); !strings.Contains(compose, "eln-test:4.0.2") {
		t.Errorf("compose.yml of an old snapshot's rollback:\n%s", compose)
	}
	if admin := readInstanceFile(t, "rbold", core.AdminComposeFilename); admin != core.AdminComposeContent {
		t.Errorf("admin file of an old snapshot's rollback:\n%s", admin)
	}
	warnings := 0
	for _, line := range coretest.LogLines(t, buf) {
		if line["level"] == "warn" && strings.Contains(line["message"].(string), "predates") {
			warnings++
		}
	}
	if warnings != 1 {
		t.Errorf("%d warnings that the snapshot predates the compose files, want 1:\n%s", warnings, buf.String())
	}
	if c := decisions(t, coretest.LogLines(t, buf))[core.ComposeFilename]; len(c) != 1 || c[0]["choice"] != "supported release" {
		t.Errorf("compose.yml decision: %v", c)
	}
}

// An old snapshot of the built-in release's line, with the embedded
// payload there, is recreated from the built-in compose file: nothing is
// downloaded, so it works air-gapped.
func TestRollbackOfAnOldSnapshotUsesTheBuiltInFile(t *testing.T) {
	coretest.DuplicateTestSetup(t, "main")
	onlyPin(t, core.LatestForThisCLIRelease)
	origFS, origDownload := config.DefaultConfigsFS, core.DownloadFile
	t.Cleanup(func() { config.DefaultConfigsFS, core.DownloadFile = origFS, origDownload })
	builtIn := "services:\n  eln:\n    image: eln-builtin:" + core.LatestForThisCLIRelease + "\n    ports:\n      - \"4000:4000\"\n"
	config.DefaultConfigsFS = fstest.MapFS{"payload/compose.yml": &fstest.MapFile{Data: []byte(builtIn)}}
	core.DownloadFile = func(fileURL, _ string) (pathlib.Path, error) {
		t.Errorf("the recreate downloaded %s", fileURL)
		return pathlib.Path{}, errors.New("no network")
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)
	buf, _ := coretest.CaptureLog(t)
	writeTestSet(t, "main-123", "4.0.1", time.Hour, nil)

	if _, err := rollbackViaReplace(t, "rbemb"); err != nil {
		t.Fatal(err)
	}
	if compose := readInstanceFile(t, "rbemb", core.ComposeFilename); !strings.Contains(compose, "eln-builtin:"+core.LatestForThisCLIRelease) {
		t.Errorf("compose.yml is not the built-in file:\n%s", compose)
	}
	c := decisions(t, coretest.LogLines(t, buf))[core.ComposeFilename]
	if len(c) != 1 || c[0]["choice"] != "supported release" || c[0]["source"] != ComposeSourceBuiltIn {
		t.Errorf("compose.yml decision: %v", c)
	} else if reason, _ := c[0]["source_reason"].(string); !strings.Contains(reason, "no download") {
		t.Errorf("compose.yml decision reason: %q", reason)
	}
}

// A duplicate copies the source's admin file whole, labelled.
func TestDuplicateCopiesTheSourcesAdminFile(t *testing.T) {
	internal := coretest.DuplicateTestSetup(t, "src")
	labels := "services:\n  eln:\n    labels:\n      - traefik.http.routers.src.rule=Host(`src.example.org`)\n"
	if err := os.WriteFile(core.WorkDir.Join(core.InstancesWord, internal, core.AdminComposeFilename).String(), []byte(labels), 0600); err != nil {
		t.Fatal(err)
	}
	buf, _ := coretest.CaptureLog(t)
	if err := InstanceDuplicate("src", "dup", false); err != nil {
		t.Fatal(err)
	}
	admin := readInstanceFile(t, "dup", core.AdminComposeFilename)
	if !strings.Contains(admin, "Host(`src.example.org`) # tied to \"src\": same Traefik router") {
		t.Errorf("the duplicate's admin file:\n%s", admin)
	}
	d := decisions(t, coretest.LogLines(t, buf))
	if c := d[core.ComposeFilename]; len(c) != 1 || c[0]["choice"] != "source" {
		t.Errorf("compose.yml decision: %v", c)
	}
	if a := d["admin compose file"]; len(a) != 1 || a[0]["from"] != "source" {
		t.Errorf("admin file decision: %v", a)
	}
}

// Restoring into a new instance from a set's files: the compose file the
// user named wins over the set's; the admin file is the set's.
func TestRestoreToNewWithANamedComposeFile(t *testing.T) {
	coretest.DuplicateTestSetup(t, "main")
	stamp := writeTestSet(t, "main-123", "4.0.2", time.Hour, map[string]string{
		core.ComposeFilename:      "services:\n  eln:\n    image: eln-test:4.0.2\n",
		core.AdminComposeFilename: copyTestAdmin,
	})
	named := core.WorkDir.Join("named.yml").String()
	_ = os.WriteFile(named, []byte("services:\n  eln:\n    image: eln-test:4.0.9\n    ports:\n      - \"4000:4000\"\n"), 0644)
	prefix := core.WorkDir.Join(core.InstancesWord, "main-123", core.InstanceBackupFolder, "main-123-4.0.2-"+stamp).String()
	details := map[string]string{"givenName": "fromfile", "name": "fromfile-1", "accessAddress": "http://localhost", "use": named, DetailUseExplicit: "true"}
	if err := InstanceRestore(details, prefix+core.SnapshotDBSuffix, prefix+core.SnapshotDataSuffix, ""); err != nil {
		t.Fatal(err)
	}
	if compose := readInstanceFile(t, "fromfile", core.ComposeFilename); !strings.Contains(compose, "eln-test:4.0.9") {
		t.Errorf("the named compose file was not used:\n%s", compose)
	}
	// no project name in the set: the label names the old instance generically
	if admin := readInstanceFile(t, "fromfile", core.AdminComposeFilename); !strings.Contains(admin, "# tied to \"the old instance\": same container_name") {
		t.Errorf("the set's admin file was not copied:\n%s", admin)
	}
}
