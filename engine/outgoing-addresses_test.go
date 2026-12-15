package engine

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// stubAddresses stands in for the containers and the network: the exec of
// compose answers per service, the probe per host.
func stubAddresses(t *testing.T, perService func(service string, hosts []string) (string, error), probe func(string) (int, error)) (execs *[]string) {
	t.Helper()
	coretest.ConfigBaselineFixture(t)
	origExec, origDir, origProbe := core.ExecCommand, core.ExecCommandDir, AddressProbe
	t.Cleanup(func() { core.ExecCommand, core.ExecCommandDir, AddressProbe = origExec, origDir, origProbe })
	core.ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
		return []byte("eln\tUp 3 hours alpha-a1b2c3-eln-1\n"), nil
	}
	var mu sync.Mutex
	calls := []string{}
	execs = &calls
	core.ExecCommandDir = func(_ string, _ io.Reader, _ string, args ...string) ([]byte, error) {
		line := strings.Join(args, " ")
		if strings.Contains(line, "ps --status running") {
			return []byte("eln\nworker\nspectra\n"), nil
		}
		mu.Lock()
		calls = append(calls, line)
		mu.Unlock()
		// compose exec -T SERVICE sh -c SCRIPT sh HOSTS...
		return outputOr(perService(args[3], args[8:]))
	}
	if probe != nil {
		AddressProbe = probe
	}
	return execs
}

func outputOr(out string, err error) ([]byte, error) { return []byte(out), err }

// curlLines is what the script prints when every host answers with code.
func curlLines(hosts []string, rc, code string) string {
	var b strings.Builder
	for _, h := range hosts {
		b.WriteString(h + " " + rc + " " + code + "\n")
	}
	return b.String()
}

func rowOf(rows []AddressRow, host string) AddressRow {
	for _, r := range rows {
		if r.Host == host {
			return r
		}
	}
	return AddressRow{}
}

func TestOutgoingAddressesTestPerContainer(t *testing.T) {
	execs := stubAddresses(t, func(service string, hosts []string) (string, error) {
		switch service {
		case "eln":
			out := curlLines(hosts, "0", "404")
			out = strings.Replace(out, "rest.uniprot.org 0 404", "rest.uniprot.org 60 000", 1)
			out = strings.Replace(out, "orcid.org 0 404", "orcid.org 28 000 0.000000", 1)
			out = strings.Replace(out, "www.sigmaaldrich.com 0 404", "www.sigmaaldrich.com 92 000 0.041", 1)
			out = strings.Replace(out, "www.fishersci.com 0 404", "www.fishersci.com 60 000 0.041", 1)
			return out, nil
		default:
			return curlLines(hosts, "0", "200"), nil
		}
	}, func(host string) (int, error) {
		if host == "github.com" {
			return 0, &net.DNSError{Err: "no such host", Name: host}
		}
		return 403, nil
	})
	rows, err := TestOutgoingAddresses("alpha")
	if err != nil {
		t.Fatal(err)
	}
	if len(*execs) != 2 {
		t.Fatalf("want one exec per container, got %d: %v", len(*execs), *execs)
	}
	for _, e := range *execs {
		if strings.Count(e, "sh -c") != 1 || !strings.Contains(e, " sh pubchem.ncbi.nlm.nih.gov") && !strings.Contains(e, " sh nmrshiftdb.nmr.uni-koeln.de") {
			t.Errorf("hosts are not positional arguments after the script: %s", e)
		}
	}
	for host, want := range map[string]string{
		"pubchem.ncbi.nlm.nih.gov":            core.AddressReachable, // 404 is an answer
		"rest.uniprot.org":                    core.AddressCertificate,
		"orcid.org":                           core.AddressBlocked,
		"www.sigmaaldrich.com":                core.AddressReachable, // connected, no answer
		"www.fishersci.com":                   core.AddressCertificate,
		"nmrshiftdb.nmr.uni-koeln.de":         core.AddressReachable,
		"service.tib.eu":                      core.AddressBrowser,
		"api.github.com":                      core.AddressReachable,
		"github.com":                          core.AddressBlocked,
		"registry-1.docker.io":                core.AddressReachable,
		"nmr-prediction.service.zakodium.com": core.AddressBrowser,
	} {
		if got := rowOf(rows, host).Status; got != want {
			t.Errorf("%s: %q, want %q", host, got, want)
		}
	}
	if r := rowOf(rows, "rest.uniprot.org"); !strings.Contains(r.Text, "refuse such a connection") {
		t.Errorf("certificate text: %q", r.Text)
	}
	if r := rowOf(rows, "github.com"); r.Text != "name not found" || r.From != "this machine" {
		t.Errorf("github: %+v", r)
	}
	if r := rowOf(rows, "nmrshiftdb.nmr.uni-koeln.de"); r.From != "the spectra container" {
		t.Errorf("spectra from %q", r.From)
	}
	if r := rowOf(rows, "service.tib.eu"); !strings.Contains(r.Text, "open https://service.tib.eu in a user's browser") {
		t.Errorf("browser: %q", r.Text)
	}
	if r := rowOf(rows, "pubchem.ncbi.nlm.nih.gov"); !strings.HasSuffix(AddressSummary(rows), "not tested") || r.From != "the ELN's container" {
		t.Errorf("summary %q from %q", AddressSummary(rows), r.From)
	}
}

