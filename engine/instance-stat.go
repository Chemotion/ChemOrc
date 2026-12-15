package engine

import (
	"strings"

	"github.com/Chemotion/chemOrc/core"
)

// StatusNoContainers is what InstanceShutDownStatus reports for an instance
// that `docker ps` answers for with no containers at all.
const StatusNoContainers = "without containers"

// InstanceShutDownStatus is the guard of actions that take an instance's
// containers down (upgrade, reset): it returns the instance's status and
// whether the instance is shut down. Exited and Created are; so is an
// instance without any containers — `docker ps` answered and listed none,
// e.g. after a failed upgrade or reset took them down — so such an action
// can be retried. A failed `docker ps` ("unknown") is not: chemOrc can't
// tell whether the instance runs. Under --dry-run `docker ps` doesn't really
// run, so an unknown status passes there, as before.
func InstanceShutDownStatus(givenName string) (status string, shutDown bool) {
	status = core.InstanceStatus(givenName)
	if core.IsShutDown(status) {
		return status, true
	}
	if status != "unknown" {
		return status, false
	}
	if core.DryRun() {
		return status, true
	}
	res, err := core.ExecCommand(nil, core.Virtualizer, "ps", "-a", "--filter", "label="+core.LabelProject+"="+core.GetInternalName(givenName), "--format", "{{.Names}}")
	if err == nil && strings.TrimSpace(string(res)) == "" {
		return StatusNoContainers, true
	}
	return status, false
}

// InstanceUpStatus is the guard of actions that need a running instance
// (the user commands): it returns the instance's status and whether it is
// Up. Under --dry-run `docker ps` doesn't really run, so the status can't be
// read ("unknown"): the dry run then goes on as if the instance were Up, and
// says so, to show what the command would do.
func InstanceUpStatus(givenName string) (status string, up bool) {
	status = core.InstanceStatus(givenName)
	if status == core.StatusUp {
		return status, true
	}
	if status == "unknown" && core.DryRun() {
		core.LogInfo("[DRY-RUN] Cannot read the status of %s; showing what would happen if it is Up.", givenName)
		return status, true
	}
	return status, false
}

// InstanceStatusReport logs the status of the instance and returns it.
func InstanceStatusReport(givenName string) string {
	status := core.InstanceStatus(givenName)
	core.LogInfo("The status of %s is: %s.", givenName, status)
	return status
}

// InstanceStat prints and processes docker container stats: of the running
// containers of the instance, found by their compose labels.
func InstanceStat(givenName string) error {
	core.LogInfo("Its stats are:")
	containers, err := core.ServiceContainers(givenName, true)
	if err != nil {
		return core.ToError("could not list the containers of %s: %w", givenName, err)
	}
	if len(containers) == 0 {
		core.LogWarn(core.ToError("no running containers"), "No statistics for %s", givenName)
		return nil
	}
	args := []string{"stats", "--no-stream", "--format", "{{.ID}}|{{.MemUsage}}|{{.MemPerc}}|{{.CPUPerc}}"}
	for _, c := range containers {
		args = append(args, c.ID)
	}
	res, err := core.ExecCommand(nil, core.Virtualizer, args...)
	if err != nil {
		return core.ToError("failed to get stats from %s: %w", core.Virtualizer, err)
	}
	core.LogInfo("%10s %10s %10s %10s %10s", "Name", "ID", " Memory", "Mem %", "CPU %")
	core.LogInfo("---------- ---------- ---------- ---------- ----------")
	for _, line := range strings.Split(string(res), "\n") {
		f := strings.Split(strings.TrimSpace(line), "|")
		if len(f) != 4 {
			continue
		}
		memUsed, _, _ := strings.Cut(f[1], " /")
		for _, c := range containers {
			if strings.HasPrefix(c.ID, f[0]) || strings.HasPrefix(f[0], c.ID) {
				core.LogInfo("%10s %10.10s %10s %10s %10s", c.Service, f[0], memUsed, f[2], f[3])
			}
		}
	}
	return nil
}
