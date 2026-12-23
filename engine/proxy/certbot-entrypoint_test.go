package proxy

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// The certbot sidecar's entrypoint is a shell loop written into the proxy's
// compose file. A syntax error there makes the container restart forever
// and no certificate is ever requested or renewed, so the script must parse.
func TestCertbotEntrypointIsValidShell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX sh")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh on PATH")
	}
	withOneProxiedInstance(t)
	for name, compose := range map[string]string{
		"nginx":  generateNginxCompose(80, 443, "letsencrypt", "admin@example.org"),
		"apache": GenerateApacheCompose(80, 443, "letsencrypt", "admin@example.org", false, ""),
	} {
		var doc struct {
			Services map[string]struct {
				Entrypoint string `yaml:"entrypoint"`
			} `yaml:"services"`
		}
		if err := yaml.Unmarshal([]byte(compose), &doc); err != nil {
			t.Fatalf("%s: the compose file does not parse: %v", name, err)
		}
		entry := doc.Services["certbot"].Entrypoint
		const prefix = "/bin/sh -c '"
		if !strings.HasPrefix(entry, prefix) || !strings.HasSuffix(entry, "'") {
			t.Fatalf("%s: unexpected certbot entrypoint %q", name, entry)
		}
		// Compose turns $$ into $ before the shell sees it.
		script := strings.ReplaceAll(strings.TrimSuffix(strings.TrimPrefix(entry, prefix), "'"), "$$", "$")
		if out, err := exec.Command(sh, "-n", "-c", script).CombinedOutput(); err != nil {
			t.Errorf("%s: the certbot entrypoint is not valid shell: %v\n%s\nscript: %s", name, err, out, script)
		}
	}
}

// certbotRun runs the certbot entrypoint's script once for hosts, as the
// container does but for its paths and waits: certbot's folder is dir/conf,
// the web server's dir/served, and certbot and curl are stand-ins. fail
// names the hosts Let's Encrypt refuses. It returns the output, what the
// script would have waited before the next round, and how often the web
// server was told to reload.
func certbotRun(t *testing.T, dir string, hosts []string, fail string, reloadFails bool) (out, pause string, reloads int) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX sh")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh on PATH")
	}
	var doc struct {
		Entrypoint string `yaml:"entrypoint"`
	}
	line := certbotEntrypoint("admin@example.org", hosts, "proxy", "HUP")
	if err := yaml.Unmarshal([]byte(line), &doc); err != nil {
		t.Fatalf("the entrypoint line does not parse: %v\n%s", err, line)
	}
	script := strings.TrimSuffix(strings.TrimPrefix(doc.Entrypoint, "/bin/sh -c '"), "'")
	if strings.Contains(script, "'") {
		t.Fatalf("a single quote ends the script early: %s", script)
	}
	script = strings.ReplaceAll(script, "$$", "$")
	for old, repl := range map[string]string{
		"sleep 30 & wait $!; ":     "",
		"while :; do ":             "for _ in 1; do ",
		"sleep $pause & wait $!; ": `echo "pause=$pause"; `,
		"/etc/letsencrypt":         filepath.Join(dir, "conf"),
		"/served/":                 filepath.Join(dir, "served") + "/",
	} {
		if !strings.Contains(script, old) {
			t.Fatalf("the script no longer contains %q: %s", old, script)
		}
		script = strings.ReplaceAll(script, old, repl)
	}
	// as certbot does: one lineage per --cert-name, refused when its live
	// folder exists without a renewal configuration; a run that finds a
	// certificate keeps it unless CB_RENEW is set
	fakeCertbot := `#!/bin/sh
while [ $# -gt 0 ]; do case "$1" in --cert-name) name=$2;; -d) host=$2;; esac; shift; done
[ "$name" = "$host" ] || { echo "wrong names: $name $host"; exit 2; }
case " $CB_FAIL " in *" $host "*) echo "challenge failed for $host"; exit 1;; esac
L="$CB_DIR/conf/live/$name"; R="$CB_DIR/conf/renewal/$name.conf"
if [ -f "$R" ]; then [ -z "$CB_RENEW" ] || echo "renewed $name" > "$L/fullchain.pem"; exit 0; fi
[ -e "$L" ] && { echo "live directory exists for $name"; exit 1; }
mkdir -p "$L" "$CB_DIR/conf/renewal" && echo "real $name" > "$L/fullchain.pem" && echo "key $name" > "$L/privkey.pem" && echo conf > "$R"
`
	fakeCurl := "#!/bin/sh\necho \"$@\" >> \"$CB_DIR/reloads\"\n[ -z \"$CB_RELOAD_FAILS\" ]\n"
	bin := t.TempDir()
	for name, body := range map[string]string{"certbot": fakeCertbot, "curl": fakeCurl} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.Remove(filepath.Join(dir, "reloads"))
	cmd := exec.Command(sh, "-c", script)
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "CB_DIR="+dir, "CB_FAIL="+fail)
	if reloadFails {
		cmd.Env = append(cmd.Env, "CB_RELOAD_FAILS=1")
	}
	if _, err := os.Stat(filepath.Join(dir, "renew")); err == nil {
		cmd.Env = append(cmd.Env, "CB_RENEW=1")
	}
	b, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("the script failed: %v\n%s", err, b)
	}
	_, pause, _ = strings.Cut(string(b), "pause=")
	sent, _ := os.ReadFile(filepath.Join(dir, "reloads"))
	return string(b), strings.TrimSpace(pause), strings.Count(string(sent), "kill?signal=HUP")
}

