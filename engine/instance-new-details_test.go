package engine

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/engine/compose"
)

// Whatever prints the details of a new instance, the keys stay out of it.
func TestNewInstancePrintsNoKeys(t *testing.T) {
	details := &NewInstance{GivenName: "gamma", Keys: compose.InstanceKeys{SecretKeyBase: "s3cret", OTPSecretKey: "s3cret", ConverterSecret: "s3cret"}}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x"} {
		for _, v := range []any{details, *details, details.orcInput(), details.Keys, &details.Keys} {
			if text := fmt.Sprintf(verb, v); strings.Contains(text, "s3cret") || strings.Contains(text, "733363726574") {
				t.Errorf("%s of a %T prints a key: %s", verb, v, text)
			}
		}
	}
}
