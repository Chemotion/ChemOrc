package core

import (
	"strings"
	"testing"
)

func TestInstanceStructAndGetters(t *testing.T) {
	// Mock global state
	origConf := Conf
	Conf = NewSafeViper()
	defer func() {
		Conf = origConf
	}()

	// Setup mock configurations
	Conf.Set(JoinKey(InstancesWord, "inst1", "name"), "inst1-name")
	Conf.Set(JoinKey(InstancesWord, "inst1", "accessAddress"), "http://localhost:4000")
	Conf.Set(JoinKey(InstancesWord, "inst1", "image"), "eln-image-3.1.2")
	Conf.Set(JoinKey(InstancesWord, "inst1", "port"), 4000)
	Conf.Set(JoinKey(InstancesWord, "inst1", "services", "ketchersvc"), map[string]any{"enabled": true})

	Conf.Set(JoinKey(InstancesWord, "inst2", "name"), "inst2-name")
	Conf.Set(JoinKey(InstancesWord, "inst2", "accessAddress"), "http://localhost:4001")
	Conf.Set(JoinKey(InstancesWord, "inst2", "image"), "eln-image-3.1.2")
	Conf.Set(JoinKey(InstancesWord, "inst2", "port"), 4001)

	// GetInstance
	inst1, err := GetInstance("inst1")
	if err != nil {
		t.Fatalf("Failed to GetInstance inst1: %v", err)
	}
	if inst1.Name != "inst1-name" || inst1.AccessAddress != "http://localhost:4000" || inst1.Port != 4000 {
		t.Errorf("Unexpected values for inst1: %+v", inst1)
	}
	if !inst1.Services["ketchersvc"].Enabled {
		t.Errorf("Expected ketchersvc to be enabled for inst1")
	}

	inst2, err := GetInstance("inst2")
	if err != nil {
		t.Fatalf("Failed to GetInstance inst2: %v", err)
	}
	if inst2.Name != "inst2-name" || inst2.AccessAddress != "http://localhost:4001" || inst2.Port != 4001 {
		t.Errorf("Unexpected values for inst2: %+v", inst2)
	}

	// GetInstances
	instances, err := GetInstances()
	if err != nil {
		t.Fatalf("Failed to GetInstances: %v", err)
	}
	if len(instances) != 2 {
		t.Errorf("Expected 2 instances, got %d", len(instances))
	}
	if instances["inst1"].Name != "inst1-name" || instances["inst2"].Name != "inst2-name" {
		t.Errorf("Unexpected instances map content: %+v", instances)
	}
}

// TestGetInstancesFromYAML guards the removal of the per-field viper fallbacks:
// UnmarshalKey must fully populate Instance from a file-read (YAML) config,
// including the camelCase accessAddress key.
func TestGetInstancesFromYAML(t *testing.T) {
	origConf := Conf
	Conf = NewSafeViper()
	defer func() {
		Conf = origConf
	}()

	Conf.SetConfigType("yaml")
	yamlDoc := `
instances:
  first:
    name: first-internal
    accessAddress: http://eln.example.org
    image: eln-image-3.1.2
    port: 4100
    services:
      ketchersvc:
        enabled: true
        image: complat/chemotion:ketchersvc-4.0.1
`
	if err := Conf.ReadConfig(strings.NewReader(yamlDoc)); err != nil {
		t.Fatalf("failed to read YAML config: %v", err)
	}

	instances, err := GetInstances()
	if err != nil {
		t.Fatalf("GetInstances failed: %v", err)
	}
	inst, ok := instances["first"]
	if !ok {
		t.Fatalf("instance 'first' missing: %+v", instances)
	}
	if inst.Name != "first-internal" || inst.AccessAddress != "http://eln.example.org" ||
		inst.Image != "eln-image-3.1.2" || inst.Port != 4100 || !inst.Services["ketchersvc"].Enabled {
		t.Errorf("unexpected instance values: %+v", inst)
	}

	single, err := GetInstance("first")
	if err != nil {
		t.Fatalf("GetInstance failed: %v", err)
	}
	if single.AccessAddress != "http://eln.example.org" {
		t.Errorf("GetInstance accessAddress not populated: %+v", single)
	}

	// empty config must yield an empty (non-nil) map
	Conf = NewSafeViper()
	empty, err := GetInstances()
	if err != nil {
		t.Fatalf("GetInstances on empty config failed: %v", err)
	}
	if empty == nil || len(empty) != 0 {
		t.Errorf("expected empty non-nil map, got %+v", empty)
	}
}
