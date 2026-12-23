package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/gomarten/marten"
)

const remoteSnapLocation = "s3:https://s3.example.org/bucket/testinst-snapshots"

// remoteSetListing is a restic listing holding one full snapshot set of
// testinst taken at stamp.
func remoteSetListing(t *testing.T, stamp string) string {
	t.Helper()
	internal := core.InternalNameOrEmpty("testinst")
	var paths []string
	for _, suffix := range []string{".sql.gz", ".data.tar.gz", ".folder.tar.gz", ".settings.yml"} {
		paths = append(paths, core.RemoteSnapshotMount+"/"+internal+"-4.0.2-"+stamp+suffix)
	}
	b, _ := json.Marshal([]map[string]any{{
		"id": "feedface0123456789", "time": time.Now().Add(-time.Hour).UTC().Format(time.RFC3339), "paths": paths,
		"hostname": core.ArchiveHostPrefix + internal, "tags": []string{core.RemoteSnapshotTag, stamp},
	}})
	return string(b)
}

// snapshotPlaceRequest sets the snapshot place, kept here too when local.
func snapshotPlaceRequest(local bool) map[string]any {
	r := s3Request()
	r["location"], r["kind"], r["local"] = remoteSnapLocation, core.BackupKindSnapshot, local
	return r
}

