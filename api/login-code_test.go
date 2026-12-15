package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// exchangeFor signs in with credential and returns the status and the
// session id of the answer.
func exchangeFor(app http.Handler, credential string) (int, string) {
	body, _ := json.Marshal(map[string]string{"token": credential})
	req := httptest.NewRequest("POST", "/api/auth/exchange", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "chemOrc")
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	var answer struct {
		Session string `json:"session"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &answer)
	return rec.Code, answer.Session
}

// The address a browser is started with is readable in the process list, so
// it holds a code that signs in once and soon ends, never the token. What
// the page gets for it is the session id.
func TestLoginCode(t *testing.T) {
	origToken, origIssued, origNow := APIToken, tokenIssuedAt, authNow
	t.Cleanup(func() {
		APIToken, tokenIssuedAt, authNow = origToken, origIssued, origNow
		resetAuthFailures("192.0.2.1")
	})
	setToken("acid-zoom-crane-jolt", false)
	app := NewServer()

	ask := func(authorization string) (int, string) {
		req := httptest.NewRequest("POST", LoginCodePath, nil)
		req.Header.Set("X-Requested-With", "chemOrc")
		if authorization != "" {
			req.Header.Set("Authorization", "Bearer "+authorization)
		}
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		var answer LoginCodeAnswer
		_ = json.Unmarshal(rec.Body.Bytes(), &answer)
		return rec.Code, answer.Code
	}
	if status, code := ask(""); status != http.StatusUnauthorized || code != "" {
		t.Fatalf("a code without the token: %d %q", status, code)
	}
	status, code := ask(APIToken)
	if status != http.StatusOK || len(code) < 32 || code == APIToken {
		t.Fatalf("status %d, code %q", status, code)
	}

	status, session := exchangeFor(app, code)
	if status != http.StatusOK || session == "" || session == APIToken || session == code {
		t.Fatalf("signing in with the code: %d, session %q", status, session)
	}
	if status, _ := exchangeFor(app, code); status != http.StatusUnauthorized {
		t.Errorf("the code signed in a second time: %d", status)
	}

	// the page goes on with the session id; the code is no credential of the API
	for credential, want := range map[string]int{session: http.StatusOK, code: http.StatusUnauthorized} {
		req := httptest.NewRequest("GET", "/api/instances", nil)
		req.Header.Set("Authorization", "Bearer "+credential)
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("GET with %q: %d, want %d", credential, rec.Code, want)
		}
	}

	late, err := NewLoginCode()
	if err != nil {
		t.Fatal(err)
	}
	authNow = func() time.Time { return time.Now().Add(LoginCodeTTL + time.Second) }
	if status, _ := exchangeFor(app, late); status != http.StatusUnauthorized {
		t.Errorf("an old code signed in: %d", status)
	}
}
