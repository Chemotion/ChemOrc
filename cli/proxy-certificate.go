package cli

import (
	"io"
	"os"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/proxy"
	"github.com/spf13/cobra"
)

// The flags of `system plugins proxy configure` that give the proxy the
// user's own certificate.
const (
	flagSSLCert  = "ssl-cert"
	flagSSLKey   = "ssl-key"
	flagSSLChain = "ssl-chain"
)

// readCertificateFile reads a file of a certificate, refusing one that is
// too large to be any.
func readCertificateFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	content, err := io.ReadAll(io.LimitReader(f, core.CertFileMaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(content) > core.CertFileMaxBytes {
		return nil, toError("%s is too large to be a certificate or a key", path)
	}
	return content, nil
}

// optionalCertificateFile accepts an empty answer or a file that can be read.
func optionalCertificateFile(path string) error {
	if path = strings.TrimSpace(path); path == "" {
		return nil
	}
	_, err := readCertificateFile(path)
	return err
}

// customCertificate is the user's own certificate from the flags (given) or
// the questions; nil keeps the one the proxy has. What it is, and what
// browsers will complain about, is shown before it is used.
func customCertificate(cmd *cobra.Command, given bool) (*proxy.CustomCertificate, error) {
	current, have := proxy.CurrentCustomCertificate()
	certFile, keyFile, chainFile := flagVal(cmd, flagSSLCert), flagVal(cmd, flagSSLKey), flagVal(cmd, flagSSLChain)
	if given && strings.TrimSpace(certFile) == "" {
		return nil, toError("--%s is missing: the file with the certificate", flagSSLCert)
	}
	if !given {
		if quietMode() {
			return nil, nil
		}
		if have {
			showCertificate("The proxy has this certificate", current)
			replace, err := prompter.Confirm("Replace it with another one?", false)
			if err != nil || !replace {
				return nil, err
			}
		}
		consoleln(proxy.CustomCertificateHelp)
		var err error
		if certFile, err = prompter.String("File with the certificate (empty to add it later; until then chemOrc's self-signed one is used):", optionalCertificateFile, ""); err != nil {
			return nil, err
		}
		if strings.TrimSpace(certFile) == "" {
			return nil, nil
		}
		if keyFile, err = prompter.String("File with the private key (empty if it is in the same file):", optionalCertificateFile, ""); err != nil {
			return nil, err
		}
		if chainFile, err = prompter.String("File with the intermediate certificates (empty if they are in the first file, or there are none):", optionalCertificateFile, ""); err != nil {
			return nil, err
		}
	}
	var c proxy.CustomCertificate
	for _, f := range []struct {
		path string
		into *[]byte
	}{{certFile, &c.Certificate}, {keyFile, &c.Key}, {chainFile, &c.Chain}} {
		path := strings.TrimSpace(f.path)
		if path == "" {
			continue
		}
		content, err := readCertificateFile(path)
		if err != nil {
			return nil, toError("could not read the file: %w", err)
		}
		*f.into = content
	}
	report, err := proxy.CheckCustomCertificate(c)
	if err != nil {
		return nil, toError("this certificate can't be used: %w", err)
	}
	showCertificate("The certificate is usable", report)
	return &c, nil
}

// showCertificate says what a certificate is.
func showCertificate(title string, r proxy.CertificateReport) {
	core.ZBoth.Info().Msgf("%s: %s, issued by %s, for %s, valid until %s.", title, r.Name, r.Issuer, strings.Join(r.Hosts, ", "), r.Until.Format("2006-01-02"))
	for _, w := range r.Warnings {
		core.ZBoth.Warn().Msg(w)
	}
}
