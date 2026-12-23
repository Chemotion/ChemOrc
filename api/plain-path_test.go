package api

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/gomarten/marten"
)

// No spelling of a path reaches an API route without the sign-in: for every
// route, with extra slashes or dot segments, the answer is a refusal.
func TestNoPathSpellingPassesTheSignIn(t *testing.T) {
	defer apiTestSetup(t)()
	orig := APIToken
	defer func() { APIToken = orig }()
	APIToken = "a-token-nobody-sent"

	param := regexp.MustCompile(`:[A-Za-z]+`)
	server := NewServer()
	for _, r := range server.Routes() {
		if !strings.HasPrefix(r.Path, "/api/") || r.Path == "/api/auth/exchange" {
			continue
		}
		path := param.ReplaceAllString(r.Path, "x")
		for _, spelling := range []string{path, "/" + path, "//" + path, "/%2F" + path[1:], path + "/", "/." + path, "/x/.." + path, strings.Replace(path, "/api/", "/api//", 1)} {
			req := httptest.NewRequest(r.Method, "http://localhost/", nil)
			u, err := req.URL.Parse("http://localhost")
			if err != nil {
				t.Fatal(err)
			}
			u.Path = strings.ReplaceAll(spelling, "%2F", "/")
			req.URL = u
			req.Header.Set("X-Requested-With", "chemOrc")
			resetAuthFailures(clientIP(req.RemoteAddr))
			rec := httptest.NewRecorder()
			server.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized && rec.Code != http.StatusBadRequest && rec.Code != http.StatusForbidden {
				t.Errorf("%s %s without a token: %d", r.Method, spelling, rec.Code)
			}
		}
	}
}

func TestPlainPath(t *testing.T) {
	for path, want := range map[string]bool{
		"/": true, "/index.html": true, "/assets/index-1.js": true, "/api/instances": true, "/api/instances/": true, "/a/..b/c.": true,
		"": false, "//": false, "//api": false, "/api//x": false, "/api/x//": false, "/./api": false, "/a/../api": false, "api": false,
	} {
		if got := plainPath(path); got != want {
			t.Errorf("plainPath(%q) = %v", path, got)
		}
	}
}

// A proxied tool's own paths are left alone, except for dot segments: they
// would climb out of the tool's prefix.
func TestPlainPathOnlyRefusesDotSegmentsInToolPaths(t *testing.T) {
	prefix := proxiedTools[0].prefix
	reached := 0
	handler := plainPathOnly(func(c *marten.Ctx) error { reached++; return nil })
	for path, want := range map[string]bool{
		prefix + "/": true, prefix + "//x": true,
		prefix + "/../api/instances": false, prefix + "/./x": false, prefix + "/..": false,
	} {
		before := reached
		req := httptest.NewRequest(http.MethodGet, "http://localhost/", nil)
		req.URL.Path = path
		rec := httptest.NewRecorder()
		_ = handler(&marten.Ctx{Request: req, Writer: rec})
		if got := reached > before; got != want {
			t.Errorf("%s: passed = %v, want %v (status %d)", path, got, want, rec.Code)
		}
	}
}
