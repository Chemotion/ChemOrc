package cli

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/spf13/cobra"
)

var workspaceRootCmd = &cobra.Command{
	Use:         "files",
	Annotations: traits(readOnly),
	Short:       "Explore and edit files in the workspace directory",
	Args:        cobra.NoArgs,

	RunE: func(cmd *cobra.Command, _ []string) error {
		return runMenu(cmd, subItems(cmd, "list", "view", "edit"), "Choose a workspace operation:")
	},
}

// resolveWorkspacePath: where a file the explorer may show or change really
// is, relative to the work folder, no part of its path leading out of it
// (core.WorkspaceResolve); ok is false for any other.
func resolveWorkspacePath(relPath string) (string, bool) {
	return core.WorkspaceResolve(relPath, core.DefaultConfigFilepath, core.DebugConfigFilename, workspaceChemCLIDebugConfig)
}

// isAllowedWorkspacePath: whether resolveWorkspacePath accepts relPath.
func isAllowedWorkspacePath(relPath string) bool {
	_, ok := resolveWorkspacePath(relPath)
	return ok
}

// workspaceChemCLIDebugConfig: chemCLI 0.2's debug configuration, which a
// taken-over folder may still hold.
const workspaceChemCLIDebugConfig = "chem_cli.debug.yml"

// workspaceFileMax is the largest file the explorer reads into memory.
const workspaceFileMax = 8 << 20

// readWorkspaceFile reads a workspace file (resolved, relative to the work
// folder, from resolveWorkspacePath): a regular file of a size that fits in
// memory, opened inside the work folder so no link leads out of it.
func readWorkspaceFile(resolved string) ([]byte, os.FileMode, error) {
	root, err := os.OpenRoot(core.WorkDir)
	if err != nil {
		return nil, 0, err
	}
	defer root.Close()
	f, err := root.Open(resolved)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	if !info.Mode().IsRegular() {
		return nil, 0, toError("%s is not a regular file", resolved)
	}
	if info.Size() > workspaceFileMax {
		return nil, 0, toError("%s is too large to open here (%d bytes)", resolved, info.Size())
	}
	b, err := io.ReadAll(f)
	return b, info.Mode().Perm(), err
}

// writeWorkspaceFile saves a workspace file (resolved) inside the work folder.
func writeWorkspaceFile(resolved string, content []byte, mode os.FileMode) error {
	root, err := os.OpenRoot(core.WorkDir)
	if err != nil {
		return err
	}
	defer root.Close()
	f, err := root.OpenFile(resolved, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	_, err = f.Write(content)
	if errClose := f.Close(); err == nil {
		err = errClose
	}
	return err
}

var workspaceListCmd = &cobra.Command{
	Use:         "list",
	Annotations: traits(readOnly),
	Short:       "List all allowed workspace files",
	Args:        cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		core.ZBoth.Info().Msg("Workspace Files:")
		err := filepath.Walk(".", func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return nil
			}
			relPath := filepath.ToSlash(path)
			if relPath == "." {
				return nil
			}
			parts := strings.Split(relPath, "/")
			if len(parts) == 1 {
				if info.IsDir() {
					if relPath == "instances" || relPath == core.LogFolder {
						consolef("  - %s/ (directory)\n", relPath)
						return nil
					}
					return filepath.SkipDir
				}
				name := parts[0]
				isLog := strings.HasSuffix(name, ".log")
				isYml := name == "chem_orc.yml" || name == "chem_orc.debug.yml" || name == "chem_cli.debug.yml"
				if isLog || isYml {
					consolef("  - %s (%d bytes)\n", relPath, info.Size())
				} else if name == core.CredentialsFilename {
					consolef("  - %s (what opens the backups: `view` says how to copy or see it)\n", relPath)
				}
				return nil
			}
			if parts[0] == core.LogFolder {
				if !info.IsDir() && core.IsWorkspaceLogFile(relPath) {
					consolef("  - %s (%d bytes)\n", relPath, info.Size())
				}
				return nil
			}
			if info.IsDir() {
				consolef("  - %s/ (directory)\n", relPath)
			} else if core.IsSecretFile(relPath) {
				consolef("  - %s (a backup credential: `view` says how to see it)\n", relPath)
			} else {
				consolef("  - %s (%d bytes)\n", relPath, info.Size())
			}
			return nil
		})
		if err != nil {
			return toError("failed to list workspace files: %w", err)
		}
		return nil
	},
}

