package proxy

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// ProxyAnswer is what the proxy answered to one question.
type ProxyAnswer struct {
	Status   int
	Location string // where a redirect leads
	Body     []byte
}

// ProxyQuestion is one request to the web server in front of an instance.
type ProxyQuestion struct {
	PublicURL, Path string
	Headers         map[string]string
	// Elsewhere: the web server isn't on this machine.
	Elsewhere bool
	// Timeout: 0 is core.ShibbolethCheckTimeout.
	Timeout time.Duration
}

// AskProxy asks the web server on this machine for an instance at its public
// address: the name needs no DNS entry yet, and no firewall is in the way. A
// redirect is answered, not followed. The certificate is not checked: the
// connection never leaves this machine. A web server elsewhere is asked at
// its real address, with a certificate this machine trusts. A seam for tests.
var AskProxy = func(q ProxyQuestion) (ProxyAnswer, error) {
	if q.Timeout == 0 {
		q.Timeout = core.ShibbolethCheckTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), q.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(q.PublicURL, "/")+q.Path, nil)
	if err != nil {
		return ProxyAnswer{}, err
	}
	for name, value := range q.Headers {
		req.Header.Set(name, value)
	}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			_, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			var d net.Dialer
			return d.DialContext(ctx, network, net.JoinHostPort(core.LoopbackAddress, port))
		},
		TLSClientConfig:   &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}, // #nosec G402 -- this machine's own proxy, over loopback
		DisableKeepAlives: true,
	}
	client := &http.Client{Transport: transport}
	if q.Elsewhere { // the way any other address is reached, also through HTTPS_PROXY
		client = core.NetClient()
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return ProxyAnswer{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, core.IdpMetadataMaxBytes))
	if err != nil {
		return ProxyAnswer{}, err
	}
	core.LogDebug("The web server answered %d for %s%s", resp.StatusCode, q.PublicURL, q.Path)
	return ProxyAnswer{Status: resp.StatusCode, Location: resp.Header.Get("Location"), Body: body}, nil
}
