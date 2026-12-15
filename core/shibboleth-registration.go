package core

// ShibbolethRegistration is how far the registration of an instance at the
// IdP is: State is ShibbolethSent or ShibbolethConfirmed, Since the day it
// became that, and As what was registered (entity ID, address for the answers
// and IdP): another address or IdP needs a registration of its own.
type ShibbolethRegistration struct {
	State string `mapstructure:"state" json:"state"`
	Since string `mapstructure:"since" json:"since"`
	As    string `mapstructure:"as" json:"-"`
}

// The states of a registration; "" is none.
const (
	ShibbolethSent      = "sent"
	ShibbolethConfirmed = "confirmed"
)

// ShibbolethRegistrationKey is the key of the registration in an instance's
// section of chem_orc.yml.
const ShibbolethRegistrationKey = "shibboleth_registration"

// SetShibbolethRegistration records the registration of givenName, none with
// an empty state; the caller writes the configuration.
func SetShibbolethRegistration(givenName string, r ShibbolethRegistration) {
	key := JoinKey(InstancesWord, givenName, ShibbolethRegistrationKey)
	if r.State == "" {
		if Conf.IsSet(key) {
			_ = Conf.Replace(key, nil) // a map of maps: can't fail
		}
		return
	}
	Conf.Set(key, map[string]any{"state": r.State, "since": r.Since, "as": r.As})
}
