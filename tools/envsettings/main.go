// Command envsettings compares the environment variables an ELN release reads
// with the catalogue of the settings chemOrc offers for the instance's .env
// (engine/config/env-settings.go). Developer-only: chemOrc itself never reads
// the ELN repository; run it for each ELN release.
//
//	go run ./tools/envsettings -eln <checkout of chemotion_ELN>
//
// It reads the checkout's app, config and lib folders (not spec, not
// .github) for ENV['X'], ENV["X"], ENV.fetch('X'), process.env.X and
// cron_variable: 'X' (lines that are comments are skipped), and prints
//   - new in the ELN: read by the ELN, known to neither the catalogue, nor
//     the lists of variables chemOrc sets or that do nothing, nor the ignore
//     list below. Decide for each: a setting for the catalogue, or an entry
//     of the ignore list with its reason;
//   - gone from the ELN: named by one of those lists, but not read any more;
//   - known and ignored: read, and deliberately not a setting.
//
// The exit code is 1 when something is new or gone, so a release is not
// made with a catalogue that no longer describes the ELN.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/Chemotion/chemOrc/engine/config"
)

// scanned are the folders of the checkout that hold what the ELN runs.
var scanned = []string{"app", "config", "lib"}

// ignored are variables the ELN reads that are not settings of an instance,
// each with the reason.
var ignored = map[string]string{
	"RAILS_ENV":                   "which environment Rails runs in; an instance runs production",
	"NODE_ENV":                    "chosen when the ELN's image is built",
	"PORT":                        "the web server's port inside its container; not offered",
	"RAILS_MAX_THREADS":           "the web server's number of threads; not offered",
	"RAILS_LOG_TO_STDOUT":         "where the ELN writes its log; not offered",
	"REDIS_URL":                   "where the ELN's live-update channel finds Redis; not offered",
	"BUNDLE_GEMFILE":              "set by Ruby's tooling at start",
	"VERSION_ASSETS":              "set by the ELN itself from the files it was built with",
	"PG_CARTRIDGE":                "the chemistry extension of the database, which has to match the database image chemOrc pins",
	"PG_CARTRIDGE_VERSION":        "the chemistry extension of the database, which has to match the database image chemOrc pins",
	"CRON_CONFIG_CHEMREPO_ID":     "a job for the Chemotion repository, off by default; not for an ELN of an institute",
	"APPLICATION_URL":             "only the address shown on the ELN's API documentation page",
	"ONLY_OFFICE_SECRET_KEY_BASE": "for an OnlyOffice server, which chemOrc does not set up",
	"WORKSHOP_GUIDE_REPO":         "read by a command the image's builder runs, not by a running ELN",
	"WORKSHOP_GUIDE_BRANCH":       "read by a command the image's builder runs, not by a running ELN",
	"NODE_MODULES_PATH":           "a hack of the developers' Docker setup",
	"ANNOTATERB_SKIP_ON_DB_TASKS": "for developers of the ELN",
}

var patterns = []*regexp.Regexp{
	regexp.MustCompile(`\bENV\s*\[\s*['"]([A-Z][A-Z0-9_]*)['"]`),
	regexp.MustCompile(`\bENV\.(?:fetch|key\?)\(\s*['"]([A-Z][A-Z0-9_]*)['"]`),
	regexp.MustCompile(`\bprocess\.env\.([A-Z][A-Z0-9_]*)`),
	regexp.MustCompile(`\bcron_variable:\s*['"]([A-Z][A-Z0-9_]*)['"]`),
}

// maxFile is the largest file that is read; larger ones are not source.
const maxFile = 2 << 20

