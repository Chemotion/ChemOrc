package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Chemotion/chemOrc/core"
)

// DefaultConfigsFS is initialized by the main package to serve the embedded
// payload (compose files and the like). It is nil until main.go's init()
// runs, which never happens under `go test` for this package (or cli/api)
// since main isn't a dependency of them — tests either tolerate the nil case
// directly or assign a fstest.MapFS of their own for the duration of the
// test.
var DefaultConfigsFS fs.FS

// ErrUnknownKind: no file of the ELN is called that.
var ErrUnknownKind = errors.New("unknown config kind")

// configFile is one file of the ELN's app folder that chemOrc edits. Name is
// its path in the app folder (and under PullinFolder), unless Path gives
// another one; Kind is set for the
// files edited key by key (structured), "" for a file chemOrc keeps without
// editing it that way; ColonKeys is true for files whose keys are Ruby symbols (":url:"), the
// default for a new key in an empty section. Live is true for a file the ELN
// reads each time it uses it, not only when it starts: a change of it goes
// into a running ELN at once.
type configFile struct {
	Name      string
	Path      string
	Kind      string
	ColonKeys bool
	Live      bool
}

// inApp is the file's path in the app folder.
func (f configFile) inApp() string {
	if f.Path != "" {
		return f.Path
	}
	return f.Name
}

// configFiles lists the files, in the order `config list` shows them.
// user_props.yml is left out: its `!ruby/regexp` values don't survive a YAML
// round trip.
var configFiles = []configFile{
	{Name: "config/spectra.yml", Kind: "spectra", ColonKeys: true},
	{Name: "config/datacollectors.yml", Kind: "datacollectors", ColonKeys: true},
	{Name: "config/structure_editors.yml", Kind: "structure_editors", ColonKeys: true},
	{Name: "config/editors.yml", Kind: "editors", ColonKeys: true},
	{Name: "config/ketcher_service.yml", Kind: "ketcher_service", ColonKeys: true},
	{Name: "config/indigo_service.yml", Kind: "indigo_service", ColonKeys: true},
	{Name: "config/sds_text_service.yml", Kind: "sds_text_service", ColonKeys: true},
	{Name: "config/inference.yml", Kind: "inference", ColonKeys: true},
	{Name: "config/scifinder_n.yml", Kind: "scifinder_n", ColonKeys: true},
	{Name: "config/radar.yml", Kind: "radar", ColonKeys: true},
	{Name: "config/storage.yml", Kind: "storage", ColonKeys: true},
	{Name: "config/shrine.yml", Kind: "shrine", ColonKeys: true},
	{Name: "config/profile_default.yml", Kind: "profile_default", ColonKeys: true},
	{Name: "config/ui_components.yml", Kind: "ui_components", ColonKeys: true},
	{Name: "config/database.yml", Kind: "database"},
	{Name: "config/converter.yml", Kind: "converter", ColonKeys: true},
	{Name: ".env", Kind: "env"},
	{Name: core.WelcomeMessageFile, Path: core.WelcomeMessagePath, Live: true},
}

// envFile is the instance's .env, which no service owns.
const envFile = ".env"

// ownerlessFiles are the editable files that no service owns.
var ownerlessFiles = []string{envFile, core.WelcomeMessageFile}

// ErrNotEditable is what the user-facing config commands answer for a file
// chemOrc keeps but does not offer for editing.
var ErrNotEditable = errors.New("not an editable config file")

// Editable says whether the file is offered for editing: the files of the
// optional services that have an ELN config file (core.ServiceElnLinks),
// .env and the welcome message. The other files stay in the table because chemOrc itself still
// handles them (a copy an instance has is kept mounted and rebuilt on an
// upgrade, backed up and taken over).
func (f configFile) Editable() bool {
	if slices.Contains(ownerlessFiles, f.Name) {
		return true
	}
	for _, l := range core.ServiceElnLinks {
		if l.File == f.Name {
			return true
		}
	}
	return false
}

// editableFiles are the editable files of the table, in ServiceElnLinks
// order, then those no service owns.
func editableFiles() []configFile {
	var out []configFile
	for _, name := range append(ServiceElnLinkFiles(), ownerlessFiles...) {
		if f, ok := fileByName(name); ok {
			out = append(out, f)
		}
	}
	return out
}

// ServiceElnLinkFiles lists the files of the services that have one, in
// core.ServiceElnLinks order.
func ServiceElnLinkFiles() []string {
	var files []string
	for _, l := range core.ServiceElnLinks {
		if l.File != "" {
			files = append(files, l.File)
		}
	}
	return files
}

