package proxy

import (
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// Settings of the sign-in that can't be written are not kept in memory: the
// next write of anything would store them.
func TestShibbolethChangesThatCannotBeRecordedStay(t *testing.T) {
	ownApacheFixture(t, core.ShibbolethSettings{Apache: core.ShibbolethApacheOwn})
	core.Conf.SetConfigFile(core.WorkPath("missing-folder", core.DefaultConfigFilepath))
	if err := SetInstanceShibbolethAppID("main", "other"); err == nil || core.Conf.IsSet("instances.main.shibboleth_app_id") {
		t.Errorf("application ID: error %v, set %q", err, core.Conf.GetString("instances.main.shibboleth_app_id"))
	}
	if err := leaveOwnApache(); err == nil || core.ReadShibbolethSettings().Apache != core.ShibbolethApacheOwn {
		t.Errorf("own Apache: error %v, now %q", err, core.ReadShibbolethSettings().Apache)
	}
}
