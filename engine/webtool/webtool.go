// Package webtool runs the web tools chemOrc offers beside the instances
// (its plugins: Dozzle, GoAccess, Glances). Each is a compose project of its
// own, in its companion's folder, that answers on this machine's loopback
// address only; chemOrc's dashboard serves it under BasePath, behind the
// dashboard's sign-in. What a tool's compose file holds is its own package's
// business; this one starts, stops and reads it.
package webtool

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// Tool is one web tool.
type Tool struct {
	Companion *core.Companion
	// Title is what people call it, in messages.
	Title string
	// DefaultPort is the loopback port it is offered on, PortPattern where
	// its compose file names the chosen one (the first group).
	DefaultPort int
	PortPattern *regexp.Regexp
	// BasePath is where the dashboard serves it, without a trailing slash.
	BasePath string
	// DashboardOnly: only the dashboard shows it; what its port serves is
	// no page of its own.
	DashboardOnly bool
}

// tools are the registered ones.
var tools []*Tool

// Register adds a tool (its package does, in an init), and makes its
// companion "configured" when its compose file exists.
func Register(t *Tool) *Tool {
	t.Companion.Configured = t.Configured
	tools = append(tools, t)
	return t
}

// RegisterForTest registers a tool for the test t only: the tools are as
// they were once t ends.
func RegisterForTest(t interface{ Cleanup(func()) }, tool *Tool) *Tool {
	before := tools
	t.Cleanup(func() { tools = before })
	return Register(tool)
}

// Configured reports whether it has been set up (its compose file exists).
func (t *Tool) Configured() bool {
	_, err := os.Stat(t.Companion.ComposePath())
	return err == nil
}

// ComposeContent is its compose file, nil while it isn't configured: the
// file is the only record of its settings.
func (t *Tool) ComposeContent() []byte {
	data, err := os.ReadFile(t.Companion.ComposePath())
	if err != nil {
		return nil
	}
	return data
}

// Files is the content of its compose file and its other configuration files
// (its companion's ExtraFiles) in one, nil while it isn't configured: it
// tells whether a configure changed anything that a running one has to be
// started again for.
func (t *Tool) Files() []byte {
	content := t.ComposeContent()
	for _, pattern := range t.Companion.ExtraFiles {
		paths, _ := filepath.Glob(filepath.Join(t.Companion.Dir(), filepath.FromSlash(pattern)))
		for _, path := range paths { // in a fixed order
			data, err := os.ReadFile(path)
			if err != nil {
				core.LogDebug("Could not read %s: %s", path, err.Error())
			}
			content = append(append(content, "\n"+path+"\n"...), data...)
		}
	}
	return content
}

// WriteCompose writes its compose file, readable by the containers' users,
// with the installation's own project name in front: the folder's name would
// be every installation's project on this machine, and one would replace
// another's.
func (t *Tool) WriteCompose(content string) error {
	dir := t.Companion.Dir()
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	if id := core.InstallationID(); len(id) >= core.InstallationProxyIDChars {
		content = "name: " + core.ToolProjectPrefix + t.Companion.Name + "-" + id[:core.InstallationProxyIDChars] + "\n" + content
	}
	return os.WriteFile(filepath.Join(dir, core.ComposeFilename), []byte(content), 0644)
}

// LabelLines are the label lines of one of its services, for a compose file
// with the usual indentation.
func LabelLines(component string) string {
	lines := "      - " + core.ComponentLabel + "=" + component + "\n      - " + core.ManagedLabel + "\n"
	if label := core.InstallationLabelValue(); label != "" {
		lines += "      - " + label + "\n"
	}
	return lines
}

// NetworkLines label its default network with the installation; "" without
// an installation.
func NetworkLines() string {
	label := core.InstallationLabelValue()
	if label == "" {
		return ""
	}
	return "networks:\n  default:\n    labels:\n      - " + label + "\n"
}

// Port is the loopback port it is published on, 0 while it isn't configured
// or its compose file names none.
func (t *Tool) Port() int {
	m := t.PortPattern.FindSubmatch(t.ComposeContent())
	if m == nil {
		return 0
	}
	port, _ := strconv.Atoi(string(m[1]))
	return port
}

// URL is where it answers directly on this machine.
func (t *Tool) URL() (string, error) {
	if !t.Configured() {
		return "", t.notConfigured()
	}
	port := t.Port()
	if port == 0 {
		return "", fmt.Errorf("could not determine %s's configured port", t.Title)
	}
	return fmt.Sprintf("http://%s:%d%s/", core.LoopbackAddress, port, t.BasePath), nil
}

// ProxyPorts lists the ports of the reverse proxy, running or not (the
// proxy's package sets it): they belong to it, not to a tool.
var ProxyPorts = func() []int { return nil }

