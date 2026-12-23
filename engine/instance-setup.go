package engine

import (
	"encoding/json"
	"slices"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
)

// DetailDeferSetup: "true" when InstanceCreate leaves the download of the
// images and the making of the containers to InstanceSetup, so the new
// instance exists at once.
const DetailDeferSetup = "deferSetup"

// OptionalService is a service of the ELN's compose file that an instance
// works without (core.ServiceElnLinks), for the choice made when a new
// instance is created. Its download size is not known without asking a
// registry, so none is given.
type OptionalService struct {
	Name    string `json:"name"`
	Purpose string `json:"purpose"`
}

// OptionalServices lists the services a new instance may be made without.
func OptionalServices() []OptionalService {
	out := make([]OptionalService, 0, len(core.ServiceElnLinks))
	for _, l := range core.ServiceElnLinks {
		out = append(out, OptionalService{Name: l.Service, Purpose: l.Purpose})
	}
	return out
}

// ServiceModelWithout is the DetailServiceModel of a new instance that is
// made without the named optional services: they start switched off, as if
// they were turned off later, and their images are not downloaded. "" when
// none is named. A core service or an unknown name is refused.
func ServiceModelWithout(skipped []string) (string, error) {
	if len(skipped) == 0 {
		return "", nil
	}
	model := map[string]core.ServiceModel{}
	for _, s := range skipped {
		if !slices.ContainsFunc(core.ServiceElnLinks, func(l core.ServiceElnLink) bool { return l.Service == s }) {
			return "", core.ToError("%q is not a service that can be left out", s)
		}
		model[s] = core.ServiceModel{Enabled: false}
	}
	raw, err := json.Marshal(model)
	if err != nil {
		return "", core.ToError("cannot record the services left out: %w", err)
	}
	return string(raw), nil
}

// InstanceSetup downloads the images a created instance still lacks and
// makes its containers, without starting it: what InstanceCreate does unless
// it was told to defer it (DetailDeferSetup). It can be run again after a
// failure; what is on the computer is not downloaded twice.
func InstanceSetup(givenName string) (err error) {
	done := core.ActionStart("instance setup", givenName)
	defer func() { done(err, recover()) }()
	inst, err := core.GetInstance(givenName)
	if err != nil {
		return core.ToError("no instance called %s: %w", givenName, err)
	}
	dir := core.WorkPath(core.InstancesWord, inst.Name)
	if err := downloadInstanceImages(givenName, dir); err != nil {
		return err
	}
	compose.SyncElnFiles(givenName)
	return makeInstanceContainers(dir)
}

// downloadInstanceImages downloads the images the instance whose folder is
// dir lacks.
func downloadInstanceImages(givenName, dir string) error {
	if err := core.PullMissing(givenName, dir); err != nil {
		return core.ToError("Failed to download the images of %s: %w", givenName, err)
	}
	return core.Interrupted()
}

// makeInstanceContainers makes the containers of the instance whose folder is
// dir, without starting them.
func makeInstanceContainers(dir string) error {
	if err := core.CallVirtualizerDir(dir, []string{"compose", "up", "--no-start"}); err != nil {
		return core.ToError("Failed to setup an instance of %s: %w", core.NameProject, err)
	}
	return core.Interrupted()
}
