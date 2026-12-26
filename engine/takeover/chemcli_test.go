package takeover

// This file is part of the chemCLI 0.2 takeover, which is deprecated: remove
// it once chemOrc is the standard (docs/development/removing-the-takeover.md, "Removing the
// chemCLI takeover").

import (
	"archive/tar"
	"compress/gzip"
	"flag"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/config"
)

// The fixture testdata/chemcli-0.2.33 is a chemCLI 0.2.33 folder as that
// release leaves it (../existing_version, branch version-0.2): chem_cli.yml
// and each instance's docker-compose.cli.yml written by viper (as
// writeConfig and createExtendedCompose do), the release's compose files,
// chemCLI's log, backup.sh, shared/pullin with .env and config files, and
// shared/backup with backups. "main" was made with ELN 3.1.4 and upgraded
// to 4.0.2 (old.<stamp>.docker-compose.yml, every service of the new
// compose file labelled, as root-instance-upgrade.go does); "legacy" runs
// ELN 3.1.4. "proxied" (ELN 4.0.2) is shaped like the instances of a
// production site behind its own Traefik: its admin added routing labels
// and the external network proxy6 to eln in docker-compose.cli.yml, with a
// top-level `networks: !override` that declares it, and kept copies of
// that file (.chemcli, .pre-upgrade) next to two old compose files.
const takeoverFixture = "testdata/chemcli-0.2.33"

const (
	fixtureMain    = coretest.ChemCLIFixtureMain
	fixtureLegacy  = coretest.ChemCLIFixtureLegacy
	fixtureProxied = coretest.ChemCLIFixtureProxied
)

// proxiedRouting are the hand-added Traefik labels of the proxied instance.
var proxiedRouting = []string{"traefik.enable=true", "traefik.docker.network=proxy6", "traefik.http.routers.Rproxied.entrypoints=websecure", "traefik.http.routers.Rproxied.rule=Host(`proxied.eln.example.org`)"}

// takeoverUpstream holds the upstream compose files chemCLI 0.2.33 knew,
// by commit (copied from its repository), for the fixture's ELN versions.
const takeoverUpstream = "testdata/chemcli-upstream"

// upstreamDown are the ELN versions whose upstream compose file can't be
// fetched in this test (takeoverFolder resets it).
var upstreamDown map[string]bool

// takeoverFolder makes WorkDir a copy of the fixture, with the upstream
// compose files served through the download seam.
func takeoverFolder(t *testing.T) string {
	t.Helper()
	dir := coretest.ChemCLIFolder(t, takeoverFixture)
	upstreamDown = coretest.StubChemCLIUpstream(t, takeoverUpstream)
	// the takeover's embedded copies, from the repository's payload
	origFS := config.DefaultConfigsFS
	t.Cleanup(func() { config.DefaultConfigsFS = origFS })
	config.DefaultConfigsFS = os.DirFS("../..")
	return dir
}

// sameTree fails the test with every difference between two snapshots
// (SnapshotTree, DiffTrees: content, mode, created and deleted paths).
func sameTree(t *testing.T, want, got map[string]coretest.TreeEntry) {
	t.Helper()
	if diffs := coretest.DiffTrees(want, got, nil); len(diffs) > 0 {
		t.Errorf("the folder changed:\n%s", strings.Join(diffs, "\n"))
	}
}

// fakeChemCLIDocker answers `docker ps` for chemCLI's label: the instances
// (internal names) in running have a running container. Every command is
// recorded.
type fakeChemCLIDocker struct {
	running map[string]bool
	psErr   error
	calls   []string
}

func stubChemCLIDocker(t *testing.T, running ...string) *fakeChemCLIDocker {
	t.Helper()
	fake := &fakeChemCLIDocker{running: map[string]bool{}}
	for _, name := range running {
		fake.running[name] = true
	}
	origExec := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = origExec })
	core.ExecCommand = func(_ io.Reader, name string, args ...string) ([]byte, error) {
		fake.calls = append(fake.calls, name+" "+strings.Join(args, " "))
		if name == core.Virtualizer && len(args) > 2 && args[0] == "ps" {
			if fake.psErr != nil {
				return []byte("Cannot connect to the Docker daemon"), fake.psErr
			}
			instance := strings.TrimPrefix(args[2], "label="+core.ChemCLILabelProject+"=")
			if fake.running[instance] {
				return []byte(instance + "-eln-1\n" + instance + "-db-1\n"), nil
			}
			return nil, nil
		}
		return nil, nil
	}
	return fake
}

