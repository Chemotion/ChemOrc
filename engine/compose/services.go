package compose

import (
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/rs/zerolog"
	"gopkg.in/yaml.v3"
)

// WriteOverrideCompose writes compose.orc.yml, everything chemOrc sets for
// an instance (labels, environment, secrets, volume names), keeping the
// service toggles; it also makes sure the folder has the other files its
// COMPOSE_FILE names (EnsureComposeLayout).
func WriteOverrideCompose(givenName string, details map[string]string) error {
	name := core.GetInternalName(givenName)
	// Ensure shared/log directory exists on host
	// Dry-run: this folder and the override file at the end are
	// the only host writes; the volume inspect goes through the exec seam.
	logDir := core.WorkDir.Join(core.InstancesWord, name, "shared", "log")
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] WriteOverrideCompose would create %s", logDir.String())
	} else if err := os.MkdirAll(logDir.String(), 0777); err == nil {
		_ = os.Chmod(logDir.String(), 0777)
	}
	composePath := core.WorkDir.Join(core.InstancesWord, name, core.ComposeFilename).String()
	compDoc, err := core.ReadYamlNode(composePath)
	if err != nil {
		return err
	}
	compRoot := compDoc.Content[0]
	compServicesNode := core.FindMapValue(compRoot, "services")
	// The other files the folder's COMPOSE_FILE names; the admin's own
	// compose.override.yml is made once and never touched again.
	if _, _, err := core.EnsureComposeLayout(core.WorkDir.Join(core.InstancesWord, name).String()); err != nil {
		return core.ToError("cannot prepare the compose files of %s: %w", givenName, err)
	}

	overridePath := core.WorkDir.Join(core.InstancesWord, name, core.OrcComposeFilename).String()
	doc, err := core.ReadYamlNode(overridePath)
	if err != nil {
		doc = core.NewEmptyYamlDoc()
	}
	root := doc.Content[0]

	// 1. Set name
	core.SetPathValue(root, []string{"name"}, core.ToYamlNode(details["name"]))

	// Delete any include directive as we are retiring compose split files
	core.DeleteMapKey(root, "include")

	// Get existing values to preserve
	var existingSecretKey, existingOTP, existingAccessAddress, existingConvSecret string
	servicesNode := core.FindMapValue(root, "services")

	// Clean up defunct service overrides
	if servicesNode != nil && servicesNode.Kind == yaml.MappingNode {
		// Drop every service override that is not a service of the compose
		// file (this removes the executor service older overrides carry)
		var keysToDelete []string
		for i := 0; i < len(servicesNode.Content); i += 2 {
			k := servicesNode.Content[i].Value
			found := false
			if compServicesNode != nil && compServicesNode.Kind == yaml.MappingNode {
				for j := 0; j < len(compServicesNode.Content); j += 2 {
					if compServicesNode.Content[j].Value == k {
						found = true
						break
					}
				}
			}
			if !found {
				keysToDelete = append(keysToDelete, k)
			}
		}
		for _, k := range keysToDelete {
			core.DeleteMapKey(servicesNode, k)
		}
	}

	if servicesNode != nil {
		elnSvc := core.FindMapValue(servicesNode, core.PrimaryService)
		if elnSvc != nil {
			envNode := core.FindMapValue(elnSvc, "environment")
			if envNode != nil && envNode.Kind == yaml.SequenceNode {
				for _, item := range envNode.Content {
					parts := strings.SplitN(item.Value, "=", 2)
					if len(parts) == 2 {
						switch parts[0] {
						case "SECRET_KEY_BASE":
							existingSecretKey = parts[1]
						case "OTP_SECRET_KEY":
							existingOTP = parts[1]
						case "PUBLIC_URL":
							existingAccessAddress = parts[1]
						}
					}
				}
			}
		}
		convSvc := core.FindMapValue(servicesNode, "converter")
		if convSvc != nil {
			envNode := core.FindMapValue(convSvc, "environment")
			if envNode != nil && envNode.Kind == yaml.SequenceNode {
				for _, item := range envNode.Content {
					parts := strings.SplitN(item.Value, "=", 2)
					if len(parts) == 2 && parts[0] == "SECRET_KEY" {
						existingConvSecret = parts[1]
					}
				}
			}
		}
	}

	// 4. Labels and environment vars for other services
	key := existingSecretKey
	if key == "" {
		key = details["secret_key_base"]
	}
	if key == "" {
		key = core.GetNewPassword()
	}
	otp := existingOTP
	if otp == "" {
		otp = details["otp_secret_key"]
	}
	if otp == "" {
		otp = core.GetNewPassword()
	}
	accessAddress := details["accessAddress"]
	if accessAddress == "" {
		accessAddress = existingAccessAddress
	}
	if accessAddress == "" {
		if inst, errInst := core.GetInstance(givenName); errInst == nil {
			accessAddress = inst.AccessAddress
		} else {
			accessAddress = core.Conf.GetString(core.JoinKey(core.InstancesWord, givenName, "accessAddress"))
		}
	}
	// Behind a configured proxy the instance is reached at the proxy's
	// public address (https://<host>), not at its own host port.
	envVars := []string{
		"PUBLIC_URL=" + core.ProxyPublicURL(accessAddress),
		"SECRET_KEY_BASE=" + key,
		"OTP_SECRET_KEY=" + otp,
	}

	// chemOrc's proxy routing of the instance, if its proxy routes it.
	var route *core.ProxyRoute
	if core.ProxyRouteFor != nil {
		var errRoute error
		if route, errRoute = core.ProxyRouteFor(givenName); errRoute != nil {
			core.LogWarn(errRoute, "chemOrc's proxy can't route %s", givenName)
		}
	}

	// Look `services` up again: on a new override it was nil above.
	servicesNode = core.FindMapValue(root, "services")
	if servicesNode == nil {
		servicesNode = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		core.SetMapValue(root, "services", servicesNode)
	}

	// The service model (chem_orc.yml) decides which services are off,
	// before anything below reads that.
	models, errModels := core.ServiceModels(givenName)
	if errModels != nil {
		core.LogWarn(errModels, "The services of %s in %s can't be read; %s keeps the services on and off as they were", givenName, core.DefaultConfigFilepath, core.OrcComposeFilename)
		models = map[string]core.ServiceModel{}
	}
	applyServiceToggles(givenName, models, compServicesNode, servicesNode)

	if compServicesNode != nil && compServicesNode.Kind == yaml.MappingNode {
		for i := 0; i < len(compServicesNode.Content); i += 2 {
			svcName := compServicesNode.Content[i].Value

			if svcName == core.ServiceDBUpgrade {
				// the one-off that migrates the database carries the
				// labels too, and nothing else of the loop below
				core.SetPathValue(root, []string{"services", svcName, "labels"},
					core.ToYamlNode(append([]string{core.ToSprintf("%s=%s", core.LabelProject, details["name"]), core.ManagedLabel}, core.InstallationLabels()...)))
				continue
			}

			svcVal := core.FindMapValue(servicesNode, svcName)
			if svcVal != nil && (svcVal.Tag == "!override" || svcVal.Tag == "!reset") && svcVal.Value == "null" {
				continue
			}

			labels := append([]string{core.ToSprintf("%s=%s", core.LabelProject, details["name"]), core.LabelManaged + "=true"}, core.InstallationLabels()...)
			if svcName == core.PrimaryService && route != nil {
				labels = append(labels, route.Labels...)
			}
			if svcName == core.PrimaryService {
				if link := dozzleURLLabel(core.ProxyPublicURL(accessAddress)); link != "" {
					labels = append(labels, link)
				}
			}
			core.SetPathValue(root, []string{"services", svcName, "labels"}, core.ToYamlNode(labels))
			// the first start after an upgrade migrates the database and
			// compiles the assets: a failing check must not count meanwhile
			if preparesItsStart(svcName) {
				core.SetPathValue(root, []string{"services", svcName, "healthcheck", "start_period"}, core.ToYamlNode(core.ELNStartPeriod))
			}
			// eln joins its network with the proxy while the proxy routes
			// it, under the name nginx and Apache target (compose.yml's
			// networks are merged with this one)
			if svcName == core.PrimaryService && route != nil {
				aliases := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
				core.SetMapValue(aliases, "aliases", core.ToYamlNode([]string{route.Alias}))
				networks := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
				core.SetMapValue(networks, core.ProxyNetworkKey, aliases)
				core.SetPathValue(root, []string{"services", svcName, "networks"}, networks)
			} else if svcName == core.PrimaryService {
				core.DeleteMapKey(core.FindMapValue(servicesNode, svcName), "networks")
			}
			// and publishes its port on loopback only (see loopbackPorts)
			if svcName == core.PrimaryService {
				core.DeleteMapKey(core.FindMapValue(servicesNode, svcName), "ports")
				behind := ""
				switch {
				case route != nil:
					behind = "the proxy routes the instance"
				case core.BehindLocalApache(accessAddress):
					behind = "an Apache on this machine serves the instance"
				}
				if behind != "" {
					ports, errPorts := loopbackPorts(core.FindMapValue(core.FindMapValue(compServicesNode, svcName), "ports"))
					switch {
					case errPorts != nil:
						core.LogWarn(errPorts, "The port of %s stays published on all interfaces, not on 127.0.0.1 only behind the proxy; write %s in %s as e.g. `4100:4000`", givenName, core.JoinKey("services", svcName, "ports"), core.ComposeFilename)
					case ports != nil:
						core.SetPathValue(root, []string{"services", svcName, "ports"}, ports)
						core.LogDecision(givenName, "port binding").Str("choice", "loopback").Str("reason", behind).
							Strs("ports", yamlScalars(ports)).Msgf("Publishing the port of %s on %s only: %s", givenName, core.LoopbackAddress, behind)
					}
				} else {
					core.LogDecision(givenName, "port binding").Str("choice", core.ComposeFilename).Str("reason", "no proxy routes the instance").
						Msgf("The port of %s is published as %s says: no proxy routes it", givenName, core.ComposeFilename)
				}
			}

			// If this (enabled) service's base depends_on references a
			// disabled service, override the merged depends_on to exclude
			// it. Docker Compose MERGES (unions) sequence fields like
			// depends_on across files by default, so writing a plain
			// filtered list here would just be re-unioned with the base
			// file's list and have no effect — e.g. disabling `spectra`
			// removes the service, but `eln`/`worker` still list it in
			// their base depends_on, and compose refuses to start with a
			// dangling reference ("service eln depends on undefined
			// service spectra"). The `!override` tag forces full
			// replacement instead of merge. Applies to every service with
			// a base list-form depends_on, not just eln/worker — e.g.
			// `spectra` itself depends on `msconvert`.
			if baseSvc := core.FindMapValue(compServicesNode, svcName); baseSvc != nil && baseSvc.Kind == yaml.MappingNode {
				if baseDepsNode := core.FindMapValue(baseSvc, "depends_on"); baseDepsNode != nil && baseDepsNode.Kind == yaml.SequenceNode {
					var filteredDeps []string
					changed := false
					for _, depNode := range baseDepsNode.Content {
						depName := depNode.Value
						depSvcVal := core.FindMapValue(servicesNode, depName)
						if depSvcVal != nil && (depSvcVal.Tag == "!override" || depSvcVal.Tag == "!reset") && depSvcVal.Value == "null" {
							changed = true
							continue
						}
						filteredDeps = append(filteredDeps, depName)
					}
					if changed {
						if depsNode := core.ToYamlNode(filteredDeps); depsNode != nil {
							depsNode.Tag = "!override"
							core.SetPathValue(root, []string{"services", svcName, "depends_on"}, depsNode)
						}
					}
				}
			}

			switch svcName {
			case core.PrimaryService, "worker":
				core.SetPathValue(root, []string{"services", svcName, "environment"}, core.ToYamlNode(envVars))
				volumes := []string{"./shared/log:/chemotion/app/log"}
				// eln's /backup is the instance's backup folder, where the
				// snapshot sets live: it replaces the release's
				// ./shared/backup (Compose merges volumes by target).
				if svcName == core.PrimaryService {
					volumes = append(volumes, core.BackupMountSource+":"+core.BackupMountTarget)
				}
				core.SetPathValue(root, []string{"services", svcName, "volumes"}, core.ToYamlNode(volumes))
			case "converter":
				convSecret := existingConvSecret
				if convSecret == "" {
					convSecret = details["converter_secret"]
				}
				if convSecret == "" {
					convSecret = core.GetNewPassword()
				}
				core.SetPathValue(root, []string{"services", svcName, "environment"}, core.ToYamlNode([]string{"SECRET_KEY=" + convSecret}))
				core.SetPathValue(root, []string{"services", svcName, "extra_hosts"}, core.ToYamlNode([]string{core.ConverterVocabularyHost + ":" + core.LoopbackAddress}))
			}
		}
	}

	// The image of each service: compose.yml's unless the model pins
	// another or the matrix replaces a known-bad one.
	applyImages(root, resolveImages(givenName, compServicesNode, models, true))

	// Privileges: chem_orc.yml's level, for the services left on.
	level := core.InstancePrivileges(givenName)
	if level == "" {
		level = core.PrivilegesStandard
	}
	// info when the keys differ from the file's before, else debug: the
	// file is written at every start
	keysBefore := privilegeSignature(servicesNode)
	hardened := applyPrivileges(servicesNode, compServicesNode, level)
	logLevel := zerolog.DebugLevel
	if privilegeSignature(servicesNode) != keysBefore {
		logLevel = zerolog.InfoLevel
	}
	decision := core.LogInstance(givenName, logLevel).Str("decision", "privileges").Str("choice", level).Str("file", core.OrcComposeFilename)
	if level == core.PrivilegesMinimal {
		decision.Strs("services", hardened).Msgf("%s: minimal privileges in %s for %s", givenName, core.OrcComposeFilename, strings.Join(hardened, ", "))
	} else {
		decision.Msgf("%s: standard privileges (the images' own): no privilege keys in %s", givenName, core.OrcComposeFilename)
	}

	// 5. Networks
	core.SetPathValue(root, []string{"networks", "chemotion"}, &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"})
	core.SetPathValue(root, []string{"networks", "chemotion", "labels"}, core.ToYamlNode(append([]string{core.ToSprintf("%s=%s", core.LabelProject, details["name"]), core.LabelManaged + "=true"}, core.InstallationLabels()...)))
	if route != nil {
		proxyNetwork := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		core.SetMapValue(proxyNetwork, "name", core.ToYamlNode(route.NetworkName))
		core.SetMapValue(proxyNetwork, "external", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"})
		core.SetPathValue(root, []string{"networks", core.ProxyNetworkKey}, proxyNetwork)
	} else {
		core.DeleteMapKey(core.FindMapValue(root, "networks"), core.ProxyNetworkKey)
	}
	// Per-link networks (opt-in) or compose.yml's shared one.
	applyNetworks(givenName, details["name"], core.WorkDir.Join(core.InstancesWord, name).String(), root, compServicesNode, servicesNode, route)

	// 6. Volumes
	compVolumesNode := core.FindMapValue(compRoot, "volumes")
	if compVolumesNode != nil && compVolumesNode.Kind == yaml.MappingNode {
		for i := 0; i < len(compVolumesNode.Content); i += 2 {
			volName := compVolumesNode.Content[i].Value
			volVal := compVolumesNode.Content[i+1]

			n := ""
			if volVal != nil && volVal.Kind == yaml.MappingNode {
				nNode := core.FindMapValue(volVal, "name")
				if nNode != nil {
					n = nNode.Value
				}
			}
			if n == "" && volName == "spectra" {
				n = "chemotion_spectra"
			}
			var finalName string
			if strings.HasPrefix(n, details["name"]) {
				finalName = n
			} else {
				finalName = details["name"] + "_" + n
			}

			core.SetPathValue(root, []string{"volumes", volName, "name"}, core.ToYamlNode(finalName))
			// A volume chemCLI 0.2 made keeps its label. A volume that doesn't
			// exist yet (every new instance) is the expected answer: the
			// query's failure is logged at debug only, and the volume gets
			// chemOrc's labels: the project, the managed marker and the
			// installation. A volume that exists keeps exactly the labels
			// it was made with (the managed marker and the installation
			// label only if it has them): Docker can't change a volume's
			// labels, and Compose offers to recreate (empty) a volume whose
			// labels differ from its file.
			labelKey := core.LabelProject
			managed := core.LabelManaged + "=true"
			installation := core.InstallationLabelValue()
			out, err := core.ExecCommand(nil, core.Virtualizer, "volume", "inspect", finalName,
				"--format", core.ToSprintf(`{{index .Labels "net.chemotion.cli.project"}}|{{index .Labels %q}}|{{index .Labels %q}}`, core.InstallationLabel, core.LabelManaged))
			switch {
			case err == nil:
				fields := strings.SplitN(strings.TrimSpace(string(out)), "|", 3)
				for len(fields) < 3 {
					fields = append(fields, "")
				}
				cliProject, madeWith, wasManaged := fields[0], fields[1], fields[2]
				if cliProject != "" {
					labelKey = "net.chemotion.cli.project"
				}
				installation = ""
				if madeWith != "" {
					installation = core.InstallationLabel + "=" + madeWith
				}
				managed = ""
				if wasManaged != "" {
					managed = core.LabelManaged + "=" + wasManaged
				}
			case !strings.Contains(strings.ToLower(string(out)), "no such volume"):
				core.LogWarn(err, "Could not look at the volume %s; it gets chemOrc's label.", finalName)
			}
			volumeLabels := []string{core.ToSprintf("%s=%s", labelKey, details["name"])}
			if managed != "" {
				volumeLabels = append(volumeLabels, managed)
			}
			if installation != "" {
				volumeLabels = append(volumeLabels, installation)
			}
			core.SetPathValue(root, []string{"volumes", volName, "labels"}, core.ToYamlNode(volumeLabels))
		}
	}

	if core.DryRun() {
		core.LogInfo("[DRY-RUN] WriteOverrideCompose would write %s", overridePath)
		return nil
	}
	if err := core.WriteYamlNode(overridePath, doc); err != nil {
		return err
	}
	// It holds the instance's SECRET_KEY_BASE and OTP_SECRET_KEY.
	if err := core.RestrictToOwner(overridePath); err != nil {
		return err
	}
	return nil
}

// yamlScalars are the values of a sequence of scalars.
func yamlScalars(node *yaml.Node) []string {
	var values []string
	for _, item := range node.Content {
		values = append(values, item.Value)
	}
	return values
}

// loopbackPorts is the eln port list for compose.orc.yml while the proxy
// routes the instance: compose.yml's mappings (base) bound to 127.0.0.1,
// tagged `!override` so it replaces that list instead of adding to it. The
// proxy reaches eln over their shared network; chemOrc's ping and an SSH
// tunnel to the instance use 127.0.0.1, so they keep working. A mapping
// that names an address already keeps it; the admin's compose.override.yml
// is merged after this, so a port bound there stands. Compose needs an IP
// here, not "localhost". nil when compose.yml publishes nothing; an error
// for an entry that isn't a short mapping with a fixed host port.
func loopbackPorts(base *yaml.Node) (*yaml.Node, error) {
	if base == nil || base.Kind != yaml.SequenceNode || len(base.Content) == 0 {
		return nil, nil
	}
	var mappings []string
	for _, entry := range base.Content {
		if entry.Kind != yaml.ScalarNode {
			return nil, core.ToError("an entry of %s is not in the short form `[address:]host-port:container-port`", core.JoinKey("services", core.PrimaryService, "ports"))
		}
		prefix, hostPort, suffix, err := core.SplitPortMapping(entry.Value)
		if err != nil {
			return nil, err
		}
		switch prefix {
		case "", "0.0.0.0:", "[::]:":
			prefix = core.LoopbackAddress + ":"
		}
		mappings = append(mappings, prefix+hostPort+suffix)
	}
	node := core.ToYamlNode(mappings)
	for _, item := range node.Content {
		item.Tag, item.Style = "!!str", yaml.DoubleQuotedStyle
	}
	node.Tag = "!override"
	return node, nil
}

// ServiceStatus is one service of an instance as the service model sees it.
// Image is what it runs (or would run), Default compose.yml's image and
// ImageWhy why it differs (ImagePinned, ImageKnownBad, ...).
type ServiceStatus struct {
	Name     string `json:"name"`
	Enabled  bool   `json:"enabled"`
	Image    string `json:"image,omitempty"`
	Default  string `json:"default_image,omitempty"`
	ImageWhy string `json:"image_why,omitempty"`
}

// instanceServiceFiles reads the services of an instance's compose.yml and
// of its compose.orc.yml (nil when it has none yet).
func instanceServiceFiles(givenName string) (compServices, orcServices *yaml.Node, err error) {
	name, err := core.InternalName(givenName)
	if err != nil {
		return nil, nil, err
	}
	compDoc, err := core.ReadYamlNode(core.WorkDir.Join(core.InstancesWord, name, core.ComposeFilename).String())
	if err != nil {
		return nil, nil, err
	}
	compServices = core.FindMapValue(compDoc.Content[0], "services")
	if compServices == nil || compServices.Kind != yaml.MappingNode {
		return nil, nil, core.ToError("no services found in %s", core.ComposeFilename)
	}
	if orcDoc, errOrc := core.ReadYamlNode(core.WorkDir.Join(core.InstancesWord, name, core.OrcComposeFilename).String()); errOrc == nil && len(orcDoc.Content) > 0 {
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
		services = append(services, ServiceStatus{Name: svcName, Enabled: enabled, Image: c.Image, Default: c.Default, ImageWhy: c.Why})
	}
	return services, nil
}

// ConfigureService turns a service of an instance on or off (spectra
// together with msconvert): it writes the service model to chem_orc.yml and
// generates compose.orc.yml from it. A service turned off that was on has
// its container stopped and removed first (removeServiceContainers), so it
// does not keep running.
func ConfigureService(givenName string, serviceName string, enable bool) error {
	_, err := ToggleService(givenName, serviceName, enable)
	return err
}

// ToggleService is ConfigureService with what it did beside the container
// side. It keeps the ELN's side in line with the service, as its row of
// core.ServiceElnLinks says (syncElnFile: pdftext's sds_text_service.yml
// gets an empty :url: while it is off and the image's value back when it is
// on), and says what stops working when a service goes off. The ELN reads its
// files at boot: a changed file means a restart is due.
func ToggleService(givenName string, serviceName string, enable bool) (res ServiceToggleResult, err error) {
	done := core.ActionStart("service configure", givenName)
	defer func() { done(err, recover()) }()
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
	models, err := core.ServiceModels(givenName)
	if err != nil {
		return res, err
	}
	// The ELN's file first: if it can't be written nothing else changes
	// (pdftext off without its file would answer 503 to every upload).
	for _, service := range companionsOf(serviceName) {
		if core.FindMapValue(compServices, service) == nil {
			continue
		}
		file, changed, errFile := syncElnFile(givenName, service, enable)
		if errFile != nil {
			return res, errFile
		}
		if file != "" {
			res.ElnFile, res.ElnFileChanged = file, res.ElnFileChanged || changed
		}
	}
	instanceDir := core.WorkDir.Join(core.InstancesWord, name).String()

	var turnedOff []string
	for _, service := range companionsOf(serviceName) {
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
	for _, service := range companionsOf(serviceName) {
		if core.FindMapValue(compServices, service) == nil {
			continue
		}
		m := models[service]
		m.Enabled = enable
		core.SetServiceModel(givenName, service, m)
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
		return res, err
	}
	if !enable && slices.Contains(turnedOff, serviceName) {
		if msg := warnServiceOff(givenName, serviceName); msg != "" {
			res.Warnings = append(res.Warnings, msg)
		}
	}
	return res, core.WriteConfig(false)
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

// dozzleURLLabel returns the label that gives Dozzle a link to the ELN's
// web page, "" unless publicURL is an absolute http or https address.
func dozzleURLLabel(publicURL string) string {
	u, err := url.Parse(publicURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return core.LabelDozzleURL + "=" + publicURL
}
