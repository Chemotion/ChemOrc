package compose

import (
	"slices"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	vercompare "github.com/hashicorp/go-version"
	"github.com/rs/zerolog"
	"go.yaml.in/yaml/v3"
)

// Per-service versions (`instance settings services list|version|rollback`):
// a service gets another image the matrix allows for its ELN release, or the
// one it ran before, without a full ELN upgrade. Each change: check the image
// (ValidateServicePin), make sure it is on the host (pull it; air-gapped: it
// must be there already, from a parcel), write the model, regenerate
// compose.orc.yml, recreate only that service (eln and worker together),
// wait for it to be healthy, and go back to the image it ran before when it
// doesn't get there. Companions hold no data, so no snapshot is taken; db and
// dbupgrade (the data format) move only with a full ELN upgrade.

// ServiceRuntime is the state of a service's container: State as Docker
// says it (running, exited, restarting, created; "" without a container) and
// Health (healthy, unhealthy, starting; "" without a healthcheck).
type ServiceRuntime struct {
	State  string `json:"state"`
	Health string `json:"health,omitempty"`
	// container is its container's ID, when Docker said it.
	container string
}

// ServiceOption is an image the matrix allows for a service: the default, an
// alternative or the replacement of a known-bad image. Relation compares it
// with the image the service runs: "current", "newer", "older" or "" (no
// version to compare).
type ServiceOption struct {
	Image    string `json:"image"`
	Product  string `json:"product,omitempty"`
	Kind     string `json:"kind"` // "default", "alternative", "replacement"
	Relation string `json:"relation,omitempty"`
}

// ServiceDetail is one service as `services list` and the dashboard show it.
type ServiceDetail struct {
	ServiceStatus
	Purpose       string          `json:"purpose,omitempty"` // what the service is for (core.ServicePurpose)
	Product       string          `json:"product,omitempty"` // of the image it runs, when the matrix knows it
	Pin           string          `json:"pin,omitempty"`     // the model's image ("" follows the matrix)
	PreviousImage string          `json:"previous_image,omitempty"`
	Unsupported   bool            `json:"unsupported,omitempty"`
	ImageReason   string          `json:"image_reason,omitempty"`
	MovesWith     []string        `json:"moves_with,omitempty"` // the services a version change moves together
	Movable       bool            `json:"movable"`              // false: only a full ELN upgrade changes it
	Stops         string          `json:"stops,omitempty"`      // what stops working without it (core.ServiceElnLinks)
	GoesWith      string          `json:"goes_with,omitempty"`  // the service this one is switched on and off with (it has no switch of its own)
	Optional      bool            `json:"optional"`             // has a row in core.ServiceElnLinks: can be turned off
	File          string          `json:"file,omitempty"`       // the ELN config file the service is linked to (core.ServiceElnLinks), editable by `instance settings config`
	Options       []ServiceOption `json:"options"`
	Runtime       ServiceRuntime  `json:"runtime"`
}

// ServiceChangeResult is what a version change or rollback did.
type ServiceChangeResult struct {
	Services        []string `json:"services"`
	From            string   `json:"from"`
	To              string   `json:"to"`
	Applied         bool     `json:"applied"` // the containers were recreated (the instance runs)
	Healthy         bool     `json:"healthy"`
	RolledBack      bool     `json:"rolledBack"`
	RollbackHealthy bool     `json:"rollbackHealthy"`
	Snapshot        string   `json:"snapshot,omitempty"` // the stamp of the snapshot taken before (eln and worker)
	Message         string   `json:"message"`
	Warnings        []string `json:"warnings"`
}

// imageOnHost says whether an image is in the local Docker cache; the seam
// tests stub.
var imageOnHost = func(image string) bool {
	_, err := core.ExecCommand(nil, core.Virtualizer, "image", "inspect", "--format", "{{.Id}}", image)
	return err == nil
}

// serviceStates reads the state of the containers of an instance, by
// service (one `ps` call); the seam tests stub.
var serviceStates = func(givenName string) (map[string]ServiceRuntime, error) {
	out, err := core.ExecCommand(nil, core.Virtualizer, "ps", "-a",
		"--filter", "label="+core.LabelProject+"="+core.GetInternalName(givenName),
		"--format", `{{.Label "`+core.LabelComposeService+`"}}`+"\t{{.State}}\t{{.Status}}\t{{.ID}}")
	if err != nil {
		return nil, err
	}
	states := parseServiceStates(string(out))
	// Docker's "unhealthy" is wrong while the ELN image prepares its start
	for service, rt := range states {
		if rt.Health == "unhealthy" && rt.State == "running" && StartupPhase(givenName, service) != "" {
			rt.Health = "starting"
			states[service] = rt
		}
	}
	return states, nil
}

