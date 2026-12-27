package engine

import (
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/Chemotion/chemOrc/engine/patch"
	"github.com/Chemotion/chemOrc/engine/proxy"
	"github.com/spf13/viper"
)

// configRoundTrip is the harness for "an operation persists chem_orc.yml
// correctly". It sets up coretest.ConfigBaselineFixture, runs op, then reads the
// config back FROM DISK (not from the in-memory Conf, which can hide a
// failed or partial write), requires it to pass ValidateConfig — printing
// the full file content when it does not — and finally hands the parsed
// on-disk document to each check for content assertions.
//
// Use it for every operation that mutates chem_orc.yml; in particular it is
// meant for the regression tests of instance remove, instance settings patch/reset and
// structured .env editing once those are fixed. An op that is expected to
// fail should not use this harness.
//
//	configRoundTrip(t, func() error { return PersistAirgap(true) },
//		func(t *testing.T, onDisk *viper.Viper) {
//			if !onDisk.GetBool(JoinKey(StateWord, "airgap")) { t.Error("airgap not persisted") }
//		})
func configRoundTrip(t *testing.T, op func() error, checks ...func(t *testing.T, onDisk *viper.Viper)) {
	t.Helper()
	cfgPath := coretest.ConfigBaselineFixture(t)

	if err := op(); err != nil {
		t.Fatalf("operation under test returned error: %v", err)
	}

	content, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("failed to read %s back from disk: %v", core.DefaultConfigFilepath, err)
	}
	if err := core.ValidateConfig(cfgPath); err != nil {
		t.Fatalf("%s written by the operation fails schema validation: %v\n--- %s ---\n%s",
			core.DefaultConfigFilepath, err, cfgPath, content)
	}
	onDisk, err := core.ReadYAML(cfgPath)
	if err != nil {
		t.Fatalf("failed to parse %s: %v\n--- %s ---\n%s", core.DefaultConfigFilepath, err, cfgPath, content)
	}
	for _, check := range checks {
		check(t, &onDisk)
	}
	if t.Failed() {
		t.Logf("--- %s on disk ---\n%s", cfgPath, content)
	}
}

// assertBaselineInstancesIntact checks that both baseline instances survived
// a write with their identifying and optional real-world keys untouched.
func assertBaselineInstancesIntact(t *testing.T, onDisk *viper.Viper) {
	t.Helper()
	want := map[string]string{
		core.JoinKey(core.InstancesWord, "alpha", "name"):             "alpha-a1b2c3",
		core.JoinKey(core.InstancesWord, "beta", "name"):              "beta-d4e5f6",
		core.JoinKey(core.InstancesWord, "beta", "shibboleth_app_id"): "https://eln.example.org/shibboleth",
		core.JoinKey(core.InstancesWord, "beta", "resticPassword"):    "s3cr3t-r3st1c",
	}
	for key, val := range want {
		if got := onDisk.GetString(key); got != val {
			t.Errorf("expected %s = %q on disk, got %q", key, val, got)
		}
	}
	if got := onDisk.GetStringSlice(core.JoinKey(core.InstancesWord, "beta", "config", "spectra")); len(got) != 1 || got[0] != "chemspectra.url=http://0.0.0.0:3007" {
		t.Errorf("expected beta's recorded spectra keys to survive the write, got %q", got)
	}
	if onDisk.GetInt(core.JoinKey(core.InstancesWord, "beta", "port")) != 4100 {
		t.Errorf("expected beta's port 4100 to survive the write")
	}
}

// TestConfigRoundTrip_PersistAirgap: PersistAirgap is a pure chem_orc.yml
// write (Conf.Set + WriteConfig), already covered in-memory by airgap_test.go.
func TestConfigRoundTrip_PersistAirgap(t *testing.T) {
	configRoundTrip(t, func() error { return core.PersistAirgap(true) },
		func(t *testing.T, onDisk *viper.Viper) {
			if !onDisk.GetBool(core.JoinKey(core.StateWord, "airgap")) {
				t.Errorf("expected cli_state.airgap: true on disk")
			}
			if got := onDisk.GetString(core.JoinKey(core.StateWord, core.SelectorWord)); got != "alpha" {
				t.Errorf("expected selected instance to stay alpha, got %q", got)
			}
		},
		assertBaselineInstancesIntact)
}

