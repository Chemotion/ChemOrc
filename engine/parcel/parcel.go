package parcel

import (
	"archive/tar"
	"compress/flate"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/chigopher/pathlib"
	"github.com/spf13/viper"
)

// A "parcel" is a single-instance air-gap transfer file: Docker images of
// one platform, `docker save`d into one archive, plus a manifest. It
// deliberately carries NO compose file and no config - both ends are
// required to run the exact same chemOrc version instead (enforced by
// VerifyParcel and ReadParcelRequest), so the importing/upgrading side's own
// built-in compose file is guaranteed to reference the same image tags the
// parcel actually contains. A parcel is made from a compose spec (every
// image of it, ExportParcel), from a parcel request of an air-gapped host
// (exactly the images it asked for, ExportRequestParcel), or of one image
// (ExportImageParcel).

// ParcelManifest describes one exported parcel. Platform is the platform
// its images were pulled for; Request, the request it was made from, if
// any.
type ParcelManifest struct {
	ChemOrcVersion string         `json:"chemOrcVersion"`
	ElnVersion     string         `json:"elnVersion"`
	Platform       string         `json:"platform"`
	Images         []string       `json:"images"`
	SHA256         string         `json:"sha256"`
	CreatedAt      time.Time      `json:"createdAt"`
	Request        *ParcelRequest `json:"request,omitempty"`
}

// composeImages returns the unique, sorted set of `services.*.image` values
// in a resolved compose file (e.g. "eln" and "worker" both reference the
// same image - only listed once).
func composeImages(compose *viper.Viper) []string {
	seen := map[string]bool{}
	var images []string
	for _, svc := range core.GetSubHeadings(compose, "services") {
		img := compose.GetString(core.JoinKey("services", svc, "image"))
		if img != "" && !seen[img] {
			seen[img] = true
			images = append(images, img)
		}
	}
	sort.Strings(images)
	return images
}

// withHelperImages adds HelperImages (busybox, restic) to a parcel's image
// list, sorted and without duplicates: chemOrc runs them with `docker run`
// outside the compose file, and an air-gapped host can't pull them.
func withHelperImages(images []string) []string {
	seen := map[string]bool{}
	var all []string
	for _, img := range append(append([]string{}, images...), core.HelperImages...) {
		if !seen[img] {
			seen[img] = true
			all = append(all, img)
		}
	}
	sort.Strings(all)
	return all
}

// resolvePlatform is the platform a parcel is built for: platform when
// given (one of SupportedPlatforms), else the engine's own. A decision line
// says which and why.
func resolvePlatform(platform string) (string, error) {
	reason := "given"
	if platform == "" {
		engine, err := core.EnginePlatform()
		if err != nil {
			return "", err
		}
		platform, reason = engine, "default: the platform of this host's "+core.Virtualizer+" engine"
	} else if err := core.PlatformValidate(platform); err != nil {
		return "", err
	}
	core.LogDecision("", "parcel platform").Str("choice", platform).Str("reason", reason).Msgf("The parcel is built for %s", platform)
	return platform, nil
}

// refuseExistingOutputs refuses an output path (or its checksum file) that
// exists: chemOrc never replaces a file it didn't create.
func refuseExistingOutputs(outPath string) error {
	for _, p := range []string{outPath, outPath + core.ParcelChecksumSuffix} {
		if _, err := os.Lstat(p); err == nil {
			return core.ToError("%s already exists; choose another output path or remove it first", p)
		}
	}
	return nil
}

// pullImages pulls each image for platform (`docker pull --platform`) and
// checks, after the pull, that the local image is one of that platform:
// Docker keeps a tag's image of another platform when the registry has
// none for the one asked, and such a parcel would only fail on the
// air-gapped host.
func pullImages(images []string, platform string) error {
	core.LogInfo("Pulling %d image(s) for %s for the air-gap parcel...", len(images), platform)
	defer core.ProgressCount("Downloading", len(images)+1, len(images), "")
	for i, image := range images {
		core.ProgressCount("Downloading", i+1, len(images), image)
		timed := core.TimeStep("", "pull "+image)
		err := core.CallVirtualizer([]string{"pull", "--platform", platform, image})
		timed(err)
		if err != nil {
			return core.ToError("failed to pull %s for %s: %w", image, platform, err)
		}
		got, err := core.ImagePlatform(image)
		if err != nil {
			return err
		}
		if got != platform {
			return core.ToError("%s was pulled for %s, but the local image is for %s (the registry may have no %s image of it); no parcel was written", image, platform, got, platform)
		}
	}
	return nil
}

