package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/patch"
	vercompare "github.com/hashicorp/go-version"
	"github.com/spf13/viper"
)

// CurrentExecutable is the running binary's real path, symlinks resolved.
// A variable so tests never swap out the test binary itself.
var CurrentExecutable = func() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

// ReleaseAssetName is the release asset built for goos/goarch.
func ReleaseAssetName(goos, goarch string) (string, error) {
	if name, ok := core.ReleaseAssets[goos+"/"+goarch]; ok {
		return name, nil
	}
	return "", core.ToError("no %s release is built for %s/%s; build it from source", core.NameCLI, goos, goarch)
}

// SelfUpdate replaces the running executable with the given release. The
// asset is chosen by OS and architecture (a renamed binary must not fetch
// the asset named after itself, i.e. the wrong one or none), and the swap
// happens in the executable's own directory, whatever the current directory
// is: the download lands next to it as <name>.new, the old one becomes
// <name>.old. The error says why the new version is not in place; the old one
// still runs then.
func SelfUpdate(version string) (swapErr error) {
	done := core.ActionStart("self-update", "")
	defer func() { done(swapErr, recover()) }()
	exe, err := CurrentExecutable()
	if err != nil {
		return core.Failure(err, "Could not locate the running %s executable. Download version %s by hand from %s/releases.", core.NameCLI, version, core.RepositoryGH)
	}
	asset, err := ReleaseAssetName(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return core.Failure(err, "Cannot update %s automatically.", core.NameCLI)
	}
	// Keep the current permissions; fall back to 0755 if they can't be read.
	mode := os.FileMode(0755)
	if stat, errStat := os.Stat(exe); errStat == nil {
		mode = stat.Mode().Perm()
	} else {
		core.LogWarn(errStat, "Could not stat the current executable at %s; defaulting the new one to mode 0755.", exe)
	}
	dir, name := filepath.Dir(exe), filepath.Base(exe)
	newPath, oldPath := filepath.Join(dir, name+".new"), filepath.Join(dir, name+".old")
	url := core.ToSprintf("%s/releases/download/%s/%s", core.RepositoryGH, version, asset)
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would download version %s from %s to %s, check it against the SHA-256 GitHub publishes for it and put it in place of %s (the old one as %s)", version, url, newPath, exe, oldPath)
		return nil
	}
	// what GitHub publishes for the asset, asked before the download so that
	// a release without it costs nothing
	digest, size, errDigest := ReleaseAssetDigest(version, asset)
	if errDigest != nil {
		core.LogWarn(errDigest, "Not updating %s: the running one is unchanged.", core.NameCLI)
		return errDigest
	}
	if _, errDownload := core.DownloadFile(url, newPath); errDownload != nil {
		return core.Failure(errDownload, "Could not download the update from %s into %s. The running %s has not been changed.", url, dir, core.NameCLI)
	}
	if err := checkDownload(newPath, digest, size); err != nil {
		_ = os.Remove(newPath)
		core.LogWarn(err, "Not updating %s: the running one is unchanged.", core.NameCLI)
		return err
	}
	if err := os.Chmod(newPath, mode|0100); err != nil {
		core.LogWarn(err, "Could not make %s executable. Please do it yourself.", newPath)
	}
	// Only record the new version in chem_orc.yml if the binary swap
	// actually completed - otherwise `--version` would keep reporting the
	// old (still-running) binary's real version while the config claims a
	// newer one was installed, and AutoCheckUpdate would stop offering the
	// update it never actually applied.
	if errOld := os.Rename(exe, oldPath); errOld != nil {
		core.LogWarn(errOld, "Downloaded the new version to %s but could not move the old one aside. Replace %s with it by hand.", newPath, exe)
		return errOld
	}
	if errNew := os.Rename(newPath, exe); errNew != nil {
		if errBack := os.Rename(oldPath, exe); errBack != nil {
			core.LogWarn(errNew, "Could not put the new version in place, nor the old one back. The old version is %s, the new one %s; rename one of them to %s.", oldPath, newPath, exe)
		} else {
			core.LogWarn(errNew, "Could not put the new version in place; kept the old one. The new version is %s.", newPath)
		}
		return errNew
	}
	if err := core.RemoveExecutePermission(oldPath); err != nil {
		core.LogWarn(err, "Could not take the execute permission off the old version %s.", oldPath)
	}
	core.LogInfo("Updated %s to version %s. The old version is %s, which cannot be run; it is safe to remove.", exe, version, oldPath)
	core.Conf.Set(core.JoinKey(core.StateWord, "version"), version)
	if core.ExistingFile(core.Conf.ConfigFileUsed()) {
		if latestEln, err := latestElnVersion(); err == nil {
			core.Conf.Set(core.JoinKey(core.StateWord, "latest_eln"), latestEln)
		} else {
			core.LogDebugErr(err, "Could not refresh the latest ELN version after the update")
		}
		if err := core.WriteConfig(false); err != nil {
			core.LogWarn(err, "Failed to rewrite config file. You will also need to update the %s.version to %s in the %s file manually.", core.StateWord, version, core.Conf.ConfigFileUsed())
		}
	}
	return nil
}