// Each kind has its place: the snapshots' place is set, tried, listed,
// kept in both places or only there, and taken away, the archives' staying
// as they are.
func TestSnapshotPlaceRoutes(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	s := &archiveStorage{}
	s.install(t)

	if rec := apiJSON(t, "POST", locationPath+"/test", snapshotPlaceRequest(true)); rec.Code != http.StatusOK {
		t.Fatalf("test: %d %s", rec.Code, rec.Body.String())
	}
	rec := apiJSON(t, "POST", locationPath, snapshotPlaceRequest(true))
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "secret-of-the-key") {
		t.Fatalf("set: %d %s", rec.Code, rec.Body.String())
	}
	if p := decode(t, rec.Body.String())["place"].(map[string]any); p["location"] != remoteSnapLocation || p["local"] != true || p["kind"] != core.BackupKindSnapshot {
		t.Errorf("place: %v", p)
	}
	if a, _ := backup.PlaceOf("testinst", core.BackupKindArchive); a.Location != "" {
		t.Errorf("the archives moved: %+v", a)
	}
	if rec = apiJSON(t, "GET", locationPath+"?kind=snapshot", nil); !strings.Contains(rec.Body.String(), remoteSnapLocation) {
		t.Errorf("GET: %s", rec.Body.String())
	}
	if rec = apiJSON(t, "GET", locationPath, nil); strings.Contains(rec.Body.String(), remoteSnapLocation) {
		t.Errorf("GET without a kind is the archives': %s", rec.Body.String())
	}
	if rec = apiJSON(t, "GET", locationPath+"?kind=elsewhere", nil); rec.Code != http.StatusBadRequest {
		t.Errorf("a bad kind: %d", rec.Code)
	}

	rec = apiJSON(t, "POST", locationPath+"/local", map[string]any{"kind": core.BackupKindSnapshot, "local": false})
	if rec.Code != http.StatusOK || decode(t, rec.Body.String())["local"] != false {
		t.Errorf("only there: %d %s", rec.Code, rec.Body.String())
	}
	if rec = apiJSON(t, "POST", locationPath+"/local", map[string]any{"kind": core.BackupKindArchive, "local": true}); rec.Code != http.StatusBadRequest {
		t.Errorf("both, without a place: %d %s", rec.Code, rec.Body.String())
	}

	s.snapshots = remoteSetListing(t, "20260701-020000")
	rec = apiJSON(t, "GET", "/api/instances/testinst/backups?type=remote-snapshot", nil)
	var sets []backup.RemoteSet
	if err := json.Unmarshal(rec.Body.Bytes(), &sets); err != nil || len(sets) != 1 || sets[0].Stamp != "20260701-020000" || !sets[0].Full {
		t.Errorf("remote list: %d %s", rec.Code, rec.Body.String())
	}
	// both lists say where a set is
	internal := core.InternalNameOrEmpty("testinst")
	dir := core.InstanceBackupDir(internal)
	if err := core.MkdirAllDefault(dir); err != nil {
		t.Fatal(err)
	}
	for _, stamp := range []string{"20260701-020000", "20260702-020000"} {
		prefix := core.JoinPath(dir, internal+"-4.0.2-"+stamp)
		for _, suffix := range []string{core.SnapshotDBSuffix, core.SnapshotDataSuffix} {
			if err := core.WriteFileDefault(prefix+suffix, []byte("x")); err != nil {
				t.Fatal(err)
			}
		}
		coretest.WriteFullSetParts(t, prefix)
	}
	rec = apiJSON(t, "GET", "/api/instances/testinst/backups", nil)
	var here []backup.SnapshotInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &here); err != nil || len(here) != 2 {
		t.Fatalf("list here: %d %s", rec.Code, rec.Body.String())
	}
	for _, h := range here {
		if want := map[string]string{"20260701-020000": core.BackupWhereBoth, "20260702-020000": core.BackupWhereUnsent}[h.TimestampStr]; h.Where != want {
			t.Errorf("%s is %q, want %q", h.TimestampStr, h.Where, want)
		}
	}
	// a place that fails holds up no list: where is left empty
	s.fail = "Fatal: unable to open repository"
	backup.ForgetSharedListings() // as after sharedListingFor
	rec = apiJSON(t, "GET", "/api/instances/testinst/backups", nil)
	if err := json.Unmarshal(rec.Body.Bytes(), &here); rec.Code != http.StatusOK || err != nil || len(here) != 2 || here[0].Where != "" {
		t.Errorf("a failing place: %d %s", rec.Code, rec.Body.String())
	}
	s.fail = ""
	rec = apiJSON(t, "GET", "/api/instances/testinst/backups?type=remote-snapshot", nil)
	if err := json.Unmarshal(rec.Body.Bytes(), &sets); err != nil || len(sets) != 1 || sets[0].Where != core.BackupWhereBoth {
		t.Errorf("remote list, where: %d %s", rec.Code, rec.Body.String())
	}
	if rec = apiJSON(t, "GET", "/api/instances/testinst/backups?type=remote-archive", nil); rec.Code != http.StatusBadRequest {
		t.Errorf("listing a place that isn't set: %d %s", rec.Code, rec.Body.String())
	}
	// a backup goes to the remote place in the run that makes it: there is
	// no sending of its own
	if rec = apiJSON(t, "POST", "/api/instances/testinst/backup", map[string]any{"type": "remote-snapshot"}); rec.Code != http.StatusBadRequest {
		t.Errorf("a send of its own: %d %s", rec.Code, rec.Body.String())
	}
	if rec = apiJSON(t, "POST", "/api/instances/testinst/backups/prune?type=remote-snapshot", nil); rec.Code != http.StatusOK {
		t.Errorf("remote prune: %d %s", rec.Code, rec.Body.String())
	}

	if rec = apiJSON(t, "DELETE", locationPath+"?kind=snapshot&leaveOnlyCopies=true", nil); rec.Code != http.StatusOK || decode(t, rec.Body.String())["location"] != "" {
		t.Errorf("back: %d %s", rec.Code, rec.Body.String())
	}
}

// The retention of each place is read and set by its name.
func TestPlaceRetentionRoutes(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	place := core.PlaceName(core.BackupKindSnapshot, core.BackupPlaceRemote)
	rec := apiJSON(t, "POST", "/api/instances/testinst/backups/retention?place="+place, map[string]any{"keepDays": 3, "keepWeekly": 2, "keepMonthly": 1})
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if r := backup.PlaceRetention("testinst", place); r.KeepDays != 3 {
		t.Errorf("place retention: %+v", r)
	}
	if r := backup.RetentionOf("testinst"); r.KeepDays == 3 {
		t.Errorf("the retention here changed: %+v", r)
	}
	got := decode(t, apiJSON(t, "GET", "/api/instances/testinst/backups/retention?place="+place, nil).Body.String())
	if got["own"] != true || got["retention"].(map[string]any)["keepDays"] != float64(3) {
		t.Errorf("GET: %v", got)
	}
	got = decode(t, apiJSON(t, "GET", "/api/instances/testinst/backups/retention?place=archive-local", nil).Body.String())
	if got["own"] != false {
		t.Errorf("a place without its own: %v", got)
	}
	if rec = apiJSON(t, "GET", "/api/instances/testinst/backups/retention?place=elsewhere", nil); rec.Code != http.StatusBadRequest {
		t.Errorf("a bad place: %d", rec.Code)
	}
}

