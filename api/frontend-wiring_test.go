package api

import (
	"sort"
	"testing"
)

// feDynamicCalls are the calls the extractor cannot read from the source:
// a segment that names an action, a path made in one place and used in
// another, a helper that takes the path as a variable. The key is the file
// and the literal (or first argument) as written.
var feDynamicCalls = map[string]feDynamic{
	"App.svelte `${BACKEND_URL}${CLIENT_LOG_PATH}`": {why: "the path is the constant in lib/util/client-errors.js, listed there"},
	"App.svelte input": {why: "the page's own fetch wrapper passes on whatever the page requests; each request is read where it is made"},
	"lib/components/TerminalConsole.svelte wsUri": {why: "the socket address is built above; its literal is listed"},
	"lib/components/TerminalConsole.svelte /api/instances/${encodeURIComponent(selectedInstance)}/console/ws?type=${encodeURIComponent(activeConsoleType)}": {
		requests: []string{"GET /api/instances/:p/console/ws"}, why: "the WebSocket address"},
	"lib/components/WorkspaceExplorer.svelte url": {why: "the address is built above; its literal is listed"},
	"lib/components/WorkspaceExplorer.svelte /api/instances/${instanceName}/copy/out?srcPath=${encodeURIComponent(fileRelPath)}": {
		requests: []string{"GET /api/instances/:p/copy/out"}, why: "a download opened in a new window"},
	"lib/util/archive-location.js url(name)":         {why: "url() is the location path below; its literal is listed"},
	"lib/util/archive-location.js url(name, suffix)": {why: "url() is the location path below; its literal is listed"},
	"lib/util/archive-location.js /api/instances/${name}/backups/location${suffix}": {
		requests: []string{"GET /api/instances/:p/backups/location", "POST /api/instances/:p/backups/location", "POST /api/instances/:p/backups/location/test", "DELETE /api/instances/:p/backups/location"},
		why:      "url(name, suffix) is called with no suffix and with /test"},
	"lib/util/client-errors.js /api/system/client-log": {requests: []string{"POST /api/system/client-log"}, why: "the constant App.svelte posts to"},
	"lib/state/instance-actions.js url":                {why: "the helper posting a restore; its callers pass literals"},
	"lib/state/instance-actions.js /api/instances/${name}/${action}": {
		requests: []string{"POST /api/instances/:p/start", "POST /api/instances/:p/stop", "POST /api/instances/:p/restart"},
		why:      "performAction() is called with start, stop and restart"},
	"lib/state/instance-actions.js /api/instances/${name}/${action}?forceRetired=true": {
		requests: []string{"POST /api/instances/:p/start"}, why: "the retry of a start the user confirmed"},
	"lib/state/load-state.svelte.js url":                                         {why: "getJSON itself; its callers pass literals"},
	"lib/state/operation-progress.svelte.js `${backendUrl}${CANCEL_PULL_PATH}`":  {why: "the path is the constant above, listed"},
	"lib/state/operation-progress.svelte.js /api/operations/current/cancel-pull": {requests: []string{"POST /api/operations/current/cancel-pull"}, why: "a constant"},
	"lib/util/service-versions.js /api/instances/${encodeURIComponent(instanceName)}/parcel-request${query}": {
		requests: []string{"GET /api/instances/:p/parcel-request"}, why: "a download link"},
	"lib/state/shibboleth-guide.svelte.js /api/instances/${encodeURIComponent(name)}/sign-in/shibboleth/metadata": {
		requests: []string{"GET /api/instances/:p/sign-in/shibboleth/metadata"}, why: "a download link"},
	"lib/state/system-tools.svelte.js `${backendUrl}${path}`": {why: "runParcel; its callers pass literals"},
	"lib/state/system-tools.svelte.js /api/system/support-bundle${withPII ? \"?with-pii=true\" : \"\"}": {
		requests: []string{"GET /api/system/support-bundle"}, why: "a download link"},
	"lib/state/system-tools.svelte.js /api/system/history${path}": {
		requests: []string{"POST /api/system/history/enable", "POST /api/system/history/disable", "POST /api/system/history/prune", "POST /api/system/history/restore", "GET /api/system/history/show", "GET /api/system/history/diff"},
		why:      "path is /enable, /disable, /prune, /restore, /show or /diff"},
	"lib/components/modals/PatchModal.svelte /api/instances/${instanceName}/patches/${path}": {
		requests: []string{"POST /api/instances/:p/patches/add", "POST /api/instances/:p/patches/revert", "POST /api/instances/:p/patches/reset", "POST /api/instances/:p/patches/feed"},
		why:      "change() is called with add, revert, reset and feed"},
	"lib/components/ServicesPanel.svelte /api/instances/${instanceName}/services/${service}/${path}": {
		requests: []string{"POST /api/instances/:p/services/:p/toggle", "POST /api/instances/:p/services/:p/version", "POST /api/instances/:p/services/:p/rollback"},
		why:      "post() is called with toggle, version and rollback"},
	"lib/state/system-settings.svelte.js /api/system/telemetry/${action}": {
		requests: []string{"POST /api/system/telemetry/enable", "POST /api/system/telemetry/disable"}, why: "setTelemetry() is called with enable and disable"},
	"lib/state/web-tool.svelte.js /api/system/${name}/status": {
		requests: []string{"GET /api/system/dozzle/status", "GET /api/system/goaccess/status", "GET /api/system/glances/status"}, why: "one state per web tool"},
	"lib/state/web-tool.svelte.js /api/system/${name}/${action}": {
		requests: []string{
			"POST /api/system/dozzle/start", "POST /api/system/dozzle/stop", "POST /api/system/dozzle/configure",
			"POST /api/system/goaccess/start", "POST /api/system/goaccess/stop", "POST /api/system/goaccess/configure",
			"POST /api/system/glances/start", "POST /api/system/glances/stop", "POST /api/system/glances/configure"},
		why: "one state per web tool; the actions are start, stop and configure"},
}