// ServiceStarting reports whether the instance's service is up but its health
// check has not passed yet ("Up 5 seconds (health: starting)"). A question
// Docker cannot answer counts as "no".
func ServiceStarting(givenName, service string) bool {
	states, err := serviceStates(givenName)
	if err != nil {
		core.LogDebugErr(err, "Could not read the state of the services of %s", givenName)
		return false
	}
	return states[service].Health == "starting"
}

// parseServiceStates reads `ps` lines "<service>\t<state>\t<status>\t<ID>";
// the health is in the status ("Up 3 minutes (healthy)").
func parseServiceStates(out string) map[string]ServiceRuntime {
	states := map[string]ServiceRuntime{}
	for line := range strings.SplitSeq(out, "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), "\t", 4)
		if len(parts) < 2 || parts[0] == "" {
			continue
		}
		rt := ServiceRuntime{State: strings.ToLower(parts[1])}
		if len(parts) == 4 {
			rt.container = strings.TrimSpace(parts[3])
		}
		if len(parts) >= 3 {
			switch status := parts[2]; {
			case strings.Contains(status, "(unhealthy)"):
				rt.Health = "unhealthy"
			case strings.Contains(status, "(healthy)"):
				rt.Health = "healthy"
			case strings.Contains(status, "(health: starting)"):
				rt.Health = "starting"
			}
		}
		states[parts[0]] = rt
	}
	return states
}

// tagVersion is the version in an image's tag ("spectra-4.0.1" → 4.0.1), or
// nil.
func tagVersion(image string) *vercompare.Version {
	tag := core.ImageTag(image)
	if _, after, found := strings.CutLast(tag, "-"); found {
		tag = after
	}
	v, err := vercompare.NewVersion(tag)
	if err != nil {
		return nil
	}
	return v
}

// productOf is the product (name and version) of an image in a matrix
// service entry, nil when unknown.
func productOf(entry MatrixService, image string) *MatrixProduct {
	if entry.Image == image {
		return entry.Product
	}
	for _, alt := range entry.Alternatives {
		if alt.Image == image {
			return alt.Product
		}
	}
	return nil
}

func productText(p *MatrixProduct) string {
	if p == nil {
		return ""
	}
	return p.Name + " " + p.Version
}

// relation compares option with current: by product version when both have
// one, else by the version in their tags.
func relation(entry MatrixService, option, current string) string {
	if option == current {
		return "current"
	}
	var a, b *vercompare.Version
	if po, pc := productOf(entry, option), productOf(entry, current); po != nil && pc != nil {
		a, _ = vercompare.NewVersion(po.Version)
		b, _ = vercompare.NewVersion(pc.Version)
	}
	if a == nil || b == nil || a.Equal(b) {
		a, b = tagVersion(option), tagVersion(current)
	}
	switch {
	case a == nil || b == nil:
		return ""
	case a.GreaterThan(b):
		return "newer"
	case a.LessThan(b):
		return "older"
	}
	return ""
}

// serviceOptions are the images the matrix allows for a service, default
// first.
func serviceOptions(entry MatrixService, current string) []ServiceOption {
	options := []ServiceOption{}
	seen := map[string]bool{}
	add := func(image, kind string) {
		if image == "" || seen[image] {
			return
		}
		if _, bad := entry.KnownBadFor(image); bad {
			return
		}
		seen[image] = true
		options = append(options, ServiceOption{Image: image, Product: productText(productOf(entry, image)), Kind: kind, Relation: relation(entry, image, current)})
	}
	add(entry.Image, "default")
	for _, alt := range entry.Alternatives {
		add(alt.Image, "alternative")
	}
	for _, bad := range entry.KnownBad {
		add(bad.Replacement, "replacement")
	}
	return options
}

// movingServices are the services a version change of service moves: eln and
// worker together; nil for db and dbupgrade, which move only with a full ELN
// upgrade. Only services compose.yml has.
func movingServices(compServices *yaml.Node, service string) []string {
	if slices.Contains(dataServices, service) {
		return nil
	}
	services := []string{service}
	if partner, coupled := coupledPairs[service]; coupled && core.FindMapValue(compServices, partner) != nil {
		services = []string{core.PrimaryService, core.ServiceWorker}
	}
	return services
}