// ExportParcel resolves a compose spec the same way `instance new fresh --use`
// does (embedded default / local file path / URL), pulls every image it
// references (and the helper images) for platform ("" for the engine's
// own), and bundles them plus a manifest into a single air-gap transfer
// file at outPath. No local instance is required - a parcel can be built
// purely from a version/compose spec. Next to the parcel it writes
// outPath + ".sha256" (sha256sum format): a checksum of the whole file that
// travels separately from it. The manifest's own checksum sits inside the
// same archive, so it only proves the images entry matches the manifest.
func ExportParcel(use, outPath, platform, format string) (err error) {
	done := core.ActionStart("parcel export", "")
	defer func() { done(err, recover()) }()
	if platform, err = resolvePlatform(platform); err != nil {
		return err
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would resolve the compose file %s, pull its images for %s and save them, and write the parcel %s and %s%s.", use, platform, outPath, outPath, core.ParcelChecksumSuffix)
		return nil
	}
	if core.Airgapped() {
		return core.ToError("this installation is marked air-gapped (cli_state.airgap); refusing to pull images for a parcel export - run `system maintain parcel export` on a network-connected machine instead")
	}
	if err := refuseExistingOutputs(outPath); err != nil {
		return err
	}
	if format, err = resolveFormat(format, outPath); err != nil {
		return err
	}

	composeFile, isTemp, err := resolveComposeSpec(use)
	if err != nil {
		return err
	}
	if isTemp { // only the copy chemOrc wrote or downloaded - never a local --use file
		defer composeFile.Remove()
	}

	compose := compose.ParseCompose(composeFile.String())
	images := composeImages(&compose)
	if len(images) == 0 {
		return core.ToError("no images found in the resolved compose file %s", composeFile.String())
	}
	primaryImage := compose.GetString(core.JoinKey("services", core.PrimaryService, "image"))
	elnVersion := core.ElnVersionFromImage(primaryImage)
	if err := core.RefuseImageBelowMinimum(primaryImage, "export a parcel of"); err != nil {
		return err
	}
	images = withHelperImages(images)
	if err := pullImages(images, platform); err != nil {
		return err
	}
	return saveParcel(images, ParcelManifest{ElnVersion: elnVersion, Platform: platform}, outPath, format)
}

// ExportRequestParcel builds the parcel an air-gapped host asked for in the
// parcel request at requestPath (ReadParcelRequest refuses one made by
// another chemOrc version): exactly the images it names plus the helper
// images, pulled for the request's platform. The manifest carries the
// request, so the receiving side can say what the parcel was made for.
func ExportRequestParcel(requestPath, outPath, format string) (err error) {
	done := core.ActionStart("parcel export", "")
	defer func() { done(err, recover()) }()
	req, err := ReadParcelRequest(requestPath)
	if err != nil {
		return err
	}
	if image, ok := req.Services[core.PrimaryService]; ok {
		if err := core.RefuseImageBelowMinimum(image, "export a parcel of"); err != nil {
			return err
		}
	}
	images := withHelperImages(req.Images())
	core.LogDecision(req.Instance, "parcel images").Strs("images", images).Str("platform", req.Platform).Str("eln_version", req.TargetElnVersion).
		Str("reason", "the parcel request "+requestPath+", and the helper images").
		Msgf("The parcel for %s carries the %d image(s) its request names", req.Instance, len(images))
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would pull %d image(s) for %s as the parcel request %s asks, and write the parcel %s and %s%s.", len(images), req.Platform, requestPath, outPath, outPath, core.ParcelChecksumSuffix)
		return nil
	}
	if core.Airgapped() {
		return core.ToError("this installation is marked air-gapped (cli_state.airgap); refusing to pull images for a parcel export - run `system maintain parcel export --request` on a network-connected machine instead")
	}
	if err := refuseExistingOutputs(outPath); err != nil {
		return err
	}
	if format == "" {
		format = req.Format
	}
	if format, err = resolveFormat(format, outPath); err != nil {
		return err
	}
	if err := pullImages(images, req.Platform); err != nil {
		return err
	}
	return saveParcel(images, ParcelManifest{ElnVersion: req.TargetElnVersion, Platform: req.Platform, Request: &req}, outPath, format)
}

