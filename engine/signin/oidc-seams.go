package signin

// SetOIDCSeamsForTest replaces the two outside calls of the OpenID Connect
// setup, for tests of other packages: the provider's description (nil keeps
// the real one) and the write into the ELN's setting (nil keeps the real
// one). The returned func puts the old ones back.
func SetOIDCSeamsForTest(fetch func(address string) (body []byte, status int, err error), write func(givenName string, block map[string]any, secret string) (bool, error)) func() {
	origFetch, origWrite := fetchOIDCDocument, writeELNOIDC
	if fetch != nil {
		fetchOIDCDocument = fetch
	}
	if write != nil {
		writeELNOIDC = write
	}
	return func() { fetchOIDCDocument, writeELNOIDC = origFetch, origWrite }
}