func TestPreviewChemCLITakeover(t *testing.T) {
	dir := takeoverFolder(t)
	stubChemCLIDocker(t, fixtureMain)
	backup := filepath.Join(dir, core.InstancesWord, fixtureLegacy, "shared", "backup")
	origOwned := core.OwnedByCurrentUser
	t.Cleanup(func() { core.OwnedByCurrentUser = origOwned })
	core.OwnedByCurrentUser = func(path string) (bool, error) { return path != backup, nil }
	before := coretest.SnapshotTree(t, dir)

	p, err := PreviewChemCLITakeover()
	if err != nil {
		t.Fatal(err)
	}
	url := func(version string) string {
		return core.ChemCLIComposeURLPrefix + core.ChemCLIComposeCommits[version] + core.ChemCLIComposeURLSuffix
	}
	chemCLI := func(services int, secrets string) []string {
		return []string{
			"project name " + "",
			core.ToSprintf("its project label on %d services (now chemOrc's)", services),
			"its project label on 4 volumes (kept: a volume's labels can't change)",
			"the secrets and PUBLIC_URL of " + secrets,
			"its executor service (chemOrc drops it at the first start)",
			"the volume names",
		}
	}
	want := []ChemCLIInstance{
		{GivenName: "legacy", Name: fixtureLegacy, Image: "complat/chemotion:eln-3.1.4", ELNVersion: "3.1.4", BelowMinimum: true,
			UpstreamSource: UpstreamFetched, UpstreamURL: url("3.1.4"),
			ChemCLI: chemCLI(9, "converter, eln, worker"),
			Hand:    []string{"services.eln.environment: PUBLIC_URL=http://eln.lab.example.org:4101"},
			Shadows: []string{"services.eln.environment PUBLIC_URL (your value wins over chemOrc's)"}},
		{GivenName: "main", Name: fixtureMain, Image: "complat/chemotion:eln-4.0.2", ELNVersion: "4.0.2", Running: true,
			UpstreamSource: UpstreamFetched, UpstreamURL: url("4.0.2"),
			ChemCLI: chemCLI(10, "converter, eln, worker")},
		{GivenName: "proxied", Name: fixtureProxied, Image: "complat/chemotion:eln-4.0.2", ELNVersion: "4.0.2",
			UpstreamSource: UpstreamFetched, UpstreamURL: url("4.0.2"),
			ChemCLI: chemCLI(10, "converter, eln, worker"),
			Hand: []string{
				"services.db.restart: always",
				"services.eln.environment: RAILS_LOG_LEVEL=warn, TZ=Europe/Berlin",
				"services.eln.labels: " + strings.Join(proxiedRouting, ", "),
				"services.eln.networks: proxy6",
				"networks: chemotion, proxy6",
			}},
	}
	for i := range want {
		want[i].ChemCLI[0] += want[i].Name
	}
	if len(p.Instances) != len(want) {
		t.Fatalf("instances: %+v", p.Instances)
	}
	for i, in := range p.Instances {
		if in.plan == nil {
			t.Errorf("%s has no plan", in.GivenName)
		}
		in.plan = nil
		if !reflect.DeepEqual(in, want[i]) {
			t.Errorf("instance %d:\n got %#v\nwant %#v", i, in, want[i])
		}
	}
	if got := p.RunningInstances(); !reflect.DeepEqual(got, []string{"main"}) {
		t.Errorf("running = %v", got)
	}
	if got := p.BelowMinimumInstances(); !reflect.DeepEqual(got, []string{"legacy"}) {
		t.Errorf("below the minimum = %v", got)
	}
	proxied := "instances/" + fixtureProxied + "/"
	wantLeftovers := []string{"backup.sh", "chem_cli.log", "instances/" + fixtureMain + "/old.251020101500.docker-compose.yml",
		proxied + "docker-compose.cli.yml.chemcli", proxied + "docker-compose.cli.yml.pre-upgrade", proxied + "old.240611083000.docker-compose.yml", proxied + "old.251020101700.docker-compose.yml"}
	if !reflect.DeepEqual(p.Leftovers, wantLeftovers) {
		t.Errorf("leftovers = %v; want %v", p.Leftovers, wantLeftovers)
	}
	if want := []string{"instances/" + fixtureLegacy + "/shared/backup"}; !reflect.DeepEqual(p.OwnedByOthers, want) {
		t.Errorf("folders of others = %v; want %v", p.OwnedByOthers, want)
	}
	if len(p.Problems) != 0 {
		t.Errorf("problems: %v", p.Problems)
	}
	if p.FreeErr != nil || p.FreeBytes == 0 {
		t.Errorf("free space = %d, %v", p.FreeBytes, p.FreeErr)
	}
	sameTree(t, before, coretest.SnapshotTree(t, dir))
}

// What keeps a folder from being taken over is named, not run into.
func TestPreviewChemCLITakeoverProblems(t *testing.T) {
	dir := takeoverFolder(t)
	stubChemCLIDocker(t)
	main := filepath.Join(dir, core.InstancesWord, fixtureMain)
	if err := os.Rename(filepath.Join(main, core.ChemCLIOverrideFilename), filepath.Join(main, core.OrcComposeFilename)); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(dir, core.InstancesWord, fixtureLegacy)); err != nil {
		t.Fatal(err)
	}
	p, err := PreviewChemCLITakeover()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"the instance folder instances/" + fixtureLegacy + " is missing",
		"instances/" + fixtureMain + "/docker-compose.cli.yml is missing",
		"instances/" + fixtureMain + "/compose.orc.yml already exists",
	}
	if !reflect.DeepEqual(p.Problems, want) {
		t.Errorf("problems:\n got %q\nwant %q", p.Problems, want)
	}
}

// Without Docker's answer the preview can't say what runs: it fails.
func TestPreviewChemCLITakeoverDockerDown(t *testing.T) {
	takeoverFolder(t)
	fake := stubChemCLIDocker(t)
	fake.psErr = coretest.ErrStubFailed
	if _, err := PreviewChemCLITakeover(); err == nil || !strings.Contains(err.Error(), "cannot tell whether the instance") {
		t.Errorf("err = %v", err)
	}
}

