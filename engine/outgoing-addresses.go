package engine

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptrace"
	neturl "net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// AddressRow is one internet address of core.OutgoingAddresses, with
// what this installation does with it. Off is the reason why it never
// contacts the address ("" if it may). After a test Status, Text and From
// say what was found, and where from.
type AddressRow struct {
	core.OutgoingAddress
	Off    string `json:"off,omitempty"`
	Status string `json:"status,omitempty"`
	Text   string `json:"text,omitempty"`
	From   string `json:"from,omitempty"`
}

// Target is the host as it goes into an address: with its port if not 443.
func (r AddressRow) Target() string {
	if r.Port != 0 && r.Port != 443 {
		return r.Host + ":" + strconv.Itoa(r.Port)
	}
	return r.Host
}

// ErrAddressTestAirgapped is the refusal to test the addresses of an
// air-gapped installation.
var ErrAddressTestAirgapped = errors.New("this installation is air-gapped: it contacts no internet address, so nothing is tested")

// AddressProbe asks one address with a plain GET and returns the HTTP status,
// 0 if the encrypted connection was made but no answer came;
// a seam, so that tests contact nothing. The proxy settings of the
// environment apply.
var AddressProbe = func(target string) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), core.AddressTestSeconds*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+target+"/", nil)
	if err != nil {
		return 0, err
	}
	var connected atomic.Bool
	req = req.WithContext(httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		TLSHandshakeDone: func(_ tls.ConnectionState, err error) { connected.Store(err == nil) },
	}))
	client := core.NetClient()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil && connected.Load() {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	_ = resp.Body.Close()
	return resp.StatusCode, nil
}

// OutgoingAddresses is the table of internet addresses, in the order of
// core.OutgoingAddressWhoOrder, with the telemetry receiver if one is
// set, and Off filled for those that this installation never contacts.
func OutgoingAddresses() []AddressRow {
	table := append([]core.OutgoingAddress(nil), core.OutgoingAddresses...)
	if receiver, ok := telemetryRow(); ok {
		table = append(table, receiver)
	}
	var rows []AddressRow
	for _, who := range core.OutgoingAddressWhoOrder {
		for _, a := range table {
			if a.Who != who {
				continue
			}
			row := AddressRow{OutgoingAddress: a}
			switch {
			case core.Airgapped() && (a.Who == core.AddressWhoChemOrc || a.Who == core.AddressWhoDocker):
				row.Off = "this installation is air-gapped"
			case a.When == core.TelemetryAddressWhen && !TelemetryEnabled():
				row.Off = "sending usage numbers is switched off"
			}
			rows = append(rows, row)
		}
	}
	return rows
}

// telemetryRow is the receiver of the usage numbers, if one is set.
func telemetryRow() (core.OutgoingAddress, bool) {
	u, err := neturl.Parse(TelemetryEndpoint())
	if err != nil || u.Hostname() == "" {
		return core.OutgoingAddress{}, false
	}
	port, _ := strconv.Atoi(u.Port())
	if port == 443 {
		port = 0
	}
	return core.OutgoingAddress{Host: u.Hostname(), Port: port, Who: core.AddressWhoChemOrc,
		For: "the usage numbers chemOrc sends", Without: "no usage numbers are sent", When: core.TelemetryAddressWhen}, true
}

