package proxy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// What the proxy answers while it can't reach an ELN: a page that says why,
// and the same as JSON for programs. No chemOrc process runs all the time,
// so chemOrc writes the state into a file per address when it changes, and
// the proxy serves the file. Only what chemOrc does itself is stated as a
// fact; an ELN that is gone for another reason is "not reachable".

// statePagesMount is where the web servers have the proxy folder's
// core.ProxyPagesFolder; statePagesPath is its address, which only the
// web server itself uses.
const (
	statePagesMount = "/usr/share/chemorc-pages"
	statePagesPath  = "/.chemorc/"
)

// pageState is what one address says.
type pageState struct {
	State string `json:"state"`
	Title string `json:"title"`
	Text  string `json:"text"`
	// Step is what is done at the moment, "" when it isn't known.
	Step string `json:"step,omitempty"`
	// Until is when the state no longer holds unless chemOrc renews it: an
	// interrupted chemOrc leaves the file as it was. Zero: no end.
	Until *time.Time `json:"until,omitempty"`
}

func unreachableState() pageState {
	return pageState{State: "unreachable", Title: "The ELN is not reachable",
		Text: "If the server was just restarted, the ELN needs a few minutes. If this page stays, please tell the administrator of your ELN."}
}

func offState() pageState {
	return pageState{State: "off", Title: "The ELN is switched off",
		Text: "Its administrator switched it off. Please try again later, or ask the administrator when it will be back."}
}

func startingState() pageState {
	return pageState{State: "starting", Title: "The ELN is starting",
		Text: "This takes a few minutes, and longer after an update."}
}

func maintenanceState(what string) pageState {
	return pageState{State: "maintenance", Title: "The ELN is under maintenance",
		Text: what + " Please try again later."}
}

// actionStates are the actions during which an ELN can be gone, and what its
// address says meanwhile. Of nested actions the outermost counts: an upgrade
// that turns the instance off and on is maintenance from start to end.
var actionStates = map[string]func() pageState{
	"off":              offState,
	"on":               startingState,
	"restart":          startingState,
	"patch restart":    startingState,
	"upgrade":          func() pageState { return maintenanceState("A new version is being installed.") },
	"parcel upgrade":   func() pageState { return maintenanceState("A new version is being installed.") },
	"instance restore": func() pageState { return maintenanceState("A backup is being restored.") },
	"reset":            func() pageState { return maintenanceState("Its code is being set up anew.") },
	"service version":  func() pageState { return maintenanceState("One of its services is being changed.") },
	"service rollback": func() pageState { return maintenanceState("One of its services is being changed.") },
}

