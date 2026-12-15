package engine

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"net"
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/chigopher/pathlib"
	"github.com/rs/zerolog"
	"gopkg.in/yaml.v3"
)

func TestTextValidateCorpus(t *testing.T) {
	tests := []struct {
		input string
		valid bool
	}{
		{"validname", true},
		{"valid-name", true},
		{"valid_name", true},
		{"invalid name", false},
		{"invalid\tname", false},
		{"invalid\rname", false},
		{"invalid\nname", false},
		{"invalid'name", false},
		{"invalid\"name", false},
		{"invalid\\name", false},
		{"invalid$name", false},
		{"invalid`name", false},
		{"invalid;name", false},
		{"invalid&name", false},
		{"invalid|name", false},
		{"invalid<name", false},
		{"invalid>name", false},
		{"invalid(name", false},
		{"invalid)name", false},
		{"", false},
	}
	for _, tc := range tests {
		err := core.TextValidate(tc.input)
		if (err == nil) != tc.valid {
			t.Errorf("For input %q: expected valid=%t, got err=%v", tc.input, tc.valid, err)
		}
	}
}

func TestShellQuoteArg(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"simple", "'simple'"},
		{"has space", "'has space'"},
		{"semi;colon", "'semi;colon'"},
		{"o'brien", `'o'\''brien'`},
	}
	for _, c := range cases {
		if got := core.ShellQuoteArg(c.in); got != c.want {
			t.Errorf("ShellQuoteArg(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestCheckPortAvailable(t *testing.T) {
	if err := core.CheckPortAvailable(0); err == nil {
		t.Error("expected an error for port 0")
	}
	if err := core.CheckPortAvailable(65536); err == nil {
		t.Error("expected an error for a port above 65535")
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to bind a test listener: %v", err)
	}
	defer ln.Close()
	busyPort := ln.Addr().(*net.TCPAddr).Port
	if err := core.CheckPortAvailable(busyPort); err == nil {
		t.Errorf("expected CheckPortAvailable to report port %d as busy", busyPort)
	}

	// A genuinely free, unprivileged port must pass.
	ln2, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to find a free port: %v", err)
	}
	freePort := ln2.Addr().(*net.TCPAddr).Port
	ln2.Close()
	if err := core.CheckPortAvailable(freePort); err != nil {
		t.Errorf("expected port %d to be reported available, got: %v", freePort, err)
	}

	// A privileged port (<1024) this process can't bind gets a pass rather
	// than a misleading "already in use" - the real bind happens inside a
	// container, typically as root, not by this process. Skip if this test
	// happens to run with permission to bind low ports (e.g. as root).
	if err := core.CheckPortAvailable(1); err != nil {
		t.Errorf("expected a privileged port this process can't bind to be treated as \"can't verify, don't block\", got: %v", err)
	}
}

func TestRestoreDB_Golden(t *testing.T) {
	coretest.CoreTestFixture(t)
	origCallVirtualizerDir := core.CallVirtualizerDir
	origExecCommandDir := core.ExecCommandDir
	origZBoth := core.ZBoth

	defer func() {
		core.CallVirtualizerDir = origCallVirtualizerDir
		core.ExecCommandDir = origExecCommandDir
		core.ZBoth = origZBoth
	}()

	core.ZBoth = zerolog.New(os.Stderr).With().Timestamp().Logger()
	core.Conf.SetConfigFile(core.WorkDir.Join(core.DefaultConfigFilepath).String())

	instanceName := "goldinst"
	internalName := "goldinst-12345"
	core.Conf.Set(core.JoinKey(core.InstancesWord, instanceName, "name"), internalName)
	core.Conf.Set(core.JoinKey(core.InstancesWord, instanceName, "accessAddress"), "http://localhost:4000")
	core.Conf.Set(core.JoinKey(core.InstancesWord, instanceName, "image"), "eln:3.0.0")
	_ = core.WriteConfig(true)

	// Create backup yml
	instDir := core.WorkDir.Join(core.InstancesWord, internalName)
	_ = instDir.MkdirAll()
	_ = instDir.Join(core.ComposeFilename).WriteFile([]byte("services:\n  db:\n    image: postgres:15"))

	// Create valid gzip mock db file
	backupDir := core.WorkDir.Join(core.InstancesWord, internalName, core.InstanceBackupFolder)
	_ = backupDir.MkdirAll()
	dbBackupFile := backupDir.Join("backup.sql.gz")
	fDb, err := os.Create(dbBackupFile.String())
	if err != nil {
		t.Fatalf("failed to create mock db file: %v", err)
	}
	gw := gzip.NewWriter(fDb)
	_, _ = gw.Write([]byte(coretest.RestoreActiveTestDump))
	_ = gw.Close()
	_ = fDb.Close()

	var commandSequence []string
	core.CallVirtualizerDir = func(dir string, args []string) error {
		commandSequence = append(commandSequence, "compose: "+strings.Join(args, " "))
		return nil
	}

	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		cmdStr := name + " " + strings.Join(args, " ")
		commandSequence = append(commandSequence, "exec: "+cmdStr)
		switch {
		case strings.Contains(cmdStr, "pg_isready"):
			return []byte("accepting connections"), nil
		case strings.Contains(cmdStr, "ps --status running --services"):
			return []byte("db\neln\nworker\n"), nil
		case strings.Contains(cmdStr, "FROM pg_database"):
			return []byte("1\n"), nil
		}
		return []byte("success"), nil
	}

	// Run RestoreDB
	err = backup.RestoreDBFromFile(instanceName, core.WorkDir.Join(core.InstancesWord, core.GetInternalName(instanceName), core.InstanceBackupFolder, "backup.sql.gz").String())
	if err != nil {
		t.Fatalf("RestoreDB failed: %v", err)
	}

	// Expected golden command sequence
	expected := []string{
		"exec: docker compose ps --status running --services",
		"compose: compose stop --timeout 120 eln worker",
		"compose: compose up -d db",
		"exec: docker compose exec -T db pg_isready -U postgres",
		"exec: docker compose exec -T db psql -X -U postgres -d postgres -tA -c SELECT 1 FROM pg_database WHERE datname = 'chemotion'",
		"exec: docker compose exec -T db psql --version",
		"exec: docker compose exec -T db psql -X -q -U postgres -d chemotion -v ON_ERROR_STOP=1 -f -",
		"exec: docker compose run --rm --no-deps --cap-add DAC_OVERRIDE -T eln chemotion rdkit-rebuild",
		"compose: compose start eln worker",
		// the ELN that runs again is waited for while it starts
		"exec: docker ps -a --filter label=" + core.LabelProject + "=" + core.GetInternalName(instanceName) +
			" --format {{.Label \"" + core.LabelComposeService + "\"}}\t{{.State}}\t{{.Status}}",
	}

	if len(commandSequence) != len(expected) {
		t.Fatalf("Expected command sequence length %d, got %d. Sequence:\n%s", len(expected), len(commandSequence), strings.Join(commandSequence, "\n"))
	}

	for i := range expected {
		if commandSequence[i] != expected[i] {
			t.Errorf("At index %d:\nExpected: %q\nGot:      %q", i, expected[i], commandSequence[i])
		}
	}
}