// pickWorkspaceFile lists allowed workspace files for interactive selection.
func pickWorkspaceFile(msg string) (string, error) {
	var files []string
	_ = filepath.Walk(".", func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && isAllowedWorkspacePath(path) {
			files = append(files, filepath.ToSlash(path))
		}
		return nil
	})
	if len(files) == 0 {
		return "", toError("no readable workspace files found")
	}
	return prompter.Select(msg, files)
}

var workspaceViewCmd = &cobra.Command{
	Use:         "view [filepath]",
	Annotations: traits(readOnly),
	Short:       "View the content of a workspace file",
	Args:        cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		var targetPath string
		if len(args) > 0 {
			targetPath = args[0]
		} else if quietMode() {
			return toError("a file path is required in quiet mode")
		} else {
			var err error
			if targetPath, err = pickWorkspaceFile("Select file to view:"); err != nil {
				return err
			}
		}
		// how to see a credentials file is said only for one that exists in the instances' folders
		if resolved, ok := core.WorkspaceSecretResolve(targetPath); ok {
			return toError("%s", core.SecretFileHint(resolved))
		}
		resolved, ok := resolveWorkspacePath(targetPath)
		if !ok {
			return toError("access denied to file path")
		}
		b, _, err := readWorkspaceFile(resolved)
		if err != nil {
			return toError("failed to read file: %w", err)
		}
		consolef("--- Content of %s ---\n%s\n---------------------\n", targetPath, string(b))
		return nil
	},
}

var workspaceEditCmd = &cobra.Command{
	Use:   "edit [filepath]",
	Short: "Interactively edit a workspace file using system editor",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		var targetPath string
		if len(args) > 0 {
			targetPath = args[0]
		} else if quietMode() {
			return toError("a file path is required in quiet mode")
		} else {
			var err error
			if targetPath, err = pickWorkspaceFile("Select file to edit:"); err != nil {
				return err
			}
		}
		// how to see a credentials file is said only for one that exists in the instances' folders
		if resolved, ok := core.WorkspaceSecretResolve(targetPath); ok {
			return toError("%s", core.SecretFileHint(resolved))
		}
		resolved, ok := resolveWorkspacePath(targetPath)
		if !ok {
			return toError("access denied to file path")
		}
		if core.IsWorkspaceActiveLog(resolved) {
			return toError("%s: %s", resolved, core.WorkspaceLogReadOnly)
		}
		if core.DryRun() {
			core.ZBoth.Info().Msgf("[DRY-RUN] Would edit %s.", targetPath)
			return nil
		}
		b, mode, err := readWorkspaceFile(resolved)
		if err != nil {
			return toError("failed to read file: %w", err)
		}
		updated, err := editWorkspaceContentInEditor(string(b), filepath.Ext(targetPath))
		if err != nil {
			return toError("failed to edit file content: %w", err)
		}
		if err := writeWorkspaceFile(resolved, []byte(updated), mode); err != nil {
			return toError("failed to save changes: %w", err)
		}
		core.ZBoth.Info().Msgf("Successfully updated file %s.", targetPath)
		return nil
	},
}

func editWorkspaceContentInEditor(initialContent, extension string) (string, error) {
	tempFile, err := os.CreateTemp("", "chemorc-workspace-*"+extension)
	if err != nil {
		return "", err
	}
	defer os.Remove(tempFile.Name())

	if _, err := tempFile.WriteString(initialContent); err != nil {
		tempFile.Close()
		return "", err
	}
	tempFile.Close()

	editor := os.Getenv("EDITOR")
	if editor == "" {
		editor = "nano"
	}

	editorParts := strings.Fields(editor) // EDITOR may carry options ("code --wait")
	if len(editorParts) == 0 {
		editorParts = []string{"nano"}
	}
	editorCmd := exec.Command(editorParts[0], append(editorParts[1:], tempFile.Name())...)
	editorCmd.Stdin = os.Stdin
	editorCmd.Stdout = os.Stdout
	editorCmd.Stderr = os.Stderr
	if err := editorCmd.Run(); err != nil {
		if editor == "nano" {
			editorCmd = exec.Command("vi", tempFile.Name())
			editorCmd.Stdin = os.Stdin
			editorCmd.Stdout = os.Stdout
			editorCmd.Stderr = os.Stderr
			if err := editorCmd.Run(); err != nil {
				return "", err
			}
		} else {
			return "", err
		}
	}

	updatedBytes, err := os.ReadFile(tempFile.Name())
	if err != nil {
		return "", err
	}
	return string(updatedBytes), nil
}

func init() {
	workspaceRootCmd.AddCommand(workspaceListCmd)
	workspaceRootCmd.AddCommand(workspaceViewCmd)
	workspaceRootCmd.AddCommand(workspaceEditCmd)
}