// ExportImageParcel builds a parcel that carries one image (a service's
// alternative image, for `instance settings services version` on an
// air-gapped host): it pulls the image for platform ("" for the engine's
// own) and saves it with a manifest like ExportParcel's (no ELN version).
// `system maintain parcel load` loads it.
func ExportImageParcel(image, outPath, platform, format string) (err error) {
	done := core.ActionStart("parcel image export", "")
	defer func() { done(err, recover()) }()
	if err := imageRefValidate(image); err != nil {
		return err
	}
	if platform, err = resolvePlatform(platform); err != nil {
		return err
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would pull %s for %s and write it as the parcel %s and %s%s.", image, platform, outPath, outPath, core.ParcelChecksumSuffix)
		return nil
	}
	if core.Airgapped() {
		return core.ToError("this installation is marked air-gapped (cli_state.airgap); refusing to pull %s for a parcel - run `system maintain parcel image` on a network-connected machine instead", image)
	}
	if err := refuseExistingOutputs(outPath); err != nil {
		return err
	}
	if format, err = resolveFormat(format, outPath); err != nil {
		return err
	}
	if err := pullImages([]string{image}, platform); err != nil {
		return err
	}
	return saveParcel([]string{image}, ParcelManifest{Platform: platform}, outPath, format)
}

// saveParcel saves images (pulled already) into the parcel outPath with
// manifest (its ELN version, platform and request; the rest is filled in
// here), and writes the checksum file beside it.
func saveParcel(images []string, manifest ParcelManifest, outPath, format string) error {
	imagesTarPath := core.WorkDir.Join(core.ToSprintf("%s.parcel-images.tar", core.GetNewUniqueID())).String()
	defer os.Remove(imagesTarPath)
	saveArgv := []string{"save", "-o", imagesTarPath}
	if core.SavesOnePlatform() {
		saveArgv = append(saveArgv, "--platform", manifest.Platform)
	}
	saveArgv = append(saveArgv, images...)
	core.LogInfo("Saving %d image(s) to the parcel archive (this may take a while)...", len(images))
	timed := core.TimeStep("", "save parcel images")
	_, errSave := core.ExecCommand(nil, core.Virtualizer, saveArgv...)
	timed(errSave)
	if errSave != nil {
		return core.ToError("docker save failed: %w", errSave)
	}

	checksum, err := Sha256File(imagesTarPath)
	if err != nil {
		return core.ToError("failed to checksum the saved images archive: %w", err)
	}

	manifest.ChemOrcVersion = core.VersionCLI
	manifest.Images = images
	manifest.SHA256 = checksum
	manifest.CreatedAt = time.Now()
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return core.ToError("failed to build parcel manifest: %w", err)
	}

	parcelSum, err := WriteParcelArchive(outPath, format, manifestBytes, imagesTarPath)
	if err != nil {
		return core.ToError("failed to write parcel archive: %w", err)
	}
	sumLine := core.ToSprintf("%s  %s\n", parcelSum, filepath.Base(outPath))
	if err := os.WriteFile(outPath+core.ParcelChecksumSuffix, []byte(sumLine), 0644); err != nil {
		return core.ToError("parcel written to %s, but failed to write its checksum file: %w", outPath, err)
	}
	what := "ELN " + manifest.ElnVersion
	if manifest.ElnVersion == "" {
		what = strings.Join(images, ", ")
	}
	core.LogInfo("Parcel written to %s (%d image(s), %s, %s), its checksum to %s%s.", outPath, len(images), what, manifest.Platform, outPath, core.ParcelChecksumSuffix)
	return nil
}

