package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"go.yaml.in/yaml/v3"
)

// This file edits the ELN's config files in place: one key at a time, on the
// whole file (YAML through yaml.v3 nodes, .env line by line). Everything the
// edit does not touch stays as it was: other sections (shared:,
// development:, test:), comments, quoting and the types of values.
//
// Why the whole file: the ELN copies a pulled-in file over the image's own
// (eln's configure.sh, at every start), so a file that held only the changed
// keys would drop everything else the image's file has. On 4.x spectra.yml
// keeps the ChemSpectra address under shared: only (plan 21h).

// Sections of a Rails config file. Rails' config_for merges shared: into the
// section of the environment it runs in; the ELN runs in production.
const (
	sectionProduction = "production"
	sectionShared     = "shared"
)

// keySegments splits a dotted key into its segments. A backslash escapes
// the next character, so `a\.b` is one segment "a.b" and `a\\b` is "a\b".
// A leading ":" (the ELN's Ruby-symbol keys) is dropped: segments match a
// key with or without it.
func keySegments(key string) ([]string, error) {
	var segs []string
	var cur strings.Builder
	escaped := false
	for _, r := range key {
		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
		case r == '\\':
			escaped = true
		case r == '.':
			segs = append(segs, cur.String())
			cur.Reset()
		default:
			cur.WriteRune(r)
		}
	}
	if escaped {
		return nil, fmt.Errorf("key %q ends with a lone backslash", key)
	}
	segs = append(segs, cur.String())
	for i, s := range segs {
		s = strings.TrimPrefix(s, ":")
		if s == "" {
			return nil, fmt.Errorf("key %q has an empty part (write a dot inside a key as \\.)", key)
		}
		segs[i] = s
	}
	return segs, nil
}

// escapeKeySegment is keySegments' inverse for one segment.
func escapeKeySegment(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `.`, `\.`, `=`, `\=`)
	return r.Replace(strings.TrimPrefix(s, ":"))
}

// joinKeySegments joins segments into the dotted form keySegments reads.
func joinKeySegments(segs []string) string {
	out := make([]string, len(segs))
	for i, s := range segs {
		out[i] = escapeKeySegment(s)
	}
	return strings.Join(out, ".")
}

// parseYAMLDocument parses a config file. Blank content is an empty
// document; content that doesn't parse, or isn't a mapping at the top, is an
// error: the caller must not go on as if the file were empty.
func parseYAMLDocument(raw string) (*yaml.Node, error) {
	var doc yaml.Node
	if strings.TrimSpace(raw) != "" {
		if err := yaml.Unmarshal([]byte(raw), &doc); err != nil {
			return nil, err
		}
	}
	if doc.Kind == 0 || len(doc.Content) == 0 {
		return &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}}, nil
	}
	root := doc.Content[0]
	if isNull(root) {
		doc.Content[0] = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", HeadComment: root.HeadComment, FootComment: root.FootComment}
		return &doc, nil
	}
	if root.Kind != yaml.MappingNode {
		return nil, errors.New("the file is not a YAML mapping (section: keys) at the top")
	}
	return &doc, nil
}

// renderYAMLDocument writes a document back, 2-space indented like the
// image's own files.
func renderYAMLDocument(doc *yaml.Node) (string, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return "", err
	}
	if err := enc.Close(); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func isNull(n *yaml.Node) bool {
	return n != nil && n.Kind == yaml.ScalarNode && n.ShortTag() == "!!null"
}

// mapIndex is the index of the value of key seg in mapping m, or -1. A key
// matches with or without the ELN's leading ":".
func mapIndex(m *yaml.Node, seg string) int {
	if m == nil || m.Kind != yaml.MappingNode {
		return -1
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if strings.TrimPrefix(m.Content[i].Value, ":") == seg {
			return i + 1
		}
	}
	return -1
}

// child is the node seg names under n (a mapping key or a sequence index),
// or nil.
func child(n *yaml.Node, seg string) *yaml.Node {
	if n == nil {
		return nil
	}
	if n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	switch n.Kind {
	case yaml.MappingNode:
		if i := mapIndex(n, seg); i >= 0 {
			return n.Content[i]
		}
	case yaml.SequenceNode:
		if i, err := strconv.Atoi(seg); err == nil && i >= 0 && i < len(n.Content) {
			return n.Content[i]
		}
	}
	return nil
}

