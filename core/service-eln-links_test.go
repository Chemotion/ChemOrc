package core

import (
	"slices"
	"strings"
	"testing"
)

// Every optional service of payload/compose.yml has a row (a new service
// must say what stops without it), and the table names no other service.
func TestServiceElnLinksCoverThePayload(t *testing.T) {
	services := payloadServices(t)
	rows := map[string]bool{}
	for _, l := range ServiceElnLinks {
		if rows[l.Service] {
			t.Errorf("ServiceElnLinks has two rows for %s", l.Service)
		}
		rows[l.Service] = true
		if _, ok := services[l.Service]; !ok {
			t.Errorf("ServiceElnLinks names %s, which payload/compose.yml doesn't have", l.Service)
		}
		if l.Stops == "" {
			t.Errorf("%s has no text for what stops working without it", l.Service)
		}
		if (l.File == "") != (l.Key == "") {
			t.Errorf("%s needs both a file and a key for its address, or neither", l.Service)
		}
		if l.Key != "" && l.Probe == (ServiceProbe{}) {
			t.Errorf("%s has an address, but no way to check a server there", l.Service)
		}
	}
	core := []string{PrimaryService, ServiceWorker, ServiceDB, ServiceDBUpgrade}
	for name := range services {
		if !rows[name] && !slices.Contains(core, name) {
			t.Errorf("payload/compose.yml has the optional service %s without a row in ServiceElnLinks: say what stops working without it (and which ELN file points at it)", name)
		}
	}
}

// Only pdftext has an ELN fallback; its off value is an empty text, that of
// the others no value at all, as the converter takes any text for an address.
func TestTheOffValues(t *testing.T) {
	for _, l := range ServiceElnLinks {
		if l.Fallback != (l.Service == "pdftext") {
			t.Errorf("%s: Fallback is %v", l.Service, l.Fallback)
		}
		if l.Key != "" && !l.Fallback && l.OffValue != ConfigNoValue {
			t.Errorf("%s: off value %q", l.Service, l.OffValue)
		}
	}
	l, ok := ServiceElnLinkFor("pdftext")
	if !ok || l.File != "config/sds_text_service.yml" || l.Key != "url" || l.OffValue != "" {
		t.Errorf("pdftext row: %+v", l)
	}
	if _, ok := ServiceElnLinkFor("eln"); ok {
		t.Error("eln has no row")
	}
}

func TestServiceOffMessage(t *testing.T) {
	for _, l := range ServiceElnLinks {
		msg := ServiceOffMessage(l.Service)
		if !strings.HasPrefix(msg, l.Service+" is off: ") || !strings.HasSuffix(msg, l.Stops) {
			t.Errorf("%s: %q", l.Service, msg)
		}
	}
	if ServiceOffMessage("eln") != "" {
		t.Error("a service without a row has no message")
	}
}

// Every service of the payload says what it is for.
func TestEveryServiceHasAPurpose(t *testing.T) {
	for name := range payloadServices(t) {
		if ServicePurpose(name) == "" {
			t.Errorf("payload/compose.yml has %s without a purpose: add it to ServiceElnLinks or ServicePurposes", name)
		}
	}
}
