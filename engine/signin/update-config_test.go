package signin

import (
	"os"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// A registration that can't be written is not noted.
func TestShibbolethRegistrationThatCannotBeRecorded(t *testing.T) {
	shibFixture(t, shibOn, noSignIns, "")
	if err := os.WriteFile(core.Conf.ConfigFileUsed(), []byte("a: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	key := core.JoinKey(core.InstancesWord, "alpha", core.ShibbolethRegistrationKey)
	if err := SetShibbolethRegistration("alpha", core.ShibbolethSent); err == nil || core.Conf.IsSet(key) {
		t.Errorf("error %v, noted %v", err, core.Conf.Get(key))
	}
}
