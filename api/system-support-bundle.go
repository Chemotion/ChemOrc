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

// handleDownloadSupportBundle is `system maintain support-bundle` for the
// dashboard: GET /api/system/support-bundle[?with-pii=true] builds the
// archive of the whole installation, secrets removed, in a private temporary
// folder and sends it as a download. with-pii adds the last lines of the
// ELN's own log files, which hold users' personal data (the dashboard asks
// first; engine.SupportBundle logs the choice).
func handleDownloadSupportBundle(c *marten.Ctx) error {
	withPII := c.QueryBool("with-pii")
	tempDir, err := os.MkdirTemp("", "chemorc-support-bundle-*")
	if err != nil {
		return c.ServerError(err.Error())
	}
	defer os.RemoveAll(tempDir)

	infix := ""
	if withPII {
		infix = core.SupportBundlePIIInfix
	}
	filename := fmt.Sprintf("%s%s-%s.tar.gz", core.SupportBundlePrefix, infix, time.Now().Format(core.FileStampLayout))
	tempFile := filepath.Join(tempDir, filename)
	core.ZLog.Info().Bool("with_pii", withPII).Str("reason", "dashboard").Msg("Writing a support bundle for download.")
	if err := engine.SupportBundle(tempFile, withPII); err != nil {
		return c.ServerError(err.Error())
	}
	if core.DryRun() {
		return c.JSON(http.StatusOK, marten.M{"status": "success", "message": "[DRY-RUN] would write the support bundle " + filename})
	}
	c.Writer.Header().Set("Content-Disposition", "attachment; filename="+filename)
	http.ServeFile(c.Writer, c.Request, tempFile)
	return nil
}
