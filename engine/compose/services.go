package compose

import (
	"cmp"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"go.yaml.in/yaml/v3"
)

// WriteOverrideCompose writes compose.orc.yml, everything chemOrc sets for
// an instance (labels, environment, secrets, volume names), keeping the
// service toggles; it also makes sure the folder has the other files its
// COMPOSE_FILE names (EnsureComposeLayout).
func WriteOverrideCompose(givenName string, details map[string]string) error {
	name := core.GetInternalName(givenName)
	ensureSharedLogFolder(name)
	orc, err := readOrcFile(givenName, name)
	if err != nil {
		return err
	}
	root, compServicesNode := orc.root, orc.compServices

	project := details["name"]
	setOrcHeader(root, project)
	dropDefunctServices(core.FindMapValue(root, "services"), compServicesNode)
	kept := keptOrcValues(core.FindMapValue(root, "services"))
	key := keptOrNew(kept.secretKey, details["secret_key_base"])
	otp := keptOrNew(kept.otpSecretKey, details["otp_secret_key"])
	accessAddress := orcAccessAddress(givenName, details["accessAddress"], kept.publicURL)
	envVars := elnEnvironment(givenName, accessAddress, key, otp)
	route := proxyRouteOf(givenName)
	servicesNode, models := applyServiceModels(givenName, root, compServicesNode)

	entries := serviceEntries{
		givenName: givenName, internalName: name, project: project,
		root: root, compServices: compServicesNode, services: servicesNode,
		route: route, accessAddress: accessAddress, environment: envVars,
		converterSecret: cmp.Or(kept.converterSecret, details["converter_secret"]),
	}
	entries.write()

	// The image of each service: compose.yml's unless the model pins
	// another or the matrix replaces a known-bad one.
	applyImages(root, resolveImages(givenName, compServicesNode, models, true))

	writePrivileges(givenName, compServicesNode, servicesNode)
	writeNetworks(givenName, project, core.WorkPath(core.InstancesWord, name), root, compServicesNode, servicesNode, route)
	writeVolumes(root, orc.compRoot, project)
	return orc.save()
}

// ServiceStatus is one service of an instance as the service model sees it.
// Image is what it runs (or would run), Default compose.yml's image and
// ImageWhy why it differs (ImagePinned, ImageKnownBad, ...).
type ServiceStatus struct {
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"` // its container is on
	// Source is where the ELN gets the service (core.ServiceHere, ...);
	// Address is the other server's, or, while the service is off, the one
	// it had. Unused: a container that is on, but the ELN gets the service
	// elsewhere or not at all.
	Source   string `json:"source"`
	Address  string `json:"address,omitempty"`
	Unused   bool   `json:"unused,omitempty"`
	Image    string `json:"image,omitempty"`
	Default  string `json:"default_image,omitempty"`
	ImageWhy string `json:"image_why,omitempty"`
}

// setUse fills in where the ELN gets the service; host is the service it is
// switched with, itself as a rule.
func (s *ServiceStatus) setUse(givenName, host string, models map[string]core.ServiceModel) {
	use := serviceUse(givenName, host, s.Enabled)
	s.Source, s.Address = use.Source, use.Address
	if use.Source == core.ServiceOff {
		s.Address = models[host].Address
	}
	s.Unused = s.Enabled && use.Source != core.ServiceHere
}

// instanceServiceFiles reads the services of an instance's compose.yml and
// of its compose.orc.yml (nil when it has none yet).
func instanceServiceFiles(givenName string) (compServices, orcServices *yaml.Node, err error) {
	name, err := core.InternalName(givenName)
	if err != nil {
		return nil, nil, err
	}
	compDoc, err := core.ReadYamlNode(core.WorkPath(core.InstancesWord, name, core.ComposeFilename))
	if err != nil {
		return nil, nil, err
	}
	compServices = core.FindMapValue(compDoc.Content[0], "services")
	if compServices == nil || compServices.Kind != yaml.MappingNode {
		return nil, nil, core.ToError("no services found in %s", core.ComposeFilename)
	}
	if orcDoc, errOrc := core.ReadYamlNode(core.WorkPath(core.InstancesWord, name, core.OrcComposeFilename)); errOrc == nil && len(orcDoc.Content) > 0 {
		orcServices = core.FindMapValue(orcDoc.Content[0], "services")
	}
	return compServices, orcServices, nil
}

