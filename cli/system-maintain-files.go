package cli

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
		updated := string(b)
		for {
			if updated, err = editInEditor(updated, filepath.Ext(targetPath)); err != nil {
				return toError("failed to edit file content: %w", err)
			}
			problem := workspaceContentProblem(resolved, updated)
			if problem == nil {
				break
			}
			if quietMode() {
				return toError("%s was not saved: %w", targetPath, problem)
			}
			core.ZBoth.Warn().Msgf("chemOrc could not use %s like this, so it is not saved: %v", targetPath, problem)
			again, err := prompter.Confirm("Open your text again to correct it? (No drops your changes.)", true)
			if err != nil {
				return err
			}
			if !again {
				return toError("%s was not saved: %w", targetPath, problem)
			}
		}
		if updated == string(b) {
			core.ZBoth.Info().Msgf("Nothing was changed in %s.", targetPath)
			return nil
		}
		if now, _, err := readWorkspaceFile(resolved); err != nil || !bytes.Equal(now, b) {
			overwrite, err := confirmAction(toSprintf("%s was changed by something else while you edited it. Save your text and lose that change?", targetPath), false, "it was not saved; edit it again")
			if err != nil {
				return err
			}
			if !overwrite {
				return toError("%s was not saved: it was changed by something else meanwhile", targetPath)
			}
		}
		if err := writeWorkspaceFile(resolved, []byte(updated), mode); err != nil {
			return toError("failed to save changes: %w", err)
		}
		core.ZBoth.Info().Msgf("Successfully updated file %s.", targetPath)
		return nil
	},
}

// workspaceContentProblem is why content can't be saved as the workspace file
// resolved: chemOrc doesn't start with a chem_orc.yml it can't read.
func workspaceContentProblem(resolved, content string) error {
	if resolved != core.DefaultConfigFilepath {
		return nil
	}
	return core.ValidateConfigText([]byte(content))
}

// defaultEditors are tried in turn where EDITOR is not set.
func defaultEditors(goos string) [][]string {
	if goos == "windows" {
		return [][]string{{"notepad"}}
	}
	return [][]string{{"nano"}, {"vi"}}
}

// editorCommand is the program EDITOR names and its options ("code --wait").
// A path may hold spaces, whole or in quotes ("C:\Program Files\...").
func editorCommand(value string) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	if core.ExistingFile(value) {
		return []string{value}
	}
	if rest, quoted := strings.CutPrefix(value, `"`); quoted {
		if program, options, closed := strings.Cut(rest, `"`); closed && program != "" {
			return append([]string{program}, strings.Fields(options)...)
		}
	}
	return strings.Fields(value)
}

// editInEditor lets the user edit a text; tests answer for the user.
var editInEditor = editWorkspaceContentInEditor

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

	run := func(editor []string) error {
		cmd := exec.Command(editor[0], append(editor[1:], tempFile.Name())...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		return cmd.Run()
	}
	editors := defaultEditors(runtime.GOOS)
	if own := editorCommand(os.Getenv("EDITOR")); len(own) > 0 {
		editors = [][]string{own}
	}
	for _, editor := range editors {
		if err = run(editor); err == nil {
			break
		}
	}
	if err != nil {
		return "", err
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