func TestVerifyBackupFile(t *testing.T) {
	origBypass := backup.BypassBackupVerificationInTests
	backup.BypassBackupVerificationInTests = false
	defer func() {
		backup.BypassBackupVerificationInTests = origBypass
	}()

	tempDir := t.TempDir()
	tempPath := pathlib.NewPath(tempDir)

	// Test 1: Corrupted gzip (invalid header)
	corruptFile := tempPath.Join("corrupt.sql.gz")
	_ = corruptFile.WriteFile([]byte("this is not a gzip file"))
	err := backup.VerifyBackupFile(corruptFile.String())
	if err == nil {
		t.Errorf("Expected verification error for non-gzip file, got nil")
	}

	// Test 2: a complete dump (pg_dump's trailer, then a newer pg_dump's
	// \unrestrict line) passes; an empty dump and one cut off before the
	// trailer don't (a failed pg_dump piped into gzip leaves exactly those).
	writeGz := func(name, content string) string {
		p := tempPath.Join(name)
		f, _ := os.Create(p.String())
		gw := gzip.NewWriter(f)
		_, _ = gw.Write([]byte(content))
		_ = gw.Close()
		_ = f.Close()
		return p.String()
	}
	for name, content := range map[string]string{
		"empty.sql.gz":     "",
		"truncated.sql.gz": "--\n-- PostgreSQL database dump\n--\nCREATE TABLE a (id int);\nCOPY a (id) FROM stdin;\n1\n",
	} {
		if err := backup.VerifyBackupFile(writeGz(name, content)); err == nil {
			t.Errorf("VerifyBackupFile(%s) passed, want an error", name)
		}
	}
	validGzipSql := writeGz("valid.sql.gz", "--\n-- PostgreSQL database dump\n--\nSELECT 1;\n--\n-- "+core.PgDumpTrailer+"\n--\n\n\\unrestrict abc\n")
	err = backup.VerifyBackupFile(validGzipSql)
	if err != nil {
		t.Errorf("Expected no verification error for valid sql.gz, got: %v", err)
	}

	// Test 3: Valid tar.gz file
	validTarGz := tempPath.Join("valid.data.tar.gz")
	fTar, _ := os.Create(validTarGz.String())
	gwTar := gzip.NewWriter(fTar)
	tw := tar.NewWriter(gwTar)
	hdr := &tar.Header{
		Name: "test.txt",
		Mode: 0600,
		Size: int64(len("hello")),
	}
	_ = tw.WriteHeader(hdr)
	_, _ = tw.Write([]byte("hello"))
	_ = tw.Close()
	_ = gwTar.Close()
	_ = fTar.Close()
	err = backup.VerifyBackupFile(validTarGz.String())
	if err != nil {
		t.Errorf("Expected no verification error for valid data.tar.gz, got: %v", err)
	}

	// Test 4: Invalid tar structure (valid gzip, invalid tar)
	invalidTarGz := tempPath.Join("invalid.data.tar.gz")
	fInvalid, _ := os.Create(invalidTarGz.String())
	gwInvalid := gzip.NewWriter(fInvalid)
	_, _ = gwInvalid.Write([]byte("just plain text inside gzip"))
	_ = gwInvalid.Close()
	_ = fInvalid.Close()
	err = backup.VerifyBackupFile(invalidTarGz.String())
	if err == nil {
		t.Errorf("Expected verification error for invalid tar archive, got nil")
	}

	// Test 5: a well-formed tar with no entries at all
	emptyTarGz := tempPath.Join("empty.data.tar.gz")
	fEmpty, _ := os.Create(emptyTarGz.String())
	gwEmpty := gzip.NewWriter(fEmpty)
	_ = tar.NewWriter(gwEmpty).Close()
	_ = gwEmpty.Close()
	_ = fEmpty.Close()
	if err := backup.VerifyBackupFile(emptyTarGz.String()); err == nil {
		t.Errorf("Expected verification error for an archive with no entries, got nil")
	}
}