// notEditable is ErrNotEditable for a name, with where to edit it instead.
func notEditable(name string) error {
	return fmt.Errorf("%w: %s can be edited with the dashboard's Workspace file explorer or `chemOrc system maintain files`, not with the config commands", ErrNotEditable, name)
}

// editableByName is the editable file called name; a file chemOrc keeps but
// doesn't offer gives ErrNotEditable, an unknown name its own error.
func editableByName(name string) (configFile, error) {
	f, ok := fileByName(name)
	if !ok {
		return configFile{}, fmt.Errorf("%w: %q is not a configuration file chemOrc offers for editing; use one of %s (the names `instance settings config list` shows)", ErrNotEditable, name, strings.Join(AllowedConfigNames(), ", "))
	}
	if !f.Editable() {
		return configFile{}, notEditable(name)
	}
	return f, nil
}

// editableByKind is editableByName for a structured kind.
func editableByKind(kind string) (configFile, error) {
	f, ok := fileByKind(kind)
	if !ok {
		return configFile{}, core.ToError("%w %q", ErrUnknownKind, kind)
	}
	if !f.Editable() {
		return configFile{}, notEditable(f.Name)
	}
	return f, nil
}

// CheckEditable is nil for a file the config commands edit.
func CheckEditable(filename string) error {
	_, err := editableByName(filename)
	return err
}

// envKind is the structured kind of .env, edited line by line, not as YAML.
const envKind = "env"

// AllowedConfigs maps every file chemOrc keeps (editable or not) to its path
// inside the instance folder (the pulled-in copy).
var AllowedConfigs = func() map[string]string {
	m := make(map[string]string, len(configFiles))
	for _, f := range configFiles {
		m[f.Name] = core.PullinFolder + "/" + f.inApp()
	}
	return m
}()

// ImageFileReader reads a file of the instance's eln image, by its path in
// the app folder (e.g. "config/spectra.yml"): found is false when the image
// has no such file. AppFileRestorer writes a file into the instance's app
// volume (the copy the ELN reads), or removes it when found is false. Both
// are set by package engine (they run Docker); tests stub them.
var (
	ImageFileReader func(givenName, name string) (content string, found bool, err error)
	AppFileRestorer func(givenName, name, content string, found bool) error
)

func readImageFile(givenName, name string) (string, bool, error) {
	if ImageFileReader == nil {
		return "", false, errors.New("reading the eln image's files is not available")
	}
	return ImageFileReader(givenName, name)
}

func fileByName(name string) (configFile, bool) {
	for _, f := range configFiles {
		if f.Name == name {
			return f, true
		}
	}
	return configFile{}, false
}

func fileByKind(kind string) (configFile, bool) {
	for _, f := range configFiles {
		if f.Kind != "" && f.Kind == kind {
			return f, true
		}
	}
	return configFile{}, false
}

// GetEmbeddedCompose retrieves the embedded compose.yml template content.
func GetEmbeddedCompose() (string, error) {
	if DefaultConfigsFS != nil {
		b, err := fs.ReadFile(DefaultConfigsFS, "payload/compose.yml")
		if err == nil {
			return string(b), nil
		}
		return "", err
	}
	return "", errors.New("embedded filesystem is not initialized")
}

// GetEmbeddedFile reads a file of the embedded payload, by its path in the
// repository (payload/...).
func GetEmbeddedFile(path string) ([]byte, error) {
	if DefaultConfigsFS == nil {
		return nil, errors.New("embedded filesystem is not initialized")
	}
	return fs.ReadFile(DefaultConfigsFS, path)
}

// ConfigFileInfo is one config file of an instance: Exists tells whether
// the instance has a pulled-in copy (which replaces the image's own file);
// Kind is the structured kind the file is edited by ("" for the welcome
// message, which is edited as a whole).
type ConfigFileInfo struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Exists bool   `json:"exists"`
	// Purpose describes a file no service owns; a service's file goes by
	// the service's purpose.
	Purpose string `json:"purpose,omitempty"`
	// Note is what to know before editing the file.
	Note string `json:"note,omitempty"`
}

// AllowedConfigNames lists the names of the editable config files, in
// `config list` order.
func AllowedConfigNames() []string {
	var names []string
	for _, f := range editableFiles() {
		names = append(names, f.Name)
	}
	return names
}

