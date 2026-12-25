package api

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/Chemotion/chemOrc/core"
	"github.com/gomarten/marten"
)

// WorkspaceFile represents a file in the workspace directory
type WorkspaceFile struct {
	Path  string `json:"path"`
	IsDir bool   `json:"isDir"`
	Size  int64  `json:"size"`
	// Instance is the given name of the instance whose folder this is, or
	// is inside; "" for anything else. The folder's own name carries a
	// suffix and is not the name the instance routes take.
	Instance string `json:"instance,omitempty"`
	// Secret: one of chemOrc's own backup credentials. It is listed, but its
	// content is only shown in a terminal (see secretFileHint).
	Secret bool `json:"secret,omitempty"`
}

// instanceOfPath is the given name of the instance whose folder holds the
// path (relative, slash-separated), "" when none does. folders maps the
// folder names to the given names.
func instanceOfPath(relPath string, folders map[string]string) string {
	parts := strings.Split(relPath, "/")
	if len(parts) < 2 || parts[0] != "instances" {
		return ""
	}
	return folders[parts[1]]
}

// workspaceTopLevel are the files at the top of the work folder the
// explorer shows besides the logs.
var workspaceTopLevel = []string{core.DefaultConfigFilepath, core.DebugConfigFilename}

// isConfigFile: chemOrc's own configuration, shown redacted and never saved
// through the API.
func isConfigFile(cleanPath string) bool {
	return cleanPath == core.DefaultConfigFilepath || cleanPath == core.DebugConfigFilename
}

// isCredentialFile: one of chemOrc's own backup credentials (core.IsSecretFile).
func isCredentialFile(path string) bool {
	return core.IsSecretFile(path)
}

func handleListWorkspaceFiles(c *marten.Ctx) error {
	var files []WorkspaceFile
	folders := map[string]string{}
	if all, err := core.GetInstances(); err == nil {
		for given, inst := range all {
			if inst.Name != "" {
				folders[inst.Name] = given
			}
		}
	}
	err := filepath.Walk(".", func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		relPath := filepath.ToSlash(path)
		if relPath == "." {
			return nil
		}

		parts := strings.Split(relPath, "/")

		// If it's a root level item
		if len(parts) == 1 {
			if info.IsDir() {
				// Only walk inside the "instances" and log folders
				if relPath == "instances" || relPath == core.LogFolder {
					files = append(files, WorkspaceFile{
						Path:  relPath,
						IsDir: true,
						Size:  info.Size(),
					})
					return nil
				}
				// Skip all other folders (api, cli, core, engine, frontend, payload, node_modules, etc.)
				return filepath.SkipDir
			} else {
				// Only include allowed files created by chemOrc
				name := parts[0]
				isLog := strings.HasSuffix(name, ".log")
				isYml := name == core.DefaultConfigFilepath || name == core.DebugConfigFilename
				if isLog || isYml || name == core.CredentialsFilename {
					files = append(files, WorkspaceFile{
						Path:   relPath,
						IsDir:  false,
						Size:   info.Size(),
						Secret: name == core.CredentialsFilename, // its content never sent
					})
				}
				return nil
			}
		}

		// The log folder holds only chemOrc's own log files (not its lock file)
		if parts[0] == core.LogFolder {
			if !info.IsDir() && core.IsWorkspaceLogFile(relPath) {
				files = append(files, WorkspaceFile{Path: relPath, Size: info.Size()})
			}
			return nil
		}

		// Inside instances/ folder or subfolders, we list everything; a
		// secret file is marked, its content never sent
		files = append(files, WorkspaceFile{
			Path:     relPath,
			IsDir:    info.IsDir(),
			Size:     info.Size(),
			Instance: instanceOfPath(relPath, folders),
			Secret:   !info.IsDir() && isCredentialFile(relPath),
		})
		return nil
	})
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(files)
}