// TestEvaluateYamlExpression_TwoSpaceIndent locks in that YAML re-indent
// edits (EvaluateYamlExpression, used for config/compose rewrites) always
// emit 2-space indentation, explicitly pinned rather than left to
// yaml.v3's encoder default.
func TestEvaluateYamlExpression_TwoSpaceIndent(t *testing.T) {
	input := "top:\n  child:\n    grandchild: value\nlist:\n  - a\n  - b\n"

	out, err := core.EvaluateYamlExpression(input)
	if err != nil {
		t.Fatalf("EvaluateYamlExpression failed: %v", err)
	}

	for _, want := range []string{
		"top:\n",
		"  child:\n",
		"    grandchild: value\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected 2-space-indented line %q in output, got:\n%s", want, out)
		}
	}
	// A 4-space indent for the nested key would indicate the pin regressed.
	if strings.Contains(out, "    child:") {
		t.Errorf("output uses 4-space (or wider) indent instead of 2, got:\n%s", out)
	}
}

// TestWriteConfig_TwoSpaceIndent locks in that Conf.WriteConfig's output
// (chem_orc.yml) is re-indented to 2 spaces. Viper's own YAML codec calls
// yaml.Marshal directly with no indent option (its default is 4 spaces),
// so WriteConfig must normalize the file after Viper writes it.
func TestWriteConfig_TwoSpaceIndent(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.SetConfigFile(core.WorkDir.Join(core.DefaultConfigFilepath).String())
	core.Conf.Set(core.JoinKey(core.InstancesWord, "one", "name"), "one-b8e2e6fb")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "one", "port"), 4000)

	if err := core.WriteConfig(true); err != nil {
		t.Fatalf("WriteConfig failed: %v", err)
	}

	content, err := os.ReadFile(core.WorkDir.Join(core.DefaultConfigFilepath).String())
	if err != nil {
		t.Fatalf("failed to read written config: %v", err)
	}
	out := string(content)

	if !strings.Contains(out, "instances:\n  one:\n") {
		t.Errorf("expected 2-space-indented instances block, got:\n%s", out)
	}
	if strings.Contains(out, "    one:") || strings.Contains(out, "        name:") {
		t.Errorf("config file uses 4-space (or wider) indent instead of 2, got:\n%s", out)
	}
}

// TestWriteYamlNode_TwoSpaceIndent locks in that the AST-based compose writer
// (writeYamlNode, used by services.go for compose.orc.yml) emits
// 2-space indentation.
func TestWriteYamlNode_TwoSpaceIndent(t *testing.T) {
	tempDir := t.TempDir()
	filePath := pathlib.NewPath(tempDir).Join("out.yml").String()

	input := "services:\n  eln:\n    ports:\n      - \"4000:4000\"\n"
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(input), &doc); err != nil {
		t.Fatalf("failed to parse fixture YAML: %v", err)
	}

	if err := core.WriteYamlNode(filePath, &doc); err != nil {
		t.Fatalf("writeYamlNode failed: %v", err)
	}

	content, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("failed to read written file: %v", err)
	}
	out := string(content)

	if !strings.Contains(out, "  eln:\n") || !strings.Contains(out, "    ports:\n") {
		t.Errorf("expected 2-space-indented keys in written YAML, got:\n%s", out)
	}
	if strings.Contains(out, "    eln:") {
		t.Errorf("output uses 4-space (or wider) indent instead of 2, got:\n%s", out)
	}
}
