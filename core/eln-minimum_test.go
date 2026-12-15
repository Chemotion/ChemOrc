package core

import (
	"errors"
	"strings"
	"testing"
)

// Nothing below ELN 4 is installed or managed.
func TestELNBelowMinimum(t *testing.T) {
	for version, want := range map[string]bool{
		"3.1.5":     true,
		"3.1.2":     true,
		"1.10.5":    true,
		"3.99":      true,
		"4.0.0":     false,
		"4.0.0-rc1": false, // a pre-release of the minimum counts as the minimum
		"4.0.2":     false,
		"5.0":       false,
		"unknown":   false, // can't tell: allowed
		"":          false,
		"latest":    false,
	} {
		if got := ELNBelowMinimum(version); got != want {
			t.Errorf("ELNBelowMinimum(%q) = %v, want %v", version, got, want)
		}
	}
}

// Every offered version is at least MinimumELNVersion.
func TestOfferedVersionsAreSupported(t *testing.T) {
	for _, version := range OrderVersions {
		if ELNBelowMinimum(version) {
			t.Errorf("OrderVersions offers %s, below MinimumELNVersion %s", version, MinimumELNVersion)
		}
		if ElnComposeURLs[version] == "" {
			t.Errorf("OrderVersions offers %s without a compose URL", version)
		}
	}
	for version := range ElnComposeURLs {
		if ELNBelowMinimum(version) {
			t.Errorf("ElnComposeURLs pins %s, below MinimumELNVersion %s", version, MinimumELNVersion)
		}
	}
}

// Unknown versions (custom tags) are allowed.
func TestRefuseImageBelowMinimumUnknownAllowed(t *testing.T) {
	for _, image := range []string{"registry.local:5000/chemotion", "my/eln:custom", "complat/chemotion:eln-4.0.2"} {
		if err := RefuseImageBelowMinimum(image, "use"); err != nil {
			t.Errorf("RefuseImageBelowMinimum(%q) = %v, want nil", image, err)
		}
	}
}

// The instances that must be upgraded, sorted; unknown versions aren't.
func TestInstancesBelowMinimumELN(t *testing.T) {
	coreTestFixture(t)
	for name, image := range map[string]string{
		"zeta":   "ptrxyz/chemotion:eln-1.10.5",
		"alpha":  "complat/chemotion:eln-3.1.5",
		"new":    "complat/chemotion:eln-4.0.2",
		"custom": "my/eln:custom",
	} {
		Conf.Set(JoinKey(InstancesWord, name, "name"), name+"-12345")
		Conf.Set(JoinKey(InstancesWord, name, "image"), image)
	}
	if got := InstancesBelowMinimumELN(); strings.Join(got, ",") != "alpha,zeta" {
		t.Errorf("InstancesBelowMinimumELN = %v, want [alpha zeta]", got)
	}
	if err := RefuseBelowMinimumELN("custom"); err != nil {
		t.Errorf("RefuseBelowMinimumELN(custom image) = %v, want nil", err)
	}
	if err := RefuseBelowMinimumELN("alpha"); !errors.Is(err, ErrELNBelowMinimum) || !strings.Contains(err.Error(), "ELN 3.1.5") {
		t.Errorf("RefuseBelowMinimumELN(alpha) = %v", err)
	}
}
