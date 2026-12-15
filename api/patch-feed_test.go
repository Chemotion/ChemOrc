package api

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/patchfeed"
)

// apiFeedFolder writes a copy of a feed: CP-2026-0002 (high) requires
// CP-2026-0001 (bugfix).
func apiFeedFolder(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	idx := &patchfeed.Index{Schema: 1, Generated: time.Date(2026, 12, 8, 13, 0, 0, 0, time.UTC)}
	for i, sev := range []string{"bugfix", "high"} {
		id := fmt.Sprintf("CP-2026-000%d", i+1)
		content := []byte(fmt.Sprintf("From 0123456789abcdef0123456789abcdef01234567 Mon Sep 17 00:00:00 2001\nSubject: [PATCH] %s v1: Fix %d\n\n---\ndiff --git a/a b/a\n", id, i))
		e := patchfeed.Entry{ID: id, Version: 1, PatchSchema: 1, Subject: fmt.Sprintf("Fix %d", i), File: patchfeed.FileName(id, 1),
			SHA256: patchfeed.SHA256(content), AppliesTo: ">=4.0.0", Severity: sev, Scope: "global", RequiresRestart: true}
		if i == 1 {
			e.Requires = []patchfeed.Requirement{{ID: "CP-2026-0001", Version: 1}}
		}
		idx.Patches = append(idx.Patches, e)
		if err := os.MkdirAll(filepath.Join(dir, id), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, id, "v1.patch"), content, 0644); err != nil {
			t.Fatal(err)
		}
	}
	out, err := idx.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.yml"), out, 0644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// The available list and the add-from-feed action: a missing requirement
// comes back as 409 with confirm and the plan; sent again with
// withRequires, both patches are applied in order.
func TestPatchAPIFeed(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "image"), "complat/chemotion:eln-4.0.2")
	calls := apiPatchStub(t, "", map[string]string{"list": "[patch] no patches: /chemotion/app is the v4.0.2 release tree.\n", "add": "[patch] applied\n"}, nil)
	server := NewServer()
	from := apiFeedFolder(t)

	code, out := patchRequest(t, server, "GET", "/api/instances/testinst/patches/available?from="+from, nil)
	if code != http.StatusOK {
		t.Fatalf("available: %d %v", code, out)
	}
	if lines, _ := out["lines"].([]any); len(lines) != 2 {
		t.Errorf("lines = %v", out["lines"])
	}

	code, out = patchRequest(t, server, "POST", "/api/instances/testinst/patches/feed", map[string]any{"id": "CP-2026-0002", "from": from})
	if code != http.StatusConflict || out["confirm"] == nil || out["plan"] == nil {
		t.Fatalf("without withRequires: %d %v", code, out)
	}
	for _, c := range *calls {
		if strings.Contains(c, "patch add") {
			t.Fatalf("applied without agreement: %v", *calls)
		}
	}

	code, out = patchRequest(t, server, "POST", "/api/instances/testinst/patches/feed", map[string]any{"id": "CP-2026-0002", "from": from, "withRequires": true})
	if code != http.StatusOK {
		t.Fatalf("with withRequires: %d %v", code, out)
	}
	var adds []string
	for _, c := range *calls {
		if strings.Contains(c, "patch add") {
			adds = append(adds, c)
		}
	}
	if len(adds) != 2 || !strings.HasSuffix(adds[0], "CP-2026-0001-v1.patch") || !strings.HasSuffix(adds[1], "CP-2026-0002-v1.patch") {
		t.Errorf("adds = %v", adds)
	}
}
