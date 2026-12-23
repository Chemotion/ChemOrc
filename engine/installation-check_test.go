package engine

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/spf13/viper"
)

// installationFixture is a work folder whose chem_orc.yml (when withConfig)
// names one instance, alpha (folder alpha-1), with Docker's labels and the
// restic archives stubbed: labels counts the ids on alpha's resources,
// archives what its archives carry. It returns how often each was asked.
func installationFixture(t *testing.T, withConfig bool, labels map[string]int, archives []core.InstallationKey) (labelCalls, archiveCalls *int) {
	t.Helper()
	coretest.CoreTestFixture(t)
	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	if withConfig {
		core.Conf.Set("version", core.VersionConfig)
		core.Conf.Set(core.JoinKey(core.InstancesWord, "alpha", "name"), "alpha-1")
		core.Conf.Set(core.JoinKey(core.InstancesWord, "alpha", "port"), 4000)
		if err := core.WriteConfig(true); err != nil {
			t.Fatal(err)
		}
	}
	var lc, ac int
	origLabels, origArchives := installationLabelIDs, archiveInstallationKeys
	t.Cleanup(func() { installationLabelIDs, archiveInstallationKeys = origLabels, origArchives })
	installationLabelIDs = func(projects map[string]bool) map[string]int {
		lc++
		if !projects["alpha-1"] {
			t.Errorf("the labels were asked for the projects %v, without alpha-1", projects)
		}
		return labels
	}
	archiveInstallationKeys = func(accept func(string) bool) []core.InstallationKey { ac++; return archives }
	return &lc, &ac
}

func newSeed(t *testing.T) (core.InstallationKey, string) {
	t.Helper()
	key, id, err := core.NewInstallationKey()
	if err != nil {
		t.Fatal(err)
	}
	return key, id
}

// newEd25519Key is an Ed25519-only key, as earlier builds made it: an
// Ed25519 seed without `alg`, and the id it had (of its public key). It is
// no valid key any more.
func newEd25519Key(t *testing.T) (core.InstallationKey, string) {
	t.Helper()
	raw := make([]byte, core.SignatureSeedBytes)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	key := core.InstallationKey{Seed: base64.StdEncoding.EncodeToString(raw)}
	sum := sha256.Sum256(ed25519.NewKeyFromSeed(raw).Public().(ed25519.PublicKey))
	id := hex.EncodeToString(sum[:core.InstallationIDBytes])
	if key.ID() != "" {
		t.Fatalf("an Ed25519-only key has the id %q", key.ID())
	}
	return key, id
}