// A restore from the remote place fetches the set first, then replaces.
func TestReplaceFromTheRemotePlace(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	var fetched string
	origFetch, origReplace := fetchRemoteSnapshot, replaceInstance
	t.Cleanup(func() { fetchRemoteSnapshot, replaceInstance = origFetch, origReplace })
	fetchRemoteSnapshot = func(givenName, target string) (string, error) {
		fetched = target
		return "20260701-020000", nil
	}
	var got engine.ReplaceOptions
	replaceInstance = func(givenName string, opts engine.ReplaceOptions) (engine.ReplaceResult, error) {
		got = opts
		return engine.ReplaceResult{Stamp: opts.Stamp}, nil
	}
	rec := apiJSON(t, "POST", "/api/instances/testinst/replace", map[string]any{"remote": true, "stamp": "20260701", "takeName": true})
	if rec.Code != http.StatusOK || fetched != "20260701" || got.Stamp != "20260701-020000" {
		t.Errorf("%d %s; fetched %q, restored %q", rec.Code, rec.Body.String(), fetched, got.Stamp)
	}
}

// A recovery scan of a snapshot place lists the instances and their sets.
func TestRecoveryScanOfASnapshotPlace(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	orig := recoverySourcesAtSnapshots
	t.Cleanup(func() { recoverySourcesAtSnapshots = orig })
	recoverySourcesAtSnapshots = func(l backup.RemotePlace, password string) ([]engine.RecoverySource, error) {
		return []engine.RecoverySource{{GivenName: "main", Internal: "main-1a2b3c4d", SnapshotLocation: l.Location, HasArchivePassword: true,
			RemoteSets: []backup.RemoteSet{{Stamp: "20260702-020000", Full: true, Time: time.Now(), ELNVersion: "4.0.2"}}}}, nil
	}
	req := snapshotPlaceRequest(false)
	req["password"] = "pw"
	rec := apiJSON(t, "POST", "/api/system/recovery/scan", req)
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	src := decode(t, rec.Body.String())["sources"].([]any)[0].(map[string]any)
	sets := src["sets"].([]any)
	if src["snapshotLocation"] != remoteSnapLocation || len(sets) != 1 || sets[0].(map[string]any)["stamp"] != "20260702-020000" {
		t.Errorf("source: %v", src)
	}
}

// A remote place that refuses (wrong login, unreachable) is not a fault of
// the dashboard: listing, pruning and fetching from it answer 502 with
// restic's sentence, while a place that is not set stays a 400.
func TestRemotePlaceRefusalIsNotAServerFault(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	s := &archiveStorage{}
	s.install(t)
	if rec := apiJSON(t, "POST", locationPath, snapshotPlaceRequest(true)); rec.Code != http.StatusOK {
		t.Fatalf("set: %d %s", rec.Code, rec.Body.String())
	}
	s.fail = "Fatal: unable to open repository: The access key id you provided does not exist"
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"GET", "/api/instances/testinst/backups?type=remote-snapshot", nil},
		{"POST", "/api/instances/testinst/backups/prune?type=remote-snapshot", nil},
		{"POST", "/api/instances/testinst/replace", map[string]any{"remote": true, "takeName": true}},
	} {
		rec := apiJSON(t, c.method, c.path, c.body)
		if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "access key id") {
			t.Errorf("%s %s: %d %s", c.method, c.path, rec.Code, rec.Body.String())
		}
	}
}

// A backup run that cannot reach its remote place is not a server fault
// either: the run wraps the place's refusal, and the answer is still 502
// with the place's sentence.
func TestBackupRunRefusedByThePlace(t *testing.T) {
	refused := &backup.RemotePlaceError{Err: core.ToError("Fatal: unable to open repository: The access key id you provided does not exist")}
	runErr := core.ToError("snapshot 261222-120000 of testinst was taken here, but not sent to its remote place: %w", refused)
	app := marten.New()
	app.POST("/run", func(c *marten.Ctx) error { return placeError(c, runErr) })
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest("POST", "/run", nil))
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "access key id") {
		t.Errorf("run refused by the place: %d %s", rec.Code, rec.Body.String())
	}
}
