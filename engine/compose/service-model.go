package compose

import (
	"slices"

	"github.com/Chemotion/chemOrc/core"
	"github.com/rs/zerolog"
	"go.yaml.in/yaml/v3"
)

// coreServices can't be turned off: the ELN does not work without them.
var coreServices = []string{core.PrimaryService, core.ServiceWorker, core.ServiceDB}

// isNullOverride says whether an entry of compose.orc.yml's services removes
// the service (`!reset null`, or `!override null` an admin wrote by hand).
func isNullOverride(node *yaml.Node) bool {
	return node != nil && (node.Tag == "!override" || node.Tag == "!reset") && node.Value == "null"
}

// CompanionsOf are the services that go on and off with service: msconvert
// only serves spectra.
func CompanionsOf(service string) []string {
	if service == "spectra" {
		return []string{"spectra", "msconvert"}
	}
	return []string{service}
}

// goesWith is the service that service goes on and off with ("" when it has
// a switch of its own), found among the services of the compose file.
func goesWith(service string, names []string) string {
	for _, host := range names {
		if host != service && slices.Contains(CompanionsOf(host), service) {
			return host
		}
	}
	return ""
}

// GoesWith is goesWith for the services of an instance's compose file.
func GoesWith(givenName, service string) (string, error) {
	compServices, _, err := instanceServiceFiles(givenName)
	if err != nil {
		return "", err
	}
	var names []string
	for i := 0; i < len(compServices.Content); i += 2 {
		names = append(names, compServices.Content[i].Value)
	}
	return goesWith(service, names), nil
}

// serviceEnabled is whether a service of an instance runs: its model says
// so when it has one; a service without a model entry keeps what
// compose.orc.yml (orcServices) says, on unless it removes it. The model
// can't turn a core service off.
func serviceEnabled(models map[string]core.ServiceModel, orcServices *yaml.Node, service string) (enabled bool, source string) {
	if m, ok := models[service]; ok {
		if !m.Enabled && slices.Contains(coreServices, service) {
			return true, "core service"
		}
		return m.Enabled, "model"
	}
	if isNullOverride(core.FindMapValue(orcServices, service)) {
		return false, core.OrcComposeFilename
	}
	return true, "default"
}

// applyServiceToggles writes, for every service of compose.yml
// (compServices) except dbupgrade, `!reset null` into compose.orc.yml's
// services (orcServices) for a service that is off and takes it out for one
// that is on, following serviceEnabled. A model that turns a core service
// off is ignored, with a warning.
func applyServiceToggles(givenName string, models map[string]core.ServiceModel, compServices, orcServices *yaml.Node) {
	if compServices == nil || compServices.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i < len(compServices.Content); i += 2 {
		service := compServices.Content[i].Value
		if service == core.ServiceDBUpgrade {
			continue
		}
		if m, ok := models[service]; ok && !m.Enabled && slices.Contains(coreServices, service) {
			core.LogInstance(givenName, zerolog.WarnLevel).Str("decision", "service on/off").Str("service", service).Str("choice", "on").
				Str("reason", "core service").Msgf("%s of %s is a core service and stays on, though %s says it is off.", service, givenName, core.DefaultConfigFilepath)
		}
		enabled, source := serviceEnabled(models, orcServices, service)
		current := core.FindMapValue(orcServices, service)
		switch {
		case !enabled && !isNullOverride(current):
			core.SetMapValue(orcServices, service, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!reset", Value: "null"})
			core.LogDecision(givenName, "service on/off").Str("service", service).Str("choice", "off").Str("source", source).
				Msgf("%s of %s is off: removed in %s", service, givenName, core.OrcComposeFilename)
		case enabled && isNullOverride(current):
			core.DeleteMapKey(orcServices, service)
			core.LogDecision(givenName, "service on/off").Str("service", service).Str("choice", "on").Str("source", source).
				Msgf("%s of %s is on again", service, givenName)
		}
	}
}

// ServiceModelFromOrc reads the service model a compose.orc.yml (content)
// stands for: a service it removes is off, one with an image is pinned to
// it. Services it says nothing about are left out (they follow the
// defaults). For a new instance made from a snapshot or another instance.
func ServiceModelFromOrc(content []byte) (map[string]core.ServiceModel, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(content, &doc); err != nil {
		return nil, err
	}
	models := map[string]core.ServiceModel{}
	if len(doc.Content) == 0 {
		return models, nil
	}
	services := core.FindMapValue(doc.Content[0], "services")
	if services == nil || services.Kind != yaml.MappingNode {
		return models, nil
	}
	for i := 0; i+1 < len(services.Content); i += 2 {
		name, value := services.Content[i].Value, services.Content[i+1]
		switch {
		case isNullOverride(value):
			models[name] = core.ServiceModel{Enabled: false}
		case value.Kind == yaml.MappingNode:
			if image := core.FindMapValue(value, "image"); image != nil && image.Value != "" {
				models[name] = core.ServiceModel{Enabled: true, Image: image.Value}
			}
		}
	}
	return models, nil
}

// InitialServiceModels is the service model of a new instance: every
// service of its compose.yml (compServices) on, except what carried (the
// model of the instance it is made from) says. A carried entry for a service
// compose.yml doesn't have is dropped. Each choice is a decision line.
func InitialServiceModels(givenName string, compServices *yaml.Node, carried map[string]core.ServiceModel) map[string]core.ServiceModel {
	models := map[string]core.ServiceModel{}
	if compServices == nil || compServices.Kind != yaml.MappingNode {
		return models
	}
	for i := 0; i < len(compServices.Content); i += 2 {
		service := compServices.Content[i].Value
		m, ok := carried[service]
		if !ok {
			models[service] = core.ServiceModel{Enabled: true}
			continue
		}
		if !m.Enabled && slices.Contains(coreServices, service) {
			m.Enabled = true
		}
		models[service] = m
		core.LogDecision(givenName, "service model").Str("service", service).Str("choice", "carried").Bool("enabled", m.Enabled).Str("image", m.Image).
			Str("reason", "the instance it is made from").Msgf("%s of %s is set as in the instance it is made from", service, givenName)
	}
	for service := range carried {
		if core.FindMapValue(compServices, service) == nil {
			core.LogDecision(givenName, "service model").Str("service", service).Str("choice", "dropped").
				Str("reason", "not a service of "+core.ComposeFilename).Msgf("%s of the instance %s is made from is not in its %s", service, givenName, core.ComposeFilename)
		}
	}
	return models
}

// removeServiceContainers stops and removes the containers of services that
// were just turned off (`compose rm -s -f`). Compose reads compose.yml alone
// here: compose.orc.yml takes these services out, and Compose refuses to
// remove the containers of a service it doesn't know. The project is named
// after the folder either way. A failure is logged and returned; the services
// stay turned off.
func removeServiceContainers(givenName, instanceDir string, services []string) error {
	if len(services) == 0 {
		return nil
	}
	argv := append([]string{"compose", "-f", core.ComposeFilename, "rm", "-s", "-f"}, services...)
	err := core.CallVirtualizerDir(instanceDir, argv)
	event := core.LogDecision(givenName, "container removed on disable").Strs("services", services)
	if err != nil {
		event.Str("choice", "failed").Err(err).Msgf("Could not stop and remove the containers of %v of %s", services, givenName)
		return err
	}
	event.Str("choice", "removed").Msgf("Stopped and removed the containers of %v of %s: turned off", services, givenName)
	return nil
}
