// Command matrix drafts a row of payload/matrix.yml for an ELN release, for
// a developer to review and paste. Developer-only: chemOrc itself never
// reads the ELN repository.
//
// AI AGENTS AND DEVELOPERS BUILDING OR UPDATING THE MATRIX: before you add a
// row (a new ELN release) or an image (a new service version), check the
// environment variables each service needs (required, renamed, removed,
// new) in its repositories at that version: the ELN repo at the tag,
// chem-spectra-app, chemotion-converter-app, chemotion-ketchersvc,
// indigo-service and the bakery. Compare them with what chemOrc writes: the
// compose.orc.yml generator (engine/compose/services.go),
// payload/compose.yml's environment, and the config and .env handling
// (engine/config). If they differ, STOP and show the developer the
// differences. Do not draft the row silently.
//
//	go run ./tools/matrix -tag v4.0.2 [-compose path-or-url] [-env-reviewed]
//
// It reads
//   - the release's compose.yml (-compose; default payload/compose.yml):
//     each service's image;
//   - the ELN repository's .service-dependencies at -tag: the product
//     version inside spectra, converter and indigo_service;
//   - `docker image inspect` of each image (already pulled): its digest.
//
// and prints the row on stdout. Before that it compares the environment
// variable names of each service in the release's compose.yml with
// payload/compose.yml and with what chemOrc's generator sets; when they
// differ it prints the differences and stops (exit 3) until it is run again
// with -env-reviewed. The checklist above is printed every time.
// docs/development/eln-releases.md, "The service matrix", has the release step.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// eln is the ELN repository; serviceDependencies its file of product pins.
const (
	elnRawPrefix        = "https://raw.githubusercontent.com/ComPlat/chemotion_ELN/"
	serviceDependencies = ".service-dependencies"
)

// products maps a key of .service-dependencies to the service of
// compose.yml whose image holds it.
var products = map[string]string{
	"SPECTRA":    "spectra",
	"CONVERTER":  "converter",
	"IMG_INDIGO": "indigo_service",
}

// generatorEnv are the variables chemOrc's compose.orc.yml generator sets,
// per service (engine/compose/services.go).
var generatorEnv = map[string][]string{
	"eln":       {"PUBLIC_URL", "SECRET_KEY_BASE", "OTP_SECRET_KEY"},
	"worker":    {"PUBLIC_URL", "SECRET_KEY_BASE", "OTP_SECRET_KEY"},
	"converter": {"SECRET_KEY"},
}

const checklist = `Checklist (AI agents and developers building this matrix):
  1. For every service, check the environment variables it needs (required, renamed, removed,
     new) in its repositories at this version: the ELN repo at the tag, chem-spectra-app,
     chemotion-converter-app, chemotion-ketchersvc, indigo-service and the bakery.
  2. Compare them with what chemOrc writes: the compose.orc.yml generator
     (engine/compose/services.go), payload/compose.yml's environment, and the config
     and .env handling (engine/config).
  3. If they differ, STOP and show the developer the differences; do not draft the row silently.
  4. Review the drafted row (digests, products) before pasting it into payload/matrix.yml.`

type composeFile struct {
	Services map[string]struct {
		Image       string    `yaml:"image"`
		Environment yaml.Node `yaml:"environment"`
	} `yaml:"services"`
}

type product struct {
	Name    string `yaml:"name"`
	Version string `yaml:"version"`
}

type service struct {
	Image        string   `yaml:"image"`
	Digest       string   `yaml:"digest"`
	Product      *product `yaml:"product,omitempty"`
	Alternatives []any    `yaml:"alternatives"`
	KnownBad     []any    `yaml:"known_bad"`
}

func main() {
	tag := flag.String("tag", "", "the ELN release tag, e.g. v4.0.2")
	composeSource := flag.String("compose", "payload/compose.yml", "the release's compose.yml: a path or URL")
	payload := flag.String("payload", "payload/compose.yml", "chemOrc's payload/compose.yml, to compare the environment with")
	reviewed := flag.Bool("env-reviewed", false, "the environment differences were reviewed with the developer")
	flag.Parse()
	if *tag == "" {
		fmt.Fprintln(os.Stderr, "-tag is required")
		os.Exit(2)
	}
	fmt.Fprintln(os.Stderr, checklist)

	if *composeSource == *payload {
		fmt.Fprintf(os.Stderr, "note: without -compose the release's file is taken to be %s itself: only what chemOrc writes besides it is compared. Give the release's own compose.yml to compare the two files.\n", *payload)
	}
	release, err := readCompose(*composeSource)
	check(err, "the release's compose.yml")
	ours, err := readCompose(*payload)
	check(err, "payload/compose.yml")
	if diffs := envDifferences(release, ours); len(diffs) > 0 {
		fmt.Fprintln(os.Stderr, "\nThe environment of the release differs from what chemOrc writes:")
		for _, d := range diffs {
			fmt.Fprintln(os.Stderr, "  - "+d)
		}
		if !*reviewed {
			fmt.Fprintln(os.Stderr, "STOP: show these differences to the developer, align chemOrc, then run again with -env-reviewed.")
			os.Exit(3)
		}
		fmt.Fprintln(os.Stderr, "(-env-reviewed: drafting anyway)")
	}

	pins, err := fetchServiceDependencies(*tag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: no product versions: %v\n", err)
	}
	names := make([]string, 0, len(release.Services))
	for name := range release.Services {
		names = append(names, name)
	}
	slices.Sort(names)
	row := map[string]service{}
	for _, name := range names {
		image := release.Services[name].Image
		s := service{Image: image, Digest: digestOf(image), Alternatives: []any{}, KnownBad: []any{}}
		for key, svc := range products {
			if svc == name && pins[key] != nil {
				s.Product = pins[key]
			}
		}
		row[name] = s
	}
	version := strings.TrimPrefix(*tag, "v")
	out, err := yaml.Marshal(map[string]any{version: map[string]any{"services": row}})
	check(err, "the row")
	fmt.Printf("# drafted %s by tools/matrix for ELN %s: review before pasting under releases:\n%s", time.Now().Format("2006-01-02"), version, out)
}

