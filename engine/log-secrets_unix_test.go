//go:build !windows

package engine

import (
	"bytes"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"filippo.io/age"
	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/chigopher/pathlib"
	"github.com/rs/zerolog"
)

// logScanSecrets are planted in the configuration, the environment, the
// command line and what the (fake) docker prints; none may reach
// chem_orc.log, at any level.
var logScanSecrets = []string{
	"ARGVPASSfake01", "ARGVTOKENfake02", "ARGVVALUEfake03", // the command line
	"ENVPASSfake04",            // the environment docker sees
	"SKBfake05", "DBURLfake06", // compose up's output
	"USERPWfake07",                    // a user's password, sent on stdin, echoed by a failing rails
	"RESTICfake08", "RESTICOUTfake09", // restic's password and its failing output
	"GUITOKENfake10",                // the dashboard's session token
	"CONFTOKENfake11", "SMTPfake12", // chem_orc.yml
	"ARGVENVfake13",              // a value passed to docker on its command line
	"REGISTERfake14@example.org", // the address registered for the mailing list
}

// fakeDocker answers like docker would, printing secrets where a real one
// could: the environment and resolved values in compose output, the stdin
// of a failing rails runner, a failing restic's complaint.
const fakeDocker = `#!/bin/sh
case "$*" in
  *" up -d"*)
    echo "eln-1  | SECRET_KEY_BASE=SKBfake05"
    echo "db-1   | connecting to postgres://chemotion:DBURLfake06@db:5432/chemotion"
    env | grep POSTGRES_PASSWORD
    exit 0 ;;
  *"rails runner"*)
    echo "ERROR: could not create the user from:"
    cat
    exit 1 ;;
  *restic*)
    echo "Fatal: wrong password or no key found (RESTIC_PASSWORD=RESTICOUTfake09)"
    echo '{"message_type":"error","password":"RESTICOUTfake09"}'
    exit 1 ;;
esac
echo "$@"
`

// Representative flows run with known fake secrets in the configuration,
// the environment and on the command line, with --debug so that every
// level is written; then every line of chem_orc.log is scanned for them.
func TestNoSecretReachesTheLog(t *testing.T) {
	coretest.CoreTestFixture(t)
	dir := core.WorkDir.String()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, core.Virtualizer), []byte(fakeDocker), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("POSTGRES_PASSWORD", "ENVPASSfake04")

	// the real file logger, at trace, as with --debug
	origArgs, origLog, origBoth, origLevel := os.Args, core.ZLog, core.ZBoth, zerolog.GlobalLevel()
	t.Cleanup(func() {
		os.Args, core.ZLog, core.ZBoth = origArgs, origLog, origBoth
		zerolog.SetGlobalLevel(origLevel)
	})
	os.Args = []string{"chemOrc", "-q", "--debug", "instance", "users", "new", "--password", "ARGVPASSfake01",
		"--server-token=ARGVTOKENfake02", "--value", "ARGVVALUEfake03"}
	core.WorkDir = *pathlib.NewPath(dir)
	core.InitLog()

	// chem_orc.yml with the secrets a configuration holds
	configPath := core.WorkDir.Join(core.DefaultConfigFilepath).String()
	core.Conf.SetConfigFile(configPath)
	core.Conf.Set("version", "3.0")
	core.Conf.Set(core.JoinKey(core.StateWord, "version"), core.VersionCLI)
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), true) // as in a cron run: docker output goes to the log
	core.Conf.Set(core.JoinKey("gui_state", "token"), "CONFTOKENfake11")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "main", "name"), "main-1234")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "main", "resticPassword"), "RESTICfake08")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "main", "env", "SMTP_PASSWORD"), "SMTPfake12")
	defer core.SetCrontabMocksForTest(func() (string, error) { return "", nil }, func(string) error { return nil })()
	if err := core.WriteConfig(true); err != nil {
		t.Fatal(err)
	}
	instanceDir := core.WorkDir.Join(core.InstancesWord, "main-1234").String()
	for _, f := range []string{core.ComposeFilename, core.OrcComposeFilename} {
		writeBundleFile(t, core.InstancesWord+"/main-1234/"+f, "services: {}\n")
	}

	core.LogRunHeader()
	// compose up, streamed into the log line by line
	_ = core.CallVirtualizerDir(instanceDir, []string{"compose", "up", "-d"})
	// a one-off container given a password on docker's command line
	_ = core.CallVirtualizerDir(instanceDir, []string{"compose", "run", "--rm", "-e", "PGPASSWORD=ARGVENVfake13", "eln", "true"})
	// a user created, the password on stdin; rails fails and echoes it
	_ = CreateUser("main", "someone@example.org", "Some", "One", "Person", "SO", "USERPWfake07")
	// restic fails, saying something about its password
	writeBundleFile(t, "instances/main-1234/"+core.InstanceArchiveFolder+"/config", "")
	_, _ = backup.ResticSnapshots("main")
	// the dashboard's address with its token, shown but not logged
	core.InfoWithSecret("Open http://localhost:4000/?token=GUITOKENfake10", "GUITOKENfake10")
	// the installation key: an Ed25519 key checked, upgraded on request and
	// signing a telemetry report and a preview; neither its seed nor the
	// ML-DSA seed derived from it may show, in base64 or hex
	keySecrets := installationKeyFlows(t)
	// an address registered for the mailing list: on the command line and
	// sent to the stand-in receiver
	registerFlow(t)
	// the backup keys: made, kept, given for a run, used to decrypt a set
	// file, re-keyed and exported; no age secret key may show
	keySecrets = append(keySecrets, backupKeyFlows(t)...)

	var all strings.Builder
	for _, part := range core.OpenLogParts() {
		reader, err := part.Reader()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(reader)
		part.File.Close()
		if err != nil {
			t.Fatal(err)
		}
		all.Write(content)
	}
	log := all.String()
	// the flows did run and log
	for _, want := range []string{"Mailing-list registration delivered", `"subprocess":"docker compose`, `"action":"user new"`, "restic", `"command":`, `"choice":"make a new key"`, "Telemetry report delivered", `"decision":"backup encryption"`, `"choice":"export"`} {
		if !strings.Contains(log, want) {
			t.Fatalf("the log lacks %s; the flows did not run as planned:\n%s", want, log)
		}
	}
	for _, line := range strings.Split(log, "\n") {
		if strings.Contains(line, "AGE-SECRET-KEY-") && !strings.Contains(line, "AGE-SECRET-KEY-"+core.Redacted) {
			t.Errorf("an age secret key reached the log:\n%s", line)
		}
		for _, secret := range append(logScanSecrets, keySecrets...) {
			if strings.Contains(line, secret) {
				t.Errorf("secret %s reached the log:\n%s", secret, line)
			}
		}
	}
}

