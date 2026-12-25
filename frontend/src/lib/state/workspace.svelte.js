// Workspace file explorer + viewer/editor modal domain, extracted out of
// App.svelte. workspaceFiles/workspaceFilesLoading stay as the existing
// svelte/store writables (from ./app-state.js) since DashboardView already reads
// them directly via $workspaceFiles/$workspaceFilesLoading — this module
// becomes their sole writer instead of App.svelte mirroring local state into
// them. The file-viewer/editor modal's own state is runes-based since nothing
// outside this module and WorkspaceFileModal needs to read it.
import { workspaceFiles, workspaceFilesLoading, workspaceFilesError, workspaceFilesLoaded } from "./app-state.js";
import { reportError, readJSON } from "../util/http-error.js";
import { createLoad } from "./load-state.svelte.js";
import { saveFile } from "../util/download.js";
import { getJSON, sendJSON } from "./api.js";

export function createWorkspaceState({ notify }) {
  let showWorkspaceFileModal = $state(false);
  let selectedWorkspaceFilePath = $state("");
  let selectedWorkspaceFileContent = $state("");
  let initialWorkspaceFileContent = $state("");
  let workspaceFileEditing = $state(false);

  // The file list's fetch state goes to the stores the explorer reads.
  const filesLoad = createLoad();
  async function fetchWorkspaceFiles() {
    workspaceFilesLoading.set(true);
    workspaceFilesError.set("");
    const ok = await filesLoad.load(
      () => getJSON("/api/workspace/files"),
      (data) => {
        workspaceFiles.set(data || []);
        workspaceFilesLoaded.set(true);
      }
    );
    if (!ok) workspaceFilesError.set(filesLoad.error);
    workspaceFilesLoading.set(filesLoad.loading);
  }

  // A file opens in the modal at once, with its content on the way.
  const fileLoad = createLoad();
  let fileLoaded = $state(false);
  // a secret file: what to run in a terminal instead of its content
  let secretInstruction = $state("");
  // a file the dashboard can't save: why
  let readOnlyReason = $state("");
  // not UTF-8 text: what is shown is not what the file holds
  let fileIsBinary = $state(false);
  async function openWorkspaceFile(path) {
    selectedWorkspaceFilePath = path;
    selectedWorkspaceFileContent = "";
    initialWorkspaceFileContent = "";
    workspaceFileEditing = false;
    fileLoaded = false;
    secretInstruction = "";
    readOnlyReason = "";
    fileIsBinary = false;
    showWorkspaceFileModal = true;
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      await fileLoad.load(
        () => getJSON(`/api/workspace/file?path=${encodeURIComponent(path)}`),
        (data) => {
          selectedWorkspaceFileContent = data.content;
          initialWorkspaceFileContent = data.content;
          secretInstruction = data.secret ? data.instruction || "" : "";
          readOnlyReason = data.readOnly || "";
          fileIsBinary = data.binary === true;
          fileLoaded = true;
        }
      );
    } finally {
      notify.setLoading(false);
    }
  }

  function discardWorkspaceFileChanges() {
    selectedWorkspaceFileContent = initialWorkspaceFileContent;
    workspaceFileEditing = false;
  }

  function closeWorkspaceFileModal() {
    fileLoad.reset();
    showWorkspaceFileModal = false;
  }

  // The session ended: the open file and the file list go, with nothing left
  // of their content; the next login reads them again.
  function reset() {
    fileLoad.reset();
    filesLoad.reset();
    showWorkspaceFileModal = false;
    selectedWorkspaceFilePath = "";
    selectedWorkspaceFileContent = "";
    initialWorkspaceFileContent = "";
    workspaceFileEditing = false;
    fileLoaded = false;
    secretInstruction = "";
    readOnlyReason = "";
    fileIsBinary = false;
    workspaceFiles.set([]);
    workspaceFilesLoading.set(false);
    workspaceFilesError.set("");
    workspaceFilesLoaded.set(false);
  }

  async function saveWorkspaceFile() {
    notify.setLoading(true);
    notify.setError("");
    notify.setSuccess("");
    try {
      const res = await sendJSON(`/api/workspace/file?path=${encodeURIComponent(selectedWorkspaceFilePath)}`, "POST", { content: selectedWorkspaceFileContent });
      const data = await readJSON(res);
      if (res.ok) {
        const path = selectedWorkspaceFilePath;
        showWorkspaceFileModal = false;
        await fetchWorkspaceFiles();
        notify.setSuccess(data.dryRun ? data.message : `File "${path}" saved successfully!`);
      } else {
        reportError(res, data, notify.setError, "Failed to save file");
      }
    } catch (e) {
      notify.setError("Error saving file: " + e.message);
    } finally {
      notify.setLoading(false);
    }
  }

  function downloadWorkspaceFile() {
    const blob = new Blob([selectedWorkspaceFileContent], { type: "text/plain" });
    const parts = selectedWorkspaceFilePath.split("/");
    saveFile(parts[parts.length - 1] || "file.txt", blob);
  }

  return {
    get showWorkspaceFileModal() {
      return showWorkspaceFileModal;
    },
    get selectedWorkspaceFilePath() {
      return selectedWorkspaceFilePath;
    },
    get selectedWorkspaceFileContent() {
      return selectedWorkspaceFileContent;
    },
    set selectedWorkspaceFileContent(v) {
      selectedWorkspaceFileContent = v;
    },
    get fileLoading() {
      return fileLoad.loading;
    },
    get fileError() {
      return fileLoad.error;
    },
    get secretInstruction() {
      return secretInstruction;
    },
    get readOnlyReason() {
      return readOnlyReason;
    },
    get fileIsBinary() {
      return fileIsBinary;
    },
    get fileLoaded() {
      return fileLoaded;
    },
    get workspaceFileEditing() {
      return workspaceFileEditing;
    },
    set workspaceFileEditing(v) {
      workspaceFileEditing = v;
    },
    fetchWorkspaceFiles,
    openWorkspaceFile,
    discardWorkspaceFileChanges,
    closeWorkspaceFileModal,
    reset,
    saveWorkspaceFile,
    downloadWorkspaceFile
  };
}
