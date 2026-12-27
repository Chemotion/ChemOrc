package config

import (
	"errors"
	"slices"
	"testing"

	"github.com/Chemotion/chemOrc/core/coretest"
)

// The keys the image's own file has are the ones a Reset can go back to;
// the dotted form is the one the editor shows and the API takes back.
func TestImageStructuredKeys(t *testing.T) {
	coretest.SpectraConfigTestFixture(t, "alpha", "alpha-123", "")
	stubImage(t, map[string]string{
		"config/spectra.yml": fixture(t, "spectra-image-4.0.2.yml"),
		".env":               "A=1\nB='two'\n",
	})

	image, err := ImageStructuredKeys("alpha", "spectra")
	keys := image.Keys
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"chemspectra.url", "nmriumwrapper.url"}; !slices.Equal(keys, want) {
		t.Errorf("spectra keys = %v, want %v", keys, want)
	}

	image, err = ImageStructuredKeys("alpha", "env")
	keys = image.Keys
	if err != nil || !slices.Equal(keys, []string{"A", "B"}) {
		t.Errorf("env keys = %v (%v)", keys, err)
	}
}

// A file the image doesn't have gives no keys (every key is the user's own);
// an image that can't be read is an error, not an empty answer.
func TestImageStructuredKeysMissingAndUnreadable(t *testing.T) {
	coretest.SpectraConfigTestFixture(t, "alpha", "alpha-123", "")
	stubImage(t, nil)
	image, err := ImageStructuredKeys("alpha", "spectra")
	keys := image.Keys
	if err != nil || len(keys) != 0 {
		t.Errorf("missing file: %v (%v)", keys, err)
	}
	if _, err := ImageStructuredKeys("alpha", "nosuchkind"); err == nil {
		t.Error("an unknown kind must be an error")
	}
	ImageFileReader = func(string, string) (string, bool, error) { return "", false, errors.New("no docker") }
	if _, err := ImageStructuredKeys("alpha", "spectra"); err == nil {
		t.Error("an unreadable image must be an error")
	}
}

// A dot inside a key part is written \. and a list is one key, as the
// editor flattens them.
func TestFlattenKeysEscapesDots(t *testing.T) {
	got := flattenKeys(map[string]any{"a.b": map[string]any{"c": 1}, "list": []any{1, 2}, "empty": map[string]any{}})
	if want := []string{`a\.b.c`, "list"}; !slices.Equal(got, want) {
		t.Errorf("keys = %v, want %v", got, want)
	}
}