// lookup follows segs from n; depth is how many of them exist.
func lookup(n *yaml.Node, segs []string) (found *yaml.Node, depth int) {
	cur := n
	for i, s := range segs {
		next := child(cur, s)
		if next == nil {
			return nil, i
		}
		cur = next
	}
	return cur, len(segs)
}

// topSection is the value node of a top-level section, or nil.
func topSection(doc *yaml.Node, name string) *yaml.Node {
	return child(doc.Content[0], name)
}

// usesColonKeys tells whether a new key in mapping m gets the ELN's leading
// ":": like its siblings, or the file kind's default when m is empty.
func usesColonKeys(m *yaml.Node, fallback bool) bool {
	if m != nil && m.Kind == yaml.MappingNode && len(m.Content) >= 2 {
		return strings.HasPrefix(m.Content[0].Value, ":")
	}
	return fallback
}

func keyNode(seg string, colon bool) *yaml.Node {
	if colon {
		seg = ":" + seg
	}
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: seg}
}

// asMapping turns a null node (`production:` with nothing under it) into an
// empty mapping in place, keeping its comments.
func asMapping(n *yaml.Node) {
	if isNull(n) {
		n.Kind, n.Tag, n.Value, n.Style, n.Content = yaml.MappingNode, "!!map", "", 0, nil
	}
}

// setPath puts value at segs under n, creating mappings on the way. The
// node it replaces keeps its comments.
func setPath(n *yaml.Node, segs []string, value *yaml.Node, colon bool) error {
	cur := n
	for i, s := range segs {
		if cur.Kind == yaml.AliasNode {
			return fmt.Errorf("%s is a YAML alias; edit the file itself", joinKeySegments(segs[:i]))
		}
		asMapping(cur)
		last := i == len(segs)-1
		switch cur.Kind {
		case yaml.MappingNode:
			idx := mapIndex(cur, s)
			if idx < 0 {
				if len(cur.Content) == 0 {
					cur.Style &^= yaml.FlowStyle // an empty {} grows as a block
				}
				next := value
				if !last {
					next = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
				}
				cur.Content = append(cur.Content, keyNode(s, usesColonKeys(cur, colon)), next)
				cur = next
				continue
			}
			if last {
				keepComments(cur.Content[idx], value)
				cur.Content[idx] = value
				return nil
			}
			cur = cur.Content[idx]
		case yaml.SequenceNode:
			idx, err := strconv.Atoi(s)
			if err != nil || idx < 0 || idx > len(cur.Content) {
				return fmt.Errorf("%s is a list of %d entries; address an entry by its number (0 to %d)", joinKeySegments(segs[:i]), len(cur.Content), len(cur.Content))
			}
			if idx == len(cur.Content) { // one past the end appends
				next := value
				if !last {
					next = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
				}
				cur.Content = append(cur.Content, next)
				cur = next
				continue
			}
			if last {
				keepComments(cur.Content[idx], value)
				cur.Content[idx] = value
				return nil
			}
			cur = cur.Content[idx]
		default:
			return fmt.Errorf("%s holds a value, not a section; set %s itself", joinKeySegments(segs[:i]), joinKeySegments(segs[:i]))
		}
	}
	return nil
}

// removePath removes the key at segs under n, and the mappings above it that
// this leaves empty (n itself stays); whether the key was there.
func removePath(n *yaml.Node, segs []string) bool {
	if !removeKey(n, segs) {
		return false
	}
	for i := len(segs) - 1; i >= 1; i-- {
		if node, depth := lookup(n, segs[:i]); node == nil || depth != i || node.Kind != yaml.MappingNode || len(node.Content) > 0 {
			break
		}
		removeKey(n, segs[:i])
	}
	return true
}

// removeKey removes the key at segs under n; whether it was there.
func removeKey(n *yaml.Node, segs []string) bool {
	parent, depth := lookup(n, segs[:len(segs)-1])
	if parent == nil || depth != len(segs)-1 {
		return false
	}
	last := segs[len(segs)-1]
	switch parent.Kind {
	case yaml.MappingNode:
		if i := mapIndex(parent, last); i >= 0 {
			parent.Content = append(parent.Content[:i-1], parent.Content[i+1:]...)
			return true
		}
	case yaml.SequenceNode:
		if i, err := strconv.Atoi(last); err == nil && i >= 0 && i < len(parent.Content) {
			parent.Content = append(parent.Content[:i], parent.Content[i+1:]...)
			return true
		}
	}
	return false
}

