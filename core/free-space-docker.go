package core

import (
	"os"
	"strings"

	"github.com/rs/zerolog"
)

// dockerRootDir is where Docker keeps its images on this host, as far as
// this process can look at it: "" when Docker doesn't tell, or the folder
// isn't reachable (Docker Desktop, a remote engine). A seam for tests.
var dockerRootDir = func() string {
	out, err := ExecCommand(nil, Virtualizer, "info", "--format", "{{.DockerRootDir}}")
	if err != nil {
		return ""
	}
	dir := strings.TrimSpace(string(out))
	if dir == "" {
		return ""
	}
	if _, err := os.Stat(dir); err != nil {
		return ""
	}
	return dir
}

// RequireImageSpace refuses a step (what) that adds about need bytes of
// images to Docker's storage when the file system holding it has less free.
// Where that storage can't be looked at, the check can't run: a warning
// says so, with the estimate, and the step goes on.
func RequireImageSpace(givenName, what string, need uint64) error {
	if need == 0 {
		return nil
	}
	dir := dockerRootDir()
	if dir == "" {
		LogInstance(givenName, zerolog.WarnLevel).Str("decision", "free space").Str("choice", "unmeasurable").Str("step", what).
			Uint64("estimate", need).
			Msgf("chemOrc can't measure the free space of Docker's storage on this system; make sure there is enough free disk space (about %.1f GB for this step) before going on.", float64(need)/1e9)
		return nil
	}
	return RequireFreeSpace(givenName, what, dir, need)
}

// MissingImages are the images of the list that are not in the local Docker
// cache, each once.
func MissingImages(images []string) (missing []string) {
	seen := map[string]bool{}
	for _, img := range images {
		if img == "" || seen[img] {
			continue
		}
		seen[img] = true
		if !ImagePresent(img) {
			missing = append(missing, img)
		}
	}
	return missing
}