// Each host has its own certificate: one Let's Encrypt refuses keeps its
// placeholder and is tried again sooner, the others get theirs.
func TestCertbotEntrypointServesEachHostOnItsOwn(t *testing.T) {
	hosts := []string{"a.example.org", "b.example.org"}
	setup := func(t *testing.T) string {
		dir := t.TempDir()
		for _, h := range hosts {
			served := filepath.Join(dir, "served", h)
			if err := os.MkdirAll(served, 0o755); err != nil {
				t.Fatal(err)
			}
			for _, f := range []string{"fullchain.pem", "privkey.pem"} {
				if err := os.WriteFile(filepath.Join(served, f), []byte("placeholder"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
		}
		return dir
	}
	served := func(dir, host, file string) string {
		b, _ := os.ReadFile(filepath.Join(dir, "served", host, file))
		return strings.TrimSpace(string(b))
	}

	t.Run("first certificates", func(t *testing.T) {
		dir := setup(t)
		out, pause, reloads := certbotRun(t, dir, hosts, "", false)
		for _, h := range hosts {
			if got := served(dir, h, "fullchain.pem"); got != "real "+h {
				t.Errorf("%s serves %q; output: %s", h, got, out)
			}
			if got := served(dir, h, "privkey.pem"); got != "key "+h {
				t.Errorf("%s has the key %q", h, got)
			}
			if fi, err := os.Stat(filepath.Join(dir, "served", h, "privkey.pem")); err != nil || fi.Mode().Perm() != 0o600 {
				t.Errorf("%s: key file %v, %v; want mode 600", h, fi, err)
			}
			if !strings.Contains(out, "chemOrc: "+h+": the certificate is up to date") {
				t.Errorf("no line of its own for %s in: %s", h, out)
			}
		}
		if reloads != 1 || pause != "12h" {
			t.Errorf("reloads %d, next round in %q; want 1 and 12h", reloads, pause)
		}
	})
	t.Run("one host fails", func(t *testing.T) {
		dir := setup(t)
		out, pause, reloads := certbotRun(t, dir, hosts, "a.example.org", false)
		if got := served(dir, "a.example.org", "fullchain.pem"); got != "placeholder" {
			t.Errorf("the refused host serves %q, want its placeholder", got)
		}
		if got := served(dir, "b.example.org", "fullchain.pem"); got != "real b.example.org" {
			t.Errorf("the other host serves %q; output: %s", got, out)
		}
		if !strings.Contains(out, "chemOrc: a.example.org: no certificate") {
			t.Errorf("the failure is not logged: %s", out)
		}
		if reloads != 1 || pause != "1h" {
			t.Errorf("reloads %d, next round in %q; want 1 and 1h", reloads, pause)
		}
		// its DNS entry is there now
		if _, _, reloads = certbotRun(t, dir, hosts, "", false); reloads != 1 || served(dir, "a.example.org", "fullchain.pem") != "real a.example.org" {
			t.Errorf("the next round did not bring the missing certificate")
		}
	})
	t.Run("nothing due, then a renewal", func(t *testing.T) {
		dir := setup(t)
		certbotRun(t, dir, hosts, "", false)
		if out, pause, reloads := certbotRun(t, dir, hosts, "", false); reloads != 0 || pause != "12h" {
			t.Errorf("nothing due: reloads %d, next round in %q; output: %s", reloads, pause, out)
		}
		if err := os.WriteFile(filepath.Join(dir, "renew"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, _, reloads := certbotRun(t, dir, hosts, "", false); reloads != 1 || served(dir, "a.example.org", "fullchain.pem") != "renewed a.example.org" {
			t.Errorf("the renewed certificate is not served (reloads %d)", reloads)
		}
	})
	t.Run("failed reload is tried again", func(t *testing.T) {
		out, pause, _ := certbotRun(t, setup(t), hosts, "", true)
		if pause != "1h" || !strings.Contains(out, "could not be told to reload") {
			t.Errorf("next round in %q; output: %s", pause, out)
		}
	})
}

// Without a host name there is nothing to request, so no certbot runs.
func TestNoCertbotWithoutHosts(t *testing.T) {
	emptyProxyConf(t)
	if compose := generateNginxCompose(80, 443, "letsencrypt", ""); strings.Contains(compose, "\n  certbot:") {
		t.Errorf("certbot without a host name:\n%s", compose)
	}
}