// scan returns the variables the checkout reads, with the files that read
// them (relative to the checkout).
func scan(root string) (map[string][]string, error) {
	found := map[string][]string{}
	for _, dir := range scanned {
		base := filepath.Join(root, dir)
		if _, err := os.Stat(base); err != nil {
			return nil, fmt.Errorf("%s is not a checkout of the ELN: %w", root, err)
		}
		err := filepath.WalkDir(base, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == "node_modules" || d.Name() == ".git" {
					return filepath.SkipDir
				}
				return nil
			}
			if info, err := d.Info(); err != nil || info.Size() > maxFile || !info.Mode().IsRegular() {
				return nil
			}
			rel, _ := filepath.Rel(root, path)
			return scanFile(path, rel, found)
		})
		if err != nil {
			return nil, err
		}
	}
	return found, nil
}

func scanFile(path, rel string, found map[string][]string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	reader := bufio.NewReaderSize(f, 1<<16)
	for {
		line, err := reader.ReadString('\n')
		if strings.IndexByte(line, 0) >= 0 {
			return nil // not text
		}
		if trimmed := strings.TrimSpace(line); !strings.HasPrefix(trimmed, "#") && !strings.HasPrefix(trimmed, "//") {
			for _, p := range patterns {
				for _, m := range p.FindAllStringSubmatch(line, -1) {
					if !slices.Contains(found[m[1]], rel) {
						found[m[1]] = append(found[m[1]], rel)
					}
				}
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// report is what the comparison finds.
type report struct {
	New     []string // read, known nowhere
	Gone    []string // known, not read
	Ignored []string // read, deliberately not a setting: "NAME: reason"
	Known   int      // read and in the catalogue
}

// compare sets what the ELN reads against what chemOrc knows.
func compare(found map[string][]string) report {
	var r report
	catalogue := config.EnvCatalogueNames()
	// reasons by name for the variables that are read and not settings
	reasons := map[string]string{}
	for _, n := range config.EnvManagedNames() {
		reasons[n] = "chemOrc sets it for the containers"
	}
	for _, n := range config.EnvNoEffectNames() {
		reasons[n] = "does nothing in this ELN"
	}
	for n, why := range ignored {
		reasons[n] = why
	}
	for name := range found {
		switch {
		case slices.Contains(catalogue, name):
			r.Known++
		case reasons[name] != "":
			r.Ignored = append(r.Ignored, name+": "+reasons[name])
		default:
			r.New = append(r.New, name)
		}
	}
	for _, name := range catalogue {
		if _, ok := found[name]; !ok {
			r.Gone = append(r.Gone, name)
		}
	}
	for name := range reasons {
		if _, ok := found[name]; !ok {
			r.Gone = append(r.Gone, name)
		}
	}
	sort.Strings(r.New)
	sort.Strings(r.Gone)
	sort.Strings(r.Ignored)
	return r
}

// print writes the report; where says which files read a new variable.
func (r report) print(w io.Writer, found map[string][]string) {
	section := func(title string, lines []string) {
		fmt.Fprintf(w, "%s (%d)\n", title, len(lines))
		for _, l := range lines {
			fmt.Fprintf(w, "  %s\n", l)
		}
	}
	var fresh []string
	for _, n := range r.New {
		fresh = append(fresh, n+"  (read in "+strings.Join(found[n], ", ")+")")
	}
	section("New in the ELN: a setting for the catalogue, or an entry of the ignore list with its reason", fresh)
	section("Gone from the ELN: take it out of the catalogue or the lists", r.Gone)
	section("Known and ignored", r.Ignored)
	fmt.Fprintf(w, "Settings of the catalogue the ELN reads: %d\n", r.Known)
}

func main() {
	eln := flag.String("eln", "", "checkout of the ELN repository (chemotion_ELN)")
	flag.Parse()
	if *eln == "" {
		fmt.Fprintln(os.Stderr, "usage: go run ./tools/envsettings -eln <checkout of chemotion_ELN>")
		os.Exit(2)
	}
	found, err := scan(*eln)
	if err != nil {
		fmt.Fprintln(os.Stderr, "envsettings:", err)
		os.Exit(2)
	}
	r := compare(found)
	r.print(os.Stdout, found)
	if len(r.New) > 0 || len(r.Gone) > 0 {
		os.Exit(1)
	}
}
