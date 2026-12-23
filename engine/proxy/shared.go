package proxy

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/goaccess"
)

// Containers of your own behind chemOrc's Traefik: Traefik routes every
// container that carries traefik.enable=true and the label RouteLabel names
// (its --providers.docker.constraints), on the network SharedNetworkName,
// which chemOrc makes and keeps while Traefik is the proxy. chemOrc never
// changes those containers; before it stops or removes Traefik it names
// them (OtherContainers) and asks.

// sharedNetworkKey is the shared network's key in the proxy's compose file.
const sharedNetworkKey = "shared"

// SharedNetworkName is the network other containers join to be routed by
// this installation's Traefik.
func SharedNetworkName() string {
	return ProxyProjectName() + "-" + core.ProxySharedNetworkSuffix
}

// RouteLabel is the label (key=value) a container of your own needs for
// this installation's Traefik to route it.
func RouteLabel() string {
	return traefikProxyLabel + "=" + ProxyProjectName()
}

// OtherContainersError: Traefik is to stop or go while containers that are
// not chemOrc's use it. Names lists them.
type OtherContainersError struct {
	Action string
	Names  []string
}

func (e *OtherContainersError) Error() string {
	return fmt.Sprintf("other containers use the reverse proxy (Traefik): %s. They can't be reached through it once it %s",
		strings.Join(e.Names, ", "), e.Action)
}

// OtherContainers lists, by name, the containers that are not chemOrc's but
// use this installation's Traefik: those carrying RouteLabel, and those on
// the shared network. None unless Traefik is the configured proxy. A
// variable for the tests of the callers.
var OtherContainers = otherContainers

func otherContainers() ([]string, error) {
	settings, ok := ReadProxySettings()
	if !ok || settings.Type != "traefik" || core.DryRun() {
		return nil, nil
	}
	ours := map[string]bool{ProxyProjectName(): true}
	if instances, err := core.GetInstances(); err == nil {
		for _, inst := range instances {
			ours[inst.Name] = true
		}
	}
	out, err := core.ExecCommand(nil, core.Virtualizer, "ps", "-a", "--filter", "label="+RouteLabel(),
		"--format", `{{.Names}}	{{.Label "com.docker.compose.project"}}`)
	if err != nil {
		return nil, fmt.Errorf("could not list the containers routed by Traefik: %w", err)
	}
	var names []string
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		name, project, _ := strings.Cut(line, "\t")
		if name = strings.TrimSpace(name); name != "" && !ours[strings.TrimSpace(project)] {
			names = append(names, name)
		}
	}
	// the network: also a container that joined it without the label
	if out, err := core.ExecCommand(nil, core.Virtualizer, "network", "inspect", "--format",
		`{{range .Containers}}{{.Name}}{{"\n"}}{{end}}`, SharedNetworkName()); err == nil {
		for name := range strings.SplitSeq(string(out), "\n") {
			if name = strings.TrimSpace(name); name != "" && !strings.HasPrefix(name, ProxyProjectName()+"-") {
				names = append(names, name)
			}
		}
	}
	slices.Sort(names)
	return slices.Compact(names), nil
}

// CheckOtherContainers returns an *OtherContainersError when containers that
// are not chemOrc's use Traefik and force is false; action says what is to
// happen to Traefik ("stops", "is removed").
func CheckOtherContainers(action string, force bool) error {
	names, err := OtherContainers()
	if err != nil {
		return err
	}
	if len(names) == 0 {
		return nil
	}
	if force {
		core.LogDecision("", "proxy and other containers").Str("choice", "go on").Strs("containers", names).
			Str("reason", "confirmed").Msgf("Going on although other containers use Traefik: %s.", strings.Join(names, ", "))
		return nil
	}
	return &OtherContainersError{Action: action, Names: names}
}

// errUnsupportedSwitch: chemOrc changes the proxy's type from nginx only.
const errUnsupportedSwitch = "%s changes the reverse proxy from nginx to Traefik or Apache only, not from %s to %s. " +
	"Remove the proxy first (`%s system plugins proxy remove`; the dashboard: Plugins → Reverse Proxy Settings → Remove), then set up %s"

// CheckTypeSwitch refuses a change of the proxy's type from from to to,
// unless it is one chemOrc supports: none yet, the same type, or nginx to
// Traefik or Apache.
func CheckTypeSwitch(from, to string) error {
	if from == "" || from == to || (from == "nginx" && (to == "traefik" || to == "apache")) {
		return nil
	}
	return core.ToError(errUnsupportedSwitch, core.NameCLI, from, to, core.CommandForCLI, to)
}

// ErrProxyShibboleth: the proxy can't be removed while it guards the
// Shibboleth sign-in.
var ErrProxyShibboleth = fmt.Errorf("the reverse proxy runs the Shibboleth sign-in. Take Shibboleth off first (`%s system plugins sign-in shibboleth idp --off`), and switch the ELN's button off", core.CommandForCLI)

// RemoveProxy takes the reverse proxy away: it stops it, moves its folder
// aside (proxy.removed-<date>, with its certificates and logs), and gives
// every instance its own address back; restart names the running instances
// that keep the proxy's address until they are restarted. The callers check
// first: CheckOtherContainers, and that no ELN shows a Shibboleth button.
func RemoveProxy() (restart []string, err error) {
	done := core.ActionStart("proxy remove", "")
	defer func() { done(err, recover()) }()
	settings, ok := ReadProxySettings()
	if !ok {
		return nil, core.ToError("no reverse proxy is set up")
	}
	if settings.Shibboleth {
		return nil, ErrProxyShibboleth
	}
	if instances, errList := core.GetInstances(); errList == nil {
		for _, inst := range proxiedInstances(instances) {
			if instanceStatus(inst.Name) == core.StatusUp {
				restart = append(restart, inst.Name)
			}
		}
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would stop the %s reverse proxy, move its folder aside and give every instance its own address back.", settings.Type)
		return restart, nil
	}
	if err := StopProxy(); err != nil {
		return nil, err
	}
	dir := core.ProxyCompanion.Dir()
	// a second removal within the same second must not meet the first's folder
	base := dir + core.RemovedFolderInfix + time.Now().Format(core.FileStampLayout)
	aside := base
	for n := 2; ; n++ {
		if _, errStat := os.Lstat(aside); os.IsNotExist(errStat) {
			break
		}
		aside = core.ToSprintf("%s-%d", base, n)
	}
	if err := os.Rename(dir, aside); err != nil {
		return nil, fmt.Errorf("could not move the proxy's folder aside: %w", err)
	}
	core.LogDecision("", "proxy remove").Str("choice", "folder moved aside").Str("folder", aside).
		Str("reason", "its certificates and logs are kept").Msgf("Moved the proxy's folder to %s, with its certificates and logs.", aside)
	// the Network Dashboard reads the proxy's log, which is gone with it; a
	// start would make an empty proxy folder for its mount
	if status, _ := goaccess.Tool.Status(); status == "Running" {
		if errStop := goaccess.Tool.Stop(); errStop != nil {
			core.LogWarn(errStop, "Could not stop the Network Dashboard, which has no proxy log to read any more")
		} else {
			core.LogDecision("", "proxy remove").Str("choice", "Network Dashboard stopped").Str("reason", "it reads the proxy's log").
				Msg("Stopped the Network Dashboard: it reads the proxy's log, and there is no proxy now.")
		}
	}
	err = refreshPublicURLs() // rewrites each compose.orc.yml, its proxy routing too
	pruneProxyNetworks()
	return restart, err
}