func keepComments(old, repl *yaml.Node) {
	if repl.HeadComment == "" {
		repl.HeadComment = old.HeadComment
	}
	if repl.LineComment == "" {
		repl.LineComment = old.LineComment
	}
	if repl.FootComment == "" {
		repl.FootComment = old.FootComment
	}
}

// chooseSection picks the section a key is set in: where the ELN reads it.
// The section that holds most of the key's path wins, production on a tie
// (Rails lays production over shared). A key neither section has goes to
// production, unless production is empty and shared is not (datacollectors,
// structure_editors keep everything under shared:).
func chooseSection(doc *yaml.Node, segs []string) (name string, reason string) {
	prod, shared := topSection(doc, sectionProduction), topSection(doc, sectionShared)
	_, dProd := lookup(prod, segs)
	_, dShared := lookup(shared, segs)
	if prod == nil {
		dProd = -1
	}
	if shared == nil {
		dShared = -1
	}
	switch {
	case dShared > dProd && dShared > 0:
		if dShared == len(segs) {
			return sectionShared, "the key is under shared: only"
		}
		return sectionShared, "its parent is under shared: only"
	case dProd > 0 && dProd >= dShared:
		if dProd == len(segs) {
			return sectionProduction, "the key is under production:"
		}
		return sectionProduction, "its parent is under production:"
	case shared != nil && shared.Kind == yaml.MappingNode && len(shared.Content) > 0 &&
		(prod == nil || isNull(prod) || (prod.Kind == yaml.MappingNode && len(prod.Content) == 0)):
		return sectionShared, "a new key; the file keeps its settings under shared:"
	}
	return sectionProduction, "a new key"
}

// ensureSection returns the mapping of a top-level section, adding it when
// the document has none.
func ensureSection(doc *yaml.Node, name string) *yaml.Node {
	root := doc.Content[0]
	if n := child(root, name); n != nil {
		asMapping(n)
		return n
	}
	n := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: name}, n)
	return n
}

// valueText is the text of a value from the CLI (always a string) or the
// dashboard (JSON: string, number, boolean, list, object, null).
func valueText(v any) (string, error) {
	switch x := v.(type) {
	case nil:
		return "", nil
	case string:
		return x, nil
	case bool:
		return strconv.FormatBool(x), nil
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), nil
	case int:
		return strconv.Itoa(x), nil
	case json.Number:
		return x.String(), nil
	default:
		b, err := json.Marshal(x) // JSON is YAML flow style
		if err != nil {
			return "", err
		}
		return string(b), nil
	}
}

// valueNode makes the node a value's text becomes. Text that starts with [
// or { (or spans lines) is YAML: a list or a mapping, e.g.
// `[{name: mailcollector}]`; its keys get the ELN's ":" in a file that uses
// them. Anything else is one value. It keeps the type of the value it
// replaces: a string stays a string (and keeps its quotes) even when the new
// text looks like a number; a number or a boolean takes whatever type the
// text reads as.
func valueNode(text string, old *yaml.Node, colon bool) (*yaml.Node, error) {
	trimmed := strings.TrimSpace(text)
	if strings.HasPrefix(trimmed, "[") || strings.HasPrefix(trimmed, "{") || strings.Contains(trimmed, "\n") {
		var doc yaml.Node
		if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
			return nil, fmt.Errorf("the value starts like a YAML list or mapping but doesn't parse: %w", err)
		}
		if len(doc.Content) == 1 && (doc.Content[0].Kind == yaml.MappingNode || doc.Content[0].Kind == yaml.SequenceNode) {
			n := doc.Content[0]
			if colon {
				colonizeKeys(n)
			}
			blockStyle(n)
			return n, nil
		}
	}
	if text == core.ConfigNoValue {
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: text}, nil
	}
	n := &yaml.Node{Kind: yaml.ScalarNode, Value: text}
	if old != nil && old.Kind == yaml.ScalarNode && old.ShortTag() == "!!str" {
		n.Tag, n.Style = "!!str", old.Style&^yaml.TaggedStyle
		if n.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 && !strings.Contains(text, "\n") {
			n.Style = 0
		}
		if n.Style == 0 && yaml11Boolean[text] {
			// the ELN's YAML (Ruby's Psych, YAML 1.1) would read it as a boolean
			n.Style = yaml.SingleQuotedStyle
		}
		return n, nil
	}
	var probe yaml.Node
	if text == "" {
		if old != nil && isNull(old) {
			n.Tag = "!!null"
			return n, nil
		}
		n.Tag = "!!str"
		return n, nil
	}
	if err := yaml.Unmarshal([]byte(text), &probe); err == nil && len(probe.Content) == 1 && probe.Content[0].Kind == yaml.ScalarNode && probe.Content[0].Style == 0 {
		n.Tag = probe.Content[0].ShortTag()
	} else {
		n.Tag = "!!str"
	}
	return n, nil
}

