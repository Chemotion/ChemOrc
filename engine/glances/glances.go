// Package glances runs the System Dashboard: Glances, which shows how busy
// this machine is: processor, memory, disks, network, processes, containers
// and sensors.
package glances

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/webtool"
)

// Tool is the System Dashboard as a web tool. It answers requests for the
// host core.ToolHost only, which the dashboard's server sends.
var Tool = webtool.Register(&webtool.Tool{
	Companion:     core.GlancesCompanion,
	Title:         core.GlancesTitle,
	DefaultPort:   core.GlancesDefaultPort,
	PortPattern:   regexp.MustCompile(`"127\.0\.0\.1(?::|", "-p", ")(\d+)`),
	BasePath:      core.GlancesBasePath,
	DashboardOnly: true,
})

const (
	confFolder = "conf" // Glances' settings
	confFile   = "glances.conf"
	// diskFolder is an empty folder: mounted into the container, it gives the
	// figures of the disk that holds the work folder, and shows no file.
	diskFolder = "disk"
	// rootFolder is where the container has the machine's file systems, for
	// the figures of its disks.
	rootFolder = "/rootfs"
	// sharedNetwork is the line of a compose file made for an engine that
	// shares the machine's network with a container.
	sharedNetwork = "    network_mode: host\n"
)

// hostFiles are the machine's own name of its system and its time zone,
// shown in place of the image's, where there are any (Linux).
var hostFiles = []string{"/etc/os-release", "/etc/localtime"}

// disabled are Glances' plugins that have nothing to show without settings
// of their own (amps, folders, ports, vms), that ask a service outside
// (cloud), or that need the disks themselves (smart).
var disabled = []string{"amps", "cloud", "folders", "ports", "smart", "vms"}

// containerOnly are the plugins that would show the container's network
// instead of the machine's where that isn't shared.
var containerOnly = []string{"network", "connections", "ip", "wifi"}

// settings is Glances' configuration. /etc/hosts of a container lies on the
// disk that holds Docker's data. Of the machine's file systems, those are
// hidden that only repeat a disk (what containers and packages mount) or
// belong to the system.
func settings(host bool) string {
	fs := "hide=.*/(resolv.conf|hostname|os-release|localtime),/etc/glances,/usr/.*\n" +
		"alias=/chemorc:" + core.NameCLI + " folder,/etc/hosts:Docker data\n"
	if host {
		fs = "hide=/(etc|usr)/.*," + rootFolder + "/(snap|run|sys|proc|dev|boot/efi|mnt/wslg?|usr/lib)(/.*)?," + rootFolder + "/var/(lib|snap)/[^/]+/.+\n" +
			"alias=" + rootFolder + ":/\n"
	}
	return "# Written by " + core.NameCLI + ".\n" +
		"[outputs]\nurl_prefix=" + core.GlancesBasePath + "/\n" +
		"cors_origins=http://" + core.ToolHost + "\nwebui_allowed_hosts=" + core.ToolHost + "\n" +
		"[ip]\npublic_disabled=True\n" +
		"[fs]\n" + fs +
		"[diskio]\nhide=loop.*,ram.*\n"
}

// sharesHost reports whether the engine can give a container this machine's
// own network and file systems. Docker Desktop runs containers in a virtual
// machine, and a rootless engine in a network of its own: a port opened
// there on the "host" can't be reached from here.
func sharesHost() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	out, err := core.ExecCommand(nil, core.Virtualizer, "info", "--format", "{{.OperatingSystem}} {{.SecurityOptions}}")
	if err != nil {
		core.LogDebug("The %s can't tell what Docker runs on: %s", Tool.Title, err.Error())
		return false
	}
	return !strings.Contains(string(out), "Docker Desktop") && !strings.Contains(string(out), "rootless")
}

// Limited reports whether it can't show everything of this machine, because
// Docker doesn't share the machine's network with it. Before it is
// configured, that is a guess from the platform.
func Limited() bool {
	if !Tool.Configured() {
		return runtime.GOOS != "linux"
	}
	return !strings.Contains(string(Tool.ComposeContent()), sharedNetwork)
}