// feAPIOnly are the routes the dashboard does not call, and why they exist.
var feAPIOnly = map[string]string{
	"GET /api/instances/:name/configs/file":  "reads a whole configuration file by name for scripts; the dashboard edits one setting at a time through config/:kind",
	"POST /api/instances/:name/configs/file": "saves a whole configuration file by name for scripts; the dashboard edits one setting at a time through config/:kind",
	"POST /api/auth/login-code":              "`gui connect` gets the one-time code it starts the browser with; the page itself is signed in by then",
}

func TestDashboardAndAPIAreWired(t *testing.T) {
	sources, err := feSources("../frontend/src")
	if err != nil || len(sources) == 0 {
		t.Fatalf("no dashboard sources: %v", err)
	}
	var routes []string
	for _, r := range NewServer().Routes() {
		routes = append(routes, r.Method+" "+r.Path)
	}
	// answered by a middleware before routing, so not in the router's list
	routes = append(routes, "POST /api/shutdown")

	used := map[string]int{}
	var calls []feCall
	names := make([]string, 0, len(sources))
	for n := range sources {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		c, problems := feExtract(n, sources[n], feDynamicCalls, used)
		calls = append(calls, c...)
		for _, p := range problems {
			t.Errorf("unresolved: %s", p)
		}
	}

	hit := map[string]bool{}
	for _, c := range calls {
		if r := feMatch(routes, c); r != "" {
			hit[r] = true
		} else {
			t.Errorf("no such route: %s", c)
		}
	}
	for key := range feDynamicCalls {
		if used[key] == 0 {
			t.Errorf("the table of dynamic calls has a stale entry: %s", key)
		}
	}
	for _, r := range routes {
		reason, listed := feAPIOnly[r]
		switch {
		case hit[r] && listed:
			t.Errorf("%s is used by the dashboard but listed as API-only (%s)", r, reason)
		case !hit[r] && !listed:
			t.Errorf("%s is not used by the dashboard; list it as API-only with a reason", r)
		}
	}
	for r := range feAPIOnly {
		if !contains(routes, r) {
			t.Errorf("the API-only list names a route that does not exist: %s", r)
		}
	}
	t.Logf("%d dashboard requests matched %d of %d routes; %d API-only", len(calls), len(hit), len(routes), len(feAPIOnly))
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
