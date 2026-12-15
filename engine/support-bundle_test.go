package engine

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"gopkg.in/yaml.v3"
)

// bundleFakeSecrets are planted in every part a support bundle is made from;
// none may reach it.
var bundleFakeSecrets = []string{
	"GUITOKENfake01", "RESTICfake02", "SMTPfake03", "CONFIGPASSfake04", "LOGJSONfake05", "LOGENVfake06",
	"PGPASSfake07", "SKBfake08", "DBURLfake09", "RESOLVEDfake10", "CONTAINERfake11", "PROXYURLfake12",
	"PROXYTOKENfake13", "PROXYCONFfake14", "TLSKEYfake15", "OTPfake16", "LOGGZfake17", "LOGWARNfake18",
}

func writeBundleFile(t *testing.T, rel, content string) {
	t.Helper()
	path := core.WorkDir.Join(filepath.FromSlash(rel)).String()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// bundleFixture is an installation with one instance, main, whose every
// file, command output and log holds known fake secrets.
func bundleFixture(t *testing.T) (seed string) {
	t.Helper()
	coretest.CoreTestFixture(t)
	defer core.SetCrontabMocksForTest(func() (string, error) { return "", nil }, func(string) error { return nil })()
	configPath := core.WorkDir.Join(core.DefaultConfigFilepath)
	if err := configPath.WriteFile([]byte("version: \"3.0\"\ncli_state:\n  version: 3.0.0\n")); err != nil {
		t.Fatal(err)
	}
	core.Conf.SetConfigFile(configPath.String())
	if _, err := CheckInstallation(InstallationAtStart); err != nil {
		t.Fatal(err)
	}
	seed = core.CurrentInstallationKey().Seed
	core.Conf.Set(core.JoinKey(core.InstancesWord, "main", "name"), "main-1234")

	// chem_orc.yml as written, plus secrets in every section that has them
	raw, err := os.ReadFile(configPath.String())
	if err != nil {
		t.Fatal(err)
	}
	var config map[string]any
	if err := yaml.Unmarshal(raw, &config); err != nil {
		t.Fatal(err)
	}
	config["gui_state"] = map[string]any{"port": 4000, "token": "GUITOKENfake01"}
	config["instances"] = map[string]any{"main": map[string]any{
		"name": "main-1234", "resticpassword": "RESTICfake02",
		"env":    map[string]any{"SMTP_PASSWORD": "SMTPfake03"},
		"config": map[string]any{"storage": map[string]any{"password": "CONFIGPASSfake04"}},
	}}
	out, _ := yaml.Marshal(config)
	writeBundleFile(t, core.DefaultConfigFilepath, string(out))

	writeBundleFile(t, core.LogFilename, `{"level":"info","resticpassword":"LOGJSONfake05","message":"x"}`+"\n")
	writeBundleFile(t, core.LogFilename+".1", `{"level":"info","message":"ran restic with RESTIC_PASSWORD=LOGENVfake06"}`+"\n")
	// a rotated file is compressed, and the warn file is its own
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	_, _ = zw.Write([]byte(`{"level":"warn","message":"ran restic with RESTIC_PASSWORD=LOGGZfake17"}` + "\n"))
	_ = zw.Close()
	writeBundleFile(t, core.LogFilename+".2.gz", gz.String())
	writeBundleFile(t, core.LogWarnFilename, `{"level":"warn","resticpassword":"LOGWARNfake18","message":"y"}`+"\n")

	inst := core.InstancesWord + "/main-1234/"
	writeBundleFile(t, inst+core.ComposeFilename, "services:\n  db:\n    environment:\n      - POSTGRES_PASSWORD=PGPASSfake07\n")
	writeBundleFile(t, inst+core.OrcComposeFilename, "services:\n  eln:\n    environment:\n      SECRET_KEY_BASE: SKBfake08\n      OTP_SECRET_KEY: OTPfake16\n")
	writeBundleFile(t, inst+core.AdminComposeFilename, "services:\n  eln:\n    environment:\n      DATABASE_URL: postgres://chemotion:DBURLfake09@db/chemotion\n")

	writeBundleFile(t, "proxy/"+core.ComposeFilename, "services:\n  traefik:\n    environment:\n      CF_DNS_API_TOKEN: PROXYTOKENfake13\n")
	writeBundleFile(t, "proxy/shib.conf", "ShibSetting password=PROXYCONFfake14\n")
	writeBundleFile(t, "proxy/ssl/server.key", "TLSKEYfake15\n")
	writeBundleFile(t, "proxy/server.key", "TLSKEYfake15\n")

	origExec := core.ExecCommandDir
	t.Cleanup(func() { core.ExecCommandDir = origExec })
	core.ExecCommandDir = func(_ string, _ io.Reader, _ string, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		switch {
		case len(args) > 3 && args[0] == "compose" && args[1] == "config" && args[2] == "--output":
			resolved := "services:\n  eln:\n    environment:\n      SECRET_KEY_BASE: RESOLVEDfake10\n"
			return nil, os.WriteFile(args[3], []byte(resolved), 0o600)
		case args[0] == "ps" && strings.Contains(joined, "label="+core.ComponentLabel+"="):
			// a companion's containers: one per component, named after it
			_, component, _ := strings.Cut(joined, "label="+core.ComponentLabel+"=")
			component, _, _ = strings.Cut(component, " ")
			return []byte("chemorc-" + component + "-1\n"), nil
		case args[0] == "ps" && !strings.Contains(joined, "--filter "+"label="+core.InstallationLabel):
			return []byte("eln\teln1\n"), nil // GetServices
		case args[0] == "logs":
			return []byte("2026-12-06T10:00:00Z started with password=CONTAINERfake11\n"), nil
		case args[0] == "info":
			return []byte("HTTP Proxy: http://someone:PROXYURLfake12@proxy.example:3128\n"), nil
		case args[0] == "version":
			return []byte("Server: Docker Engine 28.1.1\n"), nil
		}
		return []byte(joined + "\n"), nil
	}
	return seed
}

// The bundle holds every part the plan names, and no secret planted in any
// of them.
func TestSupportBundleHoldsEverythingAndNoSecret(t *testing.T) {
	seed := bundleFixture(t)
	dest := core.WorkDir.Join("bundle.tar.gz").String()
	if err := SupportBundle(dest, false); err != nil {
		t.Fatalf("SupportBundle: %v", err)
	}
	info, err := os.Stat(dest)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != core.PrivateFileMode {
		t.Errorf("bundle mode %v, want %v", mode, core.PrivateFileMode)
	}
	members := logTestReadDump(t, dest)
	id := core.InstallationID()
	for _, want := range []string{
		"chemorc/" + core.LogFilename, "chemorc/" + core.LogFilename + ".1", "chemorc/" + core.LogFilename + ".2", "chemorc/" + core.LogWarnFilename, "chemorc/" + core.DefaultConfigFilepath,
		"instances/main/" + core.ComposeFilename, "instances/main/" + core.OrcComposeFilename,
		"instances/main/" + core.AdminComposeFilename, "instances/main/" + core.ComposeConfigFilename,
		"instances/main/logs/eln.log", "docker/version.txt", "docker/info.txt", "docker/ps-" + id + ".txt",
		"docker/networks-" + id + ".txt", "docker/volumes-" + id + ".txt", "host/disk-free.txt",
		"proxy/" + core.ComposeFilename, "proxy/shib.conf", "README.txt",
	} {
		if _, ok := members[want]; !ok {
			t.Errorf("member %s missing; have %v", want, keysOfLogTestMap(members))
		}
	}
	for name := range members {
		if strings.HasSuffix(name, ".key") {
			t.Errorf("a key file went into the bundle: %s", name)
		}
	}
	if ps := members["docker/ps-"+id+".txt"]; !strings.Contains(ps, "ps -a --filter label="+core.InstallationLabel+"="+id) {
		t.Errorf("docker ps not filtered by this installation: %q", ps)
	}
	for name, content := range members {
		for _, secret := range append(bundleFakeSecrets, seed) {
			if strings.Contains(content, secret) {
				t.Errorf("secret %s reached bundle member %s:\n%s", secret, name, content)
			}
		}
	}
	if seed == "" {
		t.Error("the fixture has no installation key to plant")
	}
	// the planted parts did reach the bundle, redacted
	for _, name := range []string{"chemorc/" + core.DefaultConfigFilepath, "chemorc/" + core.LogFilename,
		"instances/main/" + core.ComposeConfigFilename, "instances/main/logs/eln.log", "docker/info.txt", "proxy/shib.conf"} {
		if !strings.Contains(members[name], core.Redacted) {
			t.Errorf("%s shows no redaction:\n%s", name, members[name])
		}
	}
}

func TestSupportBundleNeverOverwritesAFile(t *testing.T) {
	bundleFixture(t)
	dest := core.WorkDir.Join("bundle.tar.gz").String()
	if err := os.WriteFile(dest, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SupportBundle(dest, false); err == nil {
		t.Fatal("SupportBundle wrote over an existing file")
	}
	if got, _ := os.ReadFile(dest); string(got) != "mine" {
		t.Errorf("the existing file changed: %q", got)
	}
}

// Every companion of the registry is in the bundle: its compose file, its
// other configuration files and the tail of its containers' logs, redacted
// - a third entry as much as the proxy and Dozzle.
func TestSupportBundleHoldsEveryCompanion(t *testing.T) {
	bundleFixture(t)
	fake := coretest.FakeCompanion(t)
	writeBundleFile(t, "dozzle/"+core.ComposeFilename, "services:\n  dozzle:\n    image: amir20/dozzle\n")
	writeBundleFile(t, fake.Folder+"/"+core.ComposeFilename, "services:\n  tc:\n    environment:\n      TC_PASSWORD: PGPASSfake07\n")
	writeBundleFile(t, fake.Folder+"/settings.toml", "token = \"x\"\npassword=PROXYCONFfake14\n")
	writeBundleFile(t, fake.Folder+"/key.pem", "TLSKEYfake15\n")
	dest := core.WorkDir.Join("bundle.tar.gz").String()
	if err := SupportBundle(dest, false); err != nil {
		t.Fatalf("SupportBundle: %v", err)
	}
	members := logTestReadDump(t, dest)
	for _, want := range []string{
		"proxy/" + core.ComposeFilename, "proxy/logs/chemorc-proxy-1.log", "proxy/logs/chemorc-certbot-1.log",
		"dozzle/" + core.ComposeFilename, "dozzle/logs/chemorc-dozzle-1.log",
		fake.Folder + "/" + core.ComposeFilename, fake.Folder + "/settings.toml", fake.Folder + "/logs/chemorc-testcompanion-1.log",
	} {
		if _, ok := members[want]; !ok {
			t.Errorf("member %s missing; have %v", want, keysOfLogTestMap(members))
		}
	}
	if _, ok := members[fake.Folder+"/key.pem"]; ok {
		t.Error("a companion's key went into the bundle")
	}
	for name, content := range members {
		for _, secret := range bundleFakeSecrets {
			if strings.Contains(content, secret) {
				t.Errorf("secret %s reached bundle member %s", secret, name)
			}
		}
	}
}

// --with-pii adds the last SupportBundleELNLogTail lines of each of the
// ELN's own log files (secrets still redacted) and says so in README.txt;
// without it they stay out.
func TestSupportBundleWithPII(t *testing.T) {
	bundleFixture(t)
	var log strings.Builder
	for i := 1; i <= core.SupportBundleELNLogTail+10; i++ {
		log.WriteString(core.ToSprintf("line %d user alice@example.org\n", i))
	}
	log.WriteString("password=ELNLOGfake21\n")
	writeBundleFile(t, core.InstancesWord+"/main-1234/shared/log/production.log", log.String())

	dest := core.WorkDir.Join("plain.tar.gz").String()
	if err := SupportBundle(dest, false); err != nil {
		t.Fatal(err)
	}
	members := logTestReadDump(t, dest)
	if _, ok := members["instances/main/eln-logs/production.log"]; ok {
		t.Error("the ELN's log went into a bundle without --with-pii")
	}

	dest = core.WorkDir.Join("pii.tar.gz").String()
	if err := SupportBundle(dest, true); err != nil {
		t.Fatal(err)
	}
	members = logTestReadDump(t, dest)
	got := members["instances/main/eln-logs/production.log"]
	lines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
	if len(lines) != core.SupportBundleELNLogTail || !strings.HasPrefix(lines[0], "line 12 ") || !strings.Contains(got, "alice@example.org") {
		t.Errorf("%d lines, first %q", len(lines), lines[0])
	}
	if strings.Contains(got, "ELNLOGfake21") {
		t.Error("a secret in the ELN's log reached the bundle")
	}
	if !strings.Contains(members["README.txt"], "--with-pii") || !strings.Contains(members["README.txt"], "personal data") {
		t.Errorf("README.txt doesn't say it holds personal data:\n%s", members["README.txt"])
	}
}

// tailFile keeps the last lines, also across chunk boundaries, with or
// without a final newline, and a short file whole.
func TestTailFile(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		lines, keep int
		final       bool
	}{{3, 10, true}, {20000, 5000, true}, {20000, 5000, false}, {1, 1, false}} {
		var sb strings.Builder
		for i := 1; i <= tc.lines; i++ {
			sb.WriteString(core.ToSprintf("%d %s", i, strings.Repeat("x", 30)))
			if i < tc.lines || tc.final {
				sb.WriteString("\n")
			}
		}
		path := filepath.Join(dir, "f")
		if err := os.WriteFile(path, []byte(sb.String()), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := tailFile(path, tc.keep)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSuffix(string(got), "\n"), "\n")
		want := min(tc.lines, tc.keep)
		if len(lines) != want || !strings.HasPrefix(lines[0], core.ToSprintf("%d ", tc.lines-want+1)) || strings.HasSuffix(string(got), "\n") != tc.final {
			t.Errorf("%+v: %d lines, first %q", tc, len(lines), lines[0])
		}
	}
}