// yaml11Boolean are the plain words YAML 1.1 (the ELN's Psych) reads as
// booleans while yaml.v3 (YAML 1.2) reads them as strings.
var yaml11Boolean = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range []string{"y", "yes", "n", "no", "on", "off"} {
		m[w], m[strings.ToUpper(w)] = true, true
		m[strings.ToUpper(w[:1])+w[1:]] = true
	}
	return m
}()

// colonizeKeys gives every mapping key under n the ELN's leading ":".
func colonizeKeys(n *yaml.Node) {
	switch n.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			if k := n.Content[i]; !strings.HasPrefix(k.Value, ":") {
				k.Value = ":" + k.Value
			}
			colonizeKeys(n.Content[i+1])
		}
	case yaml.SequenceNode:
		for _, c := range n.Content {
			colonizeKeys(c)
		}
	}
}

// blockStyle writes a value given in flow style ([a, b]) as block YAML, like
// the rest of the file.
func blockStyle(n *yaml.Node) {
	n.Style &^= yaml.FlowStyle
	for _, c := range n.Content {
		blockStyle(c)
	}
}

// yamlEdit is what one set or revert did, for the decision line.
type yamlEdit struct {
	Section string
	Reason  string
	Changed bool
}

// setYAMLKey sets the key in a parsed document, in the section given or, when
// that is "", the one chooseSection picks. text is the value as valueNode
// reads it.
func setYAMLKey(doc *yaml.Node, segs []string, text string, colon bool, chosen string) (yamlEdit, error) {
	before, err := renderYAMLDocument(doc)
	if err != nil {
		return yamlEdit{}, err
	}
	section, reason := chosen, "the section was chosen"
	if chosen == "" {
		section, reason = chooseSection(doc, segs)
	}
	sec := ensureSection(doc, section)
	old, _ := lookup(sec, segs)
	value, err := valueNode(text, old, usesColonKeys(sec, colon))
	if err != nil {
		return yamlEdit{}, err
	}
	if err := setPath(sec, segs, value, usesColonKeys(sec, colon)); err != nil {
		return yamlEdit{}, err
	}
	after, err := renderYAMLDocument(doc)
	if err != nil {
		return yamlEdit{}, err
	}
	return yamlEdit{Section: section, Reason: reason, Changed: before != after}, nil
}

// revertYAMLKey gives the key back the value it has in the image's own file,
// in every section, or only in the one given; where the image's file doesn't
// have it, the key goes.
func revertYAMLKey(doc, image *yaml.Node, segs []string, only string) (yamlEdit, error) {
	before, err := renderYAMLDocument(doc)
	if err != nil {
		return yamlEdit{}, err
	}
	var touched []string
	for _, name := range sectionNames(doc, image) {
		if only != "" && name != only {
			continue
		}
		have, _ := lookup(topSection(doc, name), segs)
		var want *yaml.Node
		imgSec := topSection(image, name)
		if imgSec != nil {
			want, _ = lookup(imgSec, segs)
		}
		switch {
		case want == nil && have == nil:
			continue
		case want == nil:
			removePath(topSection(doc, name), segs)
		default:
			if err := setPath(ensureSection(doc, name), segs, deepCopy(want), usesColonKeys(imgSec, false)); err != nil {
				return yamlEdit{}, err
			}
		}
		touched = append(touched, name)
	}
	after, err := renderYAMLDocument(doc)
	if err != nil {
		return yamlEdit{}, err
	}
	return yamlEdit{Section: strings.Join(touched, ","), Reason: "back to the image's value", Changed: before != after}, nil
}

// checkSection is nil for the sections a key can be set in ("" is the
// automatic choice).
func checkSection(section string) error {
	switch section {
	case "", sectionShared, sectionProduction:
		return nil
	}
	return fmt.Errorf("%w: %q is not a section; use %s (every environment) or %s (only what the ELN runs as)", ErrBadSection, section, sectionShared, sectionProduction)
}

