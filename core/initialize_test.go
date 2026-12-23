package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLowercaseKeys(t *testing.T) {
	input := map[string]any{
		"Version": "1.0",
		"CLI_State": map[string]any{
			"SelectedInstance": "one",
			"DEBUG":            true,
		},
		"Instances": []any{
			map[any]any{
				"Name": "one-123",
				"Port": 4000,
			},
		},
	}

	normalized, ok := LowercaseKeys(input).(map[string]any)
	if !ok {
		t.Fatalf("expected map[string]any, got %T", normalized)
	}

	if normalized["version"] != "1.0" {
		t.Errorf("expected version: '1.0', got %v", normalized["version"])
	}

	cliState, ok := normalized["cli_state"].(map[string]any)
	if !ok {
		t.Fatalf("expected cli_state to be map[string]any, got %T", normalized["cli_state"])
	}
	if cliState["debug"] != true {
		t.Errorf("expected debug: true, got %v", cliState["debug"])
	}

	instances, ok := normalized["instances"].([]any)
	if !ok {
		t.Fatalf("expected instances to be []any, got %T", normalized["instances"])
	}
	inst, ok := instances[0].(map[string]any)
	if !ok {
		t.Fatalf("expected instances[0] to be map[string]any, got %T", instances[0])
	}
	if inst["name"] != "one-123" || inst["port"] != 4000 {
		t.Errorf("expected instance name 'one-123' and port 4000, got %v", inst)
	}
}

func TestValidateConfig(t *testing.T) {
	tempDir := t.TempDir()

	tests := []struct {
		name    string
		yaml    string
		wantErr bool
	}{
		{
			name: "Valid simple config",
			yaml: `
version: "2.3"
cli_state:
  debug: false
  quiet: true
  selected: old
  version: 3.0.0
`,
			wantErr: false,
		},
		{
			name: "Valid complex config with instances",
			yaml: `
version: "3.0"
cli_state:
  debug: true
  quiet: false
  selected: old-inst
  version: 3.0.0
instances:
  old-inst:
    accessaddress: http://localhost:4000
    image: ptrxyz/chemotion:eln-3.1.2
    name: old-95488ef8
    port: 4000
    resticpassword: "password"
    services:
      eln:
        enabled: true
      spectra:
        enabled: false
        image: complat/chemotion:spectra-4.0.1
        previous_image: complat/chemotion:spectra-4.0.0
    networks: per-link
`,
			wantErr: false,
		},
		{
			name: "Invalid - unknown networks",
			yaml: `
version: "2.3"
cli_state:
  debug: false
instances:
  inst:
    name: inst-123
    networks: private
`,
			wantErr: true,
		},
		{
			name: "Invalid - missing version",
			yaml: `
cli_state:
  debug: false
  quiet: true
`,
			wantErr: true,
		},
		{
			name: "Invalid - missing cli_state",
			yaml: `
version: "2.3"
`,
			wantErr: true,
		},
		{
			name: "Invalid - wrong type for port",
			yaml: `
version: "2.3"
cli_state:
  debug: false
instances:
  inst:
    accessaddress: http://localhost:4000
    image: ptrxyz/chemotion:eln-3.1.2
    name: inst-123
    port: "4000"
`,
			wantErr: true,
		},
		{
			name: "Invalid - unrecognized instance field",
			yaml: `
version: "2.3"
cli_state:
  debug: false
instances:
  inst:
    accessaddress: http://localhost:4000
    name: inst-123
    port: 4000
    unrecognized_field: "hello"
`,
			wantErr: true,
		},
		{
			name: "Invalid - unrecognized cli_state field",
			yaml: `
version: "2.3"
cli_state:
  debug: false
  unknown_field: true
`,
			wantErr: true,
		},
		{
			name: "Invalid YAML format",
			yaml: `
version: "2.3
cli_state: {
`,
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			filePath := filepath.Join(tempDir, tc.name+".yml")
			if err := os.WriteFile(filePath, []byte(tc.yaml), 0644); err != nil {
				t.Fatalf("failed to write test file: %v", err)
			}

			err := ValidateConfig(filePath)
			if (err != nil) != tc.wantErr {
				t.Errorf("ValidateConfig() error = %v, wantErr = %v", err, tc.wantErr)
			}
		})
	}
}

func TestInitConf_UpgradeTrigger(t *testing.T) {
	origWorkDir := WorkDir
	origConf := Conf

	defer func() {
		WorkDir = origWorkDir
		Conf = origConf
	}()

	tempDir := t.TempDir()
	WorkDir = tempDir
	Conf = NewSafeViper()

	// Switch working directory to tempDir so DefaultConfigFilepath ("chem_orc.yml") is read from here
	t.Chdir(tempDir)

	// Write a config file with version "2.2" which would fail version 3.0 schema validation due to missing required cli_state
	invalidV2Config := `
version: "2.2"
instances:
  testinst:
    name: "test-instance"
`
	if err := os.WriteFile(DefaultConfigFilepath, []byte(invalidV2Config), 0644); err != nil {
		t.Fatalf("failed to write config: %v", err)
	}

	defer func() {
		r := recover()
		if r != nil && FatalToError(r) == nil {
			panic(r)
		}
		if r == nil {
			t.Errorf("expected logFatal to be called when incompatible version 2.2 is found in %s", DefaultConfigFilepath)
		}
	}()

	InitConf()
}

