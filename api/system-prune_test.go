package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// A prune that names the resources the user saw removes only those of them
// that are still stale, and says how many it left out; without a list it
// removes everything stale.
func TestPruneStaleResourcesOnlyWhatWasShown(t *testing.T) {
	defer apiTestSetup(t)()
	const mine = "this-installation"
	core.Conf.Set(core.JoinKey(core.InstallationWord, "previous_ids"), []string{mine})
	log := recordDocker(func(args string) ([]byte, bool) {
		if strings.HasPrefix(args, "ps -a --filter label=net.chemotion.orc.project") {
			return []byte("c1\tgone-eln-1\tgone-111\t" + mine + "\nc2\tgone2-eln-1\tgone2-222\t" + mine + "\n"), true
		}
		if strings.HasPrefix(args, "ps -a") || strings.HasPrefix(args, "volume ls") || strings.HasPrefix(args, "network ls") {
			return []byte(""), true
		}
		return nil, false
	})

	// c1 was shown and is still stale; c3 was shown but is no longer stale;
	// c2 became stale after the list was shown
	rec := doRequest(t, "POST", "/api/system/cleanup/prune", `{"ids":["c1","c3"]}`)
	var out struct {
		Status, Message string
		Removed, Left   int
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("prune: %d %s", rec.Code, rec.Body)
	}
	if out.Removed != 1 || out.Left != 1 || !strings.Contains(out.Message, "1 left out") {
		t.Errorf("answer %+v, want 1 removed and 1 left out", out)
	}
	if !log.has("exec: rm -f c1") || log.has("rm -f c2") || log.has("rm -f c3") {
		t.Errorf("removed the wrong ones: %v", log.calls)
	}

	if rec := doRequest(t, "POST", "/api/system/cleanup/prune", `{`); rec.Code != http.StatusBadRequest {
		t.Errorf("an unreadable body: %d, want 400", rec.Code)
	}

	// no list: everything stale, as before
	if rec := doRequest(t, "POST", "/api/system/cleanup/prune", ""); rec.Code != http.StatusOK || !log.has("exec: rm -f c2") {
		t.Errorf("without ids: %d %s %v", rec.Code, rec.Body, log.calls)
	}
}
