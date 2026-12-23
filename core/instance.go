package core

import (
	"sync"
)

// Instance represents the structured configuration of a Chemotion ELN instance.
type Instance struct {
	Name            string                  `mapstructure:"name"`
	AccessAddress   string                  `mapstructure:"accessAddress"`
	Image           string                  `mapstructure:"image"`
	Port            uint64                  `mapstructure:"port"`
	Services        map[string]ServiceModel `mapstructure:"services"`
	ShibbolethAppID string                  `mapstructure:"shibboleth_app_id"`
	// ShibbolethRegistration: nil while the instance isn't registered at an IdP.
	ShibbolethRegistration *ShibbolethRegistration `mapstructure:"shibboleth_registration,omitempty"`
	// ShibbolethEnabled: the ELN's Shibboleth sign-in was switched on by chemOrc.
	ShibbolethEnabled bool `mapstructure:"shibboleth_enabled"`
	// Networks is NetworksShared ("" too) or NetworksPerLink
	// (InstanceNetworks reads it).
	Networks string `mapstructure:"networks"`
	// Privileges is PrivilegesMinimal or PrivilegesStandard ("" when not
	// recorded; InstancePrivileges reads it).
	Privileges string `mapstructure:"privileges"`
	// Config holds the structured content of optional ELN config files
	// (shared/pullin/config/*.yml, .env), keyed by kind: "spectra",
	// "ketcher_service", "indigo_service", "sds_text_service", "env" ("converter" is
	// deliberately excluded — its real shape uses a YAML merge-key `shared:`
	// block plus a list-valued field, kept on the old raw-file-edit path
	// instead, see engine/config/key-edit.go). chem_orc.yml is the source
	// of truth for these; the actual files are rendered from this on save
	// (engine/config/key-edit.go's render* functions), not hand-edited.
	// Each kind is a map, except "env": that one is a list of "KEY=VALUE"
	// strings, because Viper lowercases map keys and environment variable
	// names are case-sensitive (see envList/envMap in config.go).
	Config map[string]any `mapstructure:"config,omitempty"`
	// Retired marks an instance a restore replaced (see Retired).
	Retired *Retired `mapstructure:"retired,omitempty"`
	// BackupFolders are the folders of its backups chosen by kind
	// (BackupFoldersKey); a kind without one is kept in its folder.
	BackupFolders map[string]string `mapstructure:"backup_folders,omitempty"`
	// NoProxy keeps the instance out of chemOrc's reverse proxy (NoProxyKey).
	NoProxy bool `mapstructure:"no_proxy,omitempty"`
}

// GetInstances returns all configured instances unmarshaled into type-safe
// structures. UnmarshalKey handles both Set()-built and file-read configs
// (verified by TestGetInstancesFromYAML); no per-field fallbacks are needed.
func GetInstances() (map[string]Instance, error) {
	var instances map[string]Instance
	if err := Conf.UnmarshalKey(InstancesWord, &instances); err != nil {
		return nil, err
	}
	if instances == nil {
		instances = make(map[string]Instance)
	}
	return instances, nil
}

// GetInstance gets a single instance configuration by its given name.
func GetInstance(givenName string) (Instance, error) {
	var inst Instance
	if err := Conf.UnmarshalKey(JoinKey(InstancesWord, givenName), &inst); err != nil {
		return Instance{}, err
	}
	return inst, nil
}

// currentInstanceMu guards writes to CurrentInstance that can run while the
// dashboard answers other requests: those requests read it through
// SelectedInstance. Code that runs before the dashboard starts, or inside an
// operation (which the dashboard serializes), may read CurrentInstance
// directly.
var currentInstanceMu sync.RWMutex

// SelectedInstance returns CurrentInstance, safe against a concurrent
// SetCurrentInstance.
func SelectedInstance() string {
	currentInstanceMu.RLock()
	defer currentInstanceMu.RUnlock()
	return CurrentInstance
}

// SetCurrentInstance sets CurrentInstance; see currentInstanceMu.
func SetCurrentInstance(givenName string) {
	currentInstanceMu.Lock()
	CurrentInstance = givenName
	currentInstanceMu.Unlock()
}

// creatingInstances are the instances whose creation is running. They are in
// the in-memory config while it runs (its steps need them there), and a
// failed creation takes them out again; until then a list of the instances
// or a switch to one, from the dashboard answering meanwhile, must not take
// them for instances.
var (
	creatingMu        sync.Mutex
	creatingInstances = map[string]bool{}
)

// MarkInstanceCreating marks givenName as being created; call the returned
// function when the creation ended, whichever way.
func MarkInstanceCreating(givenName string) (done func()) {
	creatingMu.Lock()
	creatingInstances[givenName] = true
	creatingMu.Unlock()
	return func() {
		creatingMu.Lock()
		delete(creatingInstances, givenName)
		creatingMu.Unlock()
	}
}

// InstanceCreating reports whether the creation of givenName is running.
func InstanceCreating(givenName string) bool {
	creatingMu.Lock()
	defer creatingMu.Unlock()
	return creatingInstances[givenName]
}

// SettledInstances are AllInstances without those still being created: the
// instances a user can list, select and act on.
func SettledInstances() []string {
	names := []string{}
	for _, name := range AllInstances() {
		if !InstanceCreating(name) {
			names = append(names, name)
		}
	}
	return names
}