var statePageTemplate = template.Must(template.New("state").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta http-equiv="refresh" content="{{.Reload}}">
<meta name="robots" content="noindex">
<title>{{.Now.Title}}</title>
<style>
:root{color-scheme:light dark}
body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;font:16px/1.6 system-ui,sans-serif;background:#f4f6f7;color:#1d2a2c}
main{max-width:34rem;margin:1.5rem;padding:2rem 2.25rem;background:#fff;border:1px solid #d7dfe0;border-radius:12px}
h1{margin:0 0 .75rem;font-size:1.5rem;line-height:1.3}
p{margin:.5rem 0}
.note{color:#5a6a6d;font-size:.9rem}
@media (prefers-color-scheme:dark){body{background:#0e1718;color:#e4eced}main{background:#152224;border-color:#2b3b3e}.note{color:#9db0b3}}
</style>
</head>
<body>
<main id="now"{{if .Until}} data-until="{{.Until}}"{{end}}>
<h1>{{.Now.Title}}</h1>
<p>{{.Now.Text}}</p>
{{- if .Now.Step}}
<p>{{.Now.Step}}</p>
{{- end}}
<p class="note">This page reloads by itself.</p>
</main>
{{- if .Until}}
<main id="later" hidden>
<h1>{{.Later.Title}}</h1>
<p>{{.Later.Text}}</p>
<p class="note">This page reloads by itself.</p>
</main>
<script>
var now=document.getElementById("now");
if(Date.now()>Date.parse(now.dataset.until)){now.hidden=true;var l=document.getElementById("later");l.hidden=false;document.title=l.querySelector("h1").textContent}
</script>
{{- end}}
</body>
</html>
`))

// render gives the page and its JSON.
func (p pageState) render() (page, data []byte, err error) {
	until := ""
	if p.Until != nil {
		until = p.Until.UTC().Format(time.RFC3339)
	}
	var sb bytes.Buffer
	if err = statePageTemplate.Execute(&sb, struct {
		Now, Later pageState
		Until      string
		Reload     int
	}{p, unreachableState(), until, int(core.StatePageReload.Seconds())}); err != nil {
		return nil, nil, err
	}
	data, err = json.Marshal(struct {
		Error string `json:"error"`
		pageState
	}{p.Title + ". " + p.Text, p})
	return sb.Bytes(), append(data, '\n'), err
}

var defaultPageTemplate = template.Must(template.New("default").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<title>{{.Title}}</title>
<style>
:root{color-scheme:light dark}
body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;font:16px/1.6 system-ui,sans-serif;background:#f4f6f7;color:#1d2a2c}
main{max-width:34rem;margin:1.5rem;padding:2rem 2.25rem;background:#fff;border:1px solid #d7dfe0;border-radius:12px}
h1{margin:0 0 .75rem;font-size:1.5rem;line-height:1.3}
p{margin:.5rem 0}
a{color:inherit}
@media (prefers-color-scheme:dark){body{background:#0e1718;color:#e4eced}main{background:#152224;border-color:#2b3b3e}}
</style>
</head>
<body>
<main>
<h1>{{.Text}}</h1>
<p>{{.Hint}}</p>
<p><a href="{{.FirstInstance}}">Creating your first instance</a><br><a href="{{.ReverseProxy}}">The reverse proxy</a></p>
</main>
</body>
</html>
`))

// defaultPage is what the proxy shows while no instance is routed, and for
// an address no instance has.
func defaultPage() ([]byte, error) {
	var sb bytes.Buffer
	err := defaultPageTemplate.Execute(&sb, map[string]string{
		"Title": core.ProxyDefaultPageTitle, "Text": core.ProxyDefaultPageText, "Hint": core.ProxyDefaultPageHint,
		"FirstInstance": core.ProxyDocsFirstInstanceURL, "ReverseProxy": core.ProxyDocsReverseProxyURL,
	})
	return sb.Bytes(), err
}

// makePageFolder creates a folder of pages, and the one it is in, so that the
// web servers can read it: they run as another user, whatever the umask here.
// A folder that an earlier run left closed is opened as well.
func makePageFolder(dir string) error {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	folders := []string{dir}
	if parent := filepath.Dir(dir); filepath.Base(parent) == core.ProxyPagesFolder {
		folders = append(folders, parent)
	}
	for _, folder := range folders {
		if err := os.Chmod(folder, 0755); err != nil { // #nosec G302 -- pages anyone may see
			return err
		}
	}
	return nil
}

// writeDefaultPage puts the default page where the web servers have it.
func writeDefaultPage(root string) {
	page, err := defaultPage()
	if err == nil {
		dir := filepath.Join(root, core.ProxyDefaultPageFolder)
		if err = makePageFolder(dir); err == nil {
			tmp := filepath.Join(dir, ".state.html.new")
			if err = os.WriteFile(tmp, page, 0644); err == nil {
				_ = os.Chmod(tmp, 0644) // the web server is another user, whatever the umask here
				err = os.Rename(tmp, filepath.Join(dir, "state.html"))
			}
		}
	}
	if err != nil {
		core.LogWarn(err, "Could not write the page the proxy shows for unknown addresses")
	}
}

// statePageDir is the folder of the files of the instances at host.
func statePageDir(host string) string {
	return filepath.Join(core.ProxyCompanion.Dir(), core.ProxyPagesFolder, pageFolder(host))
}

// pageFolder is the name of the folder for host, also in the web servers'
// configuration.
func pageFolder(host string) string { return strings.ToLower(sanitizeDomain(host)) }

// writeStatePage puts the state of host into its files. Each file is
// replaced whole: the web server may read it at any moment.
func writeStatePage(host string, p pageState) error {
	page, data, err := p.render()
	if err != nil {
		return err
	}
	dir := statePageDir(host)
	if err := makePageFolder(dir); err != nil {
		return err
	}
	for name, content := range map[string][]byte{"state.html": page, "state.json": data} {
		tmp := filepath.Join(dir, "."+name+".new")
		if err := os.WriteFile(tmp, content, 0644); err != nil {
			return err
		}
		// the web server is another user, whatever the umask here
		_ = os.Chmod(tmp, 0644)
		if err := os.Rename(tmp, filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return nil
}

// syncStatePages gives every routed address its files and removes those of
// addresses no longer routed. Files that are there stay as they are.
func syncStatePages() {
	instances, err := core.GetInstances()
	if err != nil {
		instances = nil
	}
	keep := map[string]bool{}
	for _, inst := range proxiedInstances(instances) {
		host := core.GetHost(inst.AccessAddress)
		keep[pageFolder(host)] = true
		if core.ExistingFile(filepath.Join(statePageDir(host), "state.html")) {
			if err := makePageFolder(statePageDir(host)); err != nil {
				core.LogWarn(err, "Could not open the folder of the pages of %s to the proxy", inst.Name)
			}
			continue
		}
		if err := writeStatePage(host, restingState(inst.Name, nil)); err != nil {
			core.LogWarn(err, "Could not write the page the proxy shows while %s is off", inst.Name)
		}
	}
	root := filepath.Join(core.ProxyCompanion.Dir(), core.ProxyPagesFolder)
	if err := makePageFolder(root); err != nil { // the mount needs it
		core.LogWarn(err, "Could not create %s", root)
	}
	writeDefaultPage(root)
	keep[core.ProxyDefaultPageFolder] = true
	entries, _ := os.ReadDir(root)
	for _, entry := range entries {
		if entry.IsDir() && !keep[entry.Name()] {
			_ = os.RemoveAll(filepath.Join(root, entry.Name()))
		}
	}
}

// restingState is the state when chemOrc does nothing with the instance:
// off when it is shut down and nothing failed, else "not reachable".
func restingState(givenName string, failed error) pageState {
	if failed == nil && core.IsShutDown(core.InstanceStatus(givenName)) {
		return offState()
	}
	return unreachableState()
}

// stateLease keeps the state of one address true while an action runs.
type stateLease struct {
	host  string
	state pageState
	depth int
	quit  chan struct{}
}

var (
	stateLeases     = map[string]*stateLease{}
	stateLeasesLock sync.Mutex
)

// renew writes the state with a new end; the caller holds stateLeasesLock.
func (l *stateLease) renew() {
	until := time.Now().Add(core.StatePageLease)
	l.state.Until = &until
	if err := writeStatePage(l.host, l.state); err != nil {
		core.LogDebugErr(err, "Could not write the state page of %s", l.host)
	}
}

// proxiedHost is the address the proxy routes to givenName, "" without one.
func proxiedHost(givenName string) string {
	if givenName == "" || core.DryRun() || !ProxyConfigured() || !proxyRoutes(givenName) {
		return ""
	}
	inst, err := core.GetInstance(givenName)
	if err != nil {
		return ""
	}
	return core.GetHost(inst.AccessAddress)
}

// watchAction is core.OnAction: it states what happens to the instance
// while the action runs, and what is so afterwards.
func watchAction(action, givenName string) (ended func(err error)) {
	state, ok := actionStates[action]
	if !ok {
		return nil
	}
	host := proxiedHost(givenName)
	if host == "" {
		return nil
	}
	stateLeasesLock.Lock()
	defer stateLeasesLock.Unlock()
	lease := stateLeases[host]
	if lease == nil {
		lease = &stateLease{host: host, state: state(), quit: make(chan struct{})}
		stateLeases[host] = lease
		lease.renew()
		core.LogDecision(givenName, "state page").Str("choice", lease.state.State).Str("reason", "action "+action).Str("host", host).
			Msgf("While the proxy can't reach %s, it says: %s", givenName, lease.state.Title)
		core.Go(func() { lease.keep() })
	}
	lease.depth++
	return func(err error) { lease.release(err) }
}

// keep renews the state until the action ends.
func (l *stateLease) keep() {
	ticker := time.NewTicker(core.StatePageLease / 3)
	defer ticker.Stop()
	for {
		select {
		case <-l.quit:
			return
		case <-ticker.C:
			stateLeasesLock.Lock()
			if stateLeases[l.host] == l {
				l.renew()
			}
			stateLeasesLock.Unlock()
		}
	}
}

// release ends one action; with the outermost one the state becomes what is
// so now. The address may belong to another instance by then (a restore
// gives it to the new one).
func (l *stateLease) release(failed error) {
	stateLeasesLock.Lock()
	l.depth--
	last := l.depth == 0
	if last {
		close(l.quit)
		delete(stateLeases, l.host)
	}
	stateLeasesLock.Unlock()
	if !last {
		return
	}
	state := unreachableState()
	if instances, err := core.GetInstances(); err == nil {
		for _, inst := range proxiedInstances(instances) {
			if strings.EqualFold(core.GetHost(inst.AccessAddress), l.host) {
				state = restingState(inst.Name, failed)
			}
		}
	}
	if err := writeStatePage(l.host, state); err != nil {
		core.LogWarn(err, "Could not write the state page of %s", l.host)
	}
}

// watchStep is core.OnStartStep: the step the ELN is at, shown while an
// action runs.
func watchStep(givenName, step string) {
	host := proxiedHost(givenName)
	if host == "" {
		return
	}
	stateLeasesLock.Lock()
	defer stateLeasesLock.Unlock()
	if lease := stateLeases[host]; lease != nil && lease.state.Step != step {
		lease.state.Step = step
		lease.renew()
	}
}

func init() {
	core.OnAction, core.OnStartStep = watchAction, watchStep
}

// nginxStateMap chooses the file by what the client takes: a browser gets
// the page, a program the JSON.
func nginxStateMap() string {
	return "map $http_accept $eln_state {\n    default state.json;\n    \"~text/html\" state.html;\n}\n\n"
}

// nginxStateLocation serves the files of host with the headers they need.
func nginxStateLocation(host string) string {
	return fmt.Sprintf("    location %s {\n        internal;\n        alias %s/%s/;\n", statePagesPath, statePagesMount, pageFolder(host)) +
		fmt.Sprintf("        add_header Retry-After %d always;\n        add_header Cache-Control no-store always;\n    }\n", int(core.StatePageReload.Seconds()))
}

// nginxDefaultPage makes a server answer 404 with the default page (the
// status stays: error_page without "=" keeps it). It goes in a server whose
// `location /` returns 404.
func nginxDefaultPage() string {
	return "    error_page 404 " + statePagesPath + "state.html;\n" +
		fmt.Sprintf("    location %s {\n        internal;\n        alias %s/%s/;\n        add_header Cache-Control no-store always;\n    }\n",
			statePagesPath, statePagesMount, core.ProxyDefaultPageFolder)
}

// generateStatePagesConf is the configuration of the small nginx that
// answers for an ELN Traefik has no container for.
func generateStatePagesConf() string {
	var sb strings.Builder
	sb.WriteString("# Managed by chemOrc - what Traefik shows while an ELN is not there\n")
	sb.WriteString(nginxStateMap())
	sb.WriteString("server {\n    listen 80 default_server;\n    server_name _;\n    location / {\n        return 404;\n    }\n" + nginxDefaultPage() + "}\n\n")
	instances, err := core.GetInstances()
	if err != nil {
		instances = nil
	}
	for _, inst := range proxiedInstances(instances) {
		host := core.GetHost(inst.AccessAddress)
		sb.WriteString(fmt.Sprintf("server {\n    listen 80;\n    server_name %s;\n    error_page 503 %s$eln_state;\n    location / {\n        return 503;\n    }\n%s}\n\n",
			host, statePagesPath, nginxStateLocation(host)))
	}
	return sb.String()
}

// statePagesService is the service of Traefik's compose file that serves the
// state pages. Its routers have the lowest priority: they get a request only
// while the instance's own router is gone, which Traefik drops with a
// container that is stopped or not healthy yet. Below them, a catch-all
// router answers for every address no instance has (and for all of them
// while none is routed) with the default page, which Traefik can't serve
// itself.
func statePagesService(sslType string) string {
	instances, err := core.GetInstances()
	if err != nil {
		return ""
	}
	routed := proxiedInstances(instances)
	labels := []string{"traefik.enable=true",
		traefikProxyLabel + "=" + ProxyProjectName(), "traefik.docker.network=" + ProxyProjectName() + "_default",
		"traefik.http.services.chemorc-pages.loadbalancer.server.port=80"}
	for _, inst := range routed {
		router := inst.Name + "-state"
		host := core.GetHost(inst.AccessAddress)
		labels = append(labels, fmt.Sprintf("traefik.http.routers.%s.rule=Host(`%s`)", router, host),
			fmt.Sprintf("traefik.http.routers.%s.priority=2", router),
			fmt.Sprintf("traefik.http.routers.%s.service=chemorc-pages", router))
		labels = append(labels, traefikRouterEntry(router, host, sslType)...)
	}
	// no certresolver: an address that is no instance's gets no certificate
	// of its own, only the one Traefik serves by default
	const catchAll = "chemorc-default"
	labels = append(labels, "traefik.http.routers."+catchAll+".rule=PathPrefix(`/`)",
		"traefik.http.routers."+catchAll+".priority=1",
		"traefik.http.routers."+catchAll+".service=chemorc-pages")
	labels = append(labels, traefikRouterEntry(catchAll, "", sslType)...)
	var sb strings.Builder
	sb.WriteString("  " + core.ProxyPagesComponent + ":\n    image: " + core.ImageNginx + "\n")
	sb.WriteString("    container_name: " + proxyContainerName("pages") + "\n    restart: always\n    labels:\n")
	sb.WriteString("      - " + core.ComponentLabel + "=" + core.ProxyPagesComponent + "\n" + managedLabelLines())
	for _, label := range labels {
		sb.WriteString(fmt.Sprintf("      - %q\n", label))
	}
	sb.WriteString("    volumes:\n      - ./pages.conf:/etc/nginx/conf.d/default.conf:ro\n" + statePagesVolume())
	return sb.String()
}

// statePagesVolume is the line that gives a web server the files.
func statePagesVolume() string {
	return "      - ./" + core.ProxyPagesFolder + ":" + statePagesMount + ":ro\n"
}