// ListInstanceServices lists the services of the instance's compose.yml
// (without dbupgrade, a one-off, and msconvert, which goes with spectra)
// and whether each is on (serviceEnabled).
func ListInstanceServices(givenName string) ([]ServiceStatus, error) {
	compServices, orcServices, err := instanceServiceFiles(givenName)
	if err != nil {
		return nil, err
	}
	models, err := core.ServiceModels(givenName)
	if err != nil {
		return nil, err
	}
	images := map[string]ImageChoice{}
	for _, c := range resolveImages(givenName, compServices, models, false) {
		images[c.Service] = c
	}
	var services []ServiceStatus
	for i := 0; i < len(compServices.Content); i += 2 {
		svcName := compServices.Content[i].Value
		if svcName == core.ServiceDBUpgrade || svcName == "msconvert" {
			continue
		}
		enabled, _ := serviceEnabled(models, orcServices, svcName)
		c := images[svcName]
		s := ServiceStatus{Name: svcName, Enabled: enabled, Image: c.Image, Default: c.Default, ImageWhy: c.Why}
		s.setUse(givenName, svcName, models)
		services = append(services, s)
	}
	return services, nil
}

// ConfigureService is ToggleService without its result.
func ConfigureService(givenName string, serviceName string, enable bool) error {
	_, err := ToggleService(givenName, serviceName, enable)
	return err
}

// ToggleService turns a service of an instance on or off for the ELN. On, the
// ELN gets it from where it got it before: the container of this instance, or
// the other server whose address the service model kept.
func ToggleService(givenName string, serviceName string, enable bool) (res ServiceToggleResult, err error) {
	use := ServiceUse{Source: core.ServiceOff}
	if enable {
		use.Source = core.ServiceHere
		models, err := core.ServiceModels(givenName)
		if err != nil {
			return res, err
		}
		if now := serviceUse(givenName, serviceName, models[serviceName].Enabled); now.Source == core.ServiceElsewhere {
			use = now
		} else if m := models[serviceName]; !m.Enabled && m.Address != "" {
			use = ServiceUse{Source: core.ServiceElsewhere, Address: m.Address}
		}
	}
	return SetServiceUse(givenName, serviceName, use)
}

// withoutLogin is an address without the user name and password in it; held
// says whether it had any. Written into the ELN's file by hand (perhaps
// without a scheme), they must not get into chem_orc.yml.
func withoutLogin(address string) (bare string, held bool) {
	scheme, rest, found := strings.Cut(address, "://")
	if !found {
		scheme, rest = "", address
	}
	host := rest
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		host = rest[:i]
	}
	if i := strings.LastIndex(host, "@"); i >= 0 {
		bare = rest[i+1:]
		if found {
			bare = scheme + "://" + bare
		}
		return bare, true
	}
	if _, err := url.Parse(address); err != nil && strings.Contains(rest, "@") {
		return "", true // a password with a slash in it: no telling where it ends
	}
	return address, false
}