// TestConfigRoundTrip_InstanceSwitch: InstanceSwitch only updates
// cli_state.selected and persists via WriteConfig(false), which must keep
// the on-disk quiet/debug values rather than the in-memory ones.
func TestConfigRoundTrip_InstanceSwitch(t *testing.T) {
	configRoundTrip(t, func() error {
		core.Conf.Set(core.JoinKey(core.StateWord, "debug"), true) // as if run with --debug
		if err := InstanceSwitch("beta"); err != nil {
			t.Fatal(err)
		}
		if core.CurrentInstance != "beta" {
			t.Errorf("expected CurrentInstance to be beta, got %q", core.CurrentInstance)
		}
		return nil
	},
		func(t *testing.T, onDisk *viper.Viper) {
			if got := onDisk.GetString(core.JoinKey(core.StateWord, core.SelectorWord)); got != "beta" {
				t.Errorf("expected cli_state.selected: beta on disk, got %q", got)
			}
			if onDisk.GetBool(core.JoinKey(core.StateWord, "debug")) {
				t.Errorf("expected the transient --debug flag not to be persisted")
			}
			if got := onDisk.GetString("version"); got != core.VersionConfig {
				t.Errorf("expected version %q on disk, got %q", core.VersionConfig, got)
			}
		},
		assertBaselineInstancesIntact)
}

// manage reset must not clear a list of applied patches in chem_orc.yml (under
// a key the schema rejects, every later command would fail). Patches
// live only in the app volume, which the reset removes; the reset must
// leave the configuration as it was.
func TestConfigRoundTrip_ResetLeavesConfig(t *testing.T) {
	origExec, origCall := core.ExecCommandDir, core.CallVirtualizerDir
	t.Cleanup(func() { core.ExecCommandDir, core.CallVirtualizerDir = origExec, origCall })
	core.CallVirtualizerDir = func(string, []string) error { return nil }
	core.ExecCommandDir = func(_ string, _ io.Reader, _ string, args ...string) ([]byte, error) {
		if len(args) > 0 && args[0] == "ps" {
			return []byte("Exited (0) 2 hours ago beta-d4e5f6-eln-1"), nil
		}
		return []byte("beta-d4e5f6_chemotion_app\n"), nil // compose volumes --quiet
	}

	configRoundTrip(t, func() error { return ResetInstance("beta") },
		func(t *testing.T, onDisk *viper.Viper) {
			for _, key := range []string{core.JoinKey(core.InstancesWord, "beta", "applied_patches"), core.JoinKey(core.InstancesWord, "beta", "patches")} {
				if onDisk.IsSet(key) {
					t.Errorf("reset wrote %s = %v; patches are not recorded in %s", key, onDisk.Get(key), core.DefaultConfigFilepath)
				}
			}
		}, assertBaselineInstancesIntact)
}

// Round-trip tests for the remaining chem_orc.yml write sites: each operation runs on the file-loaded baseline, and the file it
// writes must validate and keep the other instance intact. Covered elsewhere:
// ResetInstance, InstanceSwitch, PersistAirgap (above),
// InstanceRemove (instance-remove_test.go), structured .env
// (config_test.go). Not covered on purpose: the gui headless
// gui_state write, covered as data by TestConfigRoundTrip_GUIStateSection.

const callsiteCompose = `services:
  eln:
    image: complat/chemotion:eln-4.0.2
    ports:
      - "4000:4000"
  worker:
    image: complat/chemotion:eln-4.0.2
  db:
    image: complat/chemotion:db-4.0.2
  spectra:
    image: complat/chemotion:spectra-4.0.2
  msconvert:
    image: complat/chemotion:msconvert-4.0.2
  ketchersvc:
    image: complat/chemotion:ketchersvc-4.0.2
`