// installationKeyFlows runs what handles the installation key with keys
// made here: a key made by the check at the start of a run, then a hybrid key checked, a telemetry report sent to a stand-in
// receiver and a preview. It returns the keys' secrets as they could be
// written: the seeds and the ML-DSA half's derived seed, each in base64 and
// in hex.
func installationKeyFlows(t *testing.T) []string {
	t.Helper()
	raw := make([]byte, core.SignatureSeedBytes)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	if res, err := CheckInstallation(InstallationAtStart); err != nil || !res.Created {
		t.Fatalf("no key was made: %+v, %v", res, err)
	}
	key := core.InstallationKey{Alg: core.InstallationKeyAlg, Seed: base64.StdEncoding.EncodeToString(raw)}
	if err := core.SetInstallation(key, nil); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteConfig(false); err != nil {
		t.Fatal(err)
	}
	if _, err := CheckInstallation(InstallationAtStart); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"status":"ok"}`)) }))
	t.Cleanup(srv.Close)
	t.Setenv(core.TelemetryURLEnv, srv.URL)
	core.Conf.Set(telemetryKey("enabled"), true)
	if _, err := SendTelemetry(true); err != nil {
		t.Fatalf("send: %v", err)
	}
	_, _, _, _ = TelemetryPreview()

	mldsaSeed, err := hkdf.Key(sha256.New, raw, nil, core.SignatureSeedInfo+core.SignatureAlgMLDSA44, core.SignatureSeedBytes)
	if err != nil {
		t.Fatal(err)
	}
	return []string{key.Seed, hex.EncodeToString(raw), base64.StdEncoding.EncodeToString(mldsaSeed), hex.EncodeToString(mldsaSeed)}
}

// backupKeyFlows runs what handles the backup keys of instance main: the
// encryption switched on (a new key), the key exported, given for a run,
// used to read an encrypted set file, a second key made and the encryption
// switched off. It returns the keys' secret lines as they could be written
// (whole, and without their prefix).
func backupKeyFlows(t *testing.T) []string {
	t.Helper()
	t.Cleanup(backup.ResetKeyringForTest)
	status, _, err := backup.EncryptionOn("main", false)
	if err != nil {
		t.Fatalf("encryption on: %v", err)
	}
	first, _, err := backup.ExportKey("main", "")
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	given := filepath.Join(t.TempDir(), "given.age-key")
	if err := os.WriteFile(given, first, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := backup.AddKeyFile(given); err != nil {
		t.Fatalf("key file: %v", err)
	}
	recipient, err := age.ParseHybridRecipient(status.Recipient)
	if err != nil {
		t.Fatal(err)
	}
	var sealed bytes.Buffer
	w, err := age.Encrypt(&sealed, recipient)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("settings: true\n"))
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	setFile := filepath.Join(t.TempDir(), "main-1234.2026-12-08T10-00-00Z.settings.yml"+core.BackupEncryptedSuffix)
	if err := os.WriteFile(setFile, sealed.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := backup.ReadSetFile(setFile); err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if _, _, err := backup.EncryptionOn("main", true); err != nil {
		t.Fatalf("new key: %v", err)
	}
	second, _, err := backup.ExportKey("main", "")
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if err := backup.EncryptionOff("main"); err != nil {
		t.Fatalf("encryption off: %v", err)
	}

	var secrets []string
	for _, content := range [][]byte{first, second} {
		for _, line := range strings.Split(string(content), "\n") {
			if strings.HasPrefix(line, "AGE-SECRET-KEY-") {
				secrets = append(secrets, line, line[strings.LastIndex(line, "-")+1:])
			}
		}
	}
	if len(secrets) != 4 {
		t.Fatalf("expected two secret keys in the exports, found %d lines", len(secrets)/2)
	}
	return secrets
}

// registerFlow logs a command line that registers an address for the mailing
// list, as each run logs its own, and sends the address to the stand-in
// receiver that installationKeyFlows set up.
func registerFlow(t *testing.T) {
	t.Helper()
	orig := os.Args
	t.Cleanup(func() { os.Args = orig })
	for _, args := range [][]string{
		{"chemOrc", "-q", "system", "telemetry", "register", "--email", "REGISTERfake14@example.org"},
		{"chemOrc", "-q", "system", "telemetry", "register", "--email=REGISTERfake14@example.org"},
	} {
		os.Args = args
		core.LogWhere()
	}
	if res, err := RegisterForMailingList("REGISTERfake14@example.org"); err != nil || res != RegisterSent {
		t.Fatalf("register: %v, %v", res, err)
	}
}