// ErrBadSection is the answer for a section that is not shared or production,
// or for a section given for a file that has none (.env).
var ErrBadSection = errors.New("bad section")

// ConfigSections is a YAML file's two sections side by side, keys without the
// ELN's leading ":". A section the file lacks is empty. Effective is what the
// ELN reads (shared with production laid over it).
type ConfigSections struct {
	Shared     map[string]any `json:"shared"`
	Production map[string]any `json:"production"`
	Effective  map[string]any `json:"-"`
}

// sectionsOf reads both sections of a document.
func sectionsOf(doc *yaml.Node) (ConfigSections, error) {
	out := ConfigSections{Shared: map[string]any{}, Production: map[string]any{}}
	for name, dst := range map[string]*map[string]any{sectionShared: &out.Shared, sectionProduction: &out.Production} {
		sec := topSection(doc, name)
		if sec == nil || isNull(sec) {
			continue
		}
		m, err := decodeMap(sec)
		if err != nil {
			return out, err
		}
		*dst = m
	}
	eff, err := effectiveYAML(doc)
	if err != nil {
		return out, err
	}
	out.Effective = eff
	return out, nil
}

// sectionNames lists the top-level keys of both documents, each once.
func sectionNames(docs ...*yaml.Node) []string {
	var names []string
	seen := map[string]bool{}
	for _, d := range docs {
		root := d.Content[0]
		for i := 0; i+1 < len(root.Content); i += 2 {
			if name := root.Content[i].Value; !seen[name] {
				seen[name] = true
				names = append(names, name)
			}
		}
	}
	return names
}

func deepCopy(n *yaml.Node) *yaml.Node {
	if n == nil {
		return nil
	}
	c := *n
	c.Content = make([]*yaml.Node, len(n.Content))
	for i, x := range n.Content {
		c.Content[i] = deepCopy(x)
	}
	return &c
}

// effectiveYAML is what the ELN reads from a document: shared: with
// production: laid over it, keys without the leading ":". A file with
// neither section is shown whole.
func effectiveYAML(doc *yaml.Node) (map[string]any, error) {
	prod, shared := topSection(doc, sectionProduction), topSection(doc, sectionShared)
	if prod == nil && shared == nil {
		return decodeMap(doc.Content[0])
	}
	out := map[string]any{}
	for _, sec := range []*yaml.Node{shared, prod} {
		if sec == nil || isNull(sec) {
			continue
		}
		m, err := decodeMap(sec)
		if err != nil {
			return nil, err
		}
		mergeInto(out, m)
	}
	return out, nil
}

func decodeMap(n *yaml.Node) (map[string]any, error) {
	var v any
	if err := n.Decode(&v); err != nil {
		return nil, err
	}
	m, ok := stripColonKeys(v).(map[string]any)
	if !ok {
		return map[string]any{}, nil
	}
	return m, nil
}

func mergeInto(dst, src map[string]any) {
	for k, v := range src {
		if sm, ok := v.(map[string]any); ok {
			if dm, ok := dst[k].(map[string]any); ok {
				mergeInto(dm, sm)
				continue
			}
		}
		dst[k] = v
	}
}

// stripColonKeys removes the ELN's leading ":" from every map key, in maps
// and lists, for display.
func stripColonKeys(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[strings.TrimPrefix(k, ":")] = stripColonKeys(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = stripColonKeys(val)
		}
		return out
	}
	return v
}

// --- .env ---------------------------------------------------------------

var envNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// envLine is one line of a .env file. Lines that set no variable (comments,
// blank or unknown lines) have Name "" and are written back unchanged.
type envLine struct {
	Raw    string
	Name   string
	Value  string // the value's text, quotes removed
	Quote  byte   // ', " or 0
	prefix string // everything up to and including '='
	suffix string // what follows the value (a comment)
}

func parseEnvLines(raw string) []envLine {
	raw = strings.TrimSuffix(raw, "\n")
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, "\n")
	lines := make([]envLine, 0, len(parts))
	for _, l := range parts {
		lines = append(lines, parseEnvLine(l))
	}
	return lines
}

