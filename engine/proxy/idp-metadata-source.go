package proxy

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// shibbolethMetadataSource checks the IdP metadata given to configure: a
// URL is kept, a file must exist and becomes an absolute path (compose
// resolves a relative mount against proxy/, not where chemOrc was run).
func shibbolethMetadataSource(source string) (string, error) {
	source = strings.TrimSpace(source)
	if source == "" {
		return "", errors.New("the IdP's metadata (an https address or a file) is required when Shibboleth is on")
	}
	if strings.HasPrefix(source, "https://") {
		return source, nil
	}
	if strings.HasPrefix(source, "http://") {
		// The metadata holds the key that signs logins, and the service
		// provider fetches it again every two hours: over plain http anyone
		// on the way could swap it. Only this machine's own addresses are
		// safe to name.
		if u, err := url.Parse(source); err == nil && isLoopbackName(u.Hostname()) {
			return source, nil
		}
		return "", fmt.Errorf("the IdP metadata can't be fetched over plain http: anyone on the network could replace it and sign in as any user. Use an https address, or download the file and give its path")
	}
	abs, err := filepath.Abs(source)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("the IdP metadata file can't be read: %w", err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("the IdP metadata %s is a folder, not a file", abs)
	}
	return abs, nil
}

// isLoopbackName: a host name or address that is this machine itself.
func isLoopbackName(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// openIdpMetadata opens IdP metadata, a URL or a file (a seam for tests).
var openIdpMetadata = func(source string) (io.ReadCloser, error) {
	if strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://") {
		client := core.NetClient()
		client.Timeout = core.IdpMetadataFetchTimeout
		client.CheckRedirect = idpRedirectPolicy
		resp, err := client.Get(source)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return nil, fmt.Errorf("%s answered %s", source, resp.Status)
		}
		return limitedIdp(dated(resp)), nil
	}
	f, err := os.Open(source)
	if err != nil {
		return nil, err
	}
	return limitedIdp(f), nil
}

// idpRedirectPolicy limits where an IdP metadata address may lead: not from
// https to plain http, and not to an address of this machine or its local
// network, which a public address could use to make chemOrc fetch what only
// it can reach. A source on this machine itself (the one plain http allows)
// may lead anywhere on it.
func idpRedirectPolicy(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("too many redirects")
	}
	if via[0].URL.Scheme == "https" && req.URL.Scheme != "https" {
		return errors.New("the metadata address redirects from https to plain http")
	}
	if !isLoopbackName(via[0].URL.Hostname()) && isLocalNetworkHost(req.URL.Hostname()) {
		return fmt.Errorf("the metadata address redirects to %s, an address on this machine or its local network", req.URL.Hostname())
	}
	return nil
}

// isLocalNetworkHost: a host name or address that is this machine or on a
// private or link-local network.
func isLocalNetworkHost(host string) bool {
	if isLoopbackName(host) || strings.HasSuffix(strings.ToLower(host), ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified())
}

// limitedIdp reads r up to core.IdpMetadataMaxBytes: more is ErrIdpTooLarge,
// never read further. Whatever else r offers (a clock difference) stays.
func limitedIdp(r io.ReadCloser) io.ReadCloser {
	return &idpLimit{ReadCloser: r, left: core.IdpMetadataMaxBytes}
}

type idpLimit struct {
	io.ReadCloser
	left int64
}

func (l *idpLimit) Read(p []byte) (int, error) {
	if l.left <= 0 {
		// one byte more than allowed: the metadata is too large
		var one [1]byte
		if n, _ := l.ReadCloser.Read(one[:]); n > 0 {
			return 0, ErrIdpTooLarge
		}
		return 0, io.EOF
	}
	if int64(len(p)) > l.left {
		p = p[:l.left]
	}
	n, err := l.ReadCloser.Read(p)
	l.left -= int64(n)
	return n, err
}

// clockDifference passes on the answer's clock difference (see dated).
func (l *idpLimit) clockDifference() time.Duration {
	if d, ok := l.ReadCloser.(interface{ clockDifference() time.Duration }); ok {
		return d.clockDifference()
	}
	return 0
}

// shibbolethIdpEntityID returns the entity ID of the one IdP the metadata
// describes, which /Shibboleth.sso/Login then sends users to; "" (with a
// warning) when it can't be read or describes several IdPs, as a
// federation's metadata does: then a login needs ?entityID= or a discovery
// service, which chemOrc doesn't set up.
func shibbolethIdpEntityID(source string) string {
	r, err := openIdpMetadata(source)
	if err != nil {
		core.LogWarn(err, "Could not read the IdP metadata to find the default IdP; logins must name their IdP (/Shibboleth.sso/Login?entityID=...)")
		return ""
	}
	defer r.Close()
	first, idps, _, err := readIdpEntities(r)
	if err != nil {
		core.LogWarn(err, "Could not parse the IdP metadata %s to find the default IdP; logins must name their IdP (/Shibboleth.sso/Login?entityID=...)", source)
		return ""
	}
	if idps != 1 {
		core.LogWarn(nil, "The IdP metadata %s describes %d identity providers, so there is no default one; logins must name their IdP (/Shibboleth.sso/Login?entityID=...)", source, idps)
		return ""
	}
	core.LogInfo("Logins go to the identity provider %s.", first.id)
	return first.id
}