// Owner names what a port belongs to when it is not t's: another tool (by
// the port its compose file has or the one it is offered on), the reverse
// proxy or an instance, each running or not; "" when it is nobody's.
func (t *Tool) Owner(port int) string {
	if owner := ToolOwner(port, t); owner != "" {
		return owner
	}
	if owner := ProxyOwner(port); owner != "" {
		return owner
	}
	return InstanceOwner(port)
}

// ProxyOwner names the reverse proxy when the port is one of its, running
// or not; "" when it is not.
func ProxyOwner(port int) string {
	if slices.Contains(ProxyPorts(), port) {
		return "the reverse proxy"
	}
	return ""
}

// InstanceOwner names the instance of this work folder whose host port is
// the port, running or not (a stopped one looks free to a bind, and then
// fails to start); "" when none has it.
func InstanceOwner(port int) string {
	insts, err := core.GetInstances()
	if err != nil {
		return ""
	}
	for _, given := range slices.Sorted(maps.Keys(insts)) {
		if int(insts[given].Port) == port {
			return "the instance " + given
		}
	}
	return ""
}

// ToolOwner is the title of the tool, other than except (nil: any), that the
// port belongs to; "" when it belongs to none.
func ToolOwner(port int, except *Tool) string {
	for _, other := range tools {
		if other != except && (other.DefaultPort == port || other.Port() == port) {
			return other.Title
		}
	}
	return ""
}

// CheckPort says whether t may be configured for port: a number in range, no
// port of another tool or of the reverse proxy, and nothing listening on it
// (except t itself, while it runs on its own port). Both the command line
// and the dashboard use it; it writes nothing.
func (t *Tool) CheckPort(port int) error {
	if port <= 0 || port > core.MaxPort {
		return fmt.Errorf("port must be a number between 1 and %d", core.MaxPort)
	}
	if owner := t.Owner(port); owner != "" {
		return fmt.Errorf("port %d belongs to %s; choose another port for %s", port, owner, t.Title)
	}
	if port == t.Port() {
		if status, err := t.Status(); err == nil && status == "Running" {
			return nil
		}
	}
	return core.CheckPortAvailable(port)
}

// instancePorts are the host ports of the instances, running or not.
func instancePorts() map[int]bool {
	ports := map[int]bool{}
	for _, port := range core.AllPorts() {
		ports[int(port)] = true
	}
	return ports
}

// FreePort is the first free port from DefaultPort on, leaving out those
// that belong to another tool or to the reverse proxy, running or not.
func (t *Tool) FreePort() (int, error) {
	taken := map[int]bool{}
	for _, other := range tools {
		if other != t {
			taken[other.DefaultPort] = true
			taken[other.Port()] = true
		}
	}
	for _, port := range ProxyPorts() {
		taken[port] = true
	}
	for port := range instancePorts() {
		taken[port] = true
	}
	last := t.DefaultPort + core.ToolPortTries - 1
	for port := t.DefaultPort; port <= last; port++ {
		if taken[port] {
			continue
		}
		if err := core.CheckPortAvailable(port); err == nil {
			core.LogDecision("", t.Companion.Name+" port").Int("port", port).Msgf("%s gets port %d", t.Title, port)
			return port, nil
		}
	}
	return 0, core.ToError("no free port for %s from %d to %d", t.Title, t.DefaultPort, last)
}

// Status is "Not Configured", "Running", "Stopped" or, with an error,
// "Unknown".
func (t *Tool) Status() (string, error) {
	if !t.Configured() {
		return "Not Configured", nil
	}
	res, err := core.ExecCommand(nil, core.Virtualizer, "compose", "-f", t.Companion.ComposePath(), "ps", "--format", "{{.Status}}")
	if err != nil {
		return "Unknown", err
	}
	if status := string(res); strings.Contains(status, core.StatusUp) || strings.Contains(status, "Running") {
		return "Running", nil
	}
	return "Stopped", nil
}

// Settle waits for a started container to end if it is going to; a test sets
// it to nothing.
var Settle = time.Sleep

// Start starts it, and checks that it runs: a container that can't bind its
// port is created and ends at once, which `up` doesn't report. What was
// created but doesn't run is removed again.
func (t *Tool) Start() error {
	if !t.Configured() {
		return t.notConfigured()
	}
	if err := t.portFree(); err != nil {
		return fmt.Errorf("failed to start %s: %w", t.Title, err)
	}
	if err := core.PullMissing("", t.Companion.Dir()); err != nil {
		return fmt.Errorf("failed to download %s: %w", t.Title, err)
	}
	return t.up("start", "up", "-d")
}