func parseEnvLine(l string) envLine {
	line := envLine{Raw: l}
	trimmed := strings.TrimSpace(l)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return line
	}
	eq := strings.Index(l, "=")
	if eq < 0 {
		return line
	}
	name := strings.TrimSpace(l[:eq])
	name = strings.TrimSpace(strings.TrimPrefix(name, "export "))
	if !envNamePattern.MatchString(name) {
		return line
	}
	rest := l[eq+1:]
	lead := len(rest) - len(strings.TrimLeft(rest, " \t"))
	line.prefix = l[:eq+1] + rest[:lead]
	rest = rest[lead:]
	switch {
	case strings.HasPrefix(rest, "'"):
		if end := strings.Index(rest[1:], "'"); end >= 0 {
			line.Value, line.Quote, line.suffix = rest[1:end+1], '\'', rest[end+2:]
		} else {
			return envLine{Raw: l}
		}
	case strings.HasPrefix(rest, `"`):
		var b strings.Builder
		i := 1
		for ; i < len(rest); i++ {
			c := rest[i]
			if c == '\\' && i+1 < len(rest) {
				i++
				switch rest[i] {
				case 'n':
					b.WriteByte('\n')
				default:
					b.WriteByte(rest[i])
				}
				continue
			}
			if c == '"' {
				break
			}
			b.WriteByte(c)
		}
		if i >= len(rest) {
			return envLine{Raw: l}
		}
		line.Value, line.Quote, line.suffix = b.String(), '"', rest[i+1:]
	default:
		value := rest
		if c := strings.Index(rest, " #"); c >= 0 {
			value, line.suffix = rest[:c], rest[c:]
		}
		trailing := len(value) - len(strings.TrimRight(value, " \t\r"))
		line.Value, line.suffix = value[:len(value)-trailing], value[len(value)-trailing:]+line.suffix
	}
	line.Name = name
	return line
}

// envPlainValue matches values that need no quotes in a .env file.
var envPlainValue = regexp.MustCompile(`^[A-Za-z0-9_./:@,+%=~-]*$`)

// quoteEnvValue writes a value in the quote style it had (quote), or the
// nearest one that holds it exactly: single quotes keep everything literal
// but can't hold a single quote; double quotes escape \, ", $ and newlines.
func quoteEnvValue(value string, quote byte) string {
	single := func() string { return "'" + value + "'" }
	double := func() string {
		r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "\n", `\n`)
		return `"` + r.Replace(value) + `"`
	}
	canSingle := !strings.ContainsAny(value, "'\n")
	switch quote {
	case 0:
		if envPlainValue.MatchString(value) {
			return value
		}
	case '"':
		return double()
	}
	if canSingle {
		return single()
	}
	return double()
}

func renderEnvLines(lines []envLine) string {
	if len(lines) == 0 {
		return ""
	}
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.Raw)
		b.WriteByte('\n')
	}
	return b.String()
}

// envValues is the variables a .env file sets (the last line wins, as with
// dotenv).
func envValues(raw string) map[string]any {
	out := map[string]any{}
	for _, l := range parseEnvLines(raw) {
		if l.Name != "" {
			out[l.Name] = l.Value
		}
	}
	return out
}

// setEnvValue sets a variable: its last line gets the new value in the
// line's own quote style, everything else on the line and in the file stays;
// a variable the file doesn't set is added at the end, single-quoted.
func setEnvValue(raw, name, value string) (string, error) {
	if !envNamePattern.MatchString(name) {
		return "", fmt.Errorf("%q is not a variable name (letters, digits and _, not starting with a digit)", name)
	}
	lines := parseEnvLines(raw)
	for i := len(lines) - 1; i >= 0; i-- {
		if lines[i].Name == name {
			l := lines[i]
			l.Raw = l.prefix + quoteEnvValue(value, l.Quote) + l.suffix
			lines[i] = l
			return renderEnvLines(lines), nil
		}
	}
	lines = append(lines, envLine{Raw: name + "=" + quoteEnvValue(value, '\''), Name: name, Value: value})
	return renderEnvLines(lines), nil
}

// revertEnvValue gives a variable back the line(s) the image's .env has for
// it, or removes it when the image's file doesn't set it.
func revertEnvValue(raw, imageRaw, name string) string {
	var kept []envLine
	for _, l := range parseEnvLines(raw) {
		if l.Name != name {
			kept = append(kept, l)
		}
	}
	for _, l := range parseEnvLines(imageRaw) {
		if l.Name == name {
			kept = append(kept, l)
		}
	}
	return renderEnvLines(kept)
}
