package config

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// converterImage is the converter.yml of an ELN image: a shared: block and a
// narrower list under production:.
func converterImage(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("testdata/converter-image-4.0.2.yml")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func converterSetup(t *testing.T) {
	t.Helper()
	coretest.SpectraConfigTestFixture(t, "alpha", "alpha-123", "")
	stubImage(t, map[string]string{"config/converter.yml": converterImage(t)})
}

func TestSetInChosenSection_ListUnderProduction(t *testing.T) {
	converterSetup(t)
	changed, err := SetStructuredConfigValue("alpha", "converter", "ext", "[.aif, .cif]", "production")
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	got := pulledIn(t, "alpha-123", "config/converter.yml")
	want := "production:\n  :ext:\n    - .aif\n    - .cif\ntest:\n  :url:\n"
	if !strings.Contains(got, want) {
		t.Errorf("production not set as wanted:\n%s", got)
	}
	// shared: is as the image has it, and the colons stay
	for _, keep := range []string{"  :url: http://converter:4000/\n", "  :timeout: 300\n", "    - .csv\n    - .jdx\n", "  :ext:\n"} {
		if !strings.Contains(got, keep) {
			t.Errorf("lost %q:\n%s", keep, got)
		}
	}
	// entries with a leading dot are strings, not something else
	secs, err := GetConfigSections("alpha", "converter")
	if err != nil {
		t.Fatal(err)
	}
	ext, _ := secs.Production["ext"].([]any)
	if len(ext) != 2 || ext[1] != ".cif" {
		t.Errorf("production ext = %#v", secs.Production["ext"])
	}
	if len(secs.Shared["ext"].([]any)) != 4 {
		t.Errorf("shared ext changed: %#v", secs.Shared["ext"])
	}
}

func TestSetInSharedAndAutomatic(t *testing.T) {
	converterSetup(t)
	if _, err := SetStructuredConfigValue("alpha", "converter", "timeout", "600", "shared"); err != nil {
		t.Fatal(err)
	}
	// without a section a key goes where the ELN reads it: url is under shared: only
	if _, err := SetStructuredConfigValue("alpha", "converter", "url", "http://conv:4000/", ""); err != nil {
		t.Fatal(err)
	}
	secs, err := GetConfigSections("alpha", "converter")
	if err != nil {
		t.Fatal(err)
	}
	if secs.Shared["timeout"] != 600 || secs.Shared["url"] != "http://conv:4000/" {
		t.Errorf("shared = %#v", secs.Shared)
	}
	if _, has := secs.Production["url"]; has {
		t.Errorf("production got the url: %#v", secs.Production)
	}
	if secs.Effective["ext"] == nil || len(secs.Effective["ext"].([]any)) != 2 {
		t.Errorf("effective ext = %#v (production's list replaces shared's)", secs.Effective["ext"])
	}
}

func TestSectionErrors(t *testing.T) {
	converterSetup(t)
	coretest.SpectraConfigTestFixture(t, "alpha", "alpha-123", "")
	stubImage(t, map[string]string{"config/converter.yml": converterImage(t), ".env": "A=1\n"})
	_, err := SetStructuredConfigValue("alpha", "converter", "timeout", "1", "development")
	if !errors.Is(err, ErrBadSection) || !strings.Contains(err.Error(), "shared") || !strings.Contains(err.Error(), "production") {
		t.Errorf("bad section: %v", err)
	}
	if _, err := DeleteStructuredConfigKey("alpha", "converter", "timeout", "test"); !errors.Is(err, ErrBadSection) {
		t.Errorf("delete bad section: %v", err)
	}
	if _, err := SetStructuredConfigValue("alpha", "env", "A", "2", "shared"); !errors.Is(err, ErrBadSection) {
		t.Errorf(".env with a section: %v", err)
	}
	if _, err := DeleteStructuredConfigKey("alpha", "env", "A", "production"); !errors.Is(err, ErrBadSection) {
		t.Errorf(".env delete with a section: %v", err)
	}
	if _, err := GetConfigSections("alpha", "env"); !errors.Is(err, ErrBadSection) {
		t.Errorf(".env sections: %v", err)
	}
	if recs := core.Conf.GetStringSlice(recordKey("alpha", "converter")); len(recs) != 0 {
		t.Errorf("a refused set was recorded: %v", recs)
	}
}

func TestDeleteInChosenSection(t *testing.T) {
	converterSetup(t)
	for _, sec := range []string{"shared", "production"} {
		if _, err := SetStructuredConfigValue("alpha", "converter", "ext", "[.x]", sec); err != nil {
			t.Fatal(err)
		}
	}
	changed, err := DeleteStructuredConfigKey("alpha", "converter", "ext", "production")
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	secs, _ := GetConfigSections("alpha", "converter")
	if len(secs.Production["ext"].([]any)) != 2 || secs.Production["ext"].([]any)[1] != ".brml" {
		t.Errorf("production not back to the image's list: %#v", secs.Production["ext"])
	}
	if got := secs.Shared["ext"].([]any); len(got) != 1 || got[0] != ".x" {
		t.Errorf("shared touched: %#v", got)
	}
	// the image's shared: has no `profile`-like key set by us: a key the image's
	// section lacks goes from that section only
	if _, err := SetStructuredConfigValue("alpha", "converter", "extra", "1", "production"); err != nil {
		t.Fatal(err)
	}
	if _, err := SetStructuredConfigValue("alpha", "converter", "extra", "2", "shared"); err != nil {
		t.Fatal(err)
	}
	if _, err := DeleteStructuredConfigKey("alpha", "converter", "extra", "shared"); err != nil {
		t.Fatal(err)
	}
	secs, _ = GetConfigSections("alpha", "converter")
	if _, has := secs.Shared["extra"]; has {
		t.Error("shared extra not removed")
	}
	if secs.Production["extra"] != 1 {
		t.Errorf("production extra = %v", secs.Production["extra"])
	}
}

func TestRecordsPerSection(t *testing.T) {
	converterSetup(t)
	set := func(sec, v string) {
		t.Helper()
		if _, err := SetStructuredConfigValue("alpha", "converter", "ext", v, sec); err != nil {
			t.Fatal(err)
		}
	}
	recs := func() string {
		return strings.Join(core.Conf.GetStringSlice(recordKey("alpha", "converter")), "|")
	}
	set("shared", "[.s1]")
	set("production", "[.p1]")
	if got := recs(); got != "shared:ext=[.s1]|production:ext=[.p1]" {
		t.Errorf("records = %q", got)
	}
	set("shared", "[.s2]")
	if got := recs(); got != "production:ext=[.p1]|shared:ext=[.s2]" {
		t.Errorf("a set in shared dropped production or kept the old shared: %q", got)
	}
	// an automatic set drops the key in every form
	set("", "[.a]")
	if got := recs(); got != "ext=[.a]" {
		t.Errorf("automatic set: %q", got)
	}
	set("shared", "[.s3]")
	set("production", "[.p3]")
	// the automatic record landed in production (it has the key): a delete in
	// production drops it and the production record; shared's stays
	core.Conf.Set(recordKey("alpha", "converter"), []string{"ext=[.a]", "shared:ext=[.s3]", "production:ext=[.p3]"})
	if _, err := DeleteStructuredConfigKey("alpha", "converter", "ext", "production"); err != nil {
		t.Fatal(err)
	}
	if got := recs(); got != "shared:ext=[.s3]" {
		t.Errorf("after delete in production: %q", got)
	}
	// a delete in shared keeps an automatic record that is not in shared
	core.Conf.Set(recordKey("alpha", "converter"), []string{"ext=[.a]", "shared:ext=[.s3]"})
	if _, err := DeleteStructuredConfigKey("alpha", "converter", "ext", "shared"); err != nil {
		t.Fatal(err)
	}
	if got := recs(); got != "ext=[.a]" {
		t.Errorf("after delete in shared: %q", got)
	}
	// an automatic delete drops every form
	core.Conf.Set(recordKey("alpha", "converter"), []string{"ext=[.a]", "shared:ext=[.s3]", "production:ext=[.p3]", "url=x"})
	if _, err := DeleteStructuredConfigKey("alpha", "converter", "ext", ""); err != nil {
		t.Fatal(err)
	}
	if got := recs(); got != "url=x" {
		t.Errorf("automatic delete: %q", got)
	}
}

func TestRecordFormatAndKeyThatLooksLikeASection(t *testing.T) {
	cases := []struct{ section, key, rec string }{
		{"", "ext", "ext=v"},
		{"shared", "ext", "shared:ext=v"},
		{"production", "a.b", "production:a.b=v"},
		{"", `shared:odd`, `shared\:odd=v`},
		{"", `production:odd`, `production\:odd=v`},
		{"shared", `shared:odd`, `shared:shared:odd=v`},
		{"", `a\=b`, `a\=b=v`},
	}
	for _, c := range cases {
		rec := formatRecord(c.section, c.key, "v")
		if rec != c.rec {
			t.Errorf("formatRecord(%q,%q) = %q, want %q", c.section, c.key, rec, c.rec)
		}
		sec, key, val := parseRecord(rec)
		if sec != c.section || key != c.key || val != "v" {
			t.Errorf("parseRecord(%q) = %q,%q,%q", rec, sec, key, val)
		}
	}
}

func TestRebuildAppliesSections(t *testing.T) {
	converterSetup(t)
	if _, err := SetStructuredConfigValue("alpha", "converter", "ext", "[.s]", "shared"); err != nil {
		t.Fatal(err)
	}
	if _, err := SetStructuredConfigValue("alpha", "converter", "ext", "[.p]", "production"); err != nil {
		t.Fatal(err)
	}
	// a newer image: another shared list, a new key, a longer production list
	stubImage(t, map[string]string{"config/converter.yml": "shared:\n  :url: http://converter:5000/\n  :ext:\n    - .new\nproduction:\n  :ext:\n    - .n1\n    - .n2\n"})
	rebuilt, err := RebuildPulledInConfigs("alpha", nil)
	if err != nil || len(rebuilt) != 1 {
		t.Fatalf("rebuilt=%v err=%v", rebuilt, err)
	}
	got := pulledIn(t, "alpha-123", "config/converter.yml")
	want := "shared:\n  :url: http://converter:5000/\n  :ext:\n    - .s\nproduction:\n  :ext:\n    - .p\n"
	if got != want {
		t.Errorf("rebuilt:\n%s\nwant:\n%s", got, want)
	}
}

func TestKeyNamedLikeASectionSurvivesRebuild(t *testing.T) {
	converterSetup(t)
	if _, err := SetStructuredConfigValue("alpha", "converter", "shared:odd", "1", ""); err != nil {
		t.Fatal(err)
	}
	stubImage(t, map[string]string{"config/converter.yml": converterImage(t)})
	if _, err := RebuildPulledInConfigs("alpha", nil); err != nil {
		t.Fatal(err)
	}
	secs, _ := GetConfigSections("alpha", "converter")
	if secs.Production["shared:odd"] != 1 {
		t.Errorf("sections = %#v", secs)
	}
}

func TestImageKeySections(t *testing.T) {
	converterSetup(t)
	k, err := ImageStructuredKeySections("alpha", "converter")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(k.Shared, ",") != "ext,profile,secret_key,timeout,url" || strings.Join(k.Production, ",") != "ext" || len(k.Keys) != 5 {
		t.Errorf("keys = %+v", k)
	}
}
