package core

import (
	"errors"
	"fmt"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// PlainHTTPWarningFor is PlainHTTPWarning for an http:// address whose host
// isn't the local machine (IsLocalHost), else "".
func PlainHTTPWarningFor(address string) string {
	if AddressValidate(address) != nil {
		return ""
	}
	protocol, _, _ := SplitAddress(address)
	if protocol != "http" || IsLocalHost(GetHost(address)) {
		return ""
	}
	return PlainHTTPWarning
}

// SplitAddress splits address into subcomponents (protocol, domain, port);
// an IPv6 host keeps its brackets ([::1]).
func SplitAddress(address string) (protocol string, domain string, port uint64) {
	if err := AddressValidate(address); err == nil {
		var rest, portStr string
		protocol, rest, _ = strings.Cut(address, "://")
		domain, portStr, _ = splitHostPort(strings.TrimSuffix(rest, "/"))
		if port = 0; portStr != "" {
			p, _ := strconv.Atoi(portStr)
			port = uint64(p)
		}
	} else {
		LogFatal(err, "Given address %s is invalid.", address)
	}
	return
}

// AddressWithPort is address with its port set to port (a port in the address
// is replaced); the address must be valid.
func AddressWithPort(address string, port int) string {
	protocol, domain, _ := SplitAddress(address)
	return fmt.Sprintf("%s://%s:%d", protocol, domain, port)
}

var emailRegex = regexp.MustCompile(`^[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}$`)

// EmailValidate validates email addresses
func EmailValidate(input string) (err error) {
	if err = TextValidate(input); err == nil {
		if !emailRegex.MatchString(input) {
			err = ToError("please input a valid email address")
		}
	}
	return
}

// TextValidate validates standard text input
func TextValidate(input string) (err error) {
	if len(input) == 0 {
		err = ToError("can not accept empty value")
		return
	}
	if strings.ContainsAny(input, " \t\r\n") {
		err = ToError("can not have spaces, tabs, or newlines in this input")
		return
	}
	// Prevent shell/Ruby injection characters. Quotes, backslash, dollar and
	// backtick would do where each value is passed as its own argv element
	// (exec.Command's convention everywhere in this codebase) - but
	// engine/backup/schedule.go's generated crontab line is interpolated
	// into ONE string that cron always runs via `/bin/sh -c`, so shell
	// metacharacters that don't need quoting to do damage (; & | < > ( ))
	// must be blocked too, not just quote-style escapes.
	for _, char := range []rune{'\'', '"', '\\', '$', '`', ';', '&', '|', '<', '>', '(', ')'} {
		if strings.ContainsRune(input, char) {
			err = ToError("input cannot contain quotes, backslashes, dollar signs, backticks, or shell metacharacters (; & | < > ( ))")
			return
		}
	}
	err = nil
	return
}

// ListenTCP is how CheckPortAvailable tries a port: a seam, so a test does
// not depend on what the machine it runs on has open.
var ListenTCP = net.Listen

// CheckPortAvailable reports whether port is a well-formed TCP port (1-65535)
// that nothing is currently listening on locally. It's a best-effort,
// point-in-time check (not a reservation) - meant to catch an obvious typo
// or collision before writing a config, not to guarantee the port stays
// free until the service actually starts. Shared by the CLI's interactive
// port prompt (cli/prompt.go's portValidate) and the API's proxy/Dozzle
// configure handlers: a port collision entered through the dashboard gets
// the same warning as the CLI's.
func CheckPortAvailable(port int) error {
	if port <= 0 || port > MaxPort {
		return fmt.Errorf("port must be a number between 1 and %d", MaxPort)
	}
	if portAnswers(port) {
		return fmt.Errorf("port %d appears to already be in use: something answers on it", port)
	}
	ln, err := ListenTCP("tcp", portProbeAddress(port))
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			// Binding to a privileged port (<1024) requires a capability
			// this process may simply not have, even though the port
			// itself is genuinely free - the actual bind will happen
			// inside a container, typically as root, not by this process.
			// Treat "can't tell" as "don't block," rather than
			// misreporting a permissions gap as a port collision.
			return nil
		}
		return fmt.Errorf("port %d appears to already be in use: %w", port, err)
	}
	_ = ln.Close()
	return nil
}

