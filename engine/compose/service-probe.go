package compose

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/Chemotion/chemOrc/core"
)

// What a check of another server found (ServiceCheck.State).
const (
	CheckWorks   = "works"   // it answered as the service does
	CheckAnswers = "answers" // it answered, but not in a way that tells
	CheckFails   = "fails"   // no answer, or an error of its own
	CheckUnknown = "unknown" // it could not be asked
)

// ServiceCheck is the answer of a server the ELN gets a service from: State,
// and Text, the end of a sentence about it.
type ServiceCheck struct {
	State string `json:"state"`
	Text  string `json:"text"`
}

// curlFailures are the reasons a user can act on, by curl's exit status.
var curlFailures = map[int]string{
	6:  "its name is not known",
	7:  "it refuses the connection",
	28: "it did not answer in time",
	35: "no secure connection could be made",
	60: "its certificate is not trusted",
}

// elnRuns says whether the eln container, which does the asking, runs.
func elnRuns(givenName string) bool {
	states, err := serviceStates(givenName)
	return err == nil && states[core.PrimaryService].State == "running"
}

// ProbeService asks the server at address whether it is the service, and
// works, in the way that service answers (its row's Probe): some have a page
// for it, others have to do a small piece of work. It is asked from the eln
// container, whose network and trusted certificates count, at the address as
// it is: one the ELN can't use as it stands fails, though completed it would
// work. It changes nothing, and sends no data of the ELN.
func ProbeService(givenName, service, address string) ServiceCheck {
	link, ok := core.ServiceElnLinkFor(service)
	if !ok || link.Key == "" {
		return ServiceCheck{CheckUnknown, "chemOrc knows no way to check it"}
	}
	if core.DryRun() || !elnRuns(givenName) {
		return ServiceCheck{CheckUnknown, "it can only be checked while the ELN runs"}
	}
	// the address may come from a file edited by hand
	address = strings.TrimSpace(address)
	lower := strings.ToLower(address)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return ServiceCheck{CheckFails, "its address has to start with http:// or https://"}
	}
	if _, err := CheckedServiceAddress(givenName, service, address); err != nil {
		return ServiceCheck{CheckUnknown, "it can't be checked: " + err.Error()}
	}
	if link.NeedsSlash && !strings.HasSuffix(address, "/") {
		return ServiceCheck{CheckFails, `its address has to end in "/"`}
	}
	target := address
	if link.Probe.Path != "" {
		target = strings.TrimSuffix(address, "/") + link.Probe.Path
	}
	argv := []string{"compose", "exec", "-T", core.PrimaryService, "curl", "--silent", "--globoff", "--location",
		"--proto", "=http,https", "--proto-redir", "=http,https", "--max-redirs", strconv.Itoa(core.ServiceProbeRedirects),
		"--max-time", strconv.Itoa(core.ServiceProbeSeconds), "--write-out", `\n%{http_code}`}
	if link.Probe.Body != "" {
		argv = append(argv, "--header", "Content-Type: application/json", "--data", link.Probe.Body)
	}
	out, err := core.ExecCommandDir(core.WorkPath(core.InstancesWord, core.InternalNameOrEmpty(givenName)), nil, core.Virtualizer, append(argv, "--", target)...)
	check := readProbe(link.Probe, string(out), err)
	core.LogDecision(givenName, "service check").Str("service", service).Str("choice", check.State).Str("reason", check.Text).
		Msgf("Asked the server %s of %s comes from", service, givenName)
	return check
}

// readProbe judges the answer: body, a line end and the HTTP status.
func readProbe(probe core.ServiceProbe, out string, err error) ServiceCheck {
	cut := strings.LastIndex(out, "\n")
	status, errStatus := strconv.Atoi(strings.TrimSpace(out[cut+1:]))
	if err != nil {
		if reason, known := curlFailures[core.ExitCodeOf(err)]; known {
			return ServiceCheck{CheckFails, reason}
		}
		if errStatus == nil {
			return ServiceCheck{CheckFails, "it did not answer"}
		}
		return ServiceCheck{CheckUnknown, "the ELN could not be told to ask it"}
	}
	switch {
	case errStatus != nil || cut < 0:
		return ServiceCheck{CheckUnknown, "the answer could not be read"}
	case status == http.StatusOK && strings.Contains(out[:cut], probe.Contains):
		return ServiceCheck{CheckWorks, "it answers as it should"}
	case status >= http.StatusInternalServerError:
		return ServiceCheck{CheckFails, core.ToSprintf("it answers with an error (HTTP %d)", status)}
	}
	return ServiceCheck{CheckAnswers, core.ToSprintf("something answers there (HTTP %d), but not as this service does", status)}
}
