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

// EngineKind asks Docker what it runs as: Docker Desktop, a rootless
// engine, or a rootful one. A platform other than Linux has Docker Desktop,
// and is not asked. An engine that cannot be asked, or whose answer has no
// list of security options, is DockerUnknown.
func EngineKind() DockerKind {
	if hostOS != "linux" {
		return DockerDesktop
	}
	out, err := ExecCommand(nil, Virtualizer, "info", "--format", "{{.OperatingSystem}} {{.SecurityOptions}}")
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

// RootfulDocker reports whether the engine runs as root on this machine.
func RootfulDocker() bool {
	return EngineKind() == DockerRootful
}

// RootfulDockerAccepted reports whether the user accepted the risk of a
// rootful engine (cli_state.accept-rootful-docker in chem_orc.yml, set with
// --accept-rootful-docker, sticky like --airgap).
func RootfulDockerAccepted() bool {
	return Conf.GetBool(JoinKey(StateWord, "accept-rootful-docker"))
}

// PersistRootfulDockerAccepted stores the user's choice the way PersistAirgap
// stores --airgap: set directly, not bound with Conf.BindPFlag (see
// PersistAirgap for why), and the value given is stored, so
// --accept-rootful-docker=false takes the acceptance back. A call that
// changes nothing writes nothing.
func PersistRootfulDockerAccepted(accepted bool) error {
	if RootfulDockerAccepted() == accepted {
		return nil
	}
	Conf.Set(JoinKey(StateWord, "accept-rootful-docker"), accepted)
	if PendingMigration != "" {
		return nil // the takeover of the chemCLI folder writes chem_orc.yml with it
	}
	return WriteConfig(!ExistingFile(Conf.ConfigFileUsed()))
}

// RootfulDockerRisk says what is at stake with a rootful engine, and where to read of the alternative.
func RootfulDockerRisk() string {
	return ToSprintf("Docker runs as root on this machine, so root inside a container is root on the machine: whoever takes over a container can take over the machine. Docker's rootless mode avoids that: %s", RootlessGuideURL)
}

// RootfulDockerRefusal is the error that stops a run on a rootful engine
// the user did not accept; nil when the engine is not rootful or the risk is
// accepted.
func RootfulDockerRefusal() error {
	if RootfulDockerAccepted() || !RootfulDocker() {
		return nil
	}
	return ToError("%s %s refuses to act on it unless you accept that risk: run it with --accept-rootful-docker", RootfulDockerRisk(), NameCLI)
}

// RootfulDockerWarning is the line shown on every run (and in the dashboard)
// where the risk was accepted; "" when the engine is not rootful or the risk
// is not accepted (then it is refused, or asked).
func RootfulDockerWarning() string {
	if !RootfulDockerAccepted() || !RootfulDocker() {
		return ""
	}
	return ToSprintf("Docker runs as root here, as you accepted: root in a container is root on this machine. Rootless mode avoids that: %s", RootlessGuideURL)
}
