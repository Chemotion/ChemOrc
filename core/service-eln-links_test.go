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
		if l.WritesOff && (l.File == "" || l.Key == "") {
			t.Errorf("%s writes a value when it is off, so it needs a file and a key", l.Service)
		}
	}
	core := []string{PrimaryService, ServiceWorker, ServiceDB, ServiceDBUpgrade}
	for name := range services {
		if !rows[name] && !slices.Contains(core, name) {
			t.Errorf("payload/compose.yml has the optional service %s without a row in ServiceElnLinks: say what stops working without it (and which ELN file points at it)", name)
		}
	}
}

// Only pdftext has an ELN fallback that a file switches on.
func TestOnlyPdftextWritesAnOffValue(t *testing.T) {
	for _, l := range ServiceElnLinks {
		if l.WritesOff != (l.Service == "pdftext") {
			t.Errorf("%s: WritesOff is %v", l.Service, l.WritesOff)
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