// GetConfigPath resolves the absolute path to a configuration file inside the instance.
func GetConfigPath(givenName string, filename string) (string, error) {
	relPath, allowed := AllowedConfigs[filename]
	if !allowed {
		return "", core.ToError("%q is not a configuration file chemOrc manages; use one of %s (the names `instance settings config list` shows)", filename, strings.Join(AllowedConfigNames(), ", "))
	}
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return "", errors.New("invalid instance name")
	}
	return core.JoinPath(core.WorkPath(core.InstancesWord, name), relPath), nil
}

// ListInstanceConfigs returns every editable config file with whether the
// instance has a pulled-in copy.
func ListInstanceConfigs(givenName string) ([]ConfigFileInfo, error) {
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return nil, errors.New("invalid instance name")
	}
	configs := make([]ConfigFileInfo, 0, len(configFiles))
	for _, f := range editableFiles() {
		p, err := GetConfigPath(givenName, f.Name)
		if err != nil {
			continue
		}
		info := ConfigFileInfo{Name: f.Name, Kind: f.Kind, Exists: hasPulledIn(givenName, p)}
		switch f.Name {
		case envFile:
			info.Purpose = core.EnvFilePurpose
		case core.WelcomeMessageFile:
			info.Purpose, info.Note = core.WelcomeMessagePurpose, core.WelcomeMessageNote
		}
		configs = append(configs, info)
	}
	return configs, nil
}

// GetInstanceConfig reads the pulled-in copy of a config file ("" when there
// is none).
func GetInstanceConfig(givenName string, filename string) (string, error) {
	if err := CheckEditable(filename); err != nil {
		return "", err
	}
	path, err := GetConfigPath(givenName, filename)
	if err != nil {
		return "", err
	}
	content, err := readPulledIn(givenName, path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	return string(content), nil
}

// Where the file an edit starts from came from.
const (
	SourcePulledIn = "pulled-in copy"
	SourceImage    = "image's file"
	SourceNone     = "none (neither has it)"
)

// GetConfigBase is the file an edit starts from: the instance's pulled-in
// copy, else the eln image's own file; source says which ("" content and
// SourceNone when neither has it).
func GetConfigBase(givenName, filename string) (content, source string, err error) {
	if err := CheckEditable(filename); err != nil {
		return "", "", err
	}
	p, err := GetConfigPath(givenName, filename)
	if err != nil {
		return "", "", err
	}
	if b, errRead := readPulledIn(givenName, p); errRead == nil {
		return string(b), SourcePulledIn, nil
	} else if !os.IsNotExist(errRead) {
		return "", "", errRead
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would read %s from the eln image of %s", filename, givenName)
		return "", SourceNone, nil
	}
	content, found, err := readImageFile(givenName, filename)
	if err != nil {
		return "", "", core.ToError("could not read the eln image's own %s, which an edit starts from: %w", filename, err)
	}
	if !found {
		return "", SourceNone, nil
	}
	return content, SourceImage, nil
}

// ErrBadWelcomeMessage is what a text that can't be the welcome message gives.
var ErrBadWelcomeMessage = errors.New("not usable as the welcome message")

// CheckWelcomeMessage is nil for a text the ELN can show.
func CheckWelcomeMessage(content string) error {
	switch {
	case strings.TrimSpace(content) == "":
		return fmt.Errorf("%w: the text is empty (to have no message, remove it)", ErrBadWelcomeMessage)
	case len(content) > core.WelcomeMessageMaxBytes:
		return fmt.Errorf("%w: it is larger than %d KiB", ErrBadWelcomeMessage, core.WelcomeMessageMaxBytes>>10)
	case !utf8.ValidString(content) || strings.ContainsRune(content, 0):
		return fmt.Errorf("%w: it is not plain text in UTF-8", ErrBadWelcomeMessage)
	}
	return nil
}

// IsLive says whether the ELN reads the file each time it uses it: a change
// needs no restart.
func IsLive(filename string) bool {
	f, ok := fileByName(filename)
	return ok && f.Live
}

// WriteInstanceConfig writes the content of an allowed configuration file. A
// live file goes into the app volume of a running instance too; a stopped one
// gets it from the pulled-in copy when it starts.
func WriteInstanceConfig(givenName string, filename string, content string) (err error) {
	if err := CheckEditable(filename); err != nil {
		return err
	}
	if filename == core.WelcomeMessageFile {
		if err := CheckWelcomeMessage(content); err != nil {
			return err
		}
	}
	done := core.ActionStart("config write", givenName)
	defer func() { done(err, recover()) }()
	if err := writePulledIn(givenName, filename, content); err != nil || core.DryRun() || !IsLive(filename) {
		return err
	}
	running := core.InstanceStatus(givenName) == core.StatusUp
	core.LogDecision(givenName, "live file").Str("file", filename).Int("bytes", len(content)).Bool("into_running_eln", running).
		Msg("Saved a file the ELN reads each time it uses it")
	if !running {
		return nil
	}
	if AppFileRestorer == nil {
		return errors.New("writing the app volume's files is not available")
	}
	if err := AppFileRestorer(givenName, filename, content, true); err != nil {
		return core.ToError("%s is saved, but could not be put into the running ELN, which has it after its next restart: %w", filename, err)
	}
	return nil
}

func writePulledIn(givenName, filename, content string) error {
	path, err := GetConfigPath(givenName, filename)
	if err != nil {
		return err
	}
	if len(content) > core.GivenFileMaxBytes {
		return core.ToError("%s would be larger than %d KiB, more than %s reads", filename, core.GivenFileMaxBytes>>10, core.NameCLI)
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would write %s for instance %s (%d bytes)", filename, givenName, len(content))
		return nil
	}
	return putPulledIn(givenName, path, []byte(content))
}

// refuseLinksTo is an error when path, or a folder on its way in the
// instance's folder, is a link.
func refuseLinksTo(givenName, path string) error {
	root := core.WorkPath(core.InstancesWord, core.InternalNameOrEmpty(givenName))
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return err
	}
	return core.RefuseLinks(root, rel)
}

