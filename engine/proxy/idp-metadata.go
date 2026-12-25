package proxy

import (
	"bytes"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// ErrIdpMetadata is the error of IdP metadata the proxy can't use; it says
// in plain words why.
var ErrIdpMetadata = errors.New("this IdP metadata can't be used")

// IdpCertificate is a certificate the IdP signs its answers with.
type IdpCertificate struct {
	Name     string    `json:"name"`
	Until    time.Time `json:"until"`
	DaysLeft int       `json:"daysLeft"`
}

// IdpReport describes an identity provider's metadata, for people.
type IdpReport struct {
	EntityID string `json:"entityId"`
	Name     string `json:"name"`
	// SignInAddresses: where the IdP takes sign-ins; the first one is the
	// one a browser is sent to.
	SignInAddresses []string         `json:"signInAddresses"`
	Scopes          []string         `json:"scopes"`
	Certificates    []IdpCertificate `json:"certificates"`
	// Warnings: what may go wrong later; none keeps it from being used.
	Warnings []string `json:"warnings"`
}

// idpEntity is one entity of the metadata while it is read.
type idpEntity struct {
	id, uiName, orgName     string
	isIdp                   bool
	redirects, posts        []string
	scopes, rawCertificates []string
	validUntil              time.Time
}

func (e *idpEntity) name() string {
	for _, name := range []string{e.uiName, e.orgName} {
		if name != "" {
			return name
		}
	}
	return e.id
}

func xmlAttr(start xml.StartElement, name string) string {
	for _, attr := range start.Attr {
		if attr.Name.Local == name {
			return strings.TrimSpace(attr.Value)
		}
	}
	return ""
}

// preferName keeps the English one of several names, else the first.
func preferName(current *string, start xml.StartElement, text string) {
	if text != "" && (*current == "" || xmlAttr(start, "lang") == "en") {
		*current = text
	}
}

// readIdpEntities reads SAML metadata piece by piece (a federation's file has
// many megabytes) and returns the first identity provider in it, how many
// different ones there are, and how many entities of any kind.
func readIdpEntities(r io.Reader) (first *idpEntity, idps, entities int, err error) {
	dec := xml.NewDecoder(r)
	seen := map[string]bool{}
	var current *idpEntity
	var role, keyUse string
	var fileValidUntil time.Time
	text := func(start xml.StartElement) (string, error) {
		var s string
		err := dec.DecodeElement(&s, &start)
		return strings.TrimSpace(s), err
	}
	for {
		tok, errTok := dec.Token()
		if errTok == io.EOF {
			return first, idps, entities, nil
		}
		if errTok != nil {
			return nil, 0, 0, errTok
		}
		switch t := tok.(type) {
		case xml.StartElement:
			validUntil, _ := time.Parse(time.RFC3339, xmlAttr(t, "validUntil"))
			switch t.Name.Local {
			case "EntitiesDescriptor":
				fileValidUntil = validUntil
				continue
			case "EntityDescriptor":
				entities++
				if validUntil.IsZero() {
					validUntil = fileValidUntil
				}
				current = &idpEntity{id: xmlAttr(t, "entityID"), validUntil: validUntil}
				role = ""
				continue
			}
			if current == nil {
				continue
			}
			if strings.HasSuffix(t.Name.Local, "Descriptor") && t.Name.Local != "KeyDescriptor" {
				role = t.Name.Local
				current.isIdp = current.isIdp || role == "IDPSSODescriptor"
				continue
			}
			inIdp := role == "IDPSSODescriptor"
			switch {
			case t.Name.Local == "OrganizationDisplayName":
				var s string
				if s, err = text(t); err != nil {
					return nil, 0, 0, err
				}
				preferName(&current.orgName, t, s)
			case inIdp && t.Name.Local == "DisplayName":
				var s string
				if s, err = text(t); err != nil {
					return nil, 0, 0, err
				}
				preferName(&current.uiName, t, s)
			case t.Name.Local == "Scope" && (inIdp || role == ""):
				var s string
				if s, err = text(t); err != nil {
					return nil, 0, 0, err
				}
				current.scopes = append(current.scopes, s)
			case inIdp && t.Name.Local == "KeyDescriptor":
				keyUse = xmlAttr(t, "use")
			case inIdp && t.Name.Local == "X509Certificate" && keyUse != "encryption":
				var s string
				if s, err = text(t); err != nil {
					return nil, 0, 0, err
				}
				current.rawCertificates = append(current.rawCertificates, s)
			case inIdp && t.Name.Local == "SingleSignOnService":
				switch binding := xmlAttr(t, "Binding"); {
				case strings.HasSuffix(binding, ":SAML:2.0:bindings:HTTP-Redirect"):
					current.redirects = append(current.redirects, xmlAttr(t, "Location"))
				case strings.HasSuffix(binding, ":SAML:2.0:bindings:HTTP-POST"):
					current.posts = append(current.posts, xmlAttr(t, "Location"))
				}
			}
		case xml.EndElement:
			if current != nil && t.Name.Local == role {
				role = "between roles"
			}
			if current != nil && t.Name.Local == "EntityDescriptor" {
				if current.isIdp && current.id != "" && !seen[current.id] {
					seen[current.id] = true
					idps++
					if first == nil {
						first = current
					}
				}
				current = nil
			}
		}
	}
}

// describeIdp is the report of one identity provider.
// uniqueAddresses joins the lists in order, each address once.
func uniqueAddresses(lists ...[]string) []string {
	out := []string{}
	for _, list := range lists {
		for _, a := range list {
			if !slices.Contains(out, a) {
				out = append(out, a)
			}
		}
	}
	return out
}

func (e *idpEntity) describe(now time.Time) (IdpReport, error) {
	report := IdpReport{EntityID: e.id, Name: e.name(), SignInAddresses: uniqueAddresses(e.redirects, e.posts),
		Scopes: append([]string{}, e.scopes...), Certificates: []IdpCertificate{}, Warnings: []string{}}
	warn := func(format string, args ...any) {
		report.Warnings = append(report.Warnings, core.ToSprintf(format, args...))
	}
	if !e.validUntil.IsZero() && now.After(e.validUntil) {
		return report, fmt.Errorf("%w: it was valid until %s only. Ask for the current one", ErrIdpMetadata, e.validUntil.Format("2006-01-02"))
	}
	if len(report.SignInAddresses) == 0 {
		return report, fmt.Errorf("%w: it names no address for a SAML 2 sign-in", ErrIdpMetadata)
	}
	if !e.validUntil.IsZero() && e.validUntil.Sub(now) < core.IdpMetadataExpiryWarn {
		warn("It is valid until %s only, and no one can sign in after that unless the proxy has a newer one. Better give its address: the proxy then fetches it again by itself.", e.validUntil.Format("2006-01-02"))
	}
	var seen [][]byte
	for _, raw := range e.rawCertificates {
		der, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(raw), ""))
		if err != nil {
			continue
		}
		if slices.ContainsFunc(seen, func(other []byte) bool { return bytes.Equal(other, der) }) {
			continue // named twice
		}
		seen = append(seen, der)
		cert, err := x509.ParseCertificate(der)
		if err != nil {
			continue
		}
		report.Certificates = append(report.Certificates, IdpCertificate{Name: subjectName(cert), Until: cert.NotAfter, DaysLeft: daysLeft(cert, now)})
	}
	if len(report.Certificates) == 0 {
		return report, fmt.Errorf("%w: it has no certificate of the IdP, so nobody could tell a real sign-in from a forged one", ErrIdpMetadata)
	}
	for _, address := range report.SignInAddresses {
		if u, err := url.Parse(address); err == nil && u.Scheme != "https" && !isLoopbackName(u.Hostname()) {
			warn("The IdP takes passwords without encryption, at %s.", address)
			break
		}
	}
	if len(e.scopes) == 0 {
		warn("It names no scope (shibmd:Scope), so the proxy drops the user's ID (eppn). People can still sign in: the ELN finds them by their e-mail address.")
	}
	return report, nil
}

