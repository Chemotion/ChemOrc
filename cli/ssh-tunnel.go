package cli

import (
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/Chemotion/chemOrc/core"
	"github.com/spf13/cobra"
)

// resolveConnectServer resolves the single required positional argument of
// `gui connect` and `instance new duplicate remote`: a remote hostname has no logical default, so it's
// the one value that stays positional (per the flags-and-prompts convention
// used elsewhere) rather than becoming a flag — prompted with a blank
// suggestion when interactive and omitted, required in quiet mode.
func resolveConnectServer(args []string) (string, error) {
	if len(args) > 0 && args[0] != "" {
		return args[0], checkSSHTarget(args[0], "", "")
	}
	if quietMode() {
		return "", toError("remote server host is required in quiet mode (pass it as a positional argument)")
	}
	host, err := prompter.String("Enter the remote server host:", textValidate)
	if err != nil {
		return "", err
	}
	return host, checkSSHTarget(host, "", "")
}

var (
	// sshHostPattern: a host name or IPv4 address, or an IPv6 address in
	// brackets (a zone after % included).
	sshHostPattern = regexp.MustCompile(`^(?:[A-Za-z0-9][A-Za-z0-9._-]*|\[[0-9A-Fa-f:.]+(?:%[A-Za-z0-9._-]+)?\])$`)
	// sshUserPattern: a user name; no "@" or ":" that would name another
	// host or a path.
	sshUserPattern = regexp.MustCompile(`^[A-Za-z0-9_.][A-Za-z0-9_.\\$-]*$`)
)

// checkSSHTarget refuses a host, SSH user or SSH port that ssh (or scp)
// could read as an option: a host such as "-oProxyCommand=..." runs a local
// command. The callers also put "--" before the host; this check makes the
// mistake an error that names the value instead of an ssh failure. An empty
// user or port means ssh's default.
func checkSSHTarget(host, sshUser, sshPort string) error {
	if host == "" {
		return toError("the remote server host is empty")
	}
	if strings.ContainsFunc(host+sshUser+sshPort, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return toError("the SSH host, user and port can't contain spaces or control characters")
	}
	if strings.HasPrefix(host, "-") {
		return toError("the remote server host %q starts with \"-\", which ssh would read as an option", host)
	}
	// host, user@host, an address, or an IPv6 address in brackets; a second
	// "@", a ":" outside brackets (scp reads it as a path) or other
	// punctuation could name another host or an option
	embeddedUser, hostPart, hasUser := strings.Cut(host, "@")
	if hasUser {
		if strings.HasPrefix(embeddedUser, "-") || !sshUserPattern.MatchString(embeddedUser) {
			return toError("the user in %q is not a plain user name", host)
		}
	} else {
		hostPart = host
	}
	if !sshHostPattern.MatchString(hostPart) && net.ParseIP(hostPart) == nil {
		return toError("the remote server host %q is not a host name or address (use name, user@name, an IP address or [IPv6 address])", host)
	}
	if strings.HasPrefix(sshUser, "-") {
		return toError("the SSH user %q starts with \"-\", which ssh would read as an option", sshUser)
	}
	if sshUser != "" && !sshUserPattern.MatchString(sshUser) {
		return toError("the SSH user %q is not a plain user name", sshUser)
	}
	if sshPort != "" {
		if port, err := strconv.Atoi(sshPort); err != nil || port < 1 || port > core.MaxPort {
			return toError("the SSH port %q is not a port number (1-%d)", sshPort, core.MaxPort)
		}
	}
	return nil
}

// resolveOptionalStringFlag resolves a flag that has a logical default: use
// the flag's value if the caller set it, otherwise prompt (suggesting def)
// when interactive, otherwise fall back to def silently in quiet mode.
func resolveOptionalStringFlag(cmd *cobra.Command, flag, msg, def string) (string, error) {
	if flagChanged(cmd, flag) {
		return flagVal(cmd, flag), nil
	}
	if quietMode() {
		return def, nil
	}
	v, err := prompter.String(msg, nil, def)
	if err != nil {
		return "", err
	}
	if v == "" {
		return def, nil
	}
	return v, nil
}