// ListServiceDetails lists every service of the instance's compose.yml but
// the dbupgrade one-off, with its image, the matrix's options, its pin and
// its container's state. A failed `ps` leaves the states empty.
func ListServiceDetails(givenName string) ([]ServiceDetail, error) {
	compServices, orcServices, err := instanceServiceFiles(givenName)
	if err != nil {
		return nil, err
	}
	models, err := core.ServiceModels(givenName)
	if err != nil {
		return nil, err
	}
	_, elnVersion := composeDefaults(compServices)
	row, _, _ := matrixRow(elnVersion)
	choices := map[string]ImageChoice{}
	for _, c := range resolveImages(givenName, compServices, models, false) {
		choices[c.Service] = c
	}
	states, errStates := serviceStates(givenName)
	if errStates != nil {
		core.LogDebugErr(errStates, "Could not read the containers of %s", givenName)
	}
	var names []string
	for i := 0; i+1 < len(compServices.Content); i += 2 {
		names = append(names, compServices.Content[i].Value)
	}
	var details []ServiceDetail
	for i := 0; i+1 < len(compServices.Content); i += 2 {
		service := compServices.Content[i].Value
		if service == core.ServiceDBUpgrade {
			continue
		}
		enabled, _ := serviceEnabled(models, orcServices, service)
		c := choices[service]
		m := models[service]
		entry := row.Services[service]
		d := ServiceDetail{
			Name: service, Enabled: enabled, Image: c.Image, Default: c.Default, ImageWhy: c.Why,
			Product:       productText(productOf(entry, c.Image)),
			Pin:           m.Image,
			PreviousImage: m.PreviousImage,
			Unsupported:   m.Unsupported,
			ImageReason:   c.Reason,
			Purpose:       core.ServicePurpose(service),
			GoesWith:      goesWith(service, names),
			Stops:         core.ServiceStops(service),
			Options:       serviceOptions(entry, c.Image),
			Runtime:       states[service],
		}
		host := service
		if d.GoesWith != "" {
			host = d.GoesWith
		}
		d.setUse(givenName, host, models)
		if link, ok := core.ServiceElnLinkFor(service); ok {
			d.Optional, d.File = true, link.File
		}
		if moving := movingServices(compServices, service); moving != nil {
			d.Movable = true
			if len(moving) > 1 {
				d.MovesWith = moving
			}
		}
		details = append(details, d)
	}
	// the core services in compose order, then the optional ones in the
	// order of core.ServiceElnLinks
	rank := func(d ServiceDetail) int {
		for i, l := range core.ServiceElnLinks {
			if l.Service == d.Name {
				return i + 1
			}
		}
		return 0
	}
	slices.SortStableFunc(details, func(a, b ServiceDetail) int { return rank(a) - rank(b) })
	return details, nil
}

// ResolveServiceTarget is the image target names for a service: an image of
// the matrix's options as it is, or the option whose product version or tag
// version is target ("1.6.0", "v1.6.0", "4.0.1"). Anything else with a ":"
// is taken as an image (an unsupported pin, which the caller must allow).
func ResolveServiceTarget(givenName, service, target string) (string, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return "", core.ToError("name an image or a version for %s", service)
	}
	compServices, _, err := instanceServiceFiles(givenName)
	if err != nil {
		return "", err
	}
	defaults, elnVersion := composeDefaults(compServices)
	if _, ok := defaults[service]; !ok {
		return "", core.ToError("%s has no service %s", givenName, service)
	}
	row, _, _ := matrixRow(elnVersion)
	entry := row.Services[service]
	options := serviceOptions(entry, "")
	if entry.Image == "" {
		options = []ServiceOption{{Image: defaults[service], Kind: "default"}}
	}
	for _, o := range options {
		if o.Image == target {
			return o.Image, nil
		}
	}
	want, errVersion := vercompare.NewVersion(strings.TrimPrefix(target, "v"))
	if errVersion == nil {
		for _, o := range options {
			if p := productOf(entry, o.Image); p != nil {
				if v, err := vercompare.NewVersion(p.Version); err == nil && v.Equal(want) {
					return o.Image, nil
				}
			}
		}
		for _, o := range options {
			if v := tagVersion(o.Image); v != nil && v.Equal(want) {
				return o.Image, nil
			}
		}
	}
	if strings.Contains(target, ":") {
		return target, nil
	}
	var allowed []string
	for _, o := range options {
		allowed = append(allowed, o.Image)
	}
	return "", core.ToError("no image of %s in the service matrix for ELN %s holds version %s; allowed: %s (or name an image with --unsupported)", service, elnVersion, target, strings.Join(allowed, ", "))
}

