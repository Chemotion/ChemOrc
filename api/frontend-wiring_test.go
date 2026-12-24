package api

import (
	"slices"
	"testing"
)

// feDynamicCalls are the calls the extractor cannot read from the source:
// a segment that names an action, a path made in one place and used in
// another, a helper that takes the path as a variable. The key is the file
// and the literal (or first argument) as written.
var feDynamicCalls = map[string]feDynamic{
	"lib/components/TerminalConsole.svelte wsUri": {why: "the socket address is built above; its literal is listed"},
	"lib/components/TerminalConsole.svelte /api/instances/${encodeURIComponent(selectedInstance)}/console/ws?type=${encodeURIComponent(activeConsoleType)}": {
		requests: []string{"GET /api/instances/:p/console/ws"}, why: "the WebSocket address"},
	"lib/components/WorkspaceExplorer.svelte url": {why: "the address is built above; its literal is listed"},
	"lib/components/WorkspaceExplorer.svelte /api/instances/${instanceName}/copy/out?srcPath=${encodeURIComponent(fileRelPath)}": {
		requests: []string{"GET /api/instances/:p/copy/out"}, why: "a download opened in a new window"},
	"lib/util/backup-place.js url(name, query)":  {why: "url() is the location path below; its literal is listed"},
	"lib/util/backup-place.js url(name, suffix)": {why: "url() is the location path below; its literal is listed"},
	"lib/util/backup-place.js /api/instances/${name}/backups/location${suffix}": {
		requests: []string{"GET /api/instances/:p/backups/location", "POST /api/instances/:p/backups/location", "POST /api/instances/:p/backups/location/test", "POST /api/instances/:p/backups/location/local", "DELETE /api/instances/:p/backups/location"},
		why:      "url(name, suffix) is called with no suffix, with ?kind=, /test and /local"},
	"lib/util/backup-folder.js url": {why: "post() of the folder form; its callers pass the paths below, listed"},
	"lib/util/backup-folder.js /api/instances/${name}/backups/folder?kind=${kind}": {
		requests: []string{"GET /api/instances/:p/backups/folder"}, why: "fetchChosenFolders() reads both kinds"},
	"lib/util/backup-folder.js /api/instances/${name}/backups/folder/check": {
		requests: []string{"POST /api/instances/:p/backups/folder/check"}, why: "check() posts the folder of the form"},
	"lib/util/backup-folder.js /api/instances/${name}/backups/folder": {
		requests: []string{"POST /api/instances/:p/backups/folder"}, why: "save() posts the folder, and again with move once the move is confirmed"},
	"lib/util/client-errors.js /api/system/client-log": {requests: []string{"POST /api/system/client-log"}, why: "the constant the API client posts to"},
	"lib/state/instance-actions.js url":                {why: "the helper posting a restore; its callers pass literals"},
	"lib/state/instance-actions.js /api/instances/${name}/${action}": {
		requests: []string{"POST /api/instances/:p/start", "POST /api/instances/:p/stop", "POST /api/instances/:p/restart"},
		why:      "performAction() is called with start, stop and restart"},
	"lib/state/instance-actions.js /api/instances/${name}/${action}?forceRetired=true": {
		requests: []string{"POST /api/instances/:p/start"}, why: "the retry of a start the user confirmed"},
	"lib/state/api.js path":                                                      {why: "the client passes on the path it is given; each request is read where it is made"},
	"lib/state/api.js url":                                                       {why: "the client passes on the path it is given; each request is read where it is made"},
	"lib/state/api.js serverUrl(CLIENT_LOG_PATH)":                                {why: "the path is the constant in lib/util/client-errors.js, listed there"},
	"lib/state/api.js /api/instances/":                                           {why: "instancePath itself; its uses are written out"},
	"lib/state/operation-progress.svelte.js CANCEL_PULL_PATH":                    {why: "the path is the constant above, listed"},
	"lib/state/operation-progress.svelte.js /api/operations/current/cancel-pull": {requests: []string{"POST /api/operations/current/cancel-pull"}, why: "a constant"},
	"lib/util/service-versions.js /api/instances/${instanceName}/parcel-request${query}": {
		requests: []string{"GET /api/instances/:p/parcel-request"}, why: "a download link"},
	"lib/state/shibboleth-guide.svelte.js /api/instances/${name}/sign-in/shibboleth/metadata": {
		requests: []string{"GET /api/instances/:p/sign-in/shibboleth/metadata"}, why: "a download link"},
	"lib/state/chemorc-update.svelte.js PATH": {why: "the path is the constant below, listed"},
	"lib/state/chemorc-update.svelte.js /api/system/chemorc-update": {
		requests: []string{"GET /api/system/chemorc-update", "POST /api/system/chemorc-update"}, why: "a constant: read to show the button and to find the new program, posted to update"},
	"lib/state/system-tools.svelte.js path": {why: "runParcel; its callers pass literals"},
	"lib/state/system-tools.svelte.js /api/system/parcel/download?id=${encodeURIComponent(id)}": {
		requests: []string{"GET /api/system/parcel/download"}, why: "a download link"},
	"lib/state/system-tools.svelte.js /api/system/support-bundle${withPII ? \"?with-pii=true\" : \"\"}": {
		requests: []string{"GET /api/system/support-bundle"}, why: "a download link"},
	"lib/state/credentials-notice.svelte.js /api/system/credentials/download": {
		requests: []string{"POST /api/system/credentials/download"}, why: "the page saves the answer as a file"},
	"lib/state/system-tools.svelte.js /api/system/history${path}": {
		requests: []string{"POST /api/system/history/enable", "POST /api/system/history/disable", "POST /api/system/history/prune", "POST /api/system/history/restore", "GET /api/system/history/show", "GET /api/system/history/diff"},
		why:      "path is /enable, /disable, /prune, /restore, /show or /diff"},
	"lib/components/modals/PatchModal.svelte /api/instances/${instanceName}/patches/${path}": {
		requests: []string{"POST /api/instances/:p/patches/add", "POST /api/instances/:p/patches/revert", "POST /api/instances/:p/patches/reset", "POST /api/instances/:p/patches/feed"},
		why:      "change() is called with add, revert, reset and feed"},
	"lib/components/ServicesPanel.svelte /api/instances/${instanceName}/services/${service}/${path}": {
		requests: []string{"POST /api/instances/:p/services/:p/source", "POST /api/instances/:p/services/:p/version", "POST /api/instances/:p/services/:p/rollback"},
		why:      "post() is called with source, version and rollback"},
	"lib/state/alerts.svelte.js /api/system/alerts/${path}": {
		requests: []string{"POST /api/system/alerts/mail", "POST /api/system/alerts/webhook", "POST /api/system/alerts/remove", "POST /api/system/alerts/test"},
		why:      "post() is called with mail, webhook, remove and test"},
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
	"GET /api/instances/:name/configs/file":              "reads a whole configuration file by name for scripts; the dashboard edits one setting at a time through config/:kind",
	"POST /api/instances/:name/configs/file":             "saves a whole configuration file by name for scripts; the dashboard edits one setting at a time through config/:kind",
	"POST /api/auth/login-code":                          "`gui connect` gets the one-time code it starts the browser with; the page itself is signed in by then",
	"GET /api/system/credentials":                        "the dashboard reads the same in GET /api/system/info, which it polls",
	"POST /api/instances/:name/services/:service/toggle": "turns a service over without a word on where it comes from, for scripts; the dashboard says it with .../source",
	"POST /api/system/backups/schedule":                  "turns off a schedule of all instances that is still there; the dashboard sets the schedule of each instance",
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
	slices.Sort(names)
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
	return slices.Contains(list, s)
}
