package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAddressCheckSaysWhyAnAddressIsRefused(t *testing.T) {
	defer apiTestSetup(t)()
	for _, tc := range []struct {
		address string
		ok      bool
	}{
		{"https://eln.example.org", true},
		{"", false},
		{"eln example.org", false},
	} {
		body, _ := json.Marshal(map[string]string{"address": tc.address})
		req := httptest.NewRequest("POST", "/api/system/address-check", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		NewServer().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%q: status %d, want 200: %s", tc.address, rec.Code, rec.Body.String())
		}
		var got struct {
			OK     bool   `json:"ok"`
			Reason string `json:"reason"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.OK != tc.ok || (!got.OK && got.Reason == "") {
			t.Errorf("%q: got %+v, want ok=%v with a reason when refused", tc.address, got, tc.ok)
		}
	}
}

// Typing in an address field must not wait for, or block, an operation that is running.
func TestAddressCheckAnswersWhileAnOperationRuns(t *testing.T) {
	defer apiTestSetup(t)()
	release, ok := beginTitledOperation("POST /api/test/holding", "Holding")
	if !ok {
		t.Fatal("no operation should be running yet")
	}
	defer release()
	req := httptest.NewRequest("POST", "/api/system/address-check", strings.NewReader(`{"address":"https://eln.example.org"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	NewServer().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d during an operation, want 200: %s", rec.Code, rec.Body.String())
	}
}