// A name in chem_cli.yml that isn't one folder name is a problem, never a
// path to follow.
func TestPreviewChemCLITakeoverBadName(t *testing.T) {
	dir := takeoverFolder(t)
	stubChemCLIDocker(t)
	path := filepath.Join(dir, core.ChemCLI02ConfigFilename)
	content, _ := os.ReadFile(path)
	if err := os.WriteFile(path, []byte(strings.Replace(string(content), "name: "+fixtureLegacy, "name: ../../etc", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := PreviewChemCLITakeover()
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Problems) != 1 || !strings.Contains(p.Problems[0], "names no valid instance folder") {
		t.Errorf("problems = %q", p.Problems)
	}
}

// archiveEntry is a file in the takeover's archive.
type archiveEntry struct {
	Mode    fs.FileMode
	Content string
}

// readTakeoverArchive reads the takeover's archive at path.
func readTakeoverArchive(t *testing.T, path string) map[string]archiveEntry {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	zr, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(zr)
	entries := map[string]archiveEntry{}
	for {
		header, err := tr.Next()
		if err == io.EOF {
			return entries
		}
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		entries[header.Name] = archiveEntry{Mode: header.FileInfo().Mode(), Content: string(content)}
	}
}

// fixedTakeoverClock makes the takeover's stamp 20261205-101112.
func fixedTakeoverClock(t *testing.T) string {
	t.Helper()
	orig := takeoverNow
	t.Cleanup(func() { takeoverNow = orig })
	takeoverNow = func() time.Time { return time.Date(2026, 12, 5, 10, 11, 12, 0, time.Local) }
	return "migration-from-chemCLI-20261205-101112.tar.gz"
}

// The archive holds chem_cli.yml, the compose files, shared/pullin's .env
// and configuration files and the leftovers, each with its content and
// mode; no backups, no volumes. It is readable by its owner only.
func TestChemCLIArchive(t *testing.T) {
	dir := takeoverFolder(t)
	stubChemCLIDocker(t)
	wantName := fixedTakeoverClock(t)
	p, err := PreviewChemCLITakeover()
	if err != nil {
		t.Fatal(err)
	}
	path, err := archiveChemCLIFolder(p, takeoverNow().Format(core.FileStampLayout))
	if err != nil {
		t.Fatal(err)
	}
	if name := filepath.Base(path); name != wantName {
		t.Errorf("archive = %s; want %s", name, wantName)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("the archive's mode is %v; want 0600", info.Mode().Perm())
	}
	entries := readTakeoverArchive(t, path)
	var names []string
	for entry := range entries {
		names = append(names, entry)
	}
	slices.Sort(names)
	main, legacy, proxied := "instances/"+fixtureMain+"/", "instances/"+fixtureLegacy+"/", "instances/"+fixtureProxied+"/"
	want := []string{
		"backup.sh",
		"chem_cli.log",
		"chem_cli.yml",
		legacy + "docker-compose.cli.yml",
		legacy + "docker-compose.yml",
		legacy + "shared/pullin/.env",
		main + "docker-compose.cli.yml",
		main + "docker-compose.yml",
		main + "old.251020101500.docker-compose.yml",
		main + "shared/pullin/.env",
		main + "shared/pullin/config/storage.yml",
		main + "shared/pullin/config/user_props.yml",
		proxied + "docker-compose.cli.yml",
		proxied + "docker-compose.cli.yml.chemcli",
		proxied + "docker-compose.cli.yml.pre-upgrade",
		proxied + "docker-compose.yml",
		proxied + "old.240611083000.docker-compose.yml",
		proxied + "old.251020101700.docker-compose.yml",
		proxied + "shared/pullin/.env",
	}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("archived:\n%s\nwant:\n%s", strings.Join(names, "\n"), strings.Join(want, "\n"))
	}
	for _, entry := range names {
		info, err := os.Stat(filepath.Join(dir, entry))
		if err != nil {
			t.Fatal(err)
		}
		content, _ := os.ReadFile(filepath.Join(dir, entry))
		if got := entries[entry]; got.Content != string(content) || got.Mode != info.Mode() {
			t.Errorf("%s archived with mode %v and %d bytes; it has %v and %d", entry, got.Mode, len(got.Content), info.Mode(), len(content))
		}
	}
}

// An archive is never overwritten, and a failed one leaves nothing behind.
func TestChemCLIArchiveFails(t *testing.T) {
	dir := takeoverFolder(t)
	stubChemCLIDocker(t)
	name := fixedTakeoverClock(t)
	p, err := PreviewChemCLITakeover()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte("an earlier one"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := archiveChemCLIFolder(p, takeoverNow().Format(core.FileStampLayout)); err == nil {
		t.Error("an existing archive was overwritten")
	}
	if content, _ := os.ReadFile(filepath.Join(dir, name)); string(content) != "an earlier one" {
		t.Errorf("the existing archive changed: %q", content)
	}
	partial := filepath.Join(dir, "partial.tar.gz")
	if err := writeChemCLIArchive(partial, []string{core.ChemCLI02ConfigFilename, "instances/gone/docker-compose.yml"}); err == nil || !strings.Contains(err.Error(), "instances/gone/docker-compose.yml") {
		t.Errorf("err = %v", err)
	}
	if _, err := os.Lstat(partial); !os.IsNotExist(err) {
		t.Errorf("a failed archive was left behind: %v", err)
	}
}

// A symlinked folder inside the work folder never takes a restored file out
// of it: the entry is an error and nothing is written outside.
func TestRestoreChemCLIArchiveStaysInWorkDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	coretest.CoreTestFixture(t)
	work, outside := core.WorkDir, t.TempDir()
	if err := os.Symlink(outside, filepath.Join(work, "sub")); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "archive.tar.gz")
	out, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	zw := gzip.NewWriter(out)
	tw := tar.NewWriter(zw)
	for name, body := range map[string]string{"sub/file": "escaped", "plain": "kept"} {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []io.Closer{tw, zw, out} {
		if err := c.Close(); err != nil {
			t.Fatal(err)
		}
	}
	err = restoreChemCLIArchive(archive)
	if err == nil || !strings.Contains(err.Error(), "sub/file") {
		t.Errorf("err = %v, want one naming sub/file", err)
	}
	if entries, _ := os.ReadDir(outside); len(entries) > 0 {
		t.Errorf("a file was written outside the work folder: %v", entries)
	}
	if content, _ := os.ReadFile(filepath.Join(work, "plain")); string(content) != "kept" {
		t.Errorf("plain = %q", content)
	}
}

// updateTakeoverGolden rewrites testdata/chemcli-0.2.33-taken-over from
// what the takeover makes of the fixture: go test ./engine -run
// TestTakeOverChemCLIGolden -update-takeover (then read the diff).
var updateTakeoverGolden = flag.Bool("update-takeover", false, "rewrite the golden result of the chemCLI takeover")

const takeoverGolden = "testdata/chemcli-0.2.33-taken-over"

// takeoverVersionMark stands for core.VersionCLI in the golden files.
const takeoverVersionMark = "<chemOrc version>"

// takeoverKeyMark finds the installation's key and id, new at every
// takeover, in chem_orc.yml and its copy; the golden files say <random>.
var takeoverKeyMark = regexp.MustCompile(`(?m)^(\s*(?:id|key): )\S+$`)

// foreignBackup makes the legacy instance's shared/backup another user's
// (root, as Docker made it for chemCLI) and fakes the busybox chown that
// claims it; it returns the docker commands run.
func foreignBackup(t *testing.T, dir string, chownErr error) *[]string {
	t.Helper()
	backup := filepath.Join(dir, core.InstancesWord, fixtureLegacy, "shared", "backup")
	claimed := false
	origOwned, origExec := core.OwnedByCurrentUser, core.ExecCommand
	t.Cleanup(func() { core.OwnedByCurrentUser, core.ExecCommand = origOwned, origExec })
	core.OwnedByCurrentUser = func(path string) (bool, error) { return path != backup || claimed, nil }
	var calls []string
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		if len(args) > 0 && args[0] == "run" {
			calls = append(calls, name+" "+strings.Join(args, " "))
			if chownErr != nil {
				return []byte("chown: permission denied"), chownErr
			}
			claimed = true
			return nil, nil
		}
		return origExec(stdin, name, args...)
	}
	return &calls
}

