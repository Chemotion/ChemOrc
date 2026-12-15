package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Chemotion/chemOrc/core"
	"github.com/gomarten/marten"
	"github.com/rs/zerolog"
)

// clientReport is what the dashboard's page sends when something fails in
// the browser: an uncaught error, an unhandled promise rejection, or an API
// call that failed. Every text is cut and redacted before it is logged.
type clientReport struct {
	// Kind is "error" (uncaught), "rejection" (unhandled promise
	// rejection), "api" (a call that got an error status) or "network" (a
	// call that got no answer).
	Kind    string `json:"kind"`
	Message string `json:"message"`
	Stack   string `json:"stack"`
	// Page is where the user was (a path; a query string is dropped).
	Page string `json:"page"`
	// Method and URL name a failed API call; Status is its HTTP status; Ref
	// is the reference the server returned for it ("<run>/<req>").
	Method string `json:"method"`
	URL    string `json:"url"`
	Status int    `json:"status"`
	Ref    string `json:"ref"`
}

// clientLimiter allows ClientLogRateLimit reports per ClientLogRateWindow
// and counts the rest, so a page stuck in an error loop can't flood the log
// or hide everything else in it. The next accepted report says how many were
// dropped.
type clientLimiter struct {
	mu      sync.Mutex
	started time.Time
	taken   int
	dropped int
}

var clientReports = &clientLimiter{}

// allow reports whether a report may be logged now, and how many were
// dropped since the last one that was.
func (l *clientLimiter) allow(now time.Time) (ok bool, dropped int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.started.IsZero() || now.Sub(l.started) >= core.ClientLogRateWindow {
		l.started, l.taken = now, 0
	}
	if l.taken >= core.ClientLogRateLimit {
		l.dropped++
		return false, 0
	}
	l.taken++
	dropped, l.dropped = l.dropped, 0
	return true, dropped
}

// clientText cuts s to at most max characters, drops control characters
// except newline and tab, and redacts secrets. Used on every text the page
// sends: the page is not trusted.
func clientText(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if r == utf8.RuneError || (r < 0x20 && r != '\n' && r != '\t') || r == 0x7f {
			return -1
		}
		return r
	}, s)
	if utf8.RuneCountInString(s) > max {
		s = string([]rune(s)[:max]) + "…"
	}
	return core.RedactText(s)
}

// clientPath is a URL or path as a path only: the query (which can carry
// the pairing token) and the fragment never reach the log.
func clientPath(raw string) string {
	if u, err := url.Parse(raw); err == nil {
		raw = u.Path
	}
	return clientText(raw, core.ClientLogMaxField)
}

// handleClientLog is POST /api/system/client-log: the dashboard's report of
// an error that happened in the browser. It logs one line with `iface`
// "dashboard": at warn for a call answered with a 4xx status, at error for
// everything else, with the report's own request id as `req` and the failed
// call's reference as `ref`. Never part of the operation gate (it must work
// while an operation runs, which is when pages tend to fail), and the page
// ignores its answer, so a failing report can't start a loop.
func handleClientLog(c *marten.Ctx) error {
	body := http.MaxBytesReader(c.Writer, c.Request.Body, core.ClientLogMaxBytes)
	var report clientReport
	if err := json.NewDecoder(body).Decode(&report); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return c.JSON(http.StatusRequestEntityTooLarge, marten.M{"error": "report too large"})
		}
		return c.BadRequest("report is not valid JSON")
	}
	switch report.Kind {
	case "error", "rejection", "api", "network":
	default:
		return c.BadRequest("unknown kind of report")
	}
	ok, dropped := clientReports.allow(time.Now())
	if !ok {
		return c.JSON(http.StatusTooManyRequests, marten.M{"error": "too many reports"})
	}
	level := zerolog.ErrorLevel
	if report.Kind == "api" && report.Status >= 400 && report.Status < 500 {
		level = zerolog.WarnLevel
	}
	logger := core.DashboardLog()
	event := logger.WithLevel(level).Str("kind", report.Kind).Str("req", c.GetString(reqIDKey))
	if report.Page != "" {
		event = event.Str("page", clientPath(report.Page))
	}
	if report.Kind == "api" || report.Kind == "network" {
		event = event.Str("method", clientText(report.Method, 16)).Str("path", clientPath(report.URL))
		if report.Status != 0 {
			event = event.Int("status", report.Status)
		}
	}
	if report.Ref != "" {
		event = event.Str("ref", clientText(report.Ref, core.ClientLogMaxField))
	}
	if report.Stack != "" {
		event = event.Str("stack", clientText(report.Stack, core.ClientLogMaxStack))
	}
	if dropped > 0 {
		event = event.Int("dropped", dropped)
	}
	event.Msgf("Dashboard %s: %s", report.Kind, clientText(report.Message, core.ClientLogMaxMessage))
	return c.OK(marten.M{"status": "logged"})
}
