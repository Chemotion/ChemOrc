package core

import (
	"strings"
)

// Helper containers are the short `docker run --rm` ones chemOrc uses to
// read, copy or hand over files. Docker removes one when it ends, but not
// when chemOrc is cut off between its creation and its start (a lost SSH
// connection, a kill): it then stays, never started, and a volume it mounts
// can't be removed. Their labels tell them apart from everybody else's.

// HelperRun is the start of the arguments of `docker run` for a helper
// container, followed by args.
func HelperRun(args ...string) []string {
	argv := []string{"run", "--rm"}
	if label := InstallationLabelValue(); label != "" {
		argv = append(argv, "--label", ComponentLabel+"="+HelperComponent, "--label", label)
	}
	return append(argv, args...)
}

// RemoveLeftoverHelpers removes the helper containers of the installation
// ids that are not running: those that mount a volume of the instance with
// the internal name project, or all of them when project is "". Call it
// before a volume is removed. A failure is only logged: the removal of the
// volume then says what is wrong.
func RemoveLeftoverHelpers(project string, installationIDs ...string) {
	if DryRun() {
		return
	}
	for _, id := range installationIDs {
		if id == "" {
			continue
		}
		out, err := ExecCommand(nil, Virtualizer, "ps", "-a", "--no-trunc",
			"--filter", "label="+ComponentLabel+"="+HelperComponent, "--filter", "label="+InstallationLabel+"="+id,
			"--filter", "status=created", "--filter", "status=exited", "--filter", "status=dead",
			"--format", "{{.ID}}\t{{.Mounts}}")
		if err != nil {
			LogWarn(err, "Could not look for helper containers left behind; look for containers labelled %s=%s.", ComponentLabel, HelperComponent)
			continue
		}
		for line := range strings.Lines(string(out)) {
			container, mounts, _ := strings.Cut(strings.TrimSpace(line), "\t")
			if container == "" || project != "" && !mountsVolumeOf(mounts, project) {
				continue
			}
			// without -f: one that has started meanwhile is at work
			if out, err := ExecCommand(nil, Virtualizer, "rm", container); err != nil {
				LogWarn(err, "Could not remove the helper container %s left behind: %s", container, LastLines(out, 3))
				continue
			}
			LogInfo("Removed a helper container that an interrupted run left behind.")
		}
	}
}

// mountsVolumeOf reports whether mounts, a comma-separated list of volume
// names and folders, has a volume of the instance project.
func mountsVolumeOf(mounts, project string) bool {
	for mount := range strings.SplitSeq(mounts, ",") {
		if strings.HasPrefix(mount, project+"_") {
			return true
		}
	}
	return false
}
