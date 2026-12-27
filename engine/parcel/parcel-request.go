package parcel

import (
	"os"
	"slices"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/config"
	vercompare "github.com/hashicorp/go-version"
	"go.yaml.in/yaml/v3"
)

// A parcel request is what an air-gapped host tells the connected one it
// needs: the images of exactly the services one instance runs (its own
// pins included) at a target ELN version, for the engine's platform. The
// connected host's `parcel export --request` pulls those and nothing else.
// It holds no secrets: names, versions, images and the platform only.

// ParcelRequest is the content of a parcel request file; a request parcel's
// manifest carries it too.
type ParcelRequest struct {
	ChemOrcVersion   string `yaml:"chemorc_version" json:"chemOrcVersion"`
	Instance         string `yaml:"instance" json:"instance"`
	ElnVersion       string `yaml:"eln_version" json:"elnVersion"`
	TargetElnVersion string `yaml:"target_eln_version" json:"targetElnVersion"`
	Platform         string `yaml:"platform" json:"platform"`
	// Format is the format the parcel shall have, "" for the exporting
	// side's choice.
	Format    string            `yaml:"format,omitempty" json:"format,omitempty"`
	Services  map[string]string `yaml:"services" json:"services"`
	CreatedAt time.Time         `yaml:"created_at" json:"createdAt"`
}

// Images are the request's images, sorted, each once (eln and worker share
// one).
func (r ParcelRequest) Images() []string {
	var images []string
	for _, image := range r.Services {
		if !slices.Contains(images, image) {
			images = append(images, image)
		}
	}
	slices.Sort(images)
	return images
}

// RequestTargets are the ELN versions a parcel request for an instance at
// version current can name, the default first: this chemOrc's own release
// (what `parcel upgrade` and `parcel import` install; its compose file is
// built in, so it needs no network), and the instance's current version
// (to bring back the images it runs now, for `parcel load`). A version
// below the minimum, and a downgrade, are left out.
func RequestTargets(current string) []string {
	targets := []string{core.LatestForThisCLIRelease}
	latest, _ := vercompare.NewVersion(core.LatestForThisCLIRelease)
	if have, err := vercompare.NewVersion(current); err == nil {
		if have.GreaterThan(latest) {
			targets = nil // a parcel upgrade can't go down
		}
		if current != core.LatestForThisCLIRelease && !core.ELNBelowMinimum(current) {
			targets = append(targets, current)
		}
	}
	return targets
}

// requestCompose is the compose.yml content of target for an instance, and
// whether using it is an upgrade: the built-in one for this chemOrc's
// release, else the instance's own.
func requestCompose(givenName, target string) (content []byte, upgrade bool, err error) {
	if target == core.LatestForThisCLIRelease {
		embedded, err := config.GetEmbeddedCompose()
		if err != nil {
			return nil, false, core.ToError("failed to load the embedded compose file: %w", err)
		}
		return []byte(embedded), true, nil
	}
	internal, err := core.InternalName(givenName)
	if err != nil {
		return nil, false, err
	}
	path := core.WorkPath(core.InstancesWord, internal, core.ComposeFilename)
	content, err = os.ReadFile(path)
	if err != nil {
		return nil, false, core.ToError("failed to read the compose file of %s: %w", givenName, err)
	}
	return content, false, nil
}

// BuildParcelRequest is the parcel request of an instance for ELN target
// ("" for the default, the first of RequestTargets): its services and
// their images at target (compose.InstanceImagesFor), and the engine's
// platform; format is the one the parcel shall have ("" for none given).
// Each choice is a decision line.
func BuildParcelRequest(givenName, target, format string) (ParcelRequest, error) {
	if err := FormatValidate(format); err != nil {
		return ParcelRequest{}, err
	}
	if !slices.Contains(core.AllInstances(), givenName) {
		return ParcelRequest{}, core.ToError("there is no instance named %q", givenName)
	}
	current := core.GetELNVersion(givenName)
	targets := RequestTargets(current)
	if len(targets) == 0 {
		return ParcelRequest{}, core.ToError("%s runs ELN %s, newer than ELN %s of this %s: a parcel can't take it there; use a %s release made for ELN %s", givenName, current, core.LatestForThisCLIRelease, core.NameCLI, core.NameCLI, current)
	}
	reason := "given"
	if target == "" {
		target, reason = targets[0], "default: the ELN version of this "+core.NameCLI
	}
	if !slices.Contains(targets, target) {
		return ParcelRequest{}, core.ToError("a parcel request for %s (ELN %s) can name ELN %s, not %s", givenName, current, strings.Join(targets, " or "), target)
	}
	core.LogDecision(givenName, "parcel request target").Str("choice", target).Str("from", current).Str("reason", reason).
		Msgf("The parcel request of %s is for ELN %s", givenName, target)

	content, upgrade, err := requestCompose(givenName, target)
	if err != nil {
		return ParcelRequest{}, err
	}
	services, err := compose.InstanceImagesFor(givenName, content, upgrade)
	if err != nil {
		return ParcelRequest{}, err
	}
	if len(services) == 0 {
		return ParcelRequest{}, core.ToError("%s has no service with an image to request", givenName)
	}
	names := make([]string, 0, len(services))
	for service := range services {
		names = append(names, service)
	}
	slices.Sort(names)
	core.LogDecision(givenName, "parcel request services").Strs("services", names).Bool("upgrade", upgrade).
		Str("reason", "the services of "+givenName+" that run (its service model), with their images at ELN "+target).
		Msgf("The parcel request of %s names %d service(s)", givenName, len(names))

	platform, err := core.EnginePlatform()
	if err != nil {
		return ParcelRequest{}, err
	}
	core.LogDecision(givenName, "parcel request platform").Str("choice", platform).Str("reason", "the platform of this host's "+core.Virtualizer+" engine").
		Msgf("The parcel request of %s is for %s", givenName, platform)

	return ParcelRequest{
		ChemOrcVersion:   core.VersionCLI,
		Instance:         givenName,
		ElnVersion:       current,
		TargetElnVersion: target,
		Platform:         platform,
		Format:           format,
		Services:         services,
		CreatedAt:        time.Now().UTC().Truncate(time.Second),
	}, nil
}