func TestInitConf_Version3SchemaValidation(t *testing.T) {
	origWorkDir := WorkDir
	origConf := Conf

	defer func() {
		WorkDir = origWorkDir
		Conf = origConf
	}()

	tempDir := t.TempDir()
	WorkDir = tempDir
	Conf = NewSafeViper()

	// Switch working directory to tempDir
	t.Chdir(tempDir)

	// Write an invalid version 3.0 config file (missing required cli_state)
	invalidV3Config := `
version: "3.0"
instances:
  testinst:
    name: "test-instance"
`
	if err := os.WriteFile(DefaultConfigFilepath, []byte(invalidV3Config), 0644); err != nil {
		t.Fatalf("failed to write config: %v", err)
	}

	defer func() {
		r := recover()
		if r != nil && FatalToError(r) == nil {
			panic(r)
		}
		if r == nil {
			t.Errorf("expected logFatal to be called due to schema validation failure")
		}
	}()

	InitConf()
}

// `chemOrc --airgap ...` on a new machine writes a chem_orc.yml with no
// instances and `selected: ""`; the next command (e.g. parcel import) must
// load it instead of failing on the empty selection.
func TestInitConf_EmptySelectionWithoutInstancesLoads(t *testing.T) {
	coreTestFixture(t)
	tempDir := WorkDir
	t.Chdir(tempDir)

	cfg := `cli_state:
  airgap: true
  debug: false
  dry-run: false
  first_port: 4000
  quiet: false
  selected: ""
  version: 3.0.0
version: "3.0"
`
	if err := os.WriteFile(DefaultConfigFilepath, []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("InitConf failed on an empty selection: %v", FatalToError(r))
		}
	}()
	InitConf()
	if CurrentInstance != "" {
		t.Errorf("CurrentInstance = %q, want empty", CurrentInstance)
	}
}

// An error raised while the configuration loads (before the flags are bound)
// must not reach the terminal in a `-q` run: QuietRun honours -q from the
// command line on its own.
func TestQuietRunHonoursCommandLineBeforeFlagsAreBound(t *testing.T) {
	coreTestFixture(t)
	orig := quietArgs
	t.Cleanup(func() { quietArgs = orig })

	quietArgs = false
	if QuietRun() {
		t.Fatal("QuietRun true with neither -q nor cli_state.quiet")
	}
	quietArgs = true
	if !QuietRun() {
		t.Error("QuietRun false although -q was on the command line")
	}
	quietArgs = false
	Conf.Set(JoinKey(StateWord, "quiet"), true)
	if !QuietRun() {
		t.Error("QuietRun false although cli_state.quiet is set")
	}
}

