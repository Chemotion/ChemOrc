package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// golden compares got with testdata/<name>; UPDATE_GOLDEN=1 rewrites it.
func golden(t *testing.T, name, got string) {
	t.Helper()
	p := filepath.Join("testdata", name)
	if os.Getenv("UPDATE_GOLDEN") != "" {
		if err := os.WriteFile(p, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read golden %s: %v (run with UPDATE_GOLDEN=1 to create it)", p, err)
	}
	if string(want) != got {
		t.Errorf("%s differs from the golden file:\n--- got ---\n%s--- want ---\n%s", name, got, want)
	}
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// setKey runs one structured set on raw and returns the rendered file.
func setKey(t *testing.T, raw, key, value string) (string, yamlEdit) {
	t.Helper()
	doc, err := parseYAMLDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	segs, err := keySegments(key)
	if err != nil {
		t.Fatal(err)
	}
	edit, err := setYAMLKey(doc, segs, value, true, "")
	if err != nil {
		t.Fatalf("set %s: %v", key, err)
	}
	out, err := renderYAMLDocument(doc)
	if err != nil {
		t.Fatal(err)
	}
	return out, edit
}

// 21h: on 4.x the ChemSpectra address is under shared: only. Setting it must
// change it there and keep the rest of the image's file.
func TestSetYAMLKey_SpectraAddressLandsInShared(t *testing.T) {
	out, edit := setKey(t, fixture(t, "spectra-image-4.0.2.yml"), "chemspectra.url", "http://spectra.example.org:4000/")
	if edit.Section != sectionShared || !edit.Changed {
		t.Errorf("edit = %+v, want a change under shared:", edit)
	}
	golden(t, "spectra-set-chemspectra.golden.yml", out)

	eff := effectiveOf(t, out)
	if got := eff["chemspectra"].(map[string]any)["url"]; got != "http://spectra.example.org:4000/" {
		t.Errorf("the ELN would read chemspectra.url = %v", got)
	}
	if got := eff["nmriumwrapper"].(map[string]any)["url"]; got != "/nmrium/v1.2.0/" {
		t.Errorf("the ELN would read nmriumwrapper.url = %v, want production's", got)
	}
}

// The key in both sections is set in production:, which Rails lays over
// shared:.
func TestSetYAMLKey_KeyInBothSectionsGoesToProduction(t *testing.T) {
	out, edit := setKey(t, fixture(t, "spectra-image-4.0.2.yml"), "nmriumwrapper.url", "/nmrium/v1.3.0/")
	if edit.Section != sectionProduction {
		t.Errorf("section = %s, want production", edit.Section)
	}
	if !strings.Contains(out, "shared:\n  :chemspectra:\n    :url: http://spectra:4000/\n  :nmriumwrapper:\n    :url: /nmrium/default/\n") {
		t.Errorf("shared: changed:\n%s", out)
	}
	if !strings.Contains(out, "production:\n  :nmriumwrapper:\n    :url: /nmrium/v1.3.0/\n") {
		t.Errorf("production: not set:\n%s", out)
	}
}

// Comments, other sections, quoting and types stay.
func TestSetYAMLKey_KeepsCommentsSectionsQuotesAndTypes(t *testing.T) {
	raw := fixture(t, "commented-pullin.yml")
	out, _ := setKey(t, raw, "chemspectra.url", "http://spectra.example.org/")
	out, _ = setKey(t, out, "limit", "10")
	out, _ = setKey(t, out, "enabled", "false")
	out, _ = setKey(t, out, "port", "5002")
	golden(t, "commented-pullin-set.golden.yml", out)
	for _, want := range []string{
		"# Site settings for spectra, kept by hand",
		"development:\n  :chemspectra:\n    :url: 'http://0.0.0.0:3007'",
		"# the ChemSpectra service of this instance",
		":url: 'http://spectra.example.org/' # set by the admin",
		":limit: 10\n",
		":enabled: false\n",
		":port: '5002'\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("result lacks %q:\n%s", want, out)
		}
	}
}

// A string that reads like a number stays a string; a value replacing a
// string keeps the string type.
func TestValueNode_Types(t *testing.T) {
	out, _ := setKey(t, "production:\n  :port: '5001'\n  :count: 3\n  :flag: true\n  :empty:\n  :name: x\n", "port", "true")
	out, _ = setKey(t, out, "count", "4")
	out, _ = setKey(t, out, "flag", "no") // a boolean for Psych, as typed
	out, _ = setKey(t, out, "name", "no") // stays a string
	out, _ = setKey(t, out, "new", "12")
	out, _ = setKey(t, out, "url", "http://x:1/")
	out, _ = setKey(t, out, "empty", "")
	want := "production:\n  :port: 'true'\n  :count: 4\n  :flag: no\n  :empty:\n  :name: 'no'\n  :new: 12\n  :url: http://x:1/\n"
	if out != want {
		t.Errorf("got:\n%s\nwant:\n%s", out, want)
	}
}

// A dot inside a key part is written \. .
func TestSetYAMLKey_DottedKeyHoldsDots(t *testing.T) {
	segs, err := keySegments(`hosts.eln\.example\.org.port`)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(segs, []string{"hosts", "eln.example.org", "port"}) {
		t.Fatalf("segments = %q", segs)
	}
	out, _ := setKey(t, "production:\n  :hosts: {}\n", `hosts.eln\.example\.org.port`, "443")
	if !strings.Contains(out, ":eln.example.org:\n      :port: 443") {
		t.Errorf("got:\n%s", out)
	}
	if joinKeySegments(segs) != `hosts.eln\.example\.org.port` {
		t.Errorf("join = %s", joinKeySegments(segs))
	}
	for _, bad := range []string{"", "a..b", `a\`, "a."} {
		if _, err := keySegments(bad); err == nil {
			t.Errorf("keySegments(%q) accepted", bad)
		}
	}
}

// datacollectors.yml keeps its settings under shared:; lists of maps are set
// as YAML and get the file's ":" keys; list entries are addressed by number.
func TestSetYAMLKey_Datacollectors(t *testing.T) {
	raw := fixture(t, "datacollectors-image.yml")
	out, edit := setKey(t, raw, "sftpusers", `[{user: lab1, password: secret1}, {user: lab2, password: secret2}]`)
	if edit.Section != sectionShared {
		t.Errorf("section = %s, want shared", edit.Section)
	}
	out, _ = setKey(t, out, "services.1.every", "5")
	out, _ = setKey(t, out, "mailcollector", `{server: imap.example.org, port: 993}`)
	out, edit = setKey(t, out, "localcollectors", `[{path: /data/collect}]`)
	if edit.Section != sectionShared {
		t.Errorf("localcollectors section = %s", edit.Section)
	}
	golden(t, "datacollectors-set.golden.yml", out)

	if _, err := setKeyErr(out, "services.9.every", "1"); err == nil {
		t.Error("an index past the end of the list was accepted")
	}
	if _, err := setKeyErr(out, "keydir.sub", "1"); err == nil {
		t.Error("setting under a plain value was accepted")
	}
	if _, err := setKeyErr(out, "services", "[unclosed"); err == nil {
		t.Error("a value that starts like YAML but doesn't parse was accepted")
	}
}

func setKeyErr(raw, key, value string) (string, error) {
	doc, err := parseYAMLDocument(raw)
	if err != nil {
		return "", err
	}
	segs, err := keySegments(key)
	if err != nil {
		return "", err
	}
	if _, err := setYAMLKey(doc, segs, value, true, ""); err != nil {
		return "", err
	}
	return renderYAMLDocument(doc)
}

// structure_editors.yml has only shared:; a new key goes there too.
func TestChooseSection_SharedOnlyFile(t *testing.T) {
	raw := "shared:\n  :editors:\n    :ketcher:\n      :label: Ketcher\n      :extSrc: /editors/ketcher/v3.18.0/index.html\n"
	out, edit := setKey(t, raw, "editors.ketcher.label", "Ketcher 3")
	if edit.Section != sectionShared || strings.Contains(out, "production") {
		t.Errorf("edit = %+v:\n%s", edit, out)
	}
	_, edit = setKey(t, raw, "editors.marvin.label", "Marvin")
	if edit.Section != sectionShared {
		t.Errorf("a key next to shared: content went to %s", edit.Section)
	}
	_, edit = setKey(t, raw, "brandnew", "x")
	if edit.Section != sectionShared {
		t.Errorf("a new key in a shared:-only file went to %s", edit.Section)
	}
	// a file the image doesn't have (scifinder_n.yml): production:
	out, edit = setKey(t, "", "username", "me")
	if edit.Section != sectionProduction || out != "production:\n  :username: me\n" {
		t.Errorf("edit = %+v:\n%s", edit, out)
	}
}

// Plain-key files (database.yml) get plain keys.
func TestSetYAMLKey_PlainKeys(t *testing.T) {
	raw := "production:\n  adapter: postgresql\n  pool: 5\n  password: <%= ENV['POSTGRES_PASSWORD'] %>\n"
	out, _ := setKey(t, raw, "pool", "10")
	out, _ = setKey(t, out, "host", "db")
	want := "production:\n  adapter: postgresql\n  pool: 10\n  password: <%= ENV['POSTGRES_PASSWORD'] %>\n  host: db\n"
	if out != want {
		t.Errorf("got:\n%s\nwant:\n%s", out, want)
	}
}

// A file that doesn't parse is an error, never an empty document.
func TestParseYAMLDocument_Errors(t *testing.T) {
	for _, raw := range []string{"production:\n  :url: [unclosed\n", "- a\n- b\n", "just a string\n"} {
		if _, err := parseYAMLDocument(raw); err == nil {
			t.Errorf("parseYAMLDocument(%q) gave no error", raw)
		}
	}
	for _, raw := range []string{"", "  \n", "# only a comment\n"} {
		if _, err := parseYAMLDocument(raw); err != nil {
			t.Errorf("parseYAMLDocument(%q): %v", raw, err)
		}
	}
}

// Reverting a key gives it the image's value in every section, or removes
// it when the image's file doesn't have it.
func TestRevertYAMLKey(t *testing.T) {
	image := mustDoc(t, fixture(t, "spectra-image-4.0.2.yml"))
	raw, _ := setKey(t, fixture(t, "spectra-image-4.0.2.yml"), "chemspectra.url", "http://other/")
	raw, _ = setKey(t, raw, "nmriumwrapper.url", "https://nmrium.nmrxiv.org/v1.1.0/")
	raw, _ = setKey(t, raw, "extra.key", "1")

	doc := mustDoc(t, raw)
	for _, key := range []string{"chemspectra.url", "nmriumwrapper", "extra"} {
		segs, _ := keySegments(key)
		if _, err := revertYAMLKey(doc, image, segs, ""); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := renderYAMLDocument(doc)
	if got != fixture(t, "spectra-image-4.0.2.yml") {
		t.Errorf("after reverting every change the file isn't the image's:\n%s", got)
	}
	segs, _ := keySegments("chemspectra.url")
	edit, err := revertYAMLKey(doc, image, segs, "")
	if err != nil || edit.Changed {
		t.Errorf("reverting an unchanged key: %+v, %v", edit, err)
	}
}

func mustDoc(t *testing.T, raw string) *yaml.Node {
	t.Helper()
	d, err := parseYAMLDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func effectiveOf(t *testing.T, raw string) map[string]any {
	t.Helper()
	m, err := effectiveYAML(mustDoc(t, raw))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestEffectiveYAML(t *testing.T) {
	m := effectiveOf(t, fixture(t, "spectra-image-4.0.2.yml"))
	want := map[string]any{
		"chemspectra":   map[string]any{"url": "http://spectra:4000/"},
		"nmriumwrapper": map[string]any{"url": "/nmrium/v1.2.0/"},
	}
	if !reflect.DeepEqual(m, want) {
		t.Errorf("effective = %#v", m)
	}
	m = effectiveOf(t, fixture(t, "datacollectors-image.yml"))
	if m["keydir"] != "config/data_collector_keys" || len(m["services"].([]any)) != 5 {
		t.Errorf("effective datacollectors = %#v", m)
	}
	if name := m["services"].([]any)[0].(map[string]any)["name"]; name != "mailcollector" {
		t.Errorf("list entries keep their ':' keys: %v", m["services"])
	}
}

func TestValueText(t *testing.T) {
	cases := map[string]any{"x": "x", "true": true, "5": float64(5), "2.5": 2.5, "": nil, `["a","b"]`: []any{"a", "b"}, `{"k":1}`: map[string]any{"k": 1}}
	for want, in := range cases {
		if got, err := valueText(in); err != nil || got != want {
			t.Errorf("valueText(%#v) = %q, %v; want %q", in, got, err, want)
		}
	}
}

// 19d: .env values keep their text; comments and unknown lines survive.
func TestEnvEditing(t *testing.T) {
	raw := "# Environment for the ELN\n" +
		"SECRET_KEY_BASE='abc'\n" +
		"export SMTP_HOST=mail.example.org # relay\n" +
		"DEVISE_SENDER=\"ELN <no-reply@example.org>\"\n" +
		"this line is not a variable\n" +
		"\n" +
		"# PUBLIC_URL='http://localhost:4000'\n"
	out, err := setEnvValue(raw, "SMTP_HOST", "smtp.example.org")
	if err != nil {
		t.Fatal(err)
	}
	out, _ = setEnvValue(out, "DEVISE_SENDER", `Lab "ELN" <$USER@example.org>`)
	out, _ = setEnvValue(out, "SECRET_KEY_BASE", "it's")
	out, _ = setEnvValue(out, "PUBLIC_URL", "https://eln.example.org")
	out, _ = setEnvValue(out, "SMTP_PORT", "0587")
	golden(t, "env-set.golden", out)

	vals := envValues(out)
	for k, want := range map[string]string{
		"SMTP_HOST":       "smtp.example.org",
		"DEVISE_SENDER":   `Lab "ELN" <$USER@example.org>`,
		"SECRET_KEY_BASE": "it's",
		"PUBLIC_URL":      "https://eln.example.org",
		"SMTP_PORT":       "0587",
	} {
		if vals[k] != want {
			t.Errorf("%s reads back as %q, want %q", k, vals[k], want)
		}
	}
	if _, err := setEnvValue(out, "BAD NAME", "x"); err == nil {
		t.Error("a bad variable name was accepted")
	}

	image := "SMTP_HOST=image-relay\n"
	reverted := revertEnvValue(out, image, "SMTP_HOST")
	reverted = revertEnvValue(reverted, image, "SMTP_PORT")
	if v := envValues(reverted); v["SMTP_HOST"] != "image-relay" || v["SMTP_PORT"] != nil {
		t.Errorf("revert: %v", v)
	}
	if !strings.Contains(reverted, "this line is not a variable") || !strings.Contains(reverted, "# Environment for the ELN") {
		t.Errorf("revert dropped other lines:\n%s", reverted)
	}
}

func TestParseImageFileOutput(t *testing.T) {
	m := "chemorc-image-file:"
	content, found, err := ParseImageFileOutput("Unable to find image locally\n" + m + "found\nshared:\n  a: 1\n")
	if err != nil || !found || content != "shared:\n  a: 1\n" {
		t.Errorf("found: %q %v %v", content, found, err)
	}
	if _, found, err := ParseImageFileOutput(m + "missing\n"); err != nil || found {
		t.Errorf("missing: %v %v", found, err)
	}
	if _, _, err := ParseImageFileOutput("exec format error"); err == nil {
		t.Error("output without the marker was accepted")
	}
}

// Removing the last key under a key removes the keys it leaves empty, but
// never the section itself.
func TestRevertLastKeyRemovesEmptyParents(t *testing.T) {
	image := mustDoc(t, "production:\n  :other: 1\n")
	doc := mustDoc(t, "production:\n  :other: 1\n  :a:\n    :b:\n      :c: 2\n    :keep: 3\n")
	segs, _ := keySegments("a.b.c")
	if _, err := revertYAMLKey(doc, image, segs, ""); err != nil {
		t.Fatal(err)
	}
	got, _ := renderYAMLDocument(doc)
	if want := "production:\n  :other: 1\n  :a:\n    :keep: 3\n"; got != want {
		t.Errorf("empty parent left behind:\n%s\nwant\n%s", got, want)
	}
	segs, _ = keySegments("a.keep")
	if _, err := revertYAMLKey(doc, image, segs, ""); err != nil {
		t.Fatal(err)
	}
	got, _ = renderYAMLDocument(doc)
	if want := "production:\n  :other: 1\n"; got != want {
		t.Errorf("after the last key:\n%s\nwant\n%s", got, want)
	}
	// the section stays, even when it is left empty
	only := mustDoc(t, "production:\n  :a:\n    :b: 1\n")
	segs, _ = keySegments("a.b")
	if _, err := revertYAMLKey(only, mustDoc(t, "production:\n  :x: 1\n"), segs, ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := renderYAMLDocument(only); !strings.HasPrefix(got, "production:") {
		t.Errorf("the section went:\n%s", got)
	}
}

func TestEnvFileWithWindowsLineEndings(t *testing.T) {
	raw := "SMTP_HOST=smtp.example.org\r\nSMTP_PORT=587 # port\r\n"
	values := envValues(raw)
	if values["SMTP_HOST"] != "smtp.example.org" || values["SMTP_PORT"] != "587" {
		t.Fatalf("values = %q", values)
	}
	out, err := setEnvValue(raw, "SMTP_HOST", "mail.example.org")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "SMTP_HOST=mail.example.org\r\n") {
		t.Errorf("the line ending was not kept: %q", out)
	}
}

// A key put back into a section that has none yet keeps the leading ":" the
// image's file gives its keys.
func TestRevertKeepsTheColonOfTheImagesKeys(t *testing.T) {
	image := mustDoc(t, "production:\n  :a:\n    :b: 1\n")
	doc := mustDoc(t, "production:\n")
	segs, _ := keySegments("a.b")
	if _, err := revertYAMLKey(doc, image, segs, ""); err != nil {
		t.Fatal(err)
	}
	got, _ := renderYAMLDocument(doc)
	if want := "production:\n  :a:\n    :b: 1\n"; got != want {
		t.Errorf("the colon was dropped:\n%s\nwant\n%s", got, want)
	}
}