// instanceFolder creates instances/<internal>/ with a compose file and the
// pulled-in config folder.
func instanceFolder(t *testing.T, internal string) string {
	t.Helper()
	dir := core.JoinPath(core.WorkDir, core.InstancesWord, internal)
	if err := core.MkdirAllDefault(core.JoinPath(dir, "shared", "pullin", "config")); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(core.JoinPath(dir, core.ComposeFilename), []byte(callsiteCompose)); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestConfigRoundTrip_StructuredConfigSetDelete(t *testing.T) {
	key := core.JoinKey(core.InstancesWord, "alpha", "config", "spectra")
	image := "shared:\n  :chemspectra:\n    :url: http://spectra:4000/\n  :nmriumwrapper:\n    :url: /nmrium/default/\nproduction:\n  :nmriumwrapper:\n    :url: /nmrium/v1.2.0/\n"
	origRead, origRestore := config.ImageFileReader, config.AppFileRestorer
	t.Cleanup(func() { config.ImageFileReader, config.AppFileRestorer = origRead, origRestore })
	config.ImageFileReader = func(_, name string) (string, bool, error) { return image, name == "config/spectra.yml", nil }
	config.AppFileRestorer = func(string, string, string, bool) error { return nil }
	records := func(onDisk *viper.Viper) string { return strings.Join(onDisk.GetStringSlice(key), "|") }

	configRoundTrip(t, func() error {
		instanceFolder(t, "alpha-a1b2c3")
		_, err := config.SetStructuredConfigValue("alpha", "spectra", "chemspectra.url", "http://spectra.example.org/", "")
		return err
	}, func(t *testing.T, onDisk *viper.Viper) {
		if records(onDisk) != "chemspectra.url=http://spectra.example.org/" {
			t.Errorf("set didn't record the key: %v", onDisk.Get(key))
		}
	}, assertBaselineInstancesIntact)
	configRoundTrip(t, func() error {
		instanceFolder(t, "alpha-a1b2c3")
		if _, err := config.SetStructuredConfigValue("alpha", "spectra", "nmriumwrapper.url", "x", ""); err != nil {
			return err
		}
		if _, err := config.SetStructuredConfigValue("alpha", "spectra", `odd\.key`, "y", ""); err != nil {
			return err
		}
		_, err := config.DeleteStructuredConfigKey("alpha", "spectra", "nmriumwrapper", "")
		return err
	}, func(t *testing.T, onDisk *viper.Viper) {
		if records(onDisk) != `odd\.key=y` {
			t.Errorf("delete didn't forget exactly the key: %v", onDisk.Get(key))
		}
	}, assertBaselineInstancesIntact)
	configRoundTrip(t, func() error {
		instanceFolder(t, "alpha-a1b2c3")
		if _, err := config.SetStructuredConfigValue("alpha", "env", "PUBLIC_URL", "https://eln.example.org", ""); err != nil {
			return err
		}
		return config.DeleteInstanceConfig("alpha", "config/spectra.yml")
	}, func(t *testing.T, onDisk *viper.Viper) {
		if got := onDisk.GetStringSlice(core.JoinKey(core.InstancesWord, "alpha", "config", "env")); len(got) != 1 || got[0] != "PUBLIC_URL=https://eln.example.org" {
			t.Errorf("env records = %q", got)
		}
	}, assertBaselineInstancesIntact)
}

func TestConfigRoundTrip_ConfigureServiceAndOverride(t *testing.T) {
	coretest.StubDockerOK(t)
	// WriteOverrideCompose leaves the instance's service keys as they are.
	configRoundTrip(t, func() error {
		instanceFolder(t, "alpha-a1b2c3")
		return compose.WriteOverrideCompose("alpha", compose.OrcInput{})
	},
		func(t *testing.T, onDisk *viper.Viper) {
			if !onDisk.GetBool("instances.alpha.services.spectra.enabled") {
				t.Error("services.spectra lost")
			}
		}, assertBaselineInstancesIntact)
	configRoundTrip(t, func() error {
		instanceFolder(t, "alpha-a1b2c3")
		_, err := compose.ToggleService("alpha", "spectra", false)
		return err
	},
		func(t *testing.T, onDisk *viper.Viper) {
			if onDisk.GetBool("instances.alpha.services.spectra.enabled") {
				t.Error("services.spectra still true after disabling it")
			}
		}, assertBaselineInstancesIntact)
}

func TestConfigRoundTrip_InstanceCreate(t *testing.T) {
	coretest.StubDockerOK(t)
	configRoundTrip(t, func() error {
		compose := core.JoinPath(core.WorkDir, "new-compose.yml")
		if err := core.WriteFileDefault(compose, []byte(callsiteCompose)); err != nil {
			return err
		}
		return InstanceCreate(&NewInstance{GivenName: "gamma", Name: "gamma-0a0b0c", AccessAddress: "http://localhost", Use: compose})
	}, func(t *testing.T, onDisk *viper.Viper) {
		if onDisk.GetString("instances.gamma.name") != "gamma-0a0b0c" || onDisk.GetString("instances.gamma.image") == "" {
			t.Errorf("new instance not stored: %v", onDisk.Get("instances.gamma"))
		}
	}, assertBaselineInstancesIntact)
}

func TestConfigRoundTrip_InstanceUpgrade(t *testing.T) {
	coretest.StubDockerOK(t)
	stubbed := core.ExecCommandDir
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		if len(args) > 0 && args[0] == "ps" { // shut down: the upgrade refuses anything else
			return []byte("Exited (0) 1 minute ago alpha-a1b2c3-eln-1"), nil
		}
		return stubbed(dir, stdin, name, args...)
	}
	configRoundTrip(t, func() error {
		instanceFolder(t, "alpha-a1b2c3")
		newCompose := core.JoinPath(core.WorkDir, "upgrade-compose.yml")
		if err := core.WriteFileDefault(newCompose, []byte(strings.ReplaceAll(callsiteCompose, "4.0.2", "4.0.3"))); err != nil {
			return err
		}
		return InstanceUpgrade("alpha", newCompose, false)
	}, func(t *testing.T, onDisk *viper.Viper) {
		if got := onDisk.GetString("instances.alpha.image"); got != "complat/chemotion:eln-4.0.3" {
			t.Errorf("instances.alpha.image = %q after upgrade", got)
		}
	}, assertBaselineInstancesIntact)
}

