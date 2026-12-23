package parcel

import (
	"io"
	"os"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// Prepared is a parcel whose images are saved and whose manifest is written,
// ready to be packed to whoever takes it: a browser's download. It holds one
// temporary file, the images archive, until Close.
type Prepared struct {
	// Name is the file name of the parcel, Format its format.
	Name, Format string
	Images       []string
	Platform     string
	// Size is that of the images archive, uncompressed.
	Size int64

	manifest  []byte
	imagesTar string
}

// Ready reports whether the temporary file is still there to be packed.
func (p *Prepared) Ready() bool { return core.ExistingFile(p.imagesTar) }

// Pack writes the parcel to w.
func (p *Prepared) Pack(w io.Writer) error {
	return packArchive(w, p.Format, p.manifest, p.imagesTar)
}

// Close removes the temporary file.
func (p *Prepared) Close() error {
	if err := os.Remove(p.imagesTar); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// PrepareParcel is ExportParcel up to the file: the Prepared parcel of a
// compose spec. beforeSave, if given, is called once the images are pulled
// and before they are saved. A dry run prepares nothing: nil, nil.
func PrepareParcel(use, platform, format string, beforeSave func()) (p *Prepared, err error) {
	done := core.ActionStart("parcel export", "")
	defer func() { done(err, recover()) }()
	if platform, err = resolvePlatform(platform); err != nil {
		return nil, err
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would resolve the compose file %s, pull its images for %s and save them, and prepare the parcel for download.", use, platform)
		return nil, nil
	}
	if err := refuseAirgappedExport(); err != nil {
		return nil, err
	}
	if format, err = resolveFormat(format, ""); err != nil {
		return nil, err
	}
	images, manifest, err := pullCompose(use, platform)
	if err != nil {
		return nil, err
	}
	return prepare(images, manifest, "eln", manifest.ElnVersion, format, beforeSave)
}

// PrepareRequestParcel is PrepareParcel for a parcel request that was read
// (ReadParcelRequest, ParseParcelRequest); source says where it is from.
func PrepareRequestParcel(req ParcelRequest, source, format string, beforeSave func()) (p *Prepared, err error) {
	done := core.ActionStart("parcel export", "")
	defer func() { done(err, recover()) }()
	images, err := requestImages(req, source)
	if err != nil {
		return nil, err
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would pull %d image(s) for %s as the parcel request %s asks, and prepare the parcel for download.", len(images), req.Platform, source)
		return nil, nil
	}
	if err := refuseAirgappedExport(); err != nil {
		return nil, err
	}
	if format == "" {
		format = req.Format
	}
	if format, err = resolveFormat(format, ""); err != nil {
		return nil, err
	}
	if err := pullImages(images, req.Platform); err != nil {
		return nil, err
	}
	return prepare(images, requestManifest(req), req.Instance, req.TargetElnVersion, format, beforeSave)
}

// PrepareImageParcel is PrepareParcel for the parcel of one image.
func PrepareImageParcel(image, platform, format string, beforeSave func()) (p *Prepared, err error) {
	done := core.ActionStart("parcel image export", "")
	defer func() { done(err, recover()) }()
	if err := imageRefValidate(image); err != nil {
		return nil, err
	}
	if platform, err = resolvePlatform(platform); err != nil {
		return nil, err
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would pull %s for %s and prepare its parcel for download.", image, platform)
		return nil, nil
	}
	if err := refuseAirgappedImage(image); err != nil {
		return nil, err
	}
	if format, err = resolveFormat(format, ""); err != nil {
		return nil, err
	}
	if err := pullImages([]string{image}, platform); err != nil {
		return nil, err
	}
	name, tag := imageNameAndTag(image)
	return prepare([]string{image}, ParcelManifest{Platform: platform}, name, tag, format, beforeSave)
}

func prepare(images []string, manifest ParcelManifest, what, version, format string, beforeSave func()) (*Prepared, error) {
	if beforeSave != nil {
		beforeSave()
	}
	p := &Prepared{
		Name:      ParcelFileName(fileNamePart(what), fileNamePart(version), manifest.Platform, format, time.Now()),
		Format:    format,
		Images:    images,
		Platform:  manifest.Platform,
		imagesTar: core.WorkPath(core.ParcelDownloadPrefix + core.GetNewUniqueID() + core.ParcelDownloadSuffix),
	}
	kept := false
	defer func() {
		if !kept {
			_ = p.Close()
		}
	}()
	var err error
	if p.manifest, err = saveImages(images, manifest, p.imagesTar); err != nil {
		return nil, err
	}
	info, err := os.Stat(p.imagesTar)
	if err != nil {
		return nil, core.ToError("docker save wrote no images archive: %w", err)
	}
	p.Size, kept = info.Size(), true
	return p, nil
}

// imageNameAndTag is an image reference's last path element and its tag (or
// digest), to name a parcel after it.
func imageNameAndTag(image string) (name, tag string) {
	name = image[strings.LastIndex(image, "/")+1:]
	if before, digest, ok := strings.Cut(name, "@"); ok {
		name, tag = before, digest
	}
	if before, after, ok := strings.Cut(name, ":"); ok {
		name, tag = before, after
	}
	if tag == "" {
		tag = "latest"
	}
	return name, tag
}

// fileNamePart keeps of s what may stand in a file name anywhere.
func fileNamePart(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '.' || r == '_' || r == '-' || ('0' <= r && r <= '9') || ('a' <= r && r <= 'z') || ('A' <= r && r <= 'Z') {
			return r
		}
		return '-'
	}, s)
}

// RemoveLeftoverDownloads removes the temporary files of parcels prepared for
// download that an earlier run of the dashboard left behind: regular files of
// the work folder with their prefix and suffix, nothing else.
func RemoveLeftoverDownloads() {
	entries, err := os.ReadDir(core.WorkPath())
	if err != nil {
		core.LogWarn(err, "Could not look for leftover parcel downloads")
		return
	}
	for _, e := range entries {
		if !e.Type().IsRegular() || !strings.HasPrefix(e.Name(), core.ParcelDownloadPrefix) || !strings.HasSuffix(e.Name(), core.ParcelDownloadSuffix) {
			continue
		}
		if err := os.Remove(core.WorkPath(e.Name())); err != nil {
			core.LogWarn(err, "Could not remove the leftover %s", e.Name())
			continue
		}
		core.ZLog.Info().Str("file", e.Name()).Str("reason", "left behind by an earlier run").Msg("Removed a prepared parcel")
	}
}
