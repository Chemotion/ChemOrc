package api

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/gomarten/marten"
)

func handleGetServiceLogs(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}

	q := c.Request.URL.Query()
	service := q.Get("service")
	if service == "" {
		service = "all"
	}

	tail := q.Get("tail")
	if tail == "" {
		tail = "100"
	}
	opts := engine.LogOptions{
		Tail:       tail,
		Since:      q.Get("since"),
		Until:      q.Get("until"),
		Timestamps: q.Get("timestamps") == "true",
	}

	// live follow: stream chunked text until the client
	// disconnects; a GET, so it does not hold the single-operation gate
	if q.Get("follow") == "true" {
		if service == "all" {
			return c.BadRequest("follow requires a specific service")
		}
		c.Writer.Header().Set("Content-Type", "text/plain; charset=utf-8")
		c.Writer.Header().Set("Transfer-Encoding", "chunked")
		c.Writer.Header().Set("X-Content-Type-Options", "nosniff")
		c.Writer.WriteHeader(http.StatusOK)
		flusher, _ := c.Writer.(http.Flusher)
		fw := &flushingWriter{writer: c.Writer, flusher: flusher}
		if err := engine.FollowServiceLogs(c.Request.Context(), name, service, opts, fw); err != nil {
			_, _ = fw.Write([]byte("\nfollow ended: " + err.Error() + "\n"))
		}
		return nil
	}

	logs, err := engine.GetServiceLogsOpts(name, service, opts)
	if err != nil {
		return c.ServerError(err.Error())
	}

	return c.OK(marten.M{
		"service": service,
		"logs":    core.TerminalText(logs),
	})
}

func handleDownloadLogsDump(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}

	// Create temp directory for logs dump
	tempDir, err := os.MkdirTemp("", "chemorc-logs-dump-*")
	if err != nil {
		return c.ServerError(err.Error())
	}
	defer os.RemoveAll(tempDir)

	timestamp := time.Now().Format(core.FileStampLayout)
	filename := fmt.Sprintf("logs-%s-%s.tar.gz", name, timestamp)
	tempFile := filepath.Join(tempDir, filename)

	if err := engine.DumpInstanceLogs(name, tempFile); err != nil {
		return c.ServerError(err.Error())
	}
	if core.DryRun() {
		// A dry run makes no dump: say so, rather than a 404 for the file
		// it never made.
		return c.JSON(http.StatusOK, marten.M{"status": "success", "message": fmt.Sprintf("[DRY-RUN] would dump the logs of %s into %s", name, filename)})
	}

	if _, err := os.Stat(tempFile); os.IsNotExist(err) {
		return c.NotFound("logs dump could not be created")
	}

	c.Writer.Header().Set("Content-Disposition", attachmentDisposition(filename))
	http.ServeFile(c.Writer, c.Request, tempFile)
	return nil
}
