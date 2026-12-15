package api

import (
	"strconv"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/gomarten/marten"
)

// handleGetLog is `chemOrc system check log` for the dashboard: the newest lines
// of chemOrc's own log that pass the filters in the query (run, op,
// instance, level, since, limit). The raw log file is served by the workspace
// view; this is the filtered, merged view of the whole family (rotated and
// compressed files, the warn file). Read-only.
func handleGetLog(c *marten.Ctx) error {
	query := c.Request.URL.Query()
	filter := core.LogFilter{Run: query.Get("run"), Op: query.Get("op"), Instance: query.Get("instance")}
	if level := query.Get("level"); level != "" {
		parsed, err := core.ParseLogLevel(level)
		if err != nil {
			return c.BadRequest(err.Error())
		}
		filter.MinLevel, filter.LevelSet = parsed, true
	}
	if since := query.Get("since"); since != "" {
		parsed, err := core.ParseLogSince(since, time.Now())
		if err != nil {
			return c.BadRequest(err.Error())
		}
		filter.Since = parsed
	}
	limit := core.LogViewDefaultLines
	if text := query.Get("limit"); text != "" {
		n, err := strconv.Atoi(text)
		if err != nil || n < 1 {
			return c.BadRequest("limit must be a positive number")
		}
		limit = min(n, core.LogViewMaxLines)
	}
	entries, truncated, err := core.LastLogEntries(filter, limit)
	if err != nil {
		return c.ServerError(err.Error())
	}
	lines := make([]marten.M, 0, len(entries))
	for _, e := range entries {
		// line is the entry as `system check log` prints it, so the dashboard
		// shows the same text without formatting it itself
		line := marten.M{"level": e.Level, "message": e.Message, "fields": e.Fields, "line": core.FormatLogEntry(e)}
		if !e.Time.IsZero() {
			line["time"] = e.Time.Format(time.RFC3339)
		}
		lines = append(lines, line)
	}
	return c.OK(marten.M{"entries": lines, "count": len(lines), "truncated": truncated})
}
