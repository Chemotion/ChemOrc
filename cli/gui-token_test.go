package cli

import (
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/api"
	"github.com/Chemotion/chemOrc/core"
	"github.com/spf13/cobra"
)

// The session token may come from the environment, where other users can't
// read it; it is not passed on to the commands chemOrc runs, and the flag wins.
func TestServerTokenFromTheEnvironment(t *testing.T) {
	orig := api.APIToken
	t.Cleanup(func() { api.APIToken = orig })
	for _, tc := range []struct{ flag, env, want, err string }{
		{"", "from-the-environment", "from-the-environment", ""},
		{"from-the-command-line", "from-the-environment", "from-the-command-line", ""},
		{"", "short", "", core.ServerTokenEnv + " must be at least 16"},
		{"", "", "", ""},
	} {
		api.APIToken = ""
		t.Setenv(core.ServerTokenEnv, tc.env)
		cmd := &cobra.Command{}
		cmd.Flags().String("server-token", tc.flag, "")
		err := applyServerToken(cmd)
		if (err != nil) != (tc.err != "") || (err != nil && !strings.Contains(err.Error(), tc.err)) {
			t.Errorf("%+v: err %v", tc, err)
		}
		if api.APIToken != tc.want {
			t.Errorf("%+v: token %q", tc, api.APIToken)
		}
		if left, there := os.LookupEnv(core.ServerTokenEnv); there {
			t.Errorf("%+v: the variable stays set (%q)", tc, left)
		}
	}
}

// The browser's command line never holds the session token: it gets a code,
// and without one the plain address.
func TestConnectedBrowserGetsNoToken(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   string
	}{
		{http.StatusOK, `{"code":"0123abcd"}`, "/?token=0123abcd"},
		{http.StatusNotFound, "", "/"},
		{http.StatusOK, "<html>", "/"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.URL.Path != api.LoginCodePath || r.Header.Get("Authorization") != "Bearer faketoken" {
				t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			}
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(tc.body))
		}))
		var opened string
		orig := openBrowser
		openBrowser = func(url string) { opened = url }
		openConnectedBrowser(make(chan struct{}), srv.Listener.Addr().(*net.TCPAddr).Port, "faketoken")
		openBrowser = orig
		srv.Close()
		if !strings.HasSuffix(opened, tc.want) || strings.Contains(opened, "faketoken") {
			t.Errorf("status %d: opened %q, want …%s", tc.status, opened, tc.want)
		}
	}
}
