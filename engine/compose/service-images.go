package compose

import (
	"slices"
	"sort"

	"github.com/Chemotion/chemOrc/core"
	"github.com/rs/zerolog"
	"gopkg.in/yaml.v3"
)

// The image each service runs. compose.yml (the ELN release) names the
// default; the service model can pin another (core.ServiceModel.Image),
// and the matrix (matrix.go) says which images may run with that release
// and which are known bad. compose.orc.yml carries `image:` only for a
// service whose image differs from compose.yml's.
//
// Coupled services move only together: eln and worker
// share one image, so a pin of one needs the same pin of the other; db and
// dbupgrade (the data format) move only with a full ELN upgrade, so they
// take no pin but the matrix's own replacement of a known-bad image. No
// `unsupported` flag lifts that.

// Why a service runs the image it does (ImageChoice.Why).
const (
	ImageDefault   = "default"     // compose.yml's
	ImagePinned    = "pinned"      // the model's pin, allowed by the matrix
	ImageKnownBad  = "known bad"   // the matrix's replacement of a known-bad default
	ImagePinBack   = "pinned back" // the admin pinned a known-bad image explicitly
	ImageUnsupport = "unsupported" // a pin outside the matrix, accepted by the admin
	ImageRefused   = "pin refused" // the pin is not allowed; the matrix decides
)

// ImageChoice is the image a service of an instance runs and why.
type ImageChoice struct {
	Service string `json:"service"`
	Default string `json:"default"` // compose.yml's
	Image   string `json:"image"`   // what runs
	Why     string `json:"why"`
	Reason  string `json:"reason,omitempty"` // of a known-bad entry or a refusal
}

// coupledPairs are the services that move together.
var coupledPairs = map[string]string{
	core.PrimaryService:   core.ServiceWorker,
	core.ServiceWorker:    core.PrimaryService,
	core.ServiceDB:        core.ServiceDBUpgrade,
	core.ServiceDBUpgrade: core.ServiceDB,
}

// dataServices move only with a full ELN upgrade.
var dataServices = []string{core.ServiceDB, core.ServiceDBUpgrade}

// composeDefaults are the images of compose.yml's services, and the ELN
// version its eln image names.
func composeDefaults(compServices *yaml.Node) (images map[string]string, elnVersion string) {
	images = map[string]string{}
	if compServices == nil || compServices.Kind != yaml.MappingNode {
		return images, ""
	}
	for i := 0; i+1 < len(compServices.Content); i += 2 {
		if image := core.FindMapValue(compServices.Content[i+1], "image"); image != nil {
			images[compServices.Content[i].Value] = image.Value
		}
	}
	return images, core.ElnVersionFromImage(images[core.PrimaryService])
}

// pinProblem says why image may not be pinned for service, "" when it may:
// defaults are compose.yml's images, models the instance's service model
// (for the coupled partner's pin), row the matrix row of the ELN release
// (ok false: none).
func pinProblem(service, image string, unsupported bool, defaults map[string]string, models map[string]core.ServiceModel, row MatrixRelease, ok bool, elnVersion string) string {
	entry, inRow := row.Services[service]
	if slices.Contains(dataServices, service) {
		if ok && inRow {
			if bad, isBad := entry.KnownBadFor(defaults[service]); isBad && bad.Replacement == image {
				return ""
			}
		}
		return "db and dbupgrade change only with a full ELN upgrade"
	}
	if partner, coupled := coupledPairs[service]; coupled {
		if models[partner].Image != image {
			return core.ToSprintf("%s and %s share one image, so pin both to %s", service, partner, image)
		}
	}
	switch {
	case ok && inRow && entry.Allows(image):
		return ""
	case unsupported && coupledPairs[service] == "":
		return ""
	case !ok:
		return core.ToSprintf("the service matrix has no row for ELN %s", elnVersion)
	}
	return core.ToSprintf("%s is not in the service matrix for ELN %s", image, elnVersion)
}

