package core

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	neturl "net/url"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/http/httpproxy"
)

// Every outbound request chemOrc makes goes through this file, so that each
// has a time limit and a way to carry on when it fails:
//
//   - NetClient: a client whose connection, TLS handshake and first byte are
//     each limited by NetTimeouts.Connect. It starts from http.DefaultTransport,
//     so HTTPS_PROXY, HTTP_PROXY and NO_PROXY are honoured.
//   - NetGetBytes: a small API or JSON request, limited in total by
//     NetTimeouts.Request.
//   - DownloadFile (below): a file, limited by a stall timeout
//     (NetTimeouts.Stall without a byte) instead of a total time, so a slow
//     but working link still finishes; written beside the destination and
//     renamed into place only when complete.
//
// What the caller does with the failure is the caller's decision: background
// checks fall back to what they have and say so once; what a command needs
// stops it before anything changes.

// NetTimeoutSet holds the limits of outbound requests. NetTimeouts starts from
// the constants of constants.go; tests shorten its fields.
type NetTimeoutSet struct {
	Connect time.Duration // dialling, TLS and the first byte of the answer
	Stall   time.Duration // no byte received for this long ends a download
	Request time.Duration // a whole small request
}

// NetTimeouts are the limits in force.
var NetTimeouts = NetTimeoutSet{Connect: NetConnectTimeout, Stall: NetStallTimeout, Request: NetRequestTimeout}

// NetClient returns an HTTP client with the connect limit and without an
// overall one (callers bound the request with a context). The proxy
// settings of the environment apply.
func NetClient() *http.Client {
	var transport *http.Transport
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		transport = base.Clone()
	} else {
		transport = &http.Transport{Proxy: http.ProxyFromEnvironment}
	}
	// the environment is read now, not once per process as
	// http.ProxyFromEnvironment does, so a changed HTTPS_PROXY/NO_PROXY applies
	proxyFor := httpproxy.FromEnvironment().ProxyFunc()
	transport.Proxy = func(r *http.Request) (*neturl.URL, error) { return proxyFor(r.URL) }
	transport.DialContext = (&net.Dialer{Timeout: NetTimeouts.Connect, KeepAlive: 30 * time.Second}).DialContext
	transport.TLSHandshakeTimeout = NetTimeouts.Connect
	transport.ResponseHeaderTimeout = NetTimeouts.Connect
	return &http.Client{Transport: transport}
}

// userAgent is what chemOrc calls itself in requests.
func userAgent() string { return ToSprintf("%s/%s", NameCLI, VersionCLI) }

// netStatusError is an answer that is not the file or data asked for.
type netStatusError struct {
	url    string
	status string
	code   int
}

func (e *netStatusError) Error() string { return e.url + " answered " + e.status }

// errStalled ends a download that received nothing for NetTimeouts.Stall.
var errStalled = errors.New("no data received")

// NetGetBytes GETs url within NetTimeouts.Request and returns the body (at
// most limit bytes) and the status. An error means no usable answer: the
// connection, the time limit, or an answer of 500 or above. Any other status
// is returned for the caller to judge.
func NetGetBytes(url string, headers map[string]string, limit int64) (body []byte, status int, err error) {
	started := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), NetTimeouts.Request)
	defer cancel()
	defer func() { noteNetResult(url, err, started) }()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", userAgent())
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := NetClient().Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusInternalServerError {
		return nil, resp.StatusCode, &netStatusError{url, resp.Status, resp.StatusCode}
	}
	body, err = io.ReadAll(io.LimitReader(resp.Body, limit))
	return body, resp.StatusCode, err
}

// stallReader restarts the stall timer on every byte received.
type stallReader struct {
	r     io.Reader
	timer *time.Timer
	stall time.Duration
}

func (s *stallReader) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	if n > 0 {
		s.timer.Reset(s.stall)
	}
	return n, err
}

// fetchFile downloads fileURL to dest through a temporary file beside it.
// dest appears only when every byte has arrived (and the length the server
// promised matches); on any failure nothing is left behind.
func fetchFile(fileURL, dest string, limit int64) (err error) {
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	stall := NetTimeouts.Stall
	timer := time.AfterFunc(stall, func() { cancel(errStalled) })
	defer timer.Stop()
	defer func() {
		if cause := context.Cause(ctx); errors.Is(cause, errStalled) && err != nil {
			err = ToError("%w for %s", errStalled, stall)
		}
	}()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fileURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent())
	resp, err := NetClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return &netStatusError{fileURL, resp.Status, resp.StatusCode}
	}
	if limit > 0 && resp.ContentLength > limit {
		return ToError("%s is larger than %d bytes", fileURL, limit)
	}
	part := dest + NetPartialSuffix
	out, err := os.Create(part)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(part)
		}
	}()
	timer.Reset(stall)
	var body io.Reader = &stallReader{r: resp.Body, timer: timer, stall: stall}
	if limit > 0 {
		body = io.LimitReader(body, limit+1)
	}
	n, err := io.Copy(out, body)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if limit > 0 && n > limit {
		return ToError("%s is larger than %d bytes", fileURL, limit)
	}
	if resp.ContentLength >= 0 && n != resp.ContentLength {
		return ToError("the download of %s ended after %d of %d bytes", fileURL, n, resp.ContentLength)
	}
	if n == 0 {
		return ToError("%s sent an empty file", fileURL)
	}
	return os.Rename(part, dest)
}

