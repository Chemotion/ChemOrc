package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/gomarten/marten"
)

func staticServer(site fstest.MapFS) *marten.App {
	app := marten.New()
	app.NotFound(staticOrIndex(site))
	return app
}

// Files are served, other addresses and folders get the start page, and no
// folder's listing is ever shown.
func TestStaticOrIndex(t *testing.T) {
	site := fstest.MapFS{
		"index.html":       {Data: []byte("<html>start</html>")},
		"assets/app.js":    {Data: []byte("console.log(1)")},
		"assets/more/x.js": {Data: []byte("x")},
	}
	for path, want := range map[string]string{
		"/":              "start",
		"/assets/app.js": "console.log(1)",
		"/some/route":    "start",
		"/assets/":       "start",
		"/assets":        "start",
	} {
		rec := httptest.NewRecorder()
		staticServer(site).ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), want) || strings.Contains(rec.Body.String(), "app.js</a>") {
			t.Errorf("GET %s: %d %q, want %q", path, rec.Code, rec.Body, want)
		}
	}
	rec := httptest.NewRecorder()
	staticServer(site).ServeHTTP(rec, httptest.NewRequest("GET", "/api/nothing", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("an unknown API address: %d", rec.Code)
	}
}

// A handler that panics gets a 500 JSON answer in which a secret is gone.
func TestRecoverRequestRedactsTheAnswer(t *testing.T) {
	app := marten.New()
	app.Use(recoverRequest)
	app.GET("/boom", func(c *marten.Ctx) error { panic("connect failed: password=hunter2 refused") })
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest("GET", "/boom", nil))
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "hunter2") || !strings.Contains(rec.Body.String(), "internal server error") {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type %q", ct)
	}
}
