package core

import (
	"errors"
	"strconv"
	"strings"
)

// CurlAnswer is one line of what AddressTestScript prints.
type CurlAnswer struct {
	rc, code  int
	connected bool // the encrypted connection was made
}

// ProbeInContainer runs AddressTestScript once in a container of the
// instance (dir is its folder), for the targets (host, or host:port), and
// reads what it printed, by target.
func ProbeInContainer(dir, service string, targets []string) (map[string]CurlAnswer, error) {
	if len(targets) == 0 {
		return nil, nil
	}
	args := []string{"compose", "exec", "-T", service, "sh", "-c", AddressTestScript, "sh"}
	args = append(args, targets...)
	out, err := ExecCommandDir(dir, nil, Virtualizer, args...)
	if err != nil {
		return nil, err
	}
	found := map[string]CurlAnswer{}
	for line := range strings.SplitSeq(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) == 1 && f[0] == "NOTOOL" {
			return nil, errors.New("it has neither curl nor python")
		}
		if len(f) < 3 {
			continue
		}
		rc, err1 := strconv.Atoi(f[1])
		code, err2 := strconv.Atoi(f[2])
		if err1 == nil && err2 == nil {
			answer := CurlAnswer{rc: rc, code: code}
			if len(f) > 3 {
				up, _ := strconv.ParseFloat(f[3], 64)
				answer.connected = up > 0
			}
			found[f[0]] = answer
		}
	}
	return found, nil
}

// ClassifyCurl reads curl's exit code and the HTTP status. Any HTTP answer
// is reachable, a 401, 403 or 404 too, and so is an encrypted connection that
// the server leaves without an answer.
func ClassifyCurl(a CurlAnswer) (status, text string) {
	switch a.rc {
	case 0:
		return AddressReachableText(a.code)
	case 60, 51:
		return AddressCertificate, CertificateText
	}
	if a.connected {
		return AddressReachableText(0)
	}
	switch a.rc {
	case 6:
		return AddressBlocked, "name not found"
	case 28:
		return AddressBlocked, "timed out"
	case 7:
		return AddressBlocked, "connection refused"
	case 56, 35:
		return AddressBlocked, "the connection was cut off (a firewall or proxy may refuse it)"
	}
	return AddressBlocked, "no answer (curl error " + strconv.Itoa(a.rc) + ")"
}

// CertificateText is said of an answer with the wrong certificate.
const CertificateText = "reachable, but the certificate is not the host's own. A firewall that looks into HTTPS does this. Programs refuse such a connection"

// AddressReachableText is the text of an answer with an HTTP status, or of a
// connection without one (0).
func AddressReachableText(code int) (string, string) {
	if code == 0 {
		return AddressReachable, "the connection works, but the server does not answer a plain request"
	}
	return AddressReachable, "answered with HTTP " + strconv.Itoa(code)
}
