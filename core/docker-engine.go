package core

import (
	"runtime"
	"strings"
)

// hostOS is the platform chemOrc runs on; a variable so tests can name another.
var hostOS = runtime.GOOS

// DockerKind is what the Docker engine runs as, as far as `docker info` says.
type DockerKind int

const (
	// DockerUnknown: the engine did not say (it is not running, or answered
	// in a way chemOrc cannot read). Nothing is decided from it.
	DockerUnknown DockerKind = iota
	// DockerRootless: the engine runs as an ordinary user.
	DockerRootless
	// DockerDesktop: containers run in Docker Desktop's virtual machine.
	DockerDesktop
	// DockerRootful: the engine runs as root on this machine.
	DockerRootful
)

// engineKindArgs is EngineKind's question; it runs in a dry run too.
var engineKindArgs = []string{"info", "--format", "{{.OperatingSystem}} {{.SecurityOptions}}"}

// EngineKind asks Docker what it runs as: Docker Desktop, a rootless
// engine, or a rootful one. A platform other than Linux has Docker Desktop,
// and is not asked. An engine that cannot be asked, or whose answer has no
// list of security options, is DockerUnknown.
func EngineKind() DockerKind {
	if hostOS != "linux" {
		return DockerDesktop
	}
	out, err := ExecCommand(nil, Virtualizer, engineKindArgs...)
	if err != nil {
		LogDebug("Could not ask %s what it runs as: %s", Virtualizer, err.Error())
		return DockerUnknown
	}
	return engineKindOf(string(out))
}

// engineKindOf reads the answer of `docker info` to EngineKind's question.
func engineKindOf(info string) DockerKind {
	switch {
	case strings.Contains(info, "Docker Desktop"):
		return DockerDesktop
	case strings.Contains(info, "name=rootless"):
		return DockerRootless
	case strings.Contains(info, "[") && strings.Contains(info, "]"):
		return DockerRootful
	}
	return DockerUnknown
}

// String says it for the system details.
func (k DockerKind) String() string {
	switch k {
	case DockerRootless:
		return "rootless"
	case DockerDesktop:
		return "Docker Desktop"
	case DockerRootful:
		return "root"
	}
	return "unknown"
}