func TestConfigRoundTrip_ShibbolethAppIDAndResticPassword(t *testing.T) {
	configRoundTrip(t, func() error { return proxy.SetInstanceShibbolethAppID("alpha", "https://a.example.org/shibboleth") },
		func(t *testing.T, onDisk *viper.Viper) {
			if onDisk.GetString("instances.alpha.shibboleth_app_id") != "https://a.example.org/shibboleth" {
				t.Errorf("shibboleth_app_id not stored: %v", onDisk.Get("instances.alpha"))
			}
		}, assertBaselineInstancesIntact)
	configRoundTrip(t, func() error { _, err := backup.GetResticPassword("alpha", true); return err },
		func(t *testing.T, onDisk *viper.Viper) {
			// the password goes into the credentials file, never chem_orc.yml
			if onDisk.GetString("instances.alpha.resticpassword") != "" || coretest.ArchivePasswordOf(t, "alpha-a1b2c3") == "" {
				t.Errorf("restic password not stored in the credentials file only: %v", onDisk.Get("instances.alpha"))
			}
		}, assertBaselineInstancesIntact)
}

func TestConfigRoundTrip_GUIStateSection(t *testing.T) {
	// What `gui headless` does (cli/gui-headless.go) when chem_orc.yml exists.
	configRoundTrip(t, func() error {
		core.Conf.Set("gui_state.port", 24366)
		core.Conf.Set("gui_state.token", "alpha-beta-gamma-delta")
		return core.WriteConfig(false)
	}, func(t *testing.T, onDisk *viper.Viper) {
		if onDisk.GetInt("gui_state.port") != 24366 {
			t.Errorf("gui_state not stored: %v", onDisk.Get("gui_state"))
		}
	}, assertBaselineInstancesIntact)
}