// PasswordValidate validates standard password input (no injection characters denylist, allows spaces/quotes)
func PasswordValidate(input string) (err error) {
	if len(input) == 0 {
		err = ToError("can not accept empty value")
	}
	return
}

// NameValidate validates user name input (allows spaces/quotes, no injection characters denylist)
func NameValidate(input string) (err error) {
	if len(input) == 0 {
		err = ToError("can not accept empty value")
	}
	return
}

// InstanceValidate validates if an instance exists; one whose creation still
// runs does not yet.
func InstanceValidate(input string) (err error) {
	if err = TextValidate(input); err == nil {
		if InstanceCreating(input) {
			return ToError("the instance %s is still being created", input)
		}
		instances, _ := GetInstances()
		if _, exists := instances[input]; !exists {
			err = ToError("there is no instance called %s", input)
		}
	}
	return
}

// AddressValidate validates web addresses
func AddressValidate(input string) (err error) {
	if err = TextValidate(input); err == nil {
		protocol, address, found := strings.Cut(input, "://")
		if found && ((protocol == "http") || (protocol == "https")) {
			// scheme, host and port only: a trailing / is fine, a path isn't
			address = strings.TrimSuffix(address, "/")
			if strings.Contains(address, "/") {
				return ToError("the address can't have a path: give the scheme, the host and a port only, e.g. https://eln.example.org")
			}
			host, port, portGiven := splitHostPort(address)
			if err = TextValidate(host); err == nil {
				if !validAddressHost(host) {
					err = ToError("the address has no valid host name or IP address")
				} else if portGiven {
					if p, errConv := strconv.Atoi(port); errConv != nil || p < 1 || p > MaxPort {
						err = ToError("port must be an integer from 1 to %d", MaxPort)
					}
				}
			} else {
				err = ToError("address cannot be empty")
			}
		} else {
			err = ToError("address must start with protocol i.e. as `http://` or as `https://`")
		}
	}
	return
}

// NamePartValidate refuses a part of a folder name that could leave the
// folder it is meant for: empty, with a path separator, a colon or NUL, or
// starting with a dot (".", ".." and hidden names). Names that come from
// outside (an archive's metadata, a flag) are checked with it before they
// become part of a path.
func NamePartValidate(part string) error {
	switch {
	case part == "":
		return ToError("is empty")
	case strings.ContainsAny(part, "/\\:\x00"):
		return ToError("%q has a path separator, a colon or NUL in it", part)
	case strings.HasPrefix(part, "."):
		return ToError("%q starts with a dot", part)
	}
	return nil
}

// splitHostPort splits "host:port" (the host of an IPv6 address is in
// brackets); a path after the host stays in the port, where it fails.
func splitHostPort(address string) (host, port string, portGiven bool) {
	if strings.HasPrefix(address, "[") {
		if end := strings.Index(address, "]"); end != -1 {
			host, rest := address[:end+1], address[end+1:]
			if strings.HasPrefix(rest, ":") {
				return host, rest[1:], true
			}
			return host + rest, "", false
		}
	}
	return strings.Cut(address, ":")
}

// validAddressHost: a host name or IPv4 address as it is, or an IPv6
// address in exactly one pair of brackets.
func validAddressHost(host string) bool {
	if inner, ok := strings.CutPrefix(host, "["); ok {
		inner, ok = strings.CutSuffix(inner, "]")
		ip := net.ParseIP(inner)
		return ok && ip != nil && ip.To4() == nil && !strings.ContainsAny(inner, "[]")
	}
	return !strings.ContainsAny(host, "[]") && ValidHost(host)
}

// ValidHost reports whether host is an IP address or a host name made of
// RFC 1123 labels: nothing a configuration file or a shell would read as
// more than a name.
func ValidHost(host string) bool {
	if host == "" || len(host) > 253 {
		return false
	}
	if net.ParseIP(host) != nil {
		return true
	}
	for label := range strings.SplitSeq(strings.ToLower(strings.TrimSuffix(host, ".")), ".") {
		if !hostLabel.MatchString(label) {
			return false
		}
	}
	return true
}
