package api

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/backup"
)

const (
	recoveryScanPath = "/api/system/recovery/scan"
	recoveryRunPath  = "/api/system/recovery/run"
)

// recoveryFolder is a copied work folder with the three kinds of backup the
// scan knows: a full snapshot set of testinst (as "main", copied from the
// snapshot this machine took), an archive with its password file ("bench"),
// and chemCLI 0.2's loose files ("legacy").
func recoveryFolder(t *testing.T) string {
	t.Helper()
	// the containers of a snapshot are stand-ins; apiTestSetup restores the seams
	containers := func(dir string, args []string) error {
		if err := coretest.FakeSnapshotContainers(dir, args); err != nil && !errors.Is(err, coretest.ErrStubFailed) {
			return err
		}
		return nil
	}
	core.CallVirtualizerDir = containers
	core.CallVirtualizer = func(args []string) error { return containers("", args) }
	set, err := backup.TakeSnapshot("testinst", core.PortionFull)
	if err != nil {
		t.Fatal(err)
	}
	scan := t.TempDir()
	to := filepath.Join(scan, core.InstancesWord, "main-1a2b3c4d", core.InstanceBackupFolder)
	if err := os.MkdirAll(to, 0755); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(set.Dir)
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "testinst-12345-") {
			continue
		}
		content, _ := os.ReadFile(filepath.Join(set.Dir, e.Name()))
		if strings.HasSuffix(e.Name(), core.SnapshotSettingsSuffix) || strings.HasSuffix(e.Name(), core.BackupManifestSuffix) {
			content = []byte(strings.ReplaceAll(string(content), "testinst-12345", "main-1a2b3c4d"))
		}
		name := "main-1a2b3c4d" + strings.TrimPrefix(e.Name(), "testinst-12345")
		if err := os.WriteFile(filepath.Join(to, name), content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	archive := filepath.Join(scan, core.InstancesWord, "bench-0f0f0f0f", core.InstanceArchiveFolder)
	if err := os.MkdirAll(archive, 0700); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(archive, "config"), []byte("repo"), 0600)
	_ = os.WriteFile(filepath.Join(scan, core.CredentialsFilename), []byte("version: 1\ninstances:\n  bench-0f0f0f0f:\n    archive_password: archive-pass-secret\n"), 0600)
	t.Cleanup(backup.ResetKeyringForTest)
	loose := filepath.Join(scan, core.InstancesWord, "legacy-0a0b0c0d", filepath.FromSlash(core.ChemCLIBackupFolder))
	if err := os.MkdirAll(loose, 0755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(loose, "backup.sql.gz"), coretest.FakeDumpGz(), 0600)
	_ = os.WriteFile(filepath.Join(loose, "backup.data.tar.gz"), coretest.FakeTarGz("x"), 0600)
	return scan
}

func sourcesOf(t *testing.T, body string) map[string]map[string]any {
	t.Helper()
	got := map[string]map[string]any{}
	list, _ := decode(t, body)["sources"].([]any)
	for _, s := range list {
		m := s.(map[string]any)
		got[m["givenName"].(string)] = m
	}
	return got
}

// A scan of a folder lists every instance found with what a form needs,
// changes nothing, and marks a name this machine has already as not
// recoverable.
func TestRecoveryScanFolder(t *testing.T) {
	defer apiTestSetup(t)()
	scan := recoveryFolder(t)
	before := core.AllInstances()

	rec := apiJSON(t, "POST", recoveryScanPath, map[string]any{"folder": scan, "password": "pw-never-echoed"})
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	got := sourcesOf(t, rec.Body.String())
	if len(got) != 3 {
		t.Fatalf("sources: %s", rec.Body.String())
	}
	main := got["main"]
	if main["recoverable"] != true || main["reason"] != "" || len(main["sets"].([]any)) != 1 || main["hasBackupsToCopy"] != true || main["existsHere"] != false {
		t.Errorf("main: %v", main)
	}
	set := main["sets"].([]any)[0].(map[string]any)
	if set["stamp"] == "" || !strings.Contains(set["label"].(string), "taken ") || !strings.Contains(main["describe"].(string), "full snapshot") {
		t.Errorf("set: %v", set)
	}
	if got["bench"]["recoverable"] != true || got["bench"]["hasBackupsToCopy"] != true || got["legacy"]["recoverable"] != true || got["legacy"]["hasBackupsToCopy"] != false {
		t.Errorf("bench %v, legacy %v", got["bench"], got["legacy"])
	}
	if _, ok := decode(t, rec.Body.String())["canAdoptInstallation"]; !ok {
		t.Error("no canAdoptInstallation")
	}
	if strings.Contains(rec.Body.String(), "archive-pass-secret") || strings.Contains(rec.Body.String(), "pw-never-echoed") {
		t.Error("the answer holds a password")
	}
	if after := core.AllInstances(); len(after) != len(before) {
		t.Errorf("a scan changed the instances: %v -> %v", before, after)
	}

	// a name this machine has: shown, with the reason, not recoverable
	other := recoveryFolder(t)
	if err := os.Rename(filepath.Join(other, core.InstancesWord, "legacy-0a0b0c0d"), filepath.Join(other, core.InstancesWord, "testinst-0a0b0c0d")); err != nil {
		t.Fatal(err)
	}
	rec = apiJSON(t, "POST", recoveryScanPath, map[string]any{"folder": other})
	here := sourcesOf(t, rec.Body.String())["testinst"]
	if here == nil || here["recoverable"] != false || here["existsHere"] != true || !strings.Contains(here["reason"].(string), "already has an instance testinst") {
		t.Errorf("a name taken here: %v", here)
	}
}