func TestConfigRoundTrip_UpdateBookkeepingAndSelfUpdate(t *testing.T) {
	core.ReleaseConfigLock()
	configRoundTrip(t, func() error {
		core.Conf.Set(core.JoinKey(core.StateWord, "latest_eln"), "4.0.1")
		core.WriteConfigIfUnlocked("a test value")
		return nil
	}, func(t *testing.T, onDisk *viper.Viper) {
		if onDisk.GetString("cli_state.latest_eln") != "4.0.1" {
			t.Errorf("latest_eln not stored: %v", onDisk.Get("cli_state"))
		}
	}, assertBaselineInstancesIntact)

	// SelfUpdate swaps the running executable; point it at a scratch file
	// in the work dir.
	origDownload, origExe := core.DownloadFile, CurrentExecutable
	t.Cleanup(func() { core.DownloadFile, CurrentExecutable = origDownload, origExe })
	stubDigest(t, "new binary")
	core.DownloadFile = func(fileURL, downloadLocation string) (string, error) {
		path := downloadLocation
		content := []byte("new binary")
		if strings.HasSuffix(fileURL, core.ComposeFilename) {
			content = []byte(callsiteCompose)
		}
		return path, core.WriteFileDefault(path, content)
	}
	configRoundTrip(t, func() error {
		exe := core.WorkPath("chemOrc")
		if err := os.WriteFile(exe, []byte("old"), 0755); err != nil {
			return err
		}
		CurrentExecutable = func() (string, error) { return exe, nil }
		return SelfUpdate("3.0.1")
	}, func(t *testing.T, onDisk *viper.Viper) {
		if onDisk.GetString("cli_state.version") != "3.0.1" {
			t.Errorf("cli_state.version = %q after the update", onDisk.GetString("cli_state.version"))
		}
	}, assertBaselineInstancesIntact)
}

// AutoCheckUpdate and `system maintain update --disable-autocheck` store
// cli_state.version_checked_on as a time.Time; the schema declares a string.
func TestConfigRoundTrip_VersionCheckedOnTime(t *testing.T) {
	core.ReleaseConfigLock()
	configRoundTrip(t, func() error {
		core.Conf.Set(core.JoinKey(core.StateWord, "version_checked_on"), time.Now().Add(876576*time.Hour))
		core.WriteConfigIfUnlocked("a test value")
		return nil
	}, func(t *testing.T, onDisk *viper.Viper) {
		if onDisk.GetTime("cli_state.version_checked_on").Before(time.Now()) {
			t.Errorf("version_checked_on not stored as a future time: %v", onDisk.Get("cli_state.version_checked_on"))
		}
	}, assertBaselineInstancesIntact)
}

// A backup schedule is recorded beside the crontab, an instance's
// in its section (so snapshots carry it), the "all instances" one in
// cli_state; turning every job off removes the record, also when
// chem_orc.yml was read from the file (Viper can't delete by Set).
func TestConfigRoundTrip_BackupScheduleRecord(t *testing.T) {
	coretest.OfferAllInstancesUpkeep(t)
	crontab := ""
	t.Cleanup(core.SetCrontabMocksForTest(func() (string, error) { return crontab, nil }, func(c string) error { crontab = c; return nil }))
	daily := backup.BackupSchedule{SnapshotEnabled: true, SnapshotCron: "0 2 * * *", ArchiveEnabled: true, ArchiveCron: "0 3 * * 0"}
	configRoundTrip(t, func() error {
		if err := backup.SetBackupSchedule("alpha", daily); err != nil {
			return err
		}
		return backup.SetAllInstancesSchedule(backup.BackupSchedule{Prunes: backup.PruneSchedule{SnapshotLocal: backup.JobTime{Enabled: true, Cron: "0 4 * * *"}}})
	}, func(t *testing.T, onDisk *viper.Viper) {
		if onDisk.GetString("instances.alpha.backup_schedule.snapshot") != "0 2 * * *" || onDisk.GetString("instances.alpha.backup_schedule.archive") != "0 3 * * 0" ||
			onDisk.IsSet("instances.alpha.backup_schedule.prune") {
			t.Errorf("alpha's schedule: %v", onDisk.Get("instances.alpha.backup_schedule"))
		}
		if onDisk.GetString("cli_state.backup_schedule.prune") != "0 4 * * *" {
			t.Errorf("the all-instances schedule: %v", onDisk.Get("cli_state.backup_schedule"))
		}
	}, assertBaselineInstancesIntact)
	if got := backup.RecordedSchedule("alpha"); got.SnapshotCron != "0 2 * * *" || !got.ArchiveEnabled || got.Prunes.SnapshotLocal.Enabled {
		t.Errorf("RecordedSchedule = %+v", got)
	}

	// read from the file, then every job off: the record goes
	if err := core.Conf.Reload(); err != nil {
		t.Fatal(err)
	}
	if err := backup.SetBackupSchedule("alpha", backup.BackupSchedule{}); err != nil {
		t.Fatal(err)
	}
	if err := core.Conf.Reload(); err != nil {
		t.Fatal(err)
	}
	if core.Conf.IsSet(backup.InstanceScheduleKey("alpha")) || backup.RecordedSchedule("alpha").Any() {
		t.Errorf("the record stayed: %v", core.Conf.Get(backup.InstanceScheduleKey("alpha")))
	}
	if core.Conf.GetString(core.JoinKey(core.InstancesWord, "alpha", "name")) != "alpha-a1b2c3" {
		t.Error("removing the record took the section with it")
	}
	if err := core.ValidateConfig(core.Conf.ConfigFileUsed()); err != nil {
		t.Error(err)
	}
}

