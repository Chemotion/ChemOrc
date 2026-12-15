package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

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

func isAllowedWorkspacePath(relPath string) bool {
	cleanPath := filepath.ToSlash(filepath.Clean(relPath))
	if strings.HasPrefix(cleanPath, "..") || filepath.IsAbs(cleanPath) || cleanPath == "." {
		return false
	}
	parts := strings.Split(cleanPath, "/")
	if len(parts) == 1 {
		name := parts[0]
		isLog := strings.HasSuffix(name, ".log")
		isYml := name == "chem_orc.yml" || name == "chem_orc.debug.yml"
		return isLog || isYml
	}
	return parts[0] == "instances" && !isCredentialFile(cleanPath)
}

// isConfigFile: chemOrc's own configuration, shown redacted and never saved
// through the API.
func isConfigFile(cleanPath string) bool {
	return cleanPath == core.DefaultConfigFilepath || cleanPath == "chem_orc.debug.yml"
}

// isCredentialFile: one of chemOrc's own backup credentials (core.IsSecretFile).
func isCredentialFile(path string) bool {
	return core.IsSecretFile(path)
}

func isSecureAllowedPath(relPath string) bool {
	if !isAllowedWorkspacePath(relPath) {
		return false
	}

	wd, err := os.Getwd()
	if err != nil {
		return false
	}
	absWd, err := filepath.EvalSymlinks(wd)
	if err != nil {
		absWd = filepath.Clean(wd)
	}

	cleanPath := filepath.Clean(relPath)
	absPath, err := filepath.Abs(cleanPath)
	if err != nil {
		return false
	}

	// A link is never read or written through: it could lead out of the
	// work folder, a broken one even to a file that doesn't exist yet.
	if info, err := os.Lstat(absPath); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return false
	}
	evalPath := absPath
	for {
		if _, err := os.Lstat(evalPath); err == nil {
			resolved, err := filepath.EvalSymlinks(evalPath)
			if err != nil {
				return false
			}
			evalPath = resolved
			break
		}
		parent := filepath.Dir(evalPath)
		if parent == evalPath {
			break
		}
		evalPath = parent
	}

	rel, err := filepath.Rel(absWd, evalPath)
	if err != nil {
		return false
	}

	if !isAllowedWorkspacePath(rel) {
		return false
	}

	return true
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
				// Only walk inside "instances" folder
				if relPath == "instances" {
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
				isYml := name == "chem_orc.yml" || name == "chem_orc.debug.yml"
				if isLog || isYml {
					files = append(files, WorkspaceFile{
						Path:  relPath,
						IsDir: false,
						Size:  info.Size(),
					})
				}
				return nil
			}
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
	if isCredentialFile(relPath) && strings.HasPrefix(filepath.ToSlash(filepath.Clean(relPath)), core.InstancesWord+"/") {
		return c.OK(marten.M{"path": filepath.Clean(relPath), "secret": true, "content": "", "instruction": core.SecretFileHint(relPath)})
	}
	if !isSecureAllowedPath(relPath) {
		return c.BadRequest("access denied to path")
	}
	cleanPath := filepath.Clean(relPath)
	info, err := os.Stat(cleanPath)
	if err != nil {
		return c.NotFound(err.Error())
	}
	if info.Size() > core.WorkspaceFileMaxBytes {
		return c.BadRequest(core.ToSprintf("%s is too large to show here (%d MiB at most); download it instead", cleanPath, core.WorkspaceFileMaxBytes>>20))
	}
	content, err := os.ReadFile(cleanPath)
	if err != nil {
		return c.NotFound(err.Error())
	}
	// The configuration files hold the installation's private key and
	// passwords: they are shown as the support bundle shows them.
	if isConfigFile(cleanPath) {
		content = core.RedactYAML(content)
	}
	answer := marten.M{
		"path":    cleanPath,
		"content": string(content),
	}
	if reason := configFileReadOnlyReason(cleanPath); reason != "" {
		answer["readOnly"] = reason
	}
	return c.OK(answer)
}

// configFileReadOnlyReason: why the dashboard won't save a configuration
// file ("" for any other file); the file view shows it instead of an Edit.
func configFileReadOnlyReason(cleanPath string) string {
	switch cleanPath {
	case core.DefaultConfigFilepath:
		return core.DefaultConfigFilepath + " can't be edited here while the dashboard runs; stop the dashboard, then use `chemOrc system maintain files edit chem_orc.yml`. Its secrets are hidden in this view."
	case "chem_orc.debug.yml":
		return "shown with its secrets hidden; it can't be saved from the dashboard"
	}
	return ""
}

// SaveWorkspaceFileRequest body struct for saving workspace file
type SaveWorkspaceFileRequest struct {
	Content string `json:"content"`
}

func handleSaveWorkspaceFile(c *marten.Ctx) error {
	relPath := c.Request.URL.Query().Get("path")
	if relPath == "" {
		return c.BadRequest("path parameter is required")
	}
	if !isSecureAllowedPath(relPath) {
		return c.BadRequest("access denied to path")
	}
	cleanPath := filepath.Clean(relPath)
	// The dashboard holds chem_orc.yml in memory and writes that copy back on
	// every change, so an edit saved here would be silently undone. Editing it
	// needs the dashboard stopped (the CLI refuses config changes meanwhile).
	if cleanPath == core.DefaultConfigFilepath {
		return c.JSON(http.StatusForbidden, marten.M{"error": "chem_orc.yml can't be edited from the dashboard while it runs: the dashboard keeps its own copy of the configuration and would overwrite your changes. Stop the dashboard, then use `chemOrc system maintain files edit chem_orc.yml`."})
	}
	// What is shown has its secrets hidden: saving it back would destroy them.
	if isConfigFile(cleanPath) {
		return c.JSON(http.StatusForbidden, marten.M{"error": cleanPath + " is shown with its secrets hidden and can't be saved from the dashboard."})
	}
	var req SaveWorkspaceFileRequest
	if err := c.Bind(&req); err != nil {
		return c.BadRequest(err.Error())
	}
	// A file keeps its mode: a private one stays private.
	mode := os.FileMode(0644)
	if info, err := os.Stat(cleanPath); err == nil {
		mode = info.Mode().Perm()
	}
	if err := os.WriteFile(cleanPath, []byte(req.Content), mode); err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(marten.M{
		"message": "File saved successfully",
	})
}
