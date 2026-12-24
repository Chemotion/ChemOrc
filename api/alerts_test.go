package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

func alertRequest(server http.Handler, method, path, body string) (int, string) {
	req, _ := http.NewRequest(method, "/api/system/alerts"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	server.ServeHTTP(rr, req)
	return rr.Code, rr.Body.String()
}

// The dashboard's alerts card: no answer holds a secret, and what cannot
// work is refused with the reason.
func TestAlertsAPI(t *testing.T) {
	defer apiTestSetup(t)()
	server := NewServer()
	if code, body := alertRequest(server, "GET", "", ""); code != http.StatusOK || !strings.Contains(body, `"mail":null`) {
		t.Fatalf("GET: %d %s", code, body)
	}
	if code, body := alertRequest(server, "POST", "/test", "{}"); code != http.StatusBadRequest || !strings.Contains(body, "no alerts are set up") {
		t.Errorf("test without settings: %d %s", code, body)
	}
	code, body := alertRequest(server, "POST", "/mail", `{"to":"a@example.org","from":"orc@example.org","host":"smtp.example.org","security":"starttls","username":"orc","password":"MAILfake01"}`)
	if code != http.StatusOK || !strings.Contains(body, `"hasPassword":true`) || !strings.Contains(body, `"port":587`) {
		t.Fatalf("mail: %d %s", code, body)
	}
	code, hook := alertRequest(server, "POST", "/webhook", `{"url":"https://chat.example.org/hooks/HOOKfake01"}`)
	if code != http.StatusOK || !strings.Contains(hook, `"webhookHost":"chat.example.org"`) {
		t.Fatalf("webhook: %d %s", code, hook)
	}
	if strings.Contains(body+hook, "fake01") {
		t.Errorf("a secret in the answers: %s %s", body, hook)
	}
	if code, body := alertRequest(server, "POST", "/mail", `{"to":"nobody","from":"orc@example.org","host":"smtp.example.org"}`); code != http.StatusBadRequest || !strings.Contains(body, "not an e-mail address") {
		t.Errorf("bad recipient: %d %s", code, body)
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)
	if code, body := alertRequest(server, "POST", "/test", "{}"); code != http.StatusBadRequest || !strings.Contains(body, "air-gapped") {
		t.Errorf("test air-gapped: %d %s", code, body)
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), false)
	for _, way := range []string{"mail", "webhook"} {
		if code, body := alertRequest(server, "POST", "/remove", `{"way":"`+way+`"}`); code != http.StatusOK {
			t.Errorf("remove %s: %d %s", way, code, body)
		}
	}
	if code, _ := alertRequest(server, "POST", "/remove", `{"way":"pigeon"}`); code != http.StatusBadRequest {
		t.Errorf("remove an unknown way: %d", code)
	}
}