// Configure writes the System Dashboard's compose file and Glances' settings.
//
// To show everything, the container sees the machine's processes with how
// they were started, the Docker socket, and (where the engine shares them)
// its network and, read-only, its file systems. Glances itself only reads,
// but the Docker socket gives whoever takes over its container full control
// of the machine: so it answers on the loopback address only, the dashboard
// passes on no request that could change anything, and the container has a
// read-only root and one capability, to read other users' processes. It
// asks nothing outside.
func Configure(port int) (err error) {
	done := core.ActionStart(Tool.Companion.Name+" configure", "")
	defer func() { done(err, recover()) }()
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would configure the %s (port=%d) - no files written, nothing started.", Tool.Title, port)
		return nil
	}
	for _, folder := range []string{confFolder, diskFolder} {
		if err = os.MkdirAll(filepath.Join(Tool.Companion.Dir().String(), folder), 0755); err != nil {
			return err
		}
	}
	host := sharesHost()
	if err = os.WriteFile(filepath.Join(Tool.Companion.Dir().String(), confFolder, confFile), []byte(settings(host)), 0644); err != nil {
		return err
	}
	name, errName := os.Hostname()
	if errName != nil {
		core.LogDebug("The %s can't name this machine: %s", Tool.Title, errName.Error())
	}
	core.LogDecision("", "glances settings").Int("port", port).Bool("host_network", host).Msgf("%s configured", Tool.Title)
	return Tool.WriteCompose(compose(port, host, name, existing(hostFiles)))
}

func existing(files []string) []string {
	var found []string
	for _, f := range files {
		if core.ExistingFile(f) {
			found = append(found, f)
		}
	}
	return found
}

// hostnamePattern is what Docker takes as a container's host name.
var hostnamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]{0,62}$`)

// compose is the compose file. host: the container shares the machine's
// network and file systems; else name is the one it shows for the machine.
func compose(port int, host bool, name string, mounts []string) string {
	var sb strings.Builder
	off, address := disabled, "\"-B\", \"0.0.0.0\""
	if host {
		address = fmt.Sprintf("\"-B\", \"%s\", \"-p\", \"%d\"", core.LoopbackAddress, port)
	} else {
		off = append(slices.Clone(disabled), containerOnly...)
	}
	sb.WriteString("services:\n  glances:\n")
	sb.WriteString("    image: " + core.ImageGlances + "\n")
	sb.WriteString("    restart: always\n    init: true\n    pid: host\n    userns_mode: host\n")
	if host {
		sb.WriteString(sharedNetwork)
	} else if hostnamePattern.MatchString(name) {
		sb.WriteString("    hostname: \"" + name + "\"\n")
	}
	sb.WriteString("    read_only: true\n    tmpfs: [/tmp]\n    cap_drop: [ALL]\n    cap_add: [SYS_PTRACE]\n    security_opt: [\"no-new-privileges:true\"]\n")
	sb.WriteString("    environment:\n      - HOME=/tmp\n")
	sb.WriteString("    entrypoint: [\"/venv/bin/python3\", \"-m\", \"glances\"]\n")
	sb.WriteString("    command: [\"-C\", \"/etc/glances/" + confFile + "\", \"-w\", " + address + ", \"--disable-check-update\", \"--disable-autodiscover\", \"--disable-config-exec\", \"--disable-plugin\", \"" + strings.Join(off, ",") + "\"]\n")
	if !host {
		sb.WriteString(fmt.Sprintf("    ports:\n      - \"%s:%d:61208\"\n", core.LoopbackAddress, port))
	}
	// the folder, not the file: a mounted file is lost when it is replaced
	sb.WriteString("    volumes:\n      - ./" + confFolder + ":/etc/glances:ro\n      - /var/run/docker.sock:/var/run/docker.sock:ro\n")
	if host {
		sb.WriteString("      - /:" + rootFolder + ":ro" + rootPropagation() + "\n")
	} else {
		sb.WriteString("      - ./" + diskFolder + ":/chemorc:ro\n")
	}
	for _, f := range mounts {
		sb.WriteString("      - " + f + ":" + f + ":ro\n")
	}
	sb.WriteString("    labels:\n" + webtool.LabelLines(core.GlancesCompanion.Component))
	if !host {
		sb.WriteString(webtool.NetworkLines())
	}
	return sb.String()
}

// mountInfo lists this machine's mounts; tests replace it.
var mountInfo = "/proc/self/mountinfo"

// rootPropagation lets the container follow what is mounted and unmounted
// later, so that it doesn't hold on to a disk that is taken off. Docker
// refuses it where the root file system isn't shared, which systemd makes
// it.
func rootPropagation() string {
	data, err := os.ReadFile(mountInfo)
	if err != nil {
		return ""
	}
	for line := range strings.Lines(string(data)) {
		if f := strings.Fields(line); len(f) > 6 && f[4] == "/" && strings.HasPrefix(f[6], "shared:") {
			return ",rslave"
		}
	}
	return ""
}
