package compose

import (
	"os"
	"regexp"
	"sort"
	"sync"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/chigopher/pathlib"
	vercompare "github.com/hashicorp/go-version"
	"gopkg.in/yaml.v3"
)

// The service matrix (payload/matrix.yml): per ELN release chemOrc
// supports, which image may run as which service. Embedded, and published
// with each release like compose.yml; the embedded copy is the fallback of
// every fetch. See the file's head for its shape, and docs/developer-guide.md
// "The service matrix".

// Matrix is payload/matrix.yml.
type Matrix struct {
	Schema   int                      `yaml:"schema"`
	Releases map[string]MatrixRelease `yaml:"releases"`
}

// MatrixRelease is the row of one ELN release: its services.
type MatrixRelease struct {
	Services map[string]MatrixService `yaml:"services"`
}

// MatrixProduct is the product inside an image and its version.
type MatrixProduct struct {
	Name    string `yaml:"name"`
	Version string `yaml:"version"`
}

// MatrixImage is an image allowed for a service besides its default.
type MatrixImage struct {
	Image   string         `yaml:"image"`
	Digest  string         `yaml:"digest"`
	Product *MatrixProduct `yaml:"product,omitempty"`
}

// KnownBad is an image that must not run with a release, what runs
// instead, and why.
type KnownBad struct {
	Image       string `yaml:"image"`
	Replacement string `yaml:"replacement"`
	Reason      string `yaml:"reason"`
}

// MatrixService is one service of a release: the image of the release's
// compose.yml, its digest and product, the alternatives and the known-bad
// images.
type MatrixService struct {
	Image        string         `yaml:"image"`
	Digest       string         `yaml:"digest"`
	Product      *MatrixProduct `yaml:"product,omitempty"`
	Alternatives []MatrixImage  `yaml:"alternatives"`
	KnownBad     []KnownBad     `yaml:"known_bad"`
}

// MatrixSchema is the schema of payload/matrix.yml this chemOrc reads.
const MatrixSchema = 1

var digestPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// ParseMatrix reads and checks a matrix file: its schema, an image for
// every service, digests of the right form, a replacement and a reason for
// every known-bad image, and no replacement that is itself known bad.
func ParseMatrix(content []byte) (*Matrix, error) {
	var m Matrix
	if err := yaml.Unmarshal(content, &m); err != nil {
		return nil, core.ToError("unreadable %s: %w", core.MatrixFilename, err)
	}
	if m.Schema != MatrixSchema {
		return nil, core.ToError("%s has schema %d; this %s reads schema %d", core.MatrixFilename, m.Schema, core.NameCLI, MatrixSchema)
	}
	if len(m.Releases) == 0 {
		return nil, core.ToError("%s names no ELN release", core.MatrixFilename)
	}
	for version, row := range m.Releases {
		if _, err := vercompare.NewVersion(version); err != nil {
			return nil, core.ToError("%s: %q is not an ELN version", core.MatrixFilename, version)
		}
		for name, svc := range row.Services {
			where := core.ToSprintf("%s, ELN %s, %s", core.MatrixFilename, version, name)
			if svc.Image == "" {
				return nil, core.ToError("%s: no image", where)
			}
			for _, d := range append([]string{svc.Digest}, alternativeDigests(svc)...) {
				if d != "" && !digestPattern.MatchString(d) {
					return nil, core.ToError("%s: %q is not a sha256 digest", where, d)
				}
			}
			for _, bad := range svc.KnownBad {
				if bad.Image == "" || bad.Replacement == "" || bad.Reason == "" {
					return nil, core.ToError("%s: a known-bad entry needs image, replacement and reason", where)
				}
				if _, isBad := svc.KnownBadFor(bad.Replacement); isBad {
					return nil, core.ToError("%s: the replacement %s is itself known bad", where, bad.Replacement)
				}
			}
		}
	}
	return &m, nil
}

func alternativeDigests(svc MatrixService) []string {
	var digests []string
	for _, alt := range svc.Alternatives {
		digests = append(digests, alt.Digest)
	}
	return digests
}

// KnownBadFor is the known-bad entry of image, if it has one.
func (s MatrixService) KnownBadFor(image string) (KnownBad, bool) {
	for _, bad := range s.KnownBad {
		if bad.Image == image {
			return bad, true
		}
	}
	return KnownBad{}, false
}

// Allows says whether image may run as this service: the default, an
// alternative or the replacement of a known-bad image.
func (s MatrixService) Allows(image string) bool {
	if image == s.Image {
		return true
	}
	for _, alt := range s.Alternatives {
		if alt.Image == image {
			return true
		}
	}
	for _, bad := range s.KnownBad {
		if bad.Replacement == image {
			return true
		}
	}
	return false
}

// Versions are the ELN releases of the matrix, oldest first.
func (m *Matrix) Versions() []string {
	versions := make([]string, 0, len(m.Releases))
	for v := range m.Releases {
		versions = append(versions, v)
	}
	sort.Slice(versions, func(i, j int) bool {
		a, _ := vercompare.NewVersion(versions[i])
		b, _ := vercompare.NewVersion(versions[j])
		return a.LessThan(b)
	})
	return versions
}