// imageRefValidate refuses what can't be an image reference: empty, a flag,
// or with white space (it goes to docker as one argument).
func imageRefValidate(image string) error {
	if image == "" || strings.HasPrefix(image, "-") || strings.ContainsAny(image, " \t\r\n") {
		return core.ToError("%q is not an image reference (e.g. complat/chemotion:spectra-4.0.1)", image)
	}
	return nil
}

// readParcelChecksum returns the SHA-256 recorded in parcelPath's detached
// checksum file (parcelPath + ".sha256", sha256sum format), or "" when there
// is none - parcels moved without it are still verified by the manifest.
func readParcelChecksum(parcelPath string) (string, error) {
	b, err := os.ReadFile(parcelPath + core.ParcelChecksumSuffix)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", core.ToError("failed to read the parcel checksum file: %w", err)
	}
	fields := strings.Fields(string(b))
	if len(fields) == 0 || len(fields[0]) != sha256.Size*2 {
		return "", core.ToError("%s%s is not a SHA-256 checksum file", parcelPath, core.ParcelChecksumSuffix)
	}
	return strings.ToLower(fields[0]), nil
}

// VerifyParcel extracts a parcel's manifest and images archive, verifies the
// chemOrc version matches exactly, checks the images archive's SHA-256
// against the manifest, and that the parcel's platform is the engine's
// (CheckParcelPlatform) - all BEFORE docker ever loads the extracted file.
// Returns the path to the verified, extracted images tar (caller must remove
// it) and the parsed manifest. When the parcel's detached checksum file
// (<parcel>.sha256, written by ExportParcel) lies next to it, the whole file
// is checked against it too, in the same read. Nothing is extracted without
// room for it in the work folder; givenName is the instance the parcel is
// for, "" for none, for the log.
//
// Dry-run: its callers, ImportParcel and UpgradeFromParcel, return before
// calling it. Besides, the only file it writes is the extracted images tar in
// WorkDir, which every return path (or the caller) removes again.
func VerifyParcel(parcelPath, givenName string) (ParcelManifest, string, error) {
	wantParcelSum, err := readParcelChecksum(parcelPath)
	if err != nil {
		return ParcelManifest{}, "", err
	}
	f, err := os.Open(parcelPath)
	if err != nil {
		return ParcelManifest{}, "", core.ToError("failed to open parcel %s: %w", parcelPath, err)
	}
	defer f.Close()

	var parcelHash hash.Hash
	var src io.Reader = f
	if wantParcelSum != "" {
		parcelHash = sha256.New()
		src = io.TeeReader(f, parcelHash)
	} else {
		core.LogInfo("No %s%s next to the parcel; checking the images against the parcel's own manifest only.", filepath.Base(parcelPath), core.ParcelChecksumSuffix)
	}

	unpacked, err := decompressor(src)
	if err != nil {
		return ParcelManifest{}, "", parcelReadError(parcelPath, err)
	}
	tr := tar.NewReader(unpacked)
	imagesHash := sha256.New()
	var manifest ParcelManifest
	var haveManifest bool
	imagesTarPath := core.WorkDir.Join(core.ToSprintf("%s.parcel-images.tar", core.GetNewUniqueID())).String()

	for {
		hdr, errNext := tr.Next()
		if errNext == io.EOF {
			break
		}
		if errNext != nil {
			os.Remove(imagesTarPath)
			return ParcelManifest{}, "", parcelReadError(parcelPath, errNext)
		}
		switch hdr.Name {
		case core.ParcelManifestEntry:
			if hdr.Size > core.ParcelManifestLimit {
				os.Remove(imagesTarPath)
				return ParcelManifest{}, "", core.ToError("%s is not a parcel: its manifest has %s", parcelPath, core.HumanBytes(uint64(hdr.Size)))
			}
			b, errRead := io.ReadAll(tr)
			if errRead != nil {
				os.Remove(imagesTarPath)
				return ParcelManifest{}, "", parcelReadError(parcelPath, errRead)
			}
			if errParse := json.Unmarshal(b, &manifest); errParse != nil {
				os.Remove(imagesTarPath)
				return ParcelManifest{}, "", core.ToError("failed to parse parcel manifest: %w", errParse)
			}
			haveManifest = true
		case core.ParcelImagesEntry:
			// The size inside: a compressed parcel is smaller than that.
			if errSpace := core.RequireFreeSpace(givenName, "unpacking the parcel "+parcelPath, core.WorkDir.String(), uint64(hdr.Size)); errSpace != nil {
				return ParcelManifest{}, "", errSpace
			}
			out, errCreate := os.OpenFile(imagesTarPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0644)
			if errCreate != nil {
				os.Remove(imagesTarPath)
				return ParcelManifest{}, "", core.ToError("failed to extract parcel images archive: %w", errCreate)
			}
			_, copyErr := io.Copy(io.MultiWriter(out, imagesHash), tr)
			closeErr := out.Close()
			if copyErr != nil {
				os.Remove(imagesTarPath)
				return ParcelManifest{}, "", parcelReadError(parcelPath, copyErr)
			}
			if closeErr != nil {
				os.Remove(imagesTarPath)
				return ParcelManifest{}, "", core.ToError("failed to finalize extracted parcel images archive: %w", closeErr)
			}
		}
	}

	// to the end: only there a compressed stream's own checksum is compared
	if _, errEnd := io.Copy(io.Discard, unpacked); errEnd != nil {
		os.Remove(imagesTarPath)
		return ParcelManifest{}, "", parcelReadError(parcelPath, errEnd)
	}
	if parcelHash != nil {
		// tar.Reader stops at the end-of-archive marker; hash the rest too
		if _, errDrain := io.Copy(io.Discard, src); errDrain != nil {
			os.Remove(imagesTarPath)
			return ParcelManifest{}, "", parcelReadError(parcelPath, errDrain)
		}
		if got := hex.EncodeToString(parcelHash.Sum(nil)); got != wantParcelSum {
			os.Remove(imagesTarPath)
			return ParcelManifest{}, "", core.ToError("parcel %s does not match its checksum file %s%s - the transfer may be corrupted or incomplete", parcelPath, filepath.Base(parcelPath), core.ParcelChecksumSuffix)
		}
		core.LogInfo("The parcel matches its checksum file %s%s.", filepath.Base(parcelPath), core.ParcelChecksumSuffix)
	}

	if !haveManifest {
		os.Remove(imagesTarPath)
		return ParcelManifest{}, "", core.ToError("parcel %s is missing its manifest", parcelPath)
	}
	if !core.ExistingFile(imagesTarPath) {
		return ParcelManifest{}, "", core.ToError("parcel %s is missing its images archive", parcelPath)
	}

	if manifest.ChemOrcVersion != core.VersionCLI {
		os.Remove(imagesTarPath)
		return ParcelManifest{}, "", core.ToError("parcel was built with chemOrc %s, this install is %s - both sides must run the exact same version for an air-gap parcel (it carries no compose file, only images)", manifest.ChemOrcVersion, core.VersionCLI)
	}

	if hex.EncodeToString(imagesHash.Sum(nil)) != manifest.SHA256 {
		os.Remove(imagesTarPath)
		return ParcelManifest{}, "", core.ToError("parcel images archive failed integrity verification (checksum mismatch) - the transfer may be corrupted or incomplete")
	}
	if err := CheckParcelPlatform(manifest); err != nil {
		os.Remove(imagesTarPath)
		return ParcelManifest{}, "", err
	}

	return manifest, imagesTarPath, nil
}

