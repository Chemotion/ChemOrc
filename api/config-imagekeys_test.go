package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/engine/config"
)

// The editor learns from the API which keys the image's own file has: only
// those can be reset; the rest can only be cleared.
func TestImageKeysAPI(t *testing.T) {
	defer apiTestSetup(t)()
	orig := config.ImageFileReader
	t.Cleanup(func() { config.ImageFileReader = orig })
	config.ImageFileReader = func(_, name string) (string, bool, error) {
		return "shared:\n  :chemspectra:\n    :url: http://spectra/\n", true, nil
	}

	rec := doRequest(t, "GET", "/api/instances/testinst/config/spectra/image-keys", "")
	var got struct{ Keys []string }
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK ||
		len(got.Keys) != 1 || got.Keys[0] != "chemspectra.url" {
		t.Fatalf("image-keys: %d %s (%v)", rec.Code, rec.Body, err)
	}
	if rec := doRequest(t, "GET", "/api/instances/testinst/config/nosuchkind/image-keys", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("an unknown kind: %d %s", rec.Code, rec.Body)
	}
	if rec := doRequest(t, "GET", "/api/instances/nosuch/config/spectra/image-keys", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("an unknown instance: %d %s", rec.Code, rec.Body)
	}
}

const converterImageFile = "shared:\n  :url: http://converter:4000/\n  :ext:\n    - .aif\n    - .csv\nproduction:\n  :ext:\n    - .aif\n"

func stubConverterImage(t *testing.T) {
	t.Helper()
	orig := config.ImageFileReader
	t.Cleanup(func() { config.ImageFileReader = orig })
	config.ImageFileReader = func(_, name string) (string, bool, error) {
		return converterImageFile, name == "config/converter.yml", nil
	}
}

// The image's keys come per section too, so the editor can tell Reset from
// Clear in each section.
func TestImageKeysPerSectionAPI(t *testing.T) {
	defer apiTestSetup(t)()
	stubConverterImage(t)
	rec := doRequest(t, "GET", "/api/instances/testinst/config/converter/image-keys", "")
	var got struct{ Keys, Shared, Production []string }
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("image-keys: %d %s (%v)", rec.Code, rec.Body, err)
	}
	if strings.Join(got.Keys, ",") != "ext,url" || strings.Join(got.Shared, ",") != "ext,url" || strings.Join(got.Production, ",") != "ext" {
		t.Errorf("keys = %+v", got)
	}
}

// The sections route shows both sections; a bad kind or .env is a 400; a
// section in POST and DELETE is applied, a bad one is a 400.
func TestConfigSectionsAPI(t *testing.T) {
	defer apiTestSetup(t)()
	stubConverterImage(t)
	base := "/api/instances/testinst/config/converter"

	rec := doRequest(t, "GET", base+"/sections", "")
	var secs struct {
		Shared     map[string]any `json:"shared"`
		Production map[string]any `json:"production"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &secs); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("sections: %d %s (%v)", rec.Code, rec.Body, err)
	}
	if secs.Shared["url"] != "http://converter:4000/" || len(secs.Production["ext"].([]any)) != 1 {
		t.Errorf("sections = %+v", secs)
	}
	if !strings.Contains(rec.Body.String(), `"production"`) || strings.Contains(rec.Body.String(), `"effective"`) {
		t.Errorf("body = %s", rec.Body)
	}
	for _, p := range []string{"/api/instances/testinst/config/env/sections", "/api/instances/testinst/config/nosuchkind/sections", "/api/instances/nosuch/config/converter/sections"} {
		if rec := doRequest(t, "GET", p, ""); rec.Code != http.StatusBadRequest {
			t.Errorf("GET %s: %d %s, want 400", p, rec.Code, rec.Body)
		}
	}

	if rec := doRequest(t, "POST", base, `{"key":"ext","value":["x","y"],"section":"shared"}`); rec.Code != http.StatusOK {
		t.Fatalf("POST with a section: %d %s", rec.Code, rec.Body)
	}
	rec = doRequest(t, "GET", base+"/sections", "")
	_ = json.Unmarshal(rec.Body.Bytes(), &secs)
	if len(secs.Shared["ext"].([]any)) != 2 || len(secs.Production["ext"].([]any)) != 1 {
		t.Errorf("after the set: %+v", secs)
	}
	if rec := doRequest(t, "POST", base, `{"key":"ext","value":"x","section":"test"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("POST with a bad section: %d %s", rec.Code, rec.Body)
	}
	if rec := doRequest(t, "POST", "/api/instances/testinst/config/env", `{"key":"A","value":"1","section":"shared"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("POST .env with a section: %d %s", rec.Code, rec.Body)
	}
	if rec := doRequest(t, "DELETE", base+"?key=ext&section=nope", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("DELETE with a bad section: %d %s", rec.Code, rec.Body)
	}
	if rec := doRequest(t, "DELETE", base+"?key=ext&section=shared", ""); rec.Code != http.StatusOK {
		t.Fatalf("DELETE with a section: %d %s", rec.Code, rec.Body)
	}
	rec = doRequest(t, "GET", base+"/sections", "")
	_ = json.Unmarshal(rec.Body.Bytes(), &secs)
	if len(secs.Shared["ext"].([]any)) != 2 || secs.Shared["ext"].([]any)[0] != ".aif" {
		t.Errorf("shared ext not back to the image's: %+v", secs.Shared)
	}
}
