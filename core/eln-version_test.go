package core

import "testing"

// One parser for the ELN version in an image reference: the part
// after the last "-" would give "rc1" for "eln-4.0.2-rc1", and cutting at the
// first "-" of the whole reference breaks on a registry or repository with a
// "-" in its name.
func TestElnVersionFromImage(t *testing.T) {
	for image, want := range map[string]string{
		"complat/chemotion:eln-4.0.2":                       "4.0.2",
		"complat/chemotion:eln-3.1.5":                       "3.1.5",
		"ptrxyz/chemotion:eln-1.10.5":                       "1.10.5",
		"complat/chemotion:eln-4.0.2-rc1":                   "4.0.2-rc1",
		"my-registry:5000/my-org/chemotion:eln-4.0.2":       "4.0.2",
		"registry.local:5000/chemotion":                     "",
		"complat/chemotion:eln-4.0.2@sha256:0123456789abcd": "4.0.2",
		"eln-test:4.0.1":                                    "4.0.1",
		"chemotion:4.0.2":                                   "4.0.2",
		"complat/chemotion":                                 "",
		"":                                                  "",
	} {
		if got := ElnVersionFromImage(image); got != want {
			t.Errorf("ElnVersionFromImage(%q) = %q, want %q", image, got, want)
		}
	}
}

// ImageTag is the tag of an image reference, and nothing else: a registry's
// port, a digest and a "-" in the repository name are not the tag.
func TestImageTag(t *testing.T) {
	for image, want := range map[string]string{
		"complat/chemotion:eln-4.0.2":                     "eln-4.0.2",
		"complat/chemotion:eln-4.0.2@sha256:0123456789ab": "eln-4.0.2",
		"my-registry:5000/org/img:1.2.3":                  "1.2.3",
		"my-registry:5000/org/img-1.2.3":                  "",
		"registry.local:5000/chemotion":                   "",
		" eln:4.0.1 ":                                     "4.0.1",
		"complat/chemotion@sha256:0123456789ab":           "",
		"":                                                "",
	} {
		if got := ImageTag(image); got != want {
			t.Errorf("ImageTag(%q) = %q, want %q", image, got, want)
		}
	}
}

func TestGetELNVersion(t *testing.T) {
	coreTestFixture(t)
	Conf.Set(JoinKey(InstancesWord, "a", "image"), "complat/chemotion:eln-4.0.2-rc1")
	if got := GetELNVersion("a"); got != "4.0.2-rc1" {
		t.Errorf("GetELNVersion = %q, want 4.0.2-rc1", got)
	}
	if got := GetELNVersion("missing"); got != "unknown" {
		t.Errorf("GetELNVersion(missing) = %q, want unknown", got)
	}
}
