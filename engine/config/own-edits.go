package config

import (
	"os"
	"reflect"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"go.yaml.in/yaml/v3"
)

// OwnEdits are, by file name, the changes made to the pulled-in copies of an
// instance's config files that no recorded key tells of: by hand, in the
// Workspace, or before chemOrc took the instance over. ReadOwnEdits finds
// them, RebuildPulledInConfigs carries them over.
type OwnEdits map[string]ownEdit

// ownEdit is what differs in one copy from the image's file with the recorded
// keys set.
type ownEdit struct {
	lines   []envLine // of .env: the lines that set another value, or a new variable
	removed []string  // of .env: the variables the copy doesn't set any more
	keep    string    // why the copy can only be kept as a whole, "" if it can be made again
}

func (e ownEdit) none() bool { return len(e.lines) == 0 && len(e.removed) == 0 && e.keep == "" }

// ReadOwnEdits compares the pulled-in copies that have recorded keys with the
// files of the instance's eln image: call it while compose.yml still names
// the image the copies were made from. It changes nothing; a copy that can't
// be compared is one to keep.
func ReadOwnEdits(givenName string) OwnEdits {
	edits := OwnEdits{}
	for _, f := range configFiles {
		if f.Kind == "" {
			continue
		}
		recs := core.Conf.GetStringSlice(recordKey(givenName, f.Kind))
		if len(recs) == 0 {
			continue // kept as a whole
		}
		path, err := GetConfigPath(givenName, f.Name)
		if err != nil {
			continue // RebuildPulledInConfigs says so
		}
		content, err := readPulledIn(givenName, path)
		if os.IsNotExist(err) {
			continue
		}
		var edit ownEdit
		if err == nil {
			var made string
			if made, err = renderFromImage(givenName, f, recs); err == nil {
				edit = ownEditOf(f, made, string(content))
			}
		}
		if err != nil {
			core.LogDebugErr(err, "Could not compare %s of %s with the eln image's file", f.Name, givenName)
			edit.keep = "it could not be compared with the old image's file"
		}
		if edit.none() {
			continue
		}
		edits[f.Name] = edit
		core.LogDecision(givenName, "config edits").Str("file", f.Name).Int("changed", len(edit.lines)).Int("removed", len(edit.removed)).Str("keep", edit.keep).
			Msg("Found changes in a config file that no recorded key tells of")
	}
	return edits
}

// ownEditOf is what content, the copy of f, has other than made.
func ownEditOf(f configFile, made, content string) (edit ownEdit) {
	if f.Kind != envKind {
		var a, b any
		if yaml.Unmarshal([]byte(made), &a) != nil || yaml.Unmarshal([]byte(content), &b) != nil || !reflect.DeepEqual(a, b) {
			edit.keep = "it was changed by hand too"
		}
		return edit
	}
	before, now := envValues(made), envValues(content)
	last := map[string]envLine{}
	var names []string
	for _, l := range parseEnvLines(content) {
		if text := strings.TrimSpace(l.Raw); l.Name == "" && text != "" && !strings.HasPrefix(text, "#") && !strings.Contains(made, l.Raw) {
			return ownEdit{keep: "it has lines that set no variable"} // e.g. a value over several lines
		}
		if l.Name == "" {
			continue
		}
		if _, seen := last[l.Name]; !seen {
			names = append(names, l.Name)
		}
		last[l.Name] = l
	}
	for _, name := range names {
		if value, ok := before[name]; !ok || value != now[name] {
			edit.lines = append(edit.lines, last[name])
		}
	}
	for _, l := range parseEnvLines(made) {
		if _, ok := now[l.Name]; l.Name != "" && !ok {
			edit.removed = append(edit.removed, l.Name)
		}
	}
	return edit
}

// carryInto puts the changes into raw, the file f made again. Only .env has
// any: a YAML file with changes is kept.
func (e ownEdit) carryInto(f configFile, raw string) string {
	if f.Kind != envKind || e.none() {
		return raw
	}
	for _, name := range e.removed {
		raw = revertEnvValue(raw, "", name)
	}
	lines := parseEnvLines(raw)
next:
	for _, own := range e.lines {
		for i := len(lines) - 1; i >= 0; i-- {
			if lines[i].Name == own.Name {
				lines[i] = own
				continue next
			}
		}
		lines = append(lines, own)
	}
	return renderEnvLines(lines)
}