// SetServiceUse says where the ELN of an instance gets a service: from the
// container of this instance, from another server, or not at all. It writes
// the service model to chem_orc.yml, generates compose.orc.yml from it
// (spectra together with msconvert) and tells the ELN the address in its own
// file (syncElnFile). Only a service used from here has a container: one that
// was there is stopped and removed first, so it does not keep running. The
// ELN reads its files at boot: a changed file means a restart is due. When a
// service goes off it says what stops working.
func SetServiceUse(givenName, serviceName string, use ServiceUse) (res ServiceToggleResult, err error) {
	defer core.HoldInterrupt("service change of " + givenName)(&err)
	done := core.ActionStart("service configure", givenName)
	defer func() { done(err, recover()) }()
	enable := use.Source == core.ServiceHere
	if !enable && slices.Contains(coreServices, serviceName) {
		return res, core.ToError("service %s is a core service and cannot be disabled", serviceName)
	}
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return res, core.ToError("invalid instance name")
	}
	compServices, orcServices, err := instanceServiceFiles(givenName)
	if err != nil {
		return res, err
	}
	if core.FindMapValue(compServices, serviceName) == nil {
		return res, core.ToError("%s has no service %s", givenName, serviceName)
	}
	if use.Source == core.ServiceElsewhere {
		if use.Address, err = CheckedServiceAddress(givenName, serviceName, use.Address); err != nil {
			return res, err
		}
	} else {
		use.Address = ""
	}
	models, err := core.ServiceModels(givenName)
	if err != nil {
		return res, err
	}
	if err := checkOrcFile(givenName, name); err != nil {
		return res, err
	}
	wasOn, _ := serviceEnabled(models, orcServices, serviceName)
	before := serviceUse(givenName, serviceName, wasOn)
	remembered := use.Address
	if use.Source == core.ServiceOff {
		if remembered = before.Address; remembered == "" && before.Source == core.ServiceOff {
			remembered = models[serviceName].Address
		}
	}
	if bare, held := withoutLogin(remembered); held {
		remembered = bare
		res.Warnings = append(res.Warnings, core.ToSprintf("The address of %s held a user name or password. It is remembered without them", serviceName))
	}
	// The ELN's file first: if it can't be written nothing else changes
	// (pdftext off without its file would answer 503 to every upload).
	var undoFile func()
	if res.ElnFile, res.ElnFileChanged, undoFile, err = syncElnFile(givenName, serviceName, use); err != nil {
		link, _ := core.ServiceElnLinkFor(serviceName)
		if use.Source != core.ServiceOff || before.Source == core.ServiceElsewhere || link.Fallback {
			return res, err
		}
		// without its container the service is off all the same
		core.LogWarn(err, "%s goes off, but the ELN of %s keeps its address and tries it in vain", serviceName, givenName)
	}
	res.Source, res.Address = use.Source, use.Address
	instanceDir := core.WorkPath(core.InstancesWord, name)

	var turnedOff []string
	for _, service := range CompanionsOf(serviceName) {
		if core.FindMapValue(compServices, service) == nil {
			continue
		}
		if was, _ := serviceEnabled(models, orcServices, service); was && !enable {
			turnedOff = append(turnedOff, service)
		}
	}
	if errRm := removeServiceContainers(givenName, instanceDir, turnedOff); errRm != nil {
		core.LogWarn(errRm, "The containers of %v of %s could not be stopped and removed; they are off from the next restart on", turnedOff, givenName)
	}
	orcPath := filepath.Join(instanceDir, core.OrcComposeFilename)
	orcBefore, _ := os.ReadFile(orcPath)
	previous := map[string]core.ServiceModel{}
	for _, service := range CompanionsOf(serviceName) {
		if core.FindMapValue(compServices, service) == nil {
			continue
		}
		m := models[service]
		previous[service] = m
		m.Enabled = enable
		if service == serviceName {
			m.Address = remembered
		}
		core.SetServiceModel(givenName, service, m)
	}
	// What a failure from here on takes back: the settings in memory, the
	// ELN's file and compose.orc.yml. The containers that were removed
	// come back with the next start.
	rollback := func() {
		for service, m := range previous {
			core.SetServiceModel(givenName, service, m)
		}
		undoFile()
		if errBack := restoreOrcFile(orcPath, orcBefore); errBack != nil {
			core.LogWarn(errBack, "Could not put %s back", core.OrcComposeFilename)
		}
		// the edit of the ELN's file was saved already
		if errSave := core.WriteConfig(false); errSave != nil {
			core.LogWarn(errSave, "Could not take the change of %s out of the configuration file", serviceName)
		}
	}

	var accessAddr string
	if inst, errInst := core.GetInstance(givenName); errInst == nil {
		accessAddr = inst.AccessAddress
	} else {
		accessAddr = core.Conf.GetString(core.JoinKey(core.InstancesWord, givenName, "accessAddress"))
	}
	details := map[string]string{
		"name":          name,
		"accessAddress": accessAddr,
	}
	if err := WriteOverrideCompose(givenName, details); err != nil {
		rollback()
		return res, err
	}
	if use.Source == core.ServiceOff && (before.Source != core.ServiceOff || slices.Contains(turnedOff, serviceName)) {
		if msg := warnServiceOff(givenName, serviceName); msg != "" {
			res.Warnings = append(res.Warnings, msg)
		}
	}
	if err := core.WriteConfig(false); err != nil {
		rollback()
		return res, err
	}
	if core.DryRun() {
		for service, m := range previous { // nothing was written: nothing stays recorded
			core.SetServiceModel(givenName, service, m)
		}
	}
	return res, nil
}

// ElnOneOffArgv is the argv of a one-off command in a fresh eln container:
// `compose run --rm --no-deps` plus the caller's run flags (-T, -e,
// --entrypoint) and then the command. The eln service already has what the
// removed executor service had (CONFIG_ROLE, RUBYOPT, the secrets and
// PUBLIC_URL, /backup and the data volumes). --no-deps starts nothing else, so
// a caller that needs the database must have it up. No --service-ports: the
// one-off publishes no port, so it cannot clash with a running eln.
//
// It always adds core.OneOffCapability (DAC_OVERRIDE), whatever the
// admin's compose.override.yml does to eln's capabilities: without it root
// in the one-off can't write the host user's /backup folder (`chemotion backup` fails, and `compose run`
// still exits 0; the snapshot and archive code notice the missing or
// damaged file). Docker's default set has it, so with standard privileges
// the flag changes nothing.
func ElnOneOffArgv(flags []string, command ...string) []string {
	argv := []string{"compose", "run", "--rm", "--no-deps", "--cap-add", core.OneOffCapability}
	argv = append(argv, flags...)
	argv = append(argv, core.PrimaryService)
	return append(argv, command...)
}