// parcelReadError explains why reading a parcel stopped. A file that was cut
// or changed on its way shows as an error of the archive or the compression,
// which says nothing to the person who copied it.
func parcelReadError(parcelPath string, err error) error {
	var corrupt flate.CorruptInputError
	if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, gzip.ErrChecksum) || errors.Is(err, gzip.ErrHeader) ||
		errors.Is(err, tar.ErrHeader) || errors.As(err, &corrupt) {
		return core.ToError("parcel %s is damaged, incomplete or no parcel at all - copy it again and retry (%w)", parcelPath, err)
	}
	return core.ToError("failed to read parcel %s: %w", parcelPath, err)
}

// resolveComposeSpec resolves a --use-style spec ("embedded" / local file
// path / URL) to a real, standalone compose file on disk, mirroring
// InstanceCreate/InstanceUpgrade's identical resolution block. Kept as its
// own helper here since ExportParcel needs it without any of the
// instance-creation side effects those functions also perform. isTemp says
// whether chemOrc wrote the file (embedded template, download) and the
// caller must remove it; a local --use file is returned as is and belongs to
// the user - it must never be removed. Dry-run: its only caller,
// ExportParcel, returns before calling it.
func resolveComposeSpec(use string) (composeFile pathlib.Path, isTemp bool, err error) {
	if use == "embedded" {
		content, err := config.GetEmbeddedCompose()
		if err != nil {
			return pathlib.Path{}, false, core.ToError("failed to load embedded compose template: %w", err)
		}
		dest := core.WorkDir.Join(core.ToSprintf("%s.%s", core.GetNewUniqueID(), core.ComposeFilename))
		if err := os.WriteFile(dest.String(), []byte(content), 0644); err != nil {
			return pathlib.Path{}, false, core.ToError("failed to write embedded compose template to disk: %w", err)
		}
		return *dest, true, nil
	}
	if core.ExistingFile(use) {
		return *pathlib.NewPath(use), false, nil
	}
	composeFile, errDownload := core.DownloadFile(use, core.WorkDir.Join(core.ToSprintf("%s.%s", core.GetNewUniqueID(), core.ComposeFilename)).String())
	if errDownload != nil {
		return pathlib.Path{}, false, core.ToError("failed to download compose file from %s: %w", use, errDownload)
	}
	return composeFile, true, nil
}

