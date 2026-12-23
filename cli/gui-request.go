package cli

import (
	"net/http"
	neturl "net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
	"unicode"

	"github.com/Chemotion/chemOrc/api"
	"github.com/Chemotion/chemOrc/core"
	"github.com/spf13/cobra"
)

// guiBindHost is the address the dashboard listens on: this machine only,
// or with --insecure every address.
func guiBindHost(cmd *cobra.Command) string {
	if insecure, _ := cmd.Flags().GetBool("insecure"); insecure {
		return core.AllAddresses
	}
	return core.LoopbackAddress
}

// applyServerToken installs an explicitly provided token (--token, else
// ServerTokenEnv, which is not passed on to the commands chemOrc runs) before
// the server starts. Non-loopback binds require it (enforced again in api.Start).
func applyServerToken(cmd *cobra.Command) error {
	token, _ := cmd.Flags().GetString("token")
	source := "--token"
	if token == "" {
		token, source = os.Getenv(core.ServerTokenEnv), core.ServerTokenEnv
	}
	_ = os.Unsetenv(core.ServerTokenEnv)
	if token == "" {
		if insecure, _ := cmd.Flags().GetBool("insecure"); insecure {
			return toError("--insecure needs an explicit token of at least 16 characters (--token or %s)", core.ServerTokenEnv)
		}
		return nil
	}
	if len(token) < 16 {
		return toError("%s must be at least 16 characters", source)
	}
	if strings.ContainsFunc(token, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return toError("%s must not contain spaces or control characters", source)
	}
	api.SetToken(token)
	return nil
}

// authedRequest performs a bearer-authenticated request against the (local or
// tunnelled) GUI server. Callers own the response body.
func authedRequest(method, url, token string, timeout time.Duration) (*http.Response, error) {
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	client := &http.Client{Timeout: timeout}
	return client.Do(req)
}

// openBrowser is a variable so tests can capture the URL instead of launching
// a real browser.
var openBrowser = func(url string) {
	name, args, err := browserCommand(runtime.GOOS, url)
	if err != nil {
		core.ZBoth.Warn().Err(err).Msg("Not opening a browser; open the address yourself.")
		return
	}
	_ = exec.Command(name, args...).Start()
}

// browserCommand returns the command that opens rawURL in the default
// browser on goos. Only http(s) URLs with a host are opened. On Windows it is
// `rundll32 url.dll,FileProtocolHandler <url>` (the way ChemDesktop does it),
// not `cmd /c start <url>`: cmd parses the URL as a command line, so `&` in
// a query (or a user-chosen --token) split it or ran the rest as a
// command, and start took a quoted first argument as a window title.
func browserCommand(goos, rawURL string) (string, []string, error) {
	u, err := neturl.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "", nil, err
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", nil, toError("refusing to open %q: not an http(s) address", rawURL)
	}
	safeURL := u.String()
	switch goos {
	case "windows":
		return "rundll32", []string{"url.dll,FileProtocolHandler", safeURL}, nil
	case "darwin":
		return "open", []string{safeURL}, nil
	default:
		return "xdg-open", []string{safeURL}, nil
	}
}