// downloadFailure words a failed download for the user: what failed, the
// error, and what to do. Only a network failure says that GitHub could not
// be reached; an answer from the server is quoted as it came.
func downloadFailure(fileURL string, err error) error {
	where := fileURL
	if u, errParse := neturl.Parse(fileURL); errParse == nil && u.Host != "" {
		where = u.Host
	}
	if status, ok := errors.AsType[*netStatusError](err); ok {
		if isGitHubURL(fileURL) && status.code >= http.StatusInternalServerError {
			return ToError("GitHub is not answering properly (%w); retry in a few minutes", err)
		}
		return ToError("could not download %s: %w", fileURL, err)
	}
	who := where
	if isGitHubURL(fileURL) {
		who = "GitHub"
	}
	return ToError("%s could not be reached while downloading %s (%w). Retry, check the network, proxy (HTTPS_PROXY, NO_PROXY) or firewall, or work without GitHub with a parcel (`%s system maintain parcel import`)", who, fileURL, err, CommandForCLI)
}

// DownloadFile downloads a file to downloadLocation (relative to the current
// working directory, or absolute). It gives up when no byte arrives for
// NetTimeouts.Stall, and the file appears only when it is complete: a failed
// download leaves nothing behind, and the error says what to do.
var DownloadFile = func(fileURL string, downloadLocation string) (filepath string, err error) {
	return downloadFile(fileURL, downloadLocation, 0)
}

// DownloadFileLimit is DownloadFile for a file of known bounds: more than
// limit bytes is an error and nothing is kept.
func DownloadFileLimit(fileURL, downloadLocation string, limit int64) (string, error) {
	return downloadFile(fileURL, downloadLocation, limit)
}

func downloadFile(fileURL string, downloadLocation string, limit int64) (filepath string, err error) {
	if Airgapped() {
		err = ToError("this installation is marked air-gapped (cli_state.airgap); refusing to download %s - use `system maintain parcel import`/`upgrade` instead", fileURL)
		LogWarn(err, "Download blocked: installation is air-gapped")
		return
	}
	if !strings.HasPrefix(fileURL, "http://") && !strings.HasPrefix(fileURL, "https://") {
		// a mistyped path: callers look for a file of this name first
		err = ToError("%s is neither an existing file nor a web address", fileURL)
		return
	}
	LogDebug("Trying to download %s to %s", fileURL, downloadLocation)
	started := time.Now()
	if err = fetchFile(fileURL, downloadLocation, limit); err != nil {
		noteNetResult(fileURL, err, started)
		status, answered := errors.AsType[*netStatusError](err)
		err = downloadFailure(fileURL, err)
		if answered && status.code == http.StatusNotFound && strings.Contains(fileURL, LatestReleaseFiles) {
			LogDecision("", "latest release").Str("choice", "without the file").Str("url", RedactSecrets(fileURL)).
				Msg("The latest release does not have this file (it may be older than this version): going on without it")
		} else if firstDownloadWarning(fileURL) {
			LogWarn(err, "Download failed from URL: %s", fileURL)
		} else {
			LogDebugErr(err, "Download failed again from URL: %s (warned once in this run)", fileURL)
		}
		err = &loggedError{err}
		return
	}
	noteNetResult(fileURL, nil, started)
	LogDebug("Downloaded file saved as: %s", downloadLocation)
	filepath = downloadLocation
	return
}

// loggedError marks an error that was already warned about, so the caller
// that handles it does not warn a second time (AlreadyLogged).
type loggedError struct{ error }

func (e *loggedError) Unwrap() error { return e.error }

// AlreadyLogged reports whether err (or what it wraps) was warned about where
// it happened, as a failed DownloadFile is.
func AlreadyLogged(err error) bool {
	_, ok := errors.AsType[*loggedError](err)
	return ok
}

var (
	downloadWarnedMu sync.Mutex
	downloadWarned   = map[string]bool{}
)

// firstDownloadWarning is true the first time a URL's download fails in this
// run: a failing URL (an unpublished release file answers 404) warns once.
func firstDownloadWarning(fileURL string) bool {
	downloadWarnedMu.Lock()
	defer downloadWarnedMu.Unlock()
	if downloadWarned[fileURL] {
		return false
	}
	downloadWarned[fileURL] = true
	return true
}