// WriteParcelArchive bundles the manifest and the docker-save images tar
// into one outer tar file via Go's archive/tar - no shell involved, matching
// this project's argv-only-execution direction (engine/backup/backup.go
// already uses archive/tar directly for the same reason). It refuses an
// existing outPath, compresses it if format says so, and returns the SHA-256 of the whole file it wrote
// (hashed on the way out, so the multi-GB file isn't read back). The tar
// trailer and the file are only complete once both Close calls succeed, so
// their errors are returned too; on any error the partial file is removed.
// Dry-run: its only caller, ExportParcel, returns before calling it.
func WriteParcelArchive(outPath, format string, manifestBytes []byte, imagesTarPath string) (sum string, err error) {
	out, err := os.OpenFile(outPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return "", err
	}
	defer func() {
		if errClose := out.Close(); errClose != nil && err == nil {
			err = errClose
		}
		if err != nil {
			_ = os.Remove(outPath) // the partial file this call created
		}
	}()
	h := sha256.New()
	packed, err := compressor(io.MultiWriter(out, h), format)
	if err != nil {
		return "", err
	}
	tw := tar.NewWriter(packed)

	if err := tw.WriteHeader(&tar.Header{Name: core.ParcelManifestEntry, Size: int64(len(manifestBytes)), Mode: 0644}); err != nil {
		return "", err
	}
	if _, err := tw.Write(manifestBytes); err != nil {
		return "", err
	}

	imagesFile, err := os.Open(imagesTarPath)
	if err != nil {
		return "", err
	}
	defer imagesFile.Close()
	stat, err := imagesFile.Stat()
	if err != nil {
		return "", err
	}
	if err := tw.WriteHeader(&tar.Header{Name: core.ParcelImagesEntry, Size: stat.Size(), Mode: 0644}); err != nil {
		return "", err
	}
	if _, err := io.Copy(tw, imagesFile); err != nil {
		return "", err
	}
	if err := tw.Close(); err != nil {
		return "", err
	}
	if err := packed.Close(); err != nil {
		return "", err
	}
	if err := out.Sync(); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func Sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// RequestTargetsFor is the ELN versions a parcel request for givenName can
// name, the default first.
func RequestTargetsFor(givenName string) []string {
	return RequestTargets(core.GetELNVersion(givenName))
}