// ChangeServiceVersion gives a service of an instance the image target names
// (ResolveServiceTarget): eln and worker together, never db or dbupgrade. A
// pin outside the service matrix needs unsupported. See applyServiceImage
// for what happens then.
func ChangeServiceVersion(givenName, service, target string, unsupported bool) (res ServiceChangeResult, err error) {
	done := core.ActionStart("service version", givenName)
	defer func() { done(err, recover()) }()
	defer core.HoldInterrupt("change of a service of " + givenName)(&err)
	image, err := ResolveServiceTarget(givenName, service, target)
	if err != nil {
		return res, err
	}
	return changeServiceImage(givenName, service, image, unsupported, "version")
}

// RollbackService gives a service back the image it ran before its last
// change (previous_image), the same way as a version change.
func RollbackService(givenName, service string, unsupported bool) (res ServiceChangeResult, err error) {
	done := core.ActionStart("service rollback", givenName)
	defer func() { done(err, recover()) }()
	defer core.HoldInterrupt("change of a service of " + givenName)(&err)
	models, err := core.ServiceModels(givenName)
	if err != nil {
		return res, err
	}
	previous := models[service].PreviousImage
	if previous == "" {
		return res, core.ToError("%s of %s has no previous image to go back to", service, givenName)
	}
	return changeServiceImage(givenName, service, previous, unsupported, "rollback")
}

// changeServiceImage checks image for service, works out the new model and
// applies it.
func changeServiceImage(givenName, service, image string, unsupported bool, action string) (ServiceChangeResult, error) {
	var res ServiceChangeResult
	compServices, _, err := instanceServiceFiles(givenName)
	if err != nil {
		return res, err
	}
	services := movingServices(compServices, service)
	if services == nil {
		return res, core.ToError("%s of %s changes only with a full ELN upgrade (`instance upgrade`): it holds the data format", service, givenName)
	}
	if err := ValidateServicePin(givenName, service, image, unsupported); err != nil {
		return res, err
	}
	models, err := core.ServiceModels(givenName)
	if err != nil {
		return res, err
	}
	defaults, elnVersion := composeDefaults(compServices)
	row, ok, _ := matrixRow(elnVersion)
	choices := map[string]ImageChoice{}
	for _, c := range resolveImages(givenName, compServices, models, false) {
		choices[c.Service] = c
	}
	current := choices[service].Image
	res = ServiceChangeResult{Services: services, From: current, To: image, Warnings: []string{}}
	if current == image {
		res.Message = core.ToSprintf("%s of %s runs %s already; nothing to change.", service, givenName, image)
		core.LogDecision(givenName, "service "+action).Str("service", service).Str("choice", "nothing to do").Str("image", image).Msg(res.Message)
		return res, nil
	}
	before := map[string]core.ServiceModel{}
	after := map[string]core.ServiceModel{}
	for _, s := range services {
		m, had := models[s]
		if !had {
			m.Enabled = true
		}
		before[s] = models[s]
		if !had {
			before[s] = core.ServiceModel{Enabled: true} // no entry of its own: enabled
		}
		_, defaultBad := row.Services[s].KnownBadFor(defaults[s])
		m.PreviousImage = choices[s].Image
		m.Image = image
		if image == defaults[s] && !(ok && defaultBad) {
			m.Image = "" // the default: follow the matrix again
		}
		m.Unsupported = unsupported && !(ok && row.Services[s].Allows(image))
		after[s] = m
	}
	allowed := "in the service matrix for ELN " + elnVersion
	if after[service].Unsupported {
		allowed = "outside the service matrix (unsupported, accepted by the admin)"
	}
	core.LogInstance(givenName, zerolog.InfoLevel).Str("decision", "service "+action).Strs("services", services).Str("from", current).Str("to", image).
		Bool("unsupported", after[service].Unsupported).Str("eln_version", elnVersion).
		Msgf("%s of %s: %s → %s (%s)", strings.Join(services, " and "), givenName, current, image, allowed)
	return applyServiceImage(givenName, services, before, after, res)
}

