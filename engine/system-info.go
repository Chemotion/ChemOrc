package engine

import (
	"fmt"
	"math"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/proxy"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/mem"
)

// matches "Docker version X.Y.Z" (any case) and captures just the version
// token, discarding everything after it (e.g. ", build d1c06ef")
var dockerVersionRegex = regexp.MustCompile(`(?i)^docker\s+version\s+([^\s,]+)`)

// DiskSpace represents host disk statistics in GiB.
type DiskSpace struct {
	Total float64 `json:"total"`
	Free  float64 `json:"free"`
}

// MemoryInfo represents host memory statistics in GiB.
type MemoryInfo struct {
	Total float64 `json:"total"`
	Free  float64 `json:"free"`
}

// SystemStats represents compiled system statistics.
type SystemStats struct {
	CLIVersion    string     `json:"cliVersion"`
	CPUCores      int        `json:"cpuCores"`
	OS            string     `json:"os"`
	Arch          string     `json:"arch"`
	DockerVersion string     `json:"dockerVersion"`
	DockerMode    string     `json:"dockerMode"`
	Disk          DiskSpace  `json:"disk"`
	Memory        MemoryInfo `json:"memory"`
}

// diskStatsPath is the folder whose disk is measured: the one the instances
// live on, or the root when no work folder is known.
func diskStatsPath() string {
	if dir := core.WorkDir; dir != "" && dir != "." {
		if core.ExistingDir(dir) {
			return dir
		}
	}
	return "/"
}

// GetDiskSpaceStats retrieves local host disk statistics object.
func GetDiskSpaceStats() (ds DiskSpace, err error) {
	diskStat, err := disk.Usage(diskStatsPath())
	if err != nil {
		core.LogWarn(err, "Failed to retrieve information about disk space.")
		return DiskSpace{Total: -1, Free: -1}, err
	}
	ds.Total = float64(diskStat.Total) / math.Pow(2, 30)
	ds.Free = float64(diskStat.Free) / math.Pow(2, 30)
	return
}

// GetMemoryStats retrieves local host memory statistics object.
func GetMemoryStats() (mi MemoryInfo, err error) {
	memStat, err := mem.VirtualMemory()
	if err != nil {
		core.LogWarn(err, "Failed to retrieve information about memory.")
		return MemoryInfo{Total: -1, Free: -1}, err
	}
	mi.Total = float64(memStat.Total) / math.Pow(2, 30)
	mi.Free = float64(memStat.Available) / math.Pow(2, 30)
	return
}

// GetSystemStats compiles structured system statistics for reporting and API.
func GetSystemStats() (stats SystemStats, err error) {
	stats.CLIVersion = core.VersionCLI
	stats.CPUCores = runtime.NumCPU()
	stats.OS = runtime.GOOS
	stats.Arch = runtime.GOARCH

	dockerVersion := "Unknown"
	if res, err := core.ExecCommand(nil, core.Virtualizer, "--version"); err == nil {
		dockerVersion = strings.TrimSpace(string(res))
		// `docker --version` prints e.g. "Docker version 29.5.3, build d1c06ef".
		// Extract just the x.y.z token here, once, at the source — every caller
		// (API/GUI, and any future CLI text) gets a bare version and supplies
		// its own label instead of inheriting Docker's phrasing or build tag.
		if m := dockerVersionRegex.FindStringSubmatch(dockerVersion); m != nil {
			dockerVersion = m[1]
		}
	}
	stats.DockerVersion = dockerVersion
	stats.DockerMode = core.EngineKind().String()

	if ds, err := GetDiskSpaceStats(); err == nil {
		stats.Disk = ds
	}
	if mi, err := GetMemoryStats(); err == nil {
		stats.Memory = mi
	}
	return
}

// GetDiskSpace retrieves local host disk statistics as formatted string (for CLI).
func GetDiskSpace() (msg string) {
	if ds, err := GetDiskSpaceStats(); err == nil {
		msg = fmt.Sprintf("\n- Disk space:\n  - %7.1fGi (total) %7.1fGi (free)", ds.Total, ds.Free)
	}
	return
}

// GetMemory retrieves local host memory statistics as formatted string (for CLI).
func GetMemory() (msg string) {
	if mi, err := GetMemoryStats(); err == nil {
		msg = fmt.Sprintf("\n- Memory:\n  - %7.1fGi (total) %7.1fGi (free)", mi.Total, mi.Free)
	}
	return
}

// GetSystemInfo compiles system details for reporting as formatted string.
func GetSystemInfo() (info string) {
	info += core.ToSprintf("\n- CPU Cores: %d", runtime.NumCPU())
	info += GetDiskSpace()
	info += GetMemory()
	info += core.ToSprintf("\n- Docker mode: %s", core.EngineKind())
	info += core.ToSprintf("\n- Docker starts at boot: %s", DockerStartsAtBoot(runtime.GOOS))
	for _, w := range proxy.CertificateWarnings(time.Now()) {
		info += "\n- WARNING: " + w.Message
	}
	return
}

// systemdUnitState matches what `systemctl is-enabled` prints for a unit:
// enabled, disabled, static, masked, ...
var systemdUnitState = regexp.MustCompile(`^[a-z][a-z-]*$`)

// DockerStartsAtBoot reports whether Docker starts when the host boots:
// instances (restart: unless-stopped) only come back after a reboot if it
// does (GitHub #40). On Linux it asks systemd about docker.service, which
// prints the state even when it exits non-zero ("disabled" exits 1);
// "unknown" when systemctl is missing or prints no state. Docker Desktop
// (macOS, Windows) has no such query.
func DockerStartsAtBoot(goos string) string {
	if goos != "linux" {
		return "not checked (Docker Desktop: enable 'Start Docker Desktop when you sign in')"
	}
	out, _ := core.ExecCommand(nil, "systemctl", "is-enabled", "docker")
	state := strings.TrimSpace(string(out))
	switch {
	case state == "enabled":
		return state
	case systemdUnitState.MatchString(state):
		return state + " (instances stay down after a reboot until Docker is started; to change that: sudo systemctl enable docker)"
	default:
		return "unknown"
	}
}