// takeOverFixture runs the preview and the takeover on the work folder.
func takeOverFixture(t *testing.T) (ChemCLITakeover, error) {
	t.Helper()
	p, err := PreviewChemCLITakeover()
	if err != nil {
		t.Fatal(err)
	}
	return TakeOverChemCLI(p)
}

// The golden takeover of a chemCLI 0.2.33 folder: every file but the
// archive is compared with testdata/chemcli-0.2.33-taken-over; the archive
// holds the fixture's files as they were.
func TestTakeOverChemCLIGolden(t *testing.T) {
	dir := takeoverFolder(t)
	stubChemCLIDocker(t)
	archiveName := fixedTakeoverClock(t)
	calls := foreignBackup(t, dir, nil)
	before := coretest.SnapshotTree(t, dir)
	original := map[string]string{}
	for _, rel := range []string{"chem_cli.yml", "instances/" + fixtureMain + "/docker-compose.cli.yml", "instances/" + fixtureLegacy + "/docker-compose.yml", "instances/" + fixtureMain + "/shared/pullin/.env"} {
		content, _ := os.ReadFile(filepath.Join(dir, rel))
		original[rel] = string(content)
	}

	done, err := takeOverFixture(t)
	if err != nil {
		t.Fatal(err)
	}
	want := ChemCLITakeover{Archive: archiveName, OldConfig: "old.20261205-101112.chem_cli.yml", BelowMinimum: []string{"legacy"}}
	if !reflect.DeepEqual(done, want) {
		t.Errorf("result = %+v; want %+v", done, want)
	}
	if want := "docker run --rm -v " + filepath.Join(dir, core.InstancesWord, fixtureLegacy, "shared", "backup") + ":/claim " + core.ImageBusybox + " sh -c chown -R"; len(*calls) != 1 || !strings.HasPrefix((*calls)[0], want) {
		t.Errorf("claims = %q; want one starting with %q", *calls, want)
	}

	// The archive: the files as they were, the archive itself 0600.
	entries := readTakeoverArchive(t, filepath.Join(dir, archiveName))
	for rel, content := range original {
		if entries[rel].Content != content {
			t.Errorf("the archive's %s is not the original", rel)
		}
	}
	if info, _ := os.Stat(filepath.Join(dir, archiveName)); info.Mode().Perm() != 0o600 {
		t.Errorf("the archive's mode is %v", info.Mode().Perm())
	}

	// Modes: chem_orc.yml and the override hold secrets; the rest keeps its own.
	after := coretest.SnapshotTree(t, dir)
	for rel, mode := range map[string]fs.FileMode{
		core.DefaultConfigFilepath:                                   0o600,
		"instances/" + fixtureMain + "/" + core.OrcComposeFilename:   0o600,
		"instances/" + fixtureLegacy + "/" + core.OrcComposeFilename: 0o600,
		"instances/" + fixtureMain + "/" + core.ComposeFilename:      before["instances/"+fixtureMain+"/docker-compose.yml"].Mode,
		"instances/" + fixtureMain + "/shared/pullin/.env":           0o600,
		"instances/" + fixtureLegacy + "/shared/pullin/.env":         0o640,
	} {
		if got := after[rel].Mode.Perm(); got != mode.Perm() {
			t.Errorf("mode of %s = %v; want %v", rel, got, mode.Perm())
		}
	}
	// Leftovers are untouched; instance folders didn't move.
	for _, rel := range []string{"backup.sh", "chem_cli.log", "instances/" + fixtureMain + "/old.251020101500.docker-compose.yml"} {
		if after[rel] != before[rel] {
			t.Errorf("%s changed", rel)
		}
	}
	// The backups moved into the backup folder as snapshot sets, as they
	// were but private, so chemOrc lists them.
	for from, to := range map[string]string{
		"instances/" + fixtureMain + "/shared/backup/backup.sql.gz":      "instances/" + fixtureMain + "/backup/" + fixtureMain + "-4.0.2-20251130-090807.sql.gz",
		"instances/" + fixtureMain + "/shared/backup/backup.data.tar.gz": "instances/" + fixtureMain + "/backup/" + fixtureMain + "-4.0.2-20251130-090807.data.tar.gz",
		"instances/" + fixtureLegacy + "/shared/backup/backup.sql.gz":    "instances/" + fixtureLegacy + "/backup/" + fixtureLegacy + "-3.1.4-20251130-090807.sql.gz",
	} {
		if _, still := after[from]; still || after[to].Hash != before[from].Hash || after[to].Mode.Perm() != core.SnapshotFileMode {
			t.Errorf("%s was not moved to %s, private", from, to)
		}
	}

	// Every file but the archive against the golden folder.
	compareTakeoverGolden(t, dir, takeoverGolden, archiveName)

	// chemOrc reads the new folder.
	core.Conf = core.NewSafeViper()
	core.Conf.SetConfigFile(filepath.Join(dir, core.DefaultConfigFilepath))
	if err := core.Conf.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	if got := core.InstancesBelowMinimumELN(); !reflect.DeepEqual(got, []string{"legacy"}) {
		t.Errorf("below the minimum after the takeover: %v", got)
	}
	if name := core.GetInternalName("main"); name != fixtureMain {
		t.Errorf("main's internal name = %q", name)
	}
	// The takeover made the installation's key, with its private copy.
	_, fileID, err := core.ReadInstallationFile(filepath.Join(dir, core.InstallationFilename))
	if id := core.InstallationID(); err != nil || id == "" || fileID != id || core.Conf.GetString("installation.id") != id {
		t.Errorf("installation key: config %q, copy %q (%v)", id, fileID, err)
	}
	if info, _ := os.Stat(filepath.Join(dir, core.InstallationFilename)); info == nil || info.Mode().Perm() != 0o600 {
		t.Error("the key's copy is not private")
	}
}