// writeServiceModels records models in chem_orc.yml and regenerates
// compose.orc.yml from them: both or neither.
func writeServiceModels(givenName string, models map[string]core.ServiceModel) error {
	name := core.GetInternalName(givenName)
	return core.UpdateConfig(func(c *core.ConfigChange) error {
		for service, m := range models {
			c.KeepSetting(core.ServiceModelKey(givenName, service))
			core.SetServiceModel(givenName, service, m)
		}
		if err := c.KeepFile(core.WorkPath(core.InstancesWord, name, core.OrcComposeFilename)); err != nil {
			return err
		}
		details := map[string]string{"name": name}
		if inst, errInst := core.GetInstance(givenName); errInst == nil {
			details["accessAddress"] = inst.AccessAddress
		}
		return WriteOverrideCompose(givenName, details)
	})
}

// SnapshotBeforeELN takes a full snapshot of an instance before its eln and
// worker get another image, and returns its stamp. The backup package, which
// imports this one, sets it.
var SnapshotBeforeELN = func(string) (stamp string, err error) {
	return "", core.ToError("no snapshot can be taken here")
}

// applyServiceImage applies a new model (after) of services:
//  1. the image must be on the host when air-gapped (else nothing changes);
//     for eln and worker a full snapshot is taken (if that fails, nothing
//     changes), before the model is written, so that it holds the image
//     before too;
//  2. the model is written (previous_image holds the image before) and
//     compose.orc.yml regenerated;
//  3. that image is pulled (not when air-gapped);
//  4. if the instance runs: `compose up -d --no-deps` of services only;
//  5. wait until they are healthy (running, without a healthcheck), at most
//     core.ServiceHealthTimeout;
//  6. if they don't get there: the model before is written back and the
//     services recreated on their old image, and the error says so. eln and
//     worker stay on the new image instead: it may have changed the database
//     already (or still be at it), so going back is the admin's decision.
//
// Every step is a decision line; pull, up and the waits are timed.
func applyServiceImage(givenName string, services []string, before, after map[string]core.ServiceModel, res ServiceChangeResult) (ServiceChangeResult, error) {
	image := res.To
	instanceDir := core.WorkPath(core.InstancesWord, core.GetInternalName(givenName))
	if core.DryRun() {
		if slices.Contains(services, core.PrimaryService) {
			core.LogInfo("[DRY-RUN] would take a snapshot of %s first", givenName)
		}
		res.Message = core.ToSprintf("[DRY-RUN] would give %s of %s the image %s (previous_image %s), regenerate %s, pull it and recreate the service", strings.Join(services, " and "), givenName, image, res.From, core.OrcComposeFilename)
		core.LogInfo("%s", res.Message)
		return res, nil
	}
	// before the snapshot and the record of the new image
	if err := checkOrcFile(givenName, core.GetInternalName(givenName)); err != nil {
		return res, err
	}
	airgapped := core.Airgapped()
	source := core.LogDecision(givenName, "service image source").Str("image", image)
	if airgapped {
		if !imageOnHost(image) {
			source.Str("choice", "refused").Str("reason", "air-gapped and not on this host").Msg("The image is not on this host")
			return res, core.ToError("this installation is air-gapped and %s is not on this host, so %s won't pull it; nothing was changed. On a machine with network access run `system maintain parcel image %s --out <file>`, bring the parcel over, load it with `system maintain parcel load <file>`, then try again", image, core.NameCLI, image)
		}
		source.Str("choice", "on host").Str("reason", "air-gapped: no pull").Msg("Using the image already on this host")
	} else {
		source.Str("choice", "pull").Msg("Pulling the image")
	}

	if slices.Contains(services, core.PrimaryService) {
		core.LogInfo("Taking a snapshot of %s before changing the image of %s...", givenName, strings.Join(services, " and "))
		stamp, err := SnapshotBeforeELN(givenName)
		if err != nil {
			return res, core.ToError("the snapshot before changing the image of %s failed, nothing was changed: %w", strings.Join(services, " and "), err)
		}
		res.Snapshot = stamp
	}

	if err := writeServiceModels(givenName, after); err != nil {
		return res, core.ToError("could not write the new image of %s into %s: %w", strings.Join(services, " and "), core.OrcComposeFilename, err)
	}

	if !airgapped {
		timed := core.TimeStep(givenName, "pull "+image)
		errPull := core.CallVirtualizerDir(instanceDir, []string{"pull", image})
		timed(errPull)
		if errPull != nil {
			if errBack := writeServiceModels(givenName, before); errBack != nil {
				core.LogWarn(errBack, "Could not write the services of %s back as they were", givenName)
			}
			return res, core.ToError("could not pull %s; %s keeps %s, nothing else was changed: %w", image, strings.Join(services, " and "), res.From, errPull)
		}
	}

	states, errStates := serviceStates(givenName)
	running := false
	for _, s := range services {
		if states[s].State == "running" || states[s].State == "restarting" {
			running = true
		}
	}
	if errStates != nil || !running {
		reason := "the instance is not running"
		if errStates != nil {
			reason = "its containers can't be read: " + errStates.Error()
		}
		core.LogDecision(givenName, "service recreate").Strs("services", services).Str("choice", "next start").Str("reason", reason).
			Msg("Not recreating the services now")
		res.Message = core.ToSprintf("%s of %s will run %s from the instance's next start (%s).", strings.Join(services, " and "), givenName, image, reason)
		res.Warnings = append(res.Warnings, pinnedPrivilegeWarnings(givenName)...)
		return res, nil
	}

	res.Applied = true
	healthy, why := recreateServices(givenName, instanceDir, services)
	if healthy {
		res.Healthy = true
		res.Message = core.ToSprintf("%s of %s now runs %s and is healthy. `instance settings services rollback %s` goes back to %s.", strings.Join(services, " and "), givenName, image, services[0], res.From)
		res.Warnings = append(res.Warnings, pinnedPrivilegeWarnings(givenName)...)
		core.LogDecision(givenName, "service health").Strs("services", services).Str("choice", "healthy").Str("image", image).Msg(res.Message)
		return res, nil
	}

	// 6. eln and worker stay, the others go back to what ran before
	if slices.Contains(services, core.PrimaryService) {
		core.LogInstance(givenName, zerolog.WarnLevel).Str("decision", "service rollback").Str("choice", "none").Strs("services", services).
			Str("image", image).Str("previous", res.From).Str("reason", "the new image may have changed the database").Str("health", why).
			Msgf("%s of %s did not get healthy on %s (%s); not going back on its own.", strings.Join(services, " and "), givenName, image, why)
		res.Message = core.ToSprintf("%s of %s now run %s, but did not get healthy (%s). They were not rolled back, because the new image may have changed the database already. `instance check logs` shows why. The snapshot %s, taken before the change, is the way back to %s with the database as it was: `instance backup restore %s --name %s`.",
			strings.Join(services, " and "), givenName, image, why, res.Snapshot, res.From, res.Snapshot, givenName)
		return res, core.ToError("%s", res.Message)
	}
	core.LogInstance(givenName, zerolog.WarnLevel).Str("decision", "service rollback").Str("choice", "automatic").Strs("services", services).
		Str("image", image).Str("back_to", res.From).Str("reason", why).
		Msgf("%s of %s did not get healthy on %s (%s); going back to %s.", strings.Join(services, " and "), givenName, image, why, res.From)
	res.RolledBack = true
	if err := writeServiceModels(givenName, before); err != nil {
		return res, core.ToError("%s of %s did not get healthy on %s (%s), and its previous image %s could not be written back: %w", strings.Join(services, " and "), givenName, image, why, res.From, err)
	}
	backHealthy, backWhy := recreateServices(givenName, instanceDir, services)
	res.RollbackHealthy = backHealthy
	state := "is healthy again"
	if !backHealthy {
		state = "is not healthy either (" + backWhy + "); check `instance check logs`"
	}
	core.LogDecision(givenName, "service health").Strs("services", services).Str("choice", "rolled back").Str("image", res.From).Bool("healthy", backHealthy).Msg(state)
	res.Message = core.ToSprintf("%s of %s did not get healthy on %s (%s). It was rolled back to %s and %s.", strings.Join(services, " and "), givenName, image, why, res.From, state)
	return res, core.ToError("%s", res.Message)
}

