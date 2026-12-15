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

func TestGuiConnectURLEscapesTheToken(t *testing.T) {
	if got := guiConnectURL(4000, "a b&c"); got != guiConnectAddress(4000)+"/?token=a+b%26c" {
		t.Error(got)
	}
}