func TestOutgoingAddressesTestSpectraFallsBackToTheELN(t *testing.T) {
	stubAddresses(t, func(service string, hosts []string) (string, error) {
		if service == "spectra" {
			return "NOTOOL\n", nil
		}
		return curlLines(hosts, "0", "200"), nil
	}, func(string) (int, error) { return 200, nil })
	rows, err := TestOutgoingAddresses("alpha")
	if err != nil {
		t.Fatal(err)
	}
	r := rowOf(rows, "nmrshiftdb.nmr.uni-koeln.de")
	if r.Status != core.AddressReachable || !strings.Contains(r.From, "ELN's container") || !strings.Contains(r.From, "spectra") {
		t.Errorf("fallback: %+v", r)
	}
}

func TestOutgoingAddressesTestInstanceOff(t *testing.T) {
	execs := stubAddresses(t, nil, func(string) (int, error) { return 200, nil })
	core.ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) { return []byte("eln\tExited (0)\n"), nil }
	rows, err := TestOutgoingAddresses("alpha")
	if err != nil {
		t.Fatal(err)
	}
	if r := rowOf(rows, "pubchem.ncbi.nlm.nih.gov"); r.Status != core.AddressNotTested || r.Text != "turn the instance on to test" {
		t.Errorf("eln row: %+v", r)
	}
	if r := rowOf(rows, "api.github.com"); r.Status != core.AddressReachable {
		t.Errorf("chemOrc's rows don't need the instance: %+v", r)
	}
	if len(*execs) != 0 {
		t.Errorf("nothing runs in an instance that is off: %v", *execs)
	}
}

func TestOutgoingAddressesTestAirgappedAndDryRun(t *testing.T) {
	probed := 0
	execs := stubAddresses(t, nil, func(string) (int, error) { probed++; return 200, nil })
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)
	if _, err := TestOutgoingAddresses("alpha"); !errors.Is(err, ErrAddressTestAirgapped) {
		t.Errorf("air-gapped: %v", err)
	}
	rows := OutgoingAddresses()
	if r := rowOf(rows, "github.com"); r.Off == "" {
		t.Error("github is off when air-gapped")
	}
	if r := rowOf(rows, "pubchem.ncbi.nlm.nih.gov"); r.Off != "" {
		t.Error("the ELN's addresses are the ELN's business")
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), false)
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	t.Cleanup(func() { core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), false) })
	if _, err := TestOutgoingAddresses("alpha"); err != nil {
		t.Errorf("dry run: %v", err)
	}
	if probed != 0 || len(*execs) != 0 {
		t.Errorf("contacted something: %d probes, %v", probed, *execs)
	}
	if _, err := TestOutgoingAddresses("ghost"); err == nil {
		t.Error("an unknown instance is an error")
	}
}

func TestClassifyGoAnswer(t *testing.T) {
	for _, c := range []struct {
		code   int
		err    error
		status string
		text   string
	}{
		{404, nil, core.AddressReachable, "HTTP 404"},
		{0, &net.DNSError{Err: "no such host"}, core.AddressBlocked, "name not found"},
		{0, syscall.ECONNREFUSED, core.AddressBlocked, "refused"},
		{0, context.DeadlineExceeded, core.AddressBlocked, "timed out"},
		{0, errors.New("x509: certificate signed by unknown authority"), core.AddressBlocked, "no answer"},
	} {
		status, text := classifyGoAnswer(c.code, c.err)
		if status != c.status || !strings.Contains(text, c.text) {
			t.Errorf("%v: %s %q", c.err, status, text)
		}
	}
}

func TestTelemetryRowOnlyWhenAReceiverIsSet(t *testing.T) {
	coretest.ConfigBaselineFixture(t)
	t.Setenv(core.TelemetryURLEnv, "https://receiver.example.org:8443/")
	r := rowOf(OutgoingAddresses(), "receiver.example.org")
	if r.Port != 8443 || r.Off == "" || r.Target() != "receiver.example.org:8443" {
		t.Errorf("receiver row: %+v", r)
	}
	t.Setenv(core.TelemetryURLEnv, "")
	if r := rowOf(OutgoingAddresses(), "receiver.example.org"); r.Host != "" {
		t.Error("no receiver, no row")
	}
}

// The hosts that chemOrc names in constants are the table's.
func TestOutgoingAddressesAgreeWithTheConstants(t *testing.T) {
	have := map[string]bool{}
	for _, a := range core.OutgoingAddresses {
		have[a.Host] = true
	}
	for _, u := range []string{core.GitHubAPIURL, core.PatchFeedRawURL, core.RepositoryGH, core.ChemCLIComposeURLPrefix, core.LatestReleaseComposeURL} {
		host := strings.TrimPrefix(u, "https://")
		host = strings.SplitN(host, "/", 2)[0]
		if !have[host] {
			t.Errorf("%s is not in the table", host)
		}
	}
	for _, a := range core.OutgoingAddresses {
		if a.Who == core.AddressWhoBrowser && !strings.Contains(core.ProxyContentSecurityPolicy, a.Host) {
			t.Errorf("%s is a browser address that the content security policy does not allow", a.Host)
		}
	}
}

// A connection refused for its certificate does not count as made.
func TestAddressProbeCertificateIsNotAConnection(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }))
	defer srv.Close()
	code, err := AddressProbe(strings.TrimPrefix(srv.URL, "https://"))
	if status, _ := classifyGoAnswer(code, err); status != core.AddressCertificate {
		t.Errorf("an untrusted certificate: %q (%d, %v)", status, code, err)
	}
}