// EmbeddedMatrix is the matrix built into this chemOrc.
func EmbeddedMatrix() (*Matrix, error) {
	content, err := config.GetEmbeddedFile(core.MatrixPayloadPath)
	if err != nil {
		return nil, core.ToError("the embedded %s can't be read: %w", core.MatrixFilename, err)
	}
	return ParseMatrix(content)
}

// MatrixReleaseURL is where the release tag publishes its matrix.
func MatrixReleaseURL(tag string) string {
	return core.MatrixReleaseURLPrefix + tag + "/" + core.MatrixFilename
}

// matrixDownload fetches a matrix file (core.DownloadFile, which
// refuses on an air-gapped installation). Tests never download: they stub
// it.
var matrixDownload = func(url, dest string) (pathlib.Path, error) {
	if testing.Testing() {
		return pathlib.Path{}, core.ToError("tests don't download %s; stub matrixDownload", url)
	}
	return core.DownloadFile(url, dest)
}

// FetchMatrix fetches the matrix the way compose.yml is fetched: the copy
// of the release tag, or of the latest release when tag is "". Anything
// that fails (no network, air-gapped, an unreadable file) falls back to the
// embedded copy. source says which was used: the URL or "embedded". Every
// outcome is a decision line.
func FetchMatrix(tag string) (m *Matrix, source string, err error) {
	url := core.MatrixURL
	if tag != "" {
		url = MatrixReleaseURL(tag)
	}
	dest := core.WorkDir.Join(core.ToSprintf("%s.%s", core.GetNewUniqueID(), core.MatrixFilename)).String()
	file, errFetch := matrixDownload(url, dest)
	if errFetch == nil {
		content, errRead := os.ReadFile(file.String())
		_ = os.Remove(file.String())
		if errRead == nil {
			if m, errFetch = ParseMatrix(content); errFetch == nil {
				core.LogDecision("", "service matrix").Str("choice", "fetched").Str("url", url).Strs("eln_versions", m.Versions()).
					Msgf("Using the service matrix of %s", url)
				return m, url, nil
			}
		} else {
			errFetch = errRead
		}
	}
	_ = os.Remove(dest)
	m, err = EmbeddedMatrix()
	if err != nil {
		return nil, "", err
	}
	core.LogDecision("", "service matrix").Str("choice", "embedded").Str("url", url).Str("reason", errFetch.Error()).
		Msgf("Using the embedded service matrix: %s could not be used", url)
	return m, "embedded", nil
}

// The matrix rows this process uses (matrixRow): the embedded matrix, and
// the latest release's, fetched at most once, when the embedded one lacks a
// newer ELN release.
var (
	matrixMu      sync.Mutex
	matrixLatest  *Matrix
	matrixFetched bool
)

// resetMatrixCache forgets the latest release's matrix (tests).
func resetMatrixCache() {
	matrixMu.Lock()
	defer matrixMu.Unlock()
	matrixLatest, matrixFetched = nil, false
}

// matrixRow is the row of ELN version elnVersion: the embedded matrix's;
// for a version newer than every embedded row (an instance made from a
// later release's compose.yml), the latest release's matrix, fetched once
// per process. ok is false when there is no row: then only the images of
// compose.yml run, and nothing can be pinned. source names where the row
// came from.
func matrixRow(elnVersion string) (row MatrixRelease, ok bool, source string) {
	embedded, err := EmbeddedMatrix()
	if err != nil {
		core.LogDebugErr(err, "No embedded service matrix")
		return MatrixRelease{}, false, "none"
	}
	if row, ok := embedded.Releases[elnVersion]; ok {
		return row, true, "embedded"
	}
	want, errVersion := vercompare.NewVersion(elnVersion)
	versions := embedded.Versions()
	newest, _ := vercompare.NewVersion(versions[len(versions)-1])
	if errVersion != nil || !want.GreaterThan(newest) {
		return MatrixRelease{}, false, "none"
	}
	matrixMu.Lock()
	defer matrixMu.Unlock()
	if !matrixFetched {
		matrixFetched = true
		if latest, source, errFetch := FetchMatrix(""); errFetch == nil && source != "embedded" {
			matrixLatest = latest
		}
	}
	if matrixLatest != nil {
		if row, ok := matrixLatest.Releases[elnVersion]; ok {
			return row, true, core.MatrixURL
		}
	}
	return MatrixRelease{}, false, "none"
}

// MatrixImages are the images the matrix row of ELN version elnVersion
// names (each service's default and its alternatives); nil without a row.
// Image cleanup keeps them for an instance of that version.
func MatrixImages(elnVersion string) (images []string) {
	row, ok, _ := matrixRow(elnVersion)
	if !ok {
		return nil
	}
	for _, svc := range row.Services {
		images = append(images, svc.Image)
		for _, alt := range svc.Alternatives {
			images = append(images, alt.Image)
		}
	}
	sort.Strings(images)
	return images
}

// PreviousMatrixVersion is the newest ELN release of the embedded matrix
// older than elnVersion; "" when there is none.
func PreviousMatrixVersion(elnVersion string) string {
	embedded, err := EmbeddedMatrix()
	if err != nil {
		return ""
	}
	want, err := vercompare.NewVersion(elnVersion)
	if err != nil {
		return ""
	}
	previous := ""
	for _, v := range embedded.Versions() { // oldest first
		if version, err := vercompare.NewVersion(v); err == nil && version.LessThan(want) {
			previous = v
		}
	}
	return previous
}