// writeLegacyCopy writes the copy of an Ed25519-only key in the work folder
// as earlier builds wrote it.
func writeLegacyCopy(t *testing.T, path string, id string, key core.InstallationKey) {
	t.Helper()
	if err := os.WriteFile(path, []byte("# an older copy\nid: "+id+"\nkey: "+key.Seed+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// onDisk reads chem_orc.yml as it is on disk.
func onDisk(t *testing.T) *viper.Viper {
	t.Helper()
	v := viper.New()
	v.SetConfigFile(core.Conf.ConfigFileUsed())
	if err := v.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	if err := core.ValidateConfig(core.Conf.ConfigFileUsed()); err != nil {
		t.Fatalf("chem_orc.yml fails the schema: %v", err)
	}
	return v
}

func fileID(t *testing.T) string {
	t.Helper()
	_, id, err := core.ReadInstallationFile(core.InstallationFilePath())
	if err != nil {
		t.Fatalf("the key's copy in the work folder: %v", err)
	}
	return id
}

// setConfigSeed writes a key into chem_orc.yml field by field, as it is
// (an Ed25519-only key without alg stays without it).
func setConfigSeed(t *testing.T, key core.InstallationKey) {
	t.Helper()
	core.Conf.Set(core.JoinKey(core.InstallationWord, "key"), key.Seed)
	if key.Alg != "" {
		core.Conf.Set(core.JoinKey(core.InstallationWord, "alg"), key.Alg)
	}
	if err := core.WriteConfig(false); err != nil {
		t.Fatal(err)
	}
}

func TestInstallationFirstRunMakesKeyAndBothCopies(t *testing.T) {
	labelCalls, _ := installationFixture(t, false, nil, nil)
	res, err := CheckInstallation(InstallationAtStart)
	if err != nil || !res.Created || res.ID == "" {
		t.Fatalf("first run: %+v, %v", res, err)
	}
	if *labelCalls != 0 {
		t.Error("a folder without instances must not ask Docker")
	}
	disk := onDisk(t)
	if disk.GetString("installation.id") != res.ID || core.InstallationID() != res.ID || fileID(t) != res.ID {
		t.Errorf("id %s: config %q, file %q", res.ID, disk.GetString("installation.id"), fileID(t))
	}
	if disk.GetString(core.JoinKey(core.StateWord, "version")) == "" {
		t.Error("the first run's chem_orc.yml lacks cli_state.version")
	}
	info, _ := os.Stat(core.InstallationFilePath())
	if info.Mode().Perm() != 0o600 {
		t.Errorf("the copy's mode is %v", info.Mode().Perm())
	}
	again, err := CheckInstallation(InstallationAtStart)
	if err != nil || again.Created || again.Healed || again.ID != res.ID {
		t.Errorf("second run changed something: %+v, %v", again, err)
	}
}

// A folder with instances from before the key (nothing labelled yet) gets
// a key without reading restic archives: each read would run a container.
func TestInstallationFolderFromBeforeTheKeyReadsNoArchive(t *testing.T) {
	labelCalls, archiveCalls := installationFixture(t, true, map[string]int{}, nil)
	res, err := CheckInstallation(InstallationAtStart)
	if err != nil || !res.Created || *labelCalls != 1 || *archiveCalls != 0 {
		t.Fatalf("%+v, %v; labels asked %d, archives read %d", res, err, *labelCalls, *archiveCalls)
	}
	if len(core.InstallationPreviousIDs()) != 0 {
		t.Errorf("previous ids from nowhere: %v", core.InstallationPreviousIDs())
	}
}

func TestInstallationFileMissingIsWrittenFromConfig(t *testing.T) {
	installationFixture(t, true, nil, nil)
	seed, id := newSeed(t)
	setConfigSeed(t, seed)
	res, err := CheckInstallation(InstallationDaily)
	if err != nil || !res.Healed || res.Created || fileID(t) != id {
		t.Fatalf("%+v, %v", res, err)
	}
	if onDisk(t).GetString("installation.id") != id {
		t.Error("the id beside the key was not written")
	}
}

func TestInstallationConfigMissingOrDamagedIsRestoredFromFile(t *testing.T) {
	for _, damaged := range []bool{false, true} {
		installationFixture(t, true, nil, nil)
		seed, id := newSeed(t)
		if err := core.WriteInstallationFile(core.InstallationFilePath(), seed, false); err != nil {
			t.Fatal(err)
		}
		if damaged {
			setConfigSeed(t, core.InstallationKey{Seed: "garbage"})
		}
		buf, _ := coretest.CaptureLog(t)
		res, err := CheckInstallation(InstallationDaily)
		if err != nil || !res.Healed || res.ID != id || onDisk(t).GetString("installation.key") != seed.Seed {
			t.Fatalf("damaged=%v: %+v, %v", damaged, res, err)
		}
		if !strings.Contains(buf.String(), "restoring it") {
			t.Errorf("damaged=%v: no warning in the log:\n%s", damaged, buf)
		}
	}
}

func TestInstallationCopiesDisagreeLabelsDecide(t *testing.T) {
	cfgSeed, cfgID := newSeed(t)
	fileSeed, fileID2 := newSeed(t)
	for _, tc := range []struct {
		name   string
		labels map[string]int
		want   string
		prev   []string
	}{
		{"labels carry the file's", map[string]int{fileID2: 3, cfgID: 1}, fileID2, []string{cfgID}},
		{"labels carry the config's", map[string]int{cfgID: 2}, cfgID, nil},
		{"no labels: the config wins", map[string]int{}, cfgID, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			labelCalls, _ := installationFixture(t, true, tc.labels, nil)
			setConfigSeed(t, cfgSeed)
			if err := core.WriteInstallationFile(core.InstallationFilePath(), fileSeed, false); err != nil {
				t.Fatal(err)
			}
			res, err := CheckInstallation(InstallationAtStart)
			if err != nil || res.ID != tc.want || *labelCalls != 1 {
				t.Fatalf("%+v, %v (labels asked %d times)", res, err, *labelCalls)
			}
			if onDisk(t).GetString("installation.id") != tc.want || fileID(t) != tc.want {
				t.Error("the other copy was not corrected")
			}
			if got := core.InstallationPreviousIDs(); !slices.Equal(got, tc.prev) && !(len(got) == 0 && len(tc.prev) == 0) {
				t.Errorf("previous ids = %v, want %v", got, tc.prev)
			}
		})
	}
}

func TestInstallationBothLostRestoredFromSnapshotOrArchive(t *testing.T) {
	ours, ourID := newSeed(t)
	foreign, _ := newSeed(t)

	// a snapshot set's copy whose id the labels carry wins over a newer foreign one
	_, archiveCalls := installationFixture(t, true, map[string]int{ourID: 4}, nil)
	dir := core.WorkPath(core.InstancesWord, "alpha-1", core.InstanceBackupFolder)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteInstallationFile(filepath.Join(dir, "alpha-1-4.0.2-20260101-000000"+core.SnapshotInstallationSuffix), ours, true); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteInstallationFile(filepath.Join(dir, "alpha-1-4.0.2-20260102-000000"+core.SnapshotInstallationSuffix), foreign, true); err != nil {
		t.Fatal(err)
	}
	res, err := CheckInstallation(InstallationDaily)
	if err != nil || res.ID != ourID || res.Created || fileID(t) != ourID || core.InstallationID() != ourID {
		t.Fatalf("from a snapshot: %+v, %v", res, err)
	}
	if *archiveCalls != 0 {
		t.Error("restic archives were read although a snapshot had the key")
	}

	// no snapshot: the daily job reads no archive and makes no key; a run does
	_, archiveCalls = installationFixture(t, true, map[string]int{ourID: 4}, []core.InstallationKey{foreign, ours})
	res, err = CheckInstallation(InstallationDaily)
	if err != nil || res.ID != "" || *archiveCalls != 0 || core.ExistingFile(core.InstallationFilePath()) {
		t.Fatalf("daily: %+v, %v, archives read %d", res, err, *archiveCalls)
	}
	res, err = CheckInstallation(InstallationAtStart)
	if err != nil || res.ID != ourID || res.Created || *archiveCalls != 1 {
		t.Fatalf("from an archive: %+v, %v", res, err)
	}
}

// The copy in a snapshot folder chosen outside the instance's folder is
// found as well.
func TestInstallationRestoredFromAChosenSnapshotFolder(t *testing.T) {
	ours, ourID := newSeed(t)
	installationFixture(t, true, map[string]int{ourID: 4}, nil)
	dir := filepath.Join(t.TempDir(), "eln-snapshots")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	core.Conf.Set(core.BackupFolderKey("alpha", core.BackupKindSnapshot), dir)
	if err := core.WriteInstallationFile(filepath.Join(dir, "alpha-1-4.0.2-20260101-000000"+core.SnapshotInstallationSuffix), ours, true); err != nil {
		t.Fatal(err)
	}
	res, err := CheckInstallation(InstallationDaily)
	if err != nil || res.ID != ourID || res.Created {
		t.Fatalf("from the chosen snapshot folder: %+v, %v", res, err)
	}
}

func TestInstallationNothingUsableMakesNewKeyKeepingLabelledIDs(t *testing.T) {
	installationFixture(t, true, map[string]int{"aaaa": 2, "bbbb": 1}, nil)
	setConfigSeed(t, core.InstallationKey{Seed: "garbage"})
	buf, _ := coretest.CaptureLog(t)
	res, err := CheckInstallation(InstallationAtStart)
	if err != nil || !res.Created || res.ID == "" {
		t.Fatalf("%+v, %v", res, err)
	}
	if got := onDisk(t).GetStringSlice("installation.previous_ids"); !slices.Equal(got, []string{"aaaa", "bbbb"}) {
		t.Errorf("previous ids on disk = %v", got)
	}
	if !slices.Equal(core.InstallationIDs(), []string{res.ID, "aaaa", "bbbb"}) {
		t.Errorf("ids = %v", core.InstallationIDs())
	}
	if !strings.Contains(buf.String(), "new installation") {
		t.Errorf("the log does not say telemetry sees a new installation:\n%s", buf)
	}
}

// A valid copy next to an Ed25519-only key in chem_orc.yml restores it,
// as for any damaged key.
func TestInstallationEd25519OnlyKeyBesideAValidCopy(t *testing.T) {
	installationFixture(t, true, nil, nil)
	key, _ := newEd25519Key(t)
	setConfigSeed(t, key)
	good, id := newSeed(t)
	if err := core.WriteInstallationFile(core.InstallationFilePath(), good, false); err != nil {
		t.Fatal(err)
	}
	res, err := CheckInstallation(InstallationAtStart)
	if err != nil || res.Created || res.ID != id || core.CurrentInstallationKey() != good {
		t.Fatalf("%+v, %v", res, err)
	}
}

// A snapshot set's Ed25519-only copy is no key to recover.
func TestInstallationIgnoresAnEd25519OnlySnapshotCopy(t *testing.T) {
	key, id := newEd25519Key(t)
	installationFixture(t, true, map[string]int{id: 3}, nil)
	dir := core.WorkPath(core.InstancesWord, "alpha-1", core.InstanceBackupFolder)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeLegacyCopy(t, filepath.Join(dir, "alpha-1-4.0.2-20260101-000000"+core.SnapshotInstallationSuffix), id, key)
	res, err := CheckInstallation(InstallationDaily)
	if err != nil || res.ID != "" || res.Created {
		t.Fatalf("%+v, %v", res, err)
	}
	if core.ExistingFile(core.InstallationFilePath()) {
		t.Error("the Ed25519-only copy was restored")
	}
}

// A backup's Ed25519-only key is not adopted.
func TestAdoptInstallationRefusesAnEd25519OnlyKey(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	core.Conf.Set("version", core.VersionConfig)
	theirs, _ := newEd25519Key(t)
	if err := AdoptInstallation(theirs); err == nil {
		t.Error("an Ed25519-only key was adopted")
	}
}

func TestInstallationDailyJobNeverCreatesAnInstallation(t *testing.T) {
	installationFixture(t, false, nil, nil)
	if res, err := CheckInstallation(InstallationDaily); err != nil || res.ID != "" {
		t.Fatalf("%+v, %v", res, err)
	}
	if core.ExistingFile(core.Conf.ConfigFileUsed()) || core.ExistingFile(core.InstallationFilePath()) {
		t.Error("the daily job made an installation in a folder without one")
	}
}

func TestAdoptInstallationOnlyWithoutInstances(t *testing.T) {
	installationFixture(t, true, nil, nil)
	mine, mineID := newSeed(t)
	setConfigSeed(t, mine)
	theirs, _ := newSeed(t)
	if err := AdoptInstallation(theirs); err == nil || core.InstallationID() != mineID {
		t.Errorf("a folder with instances adopted another key: %v", err)
	}
}

func TestInstallationDryRunWritesNothing(t *testing.T) {
	installationFixture(t, true, nil, nil)
	seed, id := newSeed(t)
	setConfigSeed(t, seed)
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	t.Cleanup(func() { core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), false) })
	if res, err := CheckInstallation(InstallationAtStart); err != nil || res.ID != id {
		t.Fatalf("%+v, %v", res, err)
	}
	if core.ExistingFile(core.InstallationFilePath()) {
		t.Error("a dry run wrote the key's copy")
	}
}

