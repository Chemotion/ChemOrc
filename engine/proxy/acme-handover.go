package proxy

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// From nginx or Apache to Traefik with Let's Encrypt: the certificates that
// certbot got go into the file Traefik keeps its own in. Traefik serves
// them from its first start and renews them when their time comes, so no
// visitor meets a certificate the browser warns about, and Let's Encrypt is
// not asked for the same names again (it limits how often it gives one).
// Traefik makes its own account there when it first needs one.

// traefikResolver is the name of the certificate resolver in Traefik's
// configuration, and of its section in acme.json.
const traefikResolver = "myresolver"

// acmeSection is a resolver's section of acme.json; what chemOrc doesn't
// change is passed on as it is.
type acmeSection struct {
	Account      json.RawMessage
	Certificates []json.RawMessage
}

type acmeCertificate struct {
	Domain      acmeDomain `json:"domain"`
	Certificate []byte     `json:"certificate"` // the chain, PEM, in base64
	Key         []byte     `json:"key"`         // PEM, in base64
	Store       string
}

type acmeDomain struct {
	Main string   `json:"main"`
	SANs []string `json:"sans,omitempty"`
}

// carryCertificatesToTraefik copies the valid Let's Encrypt certificates of
// the routed instances into Traefik's acme.json. A host Traefik already has a
// certificate for keeps that one, unless the copied one is valid for longer.
// Best effort: without it Traefik asks Let's Encrypt itself.
func carryCertificatesToTraefik(proxyDir string) {
	served := filepath.Join(proxyDir, "certbot", "served")
	if _, err := os.Stat(served); err != nil {
		return
	}
	instances, err := core.GetInstances()
	if err != nil {
		return
	}
	// both are written by containers, as root
	core.ClaimFolderContents(served)
	folder := filepath.Join(proxyDir, "letsencrypt")
	core.ClaimFolder(folder)
	core.ClaimFolderContents(folder)

	path := filepath.Join(folder, "acme.json")
	sections, err := readAcmeFile(path)
	if err != nil {
		core.LogWarn(err, "Could not read %s; Traefik gets its certificates from Let's Encrypt itself", path)
		return
	}
	section := sections[traefikResolver]
	var carried []string
	for _, host := range letsEncryptHosts(instances) {
		entry, until, err := servedForAcme(filepath.Join(served, host), host, time.Now())
		if err != nil {
			core.LogDecision("", "certificate handover").Str("host", host).Str("choice", "left").AnErr("reason", err).Msg("Traefik asks Let's Encrypt for this certificate itself")
			continue
		}
		if section.put(host, entry, until) {
			carried = append(carried, host)
		}
	}
	if len(carried) == 0 {
		return
	}
	sections[traefikResolver] = section
	content, err := json.MarshalIndent(sections, "", "  ")
	if err == nil {
		if err = os.MkdirAll(folder, 0o755); err == nil {
			// Traefik refuses the file when others can read it
			err = core.WriteFileAtomic(path, content, 0o600)
		}
	}
	if err != nil {
		core.LogWarn(err, "Could not hand the Let's Encrypt certificates over to Traefik; it asks for new ones itself")
		return
	}
	core.LogDecision("", "certificate handover").Strs("hosts", carried).Str("choice", "carried over").Msg("Handed the Let's Encrypt certificates over to Traefik, which renews them from now on.")
}

// readAcmeFile reads acme.json; a missing or empty one has no sections.
func readAcmeFile(path string) (map[string]acmeSection, error) {
	sections := map[string]acmeSection{}
	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && len(content) == 0) {
		return sections, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(content, &sections); err != nil {
		return nil, err
	}
	if sections == nil {
		sections = map[string]acmeSection{}
	}
	return sections, nil
}

// servedForAcme is the certificate in dir as an entry of acme.json, and how
// long it is valid; an error when it is not one to pass on: chemOrc's
// placeholder, one that has ended, is for another host or lacks its key.
func servedForAcme(dir, host string, now time.Time) (entry json.RawMessage, until time.Time, err error) {
	chain, err := os.ReadFile(filepath.Join(dir, "fullchain.pem"))
	if err != nil {
		return nil, until, err
	}
	key, err := os.ReadFile(filepath.Join(dir, "privkey.pem"))
	if err != nil {
		return nil, until, err
	}
	pair, err := tls.X509KeyPair(chain, key)
	if err != nil {
		return nil, until, err
	}
	cert, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return nil, until, err
	}
	switch {
	case selfSigned(cert):
		return nil, until, errors.New("it is chemOrc's placeholder")
	case !now.Before(cert.NotAfter):
		return nil, until, errors.New("it has ended")
	}
	if err := cert.VerifyHostname(host); err != nil {
		return nil, until, err
	}
	entry, err = json.Marshal(acmeCertificate{Domain: acmeDomain{Main: host}, Certificate: chain, Key: key, Store: "default"})
	return entry, cert.NotAfter, err
}

// put adds entry, the certificate of host valid until until, in place of one
// the section has for host that ends earlier; false when it keeps that one.
func (s *acmeSection) put(host string, entry json.RawMessage, until time.Time) bool {
	for i, raw := range s.Certificates {
		var has acmeCertificate
		if json.Unmarshal(raw, &has) != nil || has.Domain.Main != host {
			continue
		}
		if ends, ok := endOf(has.Certificate); ok && !ends.Before(until) {
			return false
		}
		s.Certificates[i] = entry
		return true
	}
	s.Certificates = append(s.Certificates, entry)
	return true
}

// endOf is the end of the first certificate in chain (PEM).
func endOf(chain []byte) (time.Time, bool) {
	certs, _, err := splitPEM(chain)
	if err != nil || len(certs) == 0 {
		return time.Time{}, false
	}
	return certs[0].NotAfter, true
}
