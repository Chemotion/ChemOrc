package core

import (
	"context"
	"net"
	"regexp"
	"strings"
	"time"
)

// hostLabel is one part of a host name, between its dots.
var hostLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// privateTopNames are the last parts of names that exist only inside a
// network, or not at all: no public certificate authority serves them.
var privateTopNames = map[string]bool{
	"local": true, "localhost": true, "localdomain": true, "internal": true, "intranet": true,
	"lan": true, "home": true, "corp": true, "arpa": true, "test": true, "invalid": true, "example": true,
}

// PublicHostNameProblem says why host can't be a public host name (a fully
// qualified domain name a public certificate can be issued for), "" when it
// can. It judges the name only, not whether DNS knows it.
func PublicHostNameProblem(host string) string {
	name := strings.ToLower(strings.TrimSuffix(host, "."))
	labels := strings.Split(name, ".")
	top := labels[len(labels)-1]
	switch {
	case name == "" || IsLocalHost(name):
		return "only means this computer itself"
	case net.ParseIP(strings.Trim(name, "[]")) != nil:
		return "is an IP address, not a name"
	case len(labels) == 1:
		return "is a short name, known only inside your network"
	case privateTopNames[top]:
		return "ends in ." + top + ", which the internet's DNS does not have"
	case len(name) > 253:
		return "is too long for a host name"
	}
	for _, label := range labels {
		if !hostLabel.MatchString(label) {
			return "is not a valid host name"
		}
	}
	return ""
}

// LookupHost asks DNS for a host's addresses (replaced in tests).
var LookupHost = func(host string) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), DNSLookupTimeout)
	defer cancel()
	return net.DefaultResolver.LookupHost(ctx, host)
}

// DNSLookupTimeout bounds one LookupHost: a warning isn't worth a long wait.
const DNSLookupTimeout = 3 * time.Second