// TestOutgoingAddresses tries every address that this installation contacts,
// once: the ELN's from inside the ELN's container of the instance, the
// spectra service's from its container (from the ELN's if it has neither curl
// nor python), chemOrc's and Docker's from this machine, with the proxy
// settings of the environment. A browser's can't be tried from here. Any
// HTTP answer means reachable. Nothing is sent but a plain GET. An air-gapped
// installation refuses, and a dry run contacts nothing.
func TestOutgoingAddresses(givenName string) (rows []AddressRow, err error) {
	done := core.ActionStart("test addresses", givenName)
	defer func() { done(err, recover()) }()
	if core.Airgapped() {
		return nil, ErrAddressTestAirgapped
	}
	instances, err := core.GetInstances()
	if err != nil {
		return nil, err
	}
	if _, ok := instances[givenName]; !ok {
		return nil, core.ToError("there is no instance named %q", givenName)
	}
	rows = OutgoingAddresses()
	if core.DryRun() {
		core.ZBoth.Info().Msgf("[DRY-RUN] Would try %d internet addresses once, from the containers of %s and from this machine.", len(rows), givenName)
		return rows, nil
	}
	dir := core.WorkDir.Join(core.InstancesWord, core.GetInternalName(givenName)).String()
	var running map[string]bool
	if core.InstanceStatus(givenName) == core.StatusUp {
		if running, err = core.RunningComposeServices(dir); err != nil {
			return nil, err
		}
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	set := func(i int, status, text, from string) {
		mu.Lock()
		rows[i].Status, rows[i].Text, rows[i].From = status, text, from
		mu.Unlock()
	}
	var fromELN, fromSpectra, fromHere []int
	for i, r := range rows {
		switch {
		case r.Off != "":
			set(i, core.AddressNotTested, r.Off, "")
		case r.Who == core.AddressWhoBrowser:
			set(i, core.AddressBrowser, "open https://"+r.Target()+" in a user's browser", "")
		case r.Who == core.AddressWhoELN:
			fromELN = append(fromELN, i)
		case r.Who == core.AddressWhoSpectra:
			fromSpectra = append(fromSpectra, i)
		default:
			fromHere = append(fromHere, i)
		}
	}
	for _, i := range fromHere {
		wg.Add(1)
		core.Go(func() {
			defer wg.Done()
			code, perr := AddressProbe(rows[i].Target())
			status, text := classifyGoAnswer(code, perr)
			set(i, status, text, "this machine")
		})
	}
	if running == nil { // the instance is off
		for _, i := range append(fromELN, fromSpectra...) {
			set(i, core.AddressNotTested, "turn the instance on to test", "")
		}
	} else {
		// one exec per container: the ELN's, and the spectra service's if it can
		settle := func(service string, idx []int, found map[string]core.CurlAnswer, ferr error, from string) {
			for _, i := range idx {
				f, ok := found[rows[i].Target()]
				switch {
				case ferr != nil:
					set(i, core.AddressNotTested, "the test could not run in the "+service+" container: "+ferr.Error(), "")
				case ok:
					status, text := core.ClassifyCurl(f)
					set(i, status, text, from)
				default:
					set(i, core.AddressNotTested, "the "+service+" container gave no answer for it", "")
				}
			}
		}
		wg.Add(1)
		core.Go(func() {
			defer wg.Done()
			from := "the ELN's container"
			if len(fromSpectra) > 0 {
				var ferr error
				if running["spectra"] {
					var found map[string]core.CurlAnswer
					if found, ferr = core.ProbeInContainer(dir, "spectra", targetsOf(rows, fromSpectra)); ferr == nil {
						settle("spectra", fromSpectra, found, nil, "the spectra container")
						fromSpectra = nil
					}
				} else {
					ferr = errors.New("it is not running")
				}
				if len(fromSpectra) > 0 {
					core.LogDecision(givenName, "test addresses").Err(ferr).Msg("The spectra service can't run the test: tried from the ELN's container")
					fromELN = append(fromELN, fromSpectra...)
				}
			}
			found, ferr := core.ProbeInContainer(dir, core.PrimaryService, targetsOf(rows, fromELN))
			for _, i := range fromELN {
				if rows[i].Who == core.AddressWhoSpectra {
					settle(core.PrimaryService, []int{i}, found, ferr, from+", not the spectra service's: it can't run the test")
				} else {
					settle(core.PrimaryService, []int{i}, found, ferr, from)
				}
			}
		})
	}
	wg.Wait()
	for _, r := range rows {
		core.LogDecision(givenName, "test addresses").Str("host", r.Target()).Str("who", r.Who).Str("status", r.Status).Str("text", r.Text).Str("from", r.From).Msg("An address was tried")
	}
	return rows, nil
}

// AddressSummary is one line over the result of a test.
func AddressSummary(rows []AddressRow) string {
	var ok, blocked, cert, browser, other int
	for _, r := range rows {
		switch r.Status {
		case core.AddressReachable:
			ok++
		case core.AddressBlocked:
			blocked++
		case core.AddressCertificate:
			cert++
		case core.AddressBrowser:
			browser++
		default:
			other++
		}
	}
	return fmt.Sprintf("%d reachable, %d blocked or not reachable, %d with a certificate that is not the host's own, %d to try in a browser, %d not tested", ok, blocked, cert, browser, other)
}

// classifyGoAnswer reads the result of AddressProbe.
func classifyGoAnswer(code int, err error) (status, text string) {
	if err == nil {
		return core.AddressReachableText(code)
	}
	var dns *net.DNSError
	var unknown x509.UnknownAuthorityError
	var host x509.HostnameError
	var invalid x509.CertificateInvalidError
	var verify *tls.CertificateVerificationError
	switch {
	case errors.As(err, &unknown), errors.As(err, &host), errors.As(err, &invalid), errors.As(err, &verify):
		return core.AddressCertificate, core.CertificateText
	case errors.As(err, &dns) && !dns.IsTimeout:
		return core.AddressBlocked, "name not found"
	case errors.Is(err, syscall.ECONNREFUSED):
		return core.AddressBlocked, "connection refused"
	case errors.Is(err, context.DeadlineExceeded), isTimeout(err):
		return core.AddressBlocked, "timed out"
	}
	return core.AddressBlocked, "no answer: " + strings.TrimSpace(fmt.Sprint(err))
}

func isTimeout(err error) bool {
	var n net.Error
	return errors.As(err, &n) && n.Timeout()
}

// targetsOf is the targets of rows[idx], for core.ProbeInContainer.
func targetsOf(rows []AddressRow, idx []int) []string {
	targets := make([]string, len(idx))
	for n, i := range idx {
		targets[n] = rows[i].Target()
	}
	return targets
}
