package api

import (
	"fmt"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/patch"
	"github.com/Chemotion/chemOrc/engine/proxy"
	"github.com/gomarten/marten"
)

func handleGetSystemInfo(c *marten.Ctx) error {
	stats, err := engine.GetSystemStats()
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(marten.M{
		"cliVersion":    stats.CLIVersion,
		"cpuCores":      stats.CPUCores,
		"os":            stats.OS,
		"arch":          stats.Arch,
		"dockerVersion": stats.DockerVersion,
		"dockerMode":    stats.DockerMode,
		"disk": marten.M{
			"total": fmt.Sprintf("%.1f GiB", stats.Disk.Total),
			"free":  fmt.Sprintf("%.1f GiB", stats.Disk.Free),
		},
		"memory": marten.M{
			"total": fmt.Sprintf("%.1f GiB", stats.Memory.Total),
			"free":  fmt.Sprintf("%.1f GiB", stats.Memory.Free),
		},
		// scheduled jobs that failed since they were last shown; the
		// dashboard shows them and clears them (POST /system/cron-failures/clear)
		"cronFailures": cronFailureMessages(),
		// services moved off a known-bad image when the server started; shown
		// once, cleared by POST /system/known-bad-images/clear
		"knownBadImages": knownBadNotices(),
		// "" unless GitHub has not been reached for over a week (the dashboard
		// shows it as a notice, as `instance check status` says it)
		"githubNotice": core.GitHubUnreachableNotice(time.Now()),
		// critical feed patches the instances lack: a banner until applied
		"criticalPatches": criticalPatchLines(),
		// certificates of the proxy that need attention ({message,
		// expired}), as `system check info` says them
		"certificateWarnings": certificateWarnings(),
		// whether a copy of the credentials file is kept: a notice until it is
		"credentials": credentialsStatus(),
		// the address of an instance reached only from this machine: the
		// new-instance form shows it when web access is off
		"localAddress": core.AddressDefault,
		// the admin account every new ELN comes with: the new-instance form
		// asks for one that differs from it
		"defaultAdmin": marten.M{"email": core.ELNDefaultAdminEmail},
	})
}

// cronFailureMessages are the remembered failures of scheduled jobs, as
// the user reads them.
func cronFailureMessages() []string {
	failures, err := core.CronFailures()
	if err != nil {
		core.ZLog.Debug().Err(err).Msgf("Could not read %s", core.CronFailuresFilename)
	}
	messages := []string{}
	for _, failure := range failures {
		messages = append(messages, core.CronFailureMessage(failure))
	}
	return messages
}

// handleClearCronFailures forgets the failures of scheduled jobs: the
// dashboard has shown them.
func handleClearCronFailures(c *marten.Ctx) error {
	if _, err := core.TakeCronFailures(); err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(marten.M{"status": "cleared"})
}

// criticalPatchLines are the critical warnings of the ELN patch feed.
func criticalPatchLines() []patch.CriticalLine {
	lines := patch.CriticalPatches()
	if lines == nil {
		return []patch.CriticalLine{}
	}
	return lines
}

// certificateWarnings are the proxy certificates that need attention.
func certificateWarnings() []proxy.CertificateWarning {
	warnings := proxy.CertificateWarnings(time.Now())
	if warnings == nil {
		return []proxy.CertificateWarning{}
	}
	return warnings
}
