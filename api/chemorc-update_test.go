package api

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
)

// updateTestSetup stubs everything an update of chemOrc touches: the answer
// of GitHub, the download, the program file (a scratch file) and the restart.
// It returns the program file and the number of restarts scheduled.
func updateTestSetup(t *testing.T, latest string) (exe string, restarts *int, downloads *[]string) {
	t.Helper()
	teardown := apiTestSetup(t)
	t.Cleanup(teardown)
	exe = filepath.Join(t.TempDir(), "chemOrc")
	if err := os.WriteFile(exe, []byte("old"), 0o750); err != nil {
		t.Fatal(err)
	}
	origCheck, origExe, origDownload, origSchedule := engine.CheckLatestVersion, engine.CurrentExecutable, core.DownloadFile, scheduleRestart
	t.Cleanup(func() {
		engine.CheckLatestVersion, engine.CurrentExecutable, core.DownloadFile, scheduleRestart = origCheck, origExe, origDownload, origSchedule
		forgetUpdateCheck()
		restartMu.Lock()
		restartProgram = ""
		restartMu.Unlock()
	})
	forgetUpdateCheck()
	APIToken, tokenExplicit = "", false
	t.Cleanup(func() { APIToken, tokenExplicit = "", false })
	engine.CheckLatestVersion = func() (string, error) { return latest, nil }
	engine.CurrentExecutable = func() (string, error) { return exe, nil }
	restarts, downloads = new(int), new([]string)
	scheduleRestart = func() { *restarts++ }
	origDigest := engine.ReleaseAssetDigest
	t.Cleanup(func() { engine.ReleaseAssetDigest = origDigest })
	sum := sha256.Sum256([]byte("new"))
	engine.ReleaseAssetDigest = func(string, string) (string, int64, error) {
		return core.ReleaseDigestPrefix + hex.EncodeToString(sum[:]), 3, nil
	}
	core.DownloadFile = func(fileURL, downloadLocation string) (string, error) {
		*downloads = append(*downloads, fileURL)
		p := downloadLocation
		return p, core.WriteFileDefault(p, []byte("new"))
	}
	return exe, restarts, downloads
}

func updateRequest(t *testing.T, method string) (int, map[string]any) {
	t.Helper()
	return telemetryRequest(t, NewServer(), method, "/api/system/chemorc-update")
}

func TestChemOrcUpdateCheck(t *testing.T) {
	updateTestSetup(t, "99.0.0")
	code, body := updateRequest(t, "GET")
	if code != http.StatusOK || body["available"] != true || body["latest"] != "99.0.0" || body["current"] != core.VersionCLI || body["airgapped"] != false {
		t.Errorf("a newer release: %d %v", code, body)
	}
}

func TestChemOrcUpdateCheckNothingNewer(t *testing.T) {
	updateTestSetup(t, core.VersionCLI)
	_, body := updateRequest(t, "GET")
	if body["available"] != false || body["latest"] != core.VersionCLI {
		t.Errorf("the same release: %v", body)
	}
}

func TestChemOrcUpdateCheckFailureIsNoUpdate(t *testing.T) {
	updateTestSetup(t, "")
	engine.CheckLatestVersion = func() (string, error) { return "", core.ToError("GitHub did not answer") }
	code, body := updateRequest(t, "GET")
	if code != http.StatusOK || body["available"] != false || body["checkFailed"] != true {
		t.Errorf("a failed check: %d %v", code, body)
	}
}

// GitHub is asked once per cache period, not once per page load.
func TestChemOrcUpdateCheckIsCached(t *testing.T) {
	updateTestSetup(t, "99.0.0")
	asked := 0
	engine.CheckLatestVersion = func() (string, error) { asked++; return "99.0.0", nil }
	updateRequest(t, "GET")
	updateRequest(t, "GET")
	if asked != 1 {
		t.Errorf("GitHub was asked %d times, want 1", asked)
	}
}

func TestChemOrcUpdateAirgappedHasNoUpdate(t *testing.T) {
	_, restarts, downloads := updateTestSetup(t, "99.0.0")
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)
	engine.CheckLatestVersion = func() (string, error) {
		t.Error("an air-gapped installation asked GitHub")
		return "", nil
	}
	_, body := updateRequest(t, "GET")
	if body["airgapped"] != true || body["available"] != false {
		t.Errorf("air-gapped check: %v", body)
	}
	code, body := updateRequest(t, "POST")
	if code != http.StatusBadRequest || !strings.Contains(body["error"].(string), "air-gapped") {
		t.Errorf("air-gapped update: %d %v", code, body)
	}
	if len(*downloads) != 0 || *restarts != 0 {
		t.Errorf("air-gapped update downloaded %v and restarted %d times", *downloads, *restarts)
	}
}

