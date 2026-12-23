package patchfeed

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// Index is the feed's index file: one entry per patch, its latest
// version. chemOrc downloads only this file to learn what exists.
type Index struct {
	Schema    int       `yaml:"schema"`
	Generated time.Time `yaml:"generated"`
	Patches   []Entry   `yaml:"patches"`
}

// Entry is the latest version of one patch. PatchSchema is the trailer
// schema of that version: chemOrc skips an entry whose schema it does not
// know. OlderVersions lets it recognise an instance that has an older
// version applied.
type Entry struct {
	ID              string        `yaml:"id" json:"id"`
	Version         int           `yaml:"version" json:"version"`
	PatchSchema     int           `yaml:"patch_schema" json:"patchSchema"`
	Subject         string        `yaml:"subject" json:"subject"`
	File            string        `yaml:"file" json:"file"`
	SHA256          string        `yaml:"sha256" json:"sha256"`
	AppliesTo       string        `yaml:"applies_to" json:"appliesTo"`
	FixedIn         string        `yaml:"fixed_in,omitempty" json:"fixedIn,omitempty"`
	Severity        string        `yaml:"severity" json:"severity"`
	Scope           string        `yaml:"scope" json:"scope"`
	Advisory        string        `yaml:"advisory,omitempty" json:"advisory,omitempty"`
	Upstream        string        `yaml:"upstream,omitempty" json:"upstream,omitempty"`
	Requires        []Requirement `yaml:"requires,flow" json:"requires"`
	Supersedes      []string      `yaml:"supersedes,flow" json:"supersedes"`
	Migrations      bool          `yaml:"migrations" json:"migrations"`
	RequiresRestart bool          `yaml:"requires_restart" json:"requiresRestart"`
	OlderVersions   []int         `yaml:"older_versions,flow" json:"olderVersions"`
}

var (
	filePattern   = regexp.MustCompile(`^(CP-\d{4}-\d{4})/v([1-9][0-9]*)\.patch$`)
	sha256Pattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// FileName is the path of version v of patch id below the feed's folder.
func FileName(id string, v int) string { return fmt.Sprintf("%s/v%d.patch", id, v) }

// Withdrawn reports whether the latest version withdraws the patch.
func (e *Entry) Withdrawn() bool { return MustParseRange(e.AppliesTo).Withdrawn() }

// KnownSchema reports whether this package reads the entry's schema.
func (e *Entry) KnownSchema() bool { return e.PatchSchema == SchemaVersion }

// Lookup is the entry of id, nil when the index has none.
func (idx *Index) Lookup(id string) *Entry {
	for i := range idx.Patches {
		if idx.Patches[i].ID == id {
			return &idx.Patches[i]
		}
	}
	return nil
}

// SupersededBy is the id of the patch that supersedes id (the first by
// id, among entries that are not withdrawn and have a known schema), ""
// when none does.
func (idx *Index) SupersededBy(id string) string {
	by := ""
	for i := range idx.Patches {
		e := &idx.Patches[i]
		if e.ID == id || e.Withdrawn() || !e.KnownSchema() {
			continue
		}
		for _, s := range e.Supersedes {
			if s == id && (by == "" || e.ID < by) {
				by = e.ID
			}
		}
	}
	return by
}

// Replacement follows the supersede chain from id to the patch that
// replaces it now; id itself when nothing supersedes it. A loop ends the
// walk.
func (idx *Index) Replacement(id string) string {
	seen := map[string]bool{id: true}
	for {
		by := idx.SupersededBy(id)
		if by == "" || seen[by] {
			return id
		}
		seen[by] = true
		id = by
	}
}

// ParseIndex reads an index file. An index of an unknown layout is an
// error (a newer chemOrc is needed); entries of an unknown trailer schema
// are kept, for the caller to skip and say so. Each entry's file name and
// checksum are checked here, because chemOrc builds a URL and a path from
// the first and trusts a file only by the second.
func ParseIndex(content []byte) (*Index, error) {
	var idx Index
	if err := yaml.Unmarshal(content, &idx); err != nil {
		return nil, fmt.Errorf("the patch index is not readable: %w", err)
	}
	if idx.Schema != IndexSchema {
		return nil, fmt.Errorf("the patch index has layout %d; this chemOrc reads layout %d, a newer chemOrc is needed", idx.Schema, IndexSchema)
	}
	seen := map[string]bool{}
	for _, e := range idx.Patches {
		if !ValidID(e.ID) {
			return nil, fmt.Errorf("the patch index names an invalid id %q", e.ID)
		}
		if seen[e.ID] {
			return nil, fmt.Errorf("the patch index lists %s twice", e.ID)
		}
		seen[e.ID] = true
		if e.File != FileName(e.ID, e.Version) {
			return nil, fmt.Errorf("the patch index names the file %q for %s v%d", e.File, e.ID, e.Version)
		}
		if !sha256Pattern.MatchString(e.SHA256) {
			return nil, fmt.Errorf("the patch index has no valid sha256 for %s", e.ID)
		}
	}
	return &idx, nil
}

// Marshal writes the index as tools/patchfeed writes it: entries by id.
func (idx *Index) Marshal() ([]byte, error) {
	slices.SortFunc(idx.Patches, func(a, b Entry) int { return strings.Compare(a.ID, b.ID) })
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(idx); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ValidFileName reports whether name is <id>/v<n>.patch.
func ValidFileName(name string) bool { return filePattern.MatchString(name) }