// Backup encryption on, off and on with a new key: the record in
// alpha's section validates, and the rest survives.
func TestConfigRoundTrip_BackupEncryptionRecord(t *testing.T) {
	t.Cleanup(backup.ResetKeyringForTest)
	var first string
	configRoundTrip(t, func() error {
		status, _, err := backup.EncryptionOn("alpha", false)
		if err != nil {
			return err
		}
		first = status.KeyID
		if err := backup.EncryptionOff("alpha"); err != nil {
			return err
		}
		_, _, err = backup.EncryptionOn("alpha", true)
		return err
	}, func(t *testing.T, onDisk *viper.Viper) {
		key := core.JoinKey(core.InstancesWord, "alpha", core.BackupEncryptionKey)
		if !onDisk.GetBool(key+".enabled") || onDisk.GetString(key+".key_id") == first || onDisk.GetString(key+".algorithm") != core.BackupEncryptionAlg ||
			!strings.HasPrefix(onDisk.GetString(key+".recipient"), "age1pq1") {
			t.Errorf("the record: %v", onDisk.Get(key))
		}
	}, assertBaselineInstancesIntact)
}

// TestConfigRoundTrip_LocalPatchTrace: the record of local patches
// (patch.SyncLocalTrace) is schema-valid on disk, leaves the other
// instances alone, and a fresh app volume clears it.
func TestConfigRoundTrip_LocalPatchTrace(t *testing.T) {
	list := patch.PatchList{Release: "v4.0.2", Patches: []patch.PatchEntry{
		{SHA: "1a2b3c4", Date: "2026-12-08", Subject: "Fix the sample search", Source: "0001-Fix-the-search.patch 0123456789abcdef0123456789abcdef01234567"},
		{SHA: "aaaa111", Date: "2026-12-08", Subject: "CP-2026-0001 v1: Fix the export"},
	}}
	configRoundTrip(t, func() error { patch.SyncLocalTrace("alpha", list); return nil },
		assertBaselineInstancesIntact,
		func(t *testing.T, onDisk *viper.Viper) {
			var trace []map[string]any
			if err := onDisk.UnmarshalKey(core.JoinKey(core.InstancesWord, "alpha", core.LocalPatchesKey), &trace); err != nil || len(trace) != 1 ||
				trace[0]["sha"] != "1a2b3c4" || trace[0]["source"] != core.LocalPatchSourceFound {
				t.Errorf("trace on disk: %v (%v); want the local patch only, as found", trace, err)
			}
		})
	configRoundTrip(t, func() error {
		patch.SyncLocalTrace("alpha", list)
		patch.AfterFreshAppVolume("alpha")
		return core.WriteConfig(false)
	}, assertBaselineInstancesIntact, func(t *testing.T, onDisk *viper.Viper) {
		if onDisk.IsSet(core.JoinKey(core.InstancesWord, "alpha", core.LocalPatchesKey)) {
			t.Error("a fresh app volume kept the trace")
		}
	})
}