func handleGetWorkspaceFile(c *marten.Ctx) error {
	relPath := c.Request.URL.Query().Get("path")
	if relPath == "" {
		return c.BadRequest("path parameter is required")
	}
	// a secret file answers how to see it, never what it holds
	if resolved, ok := core.WorkspaceSecretResolve(relPath); ok {
		return c.OK(marten.M{"path": filepath.Clean(relPath), "secret": true, "content": "", "instruction": core.SecretFileHint(resolved)})
	}
	// resolved is where the file really is: what it is (the configuration)
	// is judged on that, and it is opened there inside the work folder
	resolved, ok := core.WorkspaceResolve(relPath, workspaceTopLevel...)
	if !ok {
		return c.BadRequest("access denied to path")
	}
	cleanPath := filepath.Clean(relPath)
	root, err := os.OpenRoot(core.WorkDir)
	if err != nil {
		return c.ServerError(err.Error())
	}
	defer root.Close()
	file, err := root.Open(resolved)
	if err != nil {
		return c.NotFound(err.Error())
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return c.NotFound(err.Error())
	}
	// a named pipe or a device would block the read
	if !info.Mode().IsRegular() {
		return c.BadRequest(core.ToSprintf("%s is not a regular file", cleanPath))
	}
	if info.Size() > core.WorkspaceFileMaxBytes {
		return c.BadRequest(core.ToSprintf("%s is too large to show here (%d MiB at most); download it instead", cleanPath, core.WorkspaceFileMaxBytes>>20))
	}
	content, err := io.ReadAll(file)
	if err != nil {
		return c.NotFound(err.Error())
	}
	// The configuration files hold the installation's private key and
	// passwords: they are shown as the support bundle shows them.
	if isConfigFile(resolved) {
		content = core.RedactYAML(content)
	}
	answer := marten.M{
		"path":    cleanPath,
		"content": string(content),
	}
	if core.IsWorkspaceActiveLog(resolved) {
		answer["readOnly"] = core.WorkspaceLogReadOnly
	} else if reason := configFileReadOnlyReason(resolved); reason != "" {
		answer["readOnly"] = reason
	} else if !utf8.Valid(content) {
		// JSON has no other bytes: they would be lost in the view, and in the
		// file once it is saved
		answer["readOnly"], answer["binary"] = binaryFileReadOnly, true
	}
	return c.OK(answer)
}

// configFileReadOnlyReason: why the dashboard won't save a configuration
// file ("" for any other file); the file view shows it instead of an Edit.
func configFileReadOnlyReason(cleanPath string) string {
	switch cleanPath {
	case core.DefaultConfigFilepath:
		return core.DefaultConfigFilepath + " can't be edited here while the dashboard runs; stop the dashboard, then use `chemOrc system maintain files edit chem_orc.yml`. Its secrets are hidden in this view."
	case core.DebugConfigFilename:
		return "shown with its secrets hidden; it can't be saved from the dashboard"
	}
	return ""
}

// binaryFileReadOnly: why a file that is not UTF-8 text can't be edited here.
const binaryFileReadOnly = "This file is not UTF-8 text, so it is not shown exactly and can't be edited here. Download it with the arrow in the list of files."

// SaveWorkspaceFileRequest body struct for saving workspace file
type SaveWorkspaceFileRequest struct {
	Content string `json:"content"`
}

func handleSaveWorkspaceFile(c *marten.Ctx) error {
	relPath := c.Request.URL.Query().Get("path")
	if relPath == "" {
		return c.BadRequest("path parameter is required")
	}
	resolved, ok := core.WorkspaceResolve(relPath, workspaceTopLevel...)
	if !ok {
		return c.BadRequest("access denied to path")
	}
	// The dashboard holds chem_orc.yml in memory and writes that copy back on
	// every change, so an edit saved here would be silently undone. Editing it
	// needs the dashboard stopped (the CLI refuses config changes meanwhile).
	if resolved == core.DefaultConfigFilepath {
		return c.JSON(http.StatusForbidden, marten.M{"error": "chem_orc.yml can't be edited from the dashboard while it runs: the dashboard keeps its own copy of the configuration and would overwrite your changes. Stop the dashboard, then use `chemOrc system maintain files edit chem_orc.yml`."})
	}
	// What is shown has its secrets hidden: saving it back would destroy them.
	if isConfigFile(resolved) {
		return c.JSON(http.StatusForbidden, marten.M{"error": resolved + " is shown with its secrets hidden and can't be saved from the dashboard."})
	}
	if core.IsWorkspaceActiveLog(resolved) {
		return c.JSON(http.StatusForbidden, marten.M{"error": resolved + ": " + core.WorkspaceLogReadOnly})
	}
	var req SaveWorkspaceFileRequest
	if err := c.Bind(&req); err != nil {
		return c.BadRequest(err.Error())
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would write %s (%d bytes)", resolved, len(req.Content))
		return c.OK(marten.M{"message": "Dry run: the file was not saved", "dryRun": true})
	}
	root, err := os.OpenRoot(core.WorkDir)
	if err != nil {
		return c.ServerError(err.Error())
	}
	defer root.Close()
	// A file keeps its mode: a private one stays private.
	mode := os.FileMode(0644)
	if info, err := root.Stat(resolved); err == nil {
		mode = info.Mode().Perm()
	}
	file, err := root.OpenFile(resolved, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return c.ServerError(err.Error())
	}
	_, err = file.WriteString(req.Content)
	if errClose := file.Close(); err == nil {
		err = errClose
	}
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(marten.M{
		"message": "File saved successfully",
	})
}
