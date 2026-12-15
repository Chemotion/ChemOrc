package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/engine/config"
)

func write(t *testing.T, root, name, text string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// a small ELN: each way of reading a variable, a comment, a folder that is
// not scanned, and a file that is not text
func madeUpELN(t *testing.T) string {
	root := t.TempDir()
	write(t, root, "config/initializers/mail.rb", "ENV['SMTP_ADDRESS']\nENV.fetch(\"SMTP_PORT\", 25)\n# ENV['COMMENTED_OUT']\n")
	write(t, root, "config/jobs.rb", "{ cron_variable: 'CRON_CONFIG_PC_CID' }\n")
	write(t, root, "app/javascript/x.js", "const d = process.env.SENTRY_FRONTEND_DSN;\n// process.env.NOT_READ\n")
	write(t, root, "lib/tasks/a.rake", "x = ENV['BRAND_NEW_VARIABLE']\ny = ENV['RAILS_ENV']\n")
	write(t, root, "spec/a_spec.rb", "ENV['ONLY_IN_THE_SPECS']\n")
	write(t, root, "app/blob.bin", "ENV['IN_A_BINARY']\x00")
	return root
}

func TestScanFindsTheWaysAVariableIsRead(t *testing.T) {
	found, err := scan(madeUpELN(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"SMTP_ADDRESS", "SMTP_PORT", "CRON_CONFIG_PC_CID", "SENTRY_FRONTEND_DSN", "BRAND_NEW_VARIABLE", "RAILS_ENV"} {
		if _, ok := found[want]; !ok {
			t.Errorf("%s not found in %v", want, found)
		}
	}
	for _, not := range []string{"COMMENTED_OUT", "NOT_READ", "ONLY_IN_THE_SPECS", "IN_A_BINARY"} {
		if _, ok := found[not]; ok {
			t.Errorf("%s found, but it is not read by the ELN", not)
		}
	}
	if !slices.Equal(found["BRAND_NEW_VARIABLE"], []string{filepath.Join("lib", "tasks", "a.rake")}) {
		t.Errorf("files of BRAND_NEW_VARIABLE = %v", found["BRAND_NEW_VARIABLE"])
	}
}

func TestCompareSortsWhatIsNewGoneAndIgnored(t *testing.T) {
	found, _ := scan(madeUpELN(t))
	r := compare(found)
	if !slices.Equal(r.New, []string{"BRAND_NEW_VARIABLE"}) {
		t.Errorf("new = %v", r.New)
	}
	if !slices.Contains(r.Gone, "SMTP_PASSWORD") || slices.Contains(r.Gone, "SMTP_PORT") {
		t.Errorf("gone = %v", r.Gone)
	}
	if !slices.ContainsFunc(r.Ignored, func(l string) bool { return strings.HasPrefix(l, "RAILS_ENV: ") }) {
		t.Errorf("ignored = %v", r.Ignored)
	}
	if !slices.ContainsFunc(r.Ignored, func(l string) bool { return strings.HasPrefix(l, "SENTRY_FRONTEND_DSN: ") }) {
		t.Errorf("a variable that does nothing is not listed as ignored: %v", r.Ignored)
	}
	var out bytes.Buffer
	r.print(&out, found)
	if !strings.Contains(out.String(), "BRAND_NEW_VARIABLE  (read in "+filepath.Join("lib", "tasks", "a.rake")) {
		t.Errorf("the report does not say where the new variable is read:\n%s", out.String())
	}
}

func TestScanRefusesAFolderThatIsNoELN(t *testing.T) {
	if _, err := scan(t.TempDir()); err == nil {
		t.Error("an empty folder was taken for an ELN checkout")
	}
}

// a variable is named by one list only
func TestNoVariableIsOnTwoLists(t *testing.T) {
	known := append(append(config.EnvCatalogueNames(), config.EnvManagedNames()...), config.EnvNoEffectNames()...)
	for name := range ignored {
		if slices.Contains(known, name) {
			t.Errorf("%s is on the ignore list and in the catalogue or one of its lists", name)
		}
	}
}