// resolveOptionalIntFlag is resolveOptionalStringFlag for int-valued flags
// that have a logical default port/interval — same shape, port-range
// validated via portNumberValidate (not portValidate: these name remote
// ports, or local ports that `gui connect` falls back away from itself,
// so a "must be free right now" check doesn't apply).
func resolveOptionalIntFlag(cmd *cobra.Command, flag string, current int, msg string, def int) (int, error) {
	if flagChanged(cmd, flag) {
		return current, nil
	}
	if quietMode() {
		return def, nil
	}
	suggestion := ""
	if def > 0 {
		suggestion = strconv.Itoa(def)
	}
	s, err := prompter.String(msg, portNumberValidate, suggestion)
	if err != nil {
		return 0, err
	}
	if p, convErr := strconv.Atoi(s); convErr == nil && p > 0 {
		return p, nil
	}
	return def, nil
}

// sshTunnelCommand is the exec.Command call startSSHTunnel makes, as a
// package-level var (mirroring core.CallVirtualizerDir's existing
// mockable-var pattern) so tests can substitute a fake process instead of
// shelling out to a real `ssh` binary.
var sshTunnelCommand = exec.Command

// signalNotify and signalStop are signal.Notify and signal.Stop, as
// variables so tests can check that the connect commands pair them.
var (
	signalNotify = signal.Notify
	signalStop   = signal.Stop
)

// sshArgs builds the leading argv for `ssh` against a given host: connect
// timeout plus the optional user/port overrides, then "--" and the host, so
// the host can never be read as an option. ssh only - scp spells both
// differently (see scpArgs). Check the values with checkSSHTarget first.
func sshArgs(host, sshUser, sshPort string, options ...string) []string {
	args := append([]string{"-o", "ConnectTimeout=8"}, options...)
	if sshUser != "" {
		args = append(args, "-l", sshUser)
	}
	if sshPort != "" {
		args = append(args, "-p", sshPort)
	}
	return append(args, "--", host)
}

// sshTunnelArgs is ssh's argv for forwarding 127.0.0.1:localPort to the
// remote host's 127.0.0.1:remotePort, without running a remote command.
func sshTunnelArgs(host, sshUser, sshPort string, localPort, remotePort int) []string {
	return sshForwardArgs(host, sshUser, sshPort, [2]int{localPort, remotePort})
}

// sshForwardArgs is sshTunnelArgs for several forwards (local port, remote
// port) in one ssh invocation. ssh exits when it can't bind a forward: the
// port was free a moment ago, and without this another process that took it
// meanwhile would receive what is meant for the tunnel.
func sshForwardArgs(host, sshUser, sshPort string, forwards ...[2]int) []string {
	options := []string{"-o", "ExitOnForwardFailure=yes",
		"-o", fmt.Sprintf("ServerAliveInterval=%d", core.SSHKeepAliveInterval), "-o", fmt.Sprintf("ServerAliveCountMax=%d", core.SSHKeepAliveMisses), "-N"}
	for _, f := range forwards {
		options = append(options, "-L", fmt.Sprintf("127.0.0.1:%d:127.0.0.1:%d", f[0], f[1]))
	}
	return sshArgs(host, sshUser, sshPort, options...)
}

// scpArgs builds scp's argv for copying localPath to host:remotePath. scp
// has no -l, and its -p means "preserve times" (the port is -P): fed ssh's
// flags, `-p 22` made scp copy a local file named "22". The user goes into
// the target as user@host instead (replacing any user already in host).
func scpArgs(localPath, host, sshUser, sshPort, remotePath string) []string {
	args := []string{"-o", "ConnectTimeout=8"}
	if sshPort != "" {
		args = append(args, "-P", sshPort)
	}
	user, name := "", host
	if i := strings.LastIndex(host, "@"); i >= 0 {
		user, name = host[:i], host[i+1:]
	}
	if sshUser != "" {
		user = sshUser
	}
	// scp reads the first colon as the end of the host: an IPv6 address
	// goes in brackets
	if strings.Contains(name, ":") && !strings.HasPrefix(name, "[") {
		name = "[" + name + "]"
	}
	target := name
	if user != "" {
		target = user + "@" + name
	}
	return append(args, "--", localPath, target+":"+scpRemotePath(remotePath))
}

