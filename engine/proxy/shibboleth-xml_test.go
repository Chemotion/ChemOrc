package proxy

import (
	"encoding/xml"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// What goes into shibboleth2.xml from outside (the IdP's entityID from its
// metadata, the metadata's address) is escaped for XML: a quote can't end
// the attribute and add elements, and an ampersand in a query keeps the file
// readable.
func TestShibbolethConfigEscapesValuesForXML(t *testing.T) {
	instances := map[string]core.Instance{"alpha": {Name: "alpha-a1b2c3", AccessAddress: "https://eln.example.org", Port: 4000}}
	entityID := `https://idp.example.org/x"/><MetadataProvider type="XML" url="https://evil.example.com/md`
	metadata := "https://idp.example.org/md?a=1&b=2"
	conf := generateShibbolethConfig(instances, metadata, entityID, "", true, false)
	dec := xml.NewDecoder(strings.NewReader(conf))
	providers, sso := 0, ""
	for {
		tok, err := dec.Token()
		if err != nil {
			if err.Error() != "EOF" {
				t.Fatalf("shibboleth2.xml is not valid XML: %v\n%s", err, conf)
			}
			break
		}
		if start, ok := tok.(xml.StartElement); ok {
			switch start.Name.Local {
			case "MetadataProvider":
				providers++
				for _, a := range start.Attr {
					if a.Name.Local == "url" && a.Value != metadata {
						t.Errorf("metadata address read back as %q", a.Value)
					}
				}
			case "SSO":
				for _, a := range start.Attr {
					if a.Name.Local == "entityID" {
						sso = a.Value
					}
				}
			}
		}
	}
	if providers != 1 {
		t.Errorf("%d MetadataProvider elements, want exactly 1", providers)
	}
	if sso != entityID {
		t.Errorf("entityID read back as %q", sso)
	}
}