// recreateServices runs `compose up -d --no-deps` for services and waits for
// them to be healthy; why says what went wrong when not.
func recreateServices(givenName, instanceDir string, services []string) (healthy bool, why string) {
	timed := core.TimeStep(givenName, "compose up "+strings.Join(services, " "))
	errUp := core.CallVirtualizerDir(instanceDir, append([]string{"compose", "up", "-d", "--no-deps"}, services...))
	timed(errUp)
	if errUp != nil {
		return false, "compose up failed: " + errUp.Error()
	}
	timedWait := core.TimeStep(givenName, "wait for "+strings.Join(services, " "))
	stop := func() {}
	if slices.Contains(services, core.PrimaryService) {
		stop = WatchStartup(givenName)
	}
	healthy, why = waitServicesHealthy(givenName, services, core.ServiceHealthTimeout)
	stop()
	if healthy {
		timedWait(nil)
	} else {
		timedWait(core.ToError("%s", why))
	}
	return healthy, why
}

// waitServicesHealthy polls the containers of services until each is
// healthy, or running for core.ServiceRunSettle when it has no
// healthcheck. Unhealthy, exited or dead fail at once; anything else fails
// after timeout, which starts again after an ELN that was still preparing its
// start (WaitWhilePreparing).
func waitServicesHealthy(givenName string, services []string, timeout time.Duration) (bool, string) {
	deadline := time.Now().Add(timeout)
	runningSince := map[string]time.Time{}
	last := "no container"
	for {
		states, err := serviceStates(givenName)
		ready := 0
		for _, s := range services {
			rt := ServiceRuntime{}
			if err == nil {
				rt = states[s]
			}
			switch {
			case rt.Health == "unhealthy":
				return false, s + " is unhealthy"
			case rt.State == "exited" || rt.State == "dead":
				return false, s + " " + rt.State
			case rt.Health == "healthy":
				ready++
			case rt.Health == "" && rt.State == "running":
				if runningSince[s].IsZero() {
					runningSince[s] = time.Now()
				}
				if time.Since(runningSince[s]) >= core.ServiceRunSettle {
					ready++
				}
			default:
				delete(runningSince, s)
				if last = s + " is " + strings.TrimSpace(rt.State+" "+rt.Health); rt.State == "" && rt.Health == "" {
					last = s + " has no container"
				}
			}
		}
		if ready == len(services) {
			return true, ""
		}
		if core.StopWaiting() {
			return false, "the wait was stopped"
		}
		if time.Now().After(deadline) {
			if slices.Contains(services, core.PrimaryService) && WaitWhilePreparing(givenName) {
				deadline = time.Now().Add(timeout)
				continue
			}
			return false, core.ToSprintf("not healthy within %s (%s)", timeout, last)
		}
		time.Sleep(core.PingInterval)
	}
}