// checkDownload compares the downloaded file with the size and the SHA-256
// ("sha256:<hex>") GitHub publishes for it.
func checkDownload(path, digest string, size int64) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return err
	}
	if size > 0 && n != size {
		return core.ToError("the download is %d bytes, GitHub publishes %d for it; nothing was changed", n, size)
	}
	if got := core.ReleaseDigestPrefix + hex.EncodeToString(h.Sum(nil)); got != digest {
		return core.ToError("the download does not match the checksum GitHub publishes for it; nothing was changed")
	}
	return nil
}

// ReleaseAssetDigest asks GitHub for the digest ("sha256:<hex>") and the size
// of one asset of a release: the downloaded program is checked against them.
// An error says why the update must not go on, and where to get the program
// by hand. A variable so that tests answer without the network.
var ReleaseAssetDigest = func(version, asset string) (digest string, size int64, err error) {
	byHand := core.ToSprintf("update by hand from %s/releases", core.RepositoryGH)
	owner, repo := repositoryOwnerAndName()
	apiURL := core.ToSprintf("%s/repos/%s/%s/releases/tags/%s", githubAPIBase, owner, repo, version)
	body, status, err := core.NetGetBytes(apiURL, map[string]string{"Accept": "application/vnd.github+json"}, core.NetMaxJSONBytes)
	if err != nil {
		return "", 0, core.ToError("could not read the checksum GitHub publishes for %s: %w; %s", asset, err, byHand)
	}
	if status != http.StatusOK {
		return "", 0, core.ToError("GitHub answered %d for %s, so there is no checksum to check the download against; %s", status, apiURL, byHand)
	}
	var release struct {
		Assets []struct {
			Name   string `json:"name"`
			Digest string `json:"digest"`
			Size   int64  `json:"size"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(body, &release); err != nil {
		return "", 0, core.ToError("could not read the release from %s: %w; %s", apiURL, err, byHand)
	}
	for _, a := range release.Assets {
		if a.Name != asset {
			continue
		}
		if !strings.HasPrefix(a.Digest, core.ReleaseDigestPrefix) || len(a.Digest) == len(core.ReleaseDigestPrefix) {
			return "", 0, core.ToError("GitHub gives no SHA-256 checksum for %s of release %s; %s", asset, version, byHand)
		}
		return a.Digest, a.Size, nil
	}
	return "", 0, core.ToError("release %s has no file %s on GitHub; %s", version, asset, byHand)
}

// repositoryOwnerAndName are the two last parts of core.RepositoryGH.
func repositoryOwnerAndName() (owner, repo string) {
	location := strings.Split(core.RepositoryGH, "/")
	return location[len(location)-2], location[len(location)-1]
}

// githubAPIBase is where GetLatestVersion asks; tests point it at a server.
var githubAPIBase = core.GitHubAPIURL

// CheckLatestVersion reads the version of the latest release from GitHub;
// an error when it can't (air-gapped, no answer, an answer it can't read).
// `system maintain update` uses it: it must not act on a guess.
var CheckLatestVersion = func() (string, error) {
	if core.Airgapped() {
		return "", core.ToError("this installation is air-gapped")
	}
	owner, repo := repositoryOwnerAndName()
	apiURL := core.ToSprintf("%s/repos/%s/%s/releases/latest", githubAPIBase, owner, repo)
	body, status, err := core.NetGetBytes(apiURL, map[string]string{"Accept": "application/vnd.github+json"}, core.NetMaxJSONBytes)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", core.ToError("GitHub answered %d for %s", status, apiURL)
	}
	var release struct {
		TagName string `json:"tag_name"`
	}
	if err := json.Unmarshal(body, &release); err != nil || release.TagName == "" {
		return "", core.ToError("could not read the latest release from %s", apiURL)
	}
	return release.TagName, nil
}

// GetLatestVersion is the version of the latest release for the routine
// check before every command: when it can't be read (air-gapped, GitHub
// not answering), the running version, i.e. "nothing newer", and the
// failure is logged as a decision.
var GetLatestVersion = func() (version string) {
	if core.Airgapped() {
		// A routine background check (AutoCheckUpdate runs on every command);
		// silently report "no update" rather than erroring the user's actual
		// command.
		return core.VersionCLI
	}
	version, err := CheckLatestVersion()
	if err != nil {
		core.LogDecision("", "latest chemOrc version").Str("choice", "current version").Err(err).
			Msg("The latest release could not be read; assuming nothing newer")
		return core.VersionCLI
	}
	return version
}

// OlderThanThis says whether version is older than this chemOrc: the latest
// release is, for someone who runs a pre-release of the next one. A version
// that can't be read is not called older.
func OlderThanThis(version string) bool {
	this, errThis := vercompare.NewVersion(core.VersionCLI)
	other, errOther := vercompare.NewVersion(version)
	return errThis == nil && errOther == nil && other.LessThan(this)
}

// SameAsThis says whether version is this chemOrc's own release, however it
// is written ("v3.0.0" or "3.0.0").
func SameAsThis(version string) bool {
	this, errThis := vercompare.NewVersion(core.VersionCLI)
	other, errOther := vercompare.NewVersion(version)
	if errThis != nil || errOther != nil {
		return strings.TrimPrefix(version, "v") == strings.TrimPrefix(core.VersionCLI, "v")
	}
	return other.Equal(this)
}

// NewerThanThis says whether version is a newer release than this chemOrc.
// A version that can't be read is not called newer.
func NewerThanThis(version string) bool {
	this, errThis := vercompare.NewVersion(core.VersionCLI)
	other, errOther := vercompare.NewVersion(version)
	return errThis == nil && errOther == nil && other.GreaterThan(this)
}

// updateCheckInterval is how often AutoCheckUpdate asks GitHub.
const updateCheckInterval = 24 * time.Hour

// AutoCheckUpdate checks, at most once per updateCheckInterval, whether a
// newer chemOrc release exists, refreshes cli_state.latest_eln and checks
// the ELN patch feed for the instances (patch.DailyFeedCheck). It runs
// before every command, so it must never block or abort that command: between
// checks it does nothing (no network), and a failed check only warns.
// Setting version_checked_on into the future disables it (system maintain update
// --disable-autocheck).
func AutoCheckUpdate() (required bool) {
	verKey, timeKey := core.JoinKey(core.StateWord, "version"), core.JoinKey(core.StateWord, "version_checked_on")
	if recorded := core.Conf.GetString(verKey); recorded != "" && NewerThanThis(recorded) {
		core.LogWarn(nil, "This is %s %s, but %s was last written by the newer %s. Use the newer one: this one may not know all its settings.", core.NameCLI, core.VersionCLI, core.Conf.ConfigFileUsed(), recorded)
	} else if recorded != "" && recorded != core.VersionCLI {
		core.ZLog.Info().Str("before", recorded).Str("now", core.VersionCLI).Msgf("Another version of %s last wrote %s.", core.NameCLI, core.Conf.ConfigFileUsed())
	}
	if lastCheckedOn := core.Conf.GetTime(timeKey); !lastCheckedOn.IsZero() && time.Since(lastCheckedOn) < updateCheckInterval {
		return false // checked recently, or disabled (a time in the future)
	}
	if core.Airgapped() {
		return false
	}
	existingVer, _ := vercompare.NewVersion(core.VersionCLI)
	newVer, errVer := vercompare.NewVersion(GetLatestVersion())
	required = errVer == nil && existingVer != nil && newVer.GreaterThan(existingVer)
	core.LogDebug("The latest version of %s is %s while this current version is %s.", core.NameCLI, newVer, core.VersionCLI)
	if core.GitHubFailedThisRun() {
		// GitHub just failed to answer: don't wait for the same limit again
		core.LogDecision("", "latest ELN version").Str("choice", "skipped").Str("reason", "GitHub did not answer the update check").
			Msg("Not checking for newer ELN releases this time")
	} else if latestEln, err := latestElnVersion(); err == nil {
		core.Conf.Set(core.JoinKey(core.StateWord, "latest_eln"), latestEln)
	} else {
		if core.AlreadyLogged(err) {
			// the failed download was warned about just before: one warning per failure
			core.LogDebugErr(err, "Could not check for newer %s releases; will try again next time.", core.NameProject)
		} else {
			core.LogWarn(err, "Could not check for newer %s releases; will try again next time.", core.NameProject)
		}
	}
	// the ELN patch feed: what each instance is offered, never applied
	patch.DailyFeedCheck()
	core.Conf.Set(timeKey, time.Now())
	if core.ExistingFile(core.Conf.ConfigFileUsed()) {
		core.WriteConfigIfUnlocked("the update-check time")
	}
	return
}

// latestElnVersion reads the ELN version of the latest release's compose
// file. Unlike ParseCompose it returns errors instead of aborting, because
// AutoCheckUpdate runs before every command.
func latestElnVersion() (string, error) {
	dest := core.WorkPath(core.ToSprintf("%s.latest.%s", core.GetNewUniqueID(), core.ComposeFilename))
	file, err := core.DownloadFile(core.LatestReleaseComposeURL, dest)
	if err != nil {
		return "", err
	}
	defer func() { _ = os.Remove(file) }()
	compose := viper.New()
	compose.SetConfigFile(file)
	if err := compose.ReadInConfig(); err != nil {
		return "", core.ToError("unreadable compose file from %s: %w", core.LatestReleaseComposeURL, err)
	}
	image := compose.GetString(core.JoinKey("services", core.PrimaryService, "image"))
	version := core.ElnVersionFromImage(image)
	if version == "" {
		return "", core.ToError("no ELN version in image %q from %s", image, core.LatestReleaseComposeURL)
	}
	return version, nil
}
