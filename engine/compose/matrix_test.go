package compose

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/chigopher/pathlib"
	"gopkg.in/yaml.v3"
)

// useRepoPayload makes the repository's payload/ the embedded files.
func useRepoPayload(t *testing.T) {
	t.Helper()
	orig := config.DefaultConfigsFS
	t.Cleanup(func() { config.DefaultConfigsFS = orig; resetMatrixCache() })
	config.DefaultConfigsFS = os.DirFS("../..")
	resetMatrixCache()
}

// stubMatrixDownload makes matrixDownload serve content (nil: fail) and
// counts its calls.
func stubMatrixDownload(t *testing.T, content []byte) *[]string {
	t.Helper()
	orig := matrixDownload
	t.Cleanup(func() { matrixDownload = orig; resetMatrixCache() })
	var urls []string
	matrixDownload = func(url, dest string) (pathlib.Path, error) {
		urls = append(urls, url)
		if content == nil {
			return pathlib.Path{}, errors.New("no network")
		}
		if err := os.WriteFile(dest, content, 0o600); err != nil {
			return pathlib.Path{}, err
		}
		return *pathlib.NewPath(dest), nil
	}
	return &urls
}

func payloadComposeImages(t *testing.T) map[string]string {
	t.Helper()
	raw, err := os.ReadFile("../../payload/compose.yml")
	if err != nil {
		t.Fatal(err)
	}
	var compose struct {
		Services map[string]struct {
			Image string `yaml:"image"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(raw, &compose); err != nil {
		t.Fatal(err)
	}
	images := map[string]string{}
	for name, s := range compose.Services {
		images[name] = s.Image
	}
	return images
}

// The row of payload/compose.yml's ELN release names exactly its services
// and images, with a digest each.
func TestMatrixAgreesWithThePayloadCompose(t *testing.T) {
	useRepoPayload(t)
	m, err := EmbeddedMatrix()
	if err != nil {
		t.Fatal(err)
	}
	images := payloadComposeImages(t)
	version := core.ElnVersionFromImage(images[core.PrimaryService])
	row, ok := m.Releases[version]
	if !ok {
		t.Fatalf("payload/matrix.yml has no row for ELN %s, the release of payload/compose.yml: update the matrix (go run ./tools/matrix)", version)
	}
	for service, image := range images {
		svc, ok := row.Services[service]
		switch {
		case !ok:
			t.Errorf("ELN %s: payload/compose.yml has the service %s, payload/matrix.yml doesn't: update the matrix", version, service)
		case svc.Image != image:
			t.Errorf("ELN %s, %s: payload/compose.yml pins %s, payload/matrix.yml says %s: update the matrix", version, service, image, svc.Image)
		case svc.Digest == "":
			t.Errorf("ELN %s, %s: no digest in payload/matrix.yml: update the matrix", version, service)
		}
	}
	for service := range row.Services {
		if _, ok := images[service]; !ok {
			t.Errorf("ELN %s: payload/matrix.yml has the service %s, payload/compose.yml doesn't: update the matrix", version, service)
		}
	}
	if version != core.LatestForThisCLIRelease {
		t.Errorf("payload/compose.yml is ELN %s, LatestForThisCLIRelease %s", version, core.LatestForThisCLIRelease)
	}
}

// Every image the privilege table names has the table's digest in the
// matrix, wherever the matrix lists it.
func TestMatrixAgreesWithPrivilegeSets(t *testing.T) {
	useRepoPayload(t)
	m, err := EmbeddedMatrix()
	if err != nil {
		t.Fatal(err)
	}
	digests := map[string]string{}
	for _, set := range core.PrivilegeSets {
		digests[set.Image] = set.Digest
	}
	check := func(where, image, digest string) {
		if want, ok := digests[image]; ok && digest != want {
			t.Errorf("%s: %s has digest %q in payload/matrix.yml, %q in core.PrivilegeSets: update the matrix (or the privilege table)", where, image, digest, want)
		}
	}
	for version, row := range m.Releases {
		for service, svc := range row.Services {
			check("ELN "+version+", "+service, svc.Image, svc.Digest)
			for _, alt := range svc.Alternatives {
				check("ELN "+version+", "+service+" (alternative)", alt.Image, alt.Digest)
			}
		}
	}
}

// What the matrix file must hold; each broken file is refused.
func TestParseMatrixRefuses(t *testing.T) {
	good := "schema: 1\nreleases:\n  \"4.0.2\":\n    services:\n      ketchersvc:\n        image: k:2\n        digest: \"\"\n        known_bad:\n          - {image: k:2, replacement: k:1, reason: broken}\n"
	if m, err := ParseMatrix([]byte(good)); err != nil {
		t.Fatalf("good file refused: %v", err)
	} else if svc := m.Releases["4.0.2"].Services["ketchersvc"]; !svc.Allows("k:1") || !svc.Allows("k:2") || svc.Allows("k:3") {
		t.Errorf("Allows wrong: %+v", svc)
	}
	for name, content := range map[string]string{
		"schema":      strings.Replace(good, "schema: 1", "schema: 2", 1),
		"version":     strings.Replace(good, `"4.0.2"`, "latest", 1),
		"image":       strings.Replace(good, "image: k:2\n", "image: \"\"\n", 1),
		"digest":      strings.Replace(good, `digest: ""`, "digest: sha256:abc", 1),
		"reason":      strings.Replace(good, "reason: broken", "reason: \"\"", 1),
		"bad replace": strings.Replace(good, "replacement: k:1", "replacement: k:2", 1),
		"empty":       "schema: 1\n",
	} {
		if _, err := ParseMatrix([]byte(content)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// Fetched like compose.yml: the latest release's or a given release's, the
// embedded copy when that fails.
func TestFetchMatrix(t *testing.T) {
	coretest.CoreTestFixture(t)
	useRepoPayload(t)
	buf, _ := coretest.CaptureLog(t)
	urls := stubMatrixDownload(t, nil)
	m, source, err := FetchMatrix("")
	if err != nil || source != "embedded" || m.Releases[core.LatestForThisCLIRelease].Services == nil {
		t.Fatalf("fallback: %v %s %v", m, source, err)
	}
	if (*urls)[0] != core.MatrixURL || !strings.Contains(buf.String(), `"choice":"embedded"`) {
		t.Errorf("urls %v log %s", *urls, buf.String())
	}

	fetched := []byte("schema: 1\nreleases:\n  \"9.9.9\":\n    services:\n      eln:\n        image: e:9\n")
	urls = stubMatrixDownload(t, fetched)
	m, source, err = FetchMatrix("3.0.1")
	if err != nil || source != MatrixReleaseURL("3.0.1") || m.Releases["9.9.9"].Services["eln"].Image != "e:9" {
		t.Fatalf("fetched: %v %s %v", m, source, err)
	}
	if !strings.HasSuffix((*urls)[0], "/releases/download/3.0.1/matrix.yml") {
		t.Errorf("url %v", *urls)
	}
	if entries, _ := os.ReadDir(core.WorkDir.String()); len(entries) != 0 {
		t.Errorf("left files behind: %v", entries)
	}

	stubMatrixDownload(t, []byte("schema: 7\n"))
	if _, source, _ = FetchMatrix(""); source != "embedded" {
		t.Errorf("an unreadable fetched matrix was used: %s", source)
	}
}

// A row comes from the embedded matrix; only an ELN release newer than all
// of its rows makes chemOrc fetch the latest release's, once per process.
func TestMatrixRow(t *testing.T) {
	coretest.CoreTestFixture(t)
	useRepoPayload(t)
	urls := stubMatrixDownload(t, []byte("schema: 1\nreleases:\n  \"9.9.9\":\n    services:\n      eln:\n        image: e:9\n"))
	if _, ok, source := matrixRow(core.LatestForThisCLIRelease); !ok || source != "embedded" {
		t.Errorf("embedded row: %v %s", ok, source)
	}
	if _, ok, _ := matrixRow("3.1.5"); ok || len(*urls) != 0 {
		t.Errorf("an old release fetched or found: %v", *urls)
	}
	for range 2 {
		if row, ok, source := matrixRow("9.9.9"); !ok || source != core.MatrixURL || row.Services["eln"].Image != "e:9" {
			t.Errorf("newer row: %v %s", ok, source)
		}
	}
	if _, ok, _ := matrixRow("9.9.8"); ok || len(*urls) != 1 {
		t.Errorf("fetched %d times", len(*urls))
	}
}

// The embedded matrix's releases come oldest first; every service of every
// row is one of the services chemOrc knows from payload/compose.yml.
func TestMatrixVersionsAndServices(t *testing.T) {
	useRepoPayload(t)
	m, err := EmbeddedMatrix()
	if err != nil {
		t.Fatal(err)
	}
	versions := m.Versions()
	if versions[0] != "4.0.1" || versions[len(versions)-1] != core.LatestForThisCLIRelease {
		t.Errorf("versions %v", versions)
	}
	images := payloadComposeImages(t)
	for version, row := range m.Releases {
		for service := range row.Services {
			if _, ok := images[service]; !ok {
				t.Errorf("ELN %s: unknown service %s", version, service)
			}
		}
	}
}