// pinWarnings are, for the services with minimal privileges (merged),
// those running an image other than the one their set in
// core.PrivilegeSets was determined for: they keep that set, which may
// not fit. A set is determined for one image and a pin is rare, so it
// warns.
func pinWarnings(givenName string, merged []string) []string {
	compServices, _, err := instanceServiceFiles(givenName)
	if err != nil {
		return nil
	}
	models, err := core.ServiceModels(givenName)
	if err != nil {
		return nil
	}
	var warnings []string
	for _, c := range resolveImages(givenName, compServices, models, false) {
		// compose.yml's own image is the release test's business
		// (TestPrivilegeSetsMatchThePayload), not a pin's
		if !slices.Contains(merged, c.Service) || c.Image == c.Default {
			continue
		}
		for _, set := range core.PrivilegeSets {
			if set.Service == c.Service && !set.InPayload && set.Image != c.Image {
				warnings = append(warnings, core.ToSprintf("%s runs %s: %s; it keeps the set found for %s", c.Service, c.Image, PinPrivilegesWarning, set.Image))
			}
		}
	}
	return warnings
}

// PinPrivilegesWarning is said for a pinned image without its own set of
// minimal privileges.
const PinPrivilegesWarning = "privileges not determined for this image; re-run privilege determination"

// pinnedPrivilegeWarnings are pinWarnings of an instance with minimal
// privileges, each also a warning line; nil with standard privileges.
func pinnedPrivilegeWarnings(givenName string) []string {
	state, err := ReadPrivileges(givenName)
	if err != nil || state.Level != core.PrivilegesMinimal {
		return nil
	}
	var warnings []string
	for _, w := range state.Warnings {
		if strings.Contains(w, PinPrivilegesWarning) {
			warnings = append(warnings, w)
			core.LogInstance(givenName, zerolog.WarnLevel).Str("decision", "privileges").Str("kind", "image not determined").Msgf("%s: %s", givenName, w)
		}
	}
	return warnings
}
