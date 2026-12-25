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

// SupersededBy is the id of the patch that takes the place of id on an ELN of
// version eln ("" for any), "" when none does. Only one that serves the same
// instances counts: it applies to eln or is fixed there, and is global when id
// is. One that doesn't is passed over for the patch that supersedes it. The
// first by id wins; withdrawn patches and those of an unknown schema don't
// count.
func (idx *Index) SupersededBy(id, eln string) string {
	return idx.supersededBy(id, eln, map[string]bool{id: true})
}

func (idx *Index) supersededBy(id, eln string, seen map[string]bool) string {
	old := idx.Lookup(id)
	direct := idx.superseders(id)
	for _, e := range direct {
		inPlace := eln == "" || AtOrAfter(eln, e.FixedIn) || MustParseRange(e.AppliesTo).Contains(eln)
		if inPlace && (old == nil || old.Scope != ScopeGlobal || e.Scope == ScopeGlobal) {
			return e.ID
		}
	}
	for _, e := range direct {
		if seen[e.ID] {
			continue
		}
		seen[e.ID] = true
		if by := idx.supersededBy(e.ID, eln, seen); by != "" && by != id {
			if old == nil || old.Scope != ScopeGlobal || idx.Lookup(by).Scope == ScopeGlobal {
				return by
			}
		}
	}
	return ""
}

// superseders are the patches that name id in Supersedes, by id, without the
// withdrawn ones and those of an unknown schema.
func (idx *Index) superseders(id string) (out []*Entry) {
	for i := range idx.Patches {
		e := &idx.Patches[i]
		if e.ID != id && !e.Withdrawn() && e.KnownSchema() && slices.Contains(e.Supersedes, id) {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b *Entry) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// Superseded are the ids of the patches e takes the place of, directly or
// through a patch it supersedes, the nearest first.
func (idx *Index) Superseded(e *Entry) []string {
	seen := map[string]bool{e.ID: true}
	var ids []string
	for todo := e.Supersedes; len(todo) > 0; todo = todo[1:] {
		if seen[todo[0]] {
			continue
		}
		seen[todo[0]] = true
		ids = append(ids, todo[0])
		if older := idx.Lookup(todo[0]); older != nil {
			todo = append(slices.Clone(todo), older.Supersedes...)
		}
	}
	return ids
}

// AppliedReplacement is the id of an applied patch that supersedes id,
// directly or through others, "" when there is none.
func (idx *Index) AppliedReplacement(id string, applied map[string]int) string {
	seen := map[string]bool{id: true}
	for todo := []string{id}; len(todo) > 0; todo = todo[1:] {
		for _, e := range idx.superseders(todo[0]) {
			if seen[e.ID] {
				continue
			}
			if applied[e.ID] > 0 {
				return e.ID
			}
			seen[e.ID] = true
			todo = append(todo, e.ID)
		}
	}
	return ""
}

// Replacement follows the supersede chain from id to the patch that takes its
// place now on an ELN of version eln ("" for any); id itself when nothing
// does. A loop ends the walk.
func (idx *Index) Replacement(id, eln string) string {
	seen := map[string]bool{id: true}
	for {
		by := idx.SupersededBy(id, eln)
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
