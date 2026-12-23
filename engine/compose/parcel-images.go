package compose

import (
	"github.com/Chemotion/chemOrc/core"
	"go.yaml.in/yaml/v3"
)

// The images an instance needs with a given compose.yml: what an air-gap
// parcel must carry for it (engine/parcel). The services come from the
// compose file and the instance's service model, never from a fixed list,
// so an instance with only eln, worker, db and ketcher needs only theirs.

// servicesOf reads the services of a compose file's content.
func servicesOf(content []byte) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(content, &doc); err != nil {
		return nil, core.ToError("cannot read the compose file: %w", err)
	}
	if len(doc.Content) == 0 {
		return nil, core.ToError("the compose file is empty")
	}
	services := core.FindMapValue(doc.Content[0], "services")
	if services == nil || services.Kind != yaml.MappingNode {
		return nil, core.ToError("no services found in the compose file")
	}
	return services, nil
}

// neededImages maps each service of compServices that runs (enabled says
// so; dbupgrade, the one-off an upgrade runs, always) to the image
// resolveImages chooses for it from models.
func neededImages(compServices *yaml.Node, models map[string]core.ServiceModel, enabled func(string) bool) map[string]string {
	images := map[string]string{}
	for _, c := range resolveImages("", compServices, models, false) {
		if c.Service == core.ServiceDBUpgrade || enabled(c.Service) {
			images[c.Service] = c.Image
		}
	}
	return images
}

// InstanceImagesFor maps each service an instance runs with target (the
// content of a compose.yml: another ELN release's, or its own) to its image:
// the services of target that are on (the instance's model, else its
// compose.orc.yml; a service new in target is on), and dbupgrade, with the
// image a pin or the matrix chooses. With upgrade, unsupported pins are left
// out, as an upgrade drops them (ReconcilePins); the others follow target's
// matrix row the way the instance would after the change.
func InstanceImagesFor(givenName string, target []byte, upgrade bool) (map[string]string, error) {
	compServices, err := servicesOf(target)
	if err != nil {
		return nil, err
	}
	_, orcServices, err := instanceServiceFiles(givenName)
	if err != nil {
		return nil, err
	}
	models, err := core.ServiceModels(givenName)
	if err != nil {
		return nil, err
	}
	effective := map[string]core.ServiceModel{}
	for service, m := range models {
		if upgrade && m.Unsupported && m.Image != "" {
			core.LogDecision(givenName, "parcel images").Str("service", service).Str("choice", "pin left out").Str("image", m.Image).
				Str("reason", "an unsupported pin does not survive an upgrade").
				Msgf("%s of %s is pinned to %s outside the service matrix; after an upgrade it runs the release's image, so that is the one needed", service, givenName, m.Image)
			m.Image, m.Unsupported = "", false
		}
		effective[service] = m
	}
	return neededImages(compServices, effective, func(service string) bool {
		on, _ := serviceEnabled(effective, orcServices, service)
		return on
	}), nil
}

// NewInstanceImages maps each service of a new instance made from target
// (the content of a compose.yml) to its image: every service is on, none is
// pinned (InitialServiceModels), and the matrix replaces a known-bad image.
func NewInstanceImages(target []byte) (map[string]string, error) {
	compServices, err := servicesOf(target)
	if err != nil {
		return nil, err
	}
	return neededImages(compServices, map[string]core.ServiceModel{}, func(string) bool { return true }), nil
}
