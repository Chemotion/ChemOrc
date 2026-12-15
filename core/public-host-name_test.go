package core

import "testing"

func TestPublicHostNameProblem(t *testing.T) {
	for _, host := range []string{"eln.chem.example.org", "ELN.Example.org", "example.org", "eln.example.org."} {
		if p := PublicHostNameProblem(host); p != "" {
			t.Errorf("%s: %q, want a public host name", host, p)
		}
	}
	for _, host := range []string{"", "localhost", "127.0.0.1", "10.0.0.5", "[2001:db8::1]", "2001:db8::1", "eln", "eln.local", "server.lan", "-eln.example.org", "eln..org", "eln_1.example.org"} {
		if PublicHostNameProblem(host) == "" {
			t.Errorf("%q passes for a public host name", host)
		}
	}
}
