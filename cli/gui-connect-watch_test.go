package cli

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestWatchRemoteGUI(t *testing.T) {
	type answer struct {
		status int
		err    error
	}
	down := answer{err: errors.New("connection refused")}
	for _, c := range []struct {
		name    string
		answers []answer // the last one repeats
		limit   time.Duration
		want    string // in the error; "" is a connection that was up and ended
	}{
		{"wrong token", []answer{{status: http.StatusUnauthorized}}, time.Hour, "refused the token"},
		{"not allowed", []answer{down, {status: http.StatusForbidden}}, time.Hour, "refused the token"},
		{"never reached", []answer{down}, 5 * time.Millisecond, "connection refused"},
		{"another program answers", []answer{{status: http.StatusNotFound}}, 5 * time.Millisecond, "HTTP status 404"},
		{"late, then shut down", []answer{down, {status: 503}, {status: 200}, {status: 401}}, time.Hour, ""},
		{"lost", []answer{{status: 200}, down}, time.Hour, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			i := 0
			err := watchRemoteGUI(make(chan struct{}), func() (int, error) {
				a := c.answers[min(i, len(c.answers)-1)]
				i++
				return a.status, a.err
			}, time.Millisecond, c.limit, nil)
			if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
				t.Errorf("err = %v, want %q", err, c.want)
			}
		})
	}
	done := make(chan struct{})
	close(done)
	if err := watchRemoteGUI(done, func() (int, error) { return 0, down.err }, time.Millisecond, time.Hour, nil); err != nil {
		t.Errorf("the user left: %v", err)
	}
}
