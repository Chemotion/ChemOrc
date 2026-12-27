package compose

import (
	"cmp"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"go.yaml.in/yaml/v3"
)

// OrcInput is what WriteOverrideCompose is told of an instance.
type OrcInput struct {
	Name          string // the internal name
	AccessAddress string
	Keys          InstanceKeys
}

// InstanceKeys are the secret keys given to an instance; "" is none given.
type InstanceKeys struct {
	SecretKeyBase   string // SECRET_KEY_BASE of the ELN
	OTPSecretKey    string // OTP_SECRET_KEY of the ELN
	ConverterSecret string // SECRET_KEY of the converter
}

// Format keeps the keys out of whatever prints a struct that holds them.
func (InstanceKeys) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte("[keys]")) }

// WriteOverrideCompose writes compose.orc.yml, everything chemOrc sets for
// an instance (labels, environment, secrets, volume names), keeping the
// service toggles; it also makes sure the folder has the other files its
// COMPOSE_FILE names (EnsureComposeLayout).
func WriteOverrideCompose(givenName string, input OrcInput) error {
	name := core.GetInternalName(givenName)
	ensureSharedLogFolder(name)
	orc, err := readOrcFile(givenName, name)
	if err != nil {
		return err
	}
	root, compServicesNode := orc.root, orc.compServices

	project := input.Name
	setOrcHeader(root, project)
	dropDefunctServices(core.FindMapValue(root, "services"), compServicesNode)
	kept := keptOrcValues(core.FindMapValue(root, "services"))
	key := keptOrNew(kept.secretKey, input.Keys.SecretKeyBase)
	otp := keptOrNew(kept.otpSecretKey, input.Keys.OTPSecretKey)
	accessAddress := orcAccessAddress(givenName, input.AccessAddress, kept.publicURL)
	envVars := elnEnvironment(givenName, accessAddress, key, otp)
	route := proxyRouteOf(givenName)
	servicesNode, models := applyServiceModels(givenName, root, compServicesNode)

	entries := serviceEntries{
		givenName: givenName, internalName: name, project: project,
		root: root, compServices: compServicesNode, services: servicesNode,
		route: route, accessAddress: accessAddress, environment: envVars,
		converterSecret: cmp.Or(kept.converterSecret, input.Keys.ConverterSecret),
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

// RewriteOrcFile writes compose.orc.yml of an instance again, from what is
// recorded of it now. An instance without a compose.yml has none.
func RewriteOrcFile(givenName string) error {
	name := core.GetInternalName(givenName)
	if !core.ExistingFile(core.WorkPath(core.InstancesWord, name, core.ComposeFilename)) {
		return nil
	}
	return WriteOverrideCompose(givenName, OrcInput{Name: name, AccessAddress: core.AccessAddressOf(givenName)})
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

// SetServiceUse is SetServiceUses for one service.
func SetServiceUse(givenName, serviceName string, use ServiceUse) (ServiceToggleResult, error) {
	results, err := SetServiceUses(givenName, map[string]ServiceUse{serviceName: use})
	return results[serviceName], err
}

// serviceUseChange is the change of one service in SetServiceUses.
type serviceUseChange struct {
	service    string
	use        ServiceUse
	before     ServiceUse
	remembered string   // the address the service model keeps
	members    []string // the service and those switched with it, as far as the instance has them
	turnedOff  []string // the members whose containers were on and are not any more
	result     ServiceToggleResult
}

// SetServiceUses says where the ELN of an instance gets services: from the
// container of this instance, from another server, or not at all. All of
// them are changed or, on an error, none. It writes the service models to
// chem_orc.yml, generates compose.orc.yml from them (spectra together with
// msconvert) and tells the ELN the addresses in its own files (syncElnFile).
// Only a service used from here has a container: one that was there is
// stopped and removed once the change is written, so it does not keep
// running, and nothing is stopped for a change that fails. The ELN reads its files at boot: a changed
// file means a restart is due. When a service goes off its result says what
// stops working.
func SetServiceUses(givenName string, uses map[string]ServiceUse) (results map[string]ServiceToggleResult, err error) {
	defer core.HoldInterrupt("service change of " + givenName)(&err)
	done := core.ActionStart("service configure", givenName)
	defer func() { done(err, recover()) }()
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return nil, core.ToError("invalid instance name")
	}
	models, err := core.ServiceModels(givenName)
	if err != nil {
		return nil, err
	}
	changes, err := planServiceUses(givenName, uses, models)
	if err != nil {
		return nil, err
	}
	if err := checkOrcFile(givenName, name); err != nil {
		return nil, err
	}
	// The ELN's files first: if one can't be written nothing else changes
	// (pdftext off without its file would answer 503 to every upload).
	undoFiles, err := syncElnFiles(givenName, changes)
	if err != nil {
		return nil, err
	}
	instanceDir := core.WorkPath(core.InstancesWord, name)
	var turnedOff []string
	for _, c := range changes {
		turnedOff = append(turnedOff, c.turnedOff...)
	}
	if err = writeServiceUses(givenName, name, changes, models); err != nil {
		undoFiles()
		return nil, err
	}
	if errRm := removeServiceContainers(givenName, instanceDir, turnedOff); errRm != nil {
		core.LogWarn(errRm, "The containers of %v of %s could not be stopped and removed and may still run; turn the services on and off again to remove them", turnedOff, givenName)
	}
	results = map[string]ServiceToggleResult{}
	for _, c := range changes {
		if c.use.Source == core.ServiceOff && (c.before.Source != core.ServiceOff || slices.Contains(c.turnedOff, c.service)) {
			if msg := warnServiceOff(givenName, c.service); msg != "" {
				c.result.Warnings = append(c.result.Warnings, msg)
			}
		}
		results[c.service] = c.result
	}
	return results, nil
}

// planServiceUses checks all of uses and works out what each changes, by the
// name of the service. It changes nothing.
func planServiceUses(givenName string, uses map[string]ServiceUse, models map[string]core.ServiceModel) ([]*serviceUseChange, error) {
	compServices, orcServices, err := instanceServiceFiles(givenName)
	if err != nil {
		return nil, err
	}
	var changes []*serviceUseChange
	for _, service := range slices.Sorted(maps.Keys(uses)) {
		c := &serviceUseChange{service: service, use: uses[service]}
		if c.use.Source != core.ServiceHere && slices.Contains(coreServices, service) {
			return nil, core.ToError("service %s is a core service and cannot be disabled", service)
		}
		if core.FindMapValue(compServices, service) == nil {
			return nil, core.ToError("%s has no service %s", givenName, service)
		}
		for _, member := range CompanionsOf(service) {
			if _, both := uses[member]; both && member != service {
				return nil, core.ToError("%s goes on and off with %s: change %s only", member, service, service)
			}
			if core.FindMapValue(compServices, member) == nil {
				continue
			}
			c.members = append(c.members, member)
			if was, _ := serviceEnabled(models, orcServices, member); was && c.use.Source != core.ServiceHere {
				c.turnedOff = append(c.turnedOff, member)
			}
		}
		if c.use.Source == core.ServiceElsewhere {
			if c.use.Address, err = CheckedServiceAddress(givenName, service, c.use.Address); err != nil {
				return nil, err
			}
		} else {
			c.use.Address = ""
		}
		wasOn, _ := serviceEnabled(models, orcServices, service)
		c.before = serviceUse(givenName, service, wasOn)
		c.remembered = c.use.Address
		if c.use.Source == core.ServiceOff {
			if c.remembered = c.before.Address; c.remembered == "" && c.before.Source == core.ServiceOff {
				c.remembered = models[service].Address
			}
		}
		if bare, held := withoutLogin(c.remembered); held {
			c.remembered = bare
			c.result.Warnings = append(c.result.Warnings, core.ToSprintf("The address of %s held a user name or password. It is remembered without them", service))
		}
		c.result.Source, c.result.Address = c.use.Source, c.use.Address
		changes = append(changes, c)
	}
	return changes, nil
}

// syncElnFiles tells the ELN of each change (syncElnFile); undo takes all of
// it back. When one of them fails, what was done before it is taken back.
func syncElnFiles(givenName string, changes []*serviceUseChange) (undo func(), err error) {
	var undos []func()
	undo = func() {
		if len(undos) == 0 {
			return
		}
		for _, u := range slices.Backward(undos) {
			u()
		}
		// each edit saved its record on its own: take those out again too
		if errSave := core.WriteConfig(false); errSave != nil {
			core.LogWarn(errSave, "Could not take the changed services of %s out of the configuration file", givenName)
		}
	}
	for _, c := range changes {
		file, changed, undoFile, errFile := syncElnFile(givenName, c.service, c.use)
		c.result.ElnFile, c.result.ElnFileChanged = file, changed
		if errFile == nil {
			undos = append(undos, undoFile)
			continue
		}
		link, _ := core.ServiceElnLinkFor(c.service)
		if c.use.Source != core.ServiceOff || c.before.Source == core.ServiceElsewhere || link.Fallback {
			undo()
			return nil, errFile
		}
		// without its container the service is off all the same
		core.LogWarn(errFile, "%s goes off, but the ELN of %s keeps its address and tries it in vain", c.service, givenName)
	}
	return undo, nil
}

// writeServiceUses writes the service models of the changes to chem_orc.yml
// and compose.orc.yml from them: both or neither.
func writeServiceUses(givenName, internalName string, changes []*serviceUseChange, models map[string]core.ServiceModel) error {
	previous := map[string]core.ServiceModel{}
	err := core.UpdateConfig(func(c *core.ConfigChange) error {
		for _, change := range changes {
			for _, service := range change.members {
				m := models[service]
				previous[service] = m
				m.Enabled = change.use.Source == core.ServiceHere
				if service == change.service {
					m.Address = change.remembered
				}
				c.KeepSetting(core.ServiceModelKey(givenName, service))
				core.SetServiceModel(givenName, service, m)
			}
		}
		if err := c.KeepFile(core.WorkPath(core.InstancesWord, internalName, core.OrcComposeFilename)); err != nil {
			return err
		}
		return RewriteOrcFile(givenName)
	})
	if err == nil && core.DryRun() {
		for service, m := range previous { // nothing was written: nothing stays recorded
			core.SetServiceModel(givenName, service, m)
		}
	}
	return err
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