// resolveImages decides the image of every service of compose.yml
// (compServices) from the model and the matrix, in compose.yml's order.
// With log, each choice that is not compose.yml's own image is a decision
// line, and the defaults are one line.
func resolveImages(givenName string, compServices *yaml.Node, models map[string]core.ServiceModel, log bool) []ImageChoice {
	defaults, elnVersion := composeDefaults(compServices)
	row, ok, source := matrixRow(elnVersion)
	var choices []ImageChoice
	var plain []string
	for i := 0; compServices != nil && i+1 < len(compServices.Content); i += 2 {
		service := compServices.Content[i].Value
		def := defaults[service]
		if def == "" {
			continue
		}
		c := ImageChoice{Service: service, Default: def, Image: def, Why: ImageDefault}
		m := models[service]
		entry := row.Services[service]
		bad, isBad := entry.KnownBadFor(def)
		isBad = isBad && ok
		switch {
		case m.Image == "" || (m.Image == def && !isBad):
			if isBad {
				c.Image, c.Why, c.Reason = bad.Replacement, ImageKnownBad, bad.Reason
			}
		case m.Image == def:
			c.Why, c.Reason = ImagePinBack, bad.Reason
		default:
			if problem := pinProblem(service, m.Image, m.Unsupported, defaults, models, row, ok, elnVersion); problem != "" {
				c.Why, c.Reason = ImageRefused, problem
				if isBad {
					c.Image = bad.Replacement
				}
			} else {
				c.Image, c.Why = m.Image, ImagePinned
				if !(ok && entry.Allows(m.Image)) {
					c.Why = ImageUnsupport
				}
			}
		}
		choices = append(choices, c)
		if log {
			logImageChoice(givenName, c, elnVersion, source)
		}
		if c.Why == ImageDefault {
			plain = append(plain, service)
		}
	}
	if log && len(plain) > 0 {
		core.LogDecision(givenName, "service image").Str("choice", ImageDefault).Strs("services", plain).Str("eln_version", elnVersion).Str("matrix", source).
			Msgf("The services of %s run the images of %s", givenName, core.ComposeFilename)
	}
	return choices
}

// logImageChoice writes the decision line of a choice that is not the
// default; a refusal and an unsupported pin are warnings the user sees.
func logImageChoice(givenName string, c ImageChoice, elnVersion, source string) {
	if c.Why == ImageDefault {
		return
	}
	level := zerolog.InfoLevel
	var msg string
	switch c.Why {
	case ImagePinned:
		msg = core.ToSprintf("%s of %s runs the pinned image %s (allowed by the service matrix for ELN %s)", c.Service, givenName, c.Image, elnVersion)
	case ImageKnownBad:
		msg = core.ToSprintf("%s of %s runs %s instead of %s, which is known bad with ELN %s: %s", c.Service, givenName, c.Image, c.Default, elnVersion, c.Reason)
	case ImagePinBack:
		msg = core.ToSprintf("%s of %s runs %s as pinned, though it is known bad with ELN %s: %s", c.Service, givenName, c.Image, elnVersion, c.Reason)
		level = zerolog.WarnLevel
	case ImageUnsupport:
		msg = core.ToSprintf("%s of %s runs %s, which the service matrix does not list for ELN %s (unsupported: true)", c.Service, givenName, c.Image, elnVersion)
		level = zerolog.WarnLevel
	case ImageRefused:
		msg = core.ToSprintf("The pin of %s of %s in %s is not used (%s); it runs %s", c.Service, givenName, core.DefaultConfigFilepath, c.Reason, c.Image)
		level = zerolog.WarnLevel
	}
	event := core.LogDecision(givenName, "service image")
	if level != zerolog.InfoLevel {
		event = core.LogInstance(givenName, level).Str("decision", "service image")
	}
	event.Str("service", c.Service).Str("choice", c.Why).Str("image", c.Image).Str("default", c.Default).
		Str("reason", c.Reason).Str("eln_version", elnVersion).Str("matrix", source).Msg(msg)
}

// ValidateServicePin says whether image may be pinned for a service of an
// instance (nil) or why not: it must be in the service matrix of the
// instance's ELN release (the default, an alternative or a known-bad
// replacement), or unsupported must be set; never for db and dbupgrade, and
// eln and worker only together. For the commands that set a pin.
func ValidateServicePin(givenName, service, image string, unsupported bool) error {
	compServices, _, err := instanceServiceFiles(givenName)
	if err != nil {
		return err
	}
	defaults, elnVersion := composeDefaults(compServices)
	if _, ok := defaults[service]; !ok {
		return core.ToError("%s has no service %s", givenName, service)
	}
	models, err := core.ServiceModels(givenName)
	if err != nil {
		return err
	}
	// the partner moves along: judge the pair as one
	if partner, coupled := coupledPairs[service]; coupled && !slices.Contains(dataServices, service) {
		m := models[partner]
		m.Image = image
		models[partner] = m
	}
	row, ok, _ := matrixRow(elnVersion)
	if problem := pinProblem(service, image, unsupported, defaults, models, row, ok, elnVersion); problem != "" {
		return core.ToError("cannot pin %s of %s to %s: %s", service, givenName, image, problem)
	}
	return nil
}