// readIdpReport describes the one identity provider in SAML metadata.
// Metadata of several is refused: the button in the ELN needs one, and
// whoever runs any of them could sign in to any account.
func readIdpReport(r io.Reader) (IdpReport, error) {
	first, idps, entities, err := readIdpEntities(r)
	switch {
	case err != nil:
		return IdpReport{}, fmt.Errorf("%w: it is no readable XML. A web page about the metadata is not the metadata itself (%w)", ErrIdpMetadata, err)
	case entities == 0:
		return IdpReport{}, fmt.Errorf("%w: it is no SAML metadata", ErrIdpMetadata)
	case idps == 0:
		return IdpReport{}, fmt.Errorf("%w: it describes a service, not an identity provider. It may be the file this server gave you for the registration", ErrIdpMetadata)
	case idps > 1:
		return IdpReport{}, fmt.Errorf("%w: it describes %d identity providers, as a federation's file does. Ask for the metadata of your institution's IdP alone", ErrIdpMetadata, idps)
	}
	return first.describe(time.Now())
}

// CheckIdpMetadata describes the identity provider whose metadata is at
// source, an address or a file. Nothing is stored.
func CheckIdpMetadata(source string) (IdpReport, error) {
	source, err := shibbolethMetadataSource(source)
	if err != nil {
		return IdpReport{}, fmt.Errorf("%w: %w", ErrIdpMetadata, err)
	}
	r, err := openIdpMetadata(source)
	if err != nil {
		return IdpReport{}, fmt.Errorf("%w: it can't be fetched (%w)", ErrIdpMetadata, err)
	}
	defer r.Close()
	report, err := readIdpReport(r)
	if err != nil {
		return report, err
	}
	if dated, ok := r.(interface{ clockDifference() time.Duration }); ok {
		if w := clockWarning(dated.clockDifference()); w != "" {
			report.Warnings = append(report.Warnings, w)
		}
	}
	core.LogDecision("", "idp metadata").Str("source", source).Str("idp", report.EntityID).Strs("warnings", report.Warnings).Msg("Read the IdP metadata.")
	return report, nil
}