// MarshalParcelRequest is the file content of a request: a header comment
// that says what to do with it, then the YAML.
func MarshalParcelRequest(req ParcelRequest) ([]byte, error) {
	body, err := yaml.Marshal(req)
	if err != nil {
		return nil, core.ToError("failed to write the parcel request: %w", err)
	}
	return append([]byte(core.ParcelRequestHeader), body...), nil
}

// WriteParcelRequest builds the parcel request of an instance for ELN
// target ("" for the default) and writes it to outPath, which must not
// exist. Dry-run: it builds and logs the request but writes nothing.
func WriteParcelRequest(givenName, target, format, outPath string) (req ParcelRequest, err error) {
	done := core.ActionStart("parcel request", givenName)
	defer func() { done(err, recover()) }()
	if _, errStat := os.Lstat(outPath); errStat == nil {
		return ParcelRequest{}, core.ToError("%s already exists; choose another output path or remove it first", outPath)
	}
	req, err = BuildParcelRequest(givenName, target, format)
	if err != nil {
		return ParcelRequest{}, err
	}
	content, err := MarshalParcelRequest(req)
	if err != nil {
		return ParcelRequest{}, err
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would write the parcel request of %s (ELN %s, %s, %d image(s)) to %s.", givenName, req.TargetElnVersion, req.Platform, len(req.Images()), outPath)
		return req, nil
	}
	if err := core.WriteNewFile(outPath, content, 0644); err != nil {
		return ParcelRequest{}, core.ToError("failed to write the parcel request %s: %w", outPath, err)
	}
	core.LogInfo("Parcel request of %s (ELN %s, %s, %d image(s)) written to %s.", givenName, req.TargetElnVersion, req.Platform, len(req.Images()), outPath)
	return req, nil
}

// ReadParcelRequest reads a parcel request file and refuses one this
// chemOrc can't serve (ParseParcelRequest).
func ReadParcelRequest(path string) (ParcelRequest, error) {
	content, err := core.ReadGivenFile(path)
	if err != nil {
		return ParcelRequest{}, core.ToError("failed to read the parcel request %s: %w", path, err)
	}
	return ParseParcelRequest(content, path)
}

// ParseParcelRequest reads the content of a parcel request and refuses one
// this chemOrc can't serve: made by another chemOrc version (the importing
// side's built-in compose file names the images), for a platform parcels
// aren't made for, or without services or with an image that is no image
// reference. path names the file in the messages, "" for content that is no
// file on this machine.
func ParseParcelRequest(content []byte, path string) (ParcelRequest, error) {
	subject, what := path, "the parcel request "+path
	if path == "" {
		subject, what = "the file", "the parcel request file"
	}
	var req ParcelRequest
	if err := yaml.Unmarshal(content, &req); err != nil {
		return ParcelRequest{}, core.ToError("%s is not a parcel request: %w", subject, err)
	}
	if req.ChemOrcVersion != core.VersionCLI {
		return ParcelRequest{}, core.ToError("%s was made by %s %q, this is %s %s: both machines must run the same version (the parcel carries images only, the importing side's own compose file names them); export with %s %s", what, core.NameCLI, req.ChemOrcVersion, core.NameCLI, core.VersionCLI, core.NameCLI, req.ChemOrcVersion)
	}
	if err := core.PlatformValidate(req.Platform); err != nil {
		return ParcelRequest{}, core.ToError("%s: %w", what, err)
	}
	if err := FormatValidate(req.Format); err != nil {
		return ParcelRequest{}, core.ToError("%s: %w", what, err)
	}
	// both end up in the suggested file name: nothing that leaves the folder
	for field, value := range map[string]string{"instance": req.Instance, "ELN version": req.TargetElnVersion} {
		if value == "" || value == "." || strings.ContainsAny(value, "/\\\r\n\x00") || strings.Contains(value, "..") {
			return ParcelRequest{}, core.ToError("%s has an invalid %s: %q", what, field, value)
		}
	}
	if len(req.Services) == 0 {
		return ParcelRequest{}, core.ToError("%s names no services", what)
	}
	for service, image := range req.Services {
		if err := imageRefValidate(image); err != nil {
			return ParcelRequest{}, core.ToError("%s, service %s: %w", what, service, err)
		}
	}
	return req, nil
}
