package config

import (
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
)

// ImageStructuredKeys are the keys (dotted, a dot inside a key part written
// `\.`, as GetStructuredConfig's map is flattened by the editor) the eln
// image's own file has for a structured kind. A key not among them has
// nothing to be reset to: removing it is all "reset" can do. A file the
// image doesn't have gives no keys.
func ImageStructuredKeys(givenName, kind string) ([]string, error) {
	k, err := ImageStructuredKeySections(givenName, kind)
	return k.Keys, err
}

// ImageKeySections are the keys of the image's own file: those the ELN reads
// (Keys) and those each section has, for resetting a key in its own section.
// .env has no sections.
type ImageKeySections struct {
	Keys       []string `json:"keys"`
	Shared     []string `json:"shared"`
	Production []string `json:"production"`
}

// ImageStructuredKeySections is ImageStructuredKeys with the keys per section.
func ImageStructuredKeySections(givenName, kind string) (ImageKeySections, error) {
	out := ImageKeySections{Keys: []string{}, Shared: []string{}, Production: []string{}}
	f, err := editableByKind(kind)
	if err != nil {
		return out, err
	}
	imageRaw, found, err := readImageFile(givenName, f.Name)
	if err != nil {
		return out, core.ToError("could not read the eln image's own %s: %w", f.Name, err)
	}
	if !found {
		return out, nil
	}
	if kind == envKind {
		out.Keys = flattenKeys(envValues(imageRaw))
		return out, nil
	}
	doc, err := parseYAMLDocument(imageRaw)
	if err != nil {
		return out, parseError(f.Name, SourceImage, err)
	}
	secs, err := sectionsOf(doc)
	if err != nil {
		return out, err
	}
	out.Keys, out.Shared, out.Production = flattenKeys(secs.Effective), flattenKeys(secs.Shared), flattenKeys(secs.Production)
	core.ZLog.Debug().Str("instance", givenName).Str("file", f.Name).Int("keys", len(out.Keys)).Msg("Listed the keys of the eln image's own config file")
	return out, nil
}

// flattenKeys lists the dotted key of every leaf of a (nested) map, sorted:
// a mapping is entered, a list is one key.
func flattenKeys(m map[string]any) []string {
	keys := []string{}
	var walk func(prefix string, v map[string]any)
	walk = func(prefix string, v map[string]any) {
		for k, val := range v {
			escaped := strings.ReplaceAll(strings.ReplaceAll(k, `\`, `\\`), ".", `\.`)
			if prefix != "" {
				escaped = prefix + "." + escaped
			}
			if sub, ok := val.(map[string]any); ok {
				walk(escaped, sub)
			} else {
				keys = append(keys, escaped)
			}
		}
	}
	walk("", m)
	slices.Sort(keys)
	return keys
}