// initConfIn runs InitConf in a fresh work folder holding files and returns
// the folder, the error InitConf ended the command with (nil when it
// returned normally) and the names the folder holds afterwards.
func initConfIn(t *testing.T, files map[string]string) (dir string, after []string, fatal error) {
	t.Helper()
	origWorkDir, origConf, origPending := WorkDir, Conf, PendingMigration
	t.Cleanup(func() { WorkDir, Conf, PendingMigration = origWorkDir, origConf, origPending })
	dir = t.TempDir()
	WorkDir = dir
	Conf = NewSafeViper()
	t.Chdir(dir)
	for name, content := range files {
		if err := os.WriteFile(name, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	func() {
		defer func() {
			if r := recover(); r != nil {
				if fatal = FatalToError(r); fatal == nil {
					panic(r)
				}
			}
		}()
		InitConf()
	}()
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		after = append(after, e.Name())
	}
	return
}

// A folder with chemCLI 0.1's chemotion-cli.yml is refused, not treated as a
// fresh install, and left as it was.
func TestInitConfRefusesChemCLI01Folder(t *testing.T) {
	_, after, fatal := initConfIn(t, map[string]string{ChemCLI01ConfigFilename: "version: \"1.0\"\nselected: x\n"})
	if fatal == nil {
		t.Fatal("a chemCLI 0.1 folder was accepted")
	}
	if !strings.Contains(fatal.Error(), "belongs to chemCLI 0.1") || !strings.Contains(fatal.Error(), "0.2.33") {
		t.Errorf("the refusal does not say what to do: %v", fatal)
	}
	if len(after) != 1 || after[0] != ChemCLI01ConfigFilename {
		t.Errorf("the folder changed: %v", after)
	}
	if PendingMigration != "" {
		t.Errorf("PendingMigration = %q", PendingMigration)
	}
}

// A chem_orc.yml of version "1.0" is a chemCLI 0.1 config too.
func TestInitConfRefusesVersion1Config(t *testing.T) {
	_, after, fatal := initConfIn(t, map[string]string{DefaultConfigFilepath: "version: \"1.0\"\nselected: x\n"})
	if fatal == nil || !strings.Contains(fatal.Error(), "belongs to chemCLI 0.1") {
		t.Fatalf("a version 1.0 config was not refused: %v", fatal)
	}
	if len(after) != 1 || after[0] != DefaultConfigFilepath {
		t.Errorf("the folder changed: %v", after)
	}
	if PendingMigration != "" {
		t.Errorf("PendingMigration = %q", PendingMigration)
	}
}

// An empty folder is still a fresh install.
func TestInitConfEmptyFolderStaysFresh(t *testing.T) {
	_, _, fatal := initConfIn(t, nil)
	if fatal != nil {
		t.Errorf("an empty folder was refused: %v", fatal)
	}
}

// chemCLI 0.2's procedure copies chemotion-cli.yml to chem_cli.yml and leaves
// the old file until the user removes it: a converted folder with the
// leftover is not refused — it goes on to the 0.2 → 3.0 migration, or loads.
func TestInitConfIgnoresChemCLI01Leftover(t *testing.T) {
	_, _, fatal := initConfIn(t, map[string]string{
		ChemCLI01ConfigFilename: "version: \"1.0\"\n",
		ChemCLI02ConfigFilename: "version: \"2.2\"\n",
	})
	if fatal != nil {
		t.Fatalf("a converted chemCLI 0.2 folder with the 0.1 leftover was refused: %v", fatal)
	}
	if PendingMigration != "0.2_to_3.0" {
		t.Errorf("PendingMigration = %q; want 0.2_to_3.0", PendingMigration)
	}
	_, _, fatal = initConfIn(t, map[string]string{
		ChemCLI01ConfigFilename: "version: \"1.0\"\n",
		DefaultConfigFilepath:   "version: \"3.0\"\n",
	})
	if fatal != nil && strings.Contains(fatal.Error(), "chemCLI 0.1") {
		t.Fatalf("a chemOrc folder with the 0.1 leftover was refused as 0.1: %v", fatal)
	}
}

// A stored selection that names no instance (one removed by hand, or saved
// by an older build from a mistyped -i) no longer stops every command: the
// configuration loads with nothing selected, and a warning says so.
func TestInitConf_UnknownSelectionLoadsWithNothingSelected(t *testing.T) {
	origCurrent := CurrentInstance
	t.Cleanup(func() { CurrentInstance = origCurrent })
	CurrentInstance = ""
	cfg := "cli_state:\n  debug: false\n  dry-run: false\n  first_port: 4000\n  quiet: false\n  selected: nosuch\n  version: 3.0.0\nversion: \"3.0\"\n"
	_, _, fatal := initConfIn(t, map[string]string{DefaultConfigFilepath: cfg})
	if fatal != nil {
		t.Fatalf("an unknown stored selection stopped the run: %v", fatal)
	}
	if CurrentInstance != "" {
		t.Errorf("CurrentInstance = %q, want nothing selected", CurrentInstance)
	}
}

// A first run is the creation of the first instance, which is still marked as
// being created when the configuration is written: it is stored as selected.
func TestFirstRunStoresTheInstanceBeingCreated(t *testing.T) {
	coreTestFixture(t)
	origCurrent := CurrentInstance
	t.Cleanup(func() { CurrentInstance = origCurrent })
	Conf.SetConfigFile(WorkPath(DefaultConfigFilepath))
	Conf.Set(JoinKey(InstancesWord, "first", "name"), "first-1")
	t.Cleanup(MarkInstanceCreating("first"))
	CurrentInstance = "first"
	if err := WriteConfig(true); err != nil {
		t.Fatal(err)
	}
	disk, err := ReadYAML(Conf.ConfigFileUsed())
	if err != nil {
		t.Fatal(err)
	}
	if got := disk.GetString(JoinKey(StateWord, SelectorWord)); got != "first" {
		t.Errorf("the first run stored the selection %q, want first", got)
	}
}

// A first run never stores, as the selected instance, a name -i gave that
// is no instance: the next run would otherwise find it and stop.
func TestFirstRunDoesNotStoreAnUnknownSelection(t *testing.T) {
	coreTestFixture(t)
	origCurrent := CurrentInstance
	t.Cleanup(func() { CurrentInstance = origCurrent })
	Conf.SetConfigFile(WorkPath(DefaultConfigFilepath))
	CurrentInstance = "nosuch"
	if err := WriteConfig(true); err != nil {
		t.Fatal(err)
	}
	disk, err := ReadYAML(Conf.ConfigFileUsed())
	if err != nil {
		t.Fatal(err)
	}
	if got := disk.GetString(JoinKey(StateWord, SelectorWord)); got != "" {
		t.Errorf("the first run stored the selection %q, which is no instance", got)
	}
}