func check(err error, what string) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", what, err)
		os.Exit(1)
	}
}

func readCompose(source string) (*composeFile, error) {
	var raw []byte
	var err error
	if strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://") {
		raw, err = fetch(source)
	} else {
		raw, err = os.ReadFile(source)
	}
	if err != nil {
		return nil, err
	}
	var c composeFile
	return &c, yaml.Unmarshal(raw, &c)
}

func fetch(url string) ([]byte, error) {
	client := http.Client{Timeout: 30 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	return io.ReadAll(resp.Body)
}

// envNames are the variable names of an environment list or map.
func envNames(node yaml.Node) []string {
	var names []string
	switch node.Kind {
	case yaml.SequenceNode:
		for _, item := range node.Content {
			name, _, _ := strings.Cut(item.Value, "=")
			names = append(names, name)
		}
	case yaml.MappingNode:
		for i := 0; i < len(node.Content); i += 2 {
			names = append(names, node.Content[i].Value)
		}
	}
	return names
}

// envDifferences compares, per service, the variable names of the
// release's compose.yml with payload/compose.yml's and the generator's.
func envDifferences(release, ours *composeFile) []string {
	var diffs []string
	names := map[string]bool{}
	for n := range release.Services {
		names[n] = true
	}
	for n := range ours.Services {
		names[n] = true
	}
	sorted := make([]string, 0, len(names))
	for n := range names {
		sorted = append(sorted, n)
	}
	slices.Sort(sorted)
	for _, name := range sorted {
		r, inRelease := release.Services[name]
		o, inOurs := ours.Services[name]
		switch {
		case !inRelease:
			diffs = append(diffs, fmt.Sprintf("%s: in payload/compose.yml, not in the release", name))
			continue
		case !inOurs:
			diffs = append(diffs, fmt.Sprintf("%s: new in the release (environment: %v)", name, envNames(r.Environment)))
			continue
		}
		have := append(envNames(o.Environment), generatorEnv[name]...)
		want := envNames(r.Environment)
		for _, v := range want {
			if !slices.Contains(have, v) {
				diffs = append(diffs, fmt.Sprintf("%s: %s is set by the release, not by chemOrc", name, v))
			}
		}
		for _, v := range envNames(o.Environment) {
			if !slices.Contains(want, v) {
				diffs = append(diffs, fmt.Sprintf("%s: %s is set by payload/compose.yml, not by the release", name, v))
			}
		}
	}
	return diffs
}

// fetchServiceDependencies reads the product pins of .service-dependencies
// at the tag (`KEY=owner/repo@version`, or an image for IMG_ keys).
func fetchServiceDependencies(tag string) (map[string]*product, error) {
	raw, err := fetch(elnRawPrefix + tag + "/" + serviceDependencies)
	if err != nil {
		return nil, err
	}
	pins := map[string]*product{}
	scanner := bufio.NewScanner(strings.NewReader(string(raw)))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		key, value, ok := strings.Cut(line, "=")
		if !ok || strings.HasPrefix(line, "#") {
			continue
		}
		if _, wanted := products[key]; !wanted {
			continue
		}
		if repo, version, isRepo := strings.Cut(value, "@"); isRepo {
			pins[key] = &product{Name: repo[strings.LastIndex(repo, "/")+1:], Version: strings.TrimPrefix(version, "v")}
		} else if image, version, isImage := cutImageTag(value); isImage {
			pins[key] = &product{Name: image[strings.LastIndex(image, "/")+1:], Version: version}
		}
	}
	return pins, scanner.Err()
}

// cutImageTag splits an image reference at its tag: the colon after the last
// slash, so a registry's port (registry.example.org:5000/app:1.0) is no tag.
func cutImageTag(ref string) (image, tag string, ok bool) {
	i := strings.LastIndex(ref, ":")
	if i < 0 || i < strings.LastIndex(ref, "/") {
		return ref, "", false
	}
	return ref[:i], ref[i+1:], true
}

// digestOf is the image's sha256 digest on this host, "" when it isn't
// here (pull it first).
func digestOf(image string) string {
	out, err := exec.Command("docker", "image", "inspect", "--format", "{{range .RepoDigests}}{{println .}}{{end}}", "--", image).Output()
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: %s is not on this host; its digest is left empty\n", image)
		return ""
	}
	for line := range strings.SplitSeq(string(out), "\n") {
		if _, digest, ok := strings.Cut(strings.TrimSpace(line), "@"); ok {
			return digest
		}
	}
	return ""
}
