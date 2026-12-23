package compose

import (
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"go.yaml.in/yaml/v3"
)

// What compose.orc.yml is written from: what the file found holds that is
// kept, what the caller hands over (details) and what the configuration says.

// setOrcHeader names the project in compose.orc.yml (root) and takes out an
// include directive: an instance has no split compose files.
func setOrcHeader(root *yaml.Node, project string) {
	core.SetPathValue(root, []string{"name"}, core.ToYamlNode(project))
	core.DeleteMapKey(root, "include")
}

// dropDefunctServices takes out of compose.orc.yml's services (services)
// every entry that is not a service of compose.yml (compServices).
func dropDefunctServices(services, compServices *yaml.Node) {
	if services == nil || services.Kind != yaml.MappingNode {
		return
	}
	var defunct []string
	for i := 0; i < len(services.Content); i += 2 {
		if name := services.Content[i].Value; core.FindMapValue(compServices, name) == nil {
			defunct = append(defunct, name)
		}
	}
	for _, name := range defunct {
		core.DeleteMapKey(services, name)
	}
}

// orcValues are the values of a compose.orc.yml that a new writing keeps;
// each is "" when the file has none.
type orcValues struct {
	secretKey, otpSecretKey, publicURL, converterSecret string
}

// keptOrcValues reads them from the services of compose.orc.yml.
func keptOrcValues(services *yaml.Node) (kept orcValues) {
	eln := environmentOf(core.FindMapValue(services, core.PrimaryService))
	kept.secretKey, kept.otpSecretKey, kept.publicURL = eln["SECRET_KEY_BASE"], eln["OTP_SECRET_KEY"], eln["PUBLIC_URL"]
	kept.converterSecret = environmentOf(core.FindMapValue(services, "converter"))["SECRET_KEY"]
	return kept
}

// environmentOf are the variables of a service's environment list
// (KEY=value); of a repeated name the last one counts.
func environmentOf(service *yaml.Node) map[string]string {
	variables := map[string]string{}
	list := core.FindMapValue(service, "environment")
	if list == nil || list.Kind != yaml.SequenceNode {
		return variables
	}
	for _, item := range list.Content {
		if name, value, ok := strings.Cut(item.Value, "="); ok {
			variables[name] = value
		}
	}
	return variables
}

// keptOrNew is the secret the file has (kept), else the one handed over
// (given), else a new one.
func keptOrNew(kept, given string) string {
	if kept != "" {
		return kept
	}
	if given != "" {
		return given
	}
	return core.GetNewPassword()
}

// orcAccessAddress is the access address of the instance: the one handed
// over (given), else the file's PUBLIC_URL (kept), else the configuration's.
func orcAccessAddress(givenName, given, kept string) string {
	if given != "" {
		return given
	}
	if kept != "" {
		return kept
	}
	if inst, errInst := core.GetInstance(givenName); errInst == nil {
		return inst.AccessAddress
	}
	return core.Conf.GetString(core.JoinKey(core.InstancesWord, givenName, "accessAddress"))
}

// elnEnvironment is the environment of eln and worker. Behind a configured
// proxy the instance is reached at the proxy's public address
// (https://<host>), not at its own host port.
func elnEnvironment(givenName, accessAddress, secretKey, otpSecretKey string) []string {
	return []string{
		"PUBLIC_URL=" + core.InstancePublicURL(givenName, accessAddress),
		"SECRET_KEY_BASE=" + secretKey,
		"OTP_SECRET_KEY=" + otpSecretKey,
	}
}

// proxyRouteOf is chemOrc's proxy routing of the instance, if its proxy
// routes it; a failure is a warning.
func proxyRouteOf(givenName string) *core.ProxyRoute {
	if core.ProxyRouteFor == nil {
		return nil
	}
	route, err := core.ProxyRouteFor(givenName)
	if err != nil {
		core.LogWarn(err, "chemOrc's proxy can't route %s", givenName)
	}
	return route
}

// applyServiceModels turns the services of compose.orc.yml (root) on and off
// as the service model (chem_orc.yml) says, before anything that reads which
// are off. It returns the services of compose.orc.yml, made when the file
// had none, and the model.
func applyServiceModels(givenName string, root, compServices *yaml.Node) (*yaml.Node, map[string]core.ServiceModel) {
	services := core.FindMapValue(root, "services")
	if services == nil || services.Kind != yaml.MappingNode {
		services = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		core.SetMapValue(root, "services", services)
	}
	models, err := core.ServiceModels(givenName)
	if err != nil {
		core.LogWarn(err, "The services of %s in %s can't be read; %s keeps the services on and off as they were", givenName, core.DefaultConfigFilepath, core.OrcComposeFilename)
		models = map[string]core.ServiceModel{}
	}
	applyServiceToggles(givenName, models, compServices, services)
	return services, models
}
