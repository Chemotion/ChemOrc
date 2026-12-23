package proxy

import (
	"net/http"
	"net/url"
	"testing"
)

func TestIdpRedirectPolicy(t *testing.T) {
	hop := func(target string) *http.Request {
		u, err := url.Parse(target)
		if err != nil {
			t.Fatal(err)
		}
		return &http.Request{URL: u}
	}
	cases := []struct {
		from, to string
		ok       bool
	}{
		{"https://idp.example.org/m", "https://other.example.org/m", true},
		{"https://idp.example.org/m", "http://other.example.org/m", false},
		{"https://idp.example.org/m", "https://127.0.0.1/m", false},
		{"https://idp.example.org/m", "https://localhost:8080/m", false},
		{"https://idp.example.org/m", "https://169.254.169.254/latest", false},
		{"https://idp.example.org/m", "https://10.1.2.3/m", false},
		{"https://idp.example.org/m", "https://192.168.0.5/m", false},
		{"https://idp.example.org/m", "https://[::1]/m", false},
		{"https://idp.example.org/m", "https://[fe80::1]/m", false},
		{"https://idp.example.org/m", "https://8.8.8.8/m", true},
		{"http://localhost:8080/m", "http://127.0.0.1:9000/m", true},
	}
	for _, c := range cases {
		err := idpRedirectPolicy(hop(c.to), []*http.Request{hop(c.from)})
		if (err == nil) != c.ok {
			t.Errorf("%s -> %s: err = %v, want ok = %v", c.from, c.to, err, c.ok)
		}
	}
}
