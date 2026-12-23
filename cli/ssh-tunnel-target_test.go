package cli

import "testing"

func TestCheckSSHTargetRefusesSpacesAndControls(t *testing.T) {
	for _, c := range [][3]string{{"host name", "", ""}, {"host", "us er", ""}, {"host\n", "", ""}, {"host", "", "22 "}} {
		if checkSSHTarget(c[0], c[1], c[2]) == nil {
			t.Errorf("%q accepted", c)
		}
	}
	if err := checkSSHTarget("eln.example.org", "alice", "22"); err != nil {
		t.Error(err)
	}
}

// What would name another host or an option is refused; the usual spellings
// of a target are not.
func TestCheckSSHTargetForms(t *testing.T) {
	for _, host := range []string{"eln.example.org", "alice@eln.example.org", "192.0.2.10", "bob@192.0.2.10", "[2001:db8::1]", "carol@[2001:db8::1]", "2001:db8::1", "eln-1", "DOM\\\\alice@eln"} {
		if err := checkSSHTarget(host, "", ""); err != nil {
			t.Errorf("%q refused: %v", host, err)
		}
	}
	for _, host := range []string{"a@b@c", "host:2222", "user@host:path", "@host", "user@", "-oProxyCommand=x", "alice@-oProxyCommand=x", "-x@host", "ho/st", "host,other", "host;x", "host'x", "ho$(x)st", "[host]"} {
		if checkSSHTarget(host, "", "") == nil {
			t.Errorf("%q accepted", host)
		}
	}
	for _, user := range []string{"a@b", "a:b", "a/b", "a'b", "a;b"} {
		if checkSSHTarget("eln.example.org", user, "") == nil {
			t.Errorf("user %q accepted", user)
		}
	}
	if err := checkSSHTarget("eln.example.org", "alice.b-c_d", ""); err != nil {
		t.Error(err)
	}
}

func TestGuiConnectURLEscapesTheToken(t *testing.T) {
	if got := guiConnectURL(4000, "a b&c"); got != guiConnectAddress(4000)+"/?token=a+b%26c" {
		t.Error(got)
	}
}