// A failure after any step of the conversion leaves the folder exactly as
// it was: every file and folder, content and mode, and no archive. The
// owner of the folders it made the user's stays, and the error says so.
func TestTakeOverChemCLIFailureAtEachStep(t *testing.T) {
	for _, step := range []string{takeoverStepClaim, takeoverStepArchive, takeoverStepWrite, takeoverStepConfig, takeoverStepRetire} {
		t.Run(step, func(t *testing.T) {
			dir := takeoverFolder(t)
			stubChemCLIDocker(t)
			fixedTakeoverClock(t)
			foreignBackup(t, dir, nil)
			before := coretest.SnapshotTree(t, dir)
			orig := takeoverFault
			t.Cleanup(func() { takeoverFault = orig })
			takeoverFault = func(at string) error {
				if at == step {
					return coretest.ErrStubFailed
				}
				return nil
			}
			_, err := takeOverFixture(t)
			claimed := "nothing was changed but the owner of instances/" + fixtureLegacy + "/shared/backup, now yours"
			if err == nil || !strings.Contains(err.Error(), "the takeover failed ("+step+")") || !strings.Contains(err.Error(), claimed) {
				t.Fatalf("err = %v", err)
			}
			sameTree(t, before, coretest.SnapshotTree(t, dir))
		})
	}
}

// chemCLI's backups are root's even in a folder that is the user's: they are
// made the user's before they are moved, and nothing else in the folder is. A
// failure of that leaves the folder as it was.
func TestTakeOverChemCLIBackupsOfRoot(t *testing.T) {
	for _, chownErr := range []error{nil, coretest.ErrStubFailed} {
		dir := takeoverFolder(t)
		stubChemCLIDocker(t)
		fixedTakeoverClock(t)
		folder := filepath.Join(dir, core.InstancesWord, fixtureMain, "shared", "backup")
		calls := foreignBackup(t, dir, chownErr)
		claimed := false
		core.OwnedByCurrentUser = func(path string) (bool, error) {
			return claimed || path == folder || filepath.Dir(path) != folder, nil
		}
		exec := core.ExecCommand
		core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
			out, err := exec(stdin, name, args...)
			claimed = claimed || err == nil && args[0] == "run"
			return out, err
		}
		before := coretest.SnapshotTree(t, dir)
		_, err := takeOverFixture(t)
		if len(*calls) != 1 || !strings.Contains((*calls)[0], folder+":/claim") || !strings.Contains((*calls)[0], "backup.data.tar.gz") || strings.Contains((*calls)[0], "-R") {
			t.Errorf("claims = %q", *calls)
		}
		if chownErr == nil {
			if err != nil || !claimed {
				t.Errorf("claimed %v, err = %v", claimed, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), "sudo chown") || !strings.Contains(err.Error(), "nothing was changed") {
			t.Errorf("err = %v", err)
		}
		sameTree(t, before, coretest.SnapshotTree(t, dir))
	}
}

// A folder that was taken over, went back to chemCLI and is taken over again
// still has the copy of its key: it keeps it.
func TestTakeOverChemCLIAgainKeepsTheKey(t *testing.T) {
	takeoverFolder(t)
	stubChemCLIDocker(t)
	fixedTakeoverClock(t)
	key, id, err := core.NewInstallationKey()
	if err != nil {
		t.Fatal(err)
	}
	if err := core.WriteInstallationFile(core.InstallationFilePath(), key, true); err != nil {
		t.Fatal(err)
	}
	if _, err := takeOverFixture(t); err != nil {
		t.Fatal(err)
	}
	conf, err := os.ReadFile(core.WorkPath(core.DefaultConfigFilepath))
	if err != nil || !strings.Contains(string(conf), key.Seed) {
		t.Errorf("chem_orc.yml doesn't hold the key kept (%v)", err)
	}
	if _, got, err := core.ReadInstallationFile(core.InstallationFilePath()); err != nil || got != id {
		t.Errorf("the copy's id = %q, %v; want %q", got, err, id)
	}
}

// A damaged copy of the key is a problem the preview names, before anything
// is stopped; the takeover itself doesn't replace it either.
func TestTakeOverChemCLIDamagedKey(t *testing.T) {
	dir := takeoverFolder(t)
	stubChemCLIDocker(t)
	fixedTakeoverClock(t)
	if err := os.WriteFile(core.InstallationFilePath(), []byte("not a key"), core.PrivateFileMode); err != nil {
		t.Fatal(err)
	}
	before := coretest.SnapshotTree(t, dir)
	p, err := PreviewChemCLITakeover()
	if err != nil || len(p.Problems) != 1 || !strings.Contains(p.Problems[0], "installation's key") {
		t.Fatalf("problems = %q, %v", p.Problems, err)
	}
	p.Problems = nil
	if _, err := TakeOverChemCLI(p); err == nil || strings.Contains(err.Error(), "exists") || !strings.Contains(err.Error(), "nothing was changed") {
		t.Errorf("err = %v", err)
	}
	sameTree(t, before, coretest.SnapshotTree(t, dir))
}

// A chemCLI 0.2 folder whose shared/backup is on another disk (a mount point,
// or a link to a NAS) is taken over as well: its backups are copied into the
// backup folder; and a failure after the move puts everything back.
func TestTakeOverChemCLIAcrossDisks(t *testing.T) {
	t.Run("done", func(t *testing.T) {
		dir := takeoverFolder(t)
		stubChemCLIDocker(t)
		archiveName := fixedTakeoverClock(t)
		foreignBackup(t, dir, nil)
		before := coretest.SnapshotTree(t, dir)
		coretest.OnAnotherDisk(t)
		if _, err := takeOverFixture(t); err != nil {
			t.Fatal(err)
		}
		after := coretest.SnapshotTree(t, dir)
		from := "instances/" + fixtureMain + "/shared/backup/backup.sql.gz"
		to := "instances/" + fixtureMain + "/backup/" + fixtureMain + "-4.0.2-20251130-090807.sql.gz"
		if _, still := after[from]; still || after[to].Hash != before[from].Hash || after[to].Mode.Perm() != core.SnapshotFileMode {
			t.Errorf("%s was not moved to %s, private", from, to)
		}
		compareTakeoverGolden(t, dir, takeoverGolden, archiveName)
	})
	t.Run("undone", func(t *testing.T) {
		dir := takeoverFolder(t)
		stubChemCLIDocker(t)
		fixedTakeoverClock(t)
		foreignBackup(t, dir, nil)
		before := coretest.SnapshotTree(t, dir)
		coretest.OnAnotherDisk(t)
		orig := takeoverFault
		t.Cleanup(func() { takeoverFault = orig })
		takeoverFault = func(at string) error {
			if at == takeoverStepRetire {
				return coretest.ErrStubFailed
			}
			return nil
		}
		if _, err := takeOverFixture(t); err == nil {
			t.Fatal("the takeover did not fail")
		}
		sameTree(t, before, coretest.SnapshotTree(t, dir))
	})
}

