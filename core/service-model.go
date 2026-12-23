package core

import (
	"github.com/rs/zerolog"
)

// ServiceModel is what chemOrc keeps per service of an instance, under
// instances.<name>.services.<service> in chem_orc.yml. compose.orc.yml is
// generated from it (engine/compose, WriteOverrideCompose); compose.yml stays
// the ELN release, untouched.
//
//   - Enabled: whether its container runs. Off: compose.orc.yml removes it
//     (`!reset null`) and filters it out of the others' depends_on.
//   - Image: the image the admin pinned; "" follows the matrix (the image of
//     compose.yml, or the replacement of a known-bad one). A pin must be in
//     the matrix row of the instance's ELN version (the default, an
//     alternative or a known-bad replacement) unless Unsupported is set.
//   - PreviousImage: the image before the last change of Image, for a
//     rollback of that one service.
//   - Unsupported: the admin accepts a pin outside the matrix (logged at
//     every generation). Never for coupled services (eln/worker, db/dbupgrade).
//   - Address: the other server the ELN was last given for the service, kept
//     while it is off so that it can go back to it; "" for the container of
//     this instance. What the ELN uses now is in its own file.
//
// Later waves add `config` (the config files that belong to one service) and
// `networks` (per-link networks); keep this a plain object so they slot in.
type ServiceModel struct {
	Enabled       bool   `mapstructure:"enabled" json:"enabled"`
	Image         string `mapstructure:"image" json:"image,omitempty"`
	PreviousImage string `mapstructure:"previous_image" json:"previous_image,omitempty"`
	Unsupported   bool   `mapstructure:"unsupported" json:"unsupported,omitempty"`
	Address       string `mapstructure:"address" json:"address,omitempty"`
}

// asMap is the model as chem_orc.yml holds it: empty fields left out.
func (m ServiceModel) asMap() map[string]any {
	out := map[string]any{"enabled": m.Enabled}
	if m.Image != "" {
		out["image"] = m.Image
	}
	if m.PreviousImage != "" {
		out["previous_image"] = m.PreviousImage
	}
	if m.Unsupported {
		out["unsupported"] = true
	}
	if m.Address != "" {
		out["address"] = m.Address
	}
	return out
}

// ServiceModelKey is the configuration key of one service of an instance.
func ServiceModelKey(givenName, service string) string {
	return JoinKey(InstancesWord, givenName, "services", service)
}

// SetServiceModel puts the model of one service of an instance into Conf,
// whole (the caller writes the configuration). Replace, not Set: a field
// left empty (image after going back to the default) must leave the file
// too, and Viper's Set of a smaller map keeps it there.
func SetServiceModel(givenName, service string, m ServiceModel) {
	key := ServiceModelKey(givenName, service)
	if err := Conf.Replace(key, m.asMap()); err != nil {
		LogInstance(givenName, zerolog.WarnLevel).Err(err).Str("service", service).Msg("Couldn't replace the service model; setting it over the old one")
		Conf.Set(key, m.asMap())
	}
}

// ServiceModels is the model of every service of an instance that has one;
// a service without an entry is not in the map.
func ServiceModels(givenName string) (map[string]ServiceModel, error) {
	inst, err := GetInstance(givenName)
	if err != nil {
		return nil, err
	}
	if inst.Services == nil {
		return map[string]ServiceModel{}, nil
	}
	return inst.Services, nil
}