func TestChemOrcUpdateSwapsAndRestarts(t *testing.T) {
	exe, restarts, downloads := updateTestSetup(t, "99.0.0")
	code, body := updateRequest(t, "POST")
	if _, err := GenerateToken(); err != nil { // after the request: the server would not answer without it
		t.Fatal(err)
	}
	if code != http.StatusOK || body["status"] != "success" || body["version"] != "99.0.0" || body["restarting"] != true {
		t.Fatalf("update: %d %v", code, body)
	}
	asset, err := engine.ReleaseAssetName(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Skipf("no release asset for this platform: %v", err)
	}
	if want := core.RepositoryGH + "/releases/download/99.0.0/" + asset; !slices.Contains(*downloads, want) {
		t.Errorf("downloaded %v, want %s", *downloads, want)
	}
	if got, _ := os.ReadFile(exe); string(got) != "new" {
		t.Errorf("the program holds %q, want the new one", got)
	}
	stat, err := os.Stat(exe + core.RetiredProgramSuffix)
	if err != nil {
		t.Fatalf("the old program was not kept: %v", err)
	}
	if runtime.GOOS != "windows" && stat.Mode().Perm()&0o111 != 0 {
		t.Errorf("the old program can still be run: %v", stat.Mode())
	}
	if *restarts != 1 {
		t.Errorf("restarts scheduled = %d, want 1", *restarts)
	}
	program, env, ok := TakeRestart()
	if !ok || program != exe {
		t.Errorf("restart wants %q (%v), want %q", program, ok, exe)
	}
	if !slices.Contains(env, core.GUITokenEnv+"="+APIToken) {
		t.Errorf("the new program is not given the generated token: %v", env)
	}
}

// A token the operator gave goes the way it came: through --token's variable.
func TestRestartHandsOverAnExplicitToken(t *testing.T) {
	updateTestSetup(t, "99.0.0")
	updateRequest(t, "POST")
	SetToken("an-explicit-token-of-length") // the server would not answer without it, so set after the request
	_, env, _ := TakeRestart()
	if !slices.Contains(env, core.ServerTokenEnv+"=an-explicit-token-of-length") {
		t.Errorf("explicit token not handed over: %v", env)
	}
}

func TestChemOrcUpdateNothingNewerChangesNothing(t *testing.T) {
	exe, restarts, downloads := updateTestSetup(t, core.VersionCLI)
	code, _ := updateRequest(t, "POST")
	if code != http.StatusBadRequest || len(*downloads) != 0 || *restarts != 0 {
		t.Errorf("up to date: %d, downloads %v, restarts %d", code, *downloads, *restarts)
	}
	if got, _ := os.ReadFile(exe); string(got) != "old" {
		t.Errorf("the program holds %q", got)
	}
}

func TestChemOrcUpdateDryRunChangesNothing(t *testing.T) {
	exe, restarts, downloads := updateTestSetup(t, "99.0.0")
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	code, body := updateRequest(t, "POST")
	if code != http.StatusOK || body["restarting"] != false || !strings.Contains(body["message"].(string), "[DRY-RUN]") {
		t.Errorf("dry run: %d %v", code, body)
	}
	if len(*downloads) != 0 || *restarts != 0 {
		t.Errorf("a dry run downloaded %v and restarted %d times", *downloads, *restarts)
	}
	if got, _ := os.ReadFile(exe); string(got) != "old" {
		t.Errorf("the program holds %q", got)
	}
	if _, _, ok := TakeRestart(); ok {
		t.Error("a dry run asked for a restart")
	}
}

func TestChemOrcUpdateFailedDownloadKeepsTheProgram(t *testing.T) {
	exe, restarts, _ := updateTestSetup(t, "99.0.0")
	core.DownloadFile = func(string, string) (string, error) { return "", core.ToError("offline") }
	code, _ := updateRequest(t, "POST")
	if code < 400 || *restarts != 0 {
		t.Errorf("failed download: %d, restarts %d", code, *restarts)
	}
	if got, _ := os.ReadFile(exe); string(got) != "old" {
		t.Errorf("the program holds %q", got)
	}
}

func TestChemOrcUpdateRouteHasATitle(t *testing.T) {
	if got := operationTitle(http.MethodPost, "/api/system/chemorc-update"); strings.HasPrefix(got, "POST ") {
		t.Errorf("the update has no title: %q", got)
	}
}

// the session of the open page goes to the new program, so the page stays signed in
func TestRestartHandsOverTheSession(t *testing.T) {
	updateTestSetup(t, "99.0.0")
	if _, err := newSessionCookieToken(); err != nil {
		t.Fatal(err)
	}
	updateRequest(t, "POST")
	_, env, ok := TakeRestart()
	if !ok || !slices.Contains(env, core.GUISessionEnv+"="+currentSessionCookieToken()) {
		t.Errorf("session not handed over: %v", env)
	}
	AdoptSession("abc123")
	if currentSessionCookieToken() != "abc123" {
		t.Error("AdoptSession did not install the session")
	}
}

// A download that is not what GitHub publishes for the program leaves it as
// it was, schedules no restart and gives the reason in the answer.
func TestChemOrcUpdateRefusesADownloadThatDoesNotMatchTheDigest(t *testing.T) {
	exe, restarts, _ := updateTestSetup(t, "99.0.0")
	engine.ReleaseAssetDigest = func(string, string) (string, int64, error) {
		return core.ReleaseDigestPrefix + strings.Repeat("0", 64), 3, nil
	}
	code, body := updateRequest(t, "POST")
	if code < 400 || *restarts != 0 {
		t.Errorf("mismatch: %d, restarts %d", code, *restarts)
	}
	if msg, _ := body["error"].(string); !strings.Contains(msg, "does not match the checksum GitHub publishes") {
		t.Errorf("the answer does not say why: %v", body)
	}
	if got, _ := os.ReadFile(exe); string(got) != "old" {
		t.Errorf("the program holds %q", got)
	}
}