// remoteShellPath renders a remote path for a command line run by the remote
// shell. A leading "~" must stay outside the quotes to be expanded, so it
// becomes "$HOME" (expanded by the remote shell, quoted against spaces);
// the rest is single-quoted. Single-quoting the whole "~/..." made `mkdir -p`
// create a folder literally named "~" in the remote home.
func remoteShellPath(p string) string {
	switch {
	case p == "~":
		return `"$HOME"`
	case strings.HasPrefix(p, "~/"):
		return `"$HOME"/` + core.ShellQuoteArg(strings.TrimPrefix(p, "~/"))
	default:
		return core.ShellQuoteArg(p)
	}
}

// scpRemotePath renders a remote path for scp's host:path target: scp
// resolves a relative path against the remote home, so "~/x" becomes "x"
// (portable across scp's legacy and SFTP modes, neither of which needs a
// shell to expand "~").
func scpRemotePath(p string) string {
	if p == "~" {
		return "."
	}
	return strings.TrimPrefix(p, "~/")
}

// runSSHExec runs a single non-interactive command on host over SSH and
// returns its stdout. Used by the steps of `instance new
// duplicate remote` - the caller is responsible for shell-quoting anything
// interpolated into remoteCommand.
func runSSHExec(host, sshUser, sshPort, remoteCommand string) ([]byte, error) {
	if err := checkSSHTarget(host, sshUser, sshPort); err != nil {
		return nil, err
	}
	cmd := sshTunnelCommand("ssh", append(sshArgs(host, sshUser, sshPort), remoteCommand)...)
	cmd.Stdin = os.Stdin
	said := keepErrorText(cmd)
	out, err := cmd.Output()
	return out, said.explain(err)
}

// errorText keeps the last of what a program wrote to its standard error,
// for the error chemOrc reports: "exit status 255" alone says nothing.
type errorText struct {
	mu   sync.Mutex
	tail []byte
}

// errorTextLimit is how much of it is kept.
const errorTextLimit = 4096

func (e *errorText) Write(p []byte) (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.tail = append(e.tail, p...)
	if over := len(e.tail) - errorTextLimit; over > 0 {
		e.tail = append([]byte(nil), e.tail[over:]...)
	}
	return len(p), nil
}

// keepErrorText keeps the error output of cmd, which is not started yet. The
// terminal shows it as well, except in quiet mode, where it must stay empty.
func keepErrorText(cmd *exec.Cmd) *errorText {
	e := &errorText{}
	cmd.Stderr = e
	if !quietMode() {
		cmd.Stderr = io.MultiWriter(os.Stderr, e)
	}
	return e
}

// explain adds the last lines of the text to err.
func (e *errorText) explain(err error) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if text := core.RedactSecrets(core.LastLines(e.tail, 3)); err != nil && text != "" {
		return fmt.Errorf("%w: %s", err, text)
	}
	return err
}

// scpCommand is the exec.Command call scpToRemote makes, as a package-level
// var (same mockable-var pattern as sshTunnelCommand) so tests can
// substitute a fake process instead of shelling out to a real `scp` binary.
var scpCommand = exec.Command

// scpToRemote copies a local file to host:remotePath over scp, with the same
// connect timeout, user and port as the SSH helpers above (spelled the scp
// way, see scpArgs). A remotePath starting with "~/" is relative to the
// remote home.
func scpToRemote(localPath, host, sshUser, sshPort, remotePath string) error {
	if err := checkSSHTarget(host, sshUser, sshPort); err != nil {
		return err
	}
	cmd := scpCommand("scp", scpArgs(localPath, host, sshUser, sshPort, remotePath)...)
	if !quietMode() {
		cmd.Stdout = os.Stdout
	}
	said := keepErrorText(cmd)
	if err := said.explain(cmd.Run()); err != nil {
		return fmt.Errorf("failed to copy %s to %s:%s via scp: %w", localPath, host, remotePath, err)
	}
	return nil
}
