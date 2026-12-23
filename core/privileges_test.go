package core

import (
	"os"
	"regexp"
	"slices"
	"testing"

	"go.yaml.in/yaml/v3"
)

// payloadServices reads the services of payload/compose.yml.
func payloadServices(t *testing.T) map[string]struct {
	Image       string   `yaml:"image"`
	CapDrop     []string `yaml:"cap_drop"`
	SecurityOpt []string `yaml:"security_opt"`
} {
	t.Helper()
	raw, err := os.ReadFile("../payload/compose.yml")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Services map[string]struct {
			Image       string   `yaml:"image"`
			CapDrop     []string `yaml:"cap_drop"`
			SecurityOpt []string `yaml:"security_opt"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	return file.Services
}

// The minimal privilege sets are only valid for the images they were
// determined for: a new pin in payload/compose.yml needs a new determination.
func TestPrivilegeSetsMatchThePayload(t *testing.T) {
	services := payloadServices(t)
	sets := map[string]PrivilegeSet{}
	for _, set := range PrivilegeSets {
		if _, dup := sets[set.Service]; dup {
			t.Errorf("PrivilegeSets names %s twice", set.Service)
		}
		sets[set.Service] = set
	}
	for name, svc := range services {
		set, ok := sets[name]
		switch {
		case !ok:
			t.Errorf("payload/compose.yml has the service %s (%s), PrivilegeSets has none: re-run privilege determination (docs/development/eln-releases.md, \"Determining privileges\") and add its set", name, svc.Image)
		case set.Image != svc.Image:
			t.Errorf("payload/compose.yml pins %s to %s, but its privileges were determined for %s: re-run privilege determination (docs/development/eln-releases.md, \"Determining privileges\") and update PrivilegeSets", name, svc.Image, set.Image)
		}
	}
	for name := range sets {
		if _, ok := services[name]; !ok {
			t.Errorf("PrivilegeSets has %s, which payload/compose.yml no longer has: re-run privilege determination and remove it", name)
		}
	}
	digest := regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	for _, set := range PrivilegeSets {
		if !digest.MatchString(set.Digest) {
			t.Errorf("%s: digest %q is not a full sha256 digest", set.Service, set.Digest)
		}
		if len(set.CapAdd) > 0 && (set.Why == "" || set.Missing == "") {
			t.Errorf("%s adds %v: say why and what happens without them", set.Service, set.CapAdd)
		}
	}
}

// A service the block leaves out because compose.yml already drops its
// privileges must really drop them there.
func TestPrivilegeSetsInPayloadAreHardenedThere(t *testing.T) {
	services := payloadServices(t)
	for _, set := range PrivilegeSets {
		if !set.InPayload {
			continue
		}
		svc := services[set.Service]
		if !slices.Contains(svc.CapDrop, "ALL") || !slices.Contains(svc.SecurityOpt, "no-new-privileges:true") {
			t.Errorf("%s is marked InPayload, but payload/compose.yml gives it cap_drop %v and security_opt %v", set.Service, svc.CapDrop, svc.SecurityOpt)
		}
	}
}

// dbupgrade with every capability dropped exits 0 without doing its work:
// its set must never be empty or lose one of the five it needs.
func TestDBUpgradeKeepsItsPrivileges(t *testing.T) {
	for _, set := range PrivilegeSets {
		if set.Service != ServiceDBUpgrade {
			continue
		}
		for _, c := range []string{"CHOWN", "DAC_OVERRIDE", "FOWNER", "SETGID", "SETUID"} {
			if !slices.Contains(set.CapAdd, c) {
				t.Errorf("dbupgrade's set %v lacks %s: without it dbupgrade fails or silently skips its work", set.CapAdd, c)
			}
		}
		if set.InPayload {
			t.Error("dbupgrade must get its set from the block")
		}
		return
	}
	t.Error("PrivilegeSets has no dbupgrade entry")
}

// Root in eln and worker reads and changes files of the host user: what
// ./shared/pullin holds and the folders of data collectors. Without
// DAC_OVERRIDE both go wrong while the services look healthy.
func TestElnAndWorkerReachTheHostUsersFiles(t *testing.T) {
	found := 0
	for _, set := range PrivilegeSets {
		if set.Service != PrimaryService && set.Service != ServiceWorker {
			continue
		}
		found++
		if !slices.Contains(set.CapAdd, "DAC_OVERRIDE") {
			t.Errorf("%s's set %v lacks DAC_OVERRIDE", set.Service, set.CapAdd)
		}
	}
	if found != 2 {
		t.Errorf("PrivilegeSets has %d of eln and worker", found)
	}
}