// hasPulledIn: there is something at path, the place of a pulled-in file. A
// link there, or on the way, counts and is not followed: reading it says why
// it can't be used.
func hasPulledIn(givenName, path string) bool {
	if refuseLinksTo(givenName, path) != nil {
		return true
	}
	_, err := os.Lstat(path)
	return err == nil
}

// readPulledIn reads the pulled-in file at path. The ELN's container may have
// put anything there: a link could show a file of this user, a pipe would
// never end, a huge file would fill the memory. A missing file gives an error
// for os.IsNotExist.
func readPulledIn(givenName, path string) ([]byte, error) {
	if err := refuseLinksTo(givenName, path); err != nil {
		return nil, err
	}
	return core.ReadGivenFile(path)
}

// removePulledIn removes the pulled-in file at path, or a link in its place,
// but follows no link to its folder. A missing file is no error.
func removePulledIn(givenName, path string) error {
	if err := refuseLinksTo(givenName, filepath.Dir(path)); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// putPulledIn writes the pulled-in file at path. The folder is the ELN
// container's too, so a link in it is refused rather than followed.
func putPulledIn(givenName, path string, content []byte) error {
	if err := refuseLinksTo(givenName, path); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	if err := os.WriteFile(path, content, core.PulledInFileMode); err != nil {
		return err
	}
	return os.Chmod(path, core.PulledInFileMode) // an existing file keeps its mode on write
}

// DeleteInstanceConfig gives the instance the image's own file back: it
// writes the image's file over the copy in the app volume (or removes that
// copy when the image has no such file), then removes the pulled-in copy and
// the keys chem_orc.yml records for the file. The ELN reads the file at its
// next start.
func DeleteInstanceConfig(givenName string, filename string) (err error) {
	if err := CheckEditable(filename); err != nil {
		return err
	}
	done := core.ActionStart("config delete", givenName)
	defer func() { done(err, recover()) }()
	path, err := GetConfigPath(givenName, filename)
	if err != nil {
		return err
	}
	if err := refuseLinksTo(givenName, filepath.Dir(path)); err != nil {
		return err // before the ELN's copy is changed
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would restore the eln image's own %s for instance %s and delete its pulled-in copy", filename, givenName)
		return nil
	}
	content, found, err := readImageFile(givenName, filename)
	if err != nil {
		return core.ToError("could not read the eln image's own %s; nothing was changed: %w", filename, err)
	}
	if AppFileRestorer == nil {
		return errors.New("restoring the app volume's files is not available")
	}
	if err := AppFileRestorer(givenName, filename, content, found); err != nil {
		return core.ToError("could not restore the eln image's own %s in the app volume; the pulled-in copy was left in place: %w", filename, err)
	}
	hadCopy := hasPulledIn(givenName, path)
	if err := removePulledIn(givenName, path); err != nil {
		return err
	}
	appCopy := "restored from the image"
	if !found {
		appCopy = "removed (the image has no such file)"
	}
	core.LogDecision(givenName, "config restored").Str("file", filename).
		Bool("pulled_in_removed", hadCopy).Str("app_copy", appCopy).
		Msg("Gave the instance the eln image's own config file back")
	if f, ok := fileByName(filename); ok && f.Kind != "" {
		key := recordKey(givenName, f.Kind)
		if core.Conf.IsSet(key) {
			return core.ReplaceAndWrite(key, []string{})
		}
	}
	return nil
}

// ConfigKindForFilename reverse-looks-up a config file name (e.g.
// "config/spectra.yml") to its structured kind (e.g. "spectra"). ok is false
// for unknown names and files chemOrc doesn't offer for editing.
func ConfigKindForFilename(filename string) (kind string, ok bool) {
	f, found := fileByName(filename)
	if !found || f.Kind == "" || !f.Editable() {
		return "", false
	}
	return f.Kind, true
}

// recordKey is where chem_orc.yml records the keys set through chemOrc for
// one file: instances.<name>.config.<kind>, a list of "key=value" (the key
// dotted as `config set` takes it, the value as given). A key set in a chosen
// section is recorded as "shared:key=value" or "production:key=value".
func recordKey(givenName, kind string) string {
	return core.JoinKey(core.InstancesWord, givenName, "config", kind)
}

// splitRecord splits "key=value" at the first "=" the key doesn't escape.
func splitRecord(rec string) (key, value string) {
	for i := 0; i < len(rec); i++ {
		switch rec[i] {
		case '\\':
			i++
		case '=':
			return rec[:i], rec[i+1:]
		}
	}
	return rec, ""
}

// recordedSections are the words a record's key may start with, before a ":".
var recordedSections = []string{sectionShared, sectionProduction}

// formatRecord writes a record. Without a section the key stands as it is,
// except that a key whose own text starts with "shared:" or "production:"
// has that colon escaped, so it isn't read as a section.
func formatRecord(section, key, value string) string {
	if section != "" {
		return section + ":" + key + "=" + value
	}
	for _, w := range recordedSections {
		if strings.HasPrefix(key, w+":") {
			key = w + `\:` + key[len(w)+1:]
		}
	}
	return key + "=" + value
}

// parseRecord is formatRecord's inverse: the section ("" when the record has
// none), the key as joinKeySegments writes it, and the value.
func parseRecord(rec string) (section, key, value string) {
	key, value = splitRecord(rec)
	for _, w := range recordedSections {
		if strings.HasPrefix(key, w+":") {
			return w, key[len(w)+1:], value
		}
		if strings.HasPrefix(key, w+`\:`) {
			key = w + ":" + key[len(w)+2:]
			break
		}
	}
	return "", key, value
}

// SnapshotEdit notes what an edit of a pulled-in file is about to change (the
// file and the records of its kind in memory) and returns the function that
// puts it all back, for when the edit can't be recorded.
func SnapshotEdit(givenName, kind, filename string) (undo func()) {
	records := slices.Clone(core.Conf.GetStringSlice(recordKey(givenName, kind)))
	path, errPath := GetConfigPath(givenName, filename)
	var content []byte
	var errRead error
	if errPath == nil {
		content, errRead = readPulledIn(givenName, path)
	}
	return func() {
		if len(records) > 0 {
			core.Conf.Set(recordKey(givenName, kind), records)
		} else if err := core.Conf.Replace(recordKey(givenName, kind), nil); err != nil {
			core.LogDebugErr(err, "Could not take the record of %s back", kind)
		}
		if errPath != nil || core.DryRun() {
			return
		}
		var err error
		if errRead == nil {
			err = putPulledIn(givenName, path, content)
		} else if os.IsNotExist(errRead) {
			err = removePulledIn(givenName, path)
		}
		if err != nil {
			core.LogWarn(err, "Could not put %s back after the change could not be recorded", filename)
		}
	}
}

// PulledInValues are values of a YAML file as the ELN reads them, "" for a key
// without one, when the instance has its own copy of the file (own); without
// one the image's file holds, which is not looked at. It reads only.
func PulledInValues(givenName, kind string, dottedKeys ...string) (values []string, own bool, err error) {
	f, err := editableByKind(kind)
	if err != nil {
		return nil, false, err
	}
	path, err := GetConfigPath(givenName, f.Name)
	if err != nil {
		return nil, false, err
	}
	raw, err := readPulledIn(givenName, path)
	if os.IsNotExist(err) {
		return make([]string, len(dottedKeys)), false, nil
	}
	if err != nil {
		return nil, false, err
	}
	values, err = valuesOf(f.Name, string(raw), dottedKeys)
	return values, true, err
}

// valuesOf are the values of a YAML file's text as the ELN reads them, "" for
// a key without one.
func valuesOf(name, raw string, dottedKeys []string) (values []string, err error) {
	doc, err := parseYAMLDocument(raw)
	if err != nil {
		return nil, parseError(name, SourcePulledIn, err)
	}
	settings, err := effectiveYAML(doc)
	if err != nil {
		return nil, err
	}
	for _, key := range dottedKeys {
		segs, err := keySegments(key)
		if err != nil {
			return nil, err
		}
		var at any = settings
		for _, seg := range segs {
			m, _ := at.(map[string]any)
			at = m[seg]
		}
		text, err := valueText(at)
		if err != nil {
			return nil, err
		}
		values = append(values, text)
	}
	return values, nil
}

// ReplacedValue is the text of a YAML file of the ELN with another value for a
// key that has one: change gets the value as the ELN reads it and returns the
// new one. replaced is false, and the text the same, without a value or with
// one that stays. Nothing is written or recorded.
func ReplacedValue(name, raw, dottedKey string, change func(value string) (string, error)) (content string, replaced bool, err error) {
	f, err := editableByName(name)
	if err != nil {
		return raw, false, err
	}
	values, err := valuesOf(name, raw, []string{dottedKey})
	if err != nil || values[0] == "" {
		return raw, false, err
	}
	value, err := change(values[0])
	if err != nil || value == values[0] {
		return raw, false, err
	}
	segs, err := keySegments(dottedKey)
	if err != nil {
		return raw, false, err
	}
	doc, err := parseYAMLDocument(raw)
	if err != nil {
		return raw, false, err
	}
	if _, err = setYAMLKey(doc, segs, value, f.ColonKeys, ""); err != nil {
		return raw, false, err
	}
	if content, err = renderYAMLDocument(doc); err != nil {
		return raw, false, err
	}
	return content, true, nil
}

// recordSet records a set: it replaces what was recorded for the key, for
// keys under it and for keys it is under, in the section given (every form of
// the key when the section is automatic).
func recordSet(givenName, kind, key, value, section string) {
	recs := recordsWithout(givenName, kind, key, true, func(s string) bool { return section == "" || s == section })
	core.Conf.Set(recordKey(givenName, kind), append(recs, formatRecord(section, key, value)))
}

// recordDelete forgets the key and the keys under it: in every form when the
// section is automatic; otherwise the records of that section, and the
// automatic ones too when dropAutomatic says they landed in it.
func recordDelete(givenName, kind, key, section string, dropAutomatic bool) {
	drop := func(s string) bool { return section == "" || s == section || (s == "" && dropAutomatic) }
	left := recordsWithout(givenName, kind, key, false, drop)
	if len(left) > 0 {
		core.Conf.Set(recordKey(givenName, kind), left)
		return
	}
	// the last record: the keys it leaves empty go with it (not the instance)
	if err := core.Conf.Replace(recordKey(givenName, kind), nil); err != nil {
		core.LogDebugErr(err, "Could not remove the empty record of %s", kind)
		return
	}
	parent := core.JoinKey(core.InstancesWord, givenName, "config")
	if len(core.Conf.GetStringMap(parent)) == 0 {
		if err := core.Conf.Replace(parent, nil); err != nil {
			core.LogDebugErr(err, "Could not remove the empty %s", parent)
		}
	}
}

// recordsWithout is the records left once those of the key (and the keys under
// it; with alsoParents the keys it is under) are dropped, as far as drop says
// yes to a record's section.
func recordsWithout(givenName, kind, key string, alsoParents bool, drop func(section string) bool) []string {
	var out []string
	for _, rec := range core.Conf.GetStringSlice(recordKey(givenName, kind)) {
		sec, k, _ := parseRecord(rec)
		related := k == key || strings.HasPrefix(k, key+".") || (alsoParents && strings.HasPrefix(key, k+"."))
		if related && drop(sec) {
			continue
		}
		out = append(out, rec)
	}
	if out == nil {
		out = []string{}
	}
	return out
}

// GetStructuredConfig is what the ELN reads from a structured file: for a
// YAML file shared: with production: laid over it (keys without the leading
// ":"), for .env its variables. It reads the pulled-in copy, else the
// image's own file. A file that doesn't parse is an error.
func GetStructuredConfig(givenName, kind string) (map[string]any, error) {
	f, err := editableByKind(kind)
	if err != nil {
		return nil, err
	}
	raw, source, err := GetConfigBase(givenName, f.Name)
	if err != nil {
		return nil, err
	}
	if kind == envKind {
		return envValues(raw), nil
	}
	doc, err := parseYAMLDocument(raw)
	if err != nil {
		return nil, parseError(f.Name, source, err)
	}
	return effectiveYAML(doc)
}

// GetConfigSections is a YAML file's shared: and production: sections side by
// side (keys without the leading ":"), read from the pulled-in copy, else the
// image's own file. .env has no sections.
func GetConfigSections(givenName, kind string) (ConfigSections, error) {
	f, err := editableByKind(kind)
	if err != nil {
		return ConfigSections{}, err
	}
	if kind == envKind {
		return ConfigSections{}, fmt.Errorf("%w: %s has no sections", ErrBadSection, f.Name)
	}
	raw, source, err := GetConfigBase(givenName, f.Name)
	if err != nil {
		return ConfigSections{}, err
	}
	doc, err := parseYAMLDocument(raw)
	if err != nil {
		return ConfigSections{}, parseError(f.Name, source, err)
	}
	return sectionsOf(doc)
}

func parseError(name, source string, err error) error {
	return core.ToError("the %s of %s doesn't read as YAML, so chemOrc can't edit it key by key (fix or delete the file): %w", source, name, err)
}

// SetStructuredConfigValue sets one key of a structured file. The edit
// starts from the pulled-in copy, else the image's own file, and changes
// only that key: other sections, comments and value types stay. In a YAML
// file the key goes where the ELN reads it (see chooseSection): on 4.x
// spectra.yml's chemspectra.url is under shared:. A dot inside a key part is
// written `\.`; a number addresses a list entry; a value starting with [ or
// { is YAML (a list or a mapping). section is "" for the automatic choice, or
// "shared" or "production" to set the key there (not for .env). changed tells
// whether the file changed, so callers can offer a restart.
func SetStructuredConfigValue(givenName, kind, dottedKey string, value any, section string) (changed bool, err error) {
	done := core.ActionStart("config set", givenName)
	defer func() { done(err, recover()) }()
	f, err := editableByKind(kind)
	if err != nil {
		return false, err
	}
	if err := checkSectionFor(kind, section); err != nil {
		return false, err
	}
	text, err := valueText(value)
	if err != nil {
		return false, err
	}
	raw, source, err := GetConfigBase(givenName, f.Name)
	if err != nil {
		return false, err
	}

	var newContent, reason, key string
	landed := section
	if kind == envKind {
		key = dottedKey
		if newContent, err = setEnvValue(raw, dottedKey, text); err != nil {
			return false, err
		}
		changed = newContent != raw
	} else {
		segs, err := keySegments(dottedKey)
		if err != nil {
			return false, err
		}
		key = joinKeySegments(segs)
		doc, err := parseYAMLDocument(raw)
		if err != nil {
			return false, parseError(f.Name, source, err)
		}
		edit, err := setYAMLKey(doc, segs, text, f.ColonKeys, section)
		if err != nil {
			return false, core.ToError("could not set %s in %s: %w", key, f.Name, err)
		}
		if newContent, err = renderYAMLDocument(doc); err != nil {
			return false, err
		}
		changed, reason, landed = edit.Changed, edit.Reason, edit.Section
	}

	// The file first, the record after it: a failure to write the record
	// puts the file and the record in memory back.
	undo := SnapshotEdit(givenName, kind, f.Name)
	if changed || source != SourcePulledIn {
		if err := writePulledIn(givenName, f.Name, newContent); err != nil {
			undo() // it may be half written
			return false, err
		}
	}
	recordSet(givenName, kind, key, text, section)
	if err := core.WriteConfig(false); err != nil {
		undo()
		return false, err
	}
	if core.DryRun() {
		undo() // nothing was written: nothing stays recorded
	}
	// never the value: these files hold passwords and keys
	core.LogDecision(givenName, "config set").Str("file", f.Name).Str("base", source).
		Str("section", landed).Str("key", key).Str("reason", reason).Bool("changed", changed).
		Msg("Set a key in the pulled-in config file")
	return changed, nil
}

// DeleteStructuredConfigKey gives one key of a structured file back the
// value the image's own file has (in every section), or removes it when the
// image's file doesn't have it; the rest of the file stays. Nothing to do
// without a pulled-in copy: the instance already reads the image's file.
// With a section ("shared" or "production"), only that section's value is
// given back (the key goes from it when the image's section doesn't have it).
// changed has SetStructuredConfigValue's meaning.
func DeleteStructuredConfigKey(givenName, kind, dottedKey, section string) (changed bool, err error) {
	done := core.ActionStart("config delete key", givenName)
	defer func() { done(err, recover()) }()
	f, err := editableByKind(kind)
	if err != nil {
		return false, err
	}
	if err := checkSectionFor(kind, section); err != nil {
		return false, err
	}
	raw, err := GetInstanceConfig(givenName, f.Name)
	if err != nil {
		return false, err
	}
	key := dottedKey
	var segs []string
	if kind != envKind {
		if segs, err = keySegments(dottedKey); err != nil {
			return false, err
		}
		key = joinKeySegments(segs)
	}
	p, err := GetConfigPath(givenName, f.Name)
	if err != nil {
		return false, err
	}
	if !hasPulledIn(givenName, p) {
		undo := SnapshotEdit(givenName, kind, f.Name)
		recordDelete(givenName, kind, key, section, false)
		core.LogDecision(givenName, "config delete key").Str("file", f.Name).Str("key", key).
			Str("choice", "nothing to do").Str("reason", "no pulled-in copy; the instance reads the image's file").Msg("Left the config file alone")
		errWrite := core.WriteConfig(false)
		if errWrite != nil || core.DryRun() {
			undo() // not written: nothing stays recorded
		}
		return false, errWrite
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would give %s in %s of instance %s the image's value back", key, f.Name, givenName)
		return false, nil
	}
	imageRaw, _, err := readImageFile(givenName, f.Name)
	if err != nil {
		return false, core.ToError("could not read the eln image's own %s; nothing was changed: %w", f.Name, err)
	}

	var newContent, sections string
	dropAutomatic := false
	if kind == envKind {
		newContent = revertEnvValue(raw, imageRaw, dottedKey)
		changed = newContent != raw
	} else {
		doc, err := parseYAMLDocument(raw)
		if err != nil {
			return false, parseError(f.Name, SourcePulledIn, err)
		}
		image, err := parseYAMLDocument(imageRaw)
		if err != nil {
			return false, parseError(f.Name, SourceImage, err)
		}
		// an automatic record sits where the ELN reads the key now
		auto, _ := chooseSection(doc, segs)
		dropAutomatic = section != "" && auto == section
		edit, err := revertYAMLKey(doc, image, segs, section)
		if err != nil {
			return false, core.ToError("could not give %s in %s the image's value back: %w", key, f.Name, err)
		}
		if newContent, err = renderYAMLDocument(doc); err != nil {
			return false, err
		}
		sections, changed = edit.Section, edit.Changed
	}
	undo := SnapshotEdit(givenName, kind, f.Name)
	if changed {
		if err := writePulledIn(givenName, f.Name, newContent); err != nil {
			undo() // it may be half written
			return false, err
		}
	}
	recordDelete(givenName, kind, key, section, dropAutomatic)
	if err := core.WriteConfig(false); err != nil {
		undo()
		return false, err
	}
	if core.DryRun() {
		undo() // nothing was written: nothing stays recorded
	}
	core.LogDecision(givenName, "config delete key").Str("file", f.Name).Str("key", key).
		Str("section", sections).Str("choice", "the image's value").Bool("changed", changed).
		Msg("Gave a key of the pulled-in config file the image's value back")
	return changed, nil
}

// checkSectionFor is checkSection plus: a file with no sections (.env) takes
// none.
func checkSectionFor(kind, section string) error {
	if err := checkSection(section); err != nil {
		return err
	}
	if kind == envKind && section != "" {
		return fmt.Errorf("%w: .env has no sections", ErrBadSection)
	}
	return nil
}

// AppPath is where a config file lives in the eln container.
func AppPath(name string) string {
	if f, ok := fileByName(name); ok {
		name = f.inApp()
	}
	return path.Join(core.ElnAppDir, name)
}

// ParseImageFileOutput reads the output of the container that printed a
// file of the eln image: a ConfigImageMarker line saying "found" or
// "missing", then the file. Docker's own lines (a pull) come before it.
func ParseImageFileOutput(out string) (content string, found bool, err error) {
	marker := core.ConfigImageMarker
	_, after, ok := strings.Cut(out, marker)
	if !ok {
		return "", false, fmt.Errorf("the container printed no %q line", marker)
	}
	rest := after
	line, body, _ := strings.Cut(rest, "\n")
	switch strings.TrimSpace(line) {
	case "found":
		return body, true, nil
	case "missing":
		return "", false, nil
	}
	return "", false, fmt.Errorf("unexpected %q line: %q", marker, line)
}

// ImageFileScript is the shell script (argument: the file's path) that
// prints a file of the eln image after a ConfigImageMarker line.
func ImageFileScript() string {
	m := core.ConfigImageMarker
	return `if [ -f "$1" ]; then echo "` + m + `found"; cat "$1"; else echo "` + m + `missing"; fi`
}
