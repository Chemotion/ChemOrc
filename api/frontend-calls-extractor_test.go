package api

import (
	"strings"
	"testing"
)

func feRun(t *testing.T, src string, dyn map[string]feDynamic) ([]feCall, []feProblem) {
	t.Helper()
	return feExtract("x.js", src, dyn, map[string]int{})
}

func TestExtractorReadsTheCallForms(t *testing.T) {
	src := "const a = await fetch(`${backendUrl}/api/instances/${name}/start`, { method: \"POST\" });\n" +
		"const b = await getJSON(`${backendUrl}/api/instances/${name}/users/${encodeURIComponent(email)}?x=${y}`);\n" +
		"const c = await fetch(\n  `/api/instances/${n}/reset${dry ? \"?dry-run=true\" : \"\"}`,\n  { method: \"DELETE\", headers: {} }\n);\n" +
		"window.open(`/api/instances/${n}/logs/dump`, \"_blank\");\n" +
		"if (url.includes(\"/api/auth/exchange\")) {}\n" +
		"// fetch(\"/api/commented\")\n"
	calls, problems := feRun(t, src, nil)
	if len(problems) != 0 {
		t.Fatalf("problems: %v", problems)
	}
	var got []string
	for _, c := range calls {
		got = append(got, c.method+" "+c.path)
	}
	want := "POST /api/instances/:p/start|GET /api/instances/:p/users/:p|DELETE /api/instances/:p/reset|GET /api/instances/:p/logs/dump"
	if strings.Join(got, "|") != want {
		t.Fatalf("got %v, want %s", got, want)
	}
	if calls[2].line != 4 {
		t.Errorf("the line of the path of a call over several lines is %d, want 4", calls[2].line)
	}
}

func TestExtractorNeverSkipsWhatItCannotResolve(t *testing.T) {
	for name, src := range map[string]string{
		"a path from a variable":       "fetch(url, { method: \"GET\" });",
		"a half-built segment":         "fetch(`/api/system/history${path}`);",
		"a method from a variable":     "fetch(`/api/x`, { method: verb });",
		"a literal outside any call":   "const u = `/api/x/${n}`;",
		"a literal in an unknown call": "other(`/api/x`);",
	} {
		if _, problems := feRun(t, src, nil); len(problems) == 0 {
			t.Errorf("%s: no problem reported", name)
		}
	}
}

func TestExtractorUsesTheTableOfDynamicCalls(t *testing.T) {
	dyn := map[string]feDynamic{"x.js /api/system/history${path}": {requests: []string{"GET /api/system/history/show"}}}
	used := map[string]int{}
	calls, problems := feExtract("x.js", "fetch(`${backendUrl}/api/system/history${path}`);", dyn, used)
	if len(problems) != 0 || len(calls) != 1 || calls[0].path != "/api/system/history/show" || used["x.js /api/system/history${path}"] != 1 {
		t.Fatalf("calls %v problems %v used %v", calls, problems, used)
	}
}

func TestMatchingFindsMissingRoutesAndWrongMethods(t *testing.T) {
	routes := []string{"POST /api/instances/:name/start", "GET /api/instances/selected/name", "GET /api/instances/:name"}
	for _, c := range []struct {
		call feCall
		want string
	}{
		{feCall{method: "POST", path: "/api/instances/:p/start"}, "POST /api/instances/:name/start"},
		{feCall{method: "GET", path: "/api/instances/selected/name"}, "GET /api/instances/selected/name"},
		{feCall{method: "GET", path: "/api/instances/:p/start"}, ""},  // wrong method
		{feCall{method: "POST", path: "/api/instances/:p/strat"}, ""}, // a typo: no such route
		{feCall{method: "GET", path: "/api/:p/name"}, ""},             // a variable never stands for a fixed segment
	} {
		if got := feMatch(routes, c.call); got != c.want {
			t.Errorf("%s %s: got %q, want %q", c.call.method, c.call.path, got, c.want)
		}
	}
}

func TestExtractorReadsTheClientsPathHelpers(t *testing.T) {
	src := "apiFetch(instancePath(name, \"sign-in\", \"oidc\"), { method: \"POST\" });\n" +
		"sendJSON(instancePath(name, \"users\", email), \"PUT\", body);\n" +
		"getJSON(`${instancePath(name, \"backups\")}?type=${kind}`);\n" +
		"window.open(serverUrl(instancePath(name, \"logs\", \"dump\")), \"_blank\");\n" +
		"apiFetch(\"/api/instances\");\n"
	calls, problems := feRun(t, src, nil)
	if len(problems) != 0 {
		t.Fatalf("problems: %v", problems)
	}
	var got []string
	for _, c := range calls {
		got = append(got, c.method+" "+c.path)
	}
	want := "POST /api/instances/:p/sign-in/oidc|PUT /api/instances/:p/users/:p|GET /api/instances/:p/backups|GET /api/instances/:p/logs/dump|GET /api/instances"
	if strings.Join(got, "|") != want {
		t.Fatalf("got %v, want %s", got, want)
	}
	if _, problems := feRun(t, "sendJSON(\"/api/x\", verb, body);", nil); len(problems) == 0 {
		t.Error("a method from a variable: no problem reported")
	}
}
