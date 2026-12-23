package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

const (
	keyTestJane = `{"id":1,"email":"jane@example.org","abbr":"JD","name":"Jane Doe"}`
	keyTestJohn = `{"id":2,"email":"john@example.org","abbr":"jd","name":"John Doe"}`
)

// keyTestRails answers every user script with the finder's found list and
// the result the script asks for.
func keyTestRails(found string) *dockerLog {
	return recordDocker(func(args string) ([]byte, bool) {
		if !strings.Contains(args, "unless found.size == 1") {
			return nil, false
		}
		switch {
		case !strings.HasPrefix(found, "[") || found == "[]" || strings.Contains(found, "},{"):
			return []byte(`{"found":` + found + `}`), true
		case strings.Contains(args, "user.destroy"):
			return []byte(`{"found":` + found + `,"result":"@deleted"}`), true
		case strings.Contains(args, "user.update"):
			return []byte(`{"found":` + found + `,"result":"true"}`), true
		}
		return []byte(`{"found":` + found + `,"details":{"firstname":"Jane","lastname":"Doe","type":"Person"}}`), true
	})
}

func (d *dockerLog) railsCalls() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := 0
	for _, c := range d.calls {
		if strings.Contains(c, "rails runner") {
			n++
		}
	}
	return n
}

// An existing user is addressed by email address or abbreviation in the same
// path position; describe, update and delete find the user once and act on
// the address that was found.
func TestUserRoutesTakeAnAbbreviation(t *testing.T) {
	defer apiTestSetup(t)()
	apiTestRunningState = true
	log := keyTestRails("[" + keyTestJane + "]")

	rec := doRequest(t, "GET", "/api/instances/testinst/users/JD", "")
	var details map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &details); err != nil || rec.Code != http.StatusOK || details["email"] != "jane@example.org" || details["abbreviation"] != "JD" || details["fullname"] != "Jane Doe" {
		t.Fatalf("describe by abbreviation: %d %s", rec.Code, rec.Body.String())
	}

	rec = doRequest(t, "PUT", "/api/instances/testinst/users/jd", `{"abbreviation":"JX"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("update by abbreviation: %d %s", rec.Code, rec.Body.String())
	}
	log.mu.Lock()
	stdin := strings.Join(log.stdin, "\n")
	log.mu.Unlock()
	// found by the typed abbreviation, changed by the address that was found
	if !strings.Contains(stdin, `{"user":"jd"}`) || !strings.Contains(stdin, `"user":"jane@example.org"`) || !strings.Contains(stdin, `"name_abbreviation":"JX"`) {
		t.Errorf("update did not find by the key and change by the address: %s", stdin)
	}

	rec = doRequest(t, "DELETE", "/api/instances/testinst/users/JD", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "deleted") {
		t.Fatalf("delete by abbreviation: %d %s", rec.Code, rec.Body.String())
	}
	log.mu.Lock()
	last := log.stdin[len(log.stdin)-1]
	log.mu.Unlock()
	if !strings.Contains(last, `"user":"jane@example.org"`) {
		t.Errorf("the delete did not go by the address found: %s", last)
	}
	// an email address still works as before
	if rec := doRequest(t, "GET", "/api/instances/testinst/users/jane@example.org", ""); rec.Code != http.StatusOK {
		t.Errorf("describe by address: %d %s", rec.Code, rec.Body.String())
	}
}

// No match is 404 naming the key; several are 409 with the matches and
// nothing is changed.
func TestUserRoutesRefuseNoneAndSeveral(t *testing.T) {
	cases := []struct {
		found  string
		status int
	}{{"[]", http.StatusNotFound}, {"[" + keyTestJane + "," + keyTestJohn + "]", http.StatusConflict}}
	for _, tc := range cases {
		for _, r := range []struct{ method, path, body string }{
			{"GET", "/api/instances/testinst/users/jd", ""},
			{"PUT", "/api/instances/testinst/users/jd", `{"firstname":"A"}`},
			{"POST", "/api/instances/testinst/users/jd/unlock", ""},
			{"POST", "/api/instances/testinst/users/jd/reset-2fa", ""},
			{"DELETE", "/api/instances/testinst/users/jd", ""},
		} {
			restore := apiTestSetup(t)
			apiTestRunningState = true
			log := keyTestRails(tc.found)
			rec := doRequest(t, r.method, r.path, r.body)
			if rec.Code != tc.status || !strings.Contains(rec.Body.String(), `\"jd\"`) {
				t.Errorf("%s %s with %s: %d %s, want %d naming the key", r.method, r.path, tc.found, rec.Code, rec.Body.String(), tc.status)
			}
			if tc.status == http.StatusConflict {
				var out struct {
					Matches []struct{ Email, Abbr, Name string }
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Matches) != 2 || out.Matches[0].Email != "jane@example.org" || out.Matches[1].Abbr != "jd" {
					t.Errorf("the 409 does not list the matches: %s", rec.Body.String())
				}
			}
			if n := log.railsCalls(); n != 1 {
				t.Errorf("%s %s: %d Rails calls, want only the lookup", r.method, r.path, n)
			}
			restore()
		}
	}
}

// A change the ELN refuses is the request's fault, not a server failure; a
// taken address is a conflict; an address with spaces around it is trimmed.
func TestUpdateUserMapsTheELNsRefusals(t *testing.T) {
	defer apiTestSetup(t)()
	apiTestRunningState = true
	refusal := ""
	var stdin []string
	log := recordDocker(func(args string) ([]byte, bool) {
		if !strings.Contains(args, "unless found.size == 1") {
			return nil, false
		}
		return []byte(`{"found":[` + keyTestJane + `],"result":"` + refusal + `"}`), true
	})
	for _, c := range []struct {
		refusal string
		code    int
	}{
		{"ERROR: Email has already been taken", http.StatusConflict},
		{"ERROR: Password is too short", http.StatusBadRequest},
	} {
		refusal = c.refusal
		rec := doRequest(t, "PUT", "/api/instances/testinst/users/jd", `{"newEmail":"  new@example.org "}`)
		if rec.Code != c.code {
			t.Errorf("%q: %d %s, want %d", c.refusal, rec.Code, rec.Body.String(), c.code)
		}
	}
	log.mu.Lock()
	stdin = append(stdin, log.stdin...)
	log.mu.Unlock()
	if !strings.Contains(strings.Join(stdin, "\n"), `"email":"new@example.org"`) {
		t.Errorf("the address was not trimmed: %v", stdin)
	}
}