// CheckIdpMetadataContent is CheckIdpMetadata for the content of a file.
func CheckIdpMetadataContent(content []byte) (IdpReport, error) {
	return readIdpReport(bytes.NewReader(content))
}

// idpMetadataPath is where the proxy's folder keeps the content of a metadata
// file: each content has a name of its own, so that the settings of before
// still find theirs when a change fails or is gone back on.
func idpMetadataPath(content []byte) string {
	sum := sha256.Sum256(content)
	ext := filepath.Ext(core.IdpMetadataFilename)
	return filepath.Join(core.ProxyCompanion.Dir(), strings.TrimSuffix(core.IdpMetadataFilename, ext)+"-"+hex.EncodeToString(sum[:6])+ext)
}

// StoreProxyIdpMetadata checks the content of a metadata file and keeps it in
// the proxy's folder; RemoveUnusedIdpMetadata removes what is replaced.
func StoreProxyIdpMetadata(content []byte) (path string, report IdpReport, err error) {
	return storeIdpMetadata(idpMetadataPath(content), content)
}

// StoreOwnApacheIdpMetadata is StoreProxyIdpMetadata for the folder with the
// files for an own Apache, which names the file itself.
func StoreOwnApacheIdpMetadata(content []byte) (path string, report IdpReport, err error) {
	return storeIdpMetadata(filepath.Join(OwnApacheFolder(), core.IdpMetadataFilename), content)
}

// RemoveUnusedIdpMetadata removes the metadata files in the proxy's folder
// that neither its settings nor those it last worked with name.
func RemoveUnusedIdpMetadata() {
	if core.DryRun() {
		return
	}
	used := map[string]bool{}
	if settings, known := ReadProxySettings(); known {
		used[filepath.Base(settings.IdpMetadata)] = true
	}
	if worked, known := workedSettings(); known {
		used[filepath.Base(worked.IdpMetadata)] = true
	}
	ext := filepath.Ext(core.IdpMetadataFilename)
	files, _ := filepath.Glob(filepath.Join(core.ProxyCompanion.Dir(), strings.TrimSuffix(core.IdpMetadataFilename, ext)+"*"+ext))
	for _, file := range files {
		if used[filepath.Base(file)] {
			continue
		}
		if err := os.Remove(file); err != nil {
			core.LogWarn(err, "Could not remove the unused IdP metadata %s", file)
			continue
		}
		core.LogDecision("", "idp metadata").Str("file", file).Str("choice", "removed").Str("reason", "no longer used").Msg("Removed IdP metadata the proxy no longer uses.")
	}
}

func storeIdpMetadata(path string, content []byte) (_ string, report IdpReport, err error) {
	if report, err = CheckIdpMetadataContent(content); err != nil {
		return "", report, err
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would keep the IdP metadata of %s in %s.", report.EntityID, path)
		return path, report, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", report, err
	}
	if err := core.WriteFileAtomic(path, content, 0o644); err != nil {
		return "", report, core.ToError("could not write %s: %w", path, err)
	}
	core.LogDecision("", "idp metadata").Str("idp", report.EntityID).Str("file", path).Str("choice", "kept").Str("reason", "given as a file").Msg("Kept the IdP metadata.")
	return path, report, nil
}

// datedBody is a fetched document with the difference between the server's
// clock and this machine's.
type datedBody struct {
	io.ReadCloser
	difference time.Duration
}

func (b datedBody) clockDifference() time.Duration { return b.difference }

func dated(resp *http.Response) io.ReadCloser {
	when, err := http.ParseTime(resp.Header.Get("Date"))
	if err != nil {
		return resp.Body
	}
	return datedBody{resp.Body, time.Since(when)}
}

// clockWarning says that the clocks differ too much for a sign-in; "" when
// they don't.
func clockWarning(difference time.Duration) string {
	if difference.Abs() < core.ShibbolethClockSkew*2/3 {
		return ""
	}
	return core.ToSprintf("The clock of this machine and that of the IdP's server differ by %s. At more than %s the proxy refuses every sign-in: use time synchronisation (NTP).", difference.Abs().Round(time.Second), core.ShibbolethClockSkew)
}