// ReconcilePins checks the pins of an instance against the compose.yml in
// its folder (after a full ELN upgrade, or for a new instance made from
// another): each pin the release's matrix doesn't allow moves to
// previous_image and is cleared, in Conf, with a decision line each. With
// dropUnsupported (an upgrade), unsupported pins go too. It returns the
// services changed, sorted; the caller writes the configuration.
func ReconcilePins(givenName string, dropUnsupported bool) ([]string, error) {
	compServices, _, err := instanceServiceFiles(givenName)
	if err != nil {
		return nil, err
	}
	defaults, elnVersion := composeDefaults(compServices)
	models, err := core.ServiceModels(givenName)
	if err != nil {
		return nil, err
	}
	row, ok, _ := matrixRow(elnVersion)
	var changed []string
	for service, m := range models {
		if m.Image == "" {
			continue
		}
		if bad, isBad := row.Services[service].KnownBadFor(defaults[service]); ok && isBad && bad.Replacement == m.Image {
			// what the matrix does by itself: following it keeps the
			// instance on the matrix when the entry goes again
			core.LogDecision(givenName, "service image").Str("service", service).Str("choice", "pin cleared").Str("image", m.Image).
				Str("reason", "the matrix replaces the known-bad image by itself").Msgf("%s of %s follows the service matrix instead of pinning %s", service, givenName, m.Image)
			m.Image = ""
			core.SetServiceModel(givenName, service, m)
			changed = append(changed, service)
			continue
		}
		problem := ""
		if m.Image != defaults[service] {
			problem = pinProblem(service, m.Image, m.Unsupported, defaults, models, row, ok, elnVersion)
		}
		if problem == "" && !(dropUnsupported && m.Unsupported) {
			continue
		}
		if problem == "" {
			problem = "an unsupported pin does not survive a full ELN upgrade"
		}
		core.LogInstance(givenName, zerolog.InfoLevel).Str("decision", "service image").Str("service", service).Str("choice", "pin dropped").
			Str("image", m.Image).Str("reason", problem).Str("eln_version", elnVersion).
			Msgf("%s of %s no longer runs its pinned image %s with ELN %s (%s); it follows the release.", service, givenName, m.Image, elnVersion, problem)
		m.PreviousImage, m.Image, m.Unsupported = m.Image, "", false
		core.SetServiceModel(givenName, service, m)
		changed = append(changed, service)
	}
	sort.Strings(changed)
	return changed, nil
}

// applyImages writes `image:` into compose.orc.yml (root) for each service
// whose chosen image differs from compose.yml's, and takes it out for the
// others. A service that is off gets nothing.
func applyImages(root *yaml.Node, choices []ImageChoice) {
	services := core.FindMapValue(root, "services")
	for _, c := range choices {
		node := core.FindMapValue(services, c.Service)
		if isNullOverride(node) {
			continue
		}
		if c.Image != c.Default {
			core.SetPathValue(root, []string{"services", c.Service, "image"}, core.ToYamlNode(c.Image))
			continue
		}
		if node != nil && node.Kind == yaml.MappingNode {
			core.DeleteMapKey(node, "image")
			if len(node.Content) == 0 && c.Service == core.ServiceDBUpgrade {
				core.DeleteMapKey(services, c.Service)
			}
		}
	}
}

// ImageChange is a service whose image in compose.orc.yml is not the one
// the model and the matrix choose now (a newer matrix lists its image as
// known bad, say): rewriting compose.orc.yml and restarting changes it.
type ImageChange struct {
	ImageChoice
	Current string `json:"current"` // what compose.orc.yml (or compose.yml) names now
}

// PendingImageChanges are the services of an instance whose image changes
// at the next generation of compose.orc.yml. Services that are off are
// left out.
func PendingImageChanges(givenName string) ([]ImageChange, error) {
	compServices, orcServices, err := instanceServiceFiles(givenName)
	if err != nil {
		return nil, err
	}
	models, err := core.ServiceModels(givenName)
	if err != nil {
		return nil, err
	}
	var changes []ImageChange
	for _, c := range resolveImages(givenName, compServices, models, false) {
		node := core.FindMapValue(orcServices, c.Service)
		if isNullOverride(node) {
			continue
		}
		if enabled, _ := serviceEnabled(models, orcServices, c.Service); !enabled {
			continue
		}
		current := c.Default
		if image := core.FindMapValue(node, "image"); image != nil && image.Value != "" {
			current = image.Value
		}
		if current != c.Image {
			changes = append(changes, ImageChange{ImageChoice: c, Current: current})
		}
	}
	return changes, nil
}