// A real failure half-way through the writing (a file in main's folder
// that appeared after the preview is in the way) is undone too: what was
// written for legacy goes again, and the file in the way stays.
func TestTakeOverChemCLIWriteFails(t *testing.T) {
	dir := takeoverFolder(t)
	stubChemCLIDocker(t)
	fixedTakeoverClock(t)
	p, err := PreviewChemCLITakeover()
	if err != nil {
		t.Fatal(err)
	}
	inTheWay := filepath.Join(dir, core.InstancesWord, fixtureMain, core.AdminComposeFilename)
	if err := os.WriteFile(inTheWay, []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := coretest.SnapshotTree(t, dir)
	_, err = TakeOverChemCLI(p)
	if err == nil || !strings.Contains(err.Error(), "the takeover failed (write)") || !strings.Contains(err.Error(), "nothing was changed") {
		t.Fatalf("err = %v", err)
	}
	sameTree(t, before, coretest.SnapshotTree(t, dir))
}

// A folder that can't be made the user's stops the takeover before
// anything else, with the command that does it by hand.
func TestTakeOverChemCLIClaimFails(t *testing.T) {
	dir := takeoverFolder(t)
	stubChemCLIDocker(t)
	fixedTakeoverClock(t)
	foreignBackup(t, dir, coretest.ErrStubFailed)
	before := coretest.SnapshotTree(t, dir)
	_, err := takeOverFixture(t)
	if err == nil || !strings.Contains(err.Error(), "the takeover failed (claim)") || !strings.Contains(err.Error(), "sudo chown -R") {
		t.Fatalf("err = %v", err)
	}
	sameTree(t, before, coretest.SnapshotTree(t, dir))
}

// When the undo itself fails (here: the archive got damaged), the error
// says so and keeps the archive.
func TestTakeOverChemCLIUndoFails(t *testing.T) {
	dir := takeoverFolder(t)
	stubChemCLIDocker(t)
	archive := filepath.Join(dir, fixedTakeoverClock(t))
	orig := takeoverFault
	t.Cleanup(func() { takeoverFault = orig })
	takeoverFault = func(at string) error {
		if at == takeoverStepWrite {
			_ = os.WriteFile(archive, []byte("damaged"), 0o600)
			return coretest.ErrStubFailed
		}
		return nil
	}
	_, err := takeOverFixture(t)
	if err == nil || !strings.Contains(err.Error(), "undoing it failed too") || !strings.Contains(err.Error(), filepath.Base(archive)) {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(archive); err != nil {
		t.Errorf("the archive is gone: %v", err)
	}
}

// The takeover itself refuses a folder with problems or running instances.
func TestTakeOverChemCLIRefuses(t *testing.T) {
	dir := takeoverFolder(t)
	stubChemCLIDocker(t, fixtureMain)
	before := coretest.SnapshotTree(t, dir)
	if _, err := takeOverFixture(t); err == nil || !strings.Contains(err.Error(), "these instances still run: main") {
		t.Errorf("err = %v", err)
	}
	if _, err := TakeOverChemCLI(ChemCLIPreview{Problems: []string{"x is missing"}}); err == nil || !strings.Contains(err.Error(), "x is missing") {
		t.Errorf("err = %v", err)
	}
	sameTree(t, before, coretest.SnapshotTree(t, dir))
}

// compareTakeoverGolden compares every file of the taken-over folder dir but
// the archive with the golden folder (-update-takeover rewrites it).
func compareTakeoverGolden(t *testing.T, dir, goldenDir, archiveName string) {
	t.Helper()
	got := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		if rel == archiveName {
			return nil
		}
		content, err := os.ReadFile(path)
		got[filepath.ToSlash(rel)] = takeoverKeyMark.ReplaceAllString(strings.ReplaceAll(string(content), core.VersionCLI, takeoverVersionMark), "$1<random>")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if *updateTakeoverGolden {
		if err := os.RemoveAll(goldenDir); err != nil {
			t.Fatal(err)
		}
		for rel, content := range got {
			path := filepath.Join(goldenDir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	golden := map[string]string{}
	err = filepath.WalkDir(goldenDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(goldenDir, path)
		content, err := os.ReadFile(path)
		golden[filepath.ToSlash(rel)] = string(content)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for rel, content := range golden {
		if got[rel] != content {
			t.Errorf("%s differs from the golden file:\n%s", rel, got[rel])
		}
	}
	for rel := range got {
		if _, ok := golden[rel]; !ok {
			t.Errorf("%s is not in the golden folder", rel)
		}
	}
}

// An instance from before chemCLI 0.2.10 (configuration 2.1, ELN 1.7.0 from
// the 0.2.10 release's compose file): viper had nested its project labels
// on services, volumes and the network, and the admin's Traefik label with
// them. The golden result has plain labels: chemCLI's as chemOrc's (the
// volumes keep chemCLI's), the admin's in compose.override.yml; and the
// merged config is chemCLI's but for that label.
func TestTakeOverChemCLINestedLabelsGolden(t *testing.T) {
	coretest.CoreTestFixture(t)
	dir := core.WorkDir
	coretest.CopyChemCLIFixture(t, "testdata/chemcli-0.2.9", dir)
	coretest.StubChemCLIUpstream(t, takeoverUpstream)
	stubChemCLIDocker(t)
	archiveName := fixedTakeoverClock(t)
	instance := filepath.Join(dir, core.InstancesWord, "early-5e6f7a8b")
	before := withChemOrcLabel(composeModel(t, filepath.Join(instance, core.ChemCLIComposeFilename), filepath.Join(instance, core.ChemCLIOverrideFilename)))
	p, err := PreviewChemCLITakeover()
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Problems) > 0 || len(p.Instances) != 1 {
		t.Fatalf("preview: %+v", p)
	}
	in := p.Instances[0]
	if in.UpstreamURL != core.ChemCLIReleaseComposeURLPrefix+"0.2.10"+core.ChemCLIReleaseComposeURLSuffix {
		t.Errorf("upstream %s", in.UpstreamURL)
	}
	if !reflect.DeepEqual(in.Hand, []string{"services.eln.labels: traefik.enable=true"}) {
		t.Errorf("by hand: %q", in.Hand)
	}
	if !strings.Contains(strings.Join(in.ChemCLI, "; "), "12 label maps viper had nested") {
		t.Errorf("chemCLI: %q", in.ChemCLI)
	}
	if _, err := TakeOverChemCLI(p); err != nil {
		t.Fatal(err)
	}
	compareTakeoverGolden(t, dir, "testdata/chemcli-0.2.9-taken-over", archiveName)
	for _, file := range []string{core.OrcComposeFilename, core.AdminComposeFilename} {
		content, _ := os.ReadFile(filepath.Join(instance, file))
		if strings.Contains(string(content), "net:\n") || strings.Contains(string(content), "traefik:\n") {
			t.Errorf("%s still has viper's nesting:\n%s", file, content)
		}
	}
	var files []string
	for _, file := range core.InstanceComposeFiles {
		files = append(files, filepath.Join(instance, file))
	}
	if diffs := diffModels(before, composeModel(t, files...), ""); len(diffs) > 0 {
		t.Errorf("the merged config changed:\n%s", strings.Join(diffs, "\n"))
	}
}

// Ctrl-C (or SIGTERM) during the conversion doesn't cut it short: it
// finishes, and says it was interrupted so the caller stops after it.
func TestTakeOverChemCLIIgnoresSignals(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no signals to send to oneself")
	}
	takeoverFolder(t)
	stubChemCLIDocker(t)
	fixedTakeoverClock(t)
	orig := takeoverFault
	t.Cleanup(func() { takeoverFault = orig })
	takeoverFault = func(at string) error {
		if at == takeoverStepArchive {
			self, _ := os.FindProcess(os.Getpid())
			if err := self.Signal(os.Interrupt); err != nil {
				t.Fatal(err)
			}
			time.Sleep(100 * time.Millisecond) // let it arrive
		}
		return nil
	}
	done, err := takeOverFixture(t)
	if err != nil {
		t.Fatal(err)
	}
	if !done.Interrupted {
		t.Error("the interruption isn't reported")
	}
}

// A dry run doesn't ask Docker (its stand-in answers every command), so
// the preview says it can't tell whether an instance runs instead of
// calling them all running.
func TestPreviewChemCLITakeoverDryRun(t *testing.T) {
	takeoverFolder(t)
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	p, err := PreviewChemCLITakeover()
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range p.Instances {
		if in.Running || !in.RunningUnknown {
			t.Errorf("%s: running %v, unknown %v", in.GivenName, in.Running, in.RunningUnknown)
		}
	}
}

// The report names, with the plain-HTTP warning, each instance taken over
// that isn't served over HTTPS on a public host: main and proxied are
// https://, legacy is localhost; here main is made plain http.
func TestTakeOverChemCLIPlainHTTP(t *testing.T) {
	dir := takeoverFolder(t)
	stubChemCLIDocker(t)
	fixedTakeoverClock(t)
	config := filepath.Join(dir, core.ChemCLI02ConfigFilename)
	content, _ := os.ReadFile(config)
	if err := os.WriteFile(config, []byte(strings.Replace(string(content), "https://eln.example.org", "http://eln.example.org", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	done, err := takeOverFixture(t)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(done.PlainHTTP, []string{"main"}) {
		t.Errorf("plain HTTP: %q", done.PlainHTTP)
	}
}

// A chemCLI instance's .env whose COMPOSE_FILE names files besides
// chemCLI's two (after them) is taken over, but the files are not carried:
// chemCLI's own commands always named its two files (-f), so the extras
// only ever applied to a hand-typed `docker compose`. The preview names
// them as not carried; they stay where they are and are in the archive;
// the merged config is chemCLI's. COMPOSE_FILE becomes chemOrc's.
func TestTakeOverChemCLIComposeFileExtras(t *testing.T) {
	dir := takeoverFolder(t)
	stubChemCLIDocker(t)
	fixedTakeoverClock(t)
	main := filepath.Join(dir, core.InstancesWord, fixtureMain)
	extra := "services:\n  eln:\n    labels:\n      - extra.label=1\n"
	for file, content := range map[string]string{
		core.InstanceEnvFilename: "TZ=x\nexport COMPOSE_FILE=\"docker-compose.yml:docker-compose.cli.yml:extra/more.yml:gone.yml\"\n",
		"extra/more.yml":         extra,
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(main, file)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(main, file), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want := withChemOrcLabel(composeModel(t, filepath.Join(main, core.ChemCLIComposeFilename), filepath.Join(main, core.ChemCLIOverrideFilename)))
	p, err := PreviewChemCLITakeover()
	if err != nil || len(p.Problems) > 0 {
		t.Fatalf("problems %q, err %v", p.Problems, err)
	}
	for _, in := range p.Instances {
		if in.Name != fixtureMain {
			continue
		}
		if !reflect.DeepEqual(in.ComposeFileExtras, []string{"extra/more.yml", "gone.yml"}) {
			t.Errorf("extras = %q", in.ComposeFileExtras)
		}
		if n := strings.Count(strings.Join(in.NotCarried, "\n"), "chemCLI's own commands never used it"); n != 2 {
			t.Errorf("not carried = %q", in.NotCarried)
		}
	}
	done, err := TakeOverChemCLI(p)
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, file := range core.InstanceComposeFiles {
		files = append(files, filepath.Join(main, file))
	}
	if diffs := diffModels(want, composeModel(t, files...), ""); len(diffs) > 0 {
		t.Errorf("the merged config changed:\n%s", strings.Join(diffs, "\n"))
	}
	if admin, _ := os.ReadFile(filepath.Join(main, core.AdminComposeFilename)); strings.Contains(string(admin), "extra.label") {
		t.Errorf("the extra file was carried:\n%s", admin)
	}
	if content, _ := os.ReadFile(filepath.Join(main, "extra/more.yml")); string(content) != extra {
		t.Errorf("the extra file changed: %q", content)
	}
	if _, ok := readTakeoverArchive(t, filepath.Join(dir, done.Archive))["instances/"+fixtureMain+"/extra/more.yml"]; !ok {
		t.Error("the extra file is not in the archive")
	}
	if env, _ := os.ReadFile(filepath.Join(main, core.InstanceEnvFilename)); string(env) != "TZ=x\nCOMPOSE_FILE="+core.ComposeFileList()+"\nCOMPOSE_PATH_SEPARATOR=:\n" {
		t.Errorf(".env = %q", env)
	}
}

// What the takeover can't carry from an instance's .env is a problem:
// COMPOSE_FILE naming chemCLI's files in another order (or not at all), a
// .env that is a symbolic link (the archive holds regular files only).
func TestPreviewChemCLITakeoverEnvProblems(t *testing.T) {
	for name, tc := range map[string]struct {
		env, problem string
		link         bool
	}{
		"order":   {env: "COMPOSE_FILE=more.yml:docker-compose.yml:docker-compose.cli.yml\n", problem: "COMPOSE_FILE"},
		"symlink": {env: "TZ=x\n", problem: "symbolic link", link: true},
	} {
		t.Run(name, func(t *testing.T) {
			dir := takeoverFolder(t)
			stubChemCLIDocker(t)
			env := filepath.Join(dir, core.InstancesWord, fixtureMain, core.InstanceEnvFilename)
			target := env
			if tc.link {
				target = filepath.Join(dir, "elsewhere.env")
				if err := os.Symlink(target, env); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(target, []byte(tc.env), 0o644); err != nil {
				t.Fatal(err)
			}
			p, err := PreviewChemCLITakeover()
			if err != nil {
				t.Fatal(err)
			}
			if len(p.Problems) != 1 || !strings.Contains(p.Problems[0], tc.problem) {
				t.Errorf("problems = %q", p.Problems)
			}
		})
	}
}

// A chemCLI instance with a name chemOrc reserves keeps it: the takeover
// works as for any name, and names it (with the reason) for the one
// warning, with a decision line in the log.
func TestTakeOverChemCLIKeepsAReservedName(t *testing.T) {
	dir := takeoverFolder(t)
	stubChemCLIDocker(t)
	fixedTakeoverClock(t)
	cfg := filepath.Join(dir, core.ChemCLI02ConfigFilename)
	content, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte(strings.Replace(string(content), "\n    legacy:\n", "\n    dozzle:\n", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	logged, _ := coretest.CaptureLog(t)
	done, err := takeOverFixture(t)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(done.ReservedNames, []string{"dozzle"}) || len(done.ReservedReasons) != 1 || done.ReservedReasons[0] == "" {
		t.Errorf("reserved: %q %q", done.ReservedNames, done.ReservedReasons)
	}
	written, _ := os.ReadFile(filepath.Join(dir, core.DefaultConfigFilepath))
	if !strings.Contains(string(written), "\n    dozzle:\n") || !strings.Contains(string(written), "name: "+fixtureLegacy) {
		t.Errorf("dozzle is not an instance after the takeover:\n%s", written)
	}
	if !strings.Contains(logged.String(), `"decision":"reserved name"`) {
		t.Error("no decision line for the reserved name")
	}
}

// A file of the archive replaces what is there: a link that stays inside the
// work folder is replaced, not written through, and a read-only file doesn't
// stop the restore.
func TestRestoreChemCLIFileReplacesLinksAndReadOnlyFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	coretest.CoreTestFixture(t)
	work := core.WorkDir
	if err := os.WriteFile(filepath.Join(work, "target"), []byte("TARGET"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("target", filepath.Join(work, "linked")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "readonly"), []byte("old"), 0o400); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(work)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := restoreChemCLIFile(root, "linked", []byte("from archive"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := restoreChemCLIFile(root, "readonly", []byte("from archive"), 0o640); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(work, "target")); string(got) != "TARGET" {
		t.Errorf("the link's target was written: %q", got)
	}
	for _, name := range []string{"linked", "readonly"} {
		info, err := os.Lstat(filepath.Join(work, name))
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o640 {
			t.Errorf("%s: %v %v", name, info, err)
		}
		if got, _ := os.ReadFile(filepath.Join(work, name)); string(got) != "from archive" {
			t.Errorf("%s holds %q", name, got)
		}
	}
}

// A compose file outside the work folder is neither archived nor changed: it
// couldn't be put back.
func TestTakeOverChemCLILeavesFilesOutsideAlone(t *testing.T) {
	dir := takeoverFolder(t)
	stubChemCLIDocker(t)
	fixedTakeoverClock(t)
	outside := filepath.Join(filepath.Dir(dir), "outside.yml")
	if err := os.WriteFile(outside, []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(outside) })
	env := filepath.Join(dir, core.InstancesWord, fixtureMain, core.InstanceEnvFilename)
	if err := os.WriteFile(env, []byte("COMPOSE_FILE=docker-compose.yml:docker-compose.cli.yml:../../../outside.yml\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := PreviewChemCLITakeover()
	if err != nil || len(p.Problems) > 0 {
		t.Fatalf("problems %q, err %v", p.Problems, err)
	}
	done, err := TakeOverChemCLI(p)
	if err != nil {
		t.Fatal(err)
	}
	for name := range readTakeoverArchive(t, filepath.Join(dir, done.Archive)) {
		if strings.Contains(name, "outside.yml") {
			t.Errorf("the archive holds %s", name)
		}
	}
	if content, _ := os.ReadFile(outside); string(content) != "services: {}\n" {
		t.Errorf("the file outside changed: %q", content)
	}
}