func TestRecoveryScanBadRequests(t *testing.T) {
	defer apiTestSetup(t)()
	empty := t.TempDir()
	for name, body := range map[string]any{
		"nothing":      map[string]any{},
		"not a dir":    map[string]any{"folder": filepath.Join(empty, "nope")},
		"no backups":   map[string]any{"folder": empty},
		"both":         map[string]any{"folder": empty, "location": "s3:https://s3.example.org/b"},
		"bad JSON":     "not an object",
		"bad location": map[string]any{"location": "/srv/archives", "password": "x"},
	} {
		if rec := apiJSON(t, "POST", recoveryScanPath, body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	rec := apiJSON(t, "POST", recoveryScanPath, map[string]any{"location": "s3:https://s3.example.org/b/chem"})
	if rec.Code != http.StatusBadRequest || decode(t, rec.Body.String())["needsPassword"] != true {
		t.Errorf("no password: %d %s", rec.Code, rec.Body.String())
	}
}

// At a location: restic lists the archives per instance, and no credential
// or password comes back.
func TestRecoveryScanLocation(t *testing.T) {
	defer apiTestSetup(t)()
	s := &archiveStorage{password: "archive-pw-secret", snapshots: `[
 {"id":"aaaaaaaa11111111","time":"2026-01-01T10:00:00Z","hostname":"chemorc-chem-11111111","paths":["/x"],"tags":["chem-11111111"]}]`}
	s.install(t)
	req := s3Request()
	req["password"] = "archive-pw-secret"
	rec := apiJSON(t, "POST", recoveryScanPath, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	for _, secret := range []string{"archive-pw-secret", "secret-of-the-key", "id-of-the-key"} {
		if strings.Contains(rec.Body.String(), secret) {
			t.Errorf("the answer holds %q", secret)
		}
	}
	wrong := s3Request()
	wrong["password"] = "another"
	rec = apiJSON(t, "POST", recoveryScanPath, wrong)
	if rec.Code != http.StatusBadRequest || decode(t, rec.Body.String())["needsPassword"] != true {
		t.Errorf("wrong password: %d %s", rec.Code, rec.Body.String())
	}
}

// A copy of the credentials file of the installation that made the
// archives gives their logins and password; a missing copy is refused.
func TestRecoveryScanLocationWithACredentialsFile(t *testing.T) {
	defer apiTestSetup(t)()
	t.Cleanup(backup.ResetKeyringForTest)
	s := &archiveStorage{password: "archive-pw-secret", snapshots: `[
 {"id":"aaaaaaaa11111111","time":"2026-01-01T10:00:00Z","hostname":"chemorc-chem-11111111","paths":["/x"],"tags":["chem-11111111"]}]`}
	s.install(t)
	copyOf := filepath.Join(t.TempDir(), core.CredentialsFilename)
	_ = os.WriteFile(copyOf, []byte("version: 1\ninstances:\n  chem-11111111:\n    archive_password: archive-pw-secret\n    places:\n      archive:\n"+
		"        location: s3:https://s3.example.org/bucket/testinst\n        variables:\n          AWS_ACCESS_KEY_ID: id-of-the-key\n          AWS_SECRET_ACCESS_KEY: secret-of-the-key\n"), 0600)
	rec := apiJSON(t, "POST", recoveryScanPath, map[string]any{"location": "s3:https://s3.example.org/bucket/testinst", "credentialsFile": copyOf})
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "archive-pw-secret") || strings.Contains(rec.Body.String(), "secret-of-the-key") {
		t.Error("the answer holds a secret")
	}
	rec = apiJSON(t, "POST", recoveryScanPath, map[string]any{"location": "s3:https://s3.example.org/bucket/testinst", "credentialsFile": "/no/such/file"})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "/no/such/file") {
		t.Errorf("a missing credentials file: %d %s", rec.Code, rec.Body.String())
	}
}

// Names that were not found or can't be rebuilt, and snapshots that do not
// exist, are refused before anything is made.
func TestRecoveryRunRefusals(t *testing.T) {
	defer apiTestSetup(t)()
	scan := recoveryFolder(t)
	called := false
	orig := recoverSite
	t.Cleanup(func() { recoverSite = orig })
	recoverSite = func([]engine.RecoverySource, engine.SiteRecoveryOptions) ([]engine.RecoveryOutcome, error) {
		called = true
		return nil, nil
	}
	for name, body := range map[string]map[string]any{
		"no names":       {"folder": scan},
		"unknown name":   {"folder": scan, "instances": []string{"nobody"}},
		"stamp unknown":  {"folder": scan, "instances": []string{"main"}, "stamps": map[string]string{"main": "20000000-000000"}},
		"stamp of other": {"folder": scan, "instances": []string{"main"}, "stamps": map[string]string{"legacy": "x"}},
		"no place":       {"instances": []string{"main"}},
		"bad key file":   {"folder": scan, "instances": []string{"main"}, "keyPaths": []string{filepath.Join(scan, "missing.key")}},
	} {
		if rec := apiJSON(t, "POST", recoveryRunPath, body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	// a name this machine has
	if err := os.Rename(filepath.Join(scan, core.InstancesWord, "legacy-0a0b0c0d"), filepath.Join(scan, core.InstancesWord, "testinst-0a0b0c0d")); err != nil {
		t.Fatal(err)
	}
	rec := apiJSON(t, "POST", recoveryRunPath, map[string]any{"folder": scan, "instances": []string{"testinst"}})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "already has an instance testinst") {
		t.Errorf("a name taken here: %d %s", rec.Code, rec.Body.String())
	}
	if called {
		t.Error("something was rebuilt after a refusal")
	}
}

// A run hands the engine the choices, answers 200 with an outcome per
// instance and how many failed, and never echoes what it was given.
func TestRecoveryRunOutcomes(t *testing.T) {
	defer apiTestSetup(t)()
	scan := recoveryFolder(t)
	var got engine.SiteRecoveryOptions
	var names []string
	orig := recoverSite
	t.Cleanup(func() { recoverSite = orig })
	recoverSite = func(chosen []engine.RecoverySource, o engine.SiteRecoveryOptions) ([]engine.RecoveryOutcome, error) {
		got = o
		for _, s := range chosen {
			names = append(names, s.GivenName)
		}
		adopted, _, _ := o.OfferAdoption("other-installation")
		if !adopted {
			t.Error("adoption was asked for and not passed on")
		}
		return []engine.RecoveryOutcome{
			{Name: "main", Result: engine.RecoverResult{From: "snapshot x", Address: "http://localhost:4000", BackupsCopied: true, ScheduleRecreated: true, Warnings: []string{"a warning"}}},
			{Name: "legacy", Err: os.ErrPermission},
		}, nil
	}
	rec := apiJSON(t, "POST", recoveryRunPath, map[string]any{
		"folder": scan, "instances": []string{"main", "legacy", "main"}, "password": "pw-never-echoed",
		"recreateSchedules": true, "copyBackups": true, "adoptInstallation": true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if strings.Join(names, ",") != "main,legacy" || !got.RecreateSchedule || !got.CopyBackups {
		t.Errorf("chosen %v, options %+v", names, got)
	}
	answer := decode(t, rec.Body.String())
	outcomes := answer["outcomes"].([]any)
	first, second := outcomes[0].(map[string]any), outcomes[1].(map[string]any)
	if answer["failed"] != float64(1) || first["ok"] != true || first["address"] != "http://localhost:4000" || first["backupsCopied"] != true || first["scheduleRecreated"] != true ||
		second["ok"] != false || second["error"] == "" || len(second["warnings"].([]any)) != 0 {
		t.Errorf("answer: %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "pw-never-echoed") {
		t.Error("the answer holds the password")
	}
}

// A backup key that is not here: 422 with its ids, before anything is made.
func TestRecoveryRunMissingKeys(t *testing.T) {
	defer apiTestSetup(t)()
	t.Cleanup(backup.ResetKeyringForTest)
	if _, _, err := backup.EncryptionOn("testinst", false); err != nil {
		t.Fatal(err)
	}
	scan := recoveryFolder(t)
	// the key is gone from this machine
	if err := os.Remove(core.CredentialsPath()); err != nil {
		t.Fatal(err)
	}
	backup.ResetKeyringForTest()
	called := false
	orig := recoverSite
	t.Cleanup(func() { recoverSite = orig })
	recoverSite = func([]engine.RecoverySource, engine.SiteRecoveryOptions) ([]engine.RecoveryOutcome, error) {
		called = true
		return nil, nil
	}
	rec := apiJSON(t, "POST", recoveryRunPath, map[string]any{"folder": scan, "instances": []string{"main"}})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if ids, _ := decode(t, rec.Body.String())["missingKeyIds"].([]any); len(ids) == 0 {
		t.Errorf("no ids: %s", rec.Body.String())
	}
	if called {
		t.Error("something was rebuilt without its key")
	}
	scanned := apiJSON(t, "POST", recoveryScanPath, map[string]any{"folder": scan})
	if keys, _ := sourcesOf(t, scanned.Body.String())["main"]["missingKeys"].([]any); len(keys) == 0 {
		t.Errorf("the scan did not say which key is missing: %s", scanned.Body.String())
	}
}

// The form of a location reads the storages without an instance.
func TestRecoveryStorages(t *testing.T) {
	defer apiTestSetup(t)()
	rec := apiJSON(t, "GET", "/api/system/recovery/storages", nil)
	backends, _ := decode(t, rec.Body.String())["backends"].([]any)
	if rec.Code != http.StatusOK || len(backends) != len(core.RemoteBackends) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if got := decode(t, rec.Body.String())["reachSeconds"]; got != float64(core.PlaceReachSeconds) {
		t.Errorf("reachSeconds: %v", got)
	}
	for _, key := range []string{"scheme", "title", "example", "variables", "keyFile"} {
		if _, ok := backends[0].(map[string]any)[key]; !ok {
			t.Errorf("a backend has no %q", key)
		}
	}
}

// A credentials file given with a recovery request is read for that
// request only: nothing of it is left for the next request.
func TestRecoveryCredentialsFileIsForTheRequestOnly(t *testing.T) {
	defer apiTestSetup(t)()
	t.Cleanup(backup.ResetKeyringForTest)
	s := &archiveStorage{password: "archive-pw-secret", snapshots: `[
 {"id":"aaaaaaaa11111111","time":"2026-01-01T10:00:00Z","hostname":"chemorc-chem-11111111","paths":["/x"],"tags":["chem-11111111"]}]`}
	s.install(t)
	copyOf := filepath.Join(t.TempDir(), core.CredentialsFilename)
	_ = os.WriteFile(copyOf, []byte("version: 1\ninstances:\n  chem-11111111:\n    archive_password: archive-pw-secret\n    places:\n      archive:\n"+
		"        location: s3:https://s3.example.org/bucket/testinst\n        variables:\n          AWS_ACCESS_KEY_ID: id-of-the-key\n          AWS_SECRET_ACCESS_KEY: secret-of-the-key\n"), 0600)
	rec := apiJSON(t, "POST", recoveryScanPath, map[string]any{"location": "s3:https://s3.example.org/bucket/testinst", "credentialsFile": copyOf})
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if !backup.GivenCredentialsOf("chem-11111111").Empty() {
		t.Error("the given credentials file outlived the request")
	}
	logins := map[string]string{"AWS_ACCESS_KEY_ID": "id-of-the-key", "AWS_SECRET_ACCESS_KEY": "secret-of-the-key"}
	rec = apiJSON(t, "POST", recoveryScanPath, map[string]any{"location": "s3:https://s3.example.org/bucket/testinst", "variables": logins})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "needsPassword") {
		t.Errorf("a later request without the file: %d %s", rec.Code, rec.Body.String())
	}
}

// With the archive of a newer instance of the name, the snapshots of the
// older one come after it, and their keys are not asked for beforehand.
func TestRecoveryScanOffersTheNewerArchiveFirst(t *testing.T) {
	defer apiTestSetup(t)()
	rec := apiJSON(t, "POST", recoveryScanPath, map[string]any{"folder": coretest.ReplacedInstanceFolder(t)})
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	t.Cleanup(backup.ResetKeyringForTest)
	sets, _ := sourcesOf(t, rec.Body.String())["main"]["sets"].([]any)
	if len(sets) != 3 {
		t.Fatalf("sets: %s", rec.Body.String())
	}
	first, second := sets[0].(map[string]any), sets[1].(map[string]any)
	if first["stamp"] != "" || !strings.Contains(first["label"].(string), "newest archive") || second["stamp"] != "20261202-120000" {
		t.Errorf("first %v, then %v", first, second)
	}
}
