package core

// ShibbolethSettings is the installation's choice of the Apache that guards
// the ELN's Shibboleth sign-in, in the section ShibbolethWord of chem_orc.yml.
// The IdP of chemOrc's own Apache is in the proxy's settings instead.
type ShibbolethSettings struct {
	// Apache is one of the ShibbolethApache values; "" while nobody chose.
	Apache string `mapstructure:"apache"`
	// Elsewhere: that Apache runs on another machine or in a container, so it
	// can't reach a port of this machine's loopback address.
	Elsewhere bool `mapstructure:"elsewhere"`
	// The IdP the files for ShibbolethApacheOwn are made for.
	IdpMetadata string `mapstructure:"idp_metadata"`
	IdpEntityID string `mapstructure:"idp_entity_id"`
	Contact     string `mapstructure:"contact"`
}

// The Apache the browsers reach.
const (
	ShibbolethApacheChemOrc = "chemorc"        // chemOrc's own proxy
	ShibbolethApacheOwn     = "own"            // the institution's, for which chemOrc makes the Shibboleth files
	ShibbolethApacheReady   = "own-shibboleth" // the institution's, which has a working Shibboleth already
)

// ShibbolethApaches are the choices, the default first.
var ShibbolethApaches = []string{ShibbolethApacheChemOrc, ShibbolethApacheOwn, ShibbolethApacheReady}

// Own: the browsers reach an Apache chemOrc doesn't run.
func (s ShibbolethSettings) Own() bool {
	return s.Apache == ShibbolethApacheOwn || s.Apache == ShibbolethApacheReady
}

// ReadShibbolethSettings are the stored settings.
func ReadShibbolethSettings() ShibbolethSettings {
	var s ShibbolethSettings
	if err := Conf.UnmarshalKey(ShibbolethWord, &s); err != nil {
		LogWarn(err, "Could not read the section %s of %s", ShibbolethWord, DefaultConfigFilepath)
	}
	return s
}

// SetShibbolethSettings puts the settings into the configuration in memory;
// the caller writes chem_orc.yml.
func SetShibbolethSettings(s ShibbolethSettings) {
	Conf.Set(ShibbolethWord, map[string]any{"apache": s.Apache, "elsewhere": s.Elsewhere, "idp_metadata": s.IdpMetadata, "idp_entity_id": s.IdpEntityID, "contact": s.Contact})
}

// BehindLocalApache: an Apache of the institution on this machine serves the
// instance at accessAddress, so its port is needed on loopback only. The ELN
// believes the headers of whoever reaches that port (ElnShibbolethCallbackPath).
func BehindLocalApache(accessAddress string) bool {
	s := ReadShibbolethSettings()
	return s.Own() && !s.Elsewhere && IsPublicHost(GetHost(accessAddress))
}