// The daily check comes with the first instance, not with the first run: a
// folder someone only explores gets no cron job.
func TestInstallationScheduleOnlyOnceThereIsAnInstance(t *testing.T) {
	installationFixture(t, false, nil, nil)
	if _, err := CheckInstallation(InstallationAtStart); err != nil {
		t.Fatal(err)
	}
	cron, writes := "", 0
	defer core.SetCrontabMocksForTest(
		func() (string, error) { return cron, nil },
		func(c string) error { cron = c; writes++; return nil },
	)()
	if runtime.GOOS == "windows" {
		t.Skip("no cron on Windows")
	}
	EnsureInstallationSchedule()
	if writes != 0 || cron != "" {
		t.Fatalf("a folder without instances got a cron job:\n%s", cron)
	}
	core.Conf.Set(core.JoinKey(core.InstancesWord, "alpha", "name"), "alpha-1")
	EnsureInstallationSchedule()
	if writes != 1 || !strings.Contains(cron, "BEGIN CHEMORC "+core.InstallationCronJob) {
		t.Fatalf("the first instance brought no daily check (%d writes):\n%s", writes, cron)
	}
}

// A snapshot set keeps a copy of the installation's key beside its dump:
// read from it, or not ok when the set has none or the copy is damaged.
func TestInstallationCopyForDump(t *testing.T) {
	coretest.CoreTestFixture(t)
	dir := t.TempDir()
	dump := filepath.Join(dir, "alpha-1-4.0.2-20261201-000000.sql.gz")
	if _, _, ok := InstallationCopyForDump(dump); ok {
		t.Error("a set without a copy gave one")
	}
	key, id := newSeed(t)
	content, err := core.InstallationFileContent(key)
	if err != nil {
		t.Fatal(err)
	}
	copyPath := filepath.Join(dir, "alpha-1-4.0.2-20261201-000000"+core.SnapshotInstallationSuffix)
	if err := os.WriteFile(copyPath, content, 0o600); err != nil {
		t.Fatal(err)
	}
	got, gotID, ok := InstallationCopyForDump(dump)
	if !ok || got != key || gotID != id {
		t.Errorf("the copy: %+v %q %v, want %+v %q", got, gotID, ok, key, id)
	}
	if _, _, ok := InstallationCopyForDump(filepath.Join(dir, "not-a-set-file.txt")); ok {
		t.Error("a file that is no set's gave a copy")
	}
	if err := os.WriteFile(copyPath, []byte("key: damaged\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := InstallationCopyForDump(dump); ok {
		t.Error("a damaged copy was taken")
	}
}

// Adopting the key of a backup makes it this installation's: both copies
// hold it, the key it had stays a previous id; adopting the key it has
// changes nothing, and a dry run writes nothing.
func TestAdoptInstallation(t *testing.T) {
	installationFixture(t, false, nil, nil)
	if _, err := CheckInstallation(InstallationAtStart); err != nil {
		t.Fatal(err)
	}
	mine := core.InstallationID()
	theirs, theirID := newSeed(t)

	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	if err := AdoptInstallation(theirs); err != nil || core.InstallationID() != mine {
		t.Errorf("a dry run: %v, id %s", err, core.InstallationID())
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), false)

	if err := AdoptInstallation(core.InstallationKey{Alg: core.SignatureAlgEd25519, Seed: theirs.Seed}); err == nil {
		t.Error("a key of Ed25519 alone was adopted")
	}
	if err := AdoptInstallation(theirs); err != nil {
		t.Fatal(err)
	}
	if core.InstallationID() != theirID || core.CurrentInstallationKey() != theirs || fileID(t) != theirID {
		t.Errorf("the id is %s in the configuration, %s in the copy; want %s", core.InstallationID(), fileID(t), theirID)
	}
	if got := onDisk(t).GetStringSlice("installation.previous_ids"); !slices.Contains(got, mine) {
		t.Errorf("the id it had is not a previous id: %v", got)
	}
	before, _ := os.ReadFile(core.Conf.ConfigFileUsed())
	if err := AdoptInstallation(theirs); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(core.Conf.ConfigFileUsed()); string(after) != string(before) {
		t.Error("adopting the key it has changed the configuration")
	}
}
