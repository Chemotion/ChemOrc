package core

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/chigopher/pathlib"
)

// EnsureComposeLayout makes the files COMPOSE_FILE names: .env with the
// list and the admin's file, the latter once. A second run changes nothing; the admin's file and the other
// lines of .env are never rewritten.
func TestEnsureComposeLayout(t *testing.T) {
	dir := t.TempDir()
	created, envChanged, err := EnsureComposeLayout(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(created) != 1 || !envChanged {
		t.Errorf("created %v, .env changed %v", created, envChanged)
	}
	env, _ := os.ReadFile(filepath.Join(dir, InstanceEnvFilename))
	if want := "COMPOSE_FILE=compose.yml:compose.orc.yml:compose.override.yml\nCOMPOSE_PATH_SEPARATOR=:\n"; string(env) != want {
		t.Errorf(".env = %q; want %q", env, want)
	}
	for file, mode := range map[string]os.FileMode{InstanceEnvFilename: 0o600, AdminComposeFilename: 0o600} {
		if info, err := os.Stat(filepath.Join(dir, file)); err != nil || info.Mode().Perm() != mode {
			t.Errorf("%s: %v, %v; want mode %v", file, info.Mode().Perm(), err, mode)
		}
	}
	admin := filepath.Join(dir, AdminComposeFilename)
	if content, _ := os.ReadFile(admin); string(content) != AdminComposeContent || !strings.HasSuffix(string(content), "services: {}\n") {
		t.Errorf("the admin's file is %q", content)
	}

	// The admin edits their file and adds a variable to .env.
	mine := "services:\n  eln:\n    labels:\n      - traefik.enable=true\n"
	if err := os.WriteFile(admin, []byte(mine), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, InstanceEnvFilename), []byte("TZ=Europe/Berlin\nCOMPOSE_FILE=compose.yml\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, InstanceEnvFilename), 0o640); err != nil {
		t.Fatal(err)
	}
	created, envChanged, err = EnsureComposeLayout(dir)
	if err != nil || len(created) != 0 || !envChanged {
		t.Errorf("second run: created %v, .env changed %v, err %v", created, envChanged, err)
	}
	if content, _ := os.ReadFile(admin); string(content) != mine {
		t.Errorf("the admin's file was rewritten: %q", content)
	}
	env, _ = os.ReadFile(filepath.Join(dir, InstanceEnvFilename))
	if want := "TZ=Europe/Berlin\nCOMPOSE_FILE=" + ComposeFileList() + "\nCOMPOSE_PATH_SEPARATOR=:\n"; string(env) != want {
		t.Errorf(".env = %q; want %q", env, want)
	}
	if info, _ := os.Stat(filepath.Join(dir, InstanceEnvFilename)); info.Mode().Perm() != 0o640 {
		t.Errorf("the mode of .env changed to %v", info.Mode().Perm())
	}
	if _, envChanged, _ = EnsureComposeLayout(dir); envChanged {
		t.Error("a third run changed .env")
	}
}

// A COMPOSE_FILE in chemOrc's own environment never reaches Docker: the
// instance folder's .env decides.
func TestComposeEnvDropsComposeFile(t *testing.T) {
	t.Setenv(ComposeFileEnv, "elsewhere.yml")
	t.Setenv(ComposePathSeparatorEnv, ";")
	t.Setenv("KEEP_ME", "1")
	env := strings.Join(ComposeEnv(), "\n")
	if strings.Contains(env, ComposeFileEnv+"=") || strings.Contains(env, ComposePathSeparatorEnv+"=") || !strings.Contains(env, "KEEP_ME=1") {
		t.Errorf("environment:\n%s", env)
	}
}

// The compose lines of .env are read as Compose reads them (export, spaces
// around =, quotes, a comment after an unquoted value) and left once, as
// chemOrc writes them; a COMPOSE_FILE that named other files is set back
// with one warning. Other lines stay.
func TestEnsureComposeEnvSetsItsLinesBack(t *testing.T) {
	buf, _ := captureLog(t)
	dir := t.TempDir()
	path := filepath.Join(dir, InstanceEnvFilename)
	if err := os.WriteFile(path, []byte("TZ=Europe/Berlin\nexport COMPOSE_FILE = 'compose.yml:compose.orc.yml:extra.yml'\nCOMPOSE_FILE=compose.yml # old\n  COMPOSE_PATH_SEPARATOR=\":\"\nexport HTTP_PROXY=\"x\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if changed, err := ensureComposeEnv(path); err != nil || !changed {
		t.Fatalf("changed %v, err %v", changed, err)
	}
	env, _ := os.ReadFile(path)
	if want := "TZ=Europe/Berlin\nexport HTTP_PROXY=\"x\"\nCOMPOSE_FILE=" + ComposeFileList() + "\nCOMPOSE_PATH_SEPARATOR=:\n"; string(env) != want {
		t.Errorf(".env = %q; want %q", env, want)
	}
	if n := strings.Count(buf.String(), "set it back to"); n != 1 || !strings.Contains(buf.String(), "compose.yml") {
		t.Errorf("warnings: %d\n%s", n, buf.String())
	}
	// chemOrc's own lines, also quoted, change nothing and warn not
	buf.Reset()
	if err := os.WriteFile(path, []byte("COMPOSE_FILE=\""+ComposeFileList()+"\"\nCOMPOSE_PATH_SEPARATOR=:\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ensureComposeEnv(path); err != nil || strings.Contains(buf.String(), "set it back") {
		t.Errorf("err %v, log %s", err, buf.String())
	}
	for line, want := range map[string][3]string{
		"export A = 'x y'":  {"A", "x y", "true"},
		"B=\"q # r\" # c":   {"B", "q # r", "true"},
		"C=plain # comment": {"C", "plain", "true"},
		"# D=commented":     {"", "", "false"},
		"E":                 {"", "", "false"},
		"\texport\tF=1":     {"F", "1", "true"},
	} {
		key, value, ok := EnvLine(line)
		if key != want[0] || value != want[1] || strconv.FormatBool(ok) != want[2] {
			t.Errorf("EnvLine(%q) = %q, %q, %v", line, key, value, ok)
		}
	}
}

// Every compose command chemOrc runs in an instance folder names the
// instance's files: compose.yml, compose.orc.yml and, if it exists,
// compose.override.yml, in that order; COMPOSE_FILE in .env never counts.
// Without compose.yml no command runs; without compose.orc.yml neither, and
// the refusal says how to write it again. Other folders, other commands and
// a command that names its files stay as they are.
func TestInstanceComposeArgs(t *testing.T) {
	origWorkDir, origConf := WorkDir, Conf
	t.Cleanup(func() { WorkDir, Conf = origWorkDir, origConf })
	WorkDir = *pathlib.NewPath(t.TempDir())
	Conf = NewSafeViper()
	Conf.Set(JoinKey(InstancesWord, "web", "name"), "web-123")
	dir := WorkDir.Join(InstancesWord, "web-123").String()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(file string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte("services: {}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	up := []string{"compose", "up", "-d"}

	if _, err := InstanceComposeArgs(dir, up); err == nil || !strings.Contains(err.Error(), ComposeFilename+" of web is missing") {
		t.Errorf("without compose.yml: %v", err)
	}
	write(ComposeFilename)
	if _, err := InstanceComposeArgs(dir, up); err == nil || err.Error() != OrcComposeFilename+" is missing; run `"+CommandForCLI+" on -i web`" {
		t.Errorf("without compose.orc.yml: %v", err)
	}
	write(OrcComposeFilename)
	got, err := InstanceComposeArgs(dir, up)
	if want := []string{"compose", "-f", ComposeFilename, "-f", OrcComposeFilename, "up", "-d"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("without the admin's file: %q, %v; want %q", got, err, want)
	}
	write(AdminComposeFilename)
	got, err = InstanceComposeArgs(dir, up)
	if want := []string{"compose", "-f", ComposeFilename, "-f", OrcComposeFilename, "-f", AdminComposeFilename, "up", "-d"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("with the admin's file: %q, %v; want %q", got, err, want)
	}

	for name, tc := range map[string]struct {
		dir  string
		args []string
	}{
		"not compose":   {dir, []string{"volume", "rm", "x"}},
		"names a file":  {dir, []string{"compose", "-f", "docker-compose.yml", "stop"}},
		"names a file2": {dir, []string{"compose", "--file", "docker-compose.yml", "stop"}},
		"proxy folder":  {WorkDir.Join("proxy").String(), up},
		"no folder":     {"", []string{"compose", "version", "--short"}},
	} {
		if got, err := InstanceComposeArgs(tc.dir, tc.args); err != nil || !reflect.DeepEqual(got, tc.args) {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}

// The subcommand's own -f (`rm -s -f`: force) is no file of compose: the
// instance's compose files are still named.
func TestInstanceComposeArgsLooksOnlyBeforeTheSubcommand(t *testing.T) {
	coreTestFixture(t)
	dir := WorkDir.Join(InstancesWord, "alpha-a1b2c3").String()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range InstanceComposeFiles {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("services: {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := InstanceComposeArgs(dir, []string{"compose", "rm", "-s", "-f", "spectra"})
	if err != nil || !slices.Contains(got, ComposeFilename) || got[len(got)-1] != "spectra" {
		t.Errorf("rm -s -f: %v %v", got, err)
	}
	given := []string{"compose", "-p", "x", "-f", "other.yml", "up"}
	if got, _ := InstanceComposeArgs(dir, given); !slices.Equal(got, given) {
		t.Errorf("compose's own -f was replaced: %v", got)
	}
}
