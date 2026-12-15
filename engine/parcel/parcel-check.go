package parcel

import (
	"slices"
	"sort"
	"strings"

	"github.com/Chemotion/chemOrc/core"
)

// The checks a parcel passes on the receiving host before any image is
// loaded: its platform is the engine's, and it (or the host) has every
// image the instance being made or upgraded needs. A refusal changes
// nothing.

// CheckParcelPlatform refuses a parcel whose images are for another
// platform than the engine's, or that records none (every parcel this
// chemOrc builds records it).
func CheckParcelPlatform(m ParcelManifest) error {
	if m.Platform == "" {
		return core.ToError("the parcel records no platform; build it again with `%s system maintain parcel export`", core.CommandForCLI)
	}
	engine, err := core.EnginePlatform()
	if err != nil {
		return err
	}
	if m.Platform != engine {
		return core.ToError("the parcel's images are for %s, but this host's %s engine runs %s; nothing was loaded. Build the parcel for this host: with `--platform %s`, or from a parcel request made here (`%s system maintain parcel request`)", m.Platform, core.Virtualizer, engine, engine, core.CommandForCLI)
	}
	core.LogDecision("", "parcel platform").Str("choice", "accepted").Str("platform", m.Platform).
		Str("reason", "the platform of this host's "+core.Virtualizer+" engine").Msgf("The parcel's images are for %s, like this host", m.Platform)
	return nil
}

// CheckParcelImages refuses when an image in needed (service → image, what
// givenName needs; for a new instance, its name) is neither in the parcel
// nor already on this host. Each image found on the host instead is a
// decision line.
func CheckParcelImages(m ParcelManifest, needed map[string]string, givenName string) error {
	services := make([]string, 0, len(needed))
	for service := range needed {
		services = append(services, service)
	}
	sort.Strings(services)
	var missing []string
	for _, service := range services {
		image := needed[service]
		if slices.Contains(m.Images, image) {
			continue
		}
		if core.ImagePresent(image) {
			core.LogDecision(givenName, "parcel images").Str("service", service).Str("image", image).Str("choice", "on this host").
				Str("reason", "not in the parcel, but already in "+core.Virtualizer).Msgf("%s of %s uses %s, which is not in the parcel but already on this host", service, givenName, image)
			continue
		}
		missing = append(missing, service+" ("+image+")")
	}
	if len(missing) == 0 {
		core.LogDecision(givenName, "parcel images").Str("choice", "complete").Strs("services", services).
			Str("reason", "every image the services need is in the parcel or on this host").Msgf("The parcel has every image %s needs", givenName)
		return nil
	}
	hint := core.ToSprintf("make a parcel request for %s on this host (`%s system maintain parcel request`) and export the parcel from it, or carry a single image with `parcel image`", givenName, core.CommandForCLI)
	if m.Request != nil {
		hint = core.ToSprintf("the parcel was requested for %s (ELN %s); %s", m.Request.Instance, m.Request.TargetElnVersion, hint)
	}
	return core.ToError("the parcel lacks what %s needs, and this host doesn't have it either: %s; nothing was changed. To fix it, %s", givenName, strings.Join(missing, ", "), hint)
}
