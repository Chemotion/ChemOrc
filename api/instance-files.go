package api

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/gomarten/marten"
)

// copyInLimit is the most an upload into an instance may hold; a variable
// for the tests. copyInMemory is how much of it a form keeps in memory.
var copyInLimit int64 = core.CopyInMaxBytes

const copyInMemory = 32 << 20

func handleUploadFile(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}

	// the whole upload is parsed, and may be spooled to temporary files:
	// they go on every way out
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, copyInLimit)
	parseErr := c.Request.ParseMultipartForm(copyInMemory)
	if c.Request.MultipartForm != nil {
		defer func() { _ = c.Request.MultipartForm.RemoveAll() }()
	}
	if _, tooLarge := errors.AsType[*http.MaxBytesError](parseErr); tooLarge {
		return c.JSON(http.StatusRequestEntityTooLarge, marten.M{"error": core.ToSprintf("the upload is larger than %d GiB", copyInLimit>>30)})
	}
	if parseErr != nil {
		return c.BadRequest("the upload could not be read: " + parseErr.Error())
	}
	destPath := c.Request.FormValue("destPath")
	if destPath == "" {
		return c.BadRequest("destPath parameter is required")
	}

	file, header, err := c.Request.FormFile("file")
	if err != nil {
		return c.BadRequest("failed to parse uploaded file: " + err.Error())
	}
	defer file.Close()

	// Save the uploaded file to a temporary location in workspace
	tempDir, err := os.MkdirTemp("", "chemorc-upload-*")
	if err != nil {
		return c.ServerError(err.Error())
	}
	defer os.RemoveAll(tempDir)

	// Only the file's own name is used, whatever path the client sent.
	base := filepath.Base(filepath.ToSlash(header.Filename))
	if base == "." || base == ".." || base == "/" {
		return c.BadRequest("the uploaded file has no usable name")
	}
	tempFile := filepath.Join(tempDir, base)
	out, err := os.Create(tempFile)
	if err != nil {
		return c.ServerError(err.Error())
	}
	defer out.Close()

	if _, err := io.Copy(out, file); err != nil {
		return c.ServerError(err.Error())
	}
	out.Close() // Close before copy so it's flushed to disk

	// Copy into instance using our helper (sets permissions cleanly)
	if err := engine.CopyIntoInstance(name, tempFile, destPath); errors.Is(err, engine.ErrInstanceDestination) {
		return c.BadRequest(err.Error())
	} else if err != nil {
		return c.ServerError(err.Error())
	}

	return c.OK(marten.M{
		"status":  "success",
		"message": "File uploaded and copied into instance successfully.",
	})
}

func handleDownloadFile(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}

	srcPath := c.Request.URL.Query().Get("srcPath")
	if srcPath == "" {
		return c.BadRequest("srcPath parameter is required")
	}

	// One file of the instance folder, named by a path inside it: not the
	// folder itself, nothing above it.
	clean := path.Clean(filepath.ToSlash(srcPath))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || path.IsAbs(clean) {
		return c.BadRequest("srcPath must name a file inside the instance folder")
	}
	// The file with the storage credentials is written only, never shown: not
	// here either. A folder can't be downloaded, so none that holds it is.
	if isCredentialFile(clean) {
		inst, _ := core.InternalName(name)
		return c.BadRequest(core.SecretFileHint(path.Join(core.InstancesWord, inst, clean)))
	}

	// Create temp directory for copy out
	tempDir, err := os.MkdirTemp("", "chemorc-download-*")
	if err != nil {
		return c.ServerError(err.Error())
	}
	defer os.RemoveAll(tempDir)

	// The copy gets a fixed name inside the private temp folder; the file's
	// own name is only what the browser is told.
	filename := path.Base(clean)
	tempFile := filepath.Join(tempDir, "download")

	// Copy out of instance (sets permissions so host can read it)
	if err := engine.CopyOutInstance(name, clean, tempFile); err != nil {
		return c.ServerError(err.Error())
	}

	// Only a regular file is handed out. The helper copies a link as a link,
	// and opening that here would follow it to any file of the host; a folder
	// would be listed. (A link among the folders of srcPath is resolved by the
	// helper inside its container, where only the instance folder and the
	// temp folder exist, so it can't lead to the host's files.)
	info, err := os.Lstat(tempFile)
	if os.IsNotExist(err) {
		return c.NotFound("requested file does not exist in the instance")
	}
	if err != nil {
		return c.ServerError(err.Error())
	}
	if !info.Mode().IsRegular() {
		return c.BadRequest("only a single file can be downloaded, not a folder or a link; download its files one by one")
	}

	// Set header for file download attachment
	// The name is encoded as a header parameter, so no name can add to the header.
	c.Writer.Header().Set("Content-Disposition", attachmentDisposition(filename))
	http.ServeFile(c.Writer, c.Request, tempFile)
	return nil
}