// portFree refuses a port that something else listens on, while the tool
// itself doesn't run. A tool on the machine's own network reports that only
// after a while, when `up` and the check after it have long passed.
func (t *Tool) portFree() error {
	if core.DryRun() {
		return nil
	}
	port := t.Port()
	if port == 0 { // not to be told from its compose file
		return nil
	}
	if status, err := t.Status(); err != nil || status == "Running" {
		return nil
	}
	return core.CheckPortAvailable(port)
}

// Stop removes its containers; nothing to do while it isn't configured.
func (t *Tool) Stop() error {
	if !t.Configured() {
		return nil
	}
	return t.compose("stop", "down")
}

// Restart makes its containers again: `compose restart` would start the old
// ones, with the settings and the image they were made with.
func (t *Tool) Restart() error {
	if !t.Configured() {
		return t.notConfigured()
	}
	if err := t.portFree(); err != nil {
		return fmt.Errorf("failed to restart %s: %w", t.Title, err)
	}
	return t.up("restart", "up", "-d", "--force-recreate")
}

// Saved is what a tool's files were, to put back.
type Saved struct {
	files map[string][]byte
}

// paths are its compose file and its other configuration files.
func (t *Tool) paths() []string {
	paths := []string{t.Companion.ComposePath()}
	for _, pattern := range t.Companion.ExtraFiles {
		found, _ := filepath.Glob(filepath.Join(t.Companion.Dir(), filepath.FromSlash(pattern)))
		paths = append(paths, found...)
	}
	return paths
}

// Save keeps its files as they are now.
func (t *Tool) Save() *Saved {
	saved := &Saved{files: map[string][]byte{}}
	for _, path := range t.paths() {
		if data, err := os.ReadFile(path); err == nil {
			saved.files[path] = data
		}
	}
	return saved
}

// RestartKeeping makes its containers again for the settings written since
// saved was taken. When that fails, the old files are put back and the old
// one is started again; the error names the cause of the failure.
func (t *Tool) RestartKeeping(saved *Saved) error {
	err := t.Restart()
	if err == nil {
		return nil
	}
	core.LogWarn(err, "%s did not start with the new settings; putting the previous ones back", t.Title)
	for _, path := range t.paths() {
		if _, had := saved.files[path]; !had && path != t.Companion.ComposePath() {
			_ = os.Remove(path) // written by the failed configure
		}
	}
	for path, data := range saved.files {
		if errWrite := os.WriteFile(path, data, 0644); errWrite != nil {
			return fmt.Errorf("%w; the previous settings could not be put back: %w", err, errWrite)
		}
	}
	if errStart := t.up("restart", "up", "-d", "--force-recreate"); errStart != nil {
		return fmt.Errorf("%w; the previous settings are back, but %s did not start again: %w", err, t.Title, errStart)
	}
	return fmt.Errorf("%w; the previous settings are back and %s runs again", err, t.Title)
}

// up runs compose with args and checks that the tool runs afterwards; when it
// doesn't, the containers that were made are removed.
func (t *Tool) up(action string, args ...string) error {
	err := t.compose(action, args...)
	if err == nil && !core.DryRun() {
		Settle(core.ToolSettleTime)
		if status, errStatus := t.Status(); errStatus == nil && status != "Running" {
			err = fmt.Errorf("failed to %s %s: it does not keep running%s", action, t.Title, t.lastLog())
		}
	}
	if err != nil {
		if errDown := t.compose("clean up", "down"); errDown != nil {
			core.LogWarn(errDown, "Could not remove what was made of %s", t.Title)
		}
	}
	return err
}

// lastLog is the end of its log as a text for an error: ": <lines>", "" when
// there is none.
func (t *Tool) lastLog() string {
	out, err := core.ExecCommand(nil, core.Virtualizer, "compose", "-f", t.Companion.ComposePath(), "logs", "--no-color", "--tail", "5")
	text := strings.TrimSpace(string(out))
	if err != nil || text == "" {
		return ""
	}
	return ": " + text
}

// Pull pulls its pinned images.
func (t *Tool) Pull() error {
	if core.DryRun() {
		// a dry run configured nothing, so there is no compose file to pull by
		core.LogInfo("[DRY-RUN] Would pull the images of %s: %s.", t.Title, strings.Join(t.Companion.Images, ", "))
		return nil
	}
	if !t.Configured() {
		return t.notConfigured()
	}
	return t.compose("pull", "pull")
}

func (t *Tool) notConfigured() error {
	return fmt.Errorf("%s is not configured. Please run configure first", t.Title)
}

// compose runs docker compose in its folder, traced as "<name> <action>".
func (t *Tool) compose(action string, args ...string) (err error) {
	done := core.ActionStart(t.Companion.Name+" "+action, "")
	defer func() { done(err, recover()) }()
	if err = core.CallVirtualizerDir(t.Companion.Dir(), append([]string{"compose"}, args...)); err != nil {
		return fmt.Errorf("failed to %s %s: %w", action, t.Title, err)
	}
	return nil
}
