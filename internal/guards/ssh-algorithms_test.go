package guards

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// sshAlgorithmOption matches an OpenSSH option that pins algorithms, as
// `-o Name=value` or `-o "Name value"` would pass it (ssh reads option
// names case-insensitively).
var sshAlgorithmOption = regexp.MustCompile(`(?i)\b(KexAlgorithms|HostKeyAlgorithms|PubkeyAcceptedAlgorithms|PubkeyAcceptedKeyTypes|HostbasedAcceptedAlgorithms|CASignatureAlgorithms|Ciphers|MACs)(\s*=|\s+[+^-]?[a-z0-9][\w@.+-]*[,@-])`)

// TestNoPinnedSSHAlgorithms guards the rule that chemOrc never names SSH
// algorithms (docs/reference/security.md): the tunnels and the remote
// duplicate run the system's ssh/scp with OpenSSH's own defaults, which
// move to hybrid post-quantum key exchange and signatures by themselves.
// A pinned list would freeze today's choice. No string literal in engine,
// cli or api may carry such an option.
func TestNoPinnedSSHAlgorithms(t *testing.T) {
	for _, dir := range guardedDirs(t) {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range files {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(f, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				value, err := strconv.Unquote(lit.Value)
				if err != nil {
					value = lit.Value
				}
				if m := sshAlgorithmOption.FindString(value); m != "" {
					t.Errorf("%s: literal pins SSH algorithms (%q) - chemOrc leaves them to OpenSSH's defaults", fset.Position(lit.Pos()), m)
				}
				return true
			})
		}
	}
}

// TestSSHAlgorithmPatternCatchesPins: the pattern finds the usual ways of
// pinning, and not prose that merely names the options.
func TestSSHAlgorithmPatternCatchesPins(t *testing.T) {
	for _, pinned := range []string{
		"KexAlgorithms=mlkem768x25519-sha256",
		"-o HostKeyAlgorithms=ssh-ed25519",
		"PubkeyAcceptedAlgorithms=+ssh-rsa",
		"ciphers=aes256-gcm@openssh.com",
		"MACs hmac-sha2-512-etm@openssh.com",
		"Ciphers chacha20-poly1305@openssh.com,aes256-ctr",
	} {
		if !sshAlgorithmOption.MatchString(pinned) {
			t.Errorf("not caught: %q", pinned)
		}
	}
	for _, prose := range []string{
		"chemOrc never passes Ciphers or MACs to ssh",
		"ConnectTimeout=8",
		"TLS ciphers are left to the server",
	} {
		if sshAlgorithmOption.MatchString(prose) {
			t.Errorf("prose caught: %q", prose)
		}
	}
}
